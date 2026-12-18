package services

import (
	"strings"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"

	"gorm.io/gorm"
)

// FilterHumanVerifiedItemIDs returns the subset of quotation_item IDs that already have
// an existing human-verified reconciliation record so automatic matching never overwrites them.
func FilterHumanVerifiedItemIDs(db *gorm.DB, itemIDs []uint) (map[uint]bool, error) {
	verified := make(map[uint]bool)
	if db == nil || len(itemIDs) == 0 {
		return verified, nil
	}
	var ids []uint
	if err := db.Model(&models.ReconciliationRecord{}).
		Where("quotation_item_id IN ? AND is_human_verified = ?", itemIDs, true).
		Pluck("quotation_item_id", &ids).Error; err != nil {
		return nil, err
	}
	for _, id := range ids {
		verified[id] = true
	}
	return verified, nil
}

// ApplyReconciliationAction validates ownership and applies approve, override, or discard
// to a single ReconciliationRecord. Shared by VerifyReconciliation, BulkVerifyReconciliations,
// and POST /review-queue/actions.
func ApplyReconciliationAction(
	db *gorm.DB,
	reconciliationID uint,
	action string,
	masterBOQItemID *uint,
	userID uint,
	role string,
) (*models.ReconciliationRecord, *apperrors.AppError) {
	if reconciliationID == 0 {
		return nil, apperrors.BadRequest(messages.ErrInvalidID)
	}

	var record models.ReconciliationRecord
	if err := db.First(&record, reconciliationID).Error; err != nil {
		return nil, apperrors.NotFound(messages.ErrMatchNotFound)
	}

	var qItem models.QuotationItem
	if err := db.First(&qItem, record.QuotationItemID).Error; err != nil {
		return nil, apperrors.NotFound(messages.ErrMatchNotFound)
	}

	var quotation models.VendorQuotation
	if err := db.Select("id, procurement_project_id").First(&quotation, qItem.VendorQuotationID).Error; err != nil {
		return nil, apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	project, loadErr := LoadProjectForUser(db, userID, role, quotation.ProcurementProjectID, AccessOwnerOrAdmin)
	if loadErr != nil {
		if appErr, ok := loadErr.(*apperrors.AppError); ok {
			return nil, appErr
		}
		return nil, apperrors.Internal(messages.ErrMatchUpdateFailed, loadErr)
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "approve":
		if record.MasterBOQItemID == 0 {
			return nil, apperrors.BadRequest("Cannot approve a match without a suggested Master BOQ item.")
		}
		record.MatchStatus = "HumanApproved"
		record.IsHumanVerified = true
	case "override":
		if masterBOQItemID == nil || *masterBOQItemID == 0 {
			return nil, apperrors.BadRequest(messages.ErrValidationFailed)
		}
		var boqItem models.MasterBOQItem
		if err := db.
			Where("id = ? AND procurement_project_id = ?", *masterBOQItemID, project.ID).
			First(&boqItem).Error; err != nil {
			return nil, apperrors.BadRequest("Target Master BOQ item does not belong to this tender.")
		}
		record.MasterBOQItemID = boqItem.ID
		record.ConfidenceScore = 100.0
		record.MatchStatus = "ManuallyOverridden"
		record.IsHumanVerified = true
	case "discard":
		record.MatchStatus = "DiscardedOrUncataloged"
		record.IsHumanVerified = true
	default:
		return nil, apperrors.BadRequest(messages.ErrValidationFailed)
	}

	if err := db.Save(&record).Error; err != nil {
		return nil, apperrors.Internal(messages.ErrMatchUpdateFailed, err)
	}
	InvalidateMatrixCache(quotation.ProcurementProjectID)

	return &record, nil
}
