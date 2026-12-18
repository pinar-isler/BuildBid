package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/handlers"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/routes"
	"buildbid/backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-secret-for-auth-otp-security-0123456789")
	t.Setenv("APP_ENV", "test")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "")
	t.Setenv("EXPOSE_DEV_OTP", "true")
	t.Setenv("OTP_DEV_LOG", "false")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.UserCompany{}, &models.EmailVerificationCode{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prev := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prev })
	return db
}

func newTestApp() *fiber.App {
	return fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if ae, ok := err.(*apperrors.AppError); ok {
				return c.Status(ae.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{Code: ae.Code, Message: ae.Message},
				})
			}
			if fe, ok := err.(*fiber.Error); ok {
				return c.Status(fe.Code).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{Message: fe.Message},
				})
			}
			return c.Status(http.StatusInternalServerError).SendString(err.Error())
		},
	})
}

func TestLegacySignupRouteDisabled(t *testing.T) {
	setupAuthTestDB(t)
	app := newTestApp()
	routes.SetupRoutes(app)

	body, _ := json.Marshal(map[string]string{
		"full_name": "Bypass Attempt",
		"email":     "bypass@example.com",
		"password":  "StrongPass123!",
		"role":      "CONTRACTOR",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
		t.Fatalf("expected legacy /auth/signup to be disabled, got %d", resp.StatusCode)
	}

	var count int64
	config.DB.Model(&models.User{}).Where("email = ?", "bypass@example.com").Count(&count)
	if count != 0 {
		t.Fatalf("expected no user created via legacy signup, got %d", count)
	}
}

func TestSignupHandlerReturnsGone(t *testing.T) {
	setupAuthTestDB(t)
	app := newTestApp()
	app.Post("/signup", handlers.Signup)

	req := httptest.NewRequest(http.MethodPost, "/signup", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d", resp.StatusCode)
	}
}

func TestLoginRejectsUnverifiedAndAllowsVerified(t *testing.T) {
	db := setupAuthTestDB(t)
	hash, err := services.HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}

	unverified := models.User{
		FullName:     "Unverified User",
		Email:        "unverified@example.com",
		PasswordHash: hash,
		Role:         models.RoleContractor,
		IsActive:     true,
	}
	if err := db.Create(&unverified).Error; err != nil {
		t.Fatalf("create unverified: %v", err)
	}

	now := time.Now().UTC()
	verified := models.User{
		FullName:        "Verified User",
		Email:           "verified@example.com",
		PasswordHash:    hash,
		Role:            models.RoleContractor,
		IsActive:        true,
		EmailVerifiedAt: &now,
	}
	if err := db.Create(&verified).Error; err != nil {
		t.Fatalf("create verified: %v", err)
	}

	app := newTestApp()
	app.Post("/login", handlers.Login)

	// Unverified must get 403 EMAIL_NOT_VERIFIED
	b1, _ := json.Marshal(map[string]string{"email": "unverified@example.com", "password": "StrongPass123!"})
	r1 := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(b1))
	r1.Header.Set("Content-Type", "application/json")
	resp1, err := app.Test(r1)
	if err != nil {
		t.Fatalf("app.Test unverified: %v", err)
	}
	if resp1.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unverified user, got %d", resp1.StatusCode)
	}
	var env apperrors.ErrorEnvelope
	_ = json.NewDecoder(resp1.Body).Decode(&env)
	if env.Error.Code != apperrors.CodeEmailNotVerified {
		t.Fatalf("expected code %s, got %s", apperrors.CodeEmailNotVerified, env.Error.Code)
	}

	// Verified must get 200
	b2, _ := json.Marshal(map[string]string{"email": "verified@example.com", "password": "StrongPass123!"})
	r2 := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(b2))
	r2.Header.Set("Content-Type", "application/json")
	resp2, err := app.Test(r2)
	if err != nil {
		t.Fatalf("app.Test verified: %v", err)
	}
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for verified user, got %d", resp2.StatusCode)
	}
}

func TestSignupRequestCodeNeverReturnsDevCode(t *testing.T) {
	setupAuthTestDB(t)
	app := newTestApp()
	app.Post("/request-code", handlers.SignupRequestCode)

	body, _ := json.Marshal(map[string]string{
		"full_name": "New Contractor",
		"email":     "newcontractor@example.com",
		"password":  "StrongPass123!",
		"role":      "CONTRACTOR",
	})
	req := httptest.NewRequest(http.MethodPost, "/request-code", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	data, _ := payload["data"].(map[string]any)
	if _, exists := data["dev_code"]; exists {
		t.Fatalf("dev_code must NEVER be returned in API response, got %v", data["dev_code"])
	}
}

func TestValidateSMTPConfigInProduction(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "")
	if err := services.ValidateSMTPConfig(); err == nil {
		t.Fatalf("expected error in production without SMTP config")
	}
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "noreply@example.com")
	if err := services.ValidateSMTPConfig(); err != nil {
		t.Fatalf("expected nil with SMTP configured, got %v", err)
	}
}
