package handlers

import (
	"testing"

	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func TestComputeComparisonMatrix_VATCoverageAndPendingReview(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{Email: "m_owner@example.com", PasswordHash: "x", Role: models.RoleLandowner, FullName: "Owner", IsActive: true}
	db.Create(&owner)

	proj := models.ProcurementProject{
		OwnerID:   &owner.ID,
		ProjectID: "MAT-1",
		Title:     "Matrix Test",
		Currency:  "TRY",
		Status:    models.ProjectStatusOpen,
	}
	db.Create(&proj)

	boq1 := models.MasterBOQItem{ProcurementProjectID: proj.ID, ItemCode: "B-1", Description: "Concrete", UnitOfMeasure: "m3", EstimatedQuantity: 10, EstimatedUnitPrice: 100}
	boq2 := models.MasterBOQItem{ProcurementProjectID: proj.ID, ItemCode: "B-2", Description: "Steel", UnitOfMeasure: "ton", EstimatedQuantity: 2, EstimatedUnitPrice: 500}
	db.Create(&boq1)
	db.Create(&boq2)

	qA := models.VendorQuotation{ProcurementProjectID: proj.ID, QuotationID: "QA", VendorName: "Vendor Incl", DocumentHashSHA256: "h1", ExtractionStatus: "Completed"}
	qB := models.VendorQuotation{ProcurementProjectID: proj.ID, QuotationID: "QB", VendorName: "Vendor Excl", DocumentHashSHA256: "h2", ExtractionStatus: "Completed"}
	db.Create(&qA)
	db.Create(&qB)

	// Vendor A: 1 matched (VAT included), 1 pending review -> 50% coverage, pending_item_count = 1, omitted = 0.
	qa1 := models.QuotationItem{VendorQuotationID: qA.ID, QuoteItemID: "QA-1", RawDescription: "Concrete", Quantity: 10, UnitOfMeasure: "m3", QuotedUnitPrice: 12000, IsTaxIncluded: true}
	qa2 := models.QuotationItem{VendorQuotationID: qA.ID, QuoteItemID: "QA-2", RawDescription: "Steel", Quantity: 2, UnitOfMeasure: "ton", QuotedUnitPrice: 50000, IsTaxIncluded: true}
	db.Create(&qa1)
	db.Create(&qa2)
	db.Create(&models.ReconciliationRecord{ReconciliationID: "R1", QuotationItemID: qa1.ID, MasterBOQItemID: boq1.ID, MatchStatus: "AutoMatched", ConfidenceScore: 0.95})
	db.Create(&models.ReconciliationRecord{ReconciliationID: "R2", QuotationItemID: qa2.ID, MasterBOQItemID: boq2.ID, MatchStatus: "PendingReview", ConfidenceScore: 0.6})

	// Vendor B: 2 matched (VAT excluded) -> 100% coverage, tax_mode = excluded.
	qb1 := models.QuotationItem{VendorQuotationID: qB.ID, QuoteItemID: "QB-1", RawDescription: "Concrete", Quantity: 10, UnitOfMeasure: "m3", QuotedUnitPrice: 10000, IsTaxIncluded: false}
	qb2 := models.QuotationItem{VendorQuotationID: qB.ID, QuoteItemID: "QB-2", RawDescription: "Steel", Quantity: 2, UnitOfMeasure: "ton", QuotedUnitPrice: 45000, IsTaxIncluded: false}
	db.Create(&qb1)
	db.Create(&qb2)
	db.Create(&models.ReconciliationRecord{ReconciliationID: "R3", QuotationItemID: qb1.ID, MasterBOQItemID: boq1.ID, MatchStatus: "HumanApproved", ConfidenceScore: 0.99, IsHumanVerified: true})
	db.Create(&models.ReconciliationRecord{ReconciliationID: "R4", QuotationItemID: qb2.ID, MasterBOQItemID: boq2.ID, MatchStatus: "HumanApproved", ConfidenceScore: 0.99, IsHumanVerified: true})

	res, err := ComputeComparisonMatrix(db, &proj)
	if err != nil {
		t.Fatalf("ComputeComparisonMatrix: %v", err)
	}
	if hasMixed, _ := res["has_mixed_tax"].(bool); !hasMixed {
		t.Fatalf("expected has_mixed_tax=true when one vendor includes VAT and another excludes it")
	}

	summaries := res["vendor_summaries"].([]VendorSummary)
	var sumA, sumB VendorSummary
	for _, s := range summaries {
		if s.QuotationID == qA.ID {
			sumA = s
		}
		if s.QuotationID == qB.ID {
			sumB = s
		}
	}
	if sumA.CoveragePct != 50 || sumA.PendingItemCount != 1 || sumA.OmittedItemCount != 0 || sumA.TaxMode != "included" {
		t.Fatalf("unexpected summary A: %+v", sumA)
	}
	if sumB.CoveragePct != 100 || sumB.TaxMode != "excluded" {
		t.Fatalf("unexpected summary B: %+v", sumB)
	}

	rows := res["rows"].([]MatrixRow)
	var foundPending bool
	for _, r := range rows {
		if r.MasterBOQItemID == boq2.ID {
			for _, cell := range r.VendorBids {
				if cell.QuotationID == qA.ID {
					if !cell.IsPending || cell.IsOmitted || cell.Status != "pending" {
						t.Fatalf("expected boq2 for vendor A to be pending, got %+v", cell)
					}
					foundPending = true
				}
			}
		}
	}
	if !foundPending {
		t.Fatalf("did not find pending cell for vendor A on boq2")
	}
	_ = fiber.Map(res)
}
