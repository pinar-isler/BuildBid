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
	defaultUploadMaxBytes             = 10 * 1024 * 1024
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

	res, appErr := processSingleQuotationUpload(
		c.UserContext(),
		config.DB,
		project,
		userID,
		role,
		fileHeader,
		c.FormValue("vendor_name"),
		c.FormValue("submission_date"),
	)
	if appErr != nil {
		return appErr
	}

	if res.Cached {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"cached":    true,
			"quotation": res.Quotation,
		})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"cached":          false,
		"auto_reconciled": res.AutoReconciled,
		"quotation":       res.Quotation,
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

	// Return cached quotation if identical document was already uploaded to this project,
	// while backfilling a missing owner notification if none exists yet.
	var existingQuotation models.VendorQuotation
	if err := db.Preload("QuotationItems").
		Where("procurement_project_id = ? AND document_hash_sha256 = ?", project.ID, fileHash).
		First(&existingQuotation).Error; err == nil {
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
		for _, p := range parsedItems {
			totalAmount += services.LineTotalMinor(p.Quantity, p.UnitPrice)
			qItems = append(qItems, models.QuotationItem{
				RawDescription:  p.Description,
				Quantity:        p.Quantity,
				UnitOfMeasure:   p.Unit,
				QuotedUnitPrice: p.UnitPrice,
				IsTaxIncluded:   p.IsTaxIncluded,
			})
		}

	case ".pdf", ".png", ".jpeg":
		if !services.HasAIProviderConfigured() {
			_ = os.Remove(storedPath)
			return nil, apperrors.New(fiber.StatusServiceUnavailable, apperrors.CodeExtractionUnavailable, "Document extraction service is currently unavailable. Please upload a CSV or enter quotation details manually.")
		}
		extracted, aiErr := services.ExtractQuotationDocument(ctx, validated.Bytes, ext)
		if aiErr != nil {
			_ = os.Remove(storedPath)
			log.Printf("quotation extraction failed for project %d: %v", project.ID, aiErr)
			return nil, apperrors.New(fiber.StatusBadGateway, apperrors.CodeExtractionFailed, "Document extraction provider failed. Please try again later or upload a CSV quotation.").Wrap(aiErr)
		}
		if vendorName == "" {
			vendorName = strings.TrimSpace(extracted.VendorName)
		}
		if submissionDate == "" && !extracted.QuotationDate.IsZero() {
			subDate = extracted.QuotationDate
		}
		extractionStatus = normalizeExtractionStatus(extracted.Status)
		totalAmount = extracted.TotalMinor
		qItems = make([]models.QuotationItem, 0, len(extracted.Items))
		for _, it := range extracted.Items {
			qItems = append(qItems, models.QuotationItem{
				RawDescription:  services.NeutralizeSpreadsheetCell(it.RawDescription),
				Quantity:        it.Quantity,
				UnitOfMeasure:   services.NeutralizeSpreadsheetCell(it.UnitOfMeasure),
				QuotedUnitPrice: it.QuotedUnitPriceMinor,
				IsTaxIncluded:   it.IsTaxIncluded,
			})
		}

	default:
		_ = os.Remove(storedPath)
		return nil, apperrors.BadRequest("Unsupported file format. Please upload a .pdf, .png, .jpg, or .csv vendor quotation")
	}

	if vendorName == "" {
		_ = os.Remove(storedPath)
		return nil, apperrors.BadRequest("vendor_name is required")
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
			ExtractionStatus:     extractionStatus,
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
		return nil, apperrors.Internal("Failed to save uploaded vendor quotation", txErr)
	}
	services.InvalidateMatrixCache(project.ID)
	RecordProjectActivity(db, project.ID, models.ActivityBidAdded, &createdQuotation.ID, createdQuotation.VendorName, userID, role,
		fmt.Sprintf("Uploaded bid for %s (%d line items).", createdQuotation.VendorName, len(createdQuotation.QuotationItems)))

	PublishQuotationNotifications(project, &createdQuotation)
	return &BatchQuotationFileResult{
		Filename:       validated.SanitizedName,
		Cached:         false,
		AutoReconciled: autoReconciledCount > 0,
		Quotation:      &createdQuotation,
	}, nil
}
