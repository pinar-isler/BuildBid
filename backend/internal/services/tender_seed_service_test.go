package services

import (
	"testing"

	"buildbid/backend/internal/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSeedSampleTenders_Idempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	SeedSampleTenders(db)
	SeedSampleTenders(db)

	var count int64
	if err := db.Model(&models.ProcurementProject{}).Count(&count).Error; err != nil {
		t.Fatalf("count projects: %v", err)
	}
	if int(count) != len(defaultSampleTenders) {
		t.Fatalf("project count = %d, want %d", count, len(defaultSampleTenders))
	}
}
