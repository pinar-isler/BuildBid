package middleware

import (
	"log"
	"os"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	"github.com/gofiber/fiber/v2"
)

func perfLoggingEnabled() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("PERF_LOG")), "true") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "development")
}

// PerfLogger records method, route pattern, HTTP status, total duration, DB query count, and DB time
// when APP_ENV=development or PERF_LOG=true.
func PerfLogger() fiber.Handler {
	enabled := perfLoggingEnabled()
	return func(c *fiber.Ctx) error {
		if !enabled {
			return c.Next()
		}

		ctx, stats := config.WithQueryStats(c.UserContext())
		c.SetUserContext(ctx)
		config.SetFallbackQueryStats(stats)
		defer config.SetFallbackQueryStats(nil)

		start := time.Now()
		err := c.Next()
		elapsed := time.Since(start)

		routePath := c.Path()
		if r := c.Route(); r != nil && r.Path != "" {
			routePath = r.Path
		}

		dbCount := stats.Count.Load()
		dbMs := float64(stats.TotalNs.Load()) / float64(time.Millisecond)
		log.Printf("[PERF] method=%s route=%s status=%d duration_ms=%.2f db_queries=%d db_ms=%.2f",
			c.Method(),
			routePath,
			c.Response().StatusCode(),
			float64(elapsed)/float64(time.Millisecond),
			dbCount,
			dbMs,
		)
		return err
	}
}
