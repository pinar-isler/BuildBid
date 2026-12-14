package handlers

import (
	"encoding/json"
	"fmt"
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

func setupReviewQueueTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func setupReviewQueueTestApp(db *gorm.DB, userID uint, role string) *fiber.App {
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
	app.Get("/review-queue", func(c *fiber.Ctx) error {
		return getReviewQueueWithDB(db, c)
	})
	app.Get("/review-queue/summary", func(c *fiber.Ctx) error {
		return getReviewQueueSummaryWithDB(db, c)
	})
	app.Post("/review-queue/actions", func(c *fiber.Ctx) error {
		return postReviewQueueActionsWithDB(db, c)
	})
	app.Post("/quotations/:id/reconcile", RunReconciliation)
	return app
}

func TestReviewQueue_IsolationCountsFiltersPaginationAndActions(t *testing.T) {
	db := setupReviewQueueTestDB(t)
	oldDB := config.DB
	config.DB = db
	defer func() { config.DB = oldDB }()

	ownerA := models.User{Email: "a@example.com", PasswordHash: "x", Role: models.RoleLandowner, FullName: "Owner A"}
	ownerB := models.User{Email: "b@example.com", PasswordHash: "x", Role: models.RoleLandowner, FullName: "Owner B"}
	contractor := models.User{Email: "c@example.com", PasswordHash: "x", Role: models.RoleContractor, FullName: "Contractor"}
	db.Create(&ownerA)
	db.Create(&ownerB)
	db.Create(&contractor)

	projAOpen := models.ProcurementProject{OwnerID: &ownerA.ID, ProjectID: "TA-1", Title: "Project A Open", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusOpen}
	projADraft := models.ProcurementProject{OwnerID: &ownerA.ID, ProjectID: "TA-D", Title: "Project A Draft", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusDraft}
	projBOpen := models.ProcurementProject{OwnerID: &ownerB.ID, ProjectID: "TB-1", Title: "Project B Open", ClientName: "C", Currency: "TRY", Status: models.ProjectStatusOpen}
	db.Create(&projAOpen)
	db.Create(&projADraft)
	db.Create(&projBOpen)

	boqA := models.MasterBOQItem{ProcurementProjectID: projAOpen.ID, ItemCode: "C-01", Description: "Concrete", UnitOfMeasure: "m3", EstimatedQuantity: 10, EstimatedUnitPrice: 100}
	boqB := models.MasterBOQItem{ProcurementProjectID: projBOpen.ID, ItemCode: "S-01", Description: "Steel", UnitOfMeasure: "ton", EstimatedQuantity: 5, EstimatedUnitPrice: 500}
	db.Create(&boqA)
	db.Create(&boqB)

	now := time.Now().UTC()
	qA := models.VendorQuotation{ProcurementProjectID: projAOpen.ID, QuotationID: "QA-1", VendorName: "Alpha Builders", DocumentHashSHA256: "ha1", ExtractionStatus: "NeedsReview", SubmissionDate: now}
	qADraft := models.VendorQuotation{ProcurementProjectID: projADraft.ID, QuotationID: "QA-D", VendorName: "Draft Vendor", DocumentHashSHA256: "had", ExtractionStatus: "NeedsReview", SubmissionDate: now}
	qB := models.VendorQuotation{ProcurementProjectID: projBOpen.ID, QuotationID: "QB-1", VendorName: "Beta Co", DocumentHashSHA256: "hb1", ExtractionStatus: "Completed", SubmissionDate: now}
	db.Create(&qA)
	db.Create(&qADraft)
	db.Create(&qB)

	itemPending := models.QuotationItem{VendorQuotationID: qA.ID, QuoteItemID: "QI-1", RawDescription: "Concrete C30", UnitOfMeasure: "m3", Quantity: 10, QuotedUnitPrice: 12000}
	itemUnmatched := models.QuotationItem{VendorQuotationID: qA.ID, QuoteItemID: "QI-2", RawDescription: "Mystery Pipe", UnitOfMeasure: "m", Quantity: 5, QuotedUnitPrice: 5000}
	itemB := models.QuotationItem{VendorQuotationID: qB.ID, QuoteItemID: "QI-B", RawDescription: "Steel Rebar", UnitOfMeasure: "ton", Quantity: 5, QuotedUnitPrice: 50000}
	db.Create(&itemPending)
	db.Create(&itemUnmatched)
	db.Create(&itemB)

	recPending := models.ReconciliationRecord{QuotationItemID: itemPending.ID, MasterBOQItemID: boqA.ID, ReconciliationID: "REC-1", ConfidenceScore: 0.55, MatchStatus: "PendingReview", IsHumanVerified: false}
	recB := models.ReconciliationRecord{QuotationItemID: itemB.ID, MasterBOQItemID: boqB.ID, ReconciliationID: "REC-B", ConfidenceScore: 0.60, MatchStatus: "PendingReview", IsHumanVerified: false}
	db.Create(&recPending)
	db.Create(&recB)

	// 1. Contractor gets 403
	contractorApp := setupReviewQueueTestApp(db, contractor.ID, models.RoleContractor)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/review-queue", ""},
		{"GET", "/review-queue/summary", ""},
		{"POST", "/review-queue/actions", `{"actions":[{"reconciliation_id":1,"action":"approve"}]}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		resp, _ := contractorApp.Test(req)
		if resp.StatusCode != 403 {
			t.Fatalf("%s %s expected 403 for contractor, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 2. Owner A sees only Project A OPEN items (3 total: 1 PENDING_MATCH, 1 UNMATCHED, 1 EXTRACTION_REVIEW)
	ownerAApp := setupReviewQueueTestApp(db, ownerA.ID, models.RoleLandowner)
	req := httptest.NewRequest("GET", "/review-queue/summary", nil)
	resp, _ := ownerAApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("summary expected 200, got %d", resp.StatusCode)
	}
	var sumEnv struct {
		Data struct {
			Total     int            `json:"total"`
			ByKind    map[string]int `json:"by_kind"`
			ByProject map[string]int `json:"by_project"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&sumEnv)
	if sumEnv.Data.Total != 3 || sumEnv.Data.ByKind["PENDING_MATCH"] != 1 || sumEnv.Data.ByKind["UNMATCHED"] != 1 || sumEnv.Data.ByKind["EXTRACTION_REVIEW"] != 1 {
		t.Fatalf("unexpected summary for owner A: %+v", sumEnv.Data)
	}

	// Pagination & filter by vendor
	req = httptest.NewRequest("GET", "/review-queue?vendor=Alpha&page=1&page_size=2", nil)
	resp, _ = ownerAApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("queue list expected 200, got %d", resp.StatusCode)
	}
	var listEnv struct {
		Data []ReviewQueueItem `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listEnv)
	if listEnv.Meta.Total != 3 || len(listEnv.Data) != 2 {
		t.Fatalf("expected total=3 page len=2, got total=%d len=%d", listEnv.Meta.Total, len(listEnv.Data))
	}

	// 3. Mixed actions: approve recPending (ok), override recPending with boqB from Project B (fails), nonexistent id (fails)
	payload := fmt.Sprintf(`{"actions":[
		{"reconciliation_id":%d,"action":"approve"},
		{"reconciliation_id":%d,"action":"override","master_boq_item_id":%d},
		{"reconciliation_id":99999,"action":"discard"}
	]}`, recPending.ID, recPending.ID, boqB.ID)
	req = httptest.NewRequest("POST", "/review-queue/actions", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = ownerAApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("actions expected 200, got %d", resp.StatusCode)
	}
	var actEnv struct {
		Data struct {
			Results []reviewQueueActionResult `json:"results"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&actEnv)
	if len(actEnv.Data.Results) != 3 || !actEnv.Data.Results[0].OK || actEnv.Data.Results[1].OK || actEnv.Data.Results[2].OK {
		t.Fatalf("unexpected mixed action results: %+v", actEnv.Data.Results)
	}

	// 4. Re-running matching preserves human-verified recPending!
	req = httptest.NewRequest("POST", fmt.Sprintf("/quotations/%d/reconcile", qA.ID), nil)
	resp, _ = ownerAApp.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("reconcile expected 200, got %d", resp.StatusCode)
	}
	var refreshed models.ReconciliationRecord
	db.First(&refreshed, recPending.ID)
	if refreshed.MatchStatus != "HumanApproved" || !refreshed.IsHumanVerified {
		t.Fatalf("expected HumanApproved & IsHumanVerified preserved after re-reconcile, got %+v", refreshed)
	}
}
