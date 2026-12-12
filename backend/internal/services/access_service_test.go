package services

import (
	"database/sql"
	"errors"
	"net/http"
	"reflect"
	"testing"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

// stubDialector lets GORM run query callbacks against an in-memory hook without CGO/SQLite.
type stubDialector struct {
	onQuery func(db *gorm.DB)
}

func (d stubDialector) Name() string { return "stub" }
func (d stubDialector) Initialize(db *gorm.DB) error {
	callbacks.RegisterDefaultCallbacks(db, &callbacks.Config{})
	_ = db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		if d.onQuery != nil {
			d.onQuery(tx)
		}
	})
	return nil
}
func (d stubDialector) Migrator(db *gorm.DB) gorm.Migrator { return nil }
func (d stubDialector) DataTypeOf(*schema.Field) string    { return "text" }
func (d stubDialector) DefaultValueOf(*schema.Field) clause.Expression {
	return clause.Expr{SQL: "NULL"}
}
func (d stubDialector) BindVarTo(writer clause.Writer, stmt *gorm.Statement, v interface{}) {
	writer.WriteByte('?')
}
func (d stubDialector) QuoteTo(writer clause.Writer, str string) {
	writer.WriteByte('"')
	writer.WriteString(str)
	writer.WriteByte('"')
}
func (d stubDialector) Explain(sql string, vars ...interface{}) string { return sql }

func newMockDB(t *testing.T, project *models.ProcurementProject, participantCount int64) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(stubDialector{
		onQuery: func(tx *gorm.DB) {
			if tx.Statement == nil || tx.Statement.Schema == nil {
				return
			}
			switch tx.Statement.Schema.Table {
			case "procurement_projects":
				if project == nil {
					tx.AddError(gorm.ErrRecordNotFound)
					return
				}
				dest := reflect.ValueOf(tx.Statement.Dest)
				if dest.Kind() == reflect.Ptr && dest.Elem().CanSet() {
					dest.Elem().Set(reflect.ValueOf(*project))
					tx.RowsAffected = 1
				}
			case "project_participants":
				if cntPtr, ok := tx.Statement.Dest.(*int64); ok {
					*cntPtr = participantCount
					tx.RowsAffected = 1
				}
			}
		},
	}, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open mock gorm db: %v", err)
	}
	var _ *sql.DB
	return db
}

func assertAppErrorStatus(t *testing.T, err error, wantStatus int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with status %d, got nil", wantStatus)
	}
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *apperrors.AppError, got %T (%v)", err, err)
	}
	if appErr.Status != wantStatus {
		t.Fatalf("expected status %d, got %d (code=%s msg=%s)", wantStatus, appErr.Status, appErr.Code, appErr.Message)
	}
}

func TestLoadProjectForUser_RBACMatrix(t *testing.T) {
	ownerID := uint(10)
	otherOwnerID := uint(99)
	contractorID := uint(20)
	project := &models.ProcurementProject{
		ID:      1,
		OwnerID: &ownerID,
		Title:   "Tower A Procurement",
	}

	t.Run("missing project returns 404", func(t *testing.T) {
		db := newMockDB(t, nil, 0)
		_, err := LoadProjectForUser(db, ownerID, models.RoleLandowner, 404, AccessOwnerOrAdmin)
		assertAppErrorStatus(t, err, http.StatusNotFound)
	})

	t.Run("admin bypasses owner and participant checks", func(t *testing.T) {
		db := newMockDB(t, project, 0)
		got, err := LoadProjectForUser(db, otherOwnerID, models.RoleAdmin, project.ID, AccessOwnerOrAdmin)
		if err != nil || got == nil || got.ID != project.ID {
			t.Fatalf("expected admin access, got project=%v err=%v", got, err)
		}
	})

	t.Run("landowner owner allowed on AccessOwnerOrAdmin", func(t *testing.T) {
		db := newMockDB(t, project, 0)
		got, err := LoadProjectForUser(db, ownerID, models.RoleLandowner, project.ID, AccessOwnerOrAdmin)
		if err != nil || got == nil || got.ID != project.ID {
			t.Fatalf("expected owner access, got project=%v err=%v", got, err)
		}
	})

	t.Run("non-owner landowner rejected with 403", func(t *testing.T) {
		db := newMockDB(t, project, 0)
		_, err := LoadProjectForUser(db, otherOwnerID, models.RoleLandowner, project.ID, AccessParticipantOrOwner)
		assertAppErrorStatus(t, err, http.StatusForbidden)
	})

	t.Run("contractor rejected on AccessOwnerOrAdmin even if participant", func(t *testing.T) {
		db := newMockDB(t, project, 1)
		_, err := LoadProjectForUser(db, contractorID, models.RoleContractor, project.ID, AccessOwnerOrAdmin)
		assertAppErrorStatus(t, err, http.StatusForbidden)
	})

	t.Run("registered contractor allowed on AccessParticipantOrOwner", func(t *testing.T) {
		db := newMockDB(t, project, 1)
		got, err := LoadProjectForUser(db, contractorID, models.RoleContractor, project.ID, AccessParticipantOrOwner)
		if err != nil || got == nil || got.ID != project.ID {
			t.Fatalf("expected participant contractor access, got project=%v err=%v", got, err)
		}
	})

	t.Run("unregistered contractor rejected on AccessParticipantOrOwner", func(t *testing.T) {
		db := newMockDB(t, project, 0)
		_, err := LoadProjectForUser(db, contractorID, models.RoleContractor, project.ID, AccessParticipantOrOwner)
		assertAppErrorStatus(t, err, http.StatusForbidden)
	})
}
