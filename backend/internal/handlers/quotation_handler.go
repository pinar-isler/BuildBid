package handlers

import (
	"fmt"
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
	RawDescription  string  `json:"raw_description"`
	UnitOfMeasure   string  `json:"unit_of_measure"`
	RawUnit         string  `json:"raw_unit"`
	Quantity        float64 `json:"quantity"`
	QuotedUnitPrice float64 `json:"quoted_unit_price"`
	IsTaxIncluded   bool    `json:"is_tax_included"`
}

type CreateQuotationRequest struct {
	VendorName     string               `json:"vendor_name"`
	SubmissionDate string               `json:"submission_date"`
	Items          []QuotationItemInput `json:"items"`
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
	for _, it := range req.Items {
		if strings.TrimSpace(it.RawDescription) == "" || it.Quantity <= 0 || it.QuotedUnitPrice < 0 {
			return apperrors.BadRequest("each item must have raw_description, positive quantity, and non-negative quoted_unit_price")
		}
		totalAmount += services.LineTotalMinor(it.Quantity, services.ToMinorUnits(it.QuotedUnitPrice))
	}

	subDate := parseSubmissionTime(req.SubmissionDate)
	hashInput := fmt.Sprintf("json|%d|%s|%s|%d", project.ID, vendorName, subDate.Format("2006-01-02"), totalAmount)
	fileHash := services.ComputeSHA256([]byte(hashInput))

	submitterID := userID
	var contractorID *uint
	if role == models.RoleContractor {
		cid := userID
		contractorID = &cid
	}
	submitterUsername := resolveSubmitterUsername(config.DB, userID)

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorID,
			SubmittedByUserID:    &submitterID,
			SubmittedByRole:      role,
			SubmittedByUsername:  submitterUsername,
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", project.ID, fileHash[:8]),
			VendorName:           services.NeutralizeSpreadsheetCell(vendorName),
			DocumentHashSHA256:   fileHash,
			SubmissionDate:       subDate,
			TotalQuotedAmount:    totalAmount,
			ExtractionStatus:     "Completed",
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
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID: createdQuotation.ID,
				QuoteItemID:       fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1),
				RawDescription:    services.NeutralizeSpreadsheetCell(strings.TrimSpace(it.RawDescription)),
				Quantity:          it.Quantity,
				UnitOfMeasure:     services.NeutralizeSpreadsheetCell(uom),
				QuotedUnitPrice:   services.ToMinorUnits(it.QuotedUnitPrice),
				IsTaxIncluded:     it.IsTaxIncluded,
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

	if err != nil {
		return apperrors.Internal("Failed to create vendor quotation", err)
	}
	services.InvalidateMatrixCache(project.ID)
	RecordProjectActivity(config.DB, project.ID, models.ActivityBidAdded, &createdQuotation.ID, createdQuotation.VendorName, userID, role,
		fmt.Sprintf("Added bid for %s (%d line items).", createdQuotation.VendorName, len(createdQuotation.QuotationItems)))

	PublishQuotationNotifications(project, &createdQuotation)
	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}
