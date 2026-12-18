package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupFeedTestApp(db *gorm.DB, userID uint, role string) *fiber.App {
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := err.(*apperrors.AppError); ok {
				return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{
						Code:    appErr.Code,
						Message: appErr.Message,
					},
				})
			}
			return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
		},
	})
	if userID > 0 {
		app.Use(func(c *fiber.Ctx) error {
			c.Locals(middleware.ContextUserIDKey, userID)
			c.Locals(middleware.ContextRoleKey, role)
			return c.Next()
		})
	}
	app.Get("/projects/feed", func(c *fiber.Ctx) error {
		return getAvailableTendersFeedWithDB(db, c)
	})
	return app
}

func TestGetAvailableTendersFeed_NewestFirstAndIsolated(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ownerID := uint(10)
	contractorID := uint(20)

	p1 := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-OPEN-1",
		Title:      "First Open Tender",
		ClientName: "Alpha Dev",
		Location:   "Istanbul",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	}
	p2 := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-CLOSED-1",
		Title:      "Closed Tender",
		ClientName: "Beta Dev",
		Location:   "Ankara",
		Currency:   "USD",
		Status:     models.ProjectStatusClosed,
	}
	p3 := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-OPEN-2",
		Title:      "Newest Open Tender",
		ClientName: "Gamma Dev",
		Location:   "Izmir",
		Currency:   "EUR",
		Status:     models.ProjectStatusOpen,
	}
	for _, p := range []*models.ProcurementProject{&p1, &p2, &p3} {
		if err := db.Create(p).Error; err != nil {
			t.Fatalf("create project: %v", err)
		}
	}

	// Add sensitive BOQ and competitor quotation rows that must never leak in feed.
	if err := db.Create(&models.MasterBOQItem{
		ProcurementProjectID: p1.ID,
		ItemCode:             "CONC-01",
		Description:          "Secret BOQ Concrete",
		UnitOfMeasure:        "m3",
		EstimatedQuantity:    100,
		EstimatedUnitPrice:   2500,
	}).Error; err != nil {
		t.Fatalf("create boq: %v", err)
	}
	if err := db.Create(&models.VendorQuotation{
		ProcurementProjectID: p1.ID,
		QuotationID:          "QUO-COMPETITOR",
		VendorName:           "Competitor Co",
		DocumentHashSHA256:   "secret-hash-1",
		TotalQuotedAmount:    999900,
		ExtractionStatus:     "Completed",
	}).Error; err != nil {
		t.Fatalf("create quotation: %v", err)
	}

	// Contractor has joined p1 only.
	if err := db.Create(&models.ProjectParticipant{
		ProjectID: p1.ID,
		UserID:    contractorID,
	}).Error; err != nil {
		t.Fatalf("create participant: %v", err)
	}

	app := setupFeedTestApp(db, contractorID, models.RoleContractor)
	resp, err := app.Test(httptest.NewRequest("GET", "/projects/feed", nil))
	if err != nil {
		t.Fatalf("feed request: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, string(bodyBytes))
	}

	raw := string(bodyBytes)
	for _, forbidden := range []string{"Secret BOQ Concrete", "Competitor Co", "owner_id", "master_boq_items", "vendor_quotations"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("feed leaked forbidden data %q in payload: %s", forbidden, raw)
		}
	}

	var parsed struct {
		Data []FeedTenderSummary `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		t.Fatalf("unmarshal feed: %v", err)
	}
	if len(parsed.Data) != 2 || parsed.Meta.Total != 2 {
		t.Fatalf("feed count = %d (meta=%d), want 2", len(parsed.Data), parsed.Meta.Total)
	}
	if parsed.Data[0].ProjectID != "TND-OPEN-2" || parsed.Data[0].Joined {
		t.Fatalf("unexpected first item: %+v", parsed.Data[0])
	}
	if parsed.Data[1].ProjectID != "TND-OPEN-1" || !parsed.Data[1].Joined {
		t.Fatalf("unexpected second item: %+v", parsed.Data[1])
	}
}

func TestGetAvailableTendersFeed_UnauthenticatedReturns401(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	app := setupFeedTestApp(db, 0, "")
	resp, err := app.Test(httptest.NewRequest("GET", "/projects/feed", nil))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestProjectStatusValidationAndNormalization(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.Notification{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	owner := models.User{Email: "owner-status@test.local", FullName: "Owner Status", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)

	// Legacy lowercase/unknown statuses get normalized by migration helper.
	db.Create(&models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-LEG-1", Title: "Legacy Open", ClientName: "C", Currency: "TRY", Status: "Open"})
	db.Create(&models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-LEG-2", Title: "Legacy Bad", ClientName: "C", Currency: "TRY", Status: "BogusStatus"})
	if err := config.NormalizeProjectStatuses(db); err != nil {
		t.Fatalf("NormalizeProjectStatuses failed: %v", err)
	}

	var leg1, leg2 models.ProcurementProject
	db.Where("project_id = ?", "TND-LEG-1").First(&leg1)
	db.Where("project_id = ?", "TND-LEG-2").First(&leg2)
	if leg1.Status != models.ProjectStatusOpen || leg2.Status != models.ProjectStatusDraft {
		t.Fatalf("unexpected normalized statuses: leg1=%q leg2=%q", leg1.Status, leg2.Status)
	}

	app := setupFeedTestApp(db, owner.ID, models.RoleLandowner)
	app.Post("/projects", CreateProject)

	// Empty status defaults to DRAFT.
	reqDefault := httptest.NewRequest("POST", "/projects", bytes.NewBufferString(`{"project_id":"TND-DEF-1","title":"Default Draft","client_name":"C","currency":"TRY"}`))
	reqDefault.Header.Set("Content-Type", "application/json")
	respDefault, _ := app.Test(reqDefault)
	if respDefault.StatusCode != fiber.StatusCreated {
		t.Fatalf("create default status = %d, want 201", respDefault.StatusCode)
	}
	var created struct {
		Data models.ProcurementProject `json:"data"`
	}
	_ = json.NewDecoder(respDefault.Body).Decode(&created)
	if created.Data.Status != models.ProjectStatusDraft {
		t.Fatalf("expected default status DRAFT, got %q", created.Data.Status)
	}

	// Invalid status is rejected with 400.
	reqInvalid := httptest.NewRequest("POST", "/projects", bytes.NewBufferString(`{"project_id":"TND-BAD-1","title":"Bad Status","client_name":"C","currency":"TRY","status":"UNKNOWN"}`))
	reqInvalid.Header.Set("Content-Type", "application/json")
	respInvalid, _ := app.Test(reqInvalid)
	if respInvalid.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d", respInvalid.StatusCode)
	}
}
