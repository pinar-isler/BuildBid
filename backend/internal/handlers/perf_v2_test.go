package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// PERF #2: GetProjectByID returns aggregated quotation counts without nested QuotationItems/ReconciliationRecords
// in <= 3 bounded queries (<= 2 with ?include=summary).
func TestPerfV2_GetProjectByID_AggregatedStatsAndBoundedQueries(t *testing.T) {
	db, ownerID, projID, _ := setupPerfGuardDB(t)
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	var lastQueries int64
	app := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	app.Use(func(c *fiber.Ctx) error {
		ctx, stats := config.WithQueryStats(c.UserContext())
		c.SetUserContext(ctx)
		c.Locals(middleware.ContextUserIDKey, ownerID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		err := c.Next()
		lastQueries = stats.Count.Load()
		return err
	})
	app.Get("/projects/:id", GetProjectByID)

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d", projID), nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /projects/:id failed: err=%v status=%d", err, resp.StatusCode)
	}
	if lastQueries > 3 {
		t.Fatalf("expected <= 3 queries for GetProjectByID, got %d", lastQueries)
	}
	var env struct {
		Data models.ProcurementProject `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(env.Data.MasterBOQItems) != 15 {
		t.Fatalf("expected 15 BOQ items, got %d", len(env.Data.MasterBOQItems))
	}
	if len(env.Data.VendorQuotations) != 5 {
		t.Fatalf("expected 5 quotations, got %d", len(env.Data.VendorQuotations))
	}
	for _, q := range env.Data.VendorQuotations {
		if len(q.QuotationItems) != 0 {
			t.Fatalf("expected no nested quotation_items in GetProjectByID payload, got %d", len(q.QuotationItems))
		}
		if q.ItemCount != 1 || q.ReconciledCount != 1 || q.MatchedCount != 1 || q.PendingCount != 0 {
			t.Fatalf("unexpected aggregated stats on quotation %d: item=%d rec=%d matched=%d pending=%d",
				q.ID, q.ItemCount, q.ReconciledCount, q.MatchedCount, q.PendingCount)
		}
	}

	// ?include=summary skips BOQ query (<= 2 queries)
	reqSum := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d?include=summary", projID), nil)
	respSum, err := app.Test(reqSum)
	if err != nil || respSum.StatusCode != http.StatusOK {
		t.Fatalf("GET /projects/:id?include=summary failed: err=%v status=%d", err, respSum.StatusCode)
	}
	if lastQueries > 2 {
		t.Fatalf("expected <= 2 queries for ?include=summary, got %d", lastQueries)
	}
}

// PERF #7: Reconciliation responses embed matched_boq_code and matched_boq_description
// directly so the reconciliation page never needs a sequential GET /projects/:id fetch.
func TestPerfV2_ReconciliationEmbedsBOQMetadata(t *testing.T) {
	db, ownerID, _, quoteID := setupPerfGuardDB(t)
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	app := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.ContextUserIDKey, ownerID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		return c.Next()
	})
	app.Get("/quotations/:id", GetQuotationByID)
	app.Get("/quotations/:id/reconciliations", GetReconciliationsByQuotation)

	// 1. GET /quotations/:id embeds matched_boq_code & matched_boq_description
	req1 := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/quotations/%d", quoteID), nil)
	resp1, err := app.Test(req1)
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("GET /quotations/:id failed: err=%v status=%d", err, resp1.StatusCode)
	}
	var q models.VendorQuotation
	_ = json.NewDecoder(resp1.Body).Decode(&q)
	if len(q.QuotationItems) != 1 || q.QuotationItems[0].ReconciliationRecord == nil {
		t.Fatalf("expected 1 quotation item with reconciliation record, got %+v", q.QuotationItems)
	}
	rec := q.QuotationItems[0].ReconciliationRecord
	if rec.MatchedBOQCode != "B-01" || rec.MatchedBOQDescription != "BOQ Item 1" {
		t.Fatalf("expected embedded BOQ code=B-01 desc='BOQ Item 1', got code=%q desc=%q", rec.MatchedBOQCode, rec.MatchedBOQDescription)
	}

	// 2. GET /quotations/:id/reconciliations also embeds matched_boq_code & matched_boq_description
	req2 := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/quotations/%d/reconciliations", quoteID), nil)
	resp2, err := app.Test(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("GET /quotations/:id/reconciliations failed: err=%v status=%d", err, resp2.StatusCode)
	}
	var recEnv struct {
		Data struct {
			Quotation models.VendorQuotation `json:"quotation"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&recEnv)
	rec2 := recEnv.Data.Quotation.QuotationItems[0].ReconciliationRecord
	if rec2 == nil || rec2.MatchedBOQCode != "B-01" || rec2.MatchedBOQDescription != "BOQ Item 1" {
		t.Fatalf("expected embedded BOQ metadata on /reconciliations, got %+v", rec2)
	}
}

// PERF #14: Concurrent requests through PerfLogger must report exact per-request DB query counts
// without cross-request bleeding or zeroing.
func TestPerfV2_ConcurrentQueryStatsIsolation(t *testing.T) {
	dsn := fmt.Sprintf("file:perf_conc_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	config.RegisterPerfCallbacks(db)
	_ = db.AutoMigrate(&models.User{})
	for i := 0; i < 3; i++ {
		db.Create(&models.User{Email: fmt.Sprintf("u%d@test.local", i), PasswordHash: "x", FullName: "U", Role: models.RoleLandowner, IsActive: true})
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	config.SetFallbackQueryStats(nil)

	t.Setenv("PERF_LOG", "true")
	app := fiber.New()
	app.Use(middleware.PerfLogger())
	app.Get("/q1", func(c *fiber.Ctx) error {
		var cnt int64
		_ = db.WithContext(c.UserContext()).Model(&models.User{}).Count(&cnt).Error
		stats := config.QueryStatsFromContext(c.UserContext())
		return c.JSON(fiber.Map{"queries": stats.Count.Load()})
	})
	app.Get("/q3", func(c *fiber.Ctx) error {
		var cnt int64
		for i := 0; i < 3; i++ {
			_ = db.WithContext(c.UserContext()).Model(&models.User{}).Count(&cnt).Error
		}
		stats := config.QueryStatsFromContext(c.UserContext())
		return c.JSON(fiber.Map{"queries": stats.Count.Load()})
	})

	var wg sync.WaitGroup
	errCh := make(chan error, 20)
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/q1", nil), 5000)
			if err != nil {
				errCh <- err
				return
			}
			var out struct {
				Queries int64 `json:"queries"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&out)
			if out.Queries != 1 {
				errCh <- fmt.Errorf("/q1 expected 1 query, got %d", out.Queries)
			}
		}()
		go func() {
			defer wg.Done()
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/q3", nil), 5000)
			if err != nil {
				errCh <- err
				return
			}
			var out struct {
				Queries int64 `json:"queries"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&out)
			if out.Queries != 3 {
				errCh <- fmt.Errorf("/q3 expected 3 queries, got %d", out.Queries)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatal(e)
	}
}
