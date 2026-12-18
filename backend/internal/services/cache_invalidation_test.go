package services

import (
	"testing"
	"time"

	"buildbid/backend/internal/models"
)

func TestCacheEnabledSwitchAndTTLConfig(t *testing.T) {
	now := time.Now().UTC()

	// Disable caches via CACHE_ENABLED=false
	t.Setenv("CACHE_ENABLED", "false")
	user := models.User{ID: 77, Role: models.RoleContractor, IsActive: true}
	SetCachedUser(user, now)
	if _, ok := GetCachedUser(77, now); ok {
		t.Fatalf("expected user cache miss when CACHE_ENABLED=false")
	}
	SetCachedMatrix(77, map[string]string{"k": "v"}, now)
	if _, ok := GetCachedMatrix(77, now); ok {
		t.Fatalf("expected matrix cache miss when CACHE_ENABLED=false")
	}

	// Re-enable with short TTLs
	t.Setenv("CACHE_ENABLED", "true")
	t.Setenv("USER_CACHE_TTL_SECONDS", "2")
	t.Setenv("MATRIX_CACHE_TTL_SECONDS", "3")

	SetCachedUser(user, now)
	if _, ok := GetCachedUser(77, now.Add(1*time.Second)); !ok {
		t.Fatalf("expected user cache hit within 2s TTL")
	}
	if _, ok := GetCachedUser(77, now.Add(3*time.Second)); ok {
		t.Fatalf("expected user cache expiry after 2s TTL")
	}

	SetCachedMatrix(77, map[string]string{"k": "v"}, now)
	if _, ok := GetCachedMatrix(77, now.Add(2*time.Second)); !ok {
		t.Fatalf("expected matrix cache hit within 3s TTL")
	}
	if _, ok := GetCachedMatrix(77, now.Add(4*time.Second)); ok {
		t.Fatalf("expected matrix cache expiry after 3s TTL")
	}

	// Verify immediate invalidation
	SetCachedMatrix(77, map[string]string{"k": "v2"}, now)
	InvalidateMatrixCache(77)
	if _, ok := GetCachedMatrix(77, now); ok {
		t.Fatalf("expected matrix cache miss after InvalidateMatrixCache")
	}

	// Verify user cache caps TTL at 30s even if configured higher
	t.Setenv("USER_CACHE_TTL_SECONDS", "120")
	if got := getUserCacheTTL(); got != 30*time.Second {
		t.Fatalf("expected user cache TTL capped at 30s, got %v", got)
	}
}
