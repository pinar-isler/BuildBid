package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupChatTestApp(db *gorm.DB, userID uint, role string) *fiber.App {
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := err.(*apperrors.AppError); ok {
				return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{Code: appErr.Code, Message: appErr.Message},
				})
			}
			return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
		},
	})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.ContextUserIDKey, userID)
		c.Locals(middleware.ContextRoleKey, role)
		return c.Next()
	})
	app.Get("/chat/threads", func(c *fiber.Ctx) error {
		return listChatThreadsWithDB(db, c)
	})
	app.Get("/projects/:projectId/chat/messages", func(c *fiber.Ctx) error {
		return listChatMessagesWithDB(db, c)
	})
	app.Post("/projects/:projectId/chat/messages", func(c *fiber.Ctx) error {
		return sendChatMessageWithDB(db, c)
	})
	return app
}

func TestChatThreadsAndMessages_IsolatedPerContractor(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.ChatMessage{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{FullName: "Owner", Email: "owner@test.local", Role: models.RoleLandowner, IsActive: true}
	contractorA := models.User{FullName: "Contractor A", Email: "a@test.local", Role: models.RoleContractor, CompanyName: "Alpha", IsActive: true}
	contractorB := models.User{FullName: "Contractor B", Email: "b@test.local", Role: models.RoleContractor, CompanyName: "Beta", IsActive: true}
	outsider := models.User{FullName: "Outsider", Email: "out@test.local", Role: models.RoleContractor, IsActive: true}
	for _, u := range []*models.User{&owner, &contractorA, &contractorB, &outsider} {
		db.Create(u)
	}

	project := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "TND-CHAT-1",
		Title:      "Chat Tender",
		ClientName: "Client",
		Currency:   "TRY",
		Status:     "Open",
	}
	db.Create(&project)
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: contractorA.ID})
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: contractorB.ID})

	// Contractor A sends message to owner.
	appA := setupChatTestApp(db, contractorA.ID, models.RoleContractor)
	req := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/chat/messages", project.ID), bytes.NewBufferString(`{"body":"Hello landowner, question on C30 concrete"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ := appA.Test(req)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("contractor A send status = %d, want 201", resp.StatusCode)
	}

	// Owner replies to Contractor A.
	appOwner := setupChatTestApp(db, owner.ID, models.RoleLandowner)
	replyBody := fmt.Sprintf(`{"contractor_id":%d,"body":"Hi Alpha, use 350kg cement"}`, contractorA.ID)
	reqReply := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/chat/messages", project.ID), bytes.NewBufferString(replyBody))
	reqReply.Header.Set("Content-Type", "application/json")
	respReply, _ := appOwner.Test(reqReply)
	if respReply.StatusCode != fiber.StatusCreated {
		t.Fatalf("owner reply status = %d, want 201", respReply.StatusCode)
	}

	// Contractor B (even with ?contractor_id=A) only sees their own empty thread, never Contractor A's messages.
	appB := setupChatTestApp(db, contractorB.ID, models.RoleContractor)
	respB, _ := appB.Test(httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/chat/messages?contractor_id=%d", project.ID, contractorA.ID), nil))
	if respB.StatusCode != fiber.StatusOK {
		t.Fatalf("contractor B list status = %d, want 200", respB.StatusCode)
	}
	bBytes, _ := io.ReadAll(respB.Body)
	var bParsed struct {
		Data []models.ChatMessage `json:"data"`
	}
	_ = json.Unmarshal(bBytes, &bParsed)
	if len(bParsed.Data) != 0 {
		t.Fatalf("contractor B saw %d messages from Contractor A, want 0", len(bParsed.Data))
	}

	// Outsider contractor who did not join gets 403.
	appOut := setupChatTestApp(db, outsider.ID, models.RoleContractor)
	respOut, _ := appOut.Test(httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/chat/messages", project.ID), nil))
	if respOut.StatusCode != fiber.StatusForbidden {
		t.Fatalf("outsider status = %d, want 403", respOut.StatusCode)
	}
}
