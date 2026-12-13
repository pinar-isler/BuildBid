package handlers

import (
	"testing"

	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAutoReconcileOwnerQuotationInTx_OwnerOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.ProcurementProject{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ownerID := uint(10)
	contractorID := uint(20)

	project := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-AUTO-01",
		Title:      "Auto Reconcile Test Tender",
		ClientName: "Client A",
		Currency:   "TRY",
		Status:     "Open",
	}
	if err := db.Create(&project).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}

	boq := models.MasterBOQItem{
		ProcurementProjectID: project.ID,
		ItemCode:             "CONC-01",
		Description:          "C30/37 Hazir Beton",
		UnitOfMeasure:        "m3",
		EstimatedQuantity:    100,
		EstimatedUnitPrice:   2500,
	}
	if err := db.Create(&boq).Error; err != nil {
		t.Fatalf("create boq: %v", err)
	}

	// 1. Contractor upload: must NOT auto-reconcile.
	contractorQuote := models.VendorQuotation{
		ProcurementProjectID: project.ID,
		SubmittedByUserID:    &contractorID,
		QuotationID:          "QUO-CONTRACTOR-1",
		VendorName:           "Contractor Co",
		DocumentHashSHA256:   "hash-contractor-1",
		ExtractionStatus:     "Completed",
	}
	if err := db.Create(&contractorQuote).Error; err != nil {
		t.Fatalf("create contractor quote: %v", err)
	}
	contractorItem := models.QuotationItem{
		VendorQuotationID: contractorQuote.ID,
		QuoteItemID:       "QI-C-1",
		RawDescription:    "C30/37 Hazir Beton",
		Quantity:          100,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   240000,
	}
	if err := db.Create(&contractorItem).Error; err != nil {
		t.Fatalf("create contractor item: %v", err)
	}
	contractorQuote.QuotationItems = []models.QuotationItem{contractorItem}

	count, err := autoReconcileOwnerQuotationInTx(db, &project, &contractorQuote, contractorID, models.RoleContractor)
	if err != nil {
		t.Fatalf("contractor autoReconcile returned error: %v", err)
	}
	if count != 0 {
		t.Fatalf("contractor autoReconcile count = %d, want 0", count)
	}

	var recCount int64
	db.Model(&models.ReconciliationRecord{}).Count(&recCount)
	if recCount != 0 {
		t.Fatalf("expected 0 reconciliation records for contractor, got %d", recCount)
	}

	// 2. Owner upload: must auto-reconcile automatically.
	ownerQuote := models.VendorQuotation{
		ProcurementProjectID: project.ID,
		SubmittedByUserID:    &ownerID,
		QuotationID:          "QUO-OWNER-1",
		VendorName:           "Owner Entered Vendor",
		DocumentHashSHA256:   "hash-owner-1",
		ExtractionStatus:     "Completed",
	}
	if err := db.Create(&ownerQuote).Error; err != nil {
		t.Fatalf("create owner quote: %v", err)
	}
	ownerItem := models.QuotationItem{
		VendorQuotationID: ownerQuote.ID,
		QuoteItemID:       "QI-O-1",
		RawDescription:    "C30/37 Hazir Beton",
		Quantity:          100,
		UnitOfMeasure:     "m3",
		QuotedUnitPrice:   245000,
	}
	if err := db.Create(&ownerItem).Error; err != nil {
		t.Fatalf("create owner item: %v", err)
	}
	ownerQuote.QuotationItems = []models.QuotationItem{ownerItem}

	count, err = autoReconcileOwnerQuotationInTx(db, &project, &ownerQuote, ownerID, models.RoleLandowner)
	if err != nil {
		t.Fatalf("owner autoReconcile returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("owner autoReconcile count = %d, want 1", count)
	}

	db.Model(&models.ReconciliationRecord{}).Count(&recCount)
	if recCount != 1 {
		t.Fatalf("expected 1 reconciliation record for owner, got %d", recCount)
	}
	if ownerQuote.QuotationItems[0].ReconciliationRecord == nil {
		t.Fatalf("expected ReconciliationRecord to be attached to ownerQuote item")
	}
}
