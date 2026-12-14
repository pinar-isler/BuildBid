package services

import (
	"sync"
	"time"

	"buildbid/backend/internal/models"
)

const userCacheTTL = 25 * time.Second

type cachedUserEntry struct {
	user      models.User
	expiresAt time.Time
}

var (
	userCacheMu sync.RWMutex
	userCache   = make(map[uint]cachedUserEntry)
)

// GetCachedUser returns a shallow copy of the cached active User if present and unexpired.
func GetCachedUser(userID uint, now time.Time) (models.User, bool) {
	if userID == 0 {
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

// SetCachedUser stores an active User in the short-lived auth cache (25s TTL).
func SetCachedUser(user models.User, now time.Time) {
	if user.ID == 0 || !user.IsActive {
		return
	}
	// Never retain password hashes in the auth cache.
	user.PasswordHash = ""
	userCacheMu.Lock()
	userCache[user.ID] = cachedUserEntry{
		user:      user,
		expiresAt: now.Add(userCacheTTL),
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
	userCacheMu.Unlock()
}
