package middleware

import (
	"net/http"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

const (
	ContextUserIDKey = "auth_user_id"
	ContextRoleKey   = "auth_user_role"
	ContextUserKey   = "auth_user"
)

// extractToken reads the session token from the httpOnly cookie or Bearer Authorization header.
func extractToken(c *fiber.Ctx) string {
	if token := strings.TrimSpace(c.Cookies(services.AuthCookieName)); token != "" {
		return token
	}
	authHeader := strings.TrimSpace(c.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return ""
}

// RequireAuth verifies the session token and attaches the active user to context.
func RequireAuth(c *fiber.Ctx) error {
	secret, err := services.GetJWTSecret()
	if err != nil {
		return apperrors.Internal(messages.ErrInternal, err)
	}

	rawToken := extractToken(c)
	if rawToken == "" {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	claims, err := services.ParseSessionToken(rawToken, secret, time.Now().UTC())
	if err != nil {
		return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	if config.DB == nil {
		return apperrors.Internal(messages.ErrInternal, nil)
	}

	now := time.Now().UTC()
	user, ok := services.GetCachedUser(claims.Sub, now)
	if !ok {
		if err := config.DB.WithContext(c.UserContext()).
			Select("id, email, full_name, role, company_name, is_active").
			First(&user, claims.Sub).Error; err != nil || !user.IsActive {
			services.InvalidateUserCache(claims.Sub)
			return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
		}
		services.SetCachedUser(user, now)
	}

	c.Vary("Cookie")
	c.Set("Cache-Control", "no-store, private")
	c.Locals(ContextUserIDKey, user.ID)
	c.Locals(ContextRoleKey, strings.ToUpper(strings.TrimSpace(user.Role)))
	c.Locals(ContextUserKey, &user)
	return c.Next()
}

// RequireRole restricts access to users holding one of the allowed roles.
func RequireRole(allowedRoles ...string) fiber.Handler {
	allowed := make(map[string]struct{}, len(allowedRoles))
	for _, r := range allowedRoles {
		allowed[strings.ToUpper(strings.TrimSpace(r))] = struct{}{}
	}

	return func(c *fiber.Ctx) error {
		role, _ := c.Locals(ContextRoleKey).(string)
		if role == "" {
			return apperrors.New(http.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
		}
		if _, ok := allowed[role]; !ok {
			return apperrors.New(http.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
		}
		return c.Next()
	}
}
