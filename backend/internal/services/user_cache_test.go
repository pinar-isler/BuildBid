package services

import (
	"testing"
	"time"

	"buildbid/backend/internal/models"
)

func TestUserCache_TTLExpiryAndInvalidation(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	u := models.User{
		Email:        "cache@example.com",
		FullName:     "Cache User",
		Role:         models.RoleLandowner,
		PasswordHash: "secret-hash",
		IsActive:     true,
	}
	u.ID = 42

	SetCachedUser(u, now)

	got, ok := GetCachedUser(42, now.Add(10*time.Second))
	if !ok || got.Email != "cache@example.com" {
		t.Fatalf("expected cache hit within TTL, got ok=%v user=%+v", ok, got)
	}
	if got.PasswordHash != "" {
		t.Fatalf("expected password hash stripped from user cache")
	}

	// Expired after 25s TTL
	if _, ok := GetCachedUser(42, now.Add(26*time.Second)); ok {
		t.Fatalf("expected cache miss after TTL expiry")
	}

	// Immediate invalidation when user is deactivated or role/password changes
	SetCachedUser(u, now)
	InvalidateUserCache(42)
	if _, ok := GetCachedUser(42, now.Add(1*time.Second)); ok {
		t.Fatalf("expected cache miss immediately after InvalidateUserCache")
	}
}
