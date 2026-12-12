package handlers

import (
	"fmt"
	"strconv"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type NotificationHandler struct {
	db *gorm.DB
}

func NewNotificationHandler(db *gorm.DB) *NotificationHandler {
	return &NotificationHandler{db: db}
}

// CreateQuotationNotificationsInTx inserts owner alerts inside the same transaction
// that persists a contractor's quotation.
func CreateQuotationNotificationsInTx(
	tx *gorm.DB,
	project *models.ProcurementProject,
	quotation *models.VendorQuotation,
) error {
	if tx == nil || project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID == 0 {
		return nil
	}

	now := time.Now().UTC()
	ownerID := *project.OwnerID
	projectID := project.ID
	quotationID := quotation.ID

	submitted := models.Notification{
		UserID:      ownerID,
		ProjectID:   &projectID,
		QuotationID: &quotationID,
		Type:        models.NotificationQuotationSubmitted,
		Title:       "New quotation received",
		Body:        fmt.Sprintf("%s submitted a quotation for tender %s.", quotation.VendorName, project.ProjectID),
		Link:        fmt.Sprintf("/workspace/%d", project.ID),
		IsRead:      false,
		CreatedAt:   now,
	}
	if err := tx.Create(&submitted).Error; err != nil {
		return err
	}

	if quotation.ExtractionStatus == "NeedsReview" {
		needsReview := models.Notification{
			UserID:      ownerID,
			ProjectID:   &projectID,
			QuotationID: &quotationID,
			Type:        models.NotificationQuotationNeedsReview,
			Title:       "Quotation needs review",
			Body:        fmt.Sprintf("Extraction for %s on tender %s requires manual review.", quotation.VendorName, project.ProjectID),
			Link:        fmt.Sprintf("/reconcile/%d", quotation.ID),
			IsRead:      false,
			CreatedAt:   now,
		}
		if err := tx.Create(&needsReview).Error; err != nil {
			return err
		}
	}

	return nil
}

func (h *NotificationHandler) List(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": fiber.Map{"code": "AUTH_REQUIRED", "message": "Authentication required."},
		})
	}

	var items []models.Notification
	if err := h.db.Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").
		Limit(50).
		Find(&items).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "Failed to load notifications."},
		})
	}

	return c.JSON(fiber.Map{"data": items, "message": "OK"})
}

func (h *NotificationHandler) MarkRead(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": fiber.Map{"code": "AUTH_REQUIRED", "message": "Authentication required."},
		})
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fiber.Map{"code": "INVALID_ID", "message": "Invalid notification ID."},
		})
	}

	now := time.Now().UTC()
	res := h.db.Model(&models.Notification{}).
		Where("id = ? AND user_id = ?", uint(id), userID).
		Updates(map[string]any{"is_read": true, "read_at": &now})
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "Failed to update notification."},
		})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": fiber.Map{"code": "NOT_FOUND", "message": "Notification not found."},
		})
	}

	return c.JSON(fiber.Map{"data": fiber.Map{"id": id, "is_read": true}, "message": "Notification marked as read."})
}

func (h *NotificationHandler) GetUnreadCount(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": fiber.Map{"code": "AUTH_REQUIRED", "message": "Authentication required."},
		})
	}

	var count int64
	if err := h.db.Model(&models.Notification{}).
		Where("user_id = ? AND is_read = ?", userID, false).
		Count(&count).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "Failed to load unread count."},
		})
	}

	return c.JSON(fiber.Map{"data": fiber.Map{"unread_count": count}, "message": "OK"})
}

func (h *NotificationHandler) GetProjectsUnreadSummary(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": fiber.Map{"code": "AUTH_REQUIRED", "message": "Authentication required."},
		})
	}

	type row struct {
		ProjectID uint
		Count     int64
	}
	var rows []row
	if err := h.db.Model(&models.Notification{}).
		Select("project_id, COUNT(*) AS count").
		Where("user_id = ? AND is_read = ? AND project_id IS NOT NULL", userID, false).
		Group("project_id").
		Scan(&rows).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "Failed to load unread summary."},
		})
	}

	counts := make(map[string]int64, len(rows))
	for _, r := range rows {
		counts[strconv.FormatUint(uint64(r.ProjectID), 10)] = r.Count
	}

	return c.JSON(fiber.Map{"data": fiber.Map{"counts": counts}, "message": "OK"})
}

func CreateNotification(
	userID uint,
	title string,
	body string,
	notifType models.NotificationType,
	link string,
) {
	if userID == 0 || config.DB == nil {
		return
	}

	notif := models.Notification{
		UserID:    userID,
		Type:      notifType,
		Title:     title,
		Body:      body,
		Link:      link,
		IsRead:    false,
		CreatedAt: time.Now().UTC(),
	}
	_ = config.DB.Create(&notif).Error
}

func (h *NotificationHandler) MarkProjectNotificationsRead(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": fiber.Map{"code": "AUTH_REQUIRED", "message": "Authentication required."},
		})
	}

	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fiber.Map{"code": "INVALID_ID", "message": "Invalid project ID."},
		})
	}

	now := time.Now().UTC()
	res := h.db.Model(&models.Notification{}).
		Where("user_id = ? AND project_id = ? AND is_read = ?", userID, uint(projectID), false).
		Updates(map[string]any{"is_read": true, "read_at": &now})
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "Failed to mark project notifications as read."},
		})
	}

	return c.JSON(fiber.Map{
		"data":    fiber.Map{"updated": res.RowsAffected},
		"message": "Notifications marked as read.",
	})
}
func (h *NotificationHandler) MarkAllRead(c *fiber.Ctx) error {
	userID, ok := c.Locals("user_id").(uint)
	if !ok || userID == 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": fiber.Map{"code": "AUTH_REQUIRED", "message": "Authentication required."},
		})
	}

	now := time.Now().UTC()
	res := h.db.Model(&models.Notification{}).
		Where("user_id = ? AND is_read = ?", userID, false).
		Updates(map[string]any{"is_read": true, "read_at": &now})
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "Failed to mark notifications as read."},
		})
	}

	return c.JSON(fiber.Map{
		"data":    fiber.Map{"updated": res.RowsAffected},
		"message": "All notifications marked as read.",
	})
}
