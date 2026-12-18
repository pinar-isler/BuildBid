package handlers

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	chatEditWindow        = 10 * time.Minute
	maxChatAttachmentSize = 10 * 1024 * 1024
	maxChatAttachments    = 3
	chatTypingCooldown    = 3 * time.Second
)

var (
	typingThrottleMu sync.Mutex
	typingLastSent   = make(map[string]time.Time)
)

// sanitizeChatBody trims surrounding whitespace and strips ASCII control chars except newline and tab.
func sanitizeChatBody(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func isThreadMutedOrDisabled(db *gorm.DB, projectID, contractorID, readerID uint) bool {
	if db == nil || readerID == 0 {
		return false
	}
	var state models.ChatReadState
	if err := db.Select("is_muted").
		Where("procurement_project_id = ? AND contractor_id = ? AND reader_id = ?", projectID, contractorID, readerID).
		First(&state).Error; err == nil && state.IsMuted {
		return true
	}
	if db.Migrator().HasTable(&models.NotificationPreference{}) {
		var pref models.NotificationPreference
		if err := db.Select("in_app_chat").Where("user_id = ?", readerID).First(&pref).Error; err == nil && !pref.InAppChat {
			return true
		}
	}
	return false
}

// RecordChatSystemMessageInTx inserts a visually distinct read-only system message into a thread.
func RecordChatSystemMessageInTx(tx *gorm.DB, projectID, contractorID uint, eventType, body string) error {
	if tx == nil || projectID == 0 || contractorID == 0 || strings.TrimSpace(body) == "" {
		return nil
	}
	msg := models.ChatMessage{
		ProcurementProjectID: projectID,
		ContractorID:         contractorID,
		SenderID:             0,
		SenderName:           "System",
		SenderRole:           "SYSTEM",
		Body:                 strings.TrimSpace(body),
		IsSystem:             true,
		SystemEventType:      eventType,
	}
	return tx.Create(&msg).Error
}

// SendChatTyping emits an ephemeral typing SSE event throttled to once per 3 seconds per user/thread.
func SendChatTyping(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	project, err := loadPrivateChatProject(config.DB, userID, role, uint(projectID))
	if err != nil {
		return err
	}
	var req struct {
		ContractorID uint `json:"contractor_id"`
	}
	_ = c.BodyParser(&req)
	contractorID := req.ContractorID
	if role == models.RoleContractor {
		contractorID = userID
	}
	if contractorID == 0 {
		return apperrors.BadRequest("contractor_id is required.")
	}

	key := fmt.Sprintf("%d:%d:%d", project.ID, contractorID, userID)
	now := time.Now().UTC()
	typingThrottleMu.Lock()
	if last, ok := typingLastSent[key]; ok && now.Sub(last) < chatTypingCooldown {
		typingThrottleMu.Unlock()
		return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"throttled": true}, "Typing throttled.")
	}
	typingLastSent[key] = now
	typingThrottleMu.Unlock()

	var recipientID uint
	if role == models.RoleContractor {
		if project.OwnerID != nil {
			recipientID = *project.OwnerID
		}
	} else {
		recipientID = contractorID
	}
	if recipientID != 0 && recipientID != userID {
		services.DefaultNotificationBroker.PublishEvent(recipientID, "chat.typing", fiber.Map{
			"project_id":    project.ID,
			"contractor_id": contractorID,
			"sender_id":     userID,
			"at":            now.Format(time.RFC3339),
		})
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"sent": true}, "Typing indicator sent.")
}

// EditChatMessage lets the sender edit their own non-system message within 10 minutes of creation.
func EditChatMessage(c *fiber.Ctx) error {
	return editChatMessageWithDB(config.DB, c)
}

func editChatMessageWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	msgID, err2 := strconv.ParseUint(c.Params("msgId"), 10, 64)
	if err != nil || projectID == 0 || err2 != nil || msgID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	if _, err := loadPrivateChatProject(db, userID, role, uint(projectID)); err != nil {
		return err
	}
	var msg models.ChatMessage
	if err := db.Where("id = ? AND procurement_project_id = ?", uint(msgID), uint(projectID)).First(&msg).Error; err != nil {
		return apperrors.NotFound("Message not found.")
	}
	if msg.IsSystem || msg.DeletedAt != nil {
		return apperrors.BadRequest("This message cannot be edited.")
	}
	if msg.SenderID != userID {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "You can only edit your own messages.")
	}
	if time.Since(msg.CreatedAt) > chatEditWindow {
		return apperrors.BadRequest("Messages can only be edited within 10 minutes of sending.")
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	body := sanitizeChatBody(req.Body)
	if body == "" || utf8.RuneCountInString(body) > maxChatBodyRunes {
		return apperrors.BadRequest("Message body must be between 1 and 2000 characters.")
	}
	now := time.Now().UTC()
	if err := db.Model(&msg).Updates(map[string]any{"body": body, "edited_at": &now}).Error; err != nil {
		return apperrors.Internal("Failed to edit message.", err)
	}
	msg.Body = body
	msg.EditedAt = &now
	return apperrors.WriteSuccess(c, fiber.StatusOK, msg, "Message updated.")
}

// DeleteChatMessage soft-deletes a sender's message and replaces its visible content.
func DeleteChatMessage(c *fiber.Ctx) error {
	return deleteChatMessageWithDB(config.DB, c)
}

func deleteChatMessageWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	msgID, err2 := strconv.ParseUint(c.Params("msgId"), 10, 64)
	if err != nil || projectID == 0 || err2 != nil || msgID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	if _, err := loadPrivateChatProject(db, userID, role, uint(projectID)); err != nil {
		return err
	}
	var msg models.ChatMessage
	if err := db.Where("id = ? AND procurement_project_id = ?", uint(msgID), uint(projectID)).First(&msg).Error; err != nil {
		return apperrors.NotFound("Message not found.")
	}
	if msg.IsSystem || msg.SenderID != userID {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "You can only delete your own messages.")
	}
	now := time.Now().UTC()
	if err := db.Model(&msg).Updates(map[string]any{"body": "This message was deleted", "deleted_at": &now}).Error; err != nil {
		return apperrors.Internal("Failed to delete message.", err)
	}
	msg.Body = "This message was deleted"
	msg.DeletedAt = &now
	return apperrors.WriteSuccess(c, fiber.StatusOK, msg, "Message deleted.")
}

// SearchChatMessages searches messages inside a single authorized thread.
func SearchChatMessages(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	q := strings.TrimSpace(c.Query("q"))
	if q == "" {
		return apperrors.WriteSuccess(c, fiber.StatusOK, []models.ChatMessage{}, "Empty search query.")
	}
	userID, role := currentActor(c)
	project, err := loadPrivateChatProject(config.DB, userID, role, uint(projectID))
	if err != nil {
		return err
	}
	contractorID := uint(0)
	if role == models.RoleContractor {
		contractorID = userID
	} else {
		cid, pErr := strconv.ParseUint(c.Query("contractor_id"), 10, 64)
		if pErr != nil || cid == 0 {
			return apperrors.BadRequest("contractor_id is required.")
		}
		contractorID = uint(cid)
	}
	var msgs []models.ChatMessage
	pattern := "%" + strings.ToLower(q) + "%"
	if err := config.DB.Preload("Attachments").
		Where("procurement_project_id = ? AND contractor_id = ? AND deleted_at IS NULL AND LOWER(body) LIKE ?", project.ID, contractorID, pattern).
		Order("id DESC").
		Limit(50).
		Find(&msgs).Error; err != nil {
		return apperrors.Internal("Failed to search messages.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, msgs, "Search completed.")
}

// UploadChatMessageWithAttachments saves a message with up to 3 validated attachments (10 MB each).
func UploadChatMessageWithAttachments(c *fiber.Ctx) error {
	return uploadChatMessageWithAttachmentsDB(config.DB, c)
}

func uploadChatMessageWithAttachmentsDB(db *gorm.DB, c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	project, err := loadPrivateChatProject(db, userID, role, uint(projectID))
	if err != nil {
		return err
	}
	if IsProjectArchived(*project) {
		return apperrors.Conflict("This conversation is archived and read-only.")
	}
	if !defaultChatLimiter.Allow(userID, time.Now().UTC()) {
		return apperrors.New(fiber.StatusTooManyRequests, apperrors.CodeRateLimited, "Too many chat messages sent.")
	}

	contractorID := uint(0)
	if role == models.RoleContractor {
		contractorID = userID
	} else {
		cid, pErr := strconv.ParseUint(strings.TrimSpace(c.FormValue("contractor_id")), 10, 64)
		if pErr != nil || cid == 0 {
			return apperrors.BadRequest("contractor_id is required.")
		}
		contractorID = uint(cid)
	}

	form, err := c.MultipartForm()
	if err != nil {
		return apperrors.BadRequest("Multipart form data is required.")
	}
	files := form.File["files"]
	if len(files) == 0 {
		files = form.File["file"]
	}
	if len(files) == 0 {
		return apperrors.BadRequest("At least one attachment is required.")
	}
	if len(files) > maxChatAttachments {
		return apperrors.BadRequest("A maximum of 3 attachments is allowed per message.")
	}

	var stored []models.ChatAttachment
	for _, fh := range files {
		if fh.Size <= 0 || fh.Size > maxChatAttachmentSize {
			return apperrors.BadRequest("Each attachment must be under 10 MB.")
		}
		f, oErr := fh.Open()
		if oErr != nil {
			return apperrors.Internal("Failed to read attachment.", oErr)
		}
		raw, rErr := io.ReadAll(io.LimitReader(f, maxChatAttachmentSize+1))
		_ = f.Close()
		if rErr != nil {
			return apperrors.Internal("Failed to read attachment.", rErr)
		}
		validated, appErr := services.ValidateUpload(fh.Filename, raw, services.PurposeQuotation)
		if appErr != nil {
			return appErr
		}
		ext := strings.ToLower(filepath.Ext(validated.SanitizedName))
		if ext == "" {
			ext = validated.Extension
		}
		path, sErr := services.SavePrivateUpload(ext, validated.Bytes)
		if sErr != nil {
			return apperrors.Internal("Failed to store attachment.", sErr)
		}
		ct := fh.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/octet-stream"
		}
		stored = append(stored, models.ChatAttachment{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorID,
			OriginalName:         validated.SanitizedName,
			StoredPath:           path,
			ContentType:          ct,
			SizeBytes:            int64(len(validated.Bytes)),
			SHA256:               validated.SHA256,
		})
	}

	body := sanitizeChatBody(c.FormValue("body"))
	if body == "" {
		body = fmt.Sprintf("Sent %d attachment(s)", len(stored))
	}
	senderName := resolveSubmitterUsername(db, userID)
	if senderName == "" {
		senderName = role
	}

	var msg models.ChatMessage
	txErr := db.Transaction(func(tx *gorm.DB) error {
		msg = models.ChatMessage{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorID,
			SenderID:             userID,
			SenderName:           senderName,
			SenderRole:           role,
			Body:                 body,
		}
		if err := tx.Create(&msg).Error; err != nil {
			return err
		}
		for i := range stored {
			stored[i].MessageID = msg.ID
		}
		if err := tx.Create(&stored).Error; err != nil {
			return err
		}
		msg.Attachments = stored
		markThreadRead(tx, project.ID, contractorID, userID, msg.CreatedAt)
		return nil
	})
	if txErr != nil {
		for _, a := range stored {
			_ = os.Remove(a.StoredPath)
		}
		return apperrors.Internal("Failed to save message with attachments.", txErr)
	}

	var recipientID uint
	if role == models.RoleContractor && project.OwnerID != nil {
		recipientID = *project.OwnerID
	} else if role != models.RoleContractor {
		recipientID = contractorID
	}
	services.DefaultNotificationBroker.PublishEvent(userID, "chat.message", msg)
	if recipientID != 0 && recipientID != userID {
		services.DefaultNotificationBroker.PublishEvent(recipientID, "chat.message", msg)
	}
	return apperrors.WriteSuccess(c, fiber.StatusCreated, msg, "Attachment message sent.")
}

// DownloadChatAttachment serves a private attachment after re-verifying thread access.
func DownloadChatAttachment(c *fiber.Ctx) error {
	return downloadChatAttachmentWithDB(config.DB, c)
}

func downloadChatAttachmentWithDB(db *gorm.DB, c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	var att models.ChatAttachment
	if err := db.First(&att, uint(id)).Error; err != nil {
		return apperrors.NotFound("Attachment not found.")
	}
	userID, role := currentActor(c)
	if _, err := loadPrivateChatProject(db, userID, role, att.ProcurementProjectID); err != nil {
		return err
	}
	if role == models.RoleContractor && att.ContractorID != userID {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "You do not have access to this attachment.")
	}
	c.Set("Content-Type", att.ContentType)
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, att.OriginalName))
	return c.SendFile(att.StoredPath)
}

// MuteChatThread toggles mute on a thread so new messages don't emit live toasts/notifications.
func MuteChatThread(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	project, err := loadPrivateChatProject(config.DB, userID, role, uint(projectID))
	if err != nil {
		return err
	}
	var req struct {
		ContractorID uint `json:"contractor_id"`
		Muted        bool `json:"muted"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	contractorID := req.ContractorID
	if role == models.RoleContractor {
		contractorID = userID
	}
	if contractorID == 0 {
		return apperrors.BadRequest("contractor_id is required.")
	}
	state := models.ChatReadState{
		ProcurementProjectID: project.ID,
		ContractorID:         contractorID,
		ReaderID:             userID,
		ChatReadAt:           time.Now().UTC(),
		IsMuted:              req.Muted,
	}
	if err := config.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "procurement_project_id"}, {Name: "contractor_id"}, {Name: "reader_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"is_muted"}),
	}).Create(&state).Error; err != nil {
		return apperrors.Internal("Failed to update mute preference.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"is_muted": req.Muted}, "Mute preference updated.")
}

// ReportChatThread records a report and notifies admins.
func ReportChatThread(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	project, err := loadPrivateChatProject(config.DB, userID, role, uint(projectID))
	if err != nil {
		return err
	}
	var req struct {
		ContractorID uint   `json:"contractor_id"`
		Reason       string `json:"reason"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	contractorID := req.ContractorID
	if role == models.RoleContractor {
		contractorID = userID
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return apperrors.BadRequest("A reason is required to report a conversation.")
	}
	if len(reason) > 500 {
		reason = reason[:500]
	}
	report := models.ChatReport{
		ProcurementProjectID: project.ID,
		ContractorID:         contractorID,
		ReporterID:           userID,
		Reason:               reason,
		Status:               "OPEN",
	}
	if err := config.DB.Create(&report).Error; err != nil {
		return apperrors.Internal("Failed to submit report.", err)
	}
	RecordProjectActivity(config.DB, project.ID, "CHAT_REPORTED", nil, "", userID, role, "Conversation reported for admin review.")
	var admins []models.User
	config.DB.Select("id").Where("role = ? AND is_active = ?", models.RoleAdmin, true).Find(&admins)
	for _, a := range admins {
		n := models.Notification{
			UserID:    a.ID,
			ProjectID: &project.ID,
			Type:      "CHAT_REPORTED",
			Title:     "Reported conversation requires review",
			Body:      truncateRunes(reason, 120),
			Link:      "/admin",
		}
		if err := config.DB.Create(&n).Error; err == nil {
			services.DefaultNotificationBroker.Publish(n)
		}
	}
	return apperrors.WriteSuccess(c, fiber.StatusCreated, report, "Conversation reported to administrators.")
}

// ListAnnouncements returns read-only broadcast announcements for an authorized project.
func ListAnnouncements(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}
	var list []models.TenderAnnouncement
	if err := config.DB.Where("procurement_project_id = ?", project.ID).Order("created_at DESC, id DESC").Limit(50).Find(&list).Error; err != nil {
		return apperrors.Internal("Failed to load announcements.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, list, "Announcements retrieved.")
}

// CreateAnnouncement posts a landowner broadcast announcement to all joined contractors of a tender.
func CreateAnnouncement(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}
	var req struct {
		Title          string `json:"title"`
		Body           string `json:"body"`
		AllowQuestions *bool  `json:"allow_questions"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	title := strings.TrimSpace(req.Title)
	body := sanitizeChatBody(req.Body)
	if title == "" || body == "" {
		return apperrors.BadRequest("title and body are required.")
	}
	allowQ := true
	if req.AllowQuestions != nil {
		allowQ = *req.AllowQuestions
	}
	ann := models.TenderAnnouncement{
		ProcurementProjectID: project.ID,
		AuthorID:             userID,
		AuthorName:           resolveSubmitterUsername(config.DB, userID),
		Title:                title,
		Body:                 body,
		AllowQuestions:       allowQ,
	}
	if err := config.DB.Create(&ann).Error; err != nil {
		return apperrors.Internal("Failed to post announcement.", err)
	}
	var participants []models.ProjectParticipant
	config.DB.Select("user_id").Where("project_id = ?", project.ID).Find(&participants)
	for _, p := range participants {
		if p.UserID == userID {
			continue
		}
		n := models.Notification{
			UserID:    p.UserID,
			ProjectID: &project.ID,
			Type:      "TENDER_ANNOUNCEMENT",
			Title:     fmt.Sprintf("Announcement in %s", projectLabel(project)),
			Body:      truncateRunes(title+": "+body, 140),
			Link:      "/chat",
		}
		if err := config.DB.Create(&n).Error; err == nil {
			services.DefaultNotificationBroker.Publish(n)
		}
	}
	return apperrors.WriteSuccess(c, fiber.StatusCreated, ann, "Announcement posted.")
}

// Quick replies CRUD
func ListQuickReplies(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	var rows []models.ChatQuickReply
	config.DB.Where("user_id = ?", userID).Order("id ASC").Find(&rows)
	return apperrors.WriteSuccess(c, fiber.StatusOK, rows, "Quick replies retrieved.")
}

func CreateQuickReply(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	var req struct {
		Label string `json:"label"`
		Body  string `json:"body"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	label := strings.TrimSpace(req.Label)
	body := sanitizeChatBody(req.Body)
	if label == "" || body == "" {
		return apperrors.BadRequest("label and body are required.")
	}
	qr := models.ChatQuickReply{UserID: userID, Label: label, Body: body}
	if err := config.DB.Create(&qr).Error; err != nil {
		return apperrors.Internal("Failed to save quick reply.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusCreated, qr, "Quick reply saved.")
}

func DeleteQuickReply(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	config.DB.Where("id = ? AND user_id = ?", uint(id), userID).Delete(&models.ChatQuickReply{})
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": id}, "Quick reply deleted.")
}

// Notification preferences
func GetNotificationPreferences(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	pref := models.NotificationPreference{UserID: userID, InAppChat: true, InAppTender: true, EmailDigest: false}
	config.DB.Where("user_id = ?", userID).First(&pref)
	return apperrors.WriteSuccess(c, fiber.StatusOK, pref, "Preferences retrieved.")
}

func UpdateNotificationPreferences(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	var req struct {
		InAppChat   *bool `json:"in_app_chat"`
		InAppTender *bool `json:"in_app_tender"`
		EmailDigest *bool `json:"email_digest"`
	}
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	pref := models.NotificationPreference{UserID: userID, InAppChat: true, InAppTender: true, EmailDigest: false}
	config.DB.Where("user_id = ?", userID).First(&pref)
	if req.InAppChat != nil {
		pref.InAppChat = *req.InAppChat
	}
	if req.InAppTender != nil {
		pref.InAppTender = *req.InAppTender
	}
	if req.EmailDigest != nil {
		pref.EmailDigest = *req.EmailDigest
	}
	pref.UserID = userID
	pref.UpdatedAt = time.Now().UTC()
	if err := config.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"in_app_chat", "in_app_tender", "email_digest", "updated_at"}),
	}).Create(&pref).Error; err != nil {
		return apperrors.Internal("Failed to save preferences.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, pref, "Preferences updated.")
}

// Admin read-only access to reported threads
func AdminListChatReports(c *fiber.Ctx) error {
	var reports []models.ChatReport
	if err := config.DB.Order("created_at DESC, id DESC").Limit(100).Find(&reports).Error; err != nil {
		return apperrors.Internal("Failed to load reports.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, reports, "Chat reports retrieved.")
}

func AdminReadReportedChatMessages(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	var report models.ChatReport
	if err := config.DB.First(&report, uint(id)).Error; err != nil {
		return apperrors.NotFound("Report not found.")
	}
	var msgs []models.ChatMessage
	if err := config.DB.Preload("Attachments").
		Where("procurement_project_id = ? AND contractor_id = ?", report.ProcurementProjectID, report.ContractorID).
		Order("id ASC").Limit(200).Find(&msgs).Error; err != nil {
		return apperrors.Internal("Failed to load reported thread.", err)
	}
	adminID, adminRole := currentActor(c)
	RecordProjectActivity(config.DB, report.ProcurementProjectID, "ADMIN_VIEWED_REPORT", nil, "", adminID, adminRole, fmt.Sprintf("Admin inspected reported chat #%d (read-only).", report.ID))
	return apperrors.WriteSuccess(c, fiber.StatusOK, msgs, "Reported messages retrieved.")
}
