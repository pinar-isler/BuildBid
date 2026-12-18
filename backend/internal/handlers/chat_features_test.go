package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupChatFeaturesTest(t *testing.T) (*fiber.App, *gorm.DB, models.ProcurementProject, models.User, models.User, models.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.ChatMessage{},
		&models.ChatAttachment{},
		&models.ChatReadState{},
		&models.TenderAnnouncement{},
		&models.ChatQuickReply{},
		&models.ChatReport{},
		&models.Notification{},
		&models.NotificationPreference{},
		&models.ActivityLog{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prev := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prev })

	owner := models.User{Email: "cf_owner@example.com", Role: models.RoleLandowner, FullName: "Owner", IsActive: true}
	conA := models.User{Email: "cf_cona@example.com", Role: models.RoleContractor, FullName: "Con A", IsActive: true}
	conB := models.User{Email: "cf_conb@example.com", Role: models.RoleContractor, FullName: "Con B", IsActive: true}
	db.Create(&owner)
	db.Create(&conA)
	db.Create(&conB)

	proj := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "CF-1", Title: "Chat Feature Tender", Status: models.ProjectStatusOpen}
	db.Create(&proj)
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: conA.ID})
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: conB.ID})

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if ae, ok := err.(*apperrors.AppError); ok {
				return c.Status(ae.Status).JSON(apperrors.ErrorEnvelope{Error: apperrors.ErrorBody{Code: ae.Code, Message: ae.Message}})
			}
			return c.Status(500).SendString(err.Error())
		},
	})
	app.Use(func(c *fiber.Ctx) error {
		switch c.Get("X-Actor") {
		case "owner":
			c.Locals(middleware.ContextUserIDKey, owner.ID)
			c.Locals(middleware.ContextRoleKey, owner.Role)
		case "conA":
			c.Locals(middleware.ContextUserIDKey, conA.ID)
			c.Locals(middleware.ContextRoleKey, conA.Role)
		case "conB":
			c.Locals(middleware.ContextUserIDKey, conB.ID)
			c.Locals(middleware.ContextRoleKey, conB.Role)
		}
		return c.Next()
	})
	app.Post("/projects/:projectId/chat/messages", func(c *fiber.Ctx) error { return sendChatMessageWithDB(db, c) })
	app.Patch("/projects/:projectId/chat/messages/:msgId", func(c *fiber.Ctx) error { return editChatMessageWithDB(db, c) })
	app.Delete("/projects/:projectId/chat/messages/:msgId", func(c *fiber.Ctx) error { return deleteChatMessageWithDB(db, c) })
	app.Get("/chat/attachments/:id", func(c *fiber.Ctx) error { return downloadChatAttachmentWithDB(db, c) })
	app.Patch("/projects/:projectId/chat/mute", MuteChatThread)
	app.Get("/projects/:projectId/announcements", ListAnnouncements)
	app.Post("/projects/:projectId/announcements", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), CreateAnnouncement)
	return app, db, proj, owner, conA, conB
}

func TestChatIdempotentSendEditDeleteAndMute(t *testing.T) {
	app, db, proj, owner, conA, conB := setupChatFeaturesTest(t)

	// Mute thread for owner before conA sends
	muteBody, _ := json.Marshal(map[string]any{"contractor_id": conA.ID, "muted": true})
	mReq := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/projects/%d/chat/mute", proj.ID), bytes.NewReader(muteBody))
	mReq.Header.Set("Content-Type", "application/json")
	mReq.Header.Set("X-Actor", "owner")
	if resp, err := app.Test(mReq); err != nil || resp.StatusCode != 200 {
		t.Fatalf("mute failed: %v status=%v", err, resp)
	}

	// Idempotent send with client_id
	msgBody, _ := json.Marshal(map[string]any{"body": "Hello\x00 world!", "client_id": "cid-123"})
	r1 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/chat/messages", proj.ID), bytes.NewReader(msgBody))
	r1.Header.Set("Content-Type", "application/json")
	r1.Header.Set("X-Actor", "conA")
	resp1, _ := app.Test(r1)
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("first send status=%d want 201", resp1.StatusCode)
	}
	var env1 struct {
		Data models.ChatMessage `json:"data"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&env1)
	if env1.Data.Body != "Hello world!" {
		t.Fatalf("control char not stripped: %q", env1.Data.Body)
	}

	r2 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/chat/messages", proj.ID), bytes.NewReader(msgBody))
	r2.Header.Set("Content-Type", "application/json")
	r2.Header.Set("X-Actor", "conA")
	resp2, _ := app.Test(r2)
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("duplicate send status=%d want 200", resp2.StatusCode)
	}
	var count int64
	db.Model(&models.ChatMessage{}).Count(&count)
	if count != 1 {
		t.Fatalf("expected exactly 1 message after idempotent retry, got %d", count)
	}

	// Verify muted owner got NO notification
	var notifCount int64
	db.Model(&models.Notification{}).Where("user_id = ?", owner.ID).Count(&notifCount)
	if notifCount != 0 {
		t.Fatalf("expected 0 notifications for muted owner, got %d", notifCount)
	}

	// Contractor B cannot edit A's message
	editBody, _ := json.Marshal(map[string]string{"body": "Tampered"})
	eBad := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/projects/%d/chat/messages/%d", proj.ID, env1.Data.ID), bytes.NewReader(editBody))
	eBad.Header.Set("Content-Type", "application/json")
	eBad.Header.Set("X-Actor", "conB")
	respBad, _ := app.Test(eBad)
	if respBad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when conB edits conA msg, got %d", respBad.StatusCode)
	}

	// Sender edits within 10 min
	eOkBody, _ := json.Marshal(map[string]string{"body": "Edited text"})
	eOk := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/projects/%d/chat/messages/%d", proj.ID, env1.Data.ID), bytes.NewReader(eOkBody))
	eOk.Header.Set("Content-Type", "application/json")
	eOk.Header.Set("X-Actor", "conA")
	respOk, _ := app.Test(eOk)
	if respOk.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when sender edits within 10m, got %d", respOk.StatusCode)
	}

	// Edit after 10 min rejected
	db.Model(&models.ChatMessage{}).Where("id = ?", env1.Data.ID).Update("created_at", time.Now().UTC().Add(-15*time.Minute))
	eLate := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/projects/%d/chat/messages/%d", proj.ID, env1.Data.ID), bytes.NewReader(eOkBody))
	eLate.Header.Set("Content-Type", "application/json")
	eLate.Header.Set("X-Actor", "conA")
	respLate, _ := app.Test(eLate)
	if respLate.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when editing after 10m, got %d", respLate.StatusCode)
	}

	// Sender soft deletes
	dReq := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/projects/%d/chat/messages/%d", proj.ID, env1.Data.ID), nil)
	dReq.Header.Set("X-Actor", "conA")
	dResp, _ := app.Test(dReq)
	if dResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on soft delete, got %d", dResp.StatusCode)
	}
	var after models.ChatMessage
	db.First(&after, env1.Data.ID)
	if after.DeletedAt == nil || after.Body != "This message was deleted" {
		t.Fatalf("unexpected soft-deleted state: %+v", after)
	}

	// Attachment isolation: conB cannot download conA attachment
	att := models.ChatAttachment{
		MessageID:            env1.Data.ID,
		ProcurementProjectID: proj.ID,
		ContractorID:         conA.ID,
		OriginalName:         "spec.pdf",
		StoredPath:           "/nonexistent/spec.pdf",
		ContentType:          "application/pdf",
		SizeBytes:            12,
		SHA256:               "abc",
	}
	db.Create(&att)
	aReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/chat/attachments/%d", att.ID), nil)
	aReq.Header.Set("X-Actor", "conB")
	aResp, _ := app.Test(aReq)
	if aResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when conB downloads conA attachment, got %d", aResp.StatusCode)
	}
	_ = conB
}

func TestAnnouncementsReadOnlyForContractors(t *testing.T) {
	app, _, proj, _, _, _ := setupChatFeaturesTest(t)

	annBody, _ := json.Marshal(map[string]any{"title": "Site Visit", "body": "Friday at 10:00"})
	// Contractor cannot post announcement
	rBad := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/announcements", proj.ID), bytes.NewReader(annBody))
	rBad.Header.Set("Content-Type", "application/json")
	rBad.Header.Set("X-Actor", "conA")
	respBad, _ := app.Test(rBad)
	if respBad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when contractor posts announcement, got %d", respBad.StatusCode)
	}

	// Owner posts announcement
	rOk := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/announcements", proj.ID), bytes.NewReader(annBody))
	rOk.Header.Set("Content-Type", "application/json")
	rOk.Header.Set("X-Actor", "owner")
	respOk, _ := app.Test(rOk)
	if respOk.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 when owner posts announcement, got %d", respOk.StatusCode)
	}

	// Contractor reads announcement
	rGet := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/announcements", proj.ID), nil)
	rGet.Header.Set("X-Actor", "conA")
	respGet, _ := app.Test(rGet)
	if respGet.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when contractor lists announcements, got %d", respGet.StatusCode)
	}
}
