package handlers

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"testing"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func TestChangePasswordWithCredentials(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	oldHash, err := services.HashPassword("OldPass123!")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	user := models.User{
		FullName:     "Test User",
		Email:        "user-pw@test.local",
		PasswordHash: oldHash,
		Role:         models.RoleLandowner,
		IsActive:     true,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			var appErr *apperrors.AppError
			if errors.As(err, &appErr) {
				return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{Code: appErr.Code, Message: appErr.Message},
				})
			}
			return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
		},
	})
	app.Post("/auth/change-password-credentials", func(c *fiber.Ctx) error {
		return changePasswordWithCredentialsWithDB(db, c)
	})

	// Wrong current password -> 401
	badReq := httptest.NewRequest("POST", "/auth/change-password-credentials", bytes.NewBufferString(`{"email":"user-pw@test.local","current_password":"Wrong123!","new_password":"NewPass123!"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badResp, _ := app.Test(badReq)
	if badResp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("wrong current password status = %d, want 401", badResp.StatusCode)
	}

	// Weak new password -> 400
	weakReq := httptest.NewRequest("POST", "/auth/change-password-credentials", bytes.NewBufferString(`{"email":"user-pw@test.local","current_password":"OldPass123!","new_password":"123"}`))
	weakReq.Header.Set("Content-Type", "application/json")
	weakResp, _ := app.Test(weakReq)
	if weakResp.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("weak new password status = %d, want 400", weakResp.StatusCode)
	}

	// Valid credentials -> 200 and password hash updated
	okReq := httptest.NewRequest("POST", "/auth/change-password-credentials", bytes.NewBufferString(`{"email":"user-pw@test.local","current_password":"OldPass123!","new_password":"NewPass123!"}`))
	okReq.Header.Set("Content-Type", "application/json")
	okResp, _ := app.Test(okReq)
	if okResp.StatusCode != fiber.StatusOK {
		t.Fatalf("valid change password status = %d, want 200", okResp.StatusCode)
	}

	var updated models.User
	db.First(&updated, user.ID)
	if !services.VerifyPassword(updated.PasswordHash, "NewPass123!") {
		t.Fatal("expected password hash to be updated to NewPass123!")
	}
}
