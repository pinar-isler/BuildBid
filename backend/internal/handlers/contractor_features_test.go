package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

func setupContractorFeaturesTest(t *testing.T) (*fiber.App, *gorm.DB, models.ProcurementProject, models.User, models.User, models.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.UserCompany{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
		&models.ActivityLog{},
		&models.TenderWatch{},
		&models.BidDraft{},
		&models.ContractorInventoryItem{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prev := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prev })

	owner := models.User{Email: "cft_owner@example.com", Role: models.RoleLandowner, FullName: "Owner", IsActive: true}
	conA := models.User{Email: "cft_cona@example.com", Role: models.RoleContractor, FullName: "Con A", CompanyName: "Alpha Co", IsActive: true}
	conB := models.User{Email: "cft_conb@example.com", Role: models.RoleContractor, FullName: "Con B", CompanyName: "Beta Co", IsActive: true}
	db.Create(&owner)
	db.Create(&conA)
	db.Create(&conB)

	deadline := time.Now().UTC().Add(48 * time.Hour)
	proj := models.ProcurementProject{
		OwnerID:            &owner.ID,
		ProjectID:          "TND-CF-1",
		Title:              "Contractor Feature Tender",
		Currency:           "TRY",
		Status:             models.ProjectStatusOpen,
		SubmissionDeadline: &deadline,
	}
	db.Create(&proj)
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: conA.ID})
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: conB.ID})
	db.Create(&models.MasterBOQItem{ProcurementProjectID: proj.ID, ItemCode: "BOQ-01", Description: "Concrete C30", UnitOfMeasure: "m3", EstimatedQuantity: 10, EstimatedUnitPrice: 100})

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
	app.Post("/projects/:id/watch", WatchTender)
	app.Delete("/projects/:id/watch", UnwatchTender)
	app.Get("/contractor/watchlist", ListWatchedTenders)
	app.Get("/projects/:id/bid-template.csv", DownloadBidTemplateCSV)
	app.Get("/projects/:id/bid-draft", GetBidDraft)
	app.Put("/projects/:id/bid-draft", SaveBidDraft)
	app.Post("/projects/:id/bid-draft/submit", SubmitBidDraft)
	app.Post("/quotations/:id/withdraw", WithdrawQuotation)
	app.Get("/quotations/:id/receipt", GetQuotationReceipt)
	return app, db, proj, owner, conA, conB
}

func TestContractorWatchlistTemplateDraftSubmitWithdrawReceipt(t *testing.T) {
	app, db, proj, owner, _, _ := setupContractorFeaturesTest(t)

	// 1. Watchlist isolation
	wReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/watch", proj.ID), nil)
	wReq.Header.Set("X-Actor", "conA")
	if resp, _ := app.Test(wReq); resp.StatusCode != 200 {
		t.Fatalf("watch failed: %d", resp.StatusCode)
	}
	wlB := httptest.NewRequest(http.MethodGet, "/contractor/watchlist", nil)
	wlB.Header.Set("X-Actor", "conB")
	wlBResp, _ := app.Test(wlB)
	var wlEnv struct {
		Data []models.TenderWatch `json:"data"`
	}
	_ = json.NewDecoder(wlBResp.Body).Decode(&wlEnv)
	if len(wlEnv.Data) != 0 {
		t.Fatalf("contractor B must not see A's watchlist, got %d", len(wlEnv.Data))
	}

	// 2. Bid template CSV contains BOQ item_code
	tReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/bid-template.csv", proj.ID), nil)
	tReq.Header.Set("X-Actor", "conA")
	tResp, _ := app.Test(tReq)
	csvBytes, _ := io.ReadAll(tResp.Body)
	if tResp.StatusCode != 200 || !strings.Contains(string(csvBytes), "BOQ-01") {
		t.Fatalf("unexpected bid template: status=%d body=%s", tResp.StatusCode, string(csvBytes))
	}

	// 3. Save private draft -> owner receives NO notification, conB sees nil
	draftPayload, _ := json.Marshal(map[string]any{
		"vendor_name":   "Alpha Co",
		"currency":      "TRY",
		"tax_included":  true,
		"validity_days": 45,
		"delivery_days": 14,
		"items": []map[string]any{
			{"item_code": "BOQ-01", "description": "Concrete C30", "unit": "m3", "quantity": 10, "quoted_unit_price": 12500},
		},
	})
	dReq := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/projects/%d/bid-draft", proj.ID), bytes.NewReader(draftPayload))
	dReq.Header.Set("Content-Type", "application/json")
	dReq.Header.Set("X-Actor", "conA")
	if resp, _ := app.Test(dReq); resp.StatusCode != 200 {
		t.Fatalf("save draft failed: %d", resp.StatusCode)
	}
	var notifCount int64
	db.Model(&models.Notification{}).Where("user_id = ?", owner.ID).Count(&notifCount)
	if notifCount != 0 {
		t.Fatalf("draft must never notify owner, got %d notifications", notifCount)
	}
	gdB := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/bid-draft", proj.ID), nil)
	gdB.Header.Set("X-Actor", "conB")
	gdBResp, _ := app.Test(gdB)
	var gdBEnv struct {
		Data *models.BidDraft `json:"data"`
	}
	_ = json.NewDecoder(gdBResp.Body).Decode(&gdBEnv)
	if gdBEnv.Data != nil {
		t.Fatalf("contractor B must not read A's draft")
	}

	// 4. Submit draft -> creates quotation with exact BOQ match + SHA-256 receipt
	sReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/bid-draft/submit", proj.ID), nil)
	sReq.Header.Set("X-Actor", "conA")
	sResp, _ := app.Test(sReq)
	if sResp.StatusCode != http.StatusCreated {
		t.Fatalf("submit draft status=%d want 201", sResp.StatusCode)
	}
	var sEnv struct {
		Data struct {
			Quotation     models.VendorQuotation `json:"quotation"`
			ReceiptSHA256 string                 `json:"receipt_sha256"`
		} `json:"data"`
	}
	_ = json.NewDecoder(sResp.Body).Decode(&sEnv)
	if sEnv.Data.ReceiptSHA256 == "" || sEnv.Data.Quotation.TotalQuotedAmount != 125000 {
		t.Fatalf("unexpected submitted draft result: %+v", sEnv.Data)
	}

	// 5. Contractor B cannot fetch A's receipt (403)
	recB := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/quotations/%d/receipt", sEnv.Data.Quotation.ID), nil)
	recB.Header.Set("X-Actor", "conB")
	if resp, _ := app.Test(recB); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when conB reads A's receipt, got %d", resp.StatusCode)
	}

	// 6. Withdraw blocked for conB (403), allowed for conA (200)
	wb := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/quotations/%d/withdraw", sEnv.Data.Quotation.ID), nil)
	wb.Header.Set("X-Actor", "conB")
	if resp, _ := app.Test(wb); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when conB withdraws A's bid, got %d", resp.StatusCode)
	}
	wa := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/quotations/%d/withdraw", sEnv.Data.Quotation.ID), nil)
	wa.Header.Set("X-Actor", "conA")
	if resp, _ := app.Test(wa); resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when conA withdraws own bid, got %d", resp.StatusCode)
	}
}
