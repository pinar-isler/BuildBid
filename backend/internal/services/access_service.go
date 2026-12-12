package services

import (
	"errors"
	"strings"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/models"
	"gorm.io/gorm"
)

type ProjectAccessLevel string

const (
	AccessOwnerOrAdmin       ProjectAccessLevel = "owner_or_admin"
	AccessParticipantOrOwner ProjectAccessLevel = "participant_or_owner"
)

func LoadProjectForUser(
	db *gorm.DB,
	userID uint,
	role string,
	projectID uint,
	access ProjectAccessLevel,
) (*models.ProcurementProject, error) {
	var project models.ProcurementProject
	if err := db.First(&project, projectID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.NotFound("Tender not found.")
		}
		return nil, apperrors.Internal("Failed to load tender.", err)
	}

	normalizedRole := strings.ToUpper(strings.TrimSpace(role))
	if normalizedRole == "ADMIN" {
		return &project, nil
	}

	isOwner := project.OwnerID != nil && *project.OwnerID == userID

	switch access {
	case AccessOwnerOrAdmin:
		if normalizedRole == "LANDOWNER" && isOwner {
			return &project, nil
		}
		return nil, apperrors.New(403, "FORBIDDEN", "You do not have permission to access this tender.")

	case AccessParticipantOrOwner:
		if normalizedRole == "LANDOWNER" && isOwner {
			return &project, nil
		}
		if normalizedRole == "CONTRACTOR" {
			var count int64
			if err := db.Model(&models.ProjectParticipant{}).
				Where("project_id = ? AND user_id = ?", projectID, userID).
				Count(&count).Error; err != nil {
				return nil, apperrors.Internal("Failed to verify tender membership.", err)
			}
			if count > 0 {
				return &project, nil
			}
		}
		return nil, apperrors.New(403, "FORBIDDEN", "You do not have permission to access this tender.")

	default:
		return nil, apperrors.New(403, "FORBIDDEN", "You do not have permission to access this tender.")
	}
}
