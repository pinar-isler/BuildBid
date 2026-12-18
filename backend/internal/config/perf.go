package config

import (
	"context"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

type perfStatsKey struct{}

// QueryStats tracks per-request database query count and total query duration.
type QueryStats struct {
	Count   atomic.Int64
	TotalNs atomic.Int64
}

var fallbackStats atomic.Pointer[QueryStats]

// SetFallbackQueryStats sets a fallback collector used when a query does not carry a request context.
func SetFallbackQueryStats(stats *QueryStats) {
	fallbackStats.Store(stats)
}

// WithQueryStats attaches a QueryStats collector to ctx.
func WithQueryStats(ctx context.Context) (context.Context, *QueryStats) {
	if ctx == nil {
		ctx = context.Background()
	}
	stats := &QueryStats{}
	return context.WithValue(ctx, perfStatsKey{}, stats), stats
}

// QueryStatsFromContext retrieves the QueryStats from ctx if present, or the fallback collector.
func QueryStatsFromContext(ctx context.Context) *QueryStats {
	if ctx != nil {
		if stats, _ := ctx.Value(perfStatsKey{}).(*QueryStats); stats != nil {
			return stats
		}
	}
	return fallbackStats.Load()
}

// RegisterPerfCallbacks installs lightweight GORM callbacks to count queries and measure query time
// per request context without allocating when tracking is inactive.
func RegisterPerfCallbacks(db *gorm.DB) {
	if db == nil {
		return
	}

	before := func(tx *gorm.DB) {
		if tx.Statement == nil || tx.Statement.Context == nil {
			return
		}
		if QueryStatsFromContext(tx.Statement.Context) == nil {
			return
		}
		tx.Set("perf:start_ns", time.Now().UnixNano())
	}

	after := func(tx *gorm.DB) {
		if tx.Statement == nil || tx.Statement.Context == nil {
			return
		}
		stats := QueryStatsFromContext(tx.Statement.Context)
		if stats == nil {
			return
		}
		stats.Count.Add(1)
		if v, ok := tx.Get("perf:start_ns"); ok {
			if startNs, ok := v.(int64); ok {
				stats.TotalNs.Add(time.Now().UnixNano() - startNs)
			}
		}
	}

	_ = db.Callback().Query().Before("gorm:query").Register("perf:before_query", before)
	_ = db.Callback().Query().After("gorm:query").Register("perf:after_query", after)
	_ = db.Callback().Create().Before("gorm:create").Register("perf:before_create", before)
	_ = db.Callback().Create().After("gorm:create").Register("perf:after_create", after)
	_ = db.Callback().Update().Before("gorm:update").Register("perf:before_update", before)
	_ = db.Callback().Update().After("gorm:update").Register("perf:after_update", after)
	_ = db.Callback().Delete().Before("gorm:delete").Register("perf:before_delete", before)
	_ = db.Callback().Delete().After("gorm:delete").Register("perf:after_delete", after)
	_ = db.Callback().Row().Before("gorm:row").Register("perf:before_row", before)
	_ = db.Callback().Row().After("gorm:row").Register("perf:after_row", after)
	_ = db.Callback().Raw().Before("gorm:raw").Register("perf:before_raw", before)
	_ = db.Callback().Raw().After("gorm:raw").Register("perf:after_raw", after)
}
