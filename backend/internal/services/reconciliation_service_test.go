package services

import (
	"testing"

	"buildbid/backend/internal/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupReconciliationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite test db: %v", err)
	}
	if err := db.AutoMigrate(&models.MasterBOQItem{}, &models.QuotationItem{}, &models.ReconciliationRecord{}); err != nil {
		t.Fatalf("failed to migrate test models: %v", err)
	}
	return db
}

func TestCalculatePriceVariance(t *testing.T) {
	v := CalculatePriceVariance(2650.0, 2500.0)
	if v.UnitVariance != 150.0 {
		t.Fatalf("expected unit variance 150.00, got %.2f", v.UnitVariance)
	}
	if v.VariancePercent != 6.0 {
		t.Fatalf("expected variance percent 6.00%%, got %.2f%%", v.VariancePercent)
	}
}

func TestReconcileWithValidationMatcher(t *testing.T) {
	boq := []models.MasterBOQItem{
		{
			ID:                 1,
			ItemCode:           "BOQ-001",
			Description:        "C30 Ready Mix Concrete Foundation Pour",
			UnitOfMeasure:      "m3",
			EstimatedUnitPrice: 250000,
		},
		{
			ID:                 2,
			ItemCode:           "BOQ-002",
			Description:        "Ribbed Rebar Steel",
			UnitOfMeasure:      "ton",
			EstimatedUnitPrice: 2800000,
		},
	}

	qItems := []models.QuotationItem{
		{
			ID:              101,
			QuoteItemID:     "Q-101",
			RawDescription:  "C30 Ready Mix Concrete Foundation Pour",
			UnitOfMeasure:   "m3",
			QuotedUnitPrice: 250000,
		},
	}

	records, err := ReconcileWithValidationMatcher(qItems, boq)
	if err != nil {
		t.Fatalf("reconcile failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 reconciliation record, got %d", len(records))
	}
	if records[0].MasterBOQItemID != 1 {
		t.Fatalf("expected matched BOQ ID 1, got %d", records[0].MasterBOQItemID)
	}
}
