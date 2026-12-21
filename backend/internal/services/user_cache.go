package services

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"buildbid/backend/internal/models"
)

const defaultUserCacheTTL = 25 * time.Second
const maxUserCacheTTL = 30 * time.Second

// IsCacheEnabled returns whether per-instance in-memory caches are enabled via CACHE_ENABLED (default true).
func IsCacheEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CACHE_ENABLED")))
	return v != "false" && v != "0"
}

func getUserCacheTTL() time.Duration {
	raw := strings.TrimSpace(os.Getenv("USER_CACHE_TTL_SECONDS"))
	if raw == "" {
		return defaultUserCacheTTL
	}
	sec, err := strconv.Atoi(raw)
	if err != nil || sec <= 0 {
		return defaultUserCacheTTL
	}
	ttl := time.Duration(sec) * time.Second
	if ttl > maxUserCacheTTL {
		return maxUserCacheTTL
	}
	return ttl
}

type cachedUserEntry struct {
	user      models.User
	expiresAt time.Time
}

var (
	userCacheMu    sync.RWMutex
	userCache      = make(map[uint]cachedUserEntry)
	userProfileMap = make(map[uint]cachedUserEntry)
)

// GetCachedUserProfile returns a cached User with preloaded Companies if present and unexpired.
func GetCachedUserProfile(userID uint, now time.Time) (models.User, bool) {
	if userID == 0 || !IsCacheEnabled() {
		return models.User{}, false
	}
	userCacheMu.RLock()
	entry, ok := userProfileMap[userID]
	userCacheMu.RUnlock()
	if !ok || now.After(entry.expiresAt) {
		return models.User{}, false
	}
	return entry.user, true
}

// SetCachedUserProfile stores an active User with preloaded Companies in the short-lived auth cache.
func SetCachedUserProfile(user models.User, now time.Time) {
	if user.ID == 0 || !user.IsActive || !IsCacheEnabled() {
		return
	}
	user.PasswordHash = ""
	userCacheMu.Lock()
	userProfileMap[user.ID] = cachedUserEntry{
		user:      user,
		expiresAt: now.Add(getUserCacheTTL()),
	}
	userCacheMu.Unlock()
}

// GetCachedUser returns a shallow copy of the cached active User if present and unexpired.
func GetCachedUser(userID uint, now time.Time) (models.User, bool) {
	if userID == 0 || !IsCacheEnabled() {
		return models.User{}, false
	}
	userCacheMu.RLock()
	entry, ok := userCache[userID]
	userCacheMu.RUnlock()
	if !ok || now.After(entry.expiresAt) {
		return models.User{}, false
	}
	return entry.user, true
}

// SetCachedUser stores an active User in the short-lived auth cache (configurable TTL, max 30s).
func SetCachedUser(user models.User, now time.Time) {
	if user.ID == 0 || !user.IsActive || !IsCacheEnabled() {
		return
	}
	// Never retain password hashes in the auth cache.
	user.PasswordHash = ""
	userCacheMu.Lock()
	userCache[user.ID] = cachedUserEntry{
		user:      user,
		expiresAt: now.Add(getUserCacheTTL()),
	}
	userCacheMu.Unlock()
}

// InvalidateUserCache removes userID from the auth cache immediately (e.g. on role, status, or password change).
func InvalidateUserCache(userID uint) {
	if userID == 0 {
		return
	}
	userCacheMu.Lock()
	delete(userCache, userID)
	delete(userProfileMap, userID)
	userCacheMu.Unlock()
}
