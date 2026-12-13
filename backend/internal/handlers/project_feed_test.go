package handlers

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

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
		Status:     "Open",
	}
	p2 := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-CLOSED-1",
		Title:      "Closed Tender",
		ClientName: "Beta Dev",
		Location:   "Ankara",
		Currency:   "USD",
		Status:     "CLOSED",
	}
	p3 := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-OPEN-2",
		Title:      "Newest Open Tender",
		ClientName: "Gamma Dev",
		Location:   "Izmir",
		Currency:   "EUR",
		Status:     "Open",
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
