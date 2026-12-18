package handlers

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

const (
	otpTTL            = 10 * time.Minute
	otpResendCooldown = 60 * time.Second
	otpMaxAttempts    = 5
)

type SignupVerifyRequest struct {
	FullName    string `json:"full_name"`
	Email       string `json:"email"`
	Password    string `json:"password"`
	Role        string `json:"role"`
	CompanyName string `json:"company_name"`
	Code        string `json:"code"`
}

type LoginVerifyRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

func maskEmail(email string) string {
	parts := strings.SplitN(strings.TrimSpace(email), "@", 2)
	if len(parts) != 2 {
		return "***"
	}
	local, domain := parts[0], parts[1]
	if len(local) <= 1 {
		return "*@" + domain
	}
	if len(local) <= 3 {
		return local[:1] + "**@" + domain
	}
	return local[:2] + strings.Repeat("*", min(len(local)-2, 4)) + "@" + domain
}

func issueEmailOTP(email, purpose string) (fiber.Map, error) {
	now := time.Now().UTC()

	// Enforce resend cooldown.
	var latest models.EmailVerificationCode
	if err := config.DB.
		Where("email = ? AND purpose = ?", email, purpose).
		Order("created_at DESC, id DESC").
		First(&latest).Error; err == nil {
		elapsed := now.Sub(latest.CreatedAt)
		if latest.ConsumedAt == nil && elapsed < otpResendCooldown {
			waitSec := int((otpResendCooldown - elapsed).Seconds()) + 1
			return nil, apperrors.New(
				fiber.StatusTooManyRequests,
				apperrors.CodeRateLimited,
				fmt.Sprintf("Please wait %d seconds before requesting a new code.", waitSec),
			)
		}
	}

	code, err := services.GenerateOTPCode()
	if err != nil {
		return nil, apperrors.Internal("Failed to generate verification code.", err)
	}

	// Mark prior unconsumed codes for this email & purpose as consumed so only the newest code is valid.
	_ = config.DB.Model(&models.EmailVerificationCode{}).
		Where("email = ? AND purpose = ? AND consumed_at IS NULL", email, purpose).
		Update("consumed_at", &now).Error

	record := models.EmailVerificationCode{
		Email:     email,
		Purpose:   purpose,
		CodeHash:  services.HashOTPCode(email, purpose, code),
		Attempts:  0,
		ExpiresAt: now.Add(otpTTL),
	}
	if err := config.DB.Create(&record).Error; err != nil {
		return nil, apperrors.Internal("Failed to store verification code.", err)
	}

	sentViaSMTP, mailErr := services.SendVerificationCodeEmail(email, purpose, code)
	if mailErr != nil {
		log.Printf("verification email delivery failed for purpose=%s: %v", purpose, mailErr)
		return nil, apperrors.New(fiber.StatusServiceUnavailable, apperrors.CodeInternalError, "Verification email service is currently unavailable. Please try again later.")
	}

	delivery := "email"
	if !sentViaSMTP {
		delivery = "console_log"
	}

	return fiber.Map{
		"masked_email":         maskEmail(email),
		"expires_in_seconds":   int(otpTTL.Seconds()),
		"resend_after_seconds": int(otpResendCooldown.Seconds()),
		"delivery":             delivery,
	}, nil
}

func verifyAndConsumeEmailOTP(email, purpose, rawCode string) error {
	code := strings.TrimSpace(rawCode)
	if len(code) != 6 {
		return apperrors.BadRequest("Please enter the 6-digit verification code.")
	}
	for _, ch := range code {
		if ch < '0' || ch > '9' {
			return apperrors.BadRequest("Verification code must contain only digits.")
		}
	}

	var record models.EmailVerificationCode
	if err := config.DB.
		Where("email = ? AND purpose = ? AND consumed_at IS NULL", email, purpose).
		Order("created_at DESC, id DESC").
		First(&record).Error; err != nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Verification code is invalid or expired. Please request a new code.")
	}

	now := time.Now().UTC()
	if now.After(record.ExpiresAt) {
		_ = config.DB.Model(&record).Update("consumed_at", &now).Error
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Verification code has expired. Please request a new code.")
	}

	if record.Attempts >= otpMaxAttempts {
		_ = config.DB.Model(&record).Update("consumed_at", &now).Error
		return apperrors.New(http.StatusTooManyRequests, apperrors.CodeRateLimited, "Too many incorrect attempts. Please request a new verification code.")
	}

	if !services.VerifyOTPCodeHash(email, purpose, code, record.CodeHash) {
		newAttempts := record.Attempts + 1
		updates := map[string]any{"attempts": newAttempts}
		if newAttempts >= otpMaxAttempts {
			updates["consumed_at"] = &now
		}
		_ = config.DB.Model(&record).Updates(updates).Error
		remaining := otpMaxAttempts - newAttempts
		if remaining <= 0 {
			return apperrors.New(http.StatusTooManyRequests, apperrors.CodeRateLimited, "Too many incorrect attempts. Please request a new verification code.")
		}
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, fmt.Sprintf("Incorrect verification code. %d attempt(s) remaining.", remaining))
	}

	if err := config.DB.Model(&record).Update("consumed_at", &now).Error; err != nil {
		return apperrors.Internal("Failed to finalize verification.", err)
	}
	return nil
}

// SignupRequestCode validates signup fields and sends a 6-digit verification code to the provided email.
func SignupRequestCode(c *fiber.Ctx) error {
	var req SignupRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	fullName := strings.TrimSpace(req.FullName)
	email := services.NormalizeEmail(req.Email)
	role := strings.ToUpper(strings.TrimSpace(req.Role))

	var details []apperrors.FieldDetail
	if len(fullName) < 2 {
		details = append(details, apperrors.FieldDetail{Field: "full_name", Message: "Full name must be at least 2 characters."})
	}
	if !services.ValidateEmail(email) {
		details = append(details, apperrors.FieldDetail{Field: "email", Message: "Please enter a valid email address."})
	}
	if err := services.ValidatePassword(req.Password); err != nil {
		details = append(details, apperrors.FieldDetail{Field: "password", Message: err.Error()})
	}
	if role == "" {
		role = models.RoleLandowner
	}
	if role != models.RoleLandowner && role != models.RoleContractor {
		details = append(details, apperrors.FieldDetail{Field: "role", Message: "Role must be LANDOWNER or CONTRACTOR."})
	}
	if len(details) > 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, details...)
	}

	var existing models.User
	if err := config.DB.Where("email = ?", email).First(&existing).Error; err == nil {
		return apperrors.Conflict("An account with this email already exists.")
	}

	meta, err := issueEmailOTP(email, models.OTPPurposeSignup)
	if err != nil {
		return err
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, meta, "Verification code sent to your email.")
}

// SignupVerifyCode verifies the 6-digit email code and creates the authenticated user account.
func SignupVerifyCode(c *fiber.Ctx) error {
	var req SignupVerifyRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	fullName := strings.TrimSpace(req.FullName)
	email := services.NormalizeEmail(req.Email)
	companyName := strings.TrimSpace(req.CompanyName)
	role := strings.ToUpper(strings.TrimSpace(req.Role))
	if role == "" {
		role = models.RoleLandowner
	}

	var details []apperrors.FieldDetail
	if len(fullName) < 2 {
		details = append(details, apperrors.FieldDetail{Field: "full_name", Message: "Full name must be at least 2 characters."})
	}
	if !services.ValidateEmail(email) {
		details = append(details, apperrors.FieldDetail{Field: "email", Message: "Please enter a valid email address."})
	}
	if err := services.ValidatePassword(req.Password); err != nil {
		details = append(details, apperrors.FieldDetail{Field: "password", Message: err.Error()})
	}
	if role != models.RoleLandowner && role != models.RoleContractor {
		details = append(details, apperrors.FieldDetail{Field: "role", Message: "Role must be LANDOWNER or CONTRACTOR."})
	}
	if len(details) > 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, details...)
	}

	var existing models.User
	if err := config.DB.Where("email = ?", email).First(&existing).Error; err == nil {
		return apperrors.Conflict("An account with this email already exists.")
	}

	if err := verifyAndConsumeEmailOTP(email, models.OTPPurposeSignup, req.Code); err != nil {
		return err
	}

	hash, err := services.HashPassword(req.Password)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	verifiedAt := time.Now().UTC()
	user := models.User{
		FullName:        fullName,
		Email:           email,
		PasswordHash:    hash,
		Role:            role,
		CompanyName:     companyName,
		IsActive:        true,
		EmailVerifiedAt: &verifiedAt,
	}
	if err := config.DB.Create(&user).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return apperrors.Conflict("An account with this email already exists.")
		}
		return apperrors.Internal(messages.ErrInternal, err)
	}
	if companyName != "" {
		company := models.UserCompany{
			UserID:    user.ID,
			Name:      companyName,
			IsDefault: true,
		}
		if err := config.DB.Create(&company).Error; err == nil {
			user.Companies = []models.UserCompany{company}
		}
	}

	secret, err := services.GetJWTSecret()
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	now := time.Now().UTC()
	token, err := services.SignSessionToken(&user, secret, now)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	setAuthCookie(c, token)
	return apperrors.WriteSuccess(c, fiber.StatusCreated, user, "Email verified and account created successfully.")
}

// LoginRequestCode verifies email + password and sends a 6-digit sign-in verification code.
func LoginRequestCode(c *fiber.Ctx) error {
	var req LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	email := services.NormalizeEmail(req.Email)
	if !services.ValidateEmail(email) || req.Password == "" {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or password.")
	}

	var user models.User
	if err := config.DB.Where("email = ?", email).First(&user).Error; err != nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or password.")
	}
	if !services.VerifyPassword(user.PasswordHash, req.Password) {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or password.")
	}
	if !user.IsActive {
		return apperrors.New(http.StatusForbidden, apperrors.CodeAuthForbidden, "This account is inactive. Please contact an administrator.")
	}
	if user.EmailVerifiedAt == nil {
		return apperrors.New(http.StatusForbidden, apperrors.CodeEmailNotVerified, "Please verify your email address before signing in.")
	}

	meta, err := issueEmailOTP(email, models.OTPPurposeLogin)
	if err != nil {
		return err
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, meta, "Verification code sent to your email.")
}

// LoginVerifyCode verifies email + password + 6-digit OTP code and creates the session.
func LoginVerifyCode(c *fiber.Ctx) error {
	var req LoginVerifyRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	email := services.NormalizeEmail(req.Email)
	if !services.ValidateEmail(email) || req.Password == "" {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or password.")
	}

	var user models.User
	if err := config.DB.Where("email = ?", email).First(&user).Error; err != nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or password.")
	}
	if !services.VerifyPassword(user.PasswordHash, req.Password) {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or password.")
	}
	if !user.IsActive {
		return apperrors.New(http.StatusForbidden, apperrors.CodeAuthForbidden, "This account is inactive. Please contact an administrator.")
	}

	if err := verifyAndConsumeEmailOTP(email, models.OTPPurposeLogin, req.Code); err != nil {
		return err
	}

	now := time.Now().UTC()
	_ = config.DB.Model(&user).Update("last_login_at", &now).Error
	user.LastLoginAt = &now

	secret, err := services.GetJWTSecret()
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	token, err := services.SignSessionToken(&user, secret, now)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	setAuthCookie(c, token)
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Signed in successfully.")
}

type ForgotPasswordRequest struct {
	Email string `json:"email"`
}

type ResetPasswordRequest struct {
	Email       string `json:"email"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

// ForgotPasswordRequestCode sends a 6-digit password reset code to the email if an active account exists.
// Always returns a generic success message to prevent account enumeration.
func ForgotPasswordRequestCode(c *fiber.Ctx) error {
	var req ForgotPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	email := services.NormalizeEmail(req.Email)
	if !services.ValidateEmail(email) {
		return apperrors.BadRequest("Please enter a valid email address.")
	}

	var user models.User
	err := config.DB.Where("email = ?", email).First(&user).Error
	if err != nil || !user.IsActive {
		return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
			"masked_email":         maskEmail(email),
			"expires_in_seconds":   int(otpTTL.Seconds()),
			"resend_after_seconds": int(otpResendCooldown.Seconds()),
			"delivery":             "email",
		}, "If an account exists for that email, a 6-digit reset code has been sent.")
	}

	meta, otpErr := issueEmailOTP(email, models.OTPPurposePasswordReset)
	if otpErr != nil {
		return otpErr
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, meta, "If an account exists for that email, a 6-digit reset code has been sent.")
}

// ForgotPasswordReset verifies the 6-digit reset code and updates the user's password.
func ForgotPasswordReset(c *fiber.Ctx) error {
	var req ResetPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	email := services.NormalizeEmail(req.Email)
	var details []apperrors.FieldDetail
	if !services.ValidateEmail(email) {
		details = append(details, apperrors.FieldDetail{Field: "email", Message: "Please enter a valid email address."})
	}
	if err := services.ValidatePassword(req.NewPassword); err != nil {
		details = append(details, apperrors.FieldDetail{Field: "new_password", Message: err.Error()})
	}
	if len(details) > 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, details...)
	}

	var user models.User
	if err := config.DB.Where("email = ?", email).First(&user).Error; err != nil || !user.IsActive {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Verification code is invalid or expired. Please request a new code.")
	}

	if err := verifyAndConsumeEmailOTP(email, models.OTPPurposePasswordReset, req.Code); err != nil {
		return err
	}

	hash, err := services.HashPassword(req.NewPassword)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	if err := config.DB.Model(&user).Update("password_hash", hash).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"status": "ok"}, "Password has been reset successfully. You can now sign in.")
}
