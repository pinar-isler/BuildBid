package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"os"
	"strings"
	"time"
	"unicode"

	"buildbid/backend/internal/models"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	BcryptCost     = 12
	TokenTTL       = 8 * time.Hour
	AuthCookieName = "buildbid_token"
	MinPasswordLen = 10
)

// TokenClaims holds the payload of a signed BuildBid session token.
type TokenClaims struct {
	Sub   uint   `json:"sub"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Name  string `json:"name"`
	Exp   int64  `json:"exp"`
}

// GetJWTSecret returns JWT_SECRET or an error if missing/empty.
func GetJWTSecret() (string, error) {
	secret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if secret == "" {
		return "", errors.New("JWT_SECRET environment variable is required")
	}
	return secret, nil
}

// NormalizeEmail lowercases and trims an email address.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidateEmail checks basic syntax of an email address.
func ValidateEmail(email string) bool {
	addr, err := mail.ParseAddress(NormalizeEmail(email))
	if err != nil || addr.Address == "" {
		return false
	}
	return true
}

// ValidatePassword enforces min length (10), uppercase, lowercase, and digit.
func ValidatePassword(password string) error {
	if len(password) < MinPasswordLen {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLen)
	}
	var hasUpper, hasLower, hasDigit bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasUpper || !hasLower || !hasDigit {
		return errors.New("password must include at least one uppercase letter, one lowercase letter, and one number")
	}
	return nil
}

// HashPassword hashes a plaintext password with bcrypt cost >= 12.
func HashPassword(password string) (string, error) {
	cost := BcryptCost
	if cost < bcrypt.MinCost {
		cost = bcrypt.DefaultCost
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword compares a plaintext password against a bcrypt hash.
func VerifyPassword(hash, password string) bool {
	if strings.TrimSpace(hash) == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// SignSessionToken creates a compact signed token (header.payload.sig) with 8h expiration.
func SignSessionToken(user *models.User, secret string, now time.Time) (string, error) {
	return signTokenWithTTL(user, secret, now, TokenTTL)
}

// SignUploadToken creates a short-lived (2 minute) token for direct multipart uploads.
func SignUploadToken(user *models.User, secret string, now time.Time) (string, error) {
	return signTokenWithTTL(user, secret, now, 2*time.Minute)
}

func signTokenWithTTL(user *models.User, secret string, now time.Time, ttl time.Duration) (string, error) {
	headerJSON, err := json.Marshal(map[string]string{
		"alg": "HS256",
		"typ": "JWT",
	})
	if err != nil {
		return "", err
	}
	claims := TokenClaims{
		Sub:   user.ID,
		Email: user.Email,
		Role:  user.Role,
		Name:  user.FullName,
		Exp:   now.Add(ttl).Unix(),
	}
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	hEnc := base64.RawURLEncoding.EncodeToString(headerJSON)
	pEnc := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := hEnc + "." + pEnc

	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	sEnc := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	return signingInput + "." + sEnc, nil
}

// ParseSessionToken verifies the signature and expiration of a session token.
func ParseSessionToken(tokenStr, secret string, now time.Time) (*TokenClaims, error) {
	parts := strings.Split(strings.TrimSpace(tokenStr), ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid token format")
	}

	signingInput := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(expectedSig, actualSig) {
		return nil, errors.New("invalid token signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid token payload")
	}

	var claims TokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("invalid claims")
	}
	if claims.Sub == 0 || now.Unix() >= claims.Exp {
		return nil, errors.New("token expired")
	}
	return &claims, nil
}

// SeedInitialAdmin creates an ADMIN user from ADMIN_EMAIL/ADMIN_PASSWORD if none exists.
func SeedInitialAdmin(db *gorm.DB) {
	if db == nil {
		return
	}
	var adminCount int64
	if err := db.Model(&models.User{}).Where("role = ?", models.RoleAdmin).Count(&adminCount).Error; err != nil {
		log.Printf("Warning: unable to check existing admin users: %v", err)
		return
	}
	if adminCount > 0 {
		return
	}

	adminEmail := NormalizeEmail(os.Getenv("ADMIN_EMAIL"))
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	if adminEmail == "" || adminPassword == "" {
		return
	}
	if !ValidateEmail(adminEmail) {
		log.Printf("Warning: ADMIN_EMAIL is invalid; skipping admin seed")
		return
	}
	if err := ValidatePassword(adminPassword); err != nil {
		log.Printf("Warning: ADMIN_PASSWORD does not meet policy (%v); skipping admin seed", err)
		return
	}

	hash, err := HashPassword(adminPassword)
	if err != nil {
		log.Printf("Warning: failed to hash initial admin password: %v", err)
		return
	}

	verifiedAt := time.Now().UTC()
	admin := models.User{
		FullName:        "System Administrator",
		Email:           adminEmail,
		PasswordHash:    hash,
		Role:            models.RoleAdmin,
		CompanyName:     "BuildBid",
		IsActive:        true,
		EmailVerifiedAt: &verifiedAt,
	}
	if err := db.Create(&admin).Error; err != nil {
		log.Printf("Warning: failed to seed initial admin user: %v", err)
		return
	}
	log.Printf("Seeded initial ADMIN user (%s)", adminEmail)
}
