package services

import (
	"math"
	"testing"

	"buildbid/backend/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupReconciliationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite test db açılamadı: %v", err)
	}
	if err := db.AutoMigrate(&models.MasterBOQItem{}, &models.QuotationItem{}, &models.ReconciliationRecord{}); err != nil {
		t.Fatalf("migrate hatası: %v", err)
	}
	return db
}

func TestCalculatePriceVarianceAndHybridMatch(t *testing.T) {
	v := CalculatePriceVariance(120.0, 100.0)
	if math.Abs(v.UnitVariance-20.0) > 0.001 {
		t.Fatalf("beklenen UnitVariance 20.0, gelen: %f", v.UnitVariance)
	}
	if math.Abs(v.VariancePercent-20.0) > 0.001 {
		t.Fatalf("beklenen VariancePercent 20.0, gelen: %f", v.VariancePercent)
	}

	boq := []models.MasterBOQItem{
		{
			ID:                 1,
			Description:        "C30 Hazır Beton Temel Dökümü",
			UnitOfMeasure:      "m3",
			EstimatedUnitPrice: 2500.0,
		},
		{
			ID:                 2,
			Description:        "Nervürlü İnşaat Demiri",
			UnitOfMeasure:      "ton",
			EstimatedUnitPrice: 28000.0,
		},
	}

	qItem := models.QuotationItem{
		Model:           gorm.Model{ID: 10},
		RawDescription:  "C30 Hazır Beton Temel",
		UnitOfMeasure:   "m3",
		QuotedUnitPrice: 2650.0,
	}

	best, score, err := FindBestBOQMatch(qItem, boq)
	if err != nil {
		t.Fatalf("eşleştirme hatası: %v", err)
	}
	if best.ID != 1 {
		t.Fatalf("beklenen BOQ ID 1, gelen: %d", best.ID)
	}
	if score < 85.0 {
		t.Fatalf("beklenen yüksek skor (>=85), gelen: %.2f", score)
	}
}

func TestReconcileQuotationItemsACID(t *testing.T) {
	db := setupReconciliationTestDB(t)

	boq := models.MasterBOQItem{
		ID:                 1,
		Description:        "C30 Hazır Beton Temel Dökümü",
		UnitOfMeasure:      "m3",
		EstimatedUnitPrice: 2500.0,
	}
	if err := db.Create(&boq).Error; err != nil {
		t.Fatalf("boq kaydı oluşturulamadı: %v", err)
	}

	qItem := models.QuotationItem{
		Model:           gorm.Model{ID: 101},
		RawDescription:  "C30 Hazır Beton Temel Dökümü",
		UnitOfMeasure:   "m3",
		QuotedUnitPrice: 2500.0,
	}
	if err := db.Create(&qItem).Error; err != nil {
		t.Fatalf("quotation item oluşturulamadı: %v", err)
	}

	results, err := ReconcileQuotationItems(db, []models.QuotationItem{qItem}, []models.MasterBOQItem{boq})
	if err != nil {
		t.Fatalf("reconcile hatası: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("beklenen 1 sonuç, gelen: %d", len(results))
	}
	if results[0].Record.MatchStatus != "AutoMatched" || !results[0].Record.IsHumanVerified {
		t.Fatalf("beklenen AutoMatched ve verified=true, gelen: status=%s verified=%v",
			results[0].Record.MatchStatus, results[0].Record.IsHumanVerified)
	}
}
