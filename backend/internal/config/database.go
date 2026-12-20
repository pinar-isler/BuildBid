package config

import (
	"log"
	"os"
	"strings"
	"time"

	"buildbid/backend/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

// NormalizeProjectStatuses normalizes legacy project status rows to canonical uppercase constants.
func NormalizeProjectStatuses(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	if err := db.Exec(`
		UPDATE procurement_projects
		SET status = UPPER(TRIM(status))
		WHERE status IS NOT NULL AND status <> UPPER(TRIM(status))
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		UPDATE procurement_projects
		SET status = ?
		WHERE status IS NULL OR TRIM(status) = '' OR UPPER(TRIM(status)) NOT IN (?, ?, ?, ?, ?, ?)
	`,
		models.ProjectStatusDraft,
		models.ProjectStatusDraft,
		models.ProjectStatusOpen,
		models.ProjectStatusNeedsVerification,
		models.ProjectStatusReady,
		models.ProjectStatusClosed,
		models.ProjectStatusAwarded,
	).Error
}

// MigrateDraftTendersWithQuotations idempotently promotes DRAFT tenders that already have
// submitted quotations to OPEN so existing workflows remain accessible.
func MigrateDraftTendersWithQuotations(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	return db.Exec(`
		UPDATE procurement_projects
		SET status = ?,
		    published_at = COALESCE(published_at, CURRENT_TIMESTAMP)
		WHERE status = ?
		  AND EXISTS (
		    SELECT 1 FROM vendor_quotations vq
		    WHERE vq.procurement_project_id = procurement_projects.id
		      AND vq.deleted_at IS NULL
		  )
	`, models.ProjectStatusOpen, models.ProjectStatusDraft).Error
}

// EnsurePerfIndexes creates composite indexes idempotently for hot filter and sort paths.
func EnsurePerfIndexes(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	stmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_notifications_user_read_created ON notifications (user_id, read_at, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_chat_messages_thread_id ON chat_messages (procurement_project_id, contractor_id, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_vendor_quotations_proj_del ON vendor_quotations (procurement_project_id, deleted_at)`,
		`CREATE INDEX IF NOT EXISTS idx_reconciliation_status_item ON reconciliation_records (match_status, quotation_item_id)`,
		`CREATE INDEX IF NOT EXISTS idx_procurement_projects_owner_del ON procurement_projects (owner_id, deleted_at)`,
		`CREATE INDEX IF NOT EXISTS idx_procurement_projects_status_deadline ON procurement_projects (status, submission_deadline)`,
		`CREATE INDEX IF NOT EXISTS idx_activity_logs_proj_created ON activity_logs (project_id, created_at DESC)`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			return err
		}
	}
	return nil
}

func ConnectDatabase() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL environment variable is not set")
	}

	gormLogLevel := logger.Warn
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "development") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("DB_LOG_LEVEL")), "info") {
		gormLogLevel = logger.Info
	}

	gormLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             50 * time.Millisecond,
			LogLevel:                  gormLogLevel,
			IgnoreRecordNotFoundError: true,
			Colorful:                  false,
		},
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger:      gormLogger,
		PrepareStmt: true,
	})
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	RegisterPerfCallbacks(db)

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("Failed to obtain underlying SQL DB instance: %v", err)
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(10 * time.Minute)

	skipMigrations := strings.EqualFold(strings.TrimSpace(os.Getenv("SKIP_STARTUP_MIGRATIONS")), "true")
	if skipMigrations {
		DB = db
		log.Println("Database connected (SKIP_STARTUP_MIGRATIONS=true; skipped AutoMigrate and index checks)")
		return
	}

	hadEmailVerifiedCol := db.Migrator().HasColumn(&models.User{}, "email_verified_at")

	if err := db.AutoMigrate(
		&models.User{},
		&models.UserCompany{},
		&models.EmailVerificationCode{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.TitleDeedRecord{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.ShareholderEquity{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
		&models.ChatMessage{},
		&models.ChatAttachment{},
		&models.TenderAnnouncement{},
		&models.ChatQuickReply{},
		&models.ChatReport{},
		&models.NotificationPreference{},
		&models.ActivityLog{},
		&models.ContractorInventoryItem{},
		&models.TenderWatch{},
		&models.BidDraft{},
		&models.ChatReadState{},
		&models.ProjectEvent{},
	); err != nil {
		log.Fatalf("Failed to migrate database schema: %v", err)
	}

	if !hadEmailVerifiedCol {
		// Mark pre-existing accounts as verified once when the column is introduced.
		if err := db.Exec(`UPDATE users SET email_verified_at = created_at WHERE email_verified_at IS NULL`).Error; err != nil {
			log.Printf("Warning: email_verified_at backfill failed: %v", err)
		}
	}

	if db.Dialector.Name() == "postgres" {
		if err := db.Exec(`
			DO $$
			BEGIN
				IF EXISTS (
					SELECT 1 FROM information_schema.columns
					WHERE table_name = 'notifications' AND column_name = 'message'
				) THEN
					UPDATE notifications SET body = COALESCE(NULLIF(body, ''), message, '') WHERE body = '' OR body IS NULL;
					ALTER TABLE notifications ALTER COLUMN message DROP NOT NULL;
				END IF;
			END $$;
		`).Error; err != nil {
			log.Printf("Warning: legacy notifications column migration failed: %v", err)
		}
	}

	if err := NormalizeProjectStatuses(db); err != nil {
		log.Printf("Warning: project status normalization failed: %v", err)
	}
	if err := MigrateDraftTendersWithQuotations(db); err != nil {
		log.Printf("Warning: draft tender migration failed: %v", err)
	}
	if err := EnsurePerfIndexes(db); err != nil {
		log.Printf("Warning: performance index creation failed: %v", err)
	}

	DB = db
	log.Println("Database connection and migrations completed successfully")
}
