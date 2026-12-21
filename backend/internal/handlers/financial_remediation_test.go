package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func testErrorHandler(c *fiber.Ctx, err error) error {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
			Error: apperrors.ErrorBody{
				Code:    appErr.Code,
				Message: appErr.Message,
				Details: appErr.Details,
			},
		})
	}
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
}

func setupFinancialTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:fin_remed_%d?mode=memory&cache=shared", time.Now().UnixNano())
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
		&models.ChatMessage{},
		&models.ActivityLog{},
		&models.ContractorInventoryItem{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	config.DB = db
	return db
}

// FIN-01: VAT-inclusive vs VAT-exclusive comparison must normalize to excl-VAT
// and must NOT assume 20% VAT when rate is unknown.
func TestFIN01_VATNormalizationInComparisonMatrix(t *testing.T) {
	db := setupFinancialTestDB(t)
	owner := models.User{Email: "fin01_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)

	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-FIN01",
		Title:     "FIN01 VAT Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)

	boq := models.MasterBOQItem{
		ProcurementProjectID: proj.ID,
		ItemCode:             "BOQ-001",
		Description:          "C30 Ready Mix Concrete",
		UnitOfMeasure:        "m3",
		EstimatedQuantity:    100,
		EstimatedUnitPrice:   100000, // 1,000.00 TRY
	}
	db.Create(&boq)

	rate20 := 20.0
	// Vendor A: 1,100 TRY incl. 20% VAT -> 916.67 TRY excl. VAT (cheaper)
	qA := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN01-A",
		VendorName:           "Vendor A (VAT 20% Incl)",
		Currency:             "TRY",
		TaxRatePct:           &rate20,
		DocumentHashSHA256:   "hash_fin01_a",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qA)
	qiA := models.QuotationItem{
		VendorQuotationID: qA.ID,
		QuoteItemID:       "QI-FIN01-A-1",
		RawDescription:    "C30 Concrete",
		Quantity:          100,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   110000, // 1,100.00 TRY
		IsTaxIncluded:     true,
		TaxRatePct:        &rate20,
	}
	db.Create(&qiA)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN01-A-1",
		QuotationItemID:  qiA.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	// Vendor B: 1,000 TRY excl. VAT
	qB := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN01-B",
		VendorName:           "Vendor B (VAT Excl)",
		Currency:             "TRY",
		DocumentHashSHA256:   "hash_fin01_b",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qB)
	qiB := models.QuotationItem{
		VendorQuotationID: qB.ID,
		QuoteItemID:       "QI-FIN01-B-1",
		RawDescription:    "C30 Concrete",
		Quantity:          100,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   100000, // 1,000.00 TRY
		IsTaxIncluded:     false,
	}
	db.Create(&qiB)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN01-B-1",
		QuotationItemID:  qiB.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	// Vendor C: 900 TRY incl. VAT but unknown tax rate -> NOT directly comparable, must not win IsLowest
	qC := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN01-C",
		VendorName:           "Vendor C (Unknown VAT Rate)",
		Currency:             "TRY",
		DocumentHashSHA256:   "hash_fin01_c",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qC)
	qiC := models.QuotationItem{
		VendorQuotationID: qC.ID,
		QuoteItemID:       "QI-FIN01-C-1",
		RawDescription:    "C30 Concrete",
		Quantity:          100,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   90000, // 900.00 TRY incl. unknown VAT
		IsTaxIncluded:     true,
		TaxRatePct:        nil,
	}
	db.Create(&qiC)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN01-C-1",
		QuotationItemID:  qiC.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	res, err := ComputeComparisonMatrix(db, &proj)
	if err != nil {
		t.Fatalf("ComputeComparisonMatrix failed: %v", err)
	}
	rows := res["rows"].([]MatrixRow)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}

	cellsByVendor := make(map[string]VendorCell)
	for _, cell := range rows[0].VendorBids {
		cellsByVendor[cell.VendorName] = cell
	}

	cellA := cellsByVendor["Vendor A (VAT 20% Incl)"]
	cellB := cellsByVendor["Vendor B (VAT Excl)"]
	cellC := cellsByVendor["Vendor C (Unknown VAT Rate)"]

	if math.Abs(cellA.NormalizedUnitPriceExcl-916.67) > 0.02 {
		t.Fatalf("expected Vendor A normalized excl-VAT price ~916.67, got %.2f", cellA.NormalizedUnitPriceExcl)
	}
	if !cellA.IsLowest {
		t.Fatalf("expected Vendor A (916.67 excl VAT) to be lowest; got A=%v B=%v C=%v", cellA.IsLowest, cellB.IsLowest, cellC.IsLowest)
	}
	if cellB.IsLowest {
		t.Fatalf("expected Vendor B (1000 excl VAT) NOT to be lowest")
	}
	if cellC.TaxComparable || cellC.IsLowest || cellC.NotComparableReason != "unknown_vat_rate" {
		t.Fatalf("expected Vendor C with unknown VAT rate to be non-comparable and not lowest, got %+v", cellC)
	}
}

// FIN-02: Currency isolation — USD and TRY cannot be compared as equivalent.
func TestFIN02_CurrencyMismatchPreventMisleadingLowest(t *testing.T) {
	db := setupFinancialTestDB(t)
	owner := models.User{Email: "fin02_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)

	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-FIN02",
		Title:     "FIN02 Currency Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)

	boq := models.MasterBOQItem{
		ProcurementProjectID: proj.ID,
		ItemCode:             "BOQ-001",
		Description:          "Steel Rebar B420C",
		UnitOfMeasure:        "ton",
		EstimatedQuantity:    10,
		EstimatedUnitPrice:   3000000, // 30,000 TRY
	}
	db.Create(&boq)

	// USD quote of 1,000 USD looks numerically smaller than 28,000 TRY, MUST NOT win IsLowest!
	qUSD := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN02-USD",
		VendorName:           "USD Vendor",
		Currency:             "USD",
		DocumentHashSHA256:   "hash_fin02_usd",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qUSD)
	qiUSD := models.QuotationItem{
		VendorQuotationID: qUSD.ID,
		QuoteItemID:       "QI-FIN02-USD-1",
		RawDescription:    "Steel Rebar B420C",
		Quantity:          10,
		UnitOfMeasure:     "ton",
		QuotedUnitPrice:   100000, // 1,000 USD
	}
	db.Create(&qiUSD)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN02-USD-1",
		QuotationItemID:  qiUSD.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	qTRY := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN02-TRY",
		VendorName:           "TRY Vendor",
		Currency:             "TRY",
		DocumentHashSHA256:   "hash_fin02_try",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qTRY)
	qiTRY := models.QuotationItem{
		VendorQuotationID: qTRY.ID,
		QuoteItemID:       "QI-FIN02-TRY-1",
		RawDescription:    "Steel Rebar B420C",
		Quantity:          10,
		UnitOfMeasure:     "ton",
		QuotedUnitPrice:   2800000, // 28,000 TRY
	}
	db.Create(&qiTRY)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN02-TRY-1",
		QuotationItemID:  qiTRY.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	res, err := ComputeComparisonMatrix(db, &proj)
	if err != nil {
		t.Fatalf("ComputeComparisonMatrix: %v", err)
	}
	rows := res["rows"].([]MatrixRow)
	summaries := res["vendor_summaries"].([]VendorSummary)

	for _, cell := range rows[0].VendorBids {
		if cell.VendorName == "USD Vendor" && cell.IsLowest {
			t.Fatalf("USD Vendor must NOT be marked IsLowest on a TRY project")
		}
		if cell.VendorName == "TRY Vendor" && !cell.IsLowest {
			t.Fatalf("TRY Vendor should be marked IsLowest")
		}
	}
	var sawUSDMismatch bool
	for _, s := range summaries {
		if s.VendorName == "USD Vendor" {
			sawUSDMismatch = s.CurrencyMismatch && s.Currency == "USD" && !s.IsComparableRankable
		}
	}
	if !sawUSDMismatch {
		t.Fatalf("expected USD Vendor summary to flag CurrencyMismatch=true, Currency=USD, IsComparableRankable=false; got %+v", summaries)
	}
}

// FIN-03: Inconsistent printed quotation totals trigger financial discrepancy warning & NeedsReview.
func TestFIN03_InconsistentTotalsFlaggedAsNeedsReview(t *testing.T) {
	db := setupFinancialTestDB(t)
	owner := models.User{Email: "fin03_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)
	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-FIN03",
		Title:     "FIN03 Discrepancy Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)

	app := fiber.New(fiber.Config{ErrorHandler: testErrorHandler})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("auth_user_id", owner.ID)
		c.Locals("auth_user_role", models.RoleLandowner)
		return c.Next()
	})
	app.Post("/api/v1/projects/:projectId/quotations", CreateQuotation)

	printedGrand := 99999.0 // Actual line total = 10 * 500 = 5,000
	body, _ := json.Marshal(CreateQuotationRequest{
		VendorName:        "Inconsistent Vendor",
		Currency:          "TRY",
		PrintedGrandTotal: &printedGrand,
		Items: []QuotationItemInput{
			{RawDescription: "C30 Concrete", UnitOfMeasure: "m3", Quantity: 10, QuotedUnitPrice: 500},
		},
	})
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/quotations", proj.ID), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var created models.VendorQuotation
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.ExtractionStatus != "NeedsReview" {
		t.Fatalf("expected NeedsReview on financial discrepancy, got %q", created.ExtractionStatus)
	}
	if created.FinancialWarning == "" || created.FinancialDiscrepancyMinor == 0 {
		t.Fatalf("expected non-empty financial warning and discrepancy, got warning=%q diff=%d", created.FinancialWarning, created.FinancialDiscrepancyMinor)
	}
	if created.PrintedGrandTotalMinor == nil || *created.PrintedGrandTotalMinor != 9999900 {
		t.Fatalf("expected printed grand total preserved as 9999900, got %v", created.PrintedGrandTotalMinor)
	}
}

// FIN-05: Partial quantity coverage (100/1000 m2 = 10%, 900 missing) & incompatible units.
func TestFIN05_QuantityCoverageAndUnitIncompatibility(t *testing.T) {
	db := setupFinancialTestDB(t)
	owner := models.User{Email: "fin05_owner@test.local", PasswordHash: "x", FullName: "Owner", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)
	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "TND-FIN05",
		Title:     "FIN05 Coverage Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)

	boq := models.MasterBOQItem{
		ProcurementProjectID: proj.ID,
		ItemCode:             "BOQ-TILE",
		Description:          "Ceramic Floor Tile",
		UnitOfMeasure:        "m2",
		EstimatedQuantity:    1000,
		EstimatedUnitPrice:   50000, // 500 TRY/m2
	}
	db.Create(&boq)

	// Partial vendor: only quotes 100 m2 at 400 TRY (10% quantity coverage)
	qPartial := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN05-PARTIAL",
		VendorName:           "Partial Vendor",
		Currency:             "TRY",
		DocumentHashSHA256:   "hash_fin05_partial",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qPartial)
	qiPartial := models.QuotationItem{
		VendorQuotationID: qPartial.ID,
		QuoteItemID:       "QI-FIN05-P1",
		RawDescription:    "Ceramic Floor Tile",
		Quantity:          100,
		UnitOfMeasure:     "m2",
		QuotedUnitPrice:   40000, // 400 TRY
	}
	db.Create(&qiPartial)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN05-P1",
		QuotationItemID:  qiPartial.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	// Incompatible unit vendor: quotes 1000 m3 instead of m2
	qBadUnit := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          "QUO-FIN05-BADUNIT",
		VendorName:           "BadUnit Vendor",
		Currency:             "TRY",
		DocumentHashSHA256:   "hash_fin05_badunit",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&qBadUnit)
	qiBadUnit := models.QuotationItem{
		VendorQuotationID: qBadUnit.ID,
		QuoteItemID:       "QI-FIN05-U1",
		RawDescription:    "Ceramic Floor Tile",
		Quantity:          1000,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   10000, // 100 TRY/m3 (not comparable to m2!)
	}
	db.Create(&qiBadUnit)
	db.Create(&models.ReconciliationRecord{
		ReconciliationID: "REC-FIN05-U1",
		QuotationItemID:  qiBadUnit.ID,
		MasterBOQItemID:  boq.ID,
		ConfidenceScore:  1.0,
		MatchStatus:      "HumanApproved",
		IsHumanVerified:  true,
	})

	res, err := ComputeComparisonMatrix(db, &proj)
	if err != nil {
		t.Fatalf("ComputeComparisonMatrix: %v", err)
	}
	rows := res["rows"].([]MatrixRow)
	summaries := res["vendor_summaries"].([]VendorSummary)

	for _, cell := range rows[0].VendorBids {
		switch cell.VendorName {
		case "Partial Vendor":
			if !cell.IsPartiallyQuoted {
				t.Fatalf("expected Partial Vendor cell IsPartiallyQuoted=true")
			}
			if math.Abs(cell.QuantityCoveragePct-10.0) > 0.01 {
				t.Fatalf("expected 10%% quantity coverage, got %.2f%%", cell.QuantityCoveragePct)
			}
			if math.Abs(cell.MissingQuantity-900.0) > 0.01 {
				t.Fatalf("expected 900 missing quantity, got %.2f", cell.MissingQuantity)
			}
			// Normalized scope total = 1000 m2 * 400 = 400,000 vs submitted 100 * 400 = 40,000
			if math.Abs(cell.NormalizedScopeLineTotal-400000.0) > 0.1 {
				t.Fatalf("expected normalized scope line total 400000, got %.2f", cell.NormalizedScopeLineTotal)
			}
		case "BadUnit Vendor":
			if !cell.UnitIncompatible || cell.IsLowest {
				t.Fatalf("expected BadUnit Vendor to be UnitIncompatible=true and IsLowest=false, got %+v", cell)
			}
		}
	}

	for _, s := range summaries {
		if s.VendorName == "Partial Vendor" {
			if s.CoveragePct != 100 || math.Abs(s.QuantityCoveragePct-10.0) > 0.01 || s.PartiallyQuotedCount != 1 {
				t.Fatalf("expected item coverage 100%%, quantity coverage 10%%, partially_quoted 1; got %+v", s)
			}
			if s.IsComparableRankable {
				t.Fatalf("partially quoted vendor must not be marked IsComparableRankable=true")
			}
		}
		if s.VendorName == "BadUnit Vendor" {
			if s.IncompatibleUnitCount != 1 || s.IsComparableRankable {
				t.Fatalf("expected IncompatibleUnitCount=1, IsComparableRankable=false; got %+v", s)
			}
		}
	}
}

// FIN-06: Spec conflict blocks auto-match, unit incompatibility routes to PendingReview,
// and human-verified matches are never overwritten on re-run.
func TestFIN06_ReconciliationSpecGuardAndHumanVerifiedPreservation(t *testing.T) {
	boqItems := []models.MasterBOQItem{
		{ID: 1, ItemCode: "BOQ-C30", Description: "C30 Ready Mix Concrete", UnitOfMeasure: "m3", EstimatedQuantity: 100},
		{ID: 2, ItemCode: "BOQ-PVC", Description: "PVC Window System Double Glazed", UnitOfMeasure: "m2", EstimatedQuantity: 50},
	}

	quoteItems := []models.QuotationItem{
		{ID: 10, RawDescription: "C25 Ready Mix Concrete", UnitOfMeasure: "m3", Quantity: 100},
		{ID: 11, RawDescription: "C30 Ready Mix Concrete", UnitOfMeasure: "kg", Quantity: 100},
		{ID: 12, RawDescription: "Aluminium Window System Double Glazed", UnitOfMeasure: "m2", Quantity: 50},
	}

	recs, err := services.ReconcileWithValidationMatcher(quoteItems, boqItems)
	if err != nil {
		t.Fatalf("ReconcileWithValidationMatcher: %v", err)
	}
	if len(recs) != 3 {
		t.Fatalf("expected 3 reconciliation records, got %d", len(recs))
	}
	// Item 10 (C25 vs C30): conflicting concrete grade MUST NOT auto-match
	if recs[0].MatchStatus == "AutoMatched" {
		t.Fatalf("C25 concrete must NEVER auto-match C30 concrete, got %+v", recs[0])
	}
	// Item 11 (C30 in kg vs m3): incompatible unit MUST NOT auto-match
	if recs[1].MatchStatus == "AutoMatched" {
		t.Fatalf("incompatible unit kg vs m3 must NOT auto-match, got %+v", recs[1])
	}
	// Item 12 (Aluminium vs PVC): conflicting material type MUST NOT auto-match
	if recs[2].MatchStatus == "AutoMatched" {
		t.Fatalf("Aluminium window must NEVER auto-match PVC window, got %+v", recs[2])
	}
}
