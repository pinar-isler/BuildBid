package services

import (
	"time"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/models"
)

// DisplayProjectStatus normalizes a project status for display, mapping legacy
// NEEDS_VERIFICATION and READY values to OPEN while preserving canonical states.
func DisplayProjectStatus(status string) string {
	normalized := models.NormalizeProjectStatus(status)
	switch normalized {
	case models.ProjectStatusNeedsVerification, models.ProjectStatusReady:
		return models.ProjectStatusOpen
	default:
		return normalized
	}
}

// CanTransition reports whether a tender is permitted to move from `from` to `to`.
// Allowed: DRAFT->OPEN, OPEN->CLOSED, CLOSED->OPEN, CLOSED->AWARDED. AWARDED is final.
func CanTransition(from, to string) bool {
	src := models.NormalizeProjectStatus(from)
	dst := models.NormalizeProjectStatus(to)

	switch src {
	case models.ProjectStatusDraft:
		return dst == models.ProjectStatusOpen
	case models.ProjectStatusOpen:
		return dst == models.ProjectStatusClosed
	case models.ProjectStatusClosed:
		return dst == models.ProjectStatusOpen || dst == models.ProjectStatusAwarded
	case models.ProjectStatusAwarded:
		return false
	default:
		return false
	}
}

// TenderAcceptsSubmissions checks whether a tender is currently open and before its deadline.
// A nil SubmissionDeadline means no deadline is enforced.
// Returns (true, "") if submissions are allowed, or (false, errorCode) otherwise.
func TenderAcceptsSubmissions(project *models.ProcurementProject, now time.Time) (bool, string) {
	if project == nil {
		return false, apperrors.CodeTenderNotOpen
	}
	if models.NormalizeProjectStatus(project.Status) != models.ProjectStatusOpen {
		return false, apperrors.CodeTenderNotOpen
	}
	if project.SubmissionDeadline != nil {
		if !now.UTC().Before(project.SubmissionDeadline.UTC()) {
			return false, apperrors.CodeDeadlinePassed
		}
	}
	return true, ""
}
