package handlers

import (
	"context"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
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

const (
	defaultMaxQuotationsPerContractor = 10
	defaultUploadMaxBytes             = 25 * 1024 * 1024
	defaultMaxBatchFiles              = 20
)

// UploadQuotationFile validates, stores privately, extracts, saves, and notifies the landowner in one transaction.
func UploadQuotationFile(c *fiber.Ctx) error {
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

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	enforceInventory := strings.EqualFold(strings.TrimSpace(c.FormValue("enforce_inventory")), "true") ||
		strings.EqualFold(strings.TrimSpace(c.Query("enforce_inventory")), "true")

	res, appErr := processSingleQuotationUpload(
		c.UserContext(),
		config.DB,
		project,
		userID,
		role,
		fileHeader,
		c.FormValue("vendor_name"),
		c.FormValue("submission_date"),
		enforceInventory,
	)
	if appErr != nil {
		return appErr
	}

	if res.Cached {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"cached":               true,
			"quotation":            res.Quotation,
			"inventory_validation": res.InventoryValidation,
		})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"cached":               false,
		"auto_reconciled":      res.AutoReconciled,
		"quotation":            res.Quotation,
		"inventory_validation": res.InventoryValidation,
	})
}

func processSingleQuotationUpload(
	ctx context.Context,
	db *gorm.DB,
	project *models.ProcurementProject,
	userID uint,
	role string,
	fileHeader *multipart.FileHeader,
	requestedVendorName string,
	submissionDateRaw string,
	enforceInventory bool,
) (*BatchQuotationFileResult, *apperrors.AppError) {
	if fileHeader == nil || fileHeader.Size <= 0 || fileHeader.Size > defaultUploadMaxBytes {
		return nil, apperrors.BadRequest("Uploaded file size is invalid or exceeds limit")
	}

	f, err := fileHeader.Open()
	if err != nil {
		return nil, apperrors.Internal("Failed to open uploaded file", err)
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(io.LimitReader(f, defaultUploadMaxBytes+1))
	if err != nil {
		return nil, apperrors.Internal("Failed to read uploaded file", err)
	}

	validated, appErr := services.ValidateUpload(fileHeader.Filename, rawBytes, services.PurposeQuotation)
	if appErr != nil {
		return nil, appErr
	}

	fileHash := validated.SHA256

	// Return cached quotation ONLY if the SAME submitter already uploaded this identical document
	// to this project (and did not withdraw it), preventing cross-contractor data leaks (TEN-03).
	var existingQuotation models.VendorQuotation
	dupQuery := db.Preload("QuotationItems").
		Where("procurement_project_id = ? AND document_hash_sha256 = ? AND COALESCE(UPPER(bid_status), '') <> ?",
			project.ID, fileHash, models.QuotationStatusWithdrawn)
	if role == models.RoleContractor {
		dupQuery = dupQuery.Where("contractor_id = ? OR submitted_by_user_id = ?", userID, userID)
	} else {
		dupQuery = dupQuery.Where("submitted_by_user_id = ?", userID)
	}
	if err := dupQuery.First(&existingQuotation).Error; err == nil {
		if notifyErr := ensureOwnerNotificationForQuotation(project, &existingQuotation); notifyErr != nil {
			return nil, apperrors.Internal("Failed to deliver quotation notification", notifyErr)
		}
		return &BatchQuotationFileResult{
			Filename:  validated.SanitizedName,
			Cached:    true,
			Quotation: &existingQuotation,
		}, nil
	}

	if role == models.RoleContractor {
		if capErr := checkContractorQuotationCap(project.ID, userID); capErr != nil {
			return nil, capErr
		}
	}

	vendorName := strings.TrimSpace(requestedVendorName)
	submissionDate := strings.TrimSpace(submissionDateRaw)
	if role == models.RoleContractor {
		vendorName = resolveContractorVendorName(db, userID, vendorName)
	}

	ext := strings.ToLower(validated.Extension)
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(validated.SanitizedName))
	}
	if ext == ".jpg" {
		ext = ".jpeg"
	}

	storedPath, storeErr := services.SavePrivateUpload(ext, validated.Bytes)
	if storeErr != nil {
		return nil, apperrors.Internal("Failed to store uploaded file", storeErr)
	}

	var totalAmount int64
	var calcSubtotal int64
	var calcGrandTotal int64
	var printedSubtotal, vatMinor, printedGrand *int64
	var discountMinor int64
	var discountPct, taxRatePct *float64
	var finDiscrepancy int64
	var finWarning string
	var quoteCurrency string
	var qItems []models.QuotationItem
	extractionStatus := "Completed"
	subDate := parseSubmissionTime(submissionDate)

	switch ext {
	case ".csv":
		if vendorName == "" {
			_ = os.Remove(storedPath)
			return nil, apperrors.BadRequest("vendor_name form field is required for CSV uploads")
		}
		parsedItems, parseErr := services.ParseQuotationCSV(validated.Bytes)
		if parseErr != nil {
			_ = os.Remove(storedPath)
			return nil, parseErr.ToAppError()
		}
		qItems = make([]models.QuotationItem, 0, len(parsedItems))
		finLines := make([]services.FinancialLineInput, 0, len(parsedItems))
		for _, p := range parsedItems {
			if quoteCurrency == "" && p.Currency != "" {
				quoteCurrency = p.Currency
			}
			if taxRatePct == nil && p.TaxRatePct != nil {
				taxRatePct = p.TaxRatePct
			}
			qItems = append(qItems, models.QuotationItem{
				RawDescription:          p.Description,
				Quantity:                p.Quantity,
				UnitOfMeasure:           p.Unit,
				QuotedUnitPrice:         p.UnitPrice,
				ExtractedLineTotalMinor: p.ExtractedLineTotalMinor,
				IsTaxIncluded:           p.IsTaxIncluded,
				TaxRatePct:              p.TaxRatePct,
			})
			finLines = append(finLines, services.FinancialLineInput{
				Description:             p.Description,
				Quantity:                p.Quantity,
				UnitPriceMinor:          p.UnitPrice,
				ExtractedLineTotalMinor: p.ExtractedLineTotalMinor,
				IsTaxIncluded:           p.IsTaxIncluded,
			})
		}
		finRes := services.ReconcileQuotationFinancials(services.FinancialReconciliationInput{
			Lines:      finLines,
			TaxRatePct: taxRatePct,
		})
		calcSubtotal = finRes.CalculatedSubtotalMinor
		calcGrandTotal = finRes.CalculatedGrandTotalMinor
		totalAmount = calcSubtotal
		finDiscrepancy = finRes.DiscrepancyMinor
		finWarning = strings.Join(finRes.Warnings, "; ")
		if finRes.NeedsReview {
			extractionStatus = "NeedsReview"
		}

	case ".pdf", ".png", ".jpeg":
		if !services.HasAIProviderConfigured() {
			_ = os.Remove(storedPath)
			return nil, apperrors.New(fiber.StatusServiceUnavailable, apperrors.CodeExtractionUnavailable, "Document extraction service is currently unavailable. Please upload a CSV or enter quotation details manually.")
		}
		extracted, aiErr := services.ExtractQuotationDocument(ctx, validated.Bytes, ext)
		if aiErr != nil {
			_ = os.Remove(storedPath)
			log.Printf("quotation extraction failed for project %d file %s: %v", project.ID, validated.SanitizedName, aiErr)
			return nil, apperrors.New(fiber.StatusBadGateway, apperrors.CodeExtractionFailed, "Document extraction provider failed. Please try again later or upload a CSV quotation.").Wrap(aiErr)
		}
		if vendorName == "" {
			vendorName = strings.TrimSpace(extracted.VendorName)
		}
		if submissionDate == "" && !extracted.QuotationDate.IsZero() {
			subDate = extracted.QuotationDate
		}
		extractionStatus = normalizeExtractionStatus(extracted.Status)
		quoteCurrency = strings.ToUpper(strings.TrimSpace(extracted.Currency))
		taxRatePct = extracted.TaxRatePct
		printedSubtotal = extracted.PrintedSubtotalMinor
		calcSubtotal = extracted.CalculatedSubtotalMinor
		discountMinor = extracted.DiscountMinor
		discountPct = extracted.DiscountPct
		vatMinor = extracted.VATAmountMinor
		printedGrand = extracted.PrintedGrandTotalMinor
		calcGrandTotal = extracted.CalculatedGrandTotalMinor
		finDiscrepancy = extracted.FinancialDiscrepancyMinor
		finWarning = extracted.FinancialWarning
		totalAmount = extracted.TotalMinor
		qItems = make([]models.QuotationItem, 0, len(extracted.Items))
		for _, it := range extracted.Items {
			qItems = append(qItems, models.QuotationItem{
				RawDescription:          services.NeutralizeSpreadsheetCell(it.RawDescription),
				Quantity:                it.Quantity,
				UnitOfMeasure:           services.NeutralizeSpreadsheetCell(it.UnitOfMeasure),
				QuotedUnitPrice:         it.QuotedUnitPriceMinor,
				ExtractedLineTotalMinor: it.ExtractedLineTotalMinor,
				IsTaxIncluded:           it.IsTaxIncluded,
				TaxRatePct:              it.TaxRatePct,
			})
		}

	default:
		_ = os.Remove(storedPath)
		return nil, apperrors.BadRequest("Unsupported file format. Please upload a .pdf, .png, .jpg, or .csv vendor quotation")
	}
	if quoteCurrency == "" {
		quoteCurrency = strings.ToUpper(strings.TrimSpace(project.Currency))
	}

	if vendorName == "" {
		_ = os.Remove(storedPath)
		return nil, apperrors.BadRequest("vendor_name is required")
	}

	var invReport *services.InventoryValidationReport
	if role == models.RoleContractor {
		var invErr *apperrors.AppError
		invReport, invErr = evaluateContractorInventoryForSubmission(db, userID, qItems, enforceInventory)
		if invErr != nil {
			_ = os.Remove(storedPath)
			return nil, invErr
		}
	}

	submitterID := userID
	var contractorID *uint
	if role == models.RoleContractor {
		cid := userID
		contractorID = &cid
	}
	submitterUsername := resolveSubmitterUsername(db, userID)

	autoReconciledCount := 0
	var createdQuotation models.VendorQuotation
	txErr := db.Transaction(func(tx *gorm.DB) error {
		// TEN-02: re-check tender status & deadline atomically inside the transaction before accepting.
		var freshProject models.ProcurementProject
		if err := tx.First(&freshProject, project.ID).Error; err != nil {
			return err
		}
		if appErr := enforceTenderAcceptsSubmissions(&freshProject, time.Now().UTC()); appErr != nil {
			return appErr
		}

		// Unique quotation_id per submitter+hash so two contractors uploading identical files never collide (TEN-03).
		qidSuffix := fileHash[:8]
		if role == models.RoleContractor {
			qidSuffix = fmt.Sprintf("%s-U%d", fileHash[:8], userID)
		}
		qidBase := fmt.Sprintf("QUO-P%d-%s", project.ID, qidSuffix)
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID:      project.ID,
			ContractorID:              contractorID,
			SubmittedByUserID:         &submitterID,
			SubmittedByRole:           role,
			SubmittedByUsername:       submitterUsername,
			QuotationID:               uniqueQuotationCode(tx, qidBase),
			VendorName:                services.NeutralizeSpreadsheetCell(vendorName),
			DocumentHashSHA256:        fileHash,
			StoredFilePath:            storedPath,
			SubmissionDate:            subDate,
			Currency:                  quoteCurrency,
			TaxRatePct:                taxRatePct,
			TotalQuotedAmount:         totalAmount,
			PrintedSubtotalMinor:      printedSubtotal,
			CalculatedSubtotalMinor:   calcSubtotal,
			DiscountMinor:             discountMinor,
			DiscountPct:               discountPct,
			VATAmountMinor:            vatMinor,
			PrintedGrandTotalMinor:    printedGrand,
			CalculatedGrandTotalMinor: calcGrandTotal,
			FinancialDiscrepancyMinor: finDiscrepancy,
			FinancialWarning:          finWarning,
			ExtractionStatus:          extractionStatus,
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		for idx := range qItems {
			qItems[idx].VendorQuotationID = createdQuotation.ID
			qItems[idx].QuoteItemID = fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1)
		}

		if len(qItems) > 0 {
			if err := tx.CreateInBatches(&qItems, 100).Error; err != nil {
				return err
			}
		}

		createdQuotation.QuotationItems = qItems
		var recErr error
		autoReconciledCount, recErr = autoReconcileOwnerQuotationInTx(tx, project, &createdQuotation, userID, role)
		if recErr != nil {
			return recErr
		}
		return CreateQuotationNotificationsInTx(tx, project, &createdQuotation)
	})

	if txErr != nil {
		_ = os.Remove(storedPath)
		if appErr, ok := txErr.(*apperrors.AppError); ok {
			return nil, appErr
		}
		log.Printf("quotation save failed for project %d file %s: %v", project.ID, validated.SanitizedName, txErr)
		return nil, apperrors.Internal("Failed to save uploaded vendor quotation", txErr)
	}
	services.InvalidateMatrixCache(project.ID)
	RecordProjectActivity(db, project.ID, models.ActivityBidAdded, &createdQuotation.ID, createdQuotation.VendorName, userID, role,
		fmt.Sprintf("Uploaded bid for %s (%d line items).", createdQuotation.VendorName, len(createdQuotation.QuotationItems)))

	PublishQuotationNotifications(project, &createdQuotation)
	return &BatchQuotationFileResult{
		Filename:            validated.SanitizedName,
		Cached:              false,
		AutoReconciled:      autoReconciledCount > 0,
		Quotation:           &createdQuotation,
		InventoryValidation: invReport,
	}, nil
}
