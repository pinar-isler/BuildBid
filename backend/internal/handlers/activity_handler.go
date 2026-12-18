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
)

// RecordProjectActivity persists an audit log entry without blocking the primary operation on minor errors.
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
	if db == nil || projectID == 0 || action == "" {
		return
	}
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
	entry := models.ActivityLog{
		ProjectID:   projectID,
		Action:      action,
		QuotationID: quotationID,
		VendorName:  strings.TrimSpace(vendorName),
		ActorUserID: actorPtr,
		ActorName:   actorName,
		ActorRole:   strings.ToUpper(strings.TrimSpace(actorRole)),
		Summary:     strings.TrimSpace(summary),
	}
	_ = db.Create(&entry).Error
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
