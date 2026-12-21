package config

import (
	"fmt"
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

// MigrateContractorInventoryIdentity idempotently migrates legacy name-only uniqueness
// to stable identity_key uniqueness (code or name+unit+spec) without deleting existing data.
func MigrateContractorInventoryIdentity(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	noPrep := db.Session(&gorm.Session{PrepareStmt: false})
	if db.Dialector.Name() == "postgres" {
		_ = noPrep.Exec(`DROP INDEX IF EXISTS idx_contractor_inv_norm`).Error
		// TEN-03: drop legacy unique index on (procurement_project_id, document_hash_sha256)
		// so independent contractors uploading identical documents never collide.
		_ = noPrep.Exec(`DROP INDEX IF EXISTS idx_project_doc_hash`).Error
		_ = noPrep.Exec(`CREATE INDEX IF NOT EXISTS idx_project_doc_hash ON vendor_quotations (procurement_project_id, document_hash_sha256)`).Error

		// Single set-based SQL backfill (fast on remote PostgreSQL / Supabase, handles collisions deterministically).
		backfillSQL := `
			WITH numbered AS (
				SELECT id,
					CASE
						WHEN TRIM(COALESCE(item_code, '')) <> '' THEN 'code:' || LOWER(TRIM(item_code))
						ELSE 'name:' || LOWER(TRIM(COALESCE(normalized_name, item_name, ''))) || '|u:' || LOWER(TRIM(COALESCE(unit, '')))
					END AS base_key,
					ROW_NUMBER() OVER (
						PARTITION BY contractor_id,
							CASE
								WHEN TRIM(COALESCE(item_code, '')) <> '' THEN 'code:' || LOWER(TRIM(item_code))
								ELSE 'name:' || LOWER(TRIM(COALESCE(normalized_name, item_name, ''))) || '|u:' || LOWER(TRIM(COALESCE(unit, '')))
							END
						ORDER BY id
					) AS rn
				FROM contractor_inventory_items
				WHERE identity_key = '' OR identity_key IS NULL
			)
			UPDATE contractor_inventory_items c
			SET identity_key = CASE WHEN n.rn = 1 THEN n.base_key ELSE n.base_key || '|id:' || n.id::text END
			FROM numbered n
			WHERE c.id = n.id`
		if err := noPrep.Exec(backfillSQL).Error; err != nil {
			log.Printf("Warning: identity_key backfill failed: %v", err)
			return err
		}
		if err := noPrep.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_contractor_inv_identity ON contractor_inventory_items (contractor_id, identity_key)`).Error; err != nil {
			log.Printf("Warning: could not create idx_contractor_inv_identity: %v", err)
			return err
		}
		return nil
	}

	var legacy []models.ContractorInventoryItem
	if err := db.Where("identity_key = '' OR identity_key IS NULL").Find(&legacy).Error; err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(legacy))
	for _, it := range legacy {
		key := "name:" + strings.TrimSpace(it.NormalizedName) + "|u:" + strings.ToLower(strings.TrimSpace(it.Unit))
		if code := strings.ToLower(strings.TrimSpace(it.ItemCode)); code != "" {
			key = "code:" + code
		}
		scoped := fmt.Sprintf("%d|%s", it.ContractorID, key)
		if _, dup := seen[scoped]; dup {
			key = fmt.Sprintf("%s|id:%d", key, it.ID)
		}
		seen[fmt.Sprintf("%d|%s", it.ContractorID, key)] = struct{}{}
		if err := db.Model(&models.ContractorInventoryItem{}).
			Where("id = ?", it.ID).
			Update("identity_key", key).Error; err != nil {
			_ = db.Model(&models.ContractorInventoryItem{}).
				Where("id = ?", it.ID).
				Update("identity_key", fmt.Sprintf("%s|id:%d", key, it.ID)).Error
		}
	}
	return nil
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
		var alreadyReady bool
		if db.Dialector.Name() == "postgres" {
			_ = db.Session(&gorm.Session{PrepareStmt: false}).Raw(`
				SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema = CURRENT_SCHEMA() AND table_name = 'title_deed_revisions')
				   AND EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname = CURRENT_SCHEMA() AND indexname = 'idx_contractor_inv_identity')
			`).Scan(&alreadyReady).Error
		}
		if !alreadyReady {
			if err := EnsureRemediationSchema(db); err != nil {
				log.Printf("Warning: fast remediation schema check failed: %v", err)
			}
			if err := MigrateContractorInventoryIdentity(db); err != nil {
				log.Printf("Warning: contractor inventory identity migration failed: %v", err)
			}
		}
		DB = db
		log.Println("Database connected (SKIP_STARTUP_MIGRATIONS=true)")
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
		&models.TitleDeedRevision{},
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
	if err := MigrateContractorInventoryIdentity(db); err != nil {
		log.Printf("Warning: contractor inventory identity migration failed: %v", err)
	}
	if err := EnsureRemediationSchema(db); err != nil {
		log.Printf("Warning: remediation schema check failed: %v", err)
	}
	if err := EnsurePerfIndexes(db); err != nil {
		log.Printf("Warning: performance index creation failed: %v", err)
	}

	DB = db
	log.Println("Database connection and migrations completed successfully")
}

// EnsureRemediationSchema applies lightweight, idempotent DDL guards for newly added columns and tables
// on PostgreSQL so servers running with SKIP_STARTUP_MIGRATIONS=true never 500.
// Each statement runs individually without PrepareStmt so it works cleanly with pgx and Supabase poolers.
func EnsureRemediationSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return nil
	}
	noPrep := db.Session(&gorm.Session{PrepareStmt: false})
	stmts := []string{
		`ALTER TABLE IF EXISTS title_deed_records
			ADD COLUMN IF NOT EXISTS extraction_status varchar(30) NOT NULL DEFAULT 'Manual',
			ADD COLUMN IF NOT EXISTS ownership_status varchar(30) NOT NULL DEFAULT 'UNALLOCATED',
			ADD COLUMN IF NOT EXISTS allocated_pct decimal(6,2) NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS unallocated_area_m2 decimal(15,2) NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS is_human_verified boolean NOT NULL DEFAULT false,
			ADD COLUMN IF NOT EXISTS verified_by_user_id bigint,
			ADD COLUMN IF NOT EXISTS verified_at timestamptz,
			ADD COLUMN IF NOT EXISTS source_document_sha256 varchar(64) DEFAULT '',
			ADD COLUMN IF NOT EXISTS unavailable_fields text DEFAULT '',
			ADD COLUMN IF NOT EXISTS validation_warnings text DEFAULT '',
			ADD COLUMN IF NOT EXISTS revision_number integer NOT NULL DEFAULT 1`,
		`ALTER TABLE IF EXISTS shareholder_equities
			ALTER COLUMN masked_national_id TYPE varchar(50)`,
		`CREATE TABLE IF NOT EXISTS title_deed_revisions (
			id bigserial PRIMARY KEY,
			created_at timestamptz,
			procurement_project_id bigint NOT NULL,
			title_deed_record_id bigint NOT NULL,
			revision_number integer NOT NULL,
			change_source varchar(40) NOT NULL,
			actor_user_id bigint NOT NULL,
			source_document_sha256 varchar(64) DEFAULT '',
			extraction_status varchar(30) NOT NULL,
			ownership_status varchar(30) NOT NULL,
			is_human_verified boolean NOT NULL DEFAULT false,
			snapshot_json text NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_title_deed_revisions_project ON title_deed_revisions (procurement_project_id)`,
		`CREATE INDEX IF NOT EXISTS idx_title_deed_revisions_record ON title_deed_revisions (title_deed_record_id)`,
		`ALTER TABLE IF EXISTS vendor_quotations
			ADD COLUMN IF NOT EXISTS stored_file_path text DEFAULT '',
			ADD COLUMN IF NOT EXISTS currency varchar(10) NOT NULL DEFAULT '',
			ADD COLUMN IF NOT EXISTS tax_rate_pct decimal(6,2),
			ADD COLUMN IF NOT EXISTS printed_subtotal_minor bigint,
			ADD COLUMN IF NOT EXISTS calculated_subtotal_minor bigint NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS discount_minor bigint NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS discount_pct decimal(6,2),
			ADD COLUMN IF NOT EXISTS vat_amount_minor bigint,
			ADD COLUMN IF NOT EXISTS printed_grand_total_minor bigint,
			ADD COLUMN IF NOT EXISTS calculated_grand_total_minor bigint NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS financial_discrepancy_minor bigint NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS financial_warning text DEFAULT ''`,
		`ALTER TABLE IF EXISTS quotation_items
			ADD COLUMN IF NOT EXISTS extracted_line_total_minor bigint,
			ADD COLUMN IF NOT EXISTS tax_rate_pct decimal(6,2)`,
		`ALTER TABLE IF EXISTS contractor_inventory_items
			ADD COLUMN IF NOT EXISTS identity_key varchar(320) NOT NULL DEFAULT ''`,
	}
	var firstErr error
	for _, stmt := range stmts {
		if err := noPrep.Exec(stmt).Error; err != nil {
			log.Printf("Warning: EnsureRemediationSchema statement failed: %v", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}
