package handlers

import (
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func TestQuotationSubmissionCreatesSingleOwnerNotification(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.ProcurementProject{}, &models.VendorQuotation{}, &models.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ownerID := uint(1)
	contractorID := uint(2)
	bystanderID := uint(3)

	project := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-2026-01",
		Title:      "Harbor Residence",
		ClientName: "Harbor Client",
		Currency:   "TRY",
	}
	if err := db.Create(&project).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}

	quote := models.VendorQuotation{
		ProcurementProjectID: project.ID,
		SubmittedByUserID:    &contractorID,
		QuotationID:          "Q-2026-01",
		VendorName:           "Kuzey Construction",
		DocumentHashSHA256:   "hash-tnd-2026-01-q1",
		ExtractionStatus:     "Completed",
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&quote).Error; err != nil {
			return err
		}
		return CreateQuotationNotificationsInTx(tx, &project, &quote)
	}); err != nil {
		t.Fatalf("tx failed: %v", err)
	}

	var totalNotifs int64
	db.Model(&models.Notification{}).Count(&totalNotifs)
	if totalNotifs != 1 {
		t.Fatalf("total notifications = %d, want 1", totalNotifs)
	}

	var ownerNotifs int64
	db.Model(&models.Notification{}).Where("user_id = ?", ownerID).Count(&ownerNotifs)
	if ownerNotifs != 1 {
		t.Fatalf("owner notifications = %d, want 1", ownerNotifs)
	}

	var otherNotifs int64
	db.Model(&models.Notification{}).Where("user_id IN ?", []uint{contractorID, bystanderID}).Count(&otherNotifs)
	if otherNotifs != 0 {
		t.Fatalf("non-owner notifications = %d, want 0", otherNotifs)
	}

	// Verify HTTP endpoints for unread count, summary, and mark-read.
	h := &NotificationHandler{db: db}
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.ContextUserIDKey, ownerID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		return c.Next()
	})
	app.Get("/notifications/unread-count", h.GetUnreadCount)
	app.Get("/projects/unread-summary", h.GetProjectsUnreadSummary)
	app.Post("/projects/:id/notifications/read", h.MarkProjectNotificationsRead)

	resp, err := app.Test(httptest.NewRequest("GET", "/notifications/unread-count", nil))
	if err != nil {
		t.Fatalf("unread-count request: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("unread-count status = %d, body = %s", resp.StatusCode, string(bodyBytes))
	}
	var countBody struct {
		Data struct {
			UnreadCount int64 `json:"unread_count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &countBody); err != nil {
		t.Fatalf("decode unread-count: %v (body=%s)", err, string(bodyBytes))
	}
	if countBody.Data.UnreadCount != 1 {
		t.Fatalf("unread_count = %d, want 1", countBody.Data.UnreadCount)
	}

	summaryResp, err := app.Test(httptest.NewRequest("GET", "/projects/unread-summary", nil))
	if err != nil || summaryResp.StatusCode != 200 {
		t.Fatalf("unread-summary failed: status=%v err=%v", summaryResp, err)
	}
	summaryBytes, _ := io.ReadAll(summaryResp.Body)
	var summaryBody struct {
		Data map[string]int64 `json:"data"`
	}
	if err := json.Unmarshal(summaryBytes, &summaryBody); err != nil {
		t.Fatalf("decode unread-summary: %v (body=%s)", err, string(summaryBytes))
	}
	if summaryBody.Data["1"] != 1 {
		t.Fatalf("unread-summary[1] = %d, want 1", summaryBody.Data["1"])
	}

	markResp, err := app.Test(httptest.NewRequest("POST", "/projects/1/notifications/read", nil))
	if err != nil || markResp.StatusCode != 200 {
		t.Fatalf("mark-read failed: status=%d err=%v", markResp.StatusCode, err)
	}

	var unreadAfter int64
	db.Model(&models.Notification{}).Where("user_id = ? AND is_read = ?", ownerID, false).Count(&unreadAfter)
	if unreadAfter != 0 {
		t.Fatalf("unread after mark-read = %d, want 0", unreadAfter)
	}
}
