package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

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
	app.Patch("/projects/:projectId/chat/archive", func(c *fiber.Ctx) error {
		return archiveChatThreadWithDB(db, c)
	})
	app.Delete("/projects/:projectId/chat", func(c *fiber.Ctx) error {
		return deleteChatThreadWithDB(db, c)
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
		&models.ChatAttachment{},
		&models.ChatReadState{},
		&models.Notification{},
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

	// Admin and other landowners must not access private landowner-contractor chats (403).
	admin := models.User{FullName: "Admin", Email: "admin-chat@test.local", Role: models.RoleAdmin, IsActive: true}
	otherOwner := models.User{FullName: "Other Owner", Email: "other-owner@test.local", Role: models.RoleLandowner, IsActive: true}
	db.Create(&admin)
	db.Create(&otherOwner)

	for _, tc := range []struct {
		name   string
		userID uint
		role   string
	}{
		{"admin", admin.ID, models.RoleAdmin},
		{"other-landowner", otherOwner.ID, models.RoleLandowner},
	} {
		appBlocked := setupChatTestApp(db, tc.userID, tc.role)
		rThreads, _ := appBlocked.Test(httptest.NewRequest("GET", "/chat/threads", nil))
		if tc.role == models.RoleAdmin && rThreads.StatusCode != fiber.StatusForbidden {
			t.Fatalf("%s threads status = %d, want 403", tc.name, rThreads.StatusCode)
		}
		rMsgs, _ := appBlocked.Test(httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/chat/messages?contractor_id=%d", project.ID, contractorA.ID), nil))
		if rMsgs.StatusCode != fiber.StatusForbidden {
			t.Fatalf("%s messages status = %d, want 403", tc.name, rMsgs.StatusCode)
		}
		rSend := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/chat/messages", project.ID), bytes.NewBufferString(fmt.Sprintf(`{"contractor_id":%d,"body":"snoop"}`, contractorA.ID)))
		rSend.Header.Set("Content-Type", "application/json")
		respSend, _ := appBlocked.Test(rSend)
		if respSend.StatusCode != fiber.StatusForbidden {
			t.Fatalf("%s send status = %d, want 403", tc.name, respSend.StatusCode)
		}
	}
}

func TestChatPagination_NewestAndBeforeID(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.ProjectParticipant{}, &models.ChatMessage{}, &models.ChatAttachment{}, &models.ChatReadState{}, &models.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{FullName: "Owner", Email: "owner-pg@test.local", Role: models.RoleLandowner, IsActive: true}
	contractor := models.User{FullName: "Contractor", Email: "con-pg@test.local", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&contractor)
	project := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-PG-1", Title: "Paginated", ClientName: "C", Currency: "TRY", Status: "Open"}
	db.Create(&project)
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: contractor.ID})

	// Seed 205 messages in chronological order.
	base := time.Now().UTC().Add(-10 * time.Minute)
	for i := 1; i <= 205; i++ {
		db.Create(&models.ChatMessage{
			ProcurementProjectID: project.ID,
			ContractorID:         contractor.ID,
			SenderID:             contractor.ID,
			SenderName:           "Contractor",
			SenderRole:           models.RoleContractor,
			Body:                 fmt.Sprintf("msg-%03d", i),
			CreatedAt:            base.Add(time.Duration(i) * time.Second),
		})
	}

	app := setupChatTestApp(db, contractor.ID, models.RoleContractor)

	// Newest page with limit=3 should return msg-203, msg-204, msg-205 in chronological order.
	resp1, _ := app.Test(httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/chat/messages?limit=3", project.ID), nil))
	if resp1.StatusCode != fiber.StatusOK {
		t.Fatalf("page 1 status = %d, want 200", resp1.StatusCode)
	}
	var page1 struct {
		Data []models.ChatMessage `json:"data"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&page1)
	if len(page1.Data) != 3 || page1.Data[0].Body != "msg-203" || page1.Data[2].Body != "msg-205" {
		t.Fatalf("expected newest 3 messages in chronological order, got %+v", page1.Data)
	}

	// Older page using before_id of msg-203 should return msg-200, msg-201, msg-202.
	resp2, _ := app.Test(httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/chat/messages?limit=3&before_id=%d", project.ID, page1.Data[0].ID), nil))
	if resp2.StatusCode != fiber.StatusOK {
		t.Fatalf("page 2 status = %d, want 200", resp2.StatusCode)
	}
	var page2 struct {
		Data []models.ChatMessage `json:"data"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&page2)
	if len(page2.Data) != 3 || page2.Data[0].Body != "msg-200" || page2.Data[2].Body != "msg-202" {
		t.Fatalf("expected older 3 messages in chronological order, got %+v", page2.Data)
	}
}

func TestChatUnreadCountsSSEAndRuneLimit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.ProjectParticipant{}, &models.ChatMessage{}, &models.ChatAttachment{}, &models.ChatReadState{}, &models.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{FullName: "Owner", Email: "owner-u@test.local", Role: models.RoleLandowner, IsActive: true}
	contractor := models.User{FullName: "Contractor", Email: "con-u@test.local", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&contractor)
	project := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-U-1", Title: "Unread Tender", ClientName: "C", Currency: "TRY", Status: "Open"}
	db.Create(&project)
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: contractor.ID})

	// Subscribe owner to SSE broker to verify CHAT_MESSAGE publish.
	ch, cleanup := services.DefaultNotificationBroker.Subscribe(owner.ID)
	defer cleanup()

	appCon := setupChatTestApp(db, contractor.ID, models.RoleContractor)
	appOwner := setupChatTestApp(db, owner.ID, models.RoleLandowner)

	// 2000 multi-byte runes (4000 bytes) must be accepted; 2001 runes rejected.
	okBody := strings.Repeat("ğ", 2000)
	reqOK := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/chat/messages", project.ID), bytes.NewBufferString(fmt.Sprintf(`{"body":%q}`, okBody)))
	reqOK.Header.Set("Content-Type", "application/json")
	respOK, _ := appCon.Test(reqOK)
	if respOK.StatusCode != fiber.StatusCreated {
		t.Fatalf("2000-rune message status = %d, want 201", respOK.StatusCode)
	}

	tooLongBody := strings.Repeat("ğ", 2001)
	reqLong := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/chat/messages", project.ID), bytes.NewBufferString(fmt.Sprintf(`{"body":%q}`, tooLongBody)))
	reqLong.Header.Set("Content-Type", "application/json")
	respLong, _ := appCon.Test(reqLong)
	if respLong.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("2001-rune message status = %d, want 400", respLong.StatusCode)
	}

	// Verify SSE notification received by owner.
	select {
	case notif := <-ch:
		if notif.Type != "CHAT_MESSAGE" || notif.UserID != owner.ID {
			t.Fatalf("unexpected SSE notification: %+v", notif)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("expected CHAT_MESSAGE SSE notification for owner")
	}

	// Owner thread summary shows unread_count = 1.
	respThreads, _ := appOwner.Test(httptest.NewRequest("GET", "/chat/threads", nil))
	var threadsRes struct {
		Data []ChatThreadSummary `json:"data"`
	}
	_ = json.NewDecoder(respThreads.Body).Decode(&threadsRes)
	if len(threadsRes.Data) != 1 || threadsRes.Data[0].UnreadCount != 1 {
		t.Fatalf("expected unread_count=1 for owner, got %+v", threadsRes.Data)
	}

	// Owner lists messages -> marks thread read -> unread_count becomes 0.
	_, _ = appOwner.Test(httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/chat/messages?contractor_id=%d", project.ID, contractor.ID), nil))
	respThreadsAfter, _ := appOwner.Test(httptest.NewRequest("GET", "/chat/threads", nil))
	var threadsAfter struct {
		Data []ChatThreadSummary `json:"data"`
	}
	_ = json.NewDecoder(respThreadsAfter.Body).Decode(&threadsAfter)
	if len(threadsAfter.Data) != 1 || threadsAfter.Data[0].UnreadCount != 0 {
		t.Fatalf("expected unread_count=0 after reading, got %+v", threadsAfter.Data)
	}
}

func TestChatSendRateLimit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.ProjectParticipant{}, &models.ChatMessage{}, &models.ChatAttachment{}, &models.ChatReadState{}, &models.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{FullName: "Owner", Email: "owner-rl@test.local", Role: models.RoleLandowner, IsActive: true}
	contractor := models.User{FullName: "Contractor", Email: "con-rl@test.local", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&contractor)
	project := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-RL-1", Title: "Rate Limit Tender", ClientName: "C", Currency: "TRY", Status: "Open"}
	db.Create(&project)
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: contractor.ID})

	appCon := setupChatTestApp(db, contractor.ID, models.RoleContractor)

	var got429 bool
	for i := 0; i < defaultChatRateLimitMaxMsg+2; i++ {
		req := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/chat/messages", project.ID), bytes.NewBufferString(`{"body":"ping"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, _ := appCon.Test(req)
		if resp.StatusCode == fiber.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected 429 RATE_LIMITED after exceeding per-user chat send rate limit")
	}
}

func TestChatArchiveAndDeleteThread(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.ProjectParticipant{}, &models.ChatMessage{}, &models.ChatAttachment{}, &models.ChatReadState{}, &models.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{FullName: "Owner", Email: "owner-ad@test.local", Role: models.RoleLandowner, IsActive: true}
	conA := models.User{FullName: "Contractor A", Email: "cona-ad@test.local", Role: models.RoleContractor, IsActive: true}
	conB := models.User{FullName: "Contractor B", Email: "conb-ad@test.local", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&conA)
	db.Create(&conB)

	project := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-AD-1", Title: "Archive Delete", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusOpen}
	db.Create(&project)
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: conA.ID})
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: conB.ID})

	db.Create(&models.ChatMessage{ProcurementProjectID: project.ID, ContractorID: conA.ID, SenderID: conA.ID, SenderName: "A", SenderRole: models.RoleContractor, Body: "msg A"})
	db.Create(&models.ChatMessage{ProcurementProjectID: project.ID, ContractorID: conB.ID, SenderID: conB.ID, SenderName: "B", SenderRole: models.RoleContractor, Body: "msg B"})

	appOwner := setupChatTestApp(db, owner.ID, models.RoleLandowner)
	appConA := setupChatTestApp(db, conA.ID, models.RoleContractor)

	// Owner archives thread with conA: archived for owner, still active for conA.
	archReq := httptest.NewRequest("PATCH", fmt.Sprintf("/projects/%d/chat/archive", project.ID), bytes.NewBufferString(fmt.Sprintf(`{"contractor_id":%d,"archived":true}`, conA.ID)))
	archReq.Header.Set("Content-Type", "application/json")
	archResp, _ := appOwner.Test(archReq)
	if archResp.StatusCode != fiber.StatusOK {
		t.Fatalf("archive status = %d, want 200", archResp.StatusCode)
	}

	var ownerThreads, conAThreads struct {
		Data []ChatThreadSummary `json:"data"`
	}
	r1, _ := appOwner.Test(httptest.NewRequest("GET", "/chat/threads", nil))
	_ = json.NewDecoder(r1.Body).Decode(&ownerThreads)
	for _, th := range ownerThreads.Data {
		if th.ContractorID == conA.ID && !th.IsArchived {
			t.Fatal("expected thread with conA to be archived for owner")
		}
		if th.ContractorID == conB.ID && th.IsArchived {
			t.Fatal("expected thread with conB to remain unarchived for owner")
		}
	}
	r2, _ := appConA.Test(httptest.NewRequest("GET", "/chat/threads", nil))
	_ = json.NewDecoder(r2.Body).Decode(&conAThreads)
	if len(conAThreads.Data) != 1 || conAThreads.Data[0].IsArchived {
		t.Fatalf("expected thread to remain unarchived for conA, got %+v", conAThreads.Data)
	}

	// Delete thread with conA: deletes conA messages only, leaves conB messages intact.
	delReq := httptest.NewRequest("DELETE", fmt.Sprintf("/projects/%d/chat?contractor_id=%d", project.ID, conA.ID), nil)
	delResp, _ := appOwner.Test(delReq)
	if delResp.StatusCode != fiber.StatusOK {
		t.Fatalf("delete status = %d, want 200", delResp.StatusCode)
	}

	var countA, countB int64
	db.Model(&models.ChatMessage{}).Where("procurement_project_id = ? AND contractor_id = ?", project.ID, conA.ID).Count(&countA)
	db.Model(&models.ChatMessage{}).Where("procurement_project_id = ? AND contractor_id = ?", project.ID, conB.ID).Count(&countB)
	if countA != 0 || countB != 1 {
		t.Fatalf("expected countA=0 countB=1 after delete, got countA=%d countB=%d", countA, countB)
	}
}
