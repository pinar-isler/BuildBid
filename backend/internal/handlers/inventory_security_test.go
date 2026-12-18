package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/handlers"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupInventoryTestApp(t *testing.T) (*fiber.App, *gorm.DB, models.User, models.User, models.User, models.User) {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-secret-for-inventory-security-0123456789")
	t.Setenv("AI_PROVIDER", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.UserCompany{}, &models.ContractorInventoryItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prev := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prev })

	mk := func(email, role string) models.User {
		u := models.User{FullName: role, Email: email, Role: role, IsActive: true}
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("create user %s: %v", email, err)
		}
		return u
	}
	cA := mk("c1@example.com", models.RoleContractor)
	cB := mk("c2@example.com", models.RoleContractor)
	owner := mk("owner@example.com", models.RoleLandowner)
	admin := mk("admin@example.com", models.RoleAdmin)

	app := newTestApp()
	app.Use(func(c *fiber.Ctx) error {
		switch c.Get("X-Test-User") {
		case "cA":
			c.Locals(middleware.ContextUserKey, &cA)
			c.Locals(middleware.ContextUserIDKey, cA.ID)
			c.Locals(middleware.ContextRoleKey, cA.Role)
		case "cB":
			c.Locals(middleware.ContextUserKey, &cB)
			c.Locals(middleware.ContextUserIDKey, cB.ID)
			c.Locals(middleware.ContextRoleKey, cB.Role)
		case "owner":
			c.Locals(middleware.ContextUserKey, &owner)
			c.Locals(middleware.ContextUserIDKey, owner.ID)
			c.Locals(middleware.ContextRoleKey, owner.Role)
		case "admin":
			c.Locals(middleware.ContextUserKey, &admin)
			c.Locals(middleware.ContextUserIDKey, admin.ID)
			c.Locals(middleware.ContextRoleKey, admin.Role)
		}
		return c.Next()
	})
	inv := app.Group("/contractor/inventory", middleware.RequireRole(models.RoleContractor))
	inv.Get("/", handlers.ListContractorInventory)
	inv.Post("/", handlers.CreateContractorInventoryItem)
	inv.Patch("/:id", handlers.UpdateContractorInventoryItem)
	inv.Delete("/:id", handlers.DeleteContractorInventoryItem)
	inv.Post("/upload-csv", handlers.UploadContractorInventoryCSV)
	inv.Post("/precheck", handlers.PrecheckQuotationAgainstInventory)
	return app, db, cA, cB, owner, admin
}

func TestInventoryIsolationAndRoleRestriction(t *testing.T) {
	app, _, _, _, _, _ := setupInventoryTestApp(t)

	// Landowner and Admin must be denied (403).
	for _, who := range []string{"owner", "admin"} {
		req := httptest.NewRequest(http.MethodGet, "/contractor/inventory/", nil)
		req.Header.Set("X-Test-User", who)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("app.Test %s: %v", who, err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for %s, got %d", who, resp.StatusCode)
		}
	}

	// Contractor A creates an item with price 125.50 (stored as 12550 minor units).
	payload, _ := json.Marshal(map[string]any{
		"item_name":      "Portland Cement",
		"unit":           "bag",
		"stock_quantity": 50.5,
		"unit_price":     125.50,
	})
	req := httptest.NewRequest(http.MethodPost, "/contractor/inventory/", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", "cA")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var createEnv struct {
		Data models.ContractorInventoryItem `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&createEnv)
	if createEnv.Data.UnitPrice != services.ToMinorUnits(125.50) {
		t.Fatalf("expected minor units 12550, got %d", createEnv.Data.UnitPrice)
	}

	// Contractor B cannot see Contractor A's item in list.
	reqListB := httptest.NewRequest(http.MethodGet, "/contractor/inventory/", nil)
	reqListB.Header.Set("X-Test-User", "cB")
	respB, _ := app.Test(reqListB)
	var listEnv struct {
		Data []models.ContractorInventoryItem `json:"data"`
	}
	_ = json.NewDecoder(respB.Body).Decode(&listEnv)
	if len(listEnv.Data) != 0 {
		t.Fatalf("expected contractor B to see 0 items, got %d", len(listEnv.Data))
	}

	// Contractor B cannot update or delete Contractor A's item.
	reqDelB := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/contractor/inventory/%d", createEnv.Data.ID), nil)
	reqDelB.Header.Set("X-Test-User", "cB")
	respDelB, _ := app.Test(reqDelB)
	if respDelB.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when contractor B deletes A's item, got %d", respDelB.StatusCode)
	}
}

func TestInventoryValidationRejectsMissingUnitAndNegativeNumbers(t *testing.T) {
	app, _, _, _, _, _ := setupInventoryTestApp(t)

	// Missing unit must fail with 400.
	bad1, _ := json.Marshal(map[string]any{"item_name": "Steel Rebar", "stock_quantity": 10, "unit_price": 50})
	r1 := httptest.NewRequest(http.MethodPost, "/contractor/inventory/", bytes.NewReader(bad1))
	r1.Header.Set("Content-Type", "application/json")
	r1.Header.Set("X-Test-User", "cA")
	resp1, _ := app.Test(r1)
	if resp1.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing unit, got %d", resp1.StatusCode)
	}

	// Negative unit_price must fail with 400.
	bad2, _ := json.Marshal(map[string]any{"item_name": "Steel Rebar", "unit": "ton", "stock_quantity": 10, "unit_price": -5})
	r2 := httptest.NewRequest(http.MethodPost, "/contractor/inventory/", bytes.NewReader(bad2))
	r2.Header.Set("Content-Type", "application/json")
	r2.Header.Set("X-Test-User", "cA")
	resp2, _ := app.Test(r2)
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative unit_price, got %d", resp2.StatusCode)
	}
}

func TestInventoryPrecheckDoesNotLeakErrors(t *testing.T) {
	app, _, _, _, _, _ := setupInventoryTestApp(t)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "quote.pdf")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write([]byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n"))
	_ = w.Close()

	req := httptest.NewRequest(http.MethodPost, "/contractor/inventory/precheck", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-Test-User", "cA")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("precheck: %v", err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 EXTRACTION_UNAVAILABLE, got %d", resp.StatusCode)
	}
	var env apperrors.ErrorEnvelope
	_ = json.NewDecoder(resp.Body).Decode(&env)
	if env.Error.Code != apperrors.CodeExtractionUnavailable {
		t.Fatalf("expected code %s, got %s", apperrors.CodeExtractionUnavailable, env.Error.Code)
	}
	if strings.Contains(env.Error.Message, "GEMINI_API_KEY") || strings.Contains(env.Error.Message, "OPENAI_API_KEY") {
		t.Fatalf("error message leaked env var names: %s", env.Error.Message)
	}
}
