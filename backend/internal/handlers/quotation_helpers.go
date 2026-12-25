package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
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

// uniqueQuotationCode guarantees a unique quotation_id across active, withdrawn, and soft-deleted rows
// so re-uploading a previously deleted or withdrawn quotation document never fails with a unique constraint error.
func uniqueQuotationCode(tx *gorm.DB, baseCode string) string {
	candidate := baseCode
	for attempt := 0; attempt < 6; attempt++ {
		var count int64
		if err := tx.Unscoped().Model(&models.VendorQuotation{}).
			Where("quotation_id = ?", candidate).
			Count(&count).Error; err != nil || count == 0 {
			return candidate
		}
		var rnd [3]byte
		_, _ = rand.Read(rnd[:])
		candidate = fmt.Sprintf("%s-%s", baseCode, hex.EncodeToString(rnd[:]))
	}
	return fmt.Sprintf("%s-%d", baseCode, time.Now().UTC().UnixNano()%1_000_000)
}

func enforceTenderAcceptsSubmissions(project *models.ProcurementProject, now time.Time) *apperrors.AppError {
	ok, code := services.TenderAcceptsSubmissions(project, now)
	if ok {
		return nil
	}
	msg := messages.ErrTenderNotOpen
	if code == apperrors.CodeDeadlinePassed {
		msg = messages.ErrDeadlinePassed
	}
	return apperrors.New(fiber.StatusConflict, code, msg)
}

func parseSubmissionTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Now().UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

func normalizeExtractionStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "needsreview", "needs_review", "pending_review", "pendingreview":
		return "NeedsReview"
	default:
		return "Completed"
	}
}

func checkContractorQuotationCap(projectID uint, userID uint) *apperrors.AppError {
	capLimit := defaultMaxQuotationsPerContractor
	if raw := strings.TrimSpace(os.Getenv("MAX_QUOTATIONS_PER_CONTRACTOR")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			capLimit = parsed
		}
	}

	var count int64
	if err := config.DB.Model(&models.VendorQuotation{}).
		Where("procurement_project_id = ? AND submitted_by_user_id = ?", projectID, userID).
		Count(&count).Error; err != nil {
		return apperrors.Internal("Failed to check quotation submission limit", err)
	}
	if int(count) >= capLimit {
		return apperrors.New(
			fiber.StatusConflict,
			"QUOTATION_LIMIT_REACHED",
			"Maximum number of quotations for this tender has been reached",
		)
	}
	return nil
}

func ensureOwnerNotificationForQuotation(
	project *models.ProcurementProject,
	quotation *models.VendorQuotation,
) error {
	if project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID == 0 {
		return nil
	}

	var existingCount int64
	if err := config.DB.Model(&models.Notification{}).
		Where("user_id = ? AND quotation_id = ?", *project.OwnerID, quotation.ID).
		Count(&existingCount).Error; err != nil {
		return err
	}
	if existingCount > 0 {
		return nil
	}

	if err := config.DB.Transaction(func(tx *gorm.DB) error {
		return CreateQuotationNotificationsInTx(tx, project, quotation)
	}); err != nil {
		return err
	}
	PublishQuotationNotifications(project, quotation)
	return nil
}

// autoReconcileOwnerQuotationInTx runs fuzzy BOQ matching automatically when the tender owner submits a quotation.
func autoReconcileOwnerQuotationInTx(
	tx *gorm.DB,
	project *models.ProcurementProject,
	quotation *models.VendorQuotation,
	userID uint,
	role string,
) (int, error) {
	if project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID != userID || role == models.RoleContractor {
		return 0, nil
	}
	if len(quotation.QuotationItems) == 0 {
		return 0, nil
	}

	var boqItems []models.MasterBOQItem
	if err := tx.Where("procurement_project_id = ?", project.ID).Find(&boqItems).Error; err != nil {
		return 0, err
	}
	if len(boqItems) == 0 {
		return 0, nil
	}

	records, err := services.ReconcileWithValidationMatcher(quotation.QuotationItems, boqItems)
	if err != nil {
		return 0, err
	}

	itemIDs := make([]uint, 0, len(records))
	for i := range records {
		itemIDs = append(itemIDs, records[i].QuotationItemID)
	}
	humanVerified, err := services.FilterHumanVerifiedItemIDs(tx, itemIDs)
	if err != nil {
		return 0, err
	}

	toSave := make([]models.ReconciliationRecord, 0, len(records))
	for i := range records {
		if records[i].IsHumanVerified || humanVerified[records[i].QuotationItemID] {
			continue
		}
		toSave = append(toSave, records[i])
	}

	if len(toSave) > 0 {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "quotation_item_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"master_boq_item_id", "reconciliation_id", "confidence_score", "match_status", "is_human_verified", "deleted_at"}),
		}).CreateInBatches(&toSave, 100).Error; err != nil {
			return 0, err
		}
	}

	recByItemID := make(map[uint]*models.ReconciliationRecord, len(toSave))
	for i := range toSave {
		recCopy := toSave[i]
		recByItemID[toSave[i].QuotationItemID] = &recCopy
	}
	reconciledCount := len(toSave)

	for i := range quotation.QuotationItems {
		if rec, ok := recByItemID[quotation.QuotationItems[i].ID]; ok {
			quotation.QuotationItems[i].ReconciliationRecord = rec
		}
	}

	return reconciledCount, nil
}
