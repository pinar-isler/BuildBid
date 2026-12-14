package services

import (
	"sync"
	"time"
)

const matrixCacheTTL = 5 * time.Minute

type cachedMatrixEntry struct {
	payload   any
	expiresAt time.Time
}

var (
	matrixCacheMu sync.RWMutex
	matrixCache   = make(map[uint]cachedMatrixEntry)
)

// GetCachedMatrix returns the cached comparison matrix payload for a project if fresh.
func GetCachedMatrix(projectID uint, now time.Time) (any, bool) {
	if projectID == 0 {
		return nil, false
	}
	matrixCacheMu.RLock()
	entry, ok := matrixCache[projectID]
	matrixCacheMu.RUnlock()
	if !ok || now.After(entry.expiresAt) {
		return nil, false
	}
	return entry.payload, true
}

// SetCachedMatrix caches a computed comparison matrix payload for projectID.
func SetCachedMatrix(projectID uint, payload any, now time.Time) {
	if projectID == 0 || payload == nil {
		return
	}
	matrixCacheMu.Lock()
	matrixCache[projectID] = cachedMatrixEntry{
		payload:   payload,
		expiresAt: now.Add(matrixCacheTTL),
	}
	matrixCacheMu.Unlock()
}

// InvalidateMatrixCache clears cached comparison matrix data for projectID.
func InvalidateMatrixCache(projectID uint) {
	if projectID == 0 {
		return
	}
	matrixCacheMu.Lock()
	delete(matrixCache, projectID)
	matrixCacheMu.Unlock()
}
