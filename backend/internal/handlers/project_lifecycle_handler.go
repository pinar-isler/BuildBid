package handlers

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type deadlineRequest struct {
	SubmissionDeadline string `json:"submission_deadline"`
}

type awardProjectRequest struct {
	QuotationID uint   `json:"quotation_id"`
	Note        string `json:"note"`
}

func parseDeadlineRFC3339(raw string) (time.Time, *apperrors.AppError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, apperrors.BadRequest(messages.ErrDeadlineInvalid, apperrors.FieldDetail{
			Field:   "submission_deadline",
			Message: messages.ErrDeadlineInvalid,
		})
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, apperrors.BadRequest(messages.ErrDeadlineInvalid, apperrors.FieldDetail{
			Field:   "submission_deadline",
			Message: messages.ErrDeadlineInvalid,
		})
	}
	return parsed.UTC(), nil
}

func recordProjectEventInTx(tx *gorm.DB, projectID uint, actorUserID *uint, eventType string, payload any, now time.Time) error {
	raw := "{}"
	if payload != nil {
		if b, err := json.Marshal(payload); err == nil {
			raw = string(b)
		}
	}
	ev := models.ProjectEvent{
		ProjectID:   projectID,
		ActorUserID: actorUserID,
		Type:        eventType,
		Payload:     raw,
		CreatedAt:   now.UTC(),
	}
	return tx.Create(&ev).Error
}

// PublishProject transitions a DRAFT tender to OPEN with a submission deadline at least 1 hour ahead.
func PublishProject(c *fiber.Ctx) error {
	return publishProjectWithDB(config.DB, c, time.Now().UTC())
}

func publishProjectWithDB(db *gorm.DB, c *fiber.Ctx, now time.Time) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	if !services.CanTransition(project.Status, models.ProjectStatusOpen) ||
		models.NormalizeProjectStatus(project.Status) != models.ProjectStatusDraft {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, messages.ErrInvalidStateTransition)
	}

	var req deadlineRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	deadline, appErr := parseDeadlineRFC3339(req.SubmissionDeadline)
	if appErr != nil {
		return appErr
	}
	if deadline.Before(now.Add(1 * time.Hour)) {
		return apperrors.BadRequest(messages.ErrDeadlineTooSoon, apperrors.FieldDetail{
			Field:   "submission_deadline",
			Message: messages.ErrDeadlineTooSoon,
		})
	}

	var boqCount int64
	if err := db.Model(&models.MasterBOQItem{}).Where("procurement_project_id = ?", project.ID).Count(&boqCount).Error; err != nil {
		return apperrors.Internal("Failed to verify Master BOQ items.", err)
	}
	if boqCount == 0 {
		return apperrors.BadRequest(messages.ErrNoBOQForPublish)
	}

	nowUTC := now.UTC()
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.ProcurementProject{}).
			Where("id = ?", project.ID).
			Updates(map[string]any{
				"status":                    models.ProjectStatusOpen,
				"submission_deadline":       deadline,
				"published_at":              nowUTC,
				"closed_at":                 nil,
				"deadline_reminder_sent_at": nil,
			}).Error; err != nil {
			return err
		}
		return recordProjectEventInTx(tx, project.ID, &userID, "TENDER_PUBLISHED", map[string]any{
			"submission_deadline": deadline,
		}, nowUTC)
	})
	if err != nil {
		return apperrors.Internal("Failed to publish tender.", err)
	}

	if err := db.First(project, project.ID).Error; err != nil {
		return apperrors.Internal("Failed to reload published tender.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, project, messages.MsgProjectPublished)
}

// ExtendProjectDeadline extends the submission deadline of an OPEN tender and notifies participants.
func ExtendProjectDeadline(c *fiber.Ctx) error {
	return extendProjectDeadlineWithDB(config.DB, c, time.Now().UTC())
}

func extendProjectDeadlineWithDB(db *gorm.DB, c *fiber.Ctx, now time.Time) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	if models.NormalizeProjectStatus(project.Status) != models.ProjectStatusOpen {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, messages.ErrInvalidStateTransition)
	}

	var req deadlineRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	deadline, appErr := parseDeadlineRFC3339(req.SubmissionDeadline)
	if appErr != nil {
		return appErr
	}

	nowUTC := now.UTC()
	if !deadline.After(nowUTC) {
		return apperrors.BadRequest(messages.ErrDeadlineNotFuture, apperrors.FieldDetail{
			Field:   "submission_deadline",
			Message: messages.ErrDeadlineNotFuture,
		})
	}
	if project.SubmissionDeadline != nil && !deadline.After(project.SubmissionDeadline.UTC()) {
		return apperrors.BadRequest(messages.ErrDeadlineNotExtended, apperrors.FieldDetail{
			Field:   "submission_deadline",
			Message: messages.ErrDeadlineNotExtended,
		})
	}

	var toPublish []models.Notification
	err = db.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{
			"submission_deadline": deadline,
		}
		if deadline.After(nowUTC.Add(24 * time.Hour)) {
			updates["deadline_reminder_sent_at"] = nil
		}
		if err := tx.Model(&models.ProcurementProject{}).Where("id = ?", project.ID).Updates(updates).Error; err != nil {
			return err
		}
		if err := recordProjectEventInTx(tx, project.ID, &userID, "DEADLINE_EXTENDED", map[string]any{
			"previous_deadline":   project.SubmissionDeadline,
			"submission_deadline": deadline,
		}, nowUTC); err != nil {
			return err
		}

		var participants []models.ProjectParticipant
		if err := tx.Where("project_id = ?", project.ID).Find(&participants).Error; err != nil {
			return err
		}
		pid := project.ID
		for _, part := range participants {
			if project.OwnerID != nil && part.UserID == *project.OwnerID {
				continue
			}
			n := models.Notification{
				UserID:    part.UserID,
				ProjectID: &pid,
				Type:      models.NotificationDeadlineExtended,
				Title:     fmt.Sprintf("Deadline extended: %s", project.ProjectID),
				Body:      fmt.Sprintf("New submission deadline for \"%s\" is %s.", project.Title, deadline.Format(time.RFC3339)),
				Link:      fmt.Sprintf("/contractor?projectId=%d", project.ID),
			}
			if err := tx.Create(&n).Error; err != nil {
				return err
			}
			toPublish = append(toPublish, n)
		}
		return nil
	})
	if err != nil {
		return apperrors.Internal("Failed to extend tender deadline.", err)
	}

	for _, n := range toPublish {
		services.DefaultNotificationBroker.Publish(n)
	}

	if err := db.First(project, project.ID).Error; err != nil {
		return apperrors.Internal("Failed to reload tender.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, project, messages.MsgDeadlineExtended)
}

// CloseProject transitions an OPEN tender to CLOSED immediately.
func CloseProject(c *fiber.Ctx) error {
	return closeProjectWithDB(config.DB, c, time.Now().UTC())
}

func closeProjectWithDB(db *gorm.DB, c *fiber.Ctx, now time.Time) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	if !services.CanTransition(project.Status, models.ProjectStatusClosed) {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, messages.ErrInvalidStateTransition)
	}

	nowUTC := now.UTC()
	var toPublish []models.Notification
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.ProcurementProject{}).
			Where("id = ?", project.ID).
			Updates(map[string]any{
				"status":    models.ProjectStatusClosed,
				"closed_at": nowUTC,
			}).Error; err != nil {
			return err
		}
		if err := recordProjectEventInTx(tx, project.ID, &userID, "TENDER_CLOSED", map[string]any{
			"reason": "manual",
		}, nowUTC); err != nil {
			return err
		}

		if project.OwnerID != nil && *project.OwnerID > 0 {
			pid := project.ID
			n := models.Notification{
				UserID:    *project.OwnerID,
				ProjectID: &pid,
				Type:      models.NotificationTenderClosed,
				Title:     fmt.Sprintf("Tender %s closed", project.ProjectID),
				Body:      fmt.Sprintf("\"%s\" is now closed for new submissions.", project.Title),
				Link:      fmt.Sprintf("/workspace/%d", project.ID),
			}
			if err := tx.Create(&n).Error; err != nil {
				return err
			}
			toPublish = append(toPublish, n)
		}
		return nil
	})
	if err != nil {
		return apperrors.Internal("Failed to close tender.", err)
	}

	for _, n := range toPublish {
		services.DefaultNotificationBroker.Publish(n)
	}

	if err := db.First(project, project.ID).Error; err != nil {
		return apperrors.Internal("Failed to reload tender.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, project, messages.MsgProjectClosed)
}

// ReopenProject transitions a CLOSED tender back to OPEN with a new future deadline.
func ReopenProject(c *fiber.Ctx) error {
	return reopenProjectWithDB(config.DB, c, time.Now().UTC())
}

func reopenProjectWithDB(db *gorm.DB, c *fiber.Ctx, now time.Time) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	if models.NormalizeProjectStatus(project.Status) != models.ProjectStatusClosed ||
		!services.CanTransition(project.Status, models.ProjectStatusOpen) {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, messages.ErrInvalidStateTransition)
	}

	var req deadlineRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	deadline, appErr := parseDeadlineRFC3339(req.SubmissionDeadline)
	if appErr != nil {
		return appErr
	}
	nowUTC := now.UTC()
	if !deadline.After(nowUTC) {
		return apperrors.BadRequest(messages.ErrDeadlineNotFuture, apperrors.FieldDetail{
			Field:   "submission_deadline",
			Message: messages.ErrDeadlineNotFuture,
		})
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.ProcurementProject{}).
			Where("id = ?", project.ID).
			Updates(map[string]any{
				"status":                    models.ProjectStatusOpen,
				"submission_deadline":       deadline,
				"closed_at":                 nil,
				"deadline_reminder_sent_at": nil,
			}).Error; err != nil {
			return err
		}
		return recordProjectEventInTx(tx, project.ID, &userID, "TENDER_REOPENED", map[string]any{
			"submission_deadline": deadline,
		}, nowUTC)
	})
	if err != nil {
		return apperrors.Internal("Failed to reopen tender.", err)
	}

	if err := db.First(project, project.ID).Error; err != nil {
		return apperrors.Internal("Failed to reload tender.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, project, messages.MsgProjectReopened)
}

// AwardProject awards a CLOSED tender to a specific quotation once all review items are resolved.
func AwardProject(c *fiber.Ctx) error {
	return awardProjectWithDB(config.DB, c, time.Now().UTC())
}

func awardProjectWithDB(db *gorm.DB, c *fiber.Ctx, now time.Time) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	if !services.CanTransition(project.Status, models.ProjectStatusAwarded) {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, messages.ErrInvalidStateTransition)
	}

	var req awardProjectRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	if req.QuotationID == 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{
			Field:   "quotation_id",
			Message: "quotation_id is required.",
		})
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > 500 {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{
			Field:   "note",
			Message: "Award note cannot exceed 500 characters.",
		})
	}

	var quotation models.VendorQuotation
	if err := db.First(&quotation, req.QuotationID).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}
	if quotation.ProcurementProjectID != project.ID {
		return apperrors.BadRequest(messages.ErrAwardQuotationMismatch, apperrors.FieldDetail{
			Field:   "quotation_id",
			Message: messages.ErrAwardQuotationMismatch,
		})
	}
	if strings.EqualFold(strings.TrimSpace(quotation.BidStatus), models.QuotationStatusWithdrawn) {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, "A withdrawn quotation cannot be awarded.")
	}

	openItems, err := services.CountQuotationOpenReviewItems(db, quotation.ID)
	if err != nil {
		return apperrors.Internal("Failed to verify quotation review status.", err)
	}
	if openItems > 0 {
		return apperrors.New(fiber.StatusConflict, apperrors.CodeReviewIncomplete, messages.ErrReviewIncomplete).
			WithDetails(apperrors.FieldDetail{
				Field:   "open_review_items",
				Message: strconv.FormatInt(openItems, 10),
			})
	}

	nowUTC := now.UTC()
	var toPublish []models.Notification
	err = db.Transaction(func(tx *gorm.DB) error {
		// TEN-02 atomic conditional update prevents concurrent duplicate or conflicting awards.
		upd := tx.Model(&models.ProcurementProject{}).
			Where("id = ? AND status = ? AND awarded_quotation_id IS NULL", project.ID, models.ProjectStatusClosed).
			Updates(map[string]any{
				"status":               models.ProjectStatusAwarded,
				"awarded_quotation_id": quotation.ID,
				"awarded_at":           nowUTC,
				"award_note":           note,
			})
		if upd.Error != nil {
			return upd.Error
		}
		if upd.RowsAffected == 0 {
			return apperrors.New(fiber.StatusConflict, apperrors.CodeInvalidTransition, messages.ErrInvalidStateTransition)
		}

		if err := recordProjectEventInTx(tx, project.ID, &userID, "TENDER_AWARDED", map[string]any{
			"quotation_id": quotation.ID,
			"vendor_name":  quotation.VendorName,
		}, nowUTC); err != nil {
			return err
		}

		// Determine winning contractor user ID (never notify owner as contractor).
		var winnerUserID uint
		if quotation.SubmittedByUserID != nil && *quotation.SubmittedByUserID > 0 {
			winnerUserID = *quotation.SubmittedByUserID
		} else if quotation.ContractorID != nil && *quotation.ContractorID > 0 {
			winnerUserID = *quotation.ContractorID
		}

		pid := project.ID
		qid := quotation.ID
		if winnerUserID > 0 && (project.OwnerID == nil || winnerUserID != *project.OwnerID) {
			n := models.Notification{
				UserID:      winnerUserID,
				ProjectID:   &pid,
				QuotationID: &qid,
				Type:        models.NotificationQuotationAwarded,
				Title:       fmt.Sprintf("Tender awarded: %s", project.ProjectID),
				Body:        fmt.Sprintf("Your quotation for \"%s\" has been selected.", project.Title),
				Link:        "/contractor?tab=my-bids",
			}
			if err := tx.Create(&n).Error; err != nil {
				return err
			}
			toPublish = append(toPublish, n)
		}

		// Notify other contractors who submitted active (non-withdrawn) quotations (strictly without winner/price details).
		var allQuotations []models.VendorQuotation
		if err := tx.Where("procurement_project_id = ? AND COALESCE(UPPER(bid_status), '') <> ?", project.ID, models.QuotationStatusWithdrawn).Find(&allQuotations).Error; err != nil {
			return err
		}
		notified := make(map[uint]bool)
		if winnerUserID > 0 {
			notified[winnerUserID] = true
		}
		if project.OwnerID != nil && *project.OwnerID > 0 {
			notified[*project.OwnerID] = true
		}
		for _, other := range allQuotations {
			var uid uint
			if other.SubmittedByUserID != nil && *other.SubmittedByUserID > 0 {
				uid = *other.SubmittedByUserID
			} else if other.ContractorID != nil && *other.ContractorID > 0 {
				uid = *other.ContractorID
			}
			if uid == 0 || notified[uid] {
				continue
			}
			notified[uid] = true
			oqid := other.ID
			n := models.Notification{
				UserID:      uid,
				ProjectID:   &pid,
				QuotationID: &oqid,
				Type:        models.NotificationQuotationNotSelected,
				Title:       fmt.Sprintf("Tender outcome: %s", project.ProjectID),
				Body:        fmt.Sprintf("Your quotation for \"%s\" was not selected.", project.Title),
				Link:        "/contractor?tab=my-bids",
			}
			if err := tx.Create(&n).Error; err != nil {
				return err
			}
			toPublish = append(toPublish, n)
		}
		return nil
	})
	if err != nil {
		if appErr, ok := err.(*apperrors.AppError); ok {
			return appErr
		}
		return apperrors.Internal("Failed to award tender.", err)
	}

	for _, n := range toPublish {
		services.DefaultNotificationBroker.Publish(n)
	}

	if err := db.First(project, project.ID).Error; err != nil {
		return apperrors.Internal("Failed to reload tender.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, project, messages.MsgProjectAwarded)
}

// GetProjectEvents returns the last 50 lifecycle events for a tender (owner/admin only).
func GetProjectEvents(c *fiber.Ctx) error {
	return getProjectEventsWithDB(config.DB, c)
}

func getProjectEventsWithDB(db *gorm.DB, c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var events []models.ProjectEvent
	if err := db.Where("project_id = ?", project.ID).
		Order("created_at DESC, id DESC").
		Limit(50).
		Find(&events).Error; err != nil {
		return apperrors.Internal("Failed to load tender activity events.", err)
	}

	return apperrors.WriteList(c, fiber.StatusOK, events, fiber.Map{"total": len(events)}, messages.MsgProjectEventsListed)
}
