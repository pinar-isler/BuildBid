package handlers

import (
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// VerifyReconciliationRequest defines the human-in-the-loop verification action payload.
type VerifyReconciliationRequest struct {
	Action          string `json:"action"` // "approve", "override", or "discard"
	MasterBOQItemID *uint  `json:"master_boq_item_id"`
}

// GetReconciliationsByQuotation returns quotation items, reconciliation records, and project BOQ items.
func GetReconciliationsByQuotation(c *fiber.Ctx) error {
	quotationID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		First(&quotation, uint(quotationID)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var boqItems []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", project.ID).Find(&boqItems).Error; err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"quotation":        quotation,
		"master_boq_items": boqItems,
	}, messages.MsgReconcileRetrieved)
}

// RunReconciliation executes automated matching for a quotation against its project's Master BOQ.
func RunReconciliation(c *fiber.Ctx) error {
	quotationID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := config.DB.Preload("QuotationItems.ReconciliationRecord").First(&quotation, uint(quotationID)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	if len(quotation.QuotationItems) == 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	var boqItems []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", project.ID).Find(&boqItems).Error; err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}
	if len(boqItems) == 0 {
		return apperrors.BadRequest(messages.ErrNoBOQItems)
	}

	records, err := services.ReconcileWithValidationMatcher(quotation.QuotationItems, boqItems)
	if err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		toUpsert := make([]models.ReconciliationRecord, 0, len(records))
		for i := range records {
			if records[i].IsHumanVerified {
				continue
			}
			toUpsert = append(toUpsert, records[i])
		}
		if len(toUpsert) > 0 {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "quotation_item_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"master_boq_item_id", "reconciliation_id", "confidence_score", "match_status", "is_human_verified", "deleted_at"}),
			}).CreateInBatches(&toUpsert, 100).Error; err != nil {
				return err
			}
		}
		if strings.EqualFold(quotation.ExtractionStatus, "Pending") {
			if err := tx.Model(&models.VendorQuotation{}).
				Where("id = ?", quotation.ID).
				Update("extraction_status", "Completed").Error; err != nil {
				return err
			}
		}
		return nil
	})

	if err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}

	qid := quotation.ID
	RecordProjectActivity(config.DB, project.ID, models.ActivitySmartMatch, &qid, quotation.VendorName, userID, role,
		"Smart Match executed on quotation from "+quotation.VendorName+".")

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"quotation_id": quotation.ID,
		"reconciled":   len(records),
		"records":      records,
	}, messages.MsgReconcileCompleted)
}

// RunProjectSmartMatch runs Smart Match across ALL quotations in a project in a single click.
func RunProjectSmartMatch(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var boqItems []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", project.ID).Order("id ASC").Find(&boqItems).Error; err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}
	if len(boqItems) == 0 {
		return apperrors.BadRequest(messages.ErrNoBOQItems)
	}

	var quotations []models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		Where("procurement_project_id = ?", project.ID).
		Order("created_at DESC, id DESC").
		Find(&quotations).Error; err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}
	if len(quotations) == 0 {
		return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
			"project_id":            project.ID,
			"quotations_processed":  0,
			"items_matched":         0,
			"items_pending_review":  0,
			"items_unmatched":       0,
			"total_records_updated": 0,
		}, "No quotations found to match.")
	}

	allToUpsert := make([]models.ReconciliationRecord, 0)
	pendingQuotationIDs := make([]uint, 0)
	processedQuotations := 0
	matchedCount := 0
	pendingReviewCount := 0
	unmatchedCount := 0

	for _, q := range quotations {
		if len(q.QuotationItems) == 0 {
			continue
		}
		records, recErr := services.ReconcileWithValidationMatcher(q.QuotationItems, boqItems)
		if recErr != nil {
			return apperrors.Internal(messages.ErrReconcileFailed, recErr)
		}
		processedQuotations++
		for _, rec := range records {
			switch rec.MatchStatus {
			case "AutoMatched", "HumanApproved", "ManuallyOverridden":
				matchedCount++
			case "PendingReview":
				pendingReviewCount++
			default:
				unmatchedCount++
			}
			if !rec.IsHumanVerified {
				allToUpsert = append(allToUpsert, rec)
			}
		}
		if strings.EqualFold(q.ExtractionStatus, "Pending") {
			pendingQuotationIDs = append(pendingQuotationIDs, q.ID)
		}
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		if len(allToUpsert) > 0 {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "quotation_item_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"master_boq_item_id", "reconciliation_id", "confidence_score", "match_status", "is_human_verified", "deleted_at"}),
			}).CreateInBatches(&allToUpsert, 100).Error; err != nil {
				return err
			}
		}
		if len(pendingQuotationIDs) > 0 {
			if err := tx.Model(&models.VendorQuotation{}).
				Where("id IN ?", pendingQuotationIDs).
				Update("extraction_status", "Completed").Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}

	RecordProjectActivity(config.DB, project.ID, models.ActivitySmartMatch, nil, "All Bids", userID, role,
		"Smart Match completed for "+strconv.Itoa(processedQuotations)+" bid(s): "+
			strconv.Itoa(matchedCount)+" matched, "+
			strconv.Itoa(pendingReviewCount)+" pending review, "+
			strconv.Itoa(unmatchedCount)+" unmatched.")

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"project_id":            project.ID,
		"quotations_processed":  processedQuotations,
		"items_matched":         matchedCount,
		"items_pending_review":  pendingReviewCount,
		"items_unmatched":       unmatchedCount,
		"total_records_updated": len(allToUpsert),
	}, "Smart Match completed for all bids.")
}

// VerifyReconciliation applies a human approval, override, or discard decision to a match record.
func VerifyReconciliation(c *fiber.Ctx) error {
	recID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var req VerifyReconciliationRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	var record models.ReconciliationRecord
	if err := config.DB.First(&record, uint(recID)).Error; err != nil {
		return apperrors.NotFound(messages.ErrMatchNotFound)
	}

	var qItem models.QuotationItem
	if err := config.DB.First(&qItem, record.QuotationItemID).Error; err != nil {
		return apperrors.NotFound(messages.ErrMatchNotFound)
	}

	var quotation models.VendorQuotation
	if err := config.DB.First(&quotation, qItem.VendorQuotationID).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "approve":
		record.MatchStatus = "HumanApproved"
		record.IsHumanVerified = true
	case "override":
		if req.MasterBOQItemID == nil || *req.MasterBOQItemID == 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed)
		}
		var boqItem models.MasterBOQItem
		if err := config.DB.
			Where("id = ? AND procurement_project_id = ?", *req.MasterBOQItemID, project.ID).
			First(&boqItem).Error; err != nil {
			return apperrors.BadRequest("Target Master BOQ item does not belong to this tender.")
		}
		record.MasterBOQItemID = boqItem.ID
		record.ConfidenceScore = 100.0
		record.MatchStatus = "ManuallyOverridden"
		record.IsHumanVerified = true
	case "discard":
		record.MatchStatus = "DiscardedOrUncataloged"
		record.IsHumanVerified = true
	default:
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	if err := config.DB.Save(&record).Error; err != nil {
		return apperrors.Internal(messages.ErrMatchUpdateFailed, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, record, messages.MsgMatchUpdated)
}

// BulkVerifyReconciliationsRequest defines the payload for approving or discarding all items in a quotation.
type BulkVerifyReconciliationsRequest struct {
	Action string `json:"action"` // "approve_all" or "discard_all"
}

// BulkVerifyReconciliations applies approve or discard to all reconciliation records of a quotation in one transaction.
func BulkVerifyReconciliations(c *fiber.Ctx) error {
	return bulkVerifyReconciliationsWithDB(config.DB, c)
}

func bulkVerifyReconciliationsWithDB(db *gorm.DB, c *fiber.Ctx) error {
	quotationID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || quotationID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var req BulkVerifyReconciliationsRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	var quotation models.VendorQuotation
	if err := db.Select("id, procurement_project_id").First(&quotation, uint(quotationID)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	if _, err := services.LoadProjectForUser(db, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin); err != nil {
		return err
	}

	var nextStatus string
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "approve_all", "approve":
		nextStatus = "HumanApproved"
	case "discard_all", "discard":
		nextStatus = "DiscardedOrUncataloged"
	default:
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	var itemIDs []uint
	if err := db.Model(&models.QuotationItem{}).
		Where("vendor_quotation_id = ?", quotation.ID).
		Pluck("id", &itemIDs).Error; err != nil {
		return apperrors.Internal(messages.ErrMatchUpdateFailed, err)
	}
	if len(itemIDs) == 0 {
		return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"updated": 0, "status": nextStatus}, messages.MsgMatchUpdated)
	}

	var updated int64
	err = db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.ReconciliationRecord{}).
			Where("quotation_item_id IN ?", itemIDs).
			Updates(map[string]any{
				"match_status":      nextStatus,
				"is_human_verified": true,
			})
		if res.Error != nil {
			return res.Error
		}
		updated = res.RowsAffected
		return nil
	})
	if err != nil {
		return apperrors.Internal(messages.ErrMatchUpdateFailed, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"quotation_id": quotation.ID,
		"updated":      updated,
		"status":       nextStatus,
	}, messages.MsgMatchUpdated)
}
