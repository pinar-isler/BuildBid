package config

import (
	"log"
	"os"
	"time"

	"buildbid/backend/internal/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func ConnectDatabase() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL environment variable is not set")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Info),
	})
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("Failed to obtain underlying SQL DB instance: %v", err)
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.TitleDeedRecord{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.ShareholderEquity{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
	); err != nil {
		log.Fatalf("Failed to migrate database schema: %v", err)
	}

	DB = db
	log.Println("Database connection and migrations completed successfully")
}
