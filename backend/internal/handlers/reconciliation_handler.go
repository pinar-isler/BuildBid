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

// GetReconciliationsByQuotation returns quotation items, reconciliation records, and project BOQ items in 3 bounded queries.
func GetReconciliationsByQuotation(c *fiber.Ctx) error {
	quotationID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)

	// Query 1: Load quotation and verify ownership/admin in one query.
	db := config.DB.WithContext(c.UserContext())
	type quotationWithOwner struct {
		models.VendorQuotation
		ProjectOwnerID *uint `gorm:"column:project_owner_id"`
	}
	var qRow quotationWithOwner
	if err := db.Table("vendor_quotations AS vq").
		Select("vq.*, p.owner_id AS project_owner_id").
		Joins("JOIN procurement_projects AS p ON p.id = vq.procurement_project_id AND p.deleted_at IS NULL").
		Where("vq.id = ? AND vq.deleted_at IS NULL", uint(quotationID)).
		Scan(&qRow).Error; err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}
	if qRow.ID == 0 {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}
	if strings.ToUpper(strings.TrimSpace(role)) != models.RoleAdmin {
		if qRow.ProjectOwnerID == nil || *qRow.ProjectOwnerID != userID {
			return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
		}
	}
	quotation := qRow.VendorQuotation

	// Query 2: Load quotation items, reconciliation records, and matched BOQ labels in a single LEFT JOIN (PERF #7).
	type itemWithRec struct {
		ID                 uint    `gorm:"column:id"`
		VendorQuotationID  uint    `gorm:"column:vendor_quotation_id"`
		QuoteItemID        string  `gorm:"column:quote_item_id"`
		RawDescription     string  `gorm:"column:raw_description"`
		Quantity           float64 `gorm:"column:quantity"`
		UnitOfMeasure      string  `gorm:"column:unit_of_measure"`
		QuotedUnitPrice    int64   `gorm:"column:quoted_unit_price"`
		IsTaxIncluded      bool    `gorm:"column:is_tax_included"`
		RecID              *uint   `gorm:"column:rec_id"`
		ReconciliationID   string  `gorm:"column:reconciliation_id"`
		MasterBOQItemID    *uint   `gorm:"column:master_boq_item_id"`
		ConfidenceScore    float64 `gorm:"column:confidence_score"`
		MatchStatus        string  `gorm:"column:match_status"`
		IsHumanVerified    bool    `gorm:"column:is_human_verified"`
		RecQuotationItemID uint    `gorm:"column:rec_quotation_item_id"`
		MatchedBOQCode     string  `gorm:"column:matched_boq_code"`
		MatchedBOQDesc     string  `gorm:"column:matched_boq_description"`
		MatchedBOQUnit     string  `gorm:"column:matched_boq_unit"`
	}
	var joined []itemWithRec
	if err := db.Table("quotation_items AS qi").
		Select(`qi.id, qi.vendor_quotation_id, qi.quote_item_id, qi.raw_description, qi.quantity, qi.unit_of_measure, qi.quoted_unit_price, qi.is_tax_included,
			rr.id AS rec_id, rr.reconciliation_id, rr.master_boq_item_id, rr.confidence_score, rr.match_status, rr.is_human_verified, rr.quotation_item_id AS rec_quotation_item_id,
			COALESCE(mb.item_code, '') AS matched_boq_code, COALESCE(mb.description, '') AS matched_boq_description, COALESCE(mb.unit_of_measure, '') AS matched_boq_unit`).
		Joins("LEFT JOIN reconciliation_records AS rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
		Joins("LEFT JOIN master_boq_items AS mb ON mb.id = rr.master_boq_item_id AND mb.deleted_at IS NULL").
		Where("qi.vendor_quotation_id = ? AND qi.deleted_at IS NULL", quotation.ID).
		Order("qi.id ASC").
		Scan(&joined).Error; err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}
	quotation.QuotationItems = make([]models.QuotationItem, 0, len(joined))
	for _, r := range joined {
		item := models.QuotationItem{
			ID:                r.ID,
			VendorQuotationID: r.VendorQuotationID,
			QuoteItemID:       r.QuoteItemID,
			RawDescription:    r.RawDescription,
			Quantity:          r.Quantity,
			UnitOfMeasure:     r.UnitOfMeasure,
			QuotedUnitPrice:   r.QuotedUnitPrice,
			IsTaxIncluded:     r.IsTaxIncluded,
		}
		if r.RecID != nil {
			var boqID uint
			if r.MasterBOQItemID != nil {
				boqID = *r.MasterBOQItemID
			}
			item.ReconciliationRecord = &models.ReconciliationRecord{
				ID:                    *r.RecID,
				ReconciliationID:      r.ReconciliationID,
				QuotationItemID:       r.RecQuotationItemID,
				MasterBOQItemID:       boqID,
				ConfidenceScore:       r.ConfidenceScore,
				MatchStatus:           r.MatchStatus,
				IsHumanVerified:       r.IsHumanVerified,
				MatchedBOQCode:        r.MatchedBOQCode,
				MatchedBOQDescription: r.MatchedBOQDesc,
				MatchedBOQUnit:        r.MatchedBOQUnit,
			}
		}
		quotation.QuotationItems = append(quotation.QuotationItems, item)
	}

	// Query 3: Load Master BOQ items for the project (skippable via ?include_boq=false).
	var boqItems []models.MasterBOQItem
	if !strings.EqualFold(strings.TrimSpace(c.Query("include_boq")), "false") {
		if err := db.Select("id, procurement_project_id, item_code, description, unit_of_measure, estimated_quantity, estimated_unit_price").
			Where("procurement_project_id = ?", quotation.ProcurementProjectID).Order("id ASC").Find(&boqItems).Error; err != nil {
			return apperrors.Internal(messages.ErrReconcileFailed, err)
		}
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
	services.InvalidateMatrixCache(project.ID)
	services.InvalidateMatrixCache(quotation.ProcurementProjectID)

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		itemIDs := make([]uint, 0, len(records))
		for i := range records {
			itemIDs = append(itemIDs, records[i].QuotationItemID)
		}
		humanVerified, err := services.FilterHumanVerifiedItemIDs(tx, itemIDs)
		if err != nil {
			return err
		}

		toUpsert := make([]models.ReconciliationRecord, 0, len(records))
		for i := range records {
			if records[i].IsHumanVerified || humanVerified[records[i].QuotationItemID] {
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
	services.InvalidateMatrixCache(project.ID)
	services.InvalidateMatrixCache(quotation.ProcurementProjectID)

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
	services.InvalidateMatrixCache(project.ID)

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

	userID, role := currentActor(c)
	record, appErr := services.ApplyReconciliationAction(config.DB, uint(recID), req.Action, req.MasterBOQItemID, userID, role)
	if appErr != nil {
		return appErr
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

	var recIDs []uint
	if err := db.Model(&models.ReconciliationRecord{}).
		Where("quotation_item_id IN ?", itemIDs).
		Pluck("id", &recIDs).Error; err != nil {
		return apperrors.Internal(messages.ErrMatchUpdateFailed, err)
	}

	singleAction := "approve"
	if nextStatus == "DiscardedOrUncataloged" {
		singleAction = "discard"
	}

	var updated int64
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, rid := range recIDs {
			if _, appErr := services.ApplyReconciliationAction(tx, rid, singleAction, nil, userID, role); appErr != nil {
				return appErr
			}
			updated++
		}
		return nil
	})
	if err != nil {
		if appErr, ok := err.(*apperrors.AppError); ok {
			return appErr
		}
		return apperrors.Internal(messages.ErrMatchUpdateFailed, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"quotation_id": quotation.ID,
		"updated":      updated,
		"status":       nextStatus,
	}, messages.MsgMatchUpdated)
}
