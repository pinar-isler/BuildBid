package handlers

import (
	"encoding/base64"
	"io"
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

func loadUserWithCompanies(userID uint) (*models.User, error) {
	var user models.User
	if err := config.DB.
		Preload("Companies", func(db *gorm.DB) *gorm.DB {
			return db.Order("is_default DESC, id ASC")
		}).
		First(&user, userID).Error; err != nil {
		return nil, err
	}
	if len(user.Companies) == 0 && strings.TrimSpace(user.CompanyName) != "" {
		user.Companies = []models.UserCompany{
			{
				UserID:    user.ID,
				Name:      strings.TrimSpace(user.CompanyName),
				LogoURL:   user.CompanyLogoURL,
				IsDefault: true,
			},
		}
	}
	return &user, nil
}

func Me(c *fiber.Ctx) error {
	user, ok := c.Locals(middleware.ContextUserKey).(*models.User)
	if !ok || user == nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	if full, err := loadUserWithCompanies(user.ID); err == nil {
		return apperrors.WriteSuccess(c, fiber.StatusOK, full, "Session verified.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Session verified.")
}

type UpdateProfileRequest struct {
	FullName    *string `json:"full_name"`
	CompanyName *string `json:"company_name"`
}

func UpdateProfile(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if actorID == 0 {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	var req UpdateProfileRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	updates := make(map[string]any)
	if req.FullName != nil {
		name := strings.TrimSpace(*req.FullName)
		if len(name) < 2 {
			return apperrors.BadRequest("Full name must be at least 2 characters.")
		}
		updates["full_name"] = name
	}
	if req.CompanyName != nil {
		updates["company_name"] = strings.TrimSpace(*req.CompanyName)
	}
	if len(updates) > 0 {
		if err := config.DB.Model(&models.User{}).Where("id = ?", actorID).Updates(updates).Error; err != nil {
			return apperrors.Internal(messages.ErrInternal, err)
		}
	}
	user, err := loadUserWithCompanies(actorID)
	if err != nil {
		return apperrors.NotFound("User not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Profile updated.")
}

const maxLogoBytes = 2 * 1024 * 1024 // 2 MB

func UploadProfileLogo(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if actorID == 0 {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	fileHeader, err := c.FormFile("logo")
	if err != nil {
		fileHeader, err = c.FormFile("file")
	}
	if err != nil || fileHeader == nil {
		return apperrors.BadRequest("Logo image file is required.")
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxLogoBytes {
		return apperrors.BadRequest("Logo must be smaller than 2 MB.")
	}

	f, err := fileHeader.Open()
	if err != nil {
		return apperrors.Internal("Failed to read logo file.", err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, maxLogoBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxLogoBytes {
		return apperrors.BadRequest("Logo must be smaller than 2 MB.")
	}

	mime := http.DetectContentType(raw)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		return apperrors.BadRequest("Logo must be a PNG, JPEG, WebP, or GIF image.")
	}

	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	if err := config.DB.Model(&models.User{}).Where("id = ?", actorID).Update("company_logo_url", dataURL).Error; err != nil {
		return apperrors.Internal("Failed to save company logo.", err)
	}
	user, err := loadUserWithCompanies(actorID)
	if err != nil {
		return apperrors.NotFound("User not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Company logo updated.")
}

func DeleteProfileLogo(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if actorID == 0 {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	if err := config.DB.Model(&models.User{}).Where("id = ?", actorID).Update("company_logo_url", "").Error; err != nil {
		return apperrors.Internal("Failed to remove company logo.", err)
	}
	user, err := loadUserWithCompanies(actorID)
	if err != nil {
		return apperrors.NotFound("User not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Company logo removed.")
}

type AddUserCompanyRequest struct {
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
}

func syncPrimaryCompany(tx *gorm.DB, userID uint) error {
	var companies []models.UserCompany
	if err := tx.Where("user_id = ?", userID).Order("is_default DESC, id ASC").Find(&companies).Error; err != nil {
		return err
	}
	primary := ""
	if len(companies) > 0 {
		primary = companies[0].Name
		if !companies[0].IsDefault {
			_ = tx.Model(&models.UserCompany{}).Where("id = ?", companies[0].ID).Update("is_default", true).Error
		}
	}
	return tx.Model(&models.User{}).Where("id = ?", userID).Update("company_name", primary).Error
}

func AddUserCompany(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	if actorID == 0 {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	var req AddUserCompanyRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	name := strings.TrimSpace(req.Name)
	if len(name) < 2 {
		return apperrors.BadRequest("Company name must be at least 2 characters.")
	}
	if len(name) > 200 {
		return apperrors.BadRequest("Company name cannot exceed 200 characters.")
	}

	err := config.DB.Transaction(func(tx *gorm.DB) error {
		// Seed legacy User.CompanyName into user_companies if none exist yet.
		var count int64
		if err := tx.Model(&models.UserCompany{}).Where("user_id = ?", actorID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			var u models.User
			if err := tx.Select("id, company_name").First(&u, actorID).Error; err == nil {
				if legacy := strings.TrimSpace(u.CompanyName); legacy != "" && !strings.EqualFold(legacy, name) {
					_ = tx.Create(&models.UserCompany{
						UserID:    actorID,
						Name:      legacy,
						IsDefault: true,
					}).Error
					count = 1
				}
			}
		}

		// Prevent duplicate company names per account.
		var dup int64
		if err := tx.Model(&models.UserCompany{}).
			Where("user_id = ? AND LOWER(name) = LOWER(?)", actorID, name).
			Count(&dup).Error; err != nil {
			return err
		}
		if dup > 0 {
			return apperrors.Conflict("This company name is already registered on your account.")
		}

		makeDefault := req.IsDefault || count == 0
		if makeDefault {
			_ = tx.Model(&models.UserCompany{}).Where("user_id = ?", actorID).Update("is_default", false).Error
		}
		company := models.UserCompany{
			UserID:    actorID,
			Name:      name,
			IsDefault: makeDefault,
		}
		if err := tx.Create(&company).Error; err != nil {
			return err
		}
		return syncPrimaryCompany(tx, actorID)
	})
	if err != nil {
		return err
	}

	user, err := loadUserWithCompanies(actorID)
	if err != nil {
		return apperrors.NotFound("User not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusCreated, user, "Company added.")
}

func SetDefaultUserCompany(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		var comp models.UserCompany
		if err := tx.Where("id = ? AND user_id = ?", uint(id), actorID).First(&comp).Error; err != nil {
			return apperrors.NotFound("Company not found.")
		}
		if err := tx.Model(&models.UserCompany{}).Where("user_id = ?", actorID).Update("is_default", false).Error; err != nil {
			return err
		}
		if err := tx.Model(&comp).Update("is_default", true).Error; err != nil {
			return err
		}
		return syncPrimaryCompany(tx, actorID)
	})
	if err != nil {
		return err
	}
	user, err := loadUserWithCompanies(actorID)
	if err != nil {
		return apperrors.NotFound("User not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Default company updated.")
}

func DeleteUserCompany(c *fiber.Ctx) error {
	actorID, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND user_id = ?", uint(id), actorID).Delete(&models.UserCompany{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return apperrors.NotFound("Company not found.")
		}
		return syncPrimaryCompany(tx, actorID)
	})
	if err != nil {
		return err
	}
	user, err := loadUserWithCompanies(actorID)
	if err != nil {
		return apperrors.NotFound("User not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, user, "Company removed.")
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
