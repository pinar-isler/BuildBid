package handlers

import (
	"testing"

	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestUniqueQuotationCode_AvoidsCollisionWithSoftDeletedRows(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.ProcurementProject{}, &models.VendorQuotation{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	proj := models.ProcurementProject{ProjectID: "REUP-1", Title: "Reupload Test", Currency: "TRY", Status: models.ProjectStatusOpen}
	if err := db.Create(&proj).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}

	base := "QUO-P1-deadbeef"
	first := uniqueQuotationCode(db, base)
	if first != base {
		t.Fatalf("expected first code %q, got %q", base, first)
	}

	q1 := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          first,
		VendorName:           "Vendor A",
		DocumentHashSHA256:   "deadbeef00000000000000000000000000000000000000000000000000000000",
	}
	if err := db.Create(&q1).Error; err != nil {
		t.Fatalf("create q1: %v", err)
	}

	// Soft-delete q1 (simulating user clicking Remove and then re-uploading the exact same file)
	if err := db.Delete(&q1).Error; err != nil {
		t.Fatalf("soft-delete q1: %v", err)
	}

	second := uniqueQuotationCode(db, base)
	if second == base {
		t.Fatalf("expected unique suffix when soft-deleted row already holds %q", base)
	}

	q2 := models.VendorQuotation{
		ProcurementProjectID: proj.ID,
		QuotationID:          second,
		VendorName:           "Vendor A",
		DocumentHashSHA256:   q1.DocumentHashSHA256,
	}
	if err := db.Create(&q2).Error; err != nil {
		t.Fatalf("re-uploading same file after soft-delete must succeed, got: %v", err)
	}
}
