package handlers

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupPerfGuardDB(t testing.TB) (*gorm.DB, uint, uint, uint) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	config.RegisterPerfCallbacks(db)

	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
		&models.ChatMessage{},
		&models.ChatReadState{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{Email: "pg_owner@example.com", PasswordHash: "x", Role: models.RoleLandowner, FullName: "PG Owner", IsActive: true}
	contractor := models.User{Email: "pg_con@example.com", PasswordHash: "x", Role: models.RoleContractor, FullName: "PG Con", IsActive: true}
	db.Create(&owner)
	db.Create(&contractor)

	now := time.Now().UTC()
	proj := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "PG-1",
		Title:      "Perf Guard Project",
		ClientName: "Client",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	}
	db.Create(&proj)
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: contractor.ID})

	var boqID uint
	for i := 1; i <= 15; i++ {
		b := models.MasterBOQItem{
			ProcurementProjectID: proj.ID,
			ItemCode:             fmt.Sprintf("B-%02d", i),
			Description:          fmt.Sprintf("BOQ Item %d", i),
			UnitOfMeasure:        "m3",
			EstimatedQuantity:    10,
			EstimatedUnitPrice:   100,
		}
		db.Create(&b)
		if i == 1 {
			boqID = b.ID
		}
	}

	var firstQuoteID uint
	for q := 1; q <= 5; q++ {
		vq := models.VendorQuotation{
			ProcurementProjectID: proj.ID,
			SubmittedByUserID:    &contractor.ID,
			ContractorID:         &contractor.ID,
			QuotationID:          fmt.Sprintf("PG-Q-%d", q),
			VendorName:           fmt.Sprintf("Vendor %d", q),
			DocumentHashSHA256:   fmt.Sprintf("pghash-%d", q),
			SubmissionDate:       now,
			TotalQuotedAmount:    10000,
		}
		db.Create(&vq)
		if q == 1 {
			firstQuoteID = vq.ID
		}
		qi := models.QuotationItem{
			VendorQuotationID: vq.ID,
			QuoteItemID:       fmt.Sprintf("PG-QI-%d", q),
			RawDescription:    "BOQ Item 1",
			Quantity:          10,
			UnitOfMeasure:     "m3",
			QuotedUnitPrice:   11000,
		}
		db.Create(&qi)
		db.Create(&models.ReconciliationRecord{
			QuotationItemID:  qi.ID,
			MasterBOQItemID:  boqID,
			ReconciliationID: fmt.Sprintf("PG-REC-%d", q),
			ConfidenceScore:  0.95,
			MatchStatus:      "AutoMatched",
		})
	}

	return db, owner.ID, proj.ID, firstQuoteID
}

func TestQueryCounts_MainEndpointsBounded(t *testing.T) {
	db, ownerID, projID, _ := setupPerfGuardDB(t)
	oldDB := config.DB
	config.DB = db
	defer func() { config.DB = oldDB }()

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := err.(*apperrors.AppError); ok {
				return c.Status(appErr.Status).SendString(appErr.Message)
			}
			return c.Status(500).SendString(err.Error())
		},
	})
	var lastQueryCount int64
	app.Use(func(c *fiber.Ctx) error {
		ctx, stats := config.WithQueryStats(c.UserContext())
		c.SetUserContext(ctx)
		config.SetFallbackQueryStats(stats)
		defer config.SetFallbackQueryStats(nil)
		c.Locals(middleware.ContextUserIDKey, ownerID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		err := c.Next()
		lastQueryCount = stats.Count.Load()
		return err
	})
	app.Get("/projects", GetProjects)
	app.Get("/projects/:id", GetProjectByID)
	app.Get("/projects/:projectId/quotations", GetQuotationsByProject)
	app.Get("/projects/:projectId/comparison-matrix", GetComparisonMatrix)
	app.Get("/quotations/:id", GetQuotationByID)
	app.Get("/quotations/:id/reconciliations", GetReconciliationsByQuotation)
	app.Get("/chat/threads", ListChatThreads)
	app.Get("/review-queue", GetReviewQueue)
	app.Get("/review-queue/summary", GetReviewQueueSummary)

	checks := []struct {
		path      string
		maxCounts int64
	}{
		{"/projects", 3},
		{fmt.Sprintf("/projects/%d", projID), 3},
		{fmt.Sprintf("/projects/%d?include=summary", projID), 2},
		{fmt.Sprintf("/projects/%d/quotations", projID), 3},
		{fmt.Sprintf("/projects/%d/comparison-matrix", projID), 4},
		{"/quotations/1", 3},
		{"/quotations/1/reconciliations", 3},
		{"/chat/threads", 3},
		{"/review-queue", 2},
		{"/review-queue/summary", 2},
	}

	for _, tc := range checks {
		req := httptest.NewRequest("GET", tc.path, nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s request failed: %v", tc.path, err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("%s expected 200, got %d", tc.path, resp.StatusCode)
		}
		if lastQueryCount > tc.maxCounts {
			t.Fatalf("%s executed %d DB queries, max allowed %d", tc.path, lastQueryCount, tc.maxCounts)
		}
	}
}

func BenchmarkComputeComparisonMatrix(b *testing.B) {
	db, _, projID, _ := setupPerfGuardDB(b)
	var project models.ProcurementProject
	db.First(&project, projID)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ComputeComparisonMatrix(db, &project); err != nil {
			b.Fatalf("ComputeComparisonMatrix: %v", err)
		}
	}
}
