package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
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
	defaultChatPageLimit       = 50
	maxChatPageLimit           = 100
	maxChatBodyRunes           = 2000
	chatRateLimitWindow        = 10 * time.Second
	defaultChatRateLimitMaxMsg = 15
)

type ChatThreadSummary struct {
	ProjectID     uint       `json:"project_id"`
	ProjectCode   string     `json:"project_code"`
	ProjectTitle  string     `json:"project_title"`
	ProjectStatus string     `json:"project_status,omitempty"`
	ContractorID  uint       `json:"contractor_id"`
	PeerName      string     `json:"peer_name"`
	PeerRole      string     `json:"peer_role"`
	LastMessage   string     `json:"last_message,omitempty"`
	LastAt        *time.Time `json:"last_at,omitempty"`
	UnreadCount   int64      `json:"unread_count"`
	IsArchived    bool       `json:"is_archived"`
	IsMuted       bool       `json:"is_muted"`
}

// IsProjectArchived returns true when a tender is closed, awarded, cancelled, or deleted,
// making its conversations read-only and excluded from active chat counts.
func IsProjectArchived(p models.ProcurementProject) bool {
	if p.DeletedAt.Valid {
		return true
	}
	return isArchivedProjectStatus(p.Status)
}

func isArchivedProjectStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case models.ProjectStatusClosed, models.ProjectStatusAwarded, "ARCHIVED", "COMPLETED", "CANCELLED", "CANCELED":
		return true
	default:
		return false
	}
}

type SendChatMessageRequest struct {
	ContractorID uint   `json:"contractor_id"`
	Body         string `json:"body"`
	ClientID     string `json:"client_id"`
	ReplyToID    *uint  `json:"reply_to_id"`
	RefType      string `json:"ref_type"`
	RefID        *uint  `json:"ref_id"`
	RefLabel     string `json:"ref_label"`
}

type ArchiveChatThreadRequest struct {
	ContractorID uint `json:"contractor_id"`
	Archived     bool `json:"archived"`
}

type chatThreadKey struct {
	projectID    uint
	contractorID uint
}

type chatRateLimiter struct {
	mu      sync.Mutex
	buckets map[uint][]time.Time
	limit   int
	window  time.Duration
}

var defaultChatLimiter = &chatRateLimiter{
	buckets: make(map[uint][]time.Time),
	limit:   defaultChatRateLimitMaxMsg,
	window:  chatRateLimitWindow,
}

func (l *chatRateLimiter) Allow(userID uint, now time.Time) bool {
	if userID == 0 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-l.window)
	prev := l.buckets[userID]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.limit {
		l.buckets[userID] = kept
		return false
	}
	kept = append(kept, now)
	l.buckets[userID] = kept
	return true
}

func displayUserName(u models.User, fallback string) string {
	if company := strings.TrimSpace(u.CompanyName); company != "" {
		if full := strings.TrimSpace(u.FullName); full != "" {
			return full + " (" + company + ")"
		}
		return company
	}
	if full := strings.TrimSpace(u.FullName); full != "" {
		return full
	}
	if email := strings.TrimSpace(u.Email); email != "" {
		return email
	}
	return fallback
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes]) + "..."
}

func loadLastMessagesByThread(db *gorm.DB, projectIDs []uint, contractorID uint) map[chatThreadKey]models.ChatMessage {
	out := make(map[chatThreadKey]models.ChatMessage)
	if db == nil || len(projectIDs) == 0 {
		return out
	}

	var lastMsgs []models.ChatMessage
	if contractorID != 0 {
		if err := db.Raw(`
			SELECT m.* FROM chat_messages AS m
			JOIN (
				SELECT MAX(id) AS max_id FROM chat_messages
				WHERE procurement_project_id IN ? AND contractor_id = ?
				GROUP BY procurement_project_id, contractor_id
			) lm ON lm.max_id = m.id
		`, projectIDs, contractorID).Scan(&lastMsgs).Error; err != nil {
			return out
		}
	} else {
		if err := db.Raw(`
			SELECT m.* FROM chat_messages AS m
			JOIN (
				SELECT MAX(id) AS max_id FROM chat_messages
				WHERE procurement_project_id IN ?
				GROUP BY procurement_project_id, contractor_id
			) lm ON lm.max_id = m.id
		`, projectIDs).Scan(&lastMsgs).Error; err != nil {
			return out
		}
	}
	for _, m := range lastMsgs {
		out[chatThreadKey{projectID: m.ProcurementProjectID, contractorID: m.ContractorID}] = m
	}
	return out
}

func loadUnreadCountsByThread(db *gorm.DB, readerID uint, projectIDs []uint, contractorID uint) map[chatThreadKey]int64 {
	out := make(map[chatThreadKey]int64)
	if db == nil || readerID == 0 || len(projectIDs) == 0 {
		return out
	}

	type row struct {
		ProcurementProjectID uint  `gorm:"column:procurement_project_id"`
		ContractorID         uint  `gorm:"column:contractor_id"`
		UnreadCount          int64 `gorm:"column:unread_count"`
	}
	var rows []row
	q := db.Table("chat_messages AS m").
		Select("m.procurement_project_id, m.contractor_id, COUNT(*) AS unread_count").
		Joins("LEFT JOIN chat_read_states AS r ON r.procurement_project_id = m.procurement_project_id AND r.contractor_id = m.contractor_id AND r.reader_id = ?", readerID).
		Where("m.procurement_project_id IN ? AND m.sender_id != ?", projectIDs, readerID).
		Where("r.chat_read_at IS NULL OR m.created_at > r.chat_read_at")
	if contractorID != 0 {
		q = q.Where("m.contractor_id = ?", contractorID)
	}
	if err := q.Group("m.procurement_project_id, m.contractor_id").Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		out[chatThreadKey{projectID: r.ProcurementProjectID, contractorID: r.ContractorID}] = r.UnreadCount
	}
	return out
}

func loadArchivedMapByThread(db *gorm.DB, readerID uint, projectIDs []uint, contractorID uint) map[chatThreadKey]bool {
	out := make(map[chatThreadKey]bool)
	if db == nil || readerID == 0 || len(projectIDs) == 0 {
		return out
	}
	var states []models.ChatReadState
	q := db.Where("reader_id = ? AND procurement_project_id IN ? AND is_archived = ?", readerID, projectIDs, true)
	if contractorID != 0 {
		q = q.Where("contractor_id = ?", contractorID)
	}
	if err := q.Find(&states).Error; err != nil {
		return out
	}
	for _, s := range states {
		out[chatThreadKey{projectID: s.ProcurementProjectID, contractorID: s.ContractorID}] = true
	}
	return out
}

func markThreadRead(db *gorm.DB, projectID, contractorID, readerID uint, readAt time.Time) {
	if db == nil || projectID == 0 || contractorID == 0 || readerID == 0 {
		return
	}
	state := models.ChatReadState{
		ProcurementProjectID: projectID,
		ContractorID:         contractorID,
		ReaderID:             readerID,
		ChatReadAt:           readAt,
	}
	_ = db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "procurement_project_id"},
			{Name: "contractor_id"},
			{Name: "reader_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{"chat_read_at"}),
	}).Create(&state).Error
}

func loadPrivateChatProject(db *gorm.DB, userID uint, role string, projectID uint) (*models.ProcurementProject, error) {
	var project models.ProcurementProject
	if err := db.First(&project, projectID).Error; err != nil {
		return nil, apperrors.NotFound(messages.ErrProjectNotFound)
	}

	switch role {
	case models.RoleLandowner:
		if project.OwnerID == nil || *project.OwnerID != userID {
			return nil, apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
		}
		return &project, nil
	case models.RoleContractor:
		var count int64
		if err := db.Model(&models.ProjectParticipant{}).
			Where("project_id = ? AND user_id = ?", projectID, userID).
			Count(&count).Error; err != nil {
			return nil, apperrors.Internal("Failed to verify tender membership.", err)
		}
		if count == 0 {
			return nil, apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
		}
		return &project, nil
	default:
		return nil, apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "Chats are private between landowner and contractor.")
	}
}

// ListChatThreads returns tender-scoped landowner-contractor conversations visible to the caller.
func ListChatThreads(c *fiber.Ctx) error {
	return listChatThreadsWithDB(config.DB.WithContext(c.UserContext()), c)
}

func listChatThreadsWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, role := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	scope := strings.ToLower(strings.TrimSpace(c.Query("scope")))
	matchesScope := func(archived bool) bool {
		switch scope {
		case "active":
			return !archived
		case "archived":
			return archived
		default:
			return true
		}
	}

	threads := make([]ChatThreadSummary, 0)

	if role == models.RoleContractor {
		var participants []models.ProjectParticipant
		if err := db.Where("user_id = ?", userID).Find(&participants).Error; err != nil {
			return apperrors.Internal("Failed to load joined tenders.", err)
		}
		if len(participants) == 0 {
			return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
		}

		projectIDs := make([]uint, 0, len(participants))
		for _, p := range participants {
			projectIDs = append(projectIDs, p.ProjectID)
		}

		var projects []models.ProcurementProject
		if err := db.Where("id IN ?", projectIDs).Order("created_at DESC").Find(&projects).Error; err != nil {
			return apperrors.Internal("Failed to load tenders.", err)
		}

		ownerIDs := make([]uint, 0, len(projects))
		for _, p := range projects {
			if p.OwnerID != nil && *p.OwnerID > 0 {
				ownerIDs = append(ownerIDs, *p.OwnerID)
			}
		}
		ownerMap := make(map[uint]models.User)
		if len(ownerIDs) > 0 {
			var owners []models.User
			if err := db.Select("id, full_name, company_name, email").Where("id IN ?", ownerIDs).Find(&owners).Error; err == nil {
				for _, o := range owners {
					ownerMap[o.ID] = o
				}
			}
		}

		lastMsgs := loadLastMessagesByThread(db, projectIDs, userID)
		unreadMap := loadUnreadCountsByThread(db, userID, projectIDs, userID)
		archivedMap := loadArchivedMapByThread(db, userID, projectIDs, userID)

		for _, p := range projects {
			peerName := "Tender Owner"
			if p.OwnerID != nil {
				if owner, ok := ownerMap[*p.OwnerID]; ok {
					peerName = displayUserName(owner, peerName)
				}
			}

			key := chatThreadKey{projectID: p.ID, contractorID: userID}
			archived := IsProjectArchived(p) || archivedMap[key]
			if !matchesScope(archived) {
				continue
			}
			var unread int64
			if !archived {
				unread = unreadMap[key]
			}
			var lastBody string
			var lastAt *time.Time
			if lastMsg, ok := lastMsgs[key]; ok {
				lastBody = lastMsg.Body
				t := lastMsg.CreatedAt
				lastAt = &t
			}

			threads = append(threads, ChatThreadSummary{
				ProjectID:     p.ID,
				ProjectCode:   p.ProjectID,
				ProjectTitle:  p.Title,
				ProjectStatus: p.Status,
				ContractorID:  userID,
				PeerName:      peerName,
				PeerRole:      models.RoleLandowner,
				LastMessage:   lastBody,
				LastAt:        lastAt,
				UnreadCount:   unread,
				IsArchived:    archived,
			})
		}

		return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
	}

	if role != models.RoleContractor && role != models.RoleLandowner {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "Chats are private between landowner and contractor.")
	}

	// Landowner: list joined contractors and their archive state in a single joined query.
	type participantUserRow struct {
		ProjectID     uint
		ProjectCode   string
		ProjectTitle  string
		ProjectStatus string
		UserID        uint
		FullName      string
		CompanyName   string
		Email         string
		IsArchived    bool
	}
	var partRows []participantUserRow
	if err := db.Table("procurement_projects AS p").
		Select("p.id AS project_id, p.project_id AS project_code, p.title AS project_title, p.status AS project_status, pp.user_id, u.full_name, u.company_name, u.email, COALESCE(crs.is_archived, FALSE) AS is_archived").
		Joins("JOIN project_participants AS pp ON pp.project_id = p.id").
		Joins("JOIN users AS u ON u.id = pp.user_id AND u.deleted_at IS NULL").
		Joins("LEFT JOIN chat_read_states AS crs ON crs.procurement_project_id = p.id AND crs.contractor_id = pp.user_id AND crs.reader_id = ?", userID).
		Where("p.owner_id = ? AND p.deleted_at IS NULL AND UPPER(u.role) <> ?", userID, models.RoleLandowner).
		Order("pp.joined_at DESC").
		Scan(&partRows).Error; err != nil {
		return apperrors.Internal("Failed to load tender conversations.", err)
	}
	if len(partRows) == 0 {
		return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
	}

	projectIDSeen := make(map[uint]bool, len(partRows))
	projectIDs := make([]uint, 0, len(partRows))
	for _, pr := range partRows {
		if !projectIDSeen[pr.ProjectID] {
			projectIDSeen[pr.ProjectID] = true
			projectIDs = append(projectIDs, pr.ProjectID)
		}
	}

	var (
		lastMsgs  map[chatThreadKey]models.ChatMessage
		unreadMap map[chatThreadKey]int64
	)
	if db.Dialector.Name() == "sqlite" {
		lastMsgs = loadLastMessagesByThread(db, projectIDs, 0)
		unreadMap = loadUnreadCountsByThread(db, userID, projectIDs, 0)
	} else {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			lastMsgs = loadLastMessagesByThread(db, projectIDs, 0)
		}()
		go func() {
			defer wg.Done()
			unreadMap = loadUnreadCountsByThread(db, userID, projectIDs, 0)
		}()
		wg.Wait()
	}

	for _, part := range partRows {
		peerName := displayUserName(models.User{
			FullName:    part.FullName,
			CompanyName: part.CompanyName,
			Email:       part.Email,
		}, "Contractor")

		key := chatThreadKey{projectID: part.ProjectID, contractorID: part.UserID}
		archived := isArchivedProjectStatus(part.ProjectStatus) || part.IsArchived
		if !matchesScope(archived) {
			continue
		}
		var unread int64
		if !archived {
			unread = unreadMap[key]
		}
		var lastBody string
		var lastAt *time.Time
		if lastMsg, ok := lastMsgs[key]; ok {
			lastBody = truncateRunes(lastMsg.Body, 120)
			t := lastMsg.CreatedAt
			lastAt = &t
		}

		threads = append(threads, ChatThreadSummary{
			ProjectID:     part.ProjectID,
			ProjectCode:   part.ProjectCode,
			ProjectTitle:  part.ProjectTitle,
			ProjectStatus: part.ProjectStatus,
			ContractorID:  part.UserID,
			PeerName:      peerName,
			PeerRole:      models.RoleContractor,
			LastMessage:   lastBody,
			LastAt:        lastAt,
			UnreadCount:   unread,
			IsArchived:    archived,
		})
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
}

// ListChatMessages returns the newest page of messages (or older via before_id) in chronological order.
func ListChatMessages(c *fiber.Ctx) error {
	return listChatMessagesWithDB(config.DB.WithContext(c.UserContext()), c)
}

func listChatMessagesWithDB(db *gorm.DB, c *fiber.Ctx) error {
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

	var contractorID uint
	if role == models.RoleContractor {
		contractorID = userID
	} else {
		parsedCID, cidErr := strconv.ParseUint(strings.TrimSpace(c.Query("contractor_id")), 10, 64)
		if cidErr != nil || parsedCID == 0 {
			return apperrors.BadRequest("contractor_id query parameter is required.")
		}
		var participantCount int64
		if err := db.Model(&models.ProjectParticipant{}).
			Where("project_id = ? AND user_id = ?", project.ID, uint(parsedCID)).
			Count(&participantCount).Error; err != nil {
			return apperrors.Internal("Failed to verify contractor participant.", err)
		}
		if participantCount == 0 {
			return apperrors.BadRequest("Selected contractor has not joined this tender.")
		}
		contractorID = uint(parsedCID)
	}

	limit := defaultChatPageLimit
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, lErr := strconv.Atoi(rawLimit); lErr == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > maxChatPageLimit {
		limit = maxChatPageLimit
	}

	var beforeID uint64
	if rawBefore := strings.TrimSpace(c.Query("before_id")); rawBefore != "" {
		parsed, bErr := strconv.ParseUint(rawBefore, 10, 64)
		if bErr != nil {
			return apperrors.BadRequest("before_id must be a positive integer.")
		}
		beforeID = parsed
	}

	q := db.Preload("Attachments").Where("procurement_project_id = ? AND contractor_id = ?", project.ID, contractorID)
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}

	var msgs []models.ChatMessage
	if err := q.Order("id DESC").Limit(limit).Find(&msgs).Error; err != nil {
		return apperrors.Internal("Failed to load chat messages.", err)
	}

	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}

	markThreadRead(db, project.ID, contractorID, userID, db.NowFunc())

	return apperrors.WriteSuccess(c, fiber.StatusOK, msgs, "Chat messages retrieved.")
}

// SendChatMessage persists a new message in a tender-contractor conversation and notifies the other party.
func SendChatMessage(c *fiber.Ctx) error {
	return sendChatMessageWithDB(config.DB.WithContext(c.UserContext()), c)
}

func sendChatMessageWithDB(db *gorm.DB, c *fiber.Ctx) error {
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
		return apperrors.New(fiber.StatusTooManyRequests, apperrors.CodeRateLimited, "Too many chat messages sent. Please wait a moment and try again.")
	}

	var req SendChatMessageRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	body := sanitizeChatBody(req.Body)
	if body == "" {
		return apperrors.BadRequest("Message body cannot be empty.")
	}
	if utf8.RuneCountInString(body) > maxChatBodyRunes {
		return apperrors.BadRequest("Message body exceeds 2000 characters.")
	}

	var contractorID uint
	if role == models.RoleContractor {
		contractorID = userID
	} else {
		if req.ContractorID == 0 {
			return apperrors.BadRequest("contractor_id is required.")
		}
		var participantCount int64
		if err := db.Model(&models.ProjectParticipant{}).
			Where("project_id = ? AND user_id = ?", project.ID, req.ContractorID).
			Count(&participantCount).Error; err != nil {
			return apperrors.Internal("Failed to verify contractor participant.", err)
		}
		if participantCount == 0 {
			return apperrors.BadRequest("Selected contractor has not joined this tender.")
		}
		contractorID = req.ContractorID
	}

	clientID := strings.TrimSpace(req.ClientID)
	if len(clientID) > 80 {
		clientID = clientID[:80]
	}
	if clientID != "" {
		var existing models.ChatMessage
		if err := db.Preload("Attachments").
			Where("procurement_project_id = ? AND contractor_id = ? AND sender_id = ? AND client_id = ?", project.ID, contractorID, userID, clientID).
			First(&existing).Error; err == nil {
			return apperrors.WriteSuccess(c, fiber.StatusOK, existing, "Message already sent.")
		}
	}

	if req.ReplyToID != nil && *req.ReplyToID > 0 {
		var parentCount int64
		db.Model(&models.ChatMessage{}).
			Where("id = ? AND procurement_project_id = ? AND contractor_id = ?", *req.ReplyToID, project.ID, contractorID).
			Count(&parentCount)
		if parentCount == 0 {
			req.ReplyToID = nil
		}
	}

	senderName := resolveSubmitterUsername(db, userID)
	if senderName == "" {
		senderName = role
	}

	var recipientID uint
	if role == models.RoleContractor {
		if project.OwnerID != nil && *project.OwnerID != 0 && *project.OwnerID != userID {
			recipientID = *project.OwnerID
		}
	} else if contractorID != userID {
		recipientID = contractorID
	}

	var msg models.ChatMessage
	var createdNotif *models.Notification

	txErr := db.Transaction(func(tx *gorm.DB) error {
		msg = models.ChatMessage{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorID,
			SenderID:             userID,
			SenderName:           senderName,
			SenderRole:           role,
			Body:                 body,
			ClientID:             clientID,
			ReplyToID:            req.ReplyToID,
			RefType:              strings.TrimSpace(req.RefType),
			RefID:                req.RefID,
			RefLabel:             truncateRunes(strings.TrimSpace(req.RefLabel), 200),
		}
		if err := tx.Create(&msg).Error; err != nil {
			return err
		}

		markThreadRead(tx, project.ID, contractorID, userID, msg.CreatedAt)

		if recipientID != 0 && !isThreadMutedOrDisabled(tx, project.ID, contractorID, recipientID) {
			n := models.Notification{
				UserID:    recipientID,
				ProjectID: &project.ID,
				Type:      "CHAT_MESSAGE",
				Title:     fmt.Sprintf("New message in %s", projectLabel(project)),
				Body:      fmt.Sprintf("%s: %s", senderName, truncateRunes(body, 120)),
				Link:      "/chat",
				IsRead:    false,
			}
			if err := tx.Create(&n).Error; err != nil {
				return err
			}
			createdNotif = &n
		}
		return nil
	})
	if txErr != nil {
		return apperrors.Internal("Failed to send message.", txErr)
	}

	if createdNotif != nil {
		services.DefaultNotificationBroker.Publish(*createdNotif)
	}
	services.DefaultNotificationBroker.PublishEvent(userID, "chat.message", msg)
	if recipientID != 0 {
		services.DefaultNotificationBroker.PublishEvent(recipientID, "chat.message", msg)
	}

	return apperrors.WriteSuccess(c, fiber.StatusCreated, msg, "Message sent.")
}

func resolveThreadContractorID(db *gorm.DB, project *models.ProcurementProject, userID uint, role string, candidateID uint) (uint, error) {
	if role == models.RoleContractor {
		return userID, nil
	}
	if candidateID == 0 {
		return 0, apperrors.BadRequest("contractor_id is required.")
	}
	var participantCount int64
	if err := db.Model(&models.ProjectParticipant{}).
		Where("project_id = ? AND user_id = ?", project.ID, candidateID).
		Count(&participantCount).Error; err != nil {
		return 0, apperrors.Internal("Failed to verify contractor participant.", err)
	}
	if participantCount == 0 {
		return 0, apperrors.BadRequest("Selected contractor has not joined this tender.")
	}
	return candidateID, nil
}

// ArchiveChatThread marks a private tender-contractor thread as archived or active for the caller.
func ArchiveChatThread(c *fiber.Ctx) error {
	return archiveChatThreadWithDB(config.DB, c)
}

func archiveChatThreadWithDB(db *gorm.DB, c *fiber.Ctx) error {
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

	var req ArchiveChatThreadRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	contractorID, err := resolveThreadContractorID(db, project, userID, role, req.ContractorID)
	if err != nil {
		return err
	}

	now := db.NowFunc()
	var archivedAt *time.Time
	if req.Archived {
		archivedAt = &now
	}

	state := models.ChatReadState{
		ProcurementProjectID: project.ID,
		ContractorID:         contractorID,
		ReaderID:             userID,
		ChatReadAt:           now,
		IsArchived:           req.Archived,
		ArchivedAt:           archivedAt,
	}
	if err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "procurement_project_id"},
			{Name: "contractor_id"},
			{Name: "reader_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{"is_archived", "archived_at"}),
	}).Create(&state).Error; err != nil {
		return apperrors.Internal("Failed to update chat archive state.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"project_id":    project.ID,
		"contractor_id": contractorID,
		"is_archived":   req.Archived,
	}, "Chat archive state updated.")
}

// DeleteChatThread permanently deletes all messages and read states in a private tender-contractor thread.
func DeleteChatThread(c *fiber.Ctx) error {
	return deleteChatThreadWithDB(config.DB, c)
}

func deleteChatThreadWithDB(db *gorm.DB, c *fiber.Ctx) error {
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

	var candidateCID uint
	if rawCID := strings.TrimSpace(c.Query("contractor_id")); rawCID != "" {
		parsed, pErr := strconv.ParseUint(rawCID, 10, 64)
		if pErr != nil {
			return apperrors.BadRequest("contractor_id must be a positive integer.")
		}
		candidateCID = uint(parsed)
	}

	contractorID, err := resolveThreadContractorID(db, project, userID, role, candidateCID)
	if err != nil {
		return err
	}

	if txErr := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("procurement_project_id = ? AND contractor_id = ?", project.ID, contractorID).
			Delete(&models.ChatMessage{}).Error; err != nil {
			return err
		}
		return tx.Where("procurement_project_id = ? AND contractor_id = ?", project.ID, contractorID).
			Delete(&models.ChatReadState{}).Error
	}); txErr != nil {
		return apperrors.Internal("Failed to delete chat conversation.", txErr)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"project_id":    project.ID,
		"contractor_id": contractorID,
	}, "Chat conversation deleted.")
}

// MarkChatThreadRead updates the caller's read cursor for a private tender-contractor thread.
func MarkChatThreadRead(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	project, err := loadPrivateChatProject(config.DB, userID, role, uint(projectID))
	if err != nil {
		return err
	}

	contractorID := userID
	if role == models.RoleLandowner {
		rawCID := strings.TrimSpace(c.Query("contractor_id"))
		if rawCID != "" {
			if cid, err := strconv.ParseUint(rawCID, 10, 64); err == nil && cid > 0 {
				contractorID = uint(cid)
			}
		}
	}
	if contractorID > 0 {
		markThreadRead(config.DB, project.ID, contractorID, userID, time.Now().UTC())
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"project_id": project.ID}, "Chat thread marked as read.")
}
