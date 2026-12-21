package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// SEC-01 & SEC-03: Comprehensive cross-user, cross-contractor, and cross-landowner authorization audit,
// plus activity log reliability & sensitive data redaction.
func TestSEC01_AuthorizationIsolationMatrix(t *testing.T) {
	dsn := fmt.Sprintf("file:sec01_authz_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.TitleDeedRecord{},
		&models.TitleDeedRevision{},
		&models.ShareholderEquity{},
		&models.ContractorInventoryItem{},
		&models.BidDraft{},
		&models.ChatMessage{},
		&models.ActivityLog{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	ownerA := models.User{Email: "sec01_oa@test.local", PasswordHash: "x", FullName: "Owner A", Role: models.RoleLandowner, IsActive: true}
	ownerB := models.User{Email: "sec01_ob@test.local", PasswordHash: "x", FullName: "Owner B", Role: models.RoleLandowner, IsActive: true}
	contA := models.User{Email: "sec01_ca@test.local", PasswordHash: "x", FullName: "Contractor A", Role: models.RoleContractor, IsActive: true}
	contB := models.User{Email: "sec01_cb@test.local", PasswordHash: "x", FullName: "Contractor B", Role: models.RoleContractor, IsActive: true}
	db.Create(&ownerA)
	db.Create(&ownerB)
	db.Create(&contA)
	db.Create(&contB)

	projA := models.ProcurementProject{OwnerID: &ownerA.ID, ProjectID: "TND-SEC-A", Title: "Owner A Tender", Currency: "TRY", Status: models.ProjectStatusOpen}
	db.Create(&projA)
	db.Create(&models.ProjectParticipant{ProjectID: projA.ID, UserID: contA.ID})
	db.Create(&models.ProjectParticipant{ProjectID: projA.ID, UserID: contB.ID})

	deedA := models.TitleDeedRecord{ProcurementProjectID: projA.ID, TitleDeedID: "TAPU-SEC-A", Province: "Istanbul", District: "Besiktas", BlockNo: "1", ParcelNo: "2", TotalAreaM2: 500}
	db.Create(&deedA)

	qA := models.VendorQuotation{
		ProcurementProjectID: projA.ID,
		ContractorID:         &contA.ID,
		SubmittedByUserID:    &contA.ID,
		QuotationID:          "QUO-SEC-A",
		VendorName:           "Alpha Co",
		DocumentHashSHA256:   "hash_sec_a",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qA)

	invA := models.ContractorInventoryItem{
		ContractorID:  contA.ID,
		ItemName:      "Private Steel",
		IdentityKey:   "private steel|ton",
		Unit:          "ton",
		StockQuantity: 50,
	}
	db.Create(&invA)

	app := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	app.Use(func(c *fiber.Ctx) error {
		switch c.Get("X-Actor") {
		case "ownerB":
			c.Locals(middleware.ContextUserIDKey, ownerB.ID)
			c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		case "contB":
			c.Locals(middleware.ContextUserIDKey, contB.ID)
			c.Locals(middleware.ContextRoleKey, models.RoleContractor)
		case "ownerA":
			c.Locals(middleware.ContextUserIDKey, ownerA.ID)
			c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		}
		return c.Next()
	})
	app.Get("/projects/:projectId/comparison-matrix", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), GetComparisonMatrix)
	app.Get("/projects/:projectId/title-deed", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), GetTitleDeedByProject)
	app.Get("/projects/:projectId/activity", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), GetProjectActivity)
	app.Get("/quotations/:id", GetQuotationByID)
	app.Get("/quotations/:id/receipt", GetQuotationReceipt)
	app.Post("/quotations/:id/withdraw", WithdrawQuotation)
	app.Delete("/contractor/inventory/:id", middleware.RequireRole(models.RoleContractor), DeleteContractorInventoryItem)
	app.Get("/contractor/inventory", middleware.RequireRole(models.RoleContractor), ListContractorInventory)

	cases := []struct {
		name       string
		actor      string
		method     string
		path       string
		wantStatus int
	}{
		{"OwnerB cannot view OwnerA comparison matrix", "ownerB", http.MethodGet, fmt.Sprintf("/projects/%d/comparison-matrix", projA.ID), http.StatusForbidden},
		{"OwnerB cannot view OwnerA title deed", "ownerB", http.MethodGet, fmt.Sprintf("/projects/%d/title-deed", projA.ID), http.StatusForbidden},
		{"OwnerB cannot view OwnerA activity log", "ownerB", http.MethodGet, fmt.Sprintf("/projects/%d/activity", projA.ID), http.StatusForbidden},
		{"OwnerA cannot read contractor inventory", "ownerA", http.MethodGet, "/contractor/inventory", http.StatusForbidden},
		{"ContractorB cannot view comparison matrix", "contB", http.MethodGet, fmt.Sprintf("/projects/%d/comparison-matrix", projA.ID), http.StatusForbidden},
		{"ContractorB cannot view title deed", "contB", http.MethodGet, fmt.Sprintf("/projects/%d/title-deed", projA.ID), http.StatusForbidden},
		{"ContractorB cannot view activity log", "contB", http.MethodGet, fmt.Sprintf("/projects/%d/activity", projA.ID), http.StatusForbidden},
		{"ContractorB cannot view ContractorA quotation", "contB", http.MethodGet, fmt.Sprintf("/quotations/%d", qA.ID), http.StatusForbidden},
		{"ContractorB cannot view ContractorA receipt", "contB", http.MethodGet, fmt.Sprintf("/quotations/%d/receipt", qA.ID), http.StatusForbidden},
		{"ContractorB cannot withdraw ContractorA quotation", "contB", http.MethodPost, fmt.Sprintf("/quotations/%d/withdraw", qA.ID), http.StatusForbidden},
		{"ContractorB cannot delete ContractorA inventory", "contB", http.MethodDelete, fmt.Sprintf("/contractor/inventory/%d", invA.ID), http.StatusNotFound},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("X-Actor", tc.actor)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s: app.Test err=%v", tc.name, err)
		}
		if resp.StatusCode != tc.wantStatus {
			t.Fatalf("%s: expected HTTP %d, got %d", tc.name, tc.wantStatus, resp.StatusCode)
		}
	}
}

// SEC-03: Activity logs mask sensitive TCKN/national IDs and bearer/API tokens and persist transactionally.
func TestSEC03_ActivityLogRedactionAndTransactionalPersistence(t *testing.T) {
	dsn := fmt.Sprintf("file:sec03_act_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	_ = db.AutoMigrate(&models.User{}, &models.ActivityLog{})
	owner := models.User{Email: "sec03@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)

	err = RecordProjectActivityInTx(db, 1, models.ActivityBidAdded, nil, "Vendor X", owner.ID, models.RoleLandowner,
		"Uploaded bid for 10000000146 with Bearer eyJhbGciOiJIUzI1NiJ9.secret.sig and sk-proj1234567890abcdef")
	if err != nil {
		t.Fatalf("RecordProjectActivityInTx: %v", err)
	}

	var saved models.ActivityLog
	if err := db.First(&saved).Error; err != nil {
		t.Fatalf("load saved activity: %v", err)
	}
	if strings.Contains(saved.Summary, "10000000146") || strings.Contains(saved.Summary, "eyJhbGciOiJIUzI1NiJ9") || strings.Contains(saved.Summary, "sk-proj1234567890abcdef") {
		t.Fatalf("SEC-03 failed: sensitive data leaked into activity log summary: %q", saved.Summary)
	}
}
