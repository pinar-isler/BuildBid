package handlers

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type QuotationItemInput struct {
	RawDescription     string   `json:"raw_description"`
	UnitOfMeasure      string   `json:"unit_of_measure"`
	RawUnit            string   `json:"raw_unit"`
	Quantity           float64  `json:"quantity"`
	QuotedUnitPrice    float64  `json:"quoted_unit_price"`
	ExtractedLineTotal *float64 `json:"extracted_line_total,omitempty"`
	IsTaxIncluded      bool     `json:"is_tax_included"`
	TaxRatePct         *float64 `json:"tax_rate_pct,omitempty"`
}

type CreateQuotationRequest struct {
	VendorName        string               `json:"vendor_name"`
	SubmissionDate    string               `json:"submission_date"`
	Currency          string               `json:"currency,omitempty"`
	TaxRatePct        *float64             `json:"tax_rate_pct,omitempty"`
	PrintedSubtotal   *float64             `json:"printed_subtotal,omitempty"`
	PrintedGrandTotal *float64             `json:"printed_grand_total,omitempty"`
	DiscountAmount    *float64             `json:"discount_amount,omitempty"`
	DiscountPct       *float64             `json:"discount_pct,omitempty"`
	VATAmount         *float64             `json:"vat_amount,omitempty"`
	Items             []QuotationItemInput `json:"items"`
}

// CreateQuotation creates a vendor quotation via JSON payload and notifies the tender owner in-transaction.
func CreateQuotation(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)

	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	if appErr := enforceTenderAcceptsSubmissions(project, time.Now().UTC()); appErr != nil {
		return appErr
	}

	if role == models.RoleContractor {
		if capErr := checkContractorQuotationCap(project.ID, userID); capErr != nil {
			return capErr
		}
	}

	var req CreateQuotationRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	vendorName := strings.TrimSpace(req.VendorName)
	if role == models.RoleContractor {
		vendorName = resolveContractorVendorName(config.DB, userID, vendorName)
	}

	if vendorName == "" || len(req.Items) == 0 {
		return apperrors.BadRequest("vendor_name and at least one item are required")
	}

	var totalAmount int64
	reconcileInputs := make([]services.FinancialLineInput, 0, len(req.Items))
	itemMinors := make([]int64, 0, len(req.Items))
	extractedTotals := make([]*int64, 0, len(req.Items))
	for _, it := range req.Items {
		if strings.TrimSpace(it.RawDescription) == "" || math.IsNaN(it.Quantity) || math.IsInf(it.Quantity, 0) || it.Quantity <= 0 || math.IsNaN(it.QuotedUnitPrice) || math.IsInf(it.QuotedUnitPrice, 0) || it.QuotedUnitPrice < 0 {
			return apperrors.BadRequest("each item must have raw_description, positive quantity, and non-negative quoted_unit_price")
		}
		unitMinor, convErr := services.ToMinorUnitsChecked(it.QuotedUnitPrice)
		if convErr != nil {
			return apperrors.BadRequest("quoted_unit_price is out of supported range")
		}
		lineMinor, lineErr := services.LineTotalMinorChecked(it.Quantity, unitMinor)
		if lineErr != nil {
			return apperrors.BadRequest("line total overflows supported currency range")
		}
		sumMinor, addErr := services.AddMinorChecked(totalAmount, lineMinor)
		if addErr != nil {
			return apperrors.BadRequest("quotation total overflows supported currency range")
		}
		totalAmount = sumMinor
		itemMinors = append(itemMinors, unitMinor)
		var extTotal *int64
		if it.ExtractedLineTotal != nil {
			if m, err := services.ToMinorUnitsChecked(*it.ExtractedLineTotal); err == nil {
				extTotal = &m
			}
		}
		extractedTotals = append(extractedTotals, extTotal)
		reconcileInputs = append(reconcileInputs, services.FinancialLineInput{
			Description:             strings.TrimSpace(it.RawDescription),
			Quantity:                it.Quantity,
			UnitPriceMinor:          unitMinor,
			ExtractedLineTotalMinor: extTotal,
			IsTaxIncluded:           it.IsTaxIncluded,
		})
	}

	var printedSubMinor, printedGrandMinor, vatMinor *int64
	var discountMinor int64
	if req.PrintedSubtotal != nil {
		if m, err := services.ToMinorUnitsChecked(*req.PrintedSubtotal); err == nil {
			printedSubMinor = &m
		}
	}
	if req.PrintedGrandTotal != nil {
		if m, err := services.ToMinorUnitsChecked(*req.PrintedGrandTotal); err == nil {
			printedGrandMinor = &m
		}
	}
	if req.DiscountAmount != nil {
		if m, err := services.ToMinorUnitsChecked(*req.DiscountAmount); err == nil {
			discountMinor = m
		}
	}
	if req.VATAmount != nil {
		if m, err := services.ToMinorUnitsChecked(*req.VATAmount); err == nil {
			vatMinor = &m
		}
	}
	finRec := services.ReconcileQuotationFinancials(services.FinancialReconciliationInput{
		Lines:                  reconcileInputs,
		PrintedSubtotalMinor:   printedSubMinor,
		DiscountMinor:          discountMinor,
		DiscountPct:            req.DiscountPct,
		TaxRatePct:             req.TaxRatePct,
		PrintedVATAmountMinor:  vatMinor,
		PrintedGrandTotalMinor: printedGrandMinor,
	})
	extractionStatus := "Completed"
	if finRec.NeedsReview {
		extractionStatus = "NeedsReview"
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = strings.ToUpper(strings.TrimSpace(project.Currency))
	}

	if role == models.RoleContractor {
		enforceInv := strings.EqualFold(strings.TrimSpace(c.Query("enforce_inventory")), "true")
		previewItems := make([]models.QuotationItem, 0, len(req.Items))
		for _, it := range req.Items {
			uom := strings.TrimSpace(it.UnitOfMeasure)
			if uom == "" {
				uom = strings.TrimSpace(it.RawUnit)
			}
			previewItems = append(previewItems, models.QuotationItem{
				RawDescription: strings.TrimSpace(it.RawDescription),
				Quantity:       it.Quantity,
				UnitOfMeasure:  uom,
			})
		}
		if _, invErr := evaluateContractorInventoryForSubmission(config.DB, userID, previewItems, enforceInv); invErr != nil {
			return invErr
		}
	}

	subDate := parseSubmissionTime(req.SubmissionDate)
	hashInput := fmt.Sprintf("json|%d|%d|%s|%s|%d", project.ID, userID, vendorName, subDate.Format("2006-01-02"), totalAmount)
	fileHash := services.ComputeSHA256([]byte(hashInput))

	submitterID := userID
	var contractorID *uint
	if role == models.RoleContractor {
		cid := userID
		contractorID = &cid
	}
	submitterUsername := resolveSubmitterUsername(config.DB, userID)

	var createdQuotation models.VendorQuotation
	var atomicAppErr *apperrors.AppError
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		var freshProject models.ProcurementProject
		if err := tx.First(&freshProject, project.ID).Error; err != nil {
			return err
		}
		if appErr := enforceTenderAcceptsSubmissions(&freshProject, time.Now().UTC()); appErr != nil {
			atomicAppErr = appErr
			return appErr
		}
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID:      project.ID,
			ContractorID:              contractorID,
			SubmittedByUserID:         &submitterID,
			SubmittedByRole:           role,
			SubmittedByUsername:       submitterUsername,
			QuotationID:               uniqueQuotationCode(tx, fmt.Sprintf("QUO-P%d-%s-U%d", project.ID, fileHash[:8], userID)),
			VendorName:                services.NeutralizeSpreadsheetCell(vendorName),
			Currency:                  currency,
			TaxRatePct:                req.TaxRatePct,
			DocumentHashSHA256:        fileHash,
			SubmissionDate:            subDate,
			TotalQuotedAmount:         totalAmount,
			PrintedSubtotalMinor:      printedSubMinor,
			CalculatedSubtotalMinor:   finRec.CalculatedSubtotalMinor,
			DiscountMinor:             finRec.DiscountMinor,
			DiscountPct:               req.DiscountPct,
			VATAmountMinor:            vatMinor,
			PrintedGrandTotalMinor:    printedGrandMinor,
			CalculatedGrandTotalMinor: finRec.CalculatedGrandTotalMinor,
			FinancialDiscrepancyMinor: finRec.DiscrepancyMinor,
			FinancialWarning:          strings.Join(finRec.Warnings, "; "),
			ExtractionStatus:          extractionStatus,
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		qItems := make([]models.QuotationItem, 0, len(req.Items))
		for idx, it := range req.Items {
			uom := strings.TrimSpace(it.UnitOfMeasure)
			if uom == "" {
				uom = strings.TrimSpace(it.RawUnit)
			}
			itemTaxRate := it.TaxRatePct
			if itemTaxRate == nil {
				itemTaxRate = req.TaxRatePct
			}
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID:       createdQuotation.ID,
				QuoteItemID:             fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1),
				RawDescription:          services.NeutralizeSpreadsheetCell(strings.TrimSpace(it.RawDescription)),
				Quantity:                it.Quantity,
				UnitOfMeasure:           services.NeutralizeSpreadsheetCell(uom),
				QuotedUnitPrice:         itemMinors[idx],
				ExtractedLineTotalMinor: extractedTotals[idx],
				IsTaxIncluded:           it.IsTaxIncluded,
				TaxRatePct:              itemTaxRate,
			})
		}

		if err := tx.Create(&qItems).Error; err != nil {
			return err
		}

		createdQuotation.QuotationItems = qItems
		if _, recErr := autoReconcileOwnerQuotationInTx(tx, project, &createdQuotation, userID, role); recErr != nil {
			return recErr
		}
		return CreateQuotationNotificationsInTx(tx, project, &createdQuotation)
	})

	if atomicAppErr != nil {
		return atomicAppErr
	}
	if err != nil {
		return apperrors.Internal("Failed to create vendor quotation", err)
	}
	services.InvalidateMatrixCache(project.ID)
	RecordProjectActivity(config.DB, project.ID, models.ActivityBidAdded, &createdQuotation.ID, createdQuotation.VendorName, userID, role,
		fmt.Sprintf("Added bid for %s (%d line items).", createdQuotation.VendorName, len(createdQuotation.QuotationItems)))

	PublishQuotationNotifications(project, &createdQuotation)
	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}
