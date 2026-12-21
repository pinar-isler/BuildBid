package services

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ValidateDeploymentConfig checks critical security settings at server startup (SEC-04).
// In production (APP_ENV=production), it rejects placeholder or weak secrets and insecure cookie configs.
func ValidateDeploymentConfig() error {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	isProd := env == "production" || env == "prod"
	if !isProd {
		return nil
	}

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if len(jwtSecret) < 32 {
		return errors.New("APP_ENV=production requires JWT_SECRET of at least 32 characters")
	}
	lowerJWT := strings.ToLower(jwtSecret)
	for _, placeholder := range []string{"replace-with", "changeme", "default", "dev-local", "secret-key"} {
		if strings.Contains(lowerJWT, placeholder) {
			return fmt.Errorf("APP_ENV=production forbids placeholder JWT_SECRET containing %q", placeholder)
		}
	}

	adminPw := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if adminPw != "" && (len(adminPw) < 12 || strings.Contains(strings.ToLower(adminPw), "replace-with")) {
		return errors.New("APP_ENV=production requires a strong non-placeholder ADMIN_PASSWORD (min 12 chars)")
	}

	if !strings.EqualFold(strings.TrimSpace(os.Getenv("COOKIE_SECURE")), "true") {
		return errors.New("APP_ENV=production requires COOKIE_SECURE=true")
	}

	if strings.EqualFold(strings.TrimSpace(os.Getenv("OTP_DEV_LOG")), "true") {
		return errors.New("APP_ENV=production forbids OTP_DEV_LOG=true")
	}

	if strings.TrimSpace(os.Getenv("OTP_FIXED_CODE")) != "" {
		return errors.New("APP_ENV=production forbids OTP_FIXED_CODE")
	}

	return nil
}
