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
		for i := range records {
			if records[i].IsHumanVerified {
				continue
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "quotation_item_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"master_boq_item_id", "reconciliation_id", "confidence_score", "match_status", "is_human_verified"}),
			}).Create(&records[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})

	if err != nil {
		return apperrors.Internal(messages.ErrReconcileFailed, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"quotation_id": quotation.ID,
		"reconciled":   len(records),
		"records":      records,
	}, messages.MsgReconcileCompleted)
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
