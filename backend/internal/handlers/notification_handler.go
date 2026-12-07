package handlers

import (
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
)

func CreateNotification(userID uint, title, msg, notifType, linkPath string) {
	if config.DB == nil || userID == 0 {
		return
	}
	t := strings.TrimSpace(notifType)
	if t == "" {
		t = "info"
	}
	n := models.Notification{
		UserID:   userID,
		Title:    strings.TrimSpace(title),
		Message:  strings.TrimSpace(msg),
		Type:     t,
		LinkPath: strings.TrimSpace(linkPath),
		IsRead:   false,
	}
	_ = config.DB.Create(&n).Error
}

func GetNotifications(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	var items []models.Notification
	if err := config.DB.Where("user_id = ?", userID).Order("created_at desc").Limit(50).Find(&items).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	var unreadCount int64
	_ = config.DB.Model(&models.Notification{}).Where("user_id = ? AND is_read = ?", userID, false).Count(&unreadCount).Error

	return apperrors.WriteList(
		c,
		fiber.StatusOK,
		items,
		fiber.Map{"unread_count": unreadCount, "total": len(items)},
		"Notifications retrieved successfully.",
	)
}

func MarkNotificationRead(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var item models.Notification
	if err := config.DB.Where("id = ? AND user_id = ?", uint(id), userID).First(&item).Error; err != nil {
		return apperrors.NotFound("Notification not found.")
	}
	if err := config.DB.Model(&item).Update("is_read", true).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	item.IsRead = true
	return apperrors.WriteSuccess(c, fiber.StatusOK, item, "Notification marked as read.")
}

func MarkAllNotificationsRead(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if err := config.DB.Model(&models.Notification{}).
		Where("user_id = ? AND is_read = ?", userID, false).
		Update("is_read", true).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, nil, "All notifications marked as read.")
}
