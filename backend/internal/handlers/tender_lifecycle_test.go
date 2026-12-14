package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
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

func setupLifecycleTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
		&models.ProjectEvent{},
	); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	return db
}

func setupLifecycleTestApp(db *gorm.DB, userID uint, role string) *fiber.App {
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := err.(*apperrors.AppError); ok {
				return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{
						Code:    appErr.Code,
						Message: appErr.Message,
						Details: appErr.Details,
					},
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
	app.Post("/projects/:id/publish", PublishProject)
	app.Patch("/projects/:id/deadline", ExtendProjectDeadline)
	app.Post("/projects/:id/close", CloseProject)
	app.Post("/projects/:id/reopen", ReopenProject)
	app.Post("/projects/:id/award", AwardProject)
	app.Get("/projects/:id/events", GetProjectEvents)
	app.Post("/projects/:id/join", JoinProject)
	app.Post("/projects/:projectId/quotations", CreateQuotation)
	app.Post("/projects/:projectId/quotations/upload", UploadQuotationFile)
	app.Post("/projects/:projectId/quotations/batch", UploadQuotationBatch)
	app.Get("/my-bids", GetMyBids)
	return app
}

func buildMultipartCSV(t *testing.T, fieldName, filename, csvBody string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := io.WriteString(part, csvBody); err != nil {
		t.Fatalf("WriteString: %v", err)
	}
	_ = w.WriteField("vendor_name", "Test Vendor")
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func TestTenderLifecycle_PublishExtendCloseReopenAwardAndNotifications(t *testing.T) {
	db := setupLifecycleTestDB(t)
	oldDB := config.DB
	config.DB = db
	defer func() { config.DB = oldDB }()

	owner := models.User{Email: "owner@example.com", PasswordHash: "x", Role: models.RoleLandowner, FullName: "Owner"}
	winner := models.User{Email: "winner@example.com", PasswordHash: "x", Role: models.RoleContractor, FullName: "Winner"}
	loser := models.User{Email: "loser@example.com", PasswordHash: "x", Role: models.RoleContractor, FullName: "Loser"}
	db.Create(&owner)
	db.Create(&winner)
	db.Create(&loser)

	project := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "TND-LIFE-1",
		Title:      "Bridge Foundations",
		ClientName: "Metro",
		Currency:   "TRY",
		Status:     models.ProjectStatusDraft,
	}
	db.Create(&project)
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: winner.ID})
	db.Create(&models.ProjectParticipant{ProjectID: project.ID, UserID: loser.ID})

	ownerApp := setupLifecycleTestApp(db, owner.ID, models.RoleLandowner)

	// 1. Publish without BOQ fails
	dl1 := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	req := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/publish", project.ID),
		strings.NewReader(fmt.Sprintf(`{"submission_deadline":%q}`, dl1)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ := ownerApp.Test(req)
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 publishing without BOQ, got %d", resp.StatusCode)
	}

	// Add BOQ item, try publish with < 1h deadline -> 400
	boq := models.MasterBOQItem{ProcurementProjectID: project.ID, ItemCode: "C-01", Description: "Concrete", UnitOfMeasure: "m3", EstimatedQuantity: 10, EstimatedUnitPrice: 1000}
	db.Create(&boq)

	tooSoon := time.Now().UTC().Add(15 * time.Minute).Format(time.RFC3339)
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/publish", project.ID),
		strings.NewReader(fmt.Sprintf(`{"submission_deadline":%q}`, tooSoon)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 publishing with <1h deadline, got %d", resp.StatusCode)
	}

	// Publish valid -> 200 OPEN
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/publish", project.ID),
		strings.NewReader(fmt.Sprintf(`{"submission_deadline":%q}`, dl1)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 publish, got %d", resp.StatusCode)
	}

	// 2. Extend deadline earlier -> 400; later -> 200 and notifies participants
	earlier := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	req = httptest.NewRequest("PATCH", fmt.Sprintf("/projects/%d/deadline", project.ID),
		strings.NewReader(fmt.Sprintf(`{"submission_deadline":%q}`, earlier)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 extending earlier, got %d", resp.StatusCode)
	}

	dl2 := time.Now().UTC().Add(72 * time.Hour).Format(time.RFC3339)
	req = httptest.NewRequest("PATCH", fmt.Sprintf("/projects/%d/deadline", project.ID),
		strings.NewReader(fmt.Sprintf(`{"submission_deadline":%q}`, dl2)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 extend, got %d", resp.StatusCode)
	}

	var extCount int64
	db.Model(&models.Notification{}).Where("type = ?", models.NotificationDeadlineExtended).Count(&extCount)
	if extCount != 2 {
		t.Fatalf("expected 2 DEADLINE_EXTENDED notifications, got %d", extCount)
	}

	// 3. Award while OPEN -> 409 INVALID_STATE_TRANSITION
	now := time.Now().UTC()
	winQ := models.VendorQuotation{ProcurementProjectID: project.ID, SubmittedByUserID: &winner.ID, ContractorID: &winner.ID, QuotationID: "Q-WIN", VendorName: "Winner Co", DocumentHashSHA256: "hw", TotalQuotedAmount: 50000, SubmissionDate: now}
	loseQ := models.VendorQuotation{ProcurementProjectID: project.ID, SubmittedByUserID: &loser.ID, ContractorID: &loser.ID, QuotationID: "Q-LOSE", VendorName: "Loser Co", DocumentHashSHA256: "hl", TotalQuotedAmount: 60000, SubmissionDate: now}
	db.Create(&winQ)
	db.Create(&loseQ)

	winItem := models.QuotationItem{VendorQuotationID: winQ.ID, RawDescription: "Concrete", UnitOfMeasure: "m3", Quantity: 10, QuotedUnitPrice: 5000}
	db.Create(&winItem)
	rec := models.ReconciliationRecord{QuotationItemID: winItem.ID, MasterBOQItemID: boq.ID, ReconciliationID: "R-1", ConfidenceScore: 0.75, MatchStatus: "PendingReview", IsHumanVerified: false}
	db.Create(&rec)

	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/award", project.ID),
		strings.NewReader(fmt.Sprintf(`{"quotation_id":%d}`, winQ.ID)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 409 {
		t.Fatalf("expected 409 awarding OPEN tender, got %d", resp.StatusCode)
	}

	// 4. Close -> Reopen -> Close
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/close", project.ID), nil)
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 close, got %d", resp.StatusCode)
	}

	dl3 := time.Now().UTC().Add(96 * time.Hour).Format(time.RFC3339)
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/reopen", project.ID),
		strings.NewReader(fmt.Sprintf(`{"submission_deadline":%q}`, dl3)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 reopen, got %d", resp.StatusCode)
	}

	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/close", project.ID), nil)
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 close before award, got %d", resp.StatusCode)
	}

	// 5. Award with PendingReview item -> 409 REVIEW_INCOMPLETE with open_review_items=1
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/award", project.ID),
		strings.NewReader(fmt.Sprintf(`{"quotation_id":%d,"note":"Best offer"}`, winQ.ID)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 409 {
		t.Fatalf("expected 409 REVIEW_INCOMPLETE, got %d", resp.StatusCode)
	}
	var errEnv apperrors.ErrorEnvelope
	_ = json.NewDecoder(resp.Body).Decode(&errEnv)
	if errEnv.Error.Code != apperrors.CodeReviewIncomplete || len(errEnv.Error.Details) == 0 || errEnv.Error.Details[0].Message != "1" {
		t.Fatalf("unexpected REVIEW_INCOMPLETE envelope: %+v", errEnv)
	}

	// Resolve item and award -> 200
	db.Model(&rec).Updates(map[string]any{"match_status": "Matched", "is_human_verified": true})
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/award", project.ID),
		strings.NewReader(fmt.Sprintf(`{"quotation_id":%d,"note":"Best offer"}`, winQ.ID)))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 award after review complete, got %d", resp.StatusCode)
	}

	// Verify notifications: winner gets QUOTATION_AWARDED, loser gets QUOTATION_NOT_SELECTED without winner/price leak
	var winNotif, loseNotif models.Notification
	if err := db.Where("user_id = ? AND type = ?", winner.ID, models.NotificationQuotationAwarded).First(&winNotif).Error; err != nil {
		t.Fatalf("missing QUOTATION_AWARDED notification: %v", err)
	}
	if err := db.Where("user_id = ? AND type = ?", loser.ID, models.NotificationQuotationNotSelected).First(&loseNotif).Error; err != nil {
		t.Fatalf("missing QUOTATION_NOT_SELECTED notification: %v", err)
	}
	if strings.Contains(loseNotif.Body, "Winner") || strings.Contains(loseNotif.Body, "50000") {
		t.Fatalf("loser notification leaked winner or price: %s", loseNotif.Body)
	}

	// Verify /events recorded lifecycle transitions
	req = httptest.NewRequest("GET", fmt.Sprintf("/projects/%d/events", project.ID), nil)
	resp, _ = ownerApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 events, got %d", resp.StatusCode)
	}
	var evEnv struct {
		Data []models.ProjectEvent `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&evEnv)
	if len(evEnv.Data) < 5 {
		t.Fatalf("expected >=5 events recorded, got %d", len(evEnv.Data))
	}
}

func TestLateSubmissionBlockedOnAllUploadPathsAndJoin(t *testing.T) {
	db := setupLifecycleTestDB(t)
	oldDB := config.DB
	config.DB = db
	defer func() { config.DB = oldDB }()

	owner := models.User{Email: "o@example.com", PasswordHash: "x", Role: models.RoleLandowner}
	contractor := models.User{Email: "c@example.com", PasswordHash: "x", Role: models.RoleContractor}
	db.Create(&owner)
	db.Create(&contractor)

	past := time.Now().UTC().Add(-5 * time.Minute)
	proj := models.ProcurementProject{
		OwnerID:            &owner.ID,
		ProjectID:          "TND-LATE-1",
		Title:              "Late Tender",
		ClientName:         "Client",
		Currency:           "TRY",
		Status:             models.ProjectStatusOpen,
		SubmissionDeadline: &past,
	}
	db.Create(&proj)
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: contractor.ID})

	cApp := setupLifecycleTestApp(db, contractor.ID, models.RoleContractor)

	// 1. JoinProject blocked
	req := httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/join", proj.ID), nil)
	resp, _ := cApp.Test(req)
	if resp.StatusCode != 409 {
		t.Fatalf("JoinProject expected 409 DEADLINE_PASSED, got %d", resp.StatusCode)
	}

	// 2. CreateQuotation blocked
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/quotations", proj.ID),
		strings.NewReader(`{"vendor_name":"C","items":[{"raw_description":"X","unit_of_measure":"m3","quantity":1,"quoted_unit_price":100}]}`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = cApp.Test(req)
	if resp.StatusCode != 409 {
		t.Fatalf("CreateQuotation expected 409 DEADLINE_PASSED, got %d", resp.StatusCode)
	}

	// 3. UploadQuotationFile blocked
	csvData := "description,unit,quantity,unit_price\nConcrete,m3,10,100\n"
	buf, ct := buildMultipartCSV(t, "file", "bid.csv", csvData)
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/quotations/upload", proj.ID), buf)
	req.Header.Set("Content-Type", ct)
	resp, _ = cApp.Test(req)
	if resp.StatusCode != 409 {
		t.Fatalf("UploadQuotationFile expected 409 DEADLINE_PASSED, got %d", resp.StatusCode)
	}

	// 4. UploadQuotationBatch blocked
	buf2, ct2 := buildMultipartCSV(t, "files", "bid.csv", csvData)
	req = httptest.NewRequest("POST", fmt.Sprintf("/projects/%d/quotations/batch", proj.ID), buf2)
	req.Header.Set("Content-Type", ct2)
	resp, _ = cApp.Test(req)
	if resp.StatusCode != 409 {
		t.Fatalf("UploadQuotationBatch expected 409 DEADLINE_PASSED, got %d", resp.StatusCode)
	}
}

func TestMyBidsIsolationAndStates(t *testing.T) {
	db := setupLifecycleTestDB(t)
	oldDB := config.DB
	config.DB = db
	defer func() { config.DB = oldDB }()

	owner := models.User{Email: "o2@example.com", PasswordHash: "x", Role: models.RoleLandowner}
	c1 := models.User{Email: "c1@example.com", PasswordHash: "x", Role: models.RoleContractor}
	c2 := models.User{Email: "c2@example.com", PasswordHash: "x", Role: models.RoleContractor}
	db.Create(&owner)
	db.Create(&c1)
	db.Create(&c2)

	pOpen := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "T-O", Title: "Open T", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusOpen}
	pClosed := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "T-C", Title: "Closed T", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusClosed}
	db.Create(&pOpen)
	db.Create(&pClosed)

	now := time.Now().UTC()
	q1 := models.VendorQuotation{ProcurementProjectID: pOpen.ID, SubmittedByUserID: &c1.ID, ContractorID: &c1.ID, QuotationID: "Q1", VendorName: "C1", DocumentHashSHA256: "h1", TotalQuotedAmount: 1000, SubmissionDate: now}
	q2 := models.VendorQuotation{ProcurementProjectID: pClosed.ID, SubmittedByUserID: &c2.ID, ContractorID: &c2.ID, QuotationID: "Q2", VendorName: "C2", DocumentHashSHA256: "h2", TotalQuotedAmount: 2000, SubmissionDate: now}
	db.Create(&q1)
	db.Create(&q2)

	pAward := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "T-A", Title: "Awarded T", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusAwarded, AwardedQuotationID: &q2.ID}
	db.Create(&pAward)
	q1Lose := models.VendorQuotation{ProcurementProjectID: pAward.ID, SubmittedByUserID: &c1.ID, ContractorID: &c1.ID, QuotationID: "Q1L", VendorName: "C1", DocumentHashSHA256: "h3", TotalQuotedAmount: 3000, SubmissionDate: now}
	db.Create(&q1Lose)

	c1App := setupLifecycleTestApp(db, c1.ID, models.RoleContractor)
	req := httptest.NewRequest("GET", "/my-bids", nil)
	resp, _ := c1App.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 /my-bids, got %d", resp.StatusCode)
	}
	var res struct {
		Data []MyBidItem `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	if len(res.Data) != 2 {
		t.Fatalf("expected 2 bids for c1 (never c2), got %d", len(res.Data))
	}
	for _, b := range res.Data {
		if b.QuotationID == q2.ID {
			t.Fatalf("c1 saw c2's quotation!")
		}
		if b.QuotationID == q1.ID && b.State != "SUBMITTED" {
			t.Fatalf("expected SUBMITTED for q1, got %s", b.State)
		}
		if b.QuotationID == q1Lose.ID && b.State != "NOT_SELECTED" {
			t.Fatalf("expected NOT_SELECTED for q1Lose, got %s", b.State)
		}
	}
}
