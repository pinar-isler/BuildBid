package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"
	"github.com/pinar-isler/BuildBid/validation/extraction"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupTapuRemediationApp(t *testing.T) (*fiber.App, *gorm.DB, models.User, models.ProcurementProject) {
	t.Helper()
	dsn := fmt.Sprintf("file:tapu_remed_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.TitleDeedRecord{},
		&models.TitleDeedRevision{},
		&models.ShareholderEquity{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	owner := models.User{Email: "tapu_owner@test.local", PasswordHash: "x", FullName: "Landowner", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)
	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-TAPU-REMED",
		Title:     "Tapu Remediation Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)

	app := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.ContextUserIDKey, owner.ID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		return c.Next()
	})
	app.Get("/api/v1/projects/:projectId/title-deed", GetTitleDeedByProject)
	app.Get("/api/v1/projects/:projectId/title-deed/revisions", GetTitleDeedRevisions)
	app.Post("/api/v1/projects/:projectId/title-deed", UpsertTitleDeedByProject)
	return app, db, owner, proj
}

// TAP-01, TAP-02, TAP-03, TAP-05, TAP-06 end-to-end handler regression test.
func TestTAP01_to_TAP06_UpsertValidationLeadingZerosAndRevisions(t *testing.T) {
	app, _, _, proj := setupTapuRemediationApp(t)
	url := fmt.Sprintf("/api/v1/projects/%d/title-deed", proj.ID)

	// 1. TAP-01: Invalid fraction 3/2 or 1/0 must return 400
	badBody, _ := json.Marshal(UpsertTitleDeedRequest{
		Province:    "Istanbul",
		District:    "Kadikoy",
		BlockNo:     "0012",
		ParcelNo:    "0045",
		TotalAreaM2: 1250,
		Shareholders: []ShareholderInput{
			{FullName: "Bad Share", ShareFraction: "3/2"},
		},
	})
	reqBad := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(badBody))
	reqBad.Header.Set("Content-Type", "application/json")
	respBad, _ := app.Test(reqBad)
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for 3/2 fraction, got %d", respBad.StatusCode)
	}

	// 2. TAP-03: Total > 100% must return 400
	overBody, _ := json.Marshal(UpsertTitleDeedRequest{
		Province:    "Istanbul",
		District:    "Kadikoy",
		BlockNo:     "0012",
		ParcelNo:    "0045",
		TotalAreaM2: 1250,
		Shareholders: []ShareholderInput{
			{FullName: "A", ShareFraction: "2/3"},
			{FullName: "B", ShareFraction: "1/2"},
		},
	})
	reqOver := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(overBody))
	reqOver.Header.Set("Content-Type", "application/json")
	respOver, _ := app.Test(reqOver)
	if respOver.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for >100%% ownership, got %d", respOver.StatusCode)
	}

	// 3. TAP-02 & TAP-05: Submitted wrong computed_area_m2 (900 instead of 625) is overridden with derived 625,
	// leading zeros on BlockNo/ParcelNo/SheetNo + Neighborhood/LandUseType preserved, KVKK ID masked.
	wrongArea := 900.0
	incompleteBody, _ := json.Marshal(UpsertTitleDeedRequest{
		Province:     "Istanbul",
		District:     "Kadikoy",
		Neighborhood: "Caferaga",
		BlockNo:      "0012",
		ParcelNo:     "0045",
		SheetNo:      "0007-A",
		LandUseType:  "Arsa",
		TotalAreaM2:  1250,
		Shareholders: []ShareholderInput{
			{FullName: "Ayse Yilmaz", MaskedNationalID: "10000000146", ShareFraction: "1/2", ComputedAreaM2: &wrongArea},
		},
	})
	reqInc := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(incompleteBody))
	reqInc.Header.Set("Content-Type", "application/json")
	respInc, _ := app.Test(reqInc)
	if respInc.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on incomplete upsert, got %d", respInc.StatusCode)
	}
	var saved1 models.TitleDeedRecord
	_ = json.NewDecoder(respInc.Body).Decode(&saved1)
	if saved1.BlockNo != "0012" || saved1.ParcelNo != "0045" || saved1.SheetNo != "0007-A" || saved1.Neighborhood != "Caferaga" || saved1.LandUseType != "Arsa" {
		t.Fatalf("TAP-05 failed: fields or leading zeros lost: %+v", saved1)
	}
	if saved1.OwnershipStatus != services.TapuOwnershipIncomplete || saved1.ExtractionStatus != "NeedsReview" || saved1.IsHumanVerified {
		t.Fatalf("TAP-03/04 failed: expected INCOMPLETE + NeedsReview + not verified, got %+v", saved1)
	}
	if saved1.UnallocatedAreaM2 != 625 || saved1.AllocatedPct != 50 {
		t.Fatalf("expected 50%% allocated / 625 m2 unallocated, got %.2f%% / %.2f", saved1.AllocatedPct, saved1.UnallocatedAreaM2)
	}
	if len(saved1.ShareholderEquities) != 1 || saved1.ShareholderEquities[0].ComputedAreaM2 != 625 {
		t.Fatalf("TAP-02 failed: expected server-derived 625 m2, got %+v", saved1.ShareholderEquities)
	}
	if saved1.ShareholderEquities[0].MaskedNationalID == "10000000146" {
		t.Fatalf("KVKK masking failed: unmasked national ID persisted")
	}

	// 4. Complete 100% update -> becomes Verified + Revision 2 recorded
	completeBody, _ := json.Marshal(UpsertTitleDeedRequest{
		Province:     "Istanbul",
		District:     "Kadikoy",
		Neighborhood: "Caferaga",
		BlockNo:      "0012",
		ParcelNo:     "0045",
		SheetNo:      "0007-A",
		LandUseType:  "Arsa",
		TotalAreaM2:  1250,
		MarkVerified: true,
		Shareholders: []ShareholderInput{
			{FullName: "Ayse Yilmaz", MaskedNationalID: "10000000146", ShareFraction: "1/2"},
			{FullName: "Mehmet Demir", MaskedNationalID: "22222222222", ShareFraction: "1/2"},
		},
	})
	reqComp := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(completeBody))
	reqComp.Header.Set("Content-Type", "application/json")
	respComp, _ := app.Test(reqComp)
	if respComp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on complete upsert, got %d", respComp.StatusCode)
	}
	var saved2 models.TitleDeedRecord
	_ = json.NewDecoder(respComp.Body).Decode(&saved2)
	if !saved2.IsHumanVerified || saved2.OwnershipStatus != services.TapuOwnershipComplete || saved2.RevisionNumber != 2 {
		t.Fatalf("expected verified COMPLETE revision 2, got %+v", saved2)
	}

	// 5. TAP-06: Revision history contains both revisions
	reqRev := httptest.NewRequest(http.MethodGet, url+"/revisions", nil)
	respRev, _ := app.Test(reqRev)
	if respRev.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on revisions, got %d", respRev.StatusCode)
	}
	var revResp struct {
		Data []models.TitleDeedRevision `json:"data"`
	}
	_ = json.NewDecoder(respRev.Body).Decode(&revResp)
	if len(revResp.Data) != 2 {
		t.Fatalf("expected 2 title deed revisions, got %d", len(revResp.Data))
	}
}

// TAP-04 & TAP-06: AI extraction with NeedsReview stays NeedsReview (not Verified),
// and cannot silently overwrite a human-verified Tapu without overwrite_verified=true.
func TestTAP04_TAP06_AIExtractionRespectsNeedsReviewAndProtectsVerifiedRecord(t *testing.T) {
	app, db, owner, proj := setupTapuRemediationApp(t)

	// Register helper route invoking persistExtractedTitleDeed directly to test extraction persistence without external LLM calls.
	var nextExtracted *services.ExtractedTitleDeed
	app.Post("/test/persist-extracted", func(c *fiber.Ctx) error {
		return persistExtractedTitleDeed(c, db, &proj, owner.ID, "sha256_tapu_doc_001", nextExtracted)
	})

	// 1. AI extraction returns NeedsReview + missing fields -> stored as NeedsReview, IsHumanVerified=false, preserves all fields
	nextExtracted = &services.ExtractedTitleDeed{
		Province:     "Ankara",
		District:     "Cankaya",
		Neighborhood: "Kizilay",
		BlockNo:      "0099",
		ParcelNo:     "0003",
		SheetNo:      "G22-A",
		LandUseType:  "Konut",
		TotalAreaM2:  1000,
		Status:       "NeedsReview",
		UnavailableInfo: []extraction.UnavailableField{
			{Pointer: "/shareholders/1/nationalId", Reason: "unreadable_scan"},
		},
		Shareholders: []services.ExtractedShareholder{
			{FullName: "Test Owner", MaskedNationalID: "10000000146", ShareFraction: "1/2"},
		},
	}
	req1 := httptest.NewRequest(http.MethodPost, "/test/persist-extracted", nil)
	resp1, _ := app.Test(req1)
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for extracted tapu, got %d", resp1.StatusCode)
	}
	var saved models.TitleDeedRecord
	_ = json.NewDecoder(resp1.Body).Decode(&saved)
	if saved.ExtractionStatus != "NeedsReview" || saved.IsHumanVerified {
		t.Fatalf("TAP-04 failed: expected ExtractionStatus=NeedsReview and IsHumanVerified=false, got %+v", saved)
	}
	if saved.Neighborhood != "Kizilay" || saved.SheetNo != "G22-A" || saved.LandUseType != "Konut" || saved.BlockNo != "0099" {
		t.Fatalf("TAP-05 failed: missing fields or leading zeros in AI persistence: %+v", saved)
	}
	if saved.UnavailableFields == "" {
		t.Fatalf("expected UnavailableFields JSON to be preserved")
	}

	// 2. Mark existing Tapu as human-verified; subsequent AI upload without overwrite_verified=true MUST return 409
	db.Model(&saved).Updates(map[string]any{"is_human_verified": true, "extraction_status": "Verified"})
	req2 := httptest.NewRequest(http.MethodPost, "/test/persist-extracted", nil)
	resp2, _ := app.Test(req2)
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("TAP-06 failed: expected 409 Conflict when AI upload tries to overwrite verified Tapu, got %d", resp2.StatusCode)
	}

	// 3. With overwrite_verified=true, creates Revision 2 while keeping Revision 1 in history
	req3 := httptest.NewRequest(http.MethodPost, "/test/persist-extracted?overwrite_verified=true", nil)
	resp3, _ := app.Test(req3)
	if resp3.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 when overwrite_verified=true, got %d", resp3.StatusCode)
	}
	var revCount int64
	db.Model(&models.TitleDeedRevision{}).Where("procurement_project_id = ?", proj.ID).Count(&revCount)
	if revCount != 2 {
		t.Fatalf("expected 2 preserved revisions, got %d", revCount)
	}
}

// Regression test: legacy Tapu rows with empty ownership_status / 0 allocated_pct hydrate dynamically on GET,
// and pre-masked IDs like "***-***-1201" are preserved verbatim.
func TestTAP_LegacyRowOwnershipHydrationAndPreMaskedIDPreservation(t *testing.T) {
	app, db, _, proj := setupTapuRemediationApp(t)

	legacy := models.TitleDeedRecord{
		ProcurementProjectID: proj.ID,
		TitleDeedID:          "TAPU-LEGACY-1",
		Province:             "Ankara",
		District:             "Cankaya",
		BlockNo:              "0904",
		ParcelNo:             "0021",
		TotalAreaM2:          87625,
		OwnershipStatus:      "",
		AllocatedPct:         0,
	}
	db.Create(&legacy)
	db.Create(&models.ShareholderEquity{
		TitleDeedRecordID: legacy.ID,
		ShareholderID:     "SH-LEGACY-1",
		FullName:          "Deneme Paydas D",
		MaskedNationalID:  services.MaskNationalIDKVKK("***-***-1201"),
		ShareFraction:     "1/1",
		ComputedAreaM2:    87625,
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/title-deed", proj.ID), nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET title-deed failed: err=%v status=%d", err, resp.StatusCode)
	}
	var got models.TitleDeedRecord
	_ = json.NewDecoder(resp.Body).Decode(&got)
	if got.OwnershipStatus != services.TapuOwnershipComplete || got.AllocatedPct != 100 || got.UnallocatedAreaM2 != 0 {
		t.Fatalf("expected hydrated COMPLETE / 100%% / 0 unallocated, got status=%q pct=%.2f unalloc=%.2f",
			got.OwnershipStatus, got.AllocatedPct, got.UnallocatedAreaM2)
	}
	if len(got.ShareholderEquities) != 1 || got.ShareholderEquities[0].MaskedNationalID != "***-***-1201" {
		t.Fatalf("expected pre-masked ID '***-***-1201' preserved, got %+v", got.ShareholderEquities)
	}
}
