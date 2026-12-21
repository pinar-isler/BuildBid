package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupTenderSecurityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:ten_sec_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.UserCompany{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
		&models.ProjectEvent{},
		&models.ChatMessage{},
		&models.ActivityLog{},
		&models.ContractorInventoryItem{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	config.DB = db
	return db
}

// TEN-01: Withdrawn quotations are excluded from comparison matrix and cannot be awarded via direct API.
func TestTEN01_WithdrawnQuotationExcludedFromMatrixAndAward(t *testing.T) {
	db := setupTenderSecurityTestDB(t)
	owner := models.User{Email: "ten01_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	contractor := models.User{Email: "ten01_c@test.local", PasswordHash: "x", FullName: "Contractor", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&contractor)

	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-TEN01",
		Title:     "TEN01 Withdrawn Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusClosed,
	}
	db.Create(&proj)

	boq := models.MasterBOQItem{
		ProcurementProjectID: proj.ID,
		ItemCode:             "BOQ-1",
		Description:          "C30 Concrete",
		UnitOfMeasure:        "m3",
		EstimatedQuantity:    100,
		EstimatedUnitPrice:   100000,
	}
	db.Create(&boq)

	withdrawnQ := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		ContractorID:         &contractor.ID,
		SubmittedByUserID:    &contractor.ID,
		QuotationID:          "QUO-TEN01-WD",
		VendorName:           "Withdrawn Vendor",
		Currency:             "TRY",
		DocumentHashSHA256:   "hash_ten01_wd",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
		BidStatus:            models.QuotationStatusWithdrawn,
	}
	db.Create(&withdrawnQ)
	qi := models.QuotationItem{
		VendorQuotationID: withdrawnQ.ID,
		QuoteItemID:       "QI-TEN01-1",
		RawDescription:    "C30 Concrete",
		Quantity:          100,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   50000,
	}
	db.Create(&qi)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-TEN01-1",
		QuotationItemID:  qi.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	// 1. Matrix must exclude withdrawn quotation
	matrix, err := ComputeComparisonMatrix(db, &proj)
	if err != nil {
		t.Fatalf("ComputeComparisonMatrix: %v", err)
	}
	summaries := matrix["vendor_summaries"].([]VendorSummary)
	if len(summaries) != 0 {
		t.Fatalf("expected 0 active vendors in matrix, got %d", len(summaries))
	}

	// 2. Direct Award API must reject withdrawn quotation with 409
	app := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("auth_user_id", owner.ID)
		c.Locals("auth_user_role", models.RoleLandowner)
		return c.Next()
	})
	app.Post("/api/v1/projects/:id/award", AwardProject)

	body, _ := json.Marshal(map[string]any{"quotation_id": withdrawnQ.ID})
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/award", proj.ID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when awarding withdrawn quotation, got %d", resp.StatusCode)
	}
}

// TEN-02: Concurrent award requests must award at most once (1 succeeds, others get 409),
// and submission after deadline must fail atomically.
func TestTEN02_ConcurrentAwardsAndDeadlineRejection(t *testing.T) {
	db := setupTenderSecurityTestDB(t)
	owner := models.User{Email: "ten02_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	c1 := models.User{Email: "ten02_c1@test.local", PasswordHash: "x", FullName: "Contractor 1", Role: models.RoleContractor, IsActive: true}
	c2 := models.User{Email: "ten02_c2@test.local", PasswordHash: "x", FullName: "Contractor 2", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&c1)
	db.Create(&c2)

	// Part A: expired tender rejects submission
	past := time.Now().UTC().Add(-2 * time.Minute)
	expiredProj := models.ProcurementProject{
		OwnerID:            &owner.ID,
		ProjectID:          "TND-TEN02-EXP",
		Title:              "Expired Tender",
		Currency:           "TRY",
		Status:             models.ProjectStatusOpen,
		SubmissionDeadline: &past,
	}
	db.Create(&expiredProj)
	db.Create(&models.ProjectParticipant{ProjectID: expiredProj.ID, UserID: c1.ID})

	appExpired := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	appExpired.Use(func(c *fiber.Ctx) error {
		c.Locals("auth_user_id", c1.ID)
		c.Locals("auth_user_role", models.RoleContractor)
		return c.Next()
	})
	appExpired.Post("/api/v1/projects/:projectId/quotations", CreateQuotation)

	subBody, _ := json.Marshal(CreateQuotationRequest{
		VendorName: "Late Contractor",
		Items:      []QuotationItemInput{{RawDescription: "C30 Concrete", UnitOfMeasure: "m3", Quantity: 10, QuotedUnitPrice: 100}},
	})
	reqExp := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/quotations", expiredProj.ID), bytes.NewReader(subBody))
	reqExp.Header.Set("Content-Type", "application/json")
	respExp, err := appExpired.Test(reqExp)
	if err != nil {
		t.Fatalf("expired test: %v", err)
	}
	if respExp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for expired tender submission, got %d", respExp.StatusCode)
	}

	// Part B: concurrent award requests -> exactly one 200, rest 409
	closedProj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-TEN02-AWARD",
		Title:     "Concurrent Award Tender",
		Currency:  "TRY",
		Status:    models.ProjectStatusClosed,
	}
	db.Create(&closedProj)
	q1 := models.VendorQuotation{
		ProcurementProjectID: closedProj.ID,
		ContractorID:         &c1.ID,
		SubmittedByUserID:    &c1.ID,
		QuotationID:          "QUO-TEN02-1",
		VendorName:           "Vendor 1",
		DocumentHashSHA256:   "hash_ten02_1",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	q2 := models.VendorQuotation{
		ProcurementProjectID: closedProj.ID,
		ContractorID:         &c2.ID,
		SubmittedByUserID:    &c2.ID,
		QuotationID:          "QUO-TEN02-2",
		VendorName:           "Vendor 2",
		DocumentHashSHA256:   "hash_ten02_2",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&q1)
	db.Create(&q2)

	appAward := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	appAward.Use(func(c *fiber.Ctx) error {
		c.Locals("auth_user_id", owner.ID)
		c.Locals("auth_user_role", models.RoleLandowner)
		return c.Next()
	})
	appAward.Post("/api/v1/projects/:id/award", AwardProject)

	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for _, qid := range []uint{q1.ID, q2.ID} {
		wg.Add(1)
		go func(targetID uint) {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]any{"quotation_id": targetID})
			r := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/award", closedProj.ID), bytes.NewReader(payload))
			r.Header.Set("Content-Type", "application/json")
			resp, err := appAward.Test(r, 10000)
			if err != nil {
				codes <- 500
				return
			}
			codes <- resp.StatusCode
		}(qid)
	}
	wg.Wait()
	close(codes)

	var okCount, conflictCount int
	for code := range codes {
		if code == http.StatusOK {
			okCount++
		} else if code == http.StatusConflict {
			conflictCount++
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected exactly 1 award success (200) and 1 conflict (409), got ok=%d conflict=%d", okCount, conflictCount)
	}
}

// TEN-03 & TEN-04: Identical document hash submitted by two contractors must stay completely isolated;
// uploaded documents are stored safely, retrievable only by authorized actors, and deleted with the quotation.
func TestTEN03_TEN04_CrossContractorHashIsolationAndDocumentLifecycle(t *testing.T) {
	db := setupTenderSecurityTestDB(t)
	tmpDir := t.TempDir()
	t.Setenv("UPLOAD_DIR", tmpDir)

	owner := models.User{Email: "ten03_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	cA := models.User{Email: "ten03_ca@test.local", PasswordHash: "x", FullName: "Alpha Builder", Role: models.RoleContractor, IsActive: true}
	cB := models.User{Email: "ten03_cb@test.local", PasswordHash: "x", FullName: "Beta Builder", Role: models.RoleContractor, IsActive: true}
	db.Create(&owner)
	db.Create(&cA)
	db.Create(&cB)

	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-TEN03",
		Title:     "Cross Contractor Isolation",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: cA.ID})
	db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: cB.ID})

	buildAppFor := func(uid uint, role string) *fiber.App {
		a := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
		a.Use(func(c *fiber.Ctx) error {
			c.Locals("auth_user_id", uid)
			c.Locals("auth_user_role", role)
			return c.Next()
		})
		a.Post("/api/v1/projects/:projectId/quotations/upload", UploadQuotationFile)
		a.Get("/api/v1/quotations/:id/document", DownloadQuotationDocument)
		a.Delete("/api/v1/quotations/:id", DeleteQuotation)
		return a
	}

	csvContent := "description,unit,quantity,unit_price\nC30 Concrete,m3,50,2500\n"
	uploadCSV := func(app *fiber.App, vendor string) (*http.Response, map[string]any) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("vendor_name", vendor)
		fw, _ := w.CreateFormFile("file", "quote.csv")
		_, _ = fw.Write([]byte(csvContent))
		_ = w.Close()

		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/quotations/upload", proj.ID), &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := app.Test(req, 10000)
		if err != nil {
			t.Fatalf("upload test: %v", err)
		}
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp, body
	}

	appA := buildAppFor(cA.ID, models.RoleContractor)
	appB := buildAppFor(cB.ID, models.RoleContractor)
	appOwner := buildAppFor(owner.ID, models.RoleLandowner)

	respA, bodyA := uploadCSV(appA, "Alpha Co")
	if respA.StatusCode != http.StatusCreated {
		t.Fatalf("expected Contractor A upload 201, got %d: %+v", respA.StatusCode, bodyA)
	}
	// Identical CSV uploaded by Contractor B must succeed with its own quotation (no leak of A's quotation!)
	respB, bodyB := uploadCSV(appB, "Beta Co")
	if respB.StatusCode != http.StatusCreated {
		t.Fatalf("expected Contractor B identical-file upload 201 (isolated from A), got %d: %+v", respB.StatusCode, bodyB)
	}
	if bodyB["cached"] == true {
		t.Fatalf("Contractor B must NEVER receive cached=true from Contractor A's file")
	}

	var qA, qB models.VendorQuotation
	db.Where("contractor_id = ?", cA.ID).First(&qA)
	db.Where("contractor_id = ?", cB.ID).First(&qB)
	if qA.ID == 0 || qB.ID == 0 || qA.ID == qB.ID {
		t.Fatalf("expected distinct quotation records for A and B, got A=%d B=%d", qA.ID, qB.ID)
	}
	if qA.StoredFilePath == "" {
		t.Fatalf("expected StoredFilePath to be persisted for TEN-04")
	}
	if _, err := os.Stat(qA.StoredFilePath); err != nil {
		t.Fatalf("expected stored file to exist on disk at %s: %v", qA.StoredFilePath, err)
	}

	// Contractor A retrying identical upload MUST see their own cached=true
	respADup, bodyADup := uploadCSV(appA, "Alpha Co")
	if respADup.StatusCode != http.StatusOK || bodyADup["cached"] != true {
		t.Fatalf("expected Contractor A re-upload to return 200 cached=true, got %d %+v", respADup.StatusCode, bodyADup)
	}

	// TEN-04: Contractor B cannot download Contractor A's document (403)
	reqBReadA := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/quotations/%d/document", qA.ID), nil)
	respBReadA, _ := appB.Test(reqBReadA)
	if respBReadA.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Contractor B tries to download Contractor A's document, got %d", respBReadA.StatusCode)
	}

	// Contractor A and Project Owner CAN download Contractor A's document (200)
	reqAReadA := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/quotations/%d/document", qA.ID), nil)
	respAReadA, _ := appA.Test(reqAReadA)
	if respAReadA.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when Contractor A downloads own document, got %d", respAReadA.StatusCode)
	}
	reqOwnerReadA := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/quotations/%d/document", qA.ID), nil)
	respOwnerReadA, _ := appOwner.Test(reqOwnerReadA)
	if respOwnerReadA.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when Owner downloads Contractor A's document, got %d", respOwnerReadA.StatusCode)
	}

	// Path traversal protection on resolveSafeUploadPath
	outsidePath := filepath.Join(filepath.Dir(tmpDir), "outside_secret.txt")
	if _, ok := resolveSafeUploadPath(outsidePath); ok {
		t.Fatalf("resolveSafeUploadPath must reject paths outside UPLOAD_DIR")
	}

	// Deleting quotation must remove its stored file
	storedA := qA.StoredFilePath
	reqDel := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/quotations/%d", qA.ID), nil)
	respDel, _ := appOwner.Test(reqDel)
	if respDel.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on DeleteQuotation, got %d", respDel.StatusCode)
	}
	if _, err := os.Stat(storedA); !os.IsNotExist(err) {
		t.Fatalf("expected stored file %s to be deleted after DeleteQuotation", storedA)
	}
}
