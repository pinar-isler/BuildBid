package services

import (
	"testing"
	"time"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{models.ProjectStatusDraft, models.ProjectStatusOpen, true},
		{models.ProjectStatusDraft, models.ProjectStatusClosed, false},
		{models.ProjectStatusDraft, models.ProjectStatusAwarded, false},
		{models.ProjectStatusOpen, models.ProjectStatusClosed, true},
		{models.ProjectStatusOpen, models.ProjectStatusDraft, false},
		{models.ProjectStatusOpen, models.ProjectStatusAwarded, false},
		{models.ProjectStatusClosed, models.ProjectStatusOpen, true},
		{models.ProjectStatusClosed, models.ProjectStatusAwarded, true},
		{models.ProjectStatusClosed, models.ProjectStatusDraft, false},
		{models.ProjectStatusAwarded, models.ProjectStatusOpen, false},
		{models.ProjectStatusAwarded, models.ProjectStatusClosed, false},
		{models.ProjectStatusAwarded, models.ProjectStatusDraft, false},
		{"unknown", models.ProjectStatusOpen, false},
	}

	for _, tc := range cases {
		if got := CanTransition(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransition(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestDisplayProjectStatus(t *testing.T) {
	if got := DisplayProjectStatus(models.ProjectStatusNeedsVerification); got != models.ProjectStatusOpen {
		t.Fatalf("expected OPEN for NEEDS_VERIFICATION, got %s", got)
	}
	if got := DisplayProjectStatus(models.ProjectStatusReady); got != models.ProjectStatusOpen {
		t.Fatalf("expected OPEN for READY, got %s", got)
	}
	if got := DisplayProjectStatus(models.ProjectStatusClosed); got != models.ProjectStatusClosed {
		t.Fatalf("expected CLOSED, got %s", got)
	}
}

func TestTenderAcceptsSubmissions(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	future := now.Add(2 * time.Hour)
	past := now.Add(-1 * time.Minute)

	cases := []struct {
		name     string
		project  *models.ProcurementProject
		wantOK   bool
		wantCode string
	}{
		{
			name:     "nil project",
			project:  nil,
			wantOK:   false,
			wantCode: apperrors.CodeTenderNotOpen,
		},
		{
			name:     "draft project",
			project:  &models.ProcurementProject{Status: models.ProjectStatusDraft, SubmissionDeadline: &future},
			wantOK:   false,
			wantCode: apperrors.CodeTenderNotOpen,
		},
		{
			name:     "open with nil deadline",
			project:  &models.ProcurementProject{Status: models.ProjectStatusOpen, SubmissionDeadline: nil},
			wantOK:   true,
			wantCode: "",
		},
		{
			name:     "open before deadline",
			project:  &models.ProcurementProject{Status: models.ProjectStatusOpen, SubmissionDeadline: &future},
			wantOK:   true,
			wantCode: "",
		},
		{
			name:     "open at exact deadline",
			project:  &models.ProcurementProject{Status: models.ProjectStatusOpen, SubmissionDeadline: &now},
			wantOK:   false,
			wantCode: apperrors.CodeDeadlinePassed,
		},
		{
			name:     "open past deadline",
			project:  &models.ProcurementProject{Status: models.ProjectStatusOpen, SubmissionDeadline: &past},
			wantOK:   false,
			wantCode: apperrors.CodeDeadlinePassed,
		},
		{
			name:     "closed project",
			project:  &models.ProcurementProject{Status: models.ProjectStatusClosed, SubmissionDeadline: &future},
			wantOK:   false,
			wantCode: apperrors.CodeTenderNotOpen,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, code := TenderAcceptsSubmissions(tc.project, now)
			if ok != tc.wantOK || code != tc.wantCode {
				t.Fatalf("got (%v, %q), want (%v, %q)", ok, code, tc.wantOK, tc.wantCode)
			}
		})
	}
}

func TestProcessTenderDeadlines_AutoCloseAndRemindersIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.VendorQuotation{},
		&models.Notification{},
		&models.ProjectEvent{},
	); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	owner := models.User{Email: "owner@example.com", PasswordHash: "x", Role: models.RoleLandowner, FullName: "Owner"}
	c1 := models.User{Email: "c1@example.com", PasswordHash: "x", Role: models.RoleContractor, FullName: "C1"}
	c2 := models.User{Email: "c2@example.com", PasswordHash: "x", Role: models.RoleContractor, FullName: "C2"}
	db.Create(&owner)
	db.Create(&c1)
	db.Create(&c2)

	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	past := now.Add(-10 * time.Minute)
	soon := now.Add(12 * time.Hour)

	expiredProj := models.ProcurementProject{
		OwnerID:            &owner.ID,
		ProjectID:          "TND-EXP-1",
		Title:              "Expired Tender",
		ClientName:         "Client",
		Currency:           "TRY",
		Status:             models.ProjectStatusOpen,
		SubmissionDeadline: &past,
	}
	soonProj := models.ProcurementProject{
		OwnerID:            &owner.ID,
		ProjectID:          "TND-SOON-1",
		Title:              "Soon Tender",
		ClientName:         "Client",
		Currency:           "TRY",
		Status:             models.ProjectStatusOpen,
		SubmissionDeadline: &soon,
	}
	db.Create(&expiredProj)
	db.Create(&soonProj)

	// c1 and c2 joined soonProj; c1 already submitted, c2 has not.
	db.Create(&models.ProjectParticipant{ProjectID: soonProj.ID, UserID: c1.ID})
	db.Create(&models.ProjectParticipant{ProjectID: soonProj.ID, UserID: c2.ID})
	db.Create(&models.VendorQuotation{
		ProcurementProjectID: soonProj.ID,
		SubmittedByUserID:    &c1.ID,
		ContractorID:         &c1.ID,
		QuotationID:          "Q-C1",
		VendorName:           "C1 Co",
		DocumentHashSHA256:   "hash-c1",
	})

	stats1, err := ProcessTenderDeadlines(db, now)
	if err != nil {
		t.Fatalf("ProcessTenderDeadlines run 1 failed: %v", err)
	}
	if stats1.ClosedCount != 1 || stats1.RemindersCount != 1 {
		t.Fatalf("unexpected run 1 stats: %+v", stats1)
	}

	// Second run must be a no-op (idempotent).
	stats2, err := ProcessTenderDeadlines(db, now)
	if err != nil {
		t.Fatalf("ProcessTenderDeadlines run 2 failed: %v", err)
	}
	if stats2.ClosedCount != 0 || stats2.RemindersCount != 0 {
		t.Fatalf("expected idempotent 0 stats on run 2, got %+v", stats2)
	}

	var refreshedExpired models.ProcurementProject
	db.First(&refreshedExpired, expiredProj.ID)
	if refreshedExpired.Status != models.ProjectStatusClosed || refreshedExpired.ClosedAt == nil {
		t.Fatalf("expected expired project CLOSED with closed_at, got %s %v", refreshedExpired.Status, refreshedExpired.ClosedAt)
	}

	var closedNotifCount int64
	db.Model(&models.Notification{}).Where("user_id = ? AND type = ?", owner.ID, models.NotificationTenderClosed).Count(&closedNotifCount)
	if closedNotifCount != 1 {
		t.Fatalf("expected 1 TENDER_CLOSED notification for owner, got %d", closedNotifCount)
	}

	var c2SoonCount, c1SoonCount int64
	db.Model(&models.Notification{}).Where("user_id = ? AND type = ?", c2.ID, models.NotificationDeadlineSoon).Count(&c2SoonCount)
	db.Model(&models.Notification{}).Where("user_id = ? AND type = ?", c1.ID, models.NotificationDeadlineSoon).Count(&c1SoonCount)
	if c2SoonCount != 1 || c1SoonCount != 0 {
		t.Fatalf("expected c2=1 c1=0 DEADLINE_SOON notifications, got c2=%d c1=%d", c2SoonCount, c1SoonCount)
	}
}
