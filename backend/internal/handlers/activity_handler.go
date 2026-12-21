package handlers

import (
	"log"
	"regexp"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

var (
	activityElevenDigitRe = regexp.MustCompile(`\b[1-9][0-9]{10}\b`)
	activityBearerRe      = regexp.MustCompile(`(?i)(bearer\s+[A-Za-z0-9._-]+|sk-[A-Za-z0-9_-]{12,}|AIza[0-9A-Za-z_-]{20,})`)
)

// sanitizeActivitySummary ensures activity logs never store raw TCKN/national IDs or API/bearer tokens (SEC-03).
func sanitizeActivitySummary(summary string) string {
	cleaned := strings.TrimSpace(summary)
	cleaned = activityBearerRe.ReplaceAllString(cleaned, "[REDACTED]")
	cleaned = activityElevenDigitRe.ReplaceAllStringFunc(cleaned, func(raw string) string {
		return services.MaskNationalIDKVKK(raw)
	})
	return cleaned
}

func buildActivityEntry(
	db *gorm.DB,
	projectID uint,
	action string,
	quotationID *uint,
	vendorName string,
	actorID uint,
	actorRole string,
	summary string,
) models.ActivityLog {
	actorName := ""
	if actorID > 0 {
		var u models.User
		if err := db.Select("full_name, email").First(&u, actorID).Error; err == nil {
			actorName = strings.TrimSpace(u.FullName)
			if actorName == "" {
				actorName = strings.TrimSpace(u.Email)
			}
		}
	}
	var actorPtr *uint
	if actorID > 0 {
		idCopy := actorID
		actorPtr = &idCopy
	}
	return models.ActivityLog{
		ProjectID:   projectID,
		Action:      action,
		QuotationID: quotationID,
		VendorName:  strings.TrimSpace(vendorName),
		ActorUserID: actorPtr,
		ActorName:   actorName,
		ActorRole:   strings.ToUpper(strings.TrimSpace(actorRole)),
		Summary:     sanitizeActivitySummary(summary),
	}
}

// RecordProjectActivityInTx persists an audit log entry inside an active transaction and returns any DB error (SEC-03).
func RecordProjectActivityInTx(
	tx *gorm.DB,
	projectID uint,
	action string,
	quotationID *uint,
	vendorName string,
	actorID uint,
	actorRole string,
	summary string,
) error {
	if tx == nil || projectID == 0 || strings.TrimSpace(action) == "" {
		return nil
	}
	entry := buildActivityEntry(tx, projectID, action, quotationID, vendorName, actorID, actorRole, summary)
	if err := tx.Create(&entry).Error; err != nil {
		log.Printf("[activity_log] failed to persist tx audit entry (project=%d action=%s actor=%d): %v", projectID, action, actorID, err)
		return err
	}
	return nil
}

// RecordProjectActivity persists an audit log entry and logs any failure instead of silently discarding it (SEC-03).
func RecordProjectActivity(
	db *gorm.DB,
	projectID uint,
	action string,
	quotationID *uint,
	vendorName string,
	actorID uint,
	actorRole string,
	summary string,
) {
	if db == nil || projectID == 0 || strings.TrimSpace(action) == "" {
		return
	}
	entry := buildActivityEntry(db, projectID, action, quotationID, vendorName, actorID, actorRole, summary)
	if err := db.Create(&entry).Error; err != nil {
		log.Printf("[activity_log] failed to persist audit entry (project=%d action=%s actor=%d): %v", projectID, action, actorID, err)
	}
}

// GetProjectActivity returns tender activity logs (bids added, deleted, smart match runs) newest first.
func GetProjectActivity(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	limit := 100
	if l, parseErr := strconv.Atoi(strings.TrimSpace(c.Query("limit"))); parseErr == nil && l > 0 && l <= 200 {
		limit = l
	}

	var logs []models.ActivityLog
	if err := config.DB.
		Where("project_id = ?", project.ID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&logs).Error; err != nil {
		return apperrors.Internal("Failed to load activity log.", err)
	}

	return apperrors.WriteList(c, fiber.StatusOK, logs, fiber.Map{"total": len(logs)}, "Activity log retrieved.")
}
