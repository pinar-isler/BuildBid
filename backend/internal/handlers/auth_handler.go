package handlers

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type SignupRequest struct {
	FullName    string `json:"full_name"`
	Email       string `json:"email"`
	Password    string `json:"password"`
	Role        string `json:"role"`
	CompanyName string `json:"company_name"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type ChangePasswordCredentialsRequest struct {
	Email           string `json:"email"`
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type UpdateRoleRequest struct {
	Role string `json:"role"`
}

type UpdateStatusRequest struct {
	IsActive bool `json:"is_active"`
}

func isSecureCookie(c *fiber.Ctx) bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("COOKIE_SECURE")), "true") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		return true
	}
	return c.Protocol() == "https"
}

func authCookieSameSite(secure bool) string {
	if secure {
		return fiber.CookieSameSiteNoneMode
	}
	return fiber.CookieSameSiteLaxMode
}

func setAuthCookie(c *fiber.Ctx, token string) {
	secure := isSecureCookie(c)
	c.Cookie(&fiber.Cookie{
		Name:     services.AuthCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(services.TokenTTL.Seconds()),
		HTTPOnly: true,
		Secure:   secure,
		SameSite: authCookieSameSite(secure),
	})
}

func clearAuthCookie(c *fiber.Ctx) {
	secure := isSecureCookie(c)
	c.Cookie(&fiber.Cookie{
		Name:     services.AuthCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HTTPOnly: true,
		Secure:   secure,
		SameSite: authCookieSameSite(secure),
	})
}

func countOtherActiveAdmins(excludeUserID uint) (int64, error) {
	var count int64
	err := config.DB.Model(&models.User{}).
		Where("role = ? AND is_active = ? AND id <> ?", models.RoleAdmin, true, excludeUserID).
		Count(&count).Error
	return count, err
}

func Signup(c *fiber.Ctx) error {
	var req SignupRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	fullName := strings.TrimSpace(req.FullName)
	email := services.NormalizeEmail(req.Email)
	companyName := strings.TrimSpace(req.CompanyName)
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

	hash, err := services.HashPassword(req.Password)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	user := models.User{
		FullName:     fullName,
		Email:        email,
		PasswordHash: hash,
		Role:         role,
		CompanyName:  companyName,
		IsActive:     true,
	}
	if err := config.DB.Create(&user).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return apperrors.Conflict("An account with this email already exists.")
		}
		return apperrors.Internal(messages.ErrInternal, err)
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
	return apperrors.WriteSuccess(c, fiber.StatusCreated, user, "Account created successfully.")
}

func Login(c *fiber.Ctx) error {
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

func Logout(c *fiber.Ctx) error {
	clearAuthCookie(c)
	return apperrors.WriteSuccess(c, fiber.StatusOK, nil, "Signed out successfully.")
}

func Me(c *fiber.Ctx) error {
	user, ok := c.Locals(middleware.ContextUserKey).(*models.User)
	if !ok || user == nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Session verified.")
}

func ChangePassword(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if actorID == 0 {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	var req ChangePasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	var details []apperrors.FieldDetail
	if req.CurrentPassword == "" {
		details = append(details, apperrors.FieldDetail{Field: "current_password", Message: "Current password is required."})
	}
	if err := services.ValidatePassword(req.NewPassword); err != nil {
		details = append(details, apperrors.FieldDetail{Field: "new_password", Message: err.Error()})
	}
	if len(details) > 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, details...)
	}

	var user models.User
	if err := config.DB.First(&user, actorID).Error; err != nil {
		return apperrors.NotFound("User not found.")
	}

	if !services.VerifyPassword(user.PasswordHash, req.CurrentPassword) {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Current password is incorrect.")
	}

	hash, err := services.HashPassword(req.NewPassword)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	if err := config.DB.Model(&user).Update("password_hash", hash).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	services.InvalidateUserCache(user.ID)

	return apperrors.WriteSuccess(c, fiber.StatusOK, nil, "Password updated successfully.")
}

// ChangePasswordWithCredentials allows a user on the login page to update their password
// by verifying their email and current password.
func ChangePasswordWithCredentials(c *fiber.Ctx) error {
	return changePasswordWithCredentialsWithDB(config.DB, c)
}

func changePasswordWithCredentialsWithDB(db *gorm.DB, c *fiber.Ctx) error {
	var req ChangePasswordCredentialsRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	var details []apperrors.FieldDetail
	if email == "" || !strings.Contains(email, "@") {
		details = append(details, apperrors.FieldDetail{Field: "email", Message: "Valid email is required."})
	}
	if req.CurrentPassword == "" {
		details = append(details, apperrors.FieldDetail{Field: "current_password", Message: "Current password is required."})
	}
	if err := services.ValidatePassword(req.NewPassword); err != nil {
		details = append(details, apperrors.FieldDetail{Field: "new_password", Message: err.Error()})
	}
	if len(details) > 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, details...)
	}

	var user models.User
	if err := db.Where("LOWER(email) = ?", email).First(&user).Error; err != nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or current password.")
	}
	if !user.IsActive {
		return apperrors.New(http.StatusForbidden, apperrors.CodeAuthForbidden, "This account is inactive. Please contact an administrator.")
	}
	if !services.VerifyPassword(user.PasswordHash, req.CurrentPassword) {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthInvalidCreds, "Invalid email or current password.")
	}

	hash, err := services.HashPassword(req.NewPassword)
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	if err := db.Model(&user).Update("password_hash", hash).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	services.InvalidateUserCache(user.ID)

	clearAuthCookie(c)
	return apperrors.WriteSuccess(c, fiber.StatusOK, nil, "Password updated successfully. You can now sign in with your new password.")
}

func AdminListUsers(c *fiber.Ctx) error {
	q := strings.TrimSpace(strings.ToLower(c.Query("q")))
	roleFilter := strings.ToUpper(strings.TrimSpace(c.Query("role")))

	query := config.DB.Model(&models.User{}).Order("created_at desc")
	if roleFilter != "" && roleFilter != "ALL" {
		query = query.Where("role = ?", roleFilter)
	}
	if q != "" {
		like := "%" + q + "%"
		query = query.Where("LOWER(full_name) LIKE ? OR LOWER(email) LIKE ? OR LOWER(company_name) LIKE ?", like, like, like)
	}

	var users []models.User
	if err := query.Find(&users).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	return apperrors.WriteList(c, fiber.StatusOK, users, fiber.Map{"total": len(users)}, "Users retrieved successfully.")
}

func AdminUpdateUserRole(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	var req UpdateRoleRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	newRole := strings.ToUpper(strings.TrimSpace(req.Role))
	if newRole != models.RoleAdmin && newRole != models.RoleLandowner && newRole != models.RoleContractor {
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	var user models.User
	if err := config.DB.First(&user, uint(id)).Error; err != nil {
		return apperrors.NotFound("User not found.")
	}

	currentUserID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if currentUserID == user.ID && newRole != models.RoleAdmin {
		return apperrors.Conflict("You cannot demote your own administrator account.")
	}
	if user.Role == models.RoleAdmin && newRole != models.RoleAdmin {
		remaining, err := countOtherActiveAdmins(user.ID)
		if err != nil {
			return apperrors.Internal(messages.ErrInternal, err)
		}
		if remaining == 0 {
			return apperrors.Conflict("Cannot remove the last active administrator account.")
		}
	}

	if err := config.DB.Model(&user).Update("role", newRole).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	services.InvalidateUserCache(user.ID)
	user.Role = newRole
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "User role updated.")
}

func AdminUpdateUserStatus(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	var req UpdateStatusRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	var user models.User
	if err := config.DB.First(&user, uint(id)).Error; err != nil {
		return apperrors.NotFound("User not found.")
	}

	currentUserID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if !req.IsActive {
		if currentUserID == user.ID {
			return apperrors.Conflict("You cannot deactivate your own administrator account.")
		}
		if user.Role == models.RoleAdmin {
			remaining, err := countOtherActiveAdmins(user.ID)
			if err != nil {
				return apperrors.Internal(messages.ErrInternal, err)
			}
			if remaining == 0 {
				return apperrors.Conflict("Cannot deactivate the last active administrator account.")
			}
		}
	}

	if err := config.DB.Model(&user).Update("is_active", req.IsActive).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	services.InvalidateUserCache(user.ID)
	user.IsActive = req.IsActive
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "User status updated.")
}

func AdminDeleteUser(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	currentUserID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if currentUserID == uint(id) {
		return apperrors.Conflict("You cannot delete your own administrator account.")
	}

	var user models.User
	if err := config.DB.First(&user, uint(id)).Error; err != nil {
		return apperrors.NotFound("User not found.")
	}
	if user.Role == models.RoleAdmin {
		remaining, err := countOtherActiveAdmins(user.ID)
		if err != nil {
			return apperrors.Internal(messages.ErrInternal, err)
		}
		if remaining == 0 {
			return apperrors.Conflict("Cannot delete the last active administrator account.")
		}
	}

	if err := config.DB.Delete(&user).Error; err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}
	services.InvalidateUserCache(user.ID)
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": user.ID}, "User deleted.")
}

func AdminListTenders(c *fiber.Ctx) error {
	var projects []models.ProcurementProject
	if err := config.DB.Order("created_at desc").Find(&projects).Error; err != nil {
		return apperrors.Internal(messages.ErrProjectListFailed, err)
	}
	return apperrors.WriteList(c, fiber.StatusOK, projects, fiber.Map{"total": len(projects)}, messages.MsgProjectsListed)
}

func AdminDeleteTender(c *fiber.Ctx) error {
	return DeleteProject(c)
}

func AdminGetStats(c *fiber.Ctx) error {
	var totalUsers, activeUsers, totalTenders, totalQuotations, totalReconciliations int64
	_ = config.DB.Model(&models.User{}).Count(&totalUsers).Error
	_ = config.DB.Model(&models.User{}).Where("is_active = ?", true).Count(&activeUsers).Error
	_ = config.DB.Model(&models.ProcurementProject{}).Count(&totalTenders).Error
	_ = config.DB.Model(&models.VendorQuotation{}).Count(&totalQuotations).Error
	_ = config.DB.Model(&models.ReconciliationRecord{}).Count(&totalReconciliations).Error

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"total_users":           totalUsers,
		"active_users":          activeUsers,
		"total_tenders":         totalTenders,
		"total_quotations":      totalQuotations,
		"total_reconciliations": totalReconciliations,
	}, "System statistics retrieved.")
}
