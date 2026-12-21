package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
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

func setupTitleDeedTestApp(t *testing.T) (*fiber.App, models.ProcurementProject) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.TitleDeedRecord{}, &models.TitleDeedRevision{}, &models.ShareholderEquity{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	owner := models.User{
		Email:    "owner-deed@example.com",
		FullName: "Owner Deed",
		Role:     models.RoleLandowner,
	}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatalf("create owner: %v", err)
	}
	project := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "TND-DEED-001",
		Title:      "Deed Test Project",
		ClientName: "Test Client",
		Currency:   "TRY",
		Status:     "Open",
	}
	if err := db.Create(&project).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			var appErr *apperrors.AppError
			if errors.As(err, &appErr) {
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
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.ContextUserIDKey, owner.ID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		return c.Next()
	})
	app.Post("/api/v1/projects/:projectId/title-deed/upload", UploadTitleDeedFile)
	return app, project
}

func makeMultipartUploadRequest(t *testing.T, url, fieldName, fileName string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest("POST", url, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func TestUploadTitleDeedFileNoFallbackWhenAIUnavailable(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	app, project := setupTitleDeedTestApp(t)
	req := makeMultipartUploadRequest(t, "/api/v1/projects/1/title-deed/upload", "file", "tapu.pdf", []byte("%PDF-1.4\nProvince: Istanbul\n%%EOF"))
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != fiber.StatusServiceUnavailable {
		t.Fatalf("expected 503 EXTRACTION_UNAVAILABLE, got %d", resp.StatusCode)
	}

	var env apperrors.ErrorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if env.Error.Code != apperrors.CodeExtractionUnavailable {
		t.Fatalf("expected code %s, got %s", apperrors.CodeExtractionUnavailable, env.Error.Code)
	}
	for _, forbidden := range []string{"Şile", "Balibey", "G22-B-04", "Primary Landowner", "12345678901"} {
		if strings.Contains(env.Error.Message, forbidden) {
			t.Fatalf("unexpected fallback string %q in response", forbidden)
		}
	}

	var count int64
	config.DB.Model(&models.TitleDeedRecord{}).Where("procurement_project_id = ?", project.ID).Count(&count)
	if count != 0 {
		t.Fatalf("expected no title deed record saved on unavailable extraction, got %d", count)
	}
	config.DB.Model(&models.ShareholderEquity{}).Count(&count)
	if count != 0 {
		t.Fatalf("expected no shareholder equity saved on unavailable extraction, got %d", count)
	}
}

func TestUploadTitleDeedFileDoesNotLeakRawProviderError(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "dummy-key")
	t.Setenv("AI_PROVIDER", "unsupported-provider")

	app, _ := setupTitleDeedTestApp(t)
	req := makeMultipartUploadRequest(t, "/api/v1/projects/1/title-deed/upload", "file", "tapu.pdf", []byte("%PDF-1.4\ntest\n%%EOF"))
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != fiber.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", resp.StatusCode)
	}

	var env apperrors.ErrorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if strings.Contains(env.Error.Message, "unsupported-provider") {
		t.Fatalf("raw provider error leaked to client: %s", env.Error.Message)
	}
}

func TestUploadTitleDeedFileRunsValidateUploadFirst(t *testing.T) {
	app, _ := setupTitleDeedTestApp(t)

	// Disallowed extension (.csv) should be rejected by ValidateUpload with 415 FILE_TYPE_NOT_ALLOWED.
	req := makeMultipartUploadRequest(t, "/api/v1/projects/1/title-deed/upload", "file", "../bad.csv", []byte("a,b\n1,2\n"))
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != fiber.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 from ValidateUpload, got %d", resp.StatusCode)
	}

	var env apperrors.ErrorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if env.Error.Code != apperrors.CodeFileTypeNotAllowed {
		t.Fatalf("expected %s, got %s", apperrors.CodeFileTypeNotAllowed, env.Error.Code)
	}
}
