package handlers

import (
	"fmt"
	"testing"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openBenchDB(b *testing.B, name string) *gorm.DB {
	b.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", name, time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		b.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.ContractorInventoryItem{},
	); err != nil {
		b.Fatalf("migrate: %v", err)
	}
	config.DB = db
	return db
}

// QA-05: Inventory validation scale benchmark (500 inventory items x 25 quotation lines).
func BenchmarkQA05_InventoryValidation_500Items_25Lines(b *testing.B) {
	inv := make([]models.ContractorInventoryItem, 500)
	for i := 0; i < 500; i++ {
		inv[i] = models.ContractorInventoryItem{
			ID:            uint(i + 1),
			ContractorID:  1,
			ItemCode:      fmt.Sprintf("MAT-%04d", i+1),
			ItemName:      fmt.Sprintf("Construction Material C30 Grade %d", i+1),
			Unit:          "m3",
			StockQuantity: 1000,
			UnitPrice:     125000,
		}
	}
	lines := make([]services.InventoryCheckInput, 25)
	for i := 0; i < 25; i++ {
		lines[i] = services.InventoryCheckInput{
			RawDescription: fmt.Sprintf("Construction Material C30 Grade %d", (i*17)%500+1),
			Unit:           "m3",
			Quantity:       120,
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := services.EvaluateInventoryForLines(lines, inv)
		if res.TotalItems != 25 {
			b.Fatalf("unexpected total items: %d", res.TotalItems)
		}
	}
}

// QA-05: Batch insert benchmark for 1,000 inventory records.
func BenchmarkQA05_InventoryBatchInsert_1000Items(b *testing.B) {
	db := openBenchDB(b, "bench_inv_1000")
	rows := make([]models.ContractorInventoryItem, 1000)
	for i := 0; i < 1000; i++ {
		name := fmt.Sprintf("Material Item %04d", i)
		rows[i] = models.ContractorInventoryItem{
			ContractorID:  1,
			ItemCode:      fmt.Sprintf("SKU-%04d", i),
			ItemName:      name,
			IdentityKey:   services.BuildInventoryIdentityKey(fmt.Sprintf("SKU-%04d", i), name, "", "m3"),
			Unit:          "m3",
			StockQuantity: float64(i + 10),
			UnitPrice:     50000,
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		db.Exec("DELETE FROM contractor_inventory_items")
		for idx := range rows {
			rows[idx].ID = 0
		}
		b.StartTimer()
		if err := db.CreateInBatches(&rows, 200).Error; err != nil {
			b.Fatalf("batch insert: %v", err)
		}
	}
}

// QA-05: Comparison matrix computation benchmark (50 BOQ items x 10 vendors = 500 matched lines).
func BenchmarkQA05_ComparisonMatrix_50BOQ_10Vendors(b *testing.B) {
	db := openBenchDB(b, "bench_matrix_50x10")
	owner := models.User{Email: "bench@test.local", PasswordHash: "x", FullName: "Bench", Role: models.RoleLandowner, IsActive: true}
	db.Create(&owner)
	proj := models.ProcurementProject{OwnerID: &owner.ID, ProjectID: "TND-BENCH", Title: "Bench", Currency: "TRY", Status: models.ProjectStatusOpen}
	db.Create(&proj)

	boq := make([]models.MasterBOQItem, 50)
	for i := 0; i < 50; i++ {
		boq[i] = models.MasterBOQItem{
			ProcurementProjectID: proj.ID,
			ItemCode:             fmt.Sprintf("BOQ-%03d", i+1),
			Description:          fmt.Sprintf("C30 Structural Element %d", i+1),
			UnitOfMeasure:        "m3",
			EstimatedQuantity:    100,
			EstimatedUnitPrice:   100000,
		}
	}
	db.CreateInBatches(&boq, 50)

	rate20 := 20.0
	for v := 0; v < 10; v++ {
		q := models.VendorQuotation{
			ProcurementProjectID: proj.ID,
			QuotationID:          fmt.Sprintf("QUO-BENCH-%d", v+1),
			VendorName:           fmt.Sprintf("Vendor %d", v+1),
			Currency:             "TRY",
			TaxRatePct:           &rate20,
			DocumentHashSHA256:   fmt.Sprintf("hash_bench_%d", v+1),
			SubmissionDate:       time.Now().UTC(),
			ExtractionStatus:     "Completed",
		}
		db.Create(&q)
		qItems := make([]models.QuotationItem, 50)
		for i := 0; i < 50; i++ {
			qItems[i] = models.QuotationItem{
				VendorQuotationID: q.ID,
				QuoteItemID:       fmt.Sprintf("QI-%d-%d", q.ID, i+1),
				RawDescription:    boq[i].Description,
				Quantity:          100,
				UnitOfMeasure:     "m3",
				QuotedUnitPrice:   int64(90000 + v*2500 + i*100),
				IsTaxIncluded:     v%2 == 0,
				TaxRatePct:        &rate20,
			}
		}
		db.CreateInBatches(&qItems, 50)
		recs := make([]models.ReconciliationRecord, 50)
		for i := 0; i < 50; i++ {
			recs[i] = models.ReconciliationRecord{
				ReconciliationID: fmt.Sprintf("REC-%d-%d", q.ID, i+1),
				QuotationItemID:  qItems[i].ID,
				MasterBOQItemID:  boq[i].ID,
				ConfidenceScore:  1.0,
				MatchStatus:      "HumanApproved",
				IsHumanVerified:  true,
			}
		}
		db.CreateInBatches(&recs, 50)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ComputeComparisonMatrix(db, &proj); err != nil {
			b.Fatalf("ComputeComparisonMatrix: %v", err)
		}
	}
}
