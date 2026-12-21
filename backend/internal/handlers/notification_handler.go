package handlers

import (
	"bufio"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// NotificationHandler provides method-based access for existing handler tests and routes.
type NotificationHandler struct {
	db *gorm.DB
}

func NewNotificationHandler(db *gorm.DB) *NotificationHandler {
	return &NotificationHandler{db: db}
}

func (h *NotificationHandler) conn() *gorm.DB {
	if h != nil && h.db != nil {
		return h.db
	}
	return config.DB
}

func projectLabel(project *models.ProcurementProject) string {
	if project == nil {
		return "tender"
	}
	if title := strings.TrimSpace(project.Title); title != "" {
		return title
	}
	return fmt.Sprintf("project #%d", project.ID)
}

// CreateNotification creates a notification record using the 5-arg signature expected by project_handler.go.
func CreateNotification(
	userID uint,
	notifType string,
	title string,
	body string,
	link string,
) error {
	if userID == 0 {
		return nil
	}
	n := models.Notification{
		UserID: userID,
		Type:   notifType,
		Title:  title,
		Body:   body,
		Link:   link,
		IsRead: false,
	}
	if err := config.DB.Create(&n).Error; err != nil {
		return err
	}
	services.DefaultNotificationBroker.Publish(n)
	return nil
}

// PublishQuotationNotifications pushes committed quotation notifications to any live SSE stream for the tender owner.
func PublishQuotationNotifications(project *models.ProcurementProject, quotation *models.VendorQuotation) {
	if config.DB == nil || project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID == 0 {
		return
	}
	var items []models.Notification
	if err := config.DB.
		Where("user_id = ? AND quotation_id = ? AND is_read = ?", *project.OwnerID, quotation.ID, false).
		Order("id ASC").
		Find(&items).Error; err != nil {
		return
	}
	for _, item := range items {
		services.DefaultNotificationBroker.Publish(item)
	}
}

// CreateQuotationNotificationsInTx emits owner-only alerts inside the quotation DB transaction.
func CreateQuotationNotificationsInTx(
	tx *gorm.DB,
	project *models.ProcurementProject,
	quotation *models.VendorQuotation,
) error {
	if project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID == 0 {
		return nil
	}

	ownerID := *project.OwnerID
	projectID := project.ID
	quotationID := quotation.ID
	link := fmt.Sprintf("/workspace/%d", project.ID)
	label := projectLabel(project)

	submitted := models.Notification{
		UserID:      ownerID,
		ProjectID:   &projectID,
		QuotationID: &quotationID,
		Type:        models.NotificationQuotationSubmitted,
		Title:       "New quotation received",
		Body:        fmt.Sprintf("%s submitted a quotation for %s.", quotation.VendorName, label),
		Link:        link,
		IsRead:      false,
	}
	if err := tx.Create(&submitted).Error; err != nil {
		return err
	}

	if strings.EqualFold(quotation.ExtractionStatus, "NeedsReview") {
		needsReview := models.Notification{
			UserID:      ownerID,
			ProjectID:   &projectID,
			QuotationID: &quotationID,
			Type:        models.NotificationQuotationNeedsReview,
			Title:       "Quotation needs review",
			Body:        fmt.Sprintf("Extraction for %s in %s requires manual review.", quotation.VendorName, label),
			Link:        fmt.Sprintf("/review?quotation_id=%d", quotationID),
			IsRead:      false,
		}
		if err := tx.Create(&needsReview).Error; err != nil {
			return err
		}
	}

	return nil
}

// isProjectArchivedForNotifications reports whether a project is closed/awarded/soft-deleted.
func isProjectArchivedForNotifications(p models.ProcurementProject) bool {
	if p.DeletedAt.Valid {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(p.Status)) {
	case models.ProjectStatusClosed, models.ProjectStatusAwarded, "ARCHIVED", "COMPLETED", "CANCELLED":
		return true
	default:
		return false
	}
}

// archivedProjectIDs returns the set of project IDs that are closed, archived, completed, cancelled, or soft-deleted.
func archivedProjectIDs(db *gorm.DB) []uint {
	if db == nil {
		return nil
	}
	var projects []models.ProcurementProject
	if err := db.Unscoped().Select("id, status, deleted_at").Find(&projects).Error; err != nil {
		return nil
	}
	var ids []uint
	for _, p := range projects {
		if isProjectArchivedForNotifications(p) {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

func excludeArchivedChatNotifications(q *gorm.DB, db *gorm.DB) *gorm.DB {
	archived := archivedProjectIDs(db)
	if len(archived) == 0 {
		return q
	}
	return q.Where("NOT (type = ? AND project_id IN ?)", models.NotificationChatMessage, archived)
}

func getUnreadNotificationCountWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	var count int64
	q := excludeArchivedChatNotifications(
		db.Model(&models.Notification{}).Where("user_id = ? AND is_read = ?", userID, false),
		db,
	)
	if err := q.Count(&count).Error; err != nil {
		return apperrors.Internal("Failed to count unread notifications.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"unread_count": count}, "Unread count retrieved.")
}

func getProjectUnreadSummaryWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	type row struct {
		ProjectID uint  `gorm:"column:project_id"`
		Count     int64 `gorm:"column:count"`
	}
	var rows []row
	q := excludeArchivedChatNotifications(
		db.Model(&models.Notification{}).
			Select("project_id, COUNT(*) AS count").
			Where("user_id = ? AND is_read = ? AND project_id IS NOT NULL", userID, false),
		db,
	)
	if err := q.Group("project_id").Scan(&rows).Error; err != nil {
		return apperrors.Internal("Failed to load unread summary.", err)
	}

	summary := make(map[uint]int64, len(rows))
	for _, r := range rows {
		summary[r.ProjectID] = r.Count
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, summary, "Unread summary retrieved.")
}

func markProjectNotificationsReadWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	project, err := services.LoadProjectForUser(db, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	if err := db.Model(&models.Notification{}).
		Where("user_id = ? AND project_id = ? AND is_read = ?", userID, project.ID, false).
		Updates(map[string]any{"is_read": true, "read_at": &now}).Error; err != nil {
		return apperrors.Internal("Failed to mark notifications as read.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"project_id": project.ID}, "Notifications marked as read.")
}

func GetUnreadNotificationCount(c *fiber.Ctx) error {
	return getUnreadNotificationCountWithDB(config.DB.WithContext(c.UserContext()), c)
}

func GetProjectUnreadSummary(c *fiber.Ctx) error {
	return getProjectUnreadSummaryWithDB(config.DB.WithContext(c.UserContext()), c)
}

func MarkProjectNotificationsRead(c *fiber.Ctx) error {
	return markProjectNotificationsReadWithDB(config.DB.WithContext(c.UserContext()), c)
}

func (h *NotificationHandler) List(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	db := h.conn().WithContext(c.UserContext())
	var items []models.Notification
	listQ := excludeArchivedChatNotifications(
		db.Where("user_id = ?", userID),
		db,
	)
	if err := listQ.
		Order("created_at DESC, id DESC").
		Limit(50).
		Find(&items).Error; err != nil {
		return apperrors.Internal("Failed to list notifications.", err)
	}

	var unreadCount int64
	countQ := excludeArchivedChatNotifications(
		db.Model(&models.Notification{}).Where("user_id = ? AND is_read = ?", userID, false),
		db,
	)
	if err := countQ.Count(&unreadCount).Error; err != nil {
		return apperrors.Internal("Failed to count unread notifications.", err)
	}

	return apperrors.WriteList(c, fiber.StatusOK, items, fiber.Map{"unread_count": unreadCount}, "Notifications retrieved.")
}

// Stream pushes real-time notifications to the authenticated user over Server-Sent Events (SSE).
func (h *NotificationHandler) Stream(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	c.Set("Connection", "keep-alive")
	c.Set("X-Accel-Buffering", "no")

	ch, cleanup := services.DefaultNotificationBroker.Subscribe(userID)
	evCh, evCleanup := services.DefaultNotificationBroker.SubscribeEvents(userID)

	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		defer cleanup()
		defer evCleanup()

		_, _ = w.WriteString(": connected\n\n")
		if err := w.Flush(); err != nil {
			return
		}

		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case notif, ok := <-ch:
				if !ok {
					return
				}
				payload, err := json.Marshal(notif)
				if err != nil {
					continue
				}
				if _, err := fmt.Fprintf(w, "event: notification\ndata: %s\n\n", payload); err != nil {
					return
				}
				if err := w.Flush(); err != nil {
					return
				}
			case ev, ok := <-evCh:
				if !ok {
					return
				}
				payload, err := json.Marshal(ev.Data)
				if err != nil {
					continue
				}
				if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, payload); err != nil {
					return
				}
				if err := w.Flush(); err != nil {
					return
				}
			case <-ticker.C:
				if _, err := w.WriteString(": ping\n\n"); err != nil {
					return
				}
				if err := w.Flush(); err != nil {
					return
				}
			}
		}
	})

	return nil
}

func (h *NotificationHandler) GetUnreadCount(c *fiber.Ctx) error {
	return getUnreadNotificationCountWithDB(h.conn(), c)
}

func (h *NotificationHandler) GetProjectsUnreadSummary(c *fiber.Ctx) error {
	return getProjectUnreadSummaryWithDB(h.conn(), c)
}

func (h *NotificationHandler) MarkAllRead(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	now := time.Now().UTC()
	if err := h.conn().Model(&models.Notification{}).
		Where("user_id = ? AND is_read = ?", userID, false).
		Updates(map[string]any{"is_read": true, "read_at": &now}).Error; err != nil {
		return apperrors.Internal("Failed to mark notifications as read.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"status": "ok"}, "All notifications marked as read.")
}

func (h *NotificationHandler) MarkRead(c *fiber.Ctx) error {
	userID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, "UNAUTHORIZED", messages.ErrUnauthorized)
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	now := time.Now().UTC()
	res := h.conn().Model(&models.Notification{}).
		Where("id = ? AND user_id = ?", uint(id), userID).
		Updates(map[string]any{"is_read": true, "read_at": &now})
	if res.Error != nil {
		return apperrors.Internal("Failed to mark notification as read.", res.Error)
	}
	if res.RowsAffected == 0 {
		return apperrors.NotFound("Notification not found.")
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": id}, "Notification marked as read.")
}

func (h *NotificationHandler) MarkProjectNotificationsRead(c *fiber.Ctx) error {
	return markProjectNotificationsReadWithDB(h.conn(), c)
}
