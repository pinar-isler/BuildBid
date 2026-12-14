package services

import (
	"encoding/json"
	"fmt"
	"time"

	"buildbid/backend/internal/models"
	"gorm.io/gorm"
)

// DeadlineJobStats summarizes one run of ProcessTenderDeadlines.
type DeadlineJobStats struct {
	ClosedCount    int
	RemindersCount int
}

// CountQuotationOpenReviewItems counts unresolved reconciliation/unmatched items for a quotation
// (plus 1 if quotation extraction_status is NeedsReview).
func CountQuotationOpenReviewItems(db *gorm.DB, quotationID uint) (int64, error) {
	if db == nil || quotationID == 0 {
		return 0, nil
	}

	var itemCount int64
	err := db.Table("quotation_items qi").
		Joins("LEFT JOIN reconciliation_records rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
		Where("qi.vendor_quotation_id = ? AND qi.deleted_at IS NULL", quotationID).
		Where("rr.id IS NULL OR rr.match_status = ? OR (rr.match_status = ? AND rr.is_human_verified = ?)",
			"PendingReview", "DiscardedOrUncataloged", false).
		Count(&itemCount).Error
	if err != nil {
		return 0, err
	}

	var extCount int64
	if err := db.Model(&models.VendorQuotation{}).
		Where("id = ? AND extraction_status = ?", quotationID, "NeedsReview").
		Count(&extCount).Error; err != nil {
		return 0, err
	}

	return itemCount + extCount, nil
}

// ProcessTenderDeadlines auto-closes expired OPEN tenders and sends ~24h deadline-soon reminders
// to participants who have not yet submitted a quotation. Safe and idempotent to run repeatedly.
func ProcessTenderDeadlines(db *gorm.DB, now time.Time) (DeadlineJobStats, error) {
	var stats DeadlineJobStats
	if db == nil {
		return stats, nil
	}
	nowUTC := now.UTC()

	// 1. Auto-close OPEN tenders whose submission deadline has passed.
	var expired []models.ProcurementProject
	if err := db.
		Where("status = ? AND submission_deadline IS NOT NULL AND submission_deadline <= ?",
			models.ProjectStatusOpen, nowUTC).
		Find(&expired).Error; err != nil {
		return stats, err
	}

	for _, proj := range expired {
		var toPublish []models.Notification
		closed := false

		err := db.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&models.ProcurementProject{}).
				Where("id = ? AND status = ? AND submission_deadline IS NOT NULL AND submission_deadline <= ?",
					proj.ID, models.ProjectStatusOpen, nowUTC).
				Updates(map[string]any{
					"status":    models.ProjectStatusClosed,
					"closed_at": nowUTC,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return nil
			}
			closed = true

			payloadBytes, _ := json.Marshal(map[string]any{
				"reason":              "deadline_expired",
				"submission_deadline": proj.SubmissionDeadline,
			})
			ev := models.ProjectEvent{
				ProjectID: proj.ID,
				Type:      "TENDER_CLOSED",
				Payload:   string(payloadBytes),
				CreatedAt: nowUTC,
			}
			if err := tx.Create(&ev).Error; err != nil {
				return err
			}

			if proj.OwnerID != nil && *proj.OwnerID > 0 {
				pid := proj.ID
				n := models.Notification{
					UserID:    *proj.OwnerID,
					ProjectID: &pid,
					Type:      models.NotificationTenderClosed,
					Title:     fmt.Sprintf("Tender %s closed", proj.ProjectID),
					Body:      fmt.Sprintf("Submission deadline passed for \"%s\". Review quotations and award when ready.", proj.Title),
					Link:      fmt.Sprintf("/workspace/%d", proj.ID),
				}
				if err := tx.Create(&n).Error; err != nil {
					return err
				}
				toPublish = append(toPublish, n)
			}
			return nil
		})
		if err != nil {
			return stats, err
		}
		if closed {
			stats.ClosedCount++
			for _, n := range toPublish {
				DefaultNotificationBroker.Publish(n)
			}
		}
	}

	// 2. Send DEADLINE_SOON (~24h before) to participants who have not submitted a quotation yet.
	soonCutoff := nowUTC.Add(24 * time.Hour)
	var upcoming []models.ProcurementProject
	if err := db.
		Where("status = ? AND submission_deadline IS NOT NULL AND submission_deadline > ? AND submission_deadline <= ? AND deadline_reminder_sent_at IS NULL",
			models.ProjectStatusOpen, nowUTC, soonCutoff).
		Find(&upcoming).Error; err != nil {
		return stats, err
	}

	for _, proj := range upcoming {
		var toPublish []models.Notification
		err := db.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&models.ProcurementProject{}).
				Where("id = ? AND status = ? AND deadline_reminder_sent_at IS NULL",
					proj.ID, models.ProjectStatusOpen).
				Update("deadline_reminder_sent_at", nowUTC)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return nil
			}

			var participants []models.ProjectParticipant
			if err := tx.Where("project_id = ?", proj.ID).Find(&participants).Error; err != nil {
				return err
			}
			if len(participants) == 0 {
				return nil
			}

			// Find users who have already submitted a quotation on this project.
			var submittedRows []models.VendorQuotation
			if err := tx.Select("submitted_by_user_id", "contractor_id").
				Where("procurement_project_id = ?", proj.ID).
				Find(&submittedRows).Error; err != nil {
				return err
			}
			submittedUsers := make(map[uint]bool)
			for _, q := range submittedRows {
				if q.SubmittedByUserID != nil && *q.SubmittedByUserID > 0 {
					submittedUsers[*q.SubmittedByUserID] = true
				}
				if q.ContractorID != nil && *q.ContractorID > 0 {
					submittedUsers[*q.ContractorID] = true
				}
			}

			pid := proj.ID
			for _, part := range participants {
				if proj.OwnerID != nil && part.UserID == *proj.OwnerID {
					continue
				}
				if submittedUsers[part.UserID] {
					continue
				}
				n := models.Notification{
					UserID:    part.UserID,
					ProjectID: &pid,
					Type:      models.NotificationDeadlineSoon,
					Title:     fmt.Sprintf("Deadline soon: %s", proj.ProjectID),
					Body:      fmt.Sprintf("Less than 24 hours remain to submit a quotation for \"%s\".", proj.Title),
					Link:      fmt.Sprintf("/contractor?projectId=%d", proj.ID),
				}
				if err := tx.Create(&n).Error; err != nil {
					return err
				}
				toPublish = append(toPublish, n)
			}
			return nil
		})
		if err != nil {
			return stats, err
		}
		if len(toPublish) > 0 {
			stats.RemindersCount += len(toPublish)
			for _, n := range toPublish {
				DefaultNotificationBroker.Publish(n)
			}
		}
	}

	return stats, nil
}
