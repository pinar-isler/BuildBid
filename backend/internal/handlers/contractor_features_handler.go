package handlers

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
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
	"gorm.io/gorm/clause"
)

type DraftLineItem struct {
	ItemCode        string  `json:"item_code"`
	Description     string  `json:"description"`
	Unit            string  `json:"unit"`
	Quantity        float64 `json:"quantity"`
	QuotedUnitPrice int64   `json:"quoted_unit_price"` // integer minor units
}

// WatchTender adds a tender to the authenticated contractor's watchlist.
func WatchTender(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, _ := currentActor(c)
	var proj models.ProcurementProject
	if err := config.DB.Select("id").First(&proj, uint(projectID)).Error; err != nil {
		return apperrors.NotFound("Tender not found.")
	}
	watch := models.TenderWatch{UserID: userID, ProjectID: proj.ID}
	if err := config.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&watch).Error; err != nil {
		return apperrors.Internal("Failed to watch tender.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"project_id": proj.ID, "watching": true}, "Tender added to watchlist.")
}

// UnwatchTender removes a tender from the caller's watchlist.
func UnwatchTender(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, _ := currentActor(c)
	config.DB.Where("user_id = ? AND project_id = ?", userID, uint(projectID)).Delete(&models.TenderWatch{})
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"project_id": projectID, "watching": false}, "Tender removed from watchlist.")
}

// ListWatchedTenders returns only the authenticated contractor's watched tender IDs and summaries.
func ListWatchedTenders(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	var rows []models.TenderWatch
	if err := config.DB.Where("user_id = ?", userID).Order("created_at DESC").Find(&rows).Error; err != nil {
		return apperrors.Internal("Failed to load watchlist.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, rows, "Watchlist retrieved.")
}

// DownloadBidTemplateCSV returns a pre-filled CSV template with BOQ item codes and empty price column.
func DownloadBidTemplateCSV(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	var proj models.ProcurementProject
	if err := config.DB.Select("id, project_id, status").First(&proj, uint(projectID)).Error; err != nil {
		return apperrors.NotFound("Tender not found.")
	}
	var boqItems []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", proj.ID).Order("id ASC").Find(&boqItems).Error; err != nil {
		return apperrors.Internal("Failed to load BOQ items.", err)
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"item_code", "description", "unit", "quantity", "quoted_unit_price", "is_tax_included"})
	for _, it := range boqItems {
		_ = w.Write([]string{
			services.NeutralizeSpreadsheetCell(it.ItemCode),
			services.NeutralizeSpreadsheetCell(it.Description),
			services.NeutralizeSpreadsheetCell(it.UnitOfMeasure),
			strconv.FormatFloat(it.EstimatedQuantity, 'f', -1, 64),
			"",
			"false",
		})
	}
	w.Flush()

	filename := fmt.Sprintf("bid-template-%s.csv", services.NeutralizeSpreadsheetCell(proj.ProjectID))
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(buf.Bytes())
}

// GetBidDraft returns the contractor's private draft for a tender.
func GetBidDraft(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, _ := currentActor(c)
	var draft models.BidDraft
	if err := config.DB.Where("project_id = ? AND contractor_id = ?", uint(projectID), userID).First(&draft).Error; err != nil {
		return apperrors.WriteSuccess(c, fiber.StatusOK, nil, "No saved draft.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, draft, "Draft retrieved.")
}

// SaveBidDraft auto-saves a private contractor bid draft without notifying the landowner.
func SaveBidDraft(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, _ := currentActor(c)
	var req struct {
		VendorName   string          `json:"vendor_name"`
		Currency     string          `json:"currency"`
		TaxIncluded  bool            `json:"tax_included"`
		ValidityDays int             `json:"validity_days"`
		DeliveryDays int             `json:"delivery_days"`
		Notes        string          `json:"notes"`
		Items        []DraftLineItem `json:"items"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	itemsBytes, err := json.Marshal(req.Items)
	if err != nil {
		return apperrors.BadRequest("Invalid draft items.")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "TRY"
	}
	validity := req.ValidityDays
	if validity <= 0 {
		validity = 30
	}
	draft := models.BidDraft{
		ProjectID:    uint(projectID),
		ContractorID: userID,
		VendorName:   strings.TrimSpace(req.VendorName),
		Currency:     currency,
		TaxIncluded:  req.TaxIncluded,
		ValidityDays: validity,
		DeliveryDays: max(0, req.DeliveryDays),
		Notes:        strings.TrimSpace(req.Notes),
		ItemsJSON:    string(itemsBytes),
	}
	if err := config.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "project_id"}, {Name: "contractor_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"vendor_name", "currency", "tax_included", "validity_days", "delivery_days", "notes", "items_json", "updated_at"}),
	}).Create(&draft).Error; err != nil {
		return apperrors.Internal("Failed to save draft.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, draft, "Draft saved.")
}

// SubmitBidDraft validates and converts a private draft into an official VendorQuotation with a SHA-256 receipt.
func SubmitBidDraft(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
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

	var draft models.BidDraft
	if err := config.DB.Where("project_id = ? AND contractor_id = ?", project.ID, userID).First(&draft).Error; err != nil {
		return apperrors.BadRequest("No saved bid draft found for this tender.")
	}
	var items []DraftLineItem
	if err := json.Unmarshal([]byte(draft.ItemsJSON), &items); err != nil || len(items) == 0 {
		return apperrors.BadRequest("Draft must contain at least one priced line item.")
	}

	var totalMinor int64
	previewItems := make([]models.QuotationItem, 0, len(items))
	for i, it := range items {
		if strings.TrimSpace(it.Description) == "" || strings.TrimSpace(it.Unit) == "" || math.IsNaN(it.Quantity) || it.Quantity <= 0 || it.QuotedUnitPrice < 0 {
			return apperrors.BadRequest(fmt.Sprintf("Line item %d is missing required description, unit, positive quantity, or valid price.", i+1))
		}
		totalMinor += services.LineTotalMinor(it.Quantity, it.QuotedUnitPrice)
		previewItems = append(previewItems, models.QuotationItem{
			RawDescription: strings.TrimSpace(it.Description),
			Quantity:       it.Quantity,
			UnitOfMeasure:  strings.TrimSpace(it.Unit),
		})
	}

	enforceInv := strings.EqualFold(strings.TrimSpace(c.Query("enforce_inventory")), "true")
	invReport, invErr := evaluateContractorInventoryForSubmission(config.DB, userID, previewItems, enforceInv)
	if invErr != nil {
		return invErr
	}

	vendorName := resolveContractorVendorName(config.DB, userID, draft.VendorName)
	if vendorName == "" {
		return apperrors.BadRequest("Company/vendor name is required.")
	}
	now := time.Now().UTC()
	receiptPayload := fmt.Sprintf("draft|%d|%d|%s|%d|%s", project.ID, userID, vendorName, totalMinor, draft.ItemsJSON)
	docHash := services.ComputeSHA256([]byte(receiptPayload))
	cid := userID
	submitterName := resolveSubmitterUsername(config.DB, userID)

	var created models.VendorQuotation
	var atomicErr *apperrors.AppError
	draftCurrency := strings.ToUpper(strings.TrimSpace(draft.Currency))
	if draftCurrency == "" {
		draftCurrency = strings.ToUpper(strings.TrimSpace(project.Currency))
	}
	txErr := config.DB.Transaction(func(tx *gorm.DB) error {
		var freshProject models.ProcurementProject
		if err := tx.First(&freshProject, project.ID).Error; err != nil {
			return err
		}
		if appErr := enforceTenderAcceptsSubmissions(&freshProject, time.Now().UTC()); appErr != nil {
			atomicErr = appErr
			return appErr
		}
		var version int64
		tx.Model(&models.VendorQuotation{}).
			Where("procurement_project_id = ? AND contractor_id = ?", project.ID, userID).
			Count(&version)

		calcTotal := totalMinor
		created = models.VendorQuotation{
			ProcurementProjectID:      project.ID,
			ContractorID:              &cid,
			SubmittedByUserID:         &cid,
			SubmittedByRole:           role,
			SubmittedByUsername:       submitterName,
			QuotationID:               uniqueQuotationCode(tx, fmt.Sprintf("QUO-P%d-%s-U%d", project.ID, docHash[:8], userID)),
			VendorName:                services.NeutralizeSpreadsheetCell(vendorName),
			Currency:                  draftCurrency,
			DocumentHashSHA256:        docHash,
			ReceiptSHA256:             docHash,
			SubmissionDate:            now,
			TotalQuotedAmount:         totalMinor,
			CalculatedSubtotalMinor:   calcTotal,
			CalculatedGrandTotalMinor: calcTotal,
			ExtractionStatus:          "Completed",
			Version:                   int(version) + 1,
			BidStatus:                 models.QuotationStatusSubmitted,
			ValidityDays:              draft.ValidityDays,
			DeliveryDays:              draft.DeliveryDays,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		qItems := make([]models.QuotationItem, 0, len(items))
		for idx, it := range items {
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID: created.ID,
				QuoteItemID:       fmt.Sprintf("QI-%d-%d", created.ID, idx+1),
				RawDescription:    services.NeutralizeSpreadsheetCell(strings.TrimSpace(it.Description)),
				Quantity:          it.Quantity,
				UnitOfMeasure:     services.NeutralizeSpreadsheetCell(strings.TrimSpace(it.Unit)),
				QuotedUnitPrice:   it.QuotedUnitPrice,
				IsTaxIncluded:     draft.TaxIncluded,
			})
		}
		if err := tx.CreateInBatches(&qItems, 100).Error; err != nil {
			return err
		}
		created.QuotationItems = qItems

		// Exact item_code matching bypasses fuzzy matching when BOQ codes match.
		var boqItems []models.MasterBOQItem
		if err := tx.Where("procurement_project_id = ?", project.ID).Find(&boqItems).Error; err == nil && len(boqItems) > 0 {
			byCode := make(map[string]uint, len(boqItems))
			for _, b := range boqItems {
				byCode[strings.ToUpper(strings.TrimSpace(b.ItemCode))] = b.ID
			}
			var autoRecs []models.ReconciliationRecord
			for idx, it := range items {
				if boqID, ok := byCode[strings.ToUpper(strings.TrimSpace(it.ItemCode))]; ok {
					autoRecs = append(autoRecs, models.ReconciliationRecord{
						ReconciliationID: fmt.Sprintf("REC-EXACT-%d-%d", created.ID, idx+1),
						QuotationItemID:  qItems[idx].ID,
						MasterBOQItemID:  boqID,
						ConfidenceScore:  1.0,
						MatchStatus:      "AutoMatched",
					})
				}
			}
			if len(autoRecs) > 0 {
				_ = tx.CreateInBatches(&autoRecs, 100).Error
			}
		}

		tx.Where("id = ?", draft.ID).Delete(&models.BidDraft{})
		return CreateQuotationNotificationsInTx(tx, project, &created)
	})
	if atomicErr != nil {
		return atomicErr
	}
	if txErr != nil {
		return apperrors.Internal("Failed to submit bid draft.", txErr)
	}
	services.InvalidateMatrixCache(project.ID)
	RecordProjectActivity(config.DB, project.ID, models.ActivityBidAdded, &created.ID, created.VendorName, userID, role,
		fmt.Sprintf("Submitted guided bid %s (%d lines).", created.QuotationID, len(created.QuotationItems)))
	PublishQuotationNotifications(project, &created)
	return apperrors.WriteSuccess(c, fiber.StatusCreated, fiber.Map{
		"quotation":            created,
		"receipt_sha256":       docHash,
		"inventory_validation": invReport,
	}, "Bid submitted successfully.")
}

// WithdrawQuotation marks a contractor's own bid as WITHDRAWN while the tender is open and notifies the owner.
func WithdrawQuotation(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	var q models.VendorQuotation
	if err := config.DB.First(&q, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}
	if q.SubmittedByUserID == nil || *q.SubmittedByUserID != userID {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "You can only withdraw your own quotations.")
	}
	var proj models.ProcurementProject
	if err := config.DB.First(&proj, q.ProcurementProjectID).Error; err != nil {
		return apperrors.NotFound("Tender not found.")
	}
	if appErr := enforceTenderAcceptsSubmissions(&proj, time.Now().UTC()); appErr != nil {
		return appErr
	}
	if q.BidStatus == models.QuotationStatusWithdrawn {
		return apperrors.BadRequest("Quotation is already withdrawn.")
	}
	var createdNotif *models.Notification
	var withdrawAtomicErr *apperrors.AppError
	txErr := config.DB.Transaction(func(tx *gorm.DB) error {
		var freshProj models.ProcurementProject
		if err := tx.First(&freshProj, proj.ID).Error; err != nil {
			return err
		}
		if appErr := enforceTenderAcceptsSubmissions(&freshProj, time.Now().UTC()); appErr != nil {
			withdrawAtomicErr = appErr
			return appErr
		}
		if err := tx.Model(&q).Update("bid_status", models.QuotationStatusWithdrawn).Error; err != nil {
			return err
		}
		if freshProj.OwnerID != nil && *freshProj.OwnerID != 0 {
			n := models.Notification{
				UserID:      *freshProj.OwnerID,
				ProjectID:   &freshProj.ID,
				QuotationID: &q.ID,
				Type:        "QUOTATION_WITHDRAWN",
				Title:       fmt.Sprintf("Bid withdrawn in %s", projectLabel(&freshProj)),
				Body:        fmt.Sprintf("%s withdrew quotation %s.", q.VendorName, q.QuotationID),
				Link:        fmt.Sprintf("/workspace/%d", freshProj.ID),
			}
			if err := tx.Create(&n).Error; err == nil {
				createdNotif = &n
			}
		}
		return nil
	})
	if withdrawAtomicErr != nil {
		return withdrawAtomicErr
	}
	if txErr != nil {
		return apperrors.Internal("Failed to withdraw quotation.", txErr)
	}
	services.InvalidateMatrixCache(proj.ID)
	RecordProjectActivity(config.DB, proj.ID, models.ActivityBidDeleted, &q.ID, q.VendorName, userID, role,
		fmt.Sprintf("Contractor withdrew bid %s.", q.QuotationID))
	if createdNotif != nil {
		services.DefaultNotificationBroker.Publish(*createdNotif)
	}
	q.BidStatus = models.QuotationStatusWithdrawn
	return apperrors.WriteSuccess(c, fiber.StatusOK, q, "Quotation withdrawn.")
}

// GetQuotationReceipt returns a verifiable submission receipt with SHA-256 fingerprint.
func GetQuotationReceipt(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	var q models.VendorQuotation
	if err := config.DB.Preload("QuotationItems").First(&q, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}
	isSubmitter := q.SubmittedByUserID != nil && *q.SubmittedByUserID == userID
	if !isSubmitter {
		if _, err := services.LoadProjectForUser(config.DB, userID, role, q.ProcurementProjectID, services.AccessOwnerOrAdmin); err != nil {
			return err
		}
	}
	sha := q.ReceiptSHA256
	if sha == "" {
		sha = q.DocumentHashSHA256
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"quotation_id":     q.QuotationID,
		"vendor_name":      q.VendorName,
		"project_id":       q.ProcurementProjectID,
		"version":          max(1, q.Version),
		"bid_status":       q.BidStatus,
		"submitted_at":     q.SubmissionDate,
		"line_count":       len(q.QuotationItems),
		"total_minor":      q.TotalQuotedAmount,
		"validity_days":    q.ValidityDays,
		"delivery_days":    q.DeliveryDays,
		"receipt_sha256":   sha,
		"generated_at_utc": time.Now().UTC(),
	}, "Submission receipt retrieved.")
}
