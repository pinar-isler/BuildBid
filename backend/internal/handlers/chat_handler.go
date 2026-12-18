package handlers

import (
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type ChatThreadSummary struct {
	ProjectID     uint       `json:"project_id"`
	ProjectCode   string     `json:"project_code"`
	ProjectTitle  string     `json:"project_title"`
	ProjectStatus string     `json:"project_status"`
	IsArchived    bool       `json:"is_archived"`
	UnreadCount   int64      `json:"unread_count"`
	ContractorID  uint       `json:"contractor_id"`
	PeerName      string     `json:"peer_name"`
	PeerRole      string     `json:"peer_role"`
	PeerLogoURL   string     `json:"peer_logo_url,omitempty"`
	LastMessage   string     `json:"last_message,omitempty"`
	LastAt        *time.Time `json:"last_at,omitempty"`
}

func IsProjectArchived(p models.ProcurementProject) bool {
	if p.DeletedAt.Valid {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(p.Status)) {
	case "CLOSED", "ARCHIVED", "COMPLETED", "CANCELLED", "CANCELED":
		return true
	default:
		return false
	}
}

type chatThreadKey struct {
	ProjectID    uint
	ContractorID uint
}

// loadLastMessagesByThread fetches the latest chat message per (project_id, contractor_id) in a single query.
func loadLastMessagesByThread(db *gorm.DB, projectIDs []uint, contractorFilter uint) map[chatThreadKey]models.ChatMessage {
	out := make(map[chatThreadKey]models.ChatMessage)
	if len(projectIDs) == 0 {
		return out
	}

	type latestRow struct {
		MaxID uint `gorm:"column:max_id"`
	}
	q := db.Model(&models.ChatMessage{}).
		Select("MAX(id) AS max_id").
		Where("procurement_project_id IN ?", projectIDs)
	if contractorFilter > 0 {
		q = q.Where("contractor_id = ?", contractorFilter)
	}
	var maxRows []latestRow
	if err := q.Group("procurement_project_id, contractor_id").Scan(&maxRows).Error; err != nil || len(maxRows) == 0 {
		return out
	}
	ids := make([]uint, 0, len(maxRows))
	for _, r := range maxRows {
		if r.MaxID > 0 {
			ids = append(ids, r.MaxID)
		}
	}
	if len(ids) == 0 {
		return out
	}
	var msgs []models.ChatMessage
	if err := db.Where("id IN ?", ids).Find(&msgs).Error; err != nil {
		return out
	}
	for _, m := range msgs {
		out[chatThreadKey{ProjectID: m.ProcurementProjectID, ContractorID: m.ContractorID}] = m
	}
	return out
}

func loadUnreadChatCountsByProject(db *gorm.DB, userID uint, projectIDs []uint) map[uint]int64 {
	out := make(map[uint]int64)
	if userID == 0 || len(projectIDs) == 0 {
		return out
	}
	type countRow struct {
		ProjectID uint  `gorm:"column:project_id"`
		Count     int64 `gorm:"column:count"`
	}
	var rows []countRow
	if err := db.Model(&models.Notification{}).
		Select("project_id, COUNT(*) AS count").
		Where("user_id = ? AND type = ? AND is_read = ? AND project_id IN ?", userID, models.NotificationChatMessage, false, projectIDs).
		Group("project_id").
		Scan(&rows).Error; err == nil {
		for _, r := range rows {
			out[r.ProjectID] = r.Count
		}
	}
	return out
}

type SendChatMessageRequest struct {
	ContractorID uint   `json:"contractor_id"`
	Body         string `json:"body"`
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

// ListChatThreads returns tender-scoped landowner-contractor conversations visible to the caller.
func ListChatThreads(c *fiber.Ctx) error {
	return listChatThreadsWithDB(config.DB, c)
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
	seen := make(map[chatThreadKey]struct{})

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
			if err := db.Select("id, full_name, company_name, company_logo_url, email").Where("id IN ?", ownerIDs).Find(&owners).Error; err == nil {
				for _, o := range owners {
					ownerMap[o.ID] = o
				}
			}
		}

		lastMsgs := loadLastMessagesByThread(db, projectIDs, userID)
		unreadMap := loadUnreadChatCountsByProject(db, userID, projectIDs)

		for _, p := range projects {
			archived := IsProjectArchived(p)
			if !matchesScope(archived) {
				continue
			}
			key := chatThreadKey{ProjectID: p.ID, ContractorID: userID}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}

			peerName := "Tender Owner"
			peerLogo := ""
			if p.OwnerID != nil {
				if owner, ok := ownerMap[*p.OwnerID]; ok {
					peerName = displayUserName(owner, peerName)
					peerLogo = owner.CompanyLogoURL
				}
			}

			var lastBody string
			var lastAt *time.Time
			if lastMsg, ok := lastMsgs[key]; ok {
				lastBody = lastMsg.Body
				t := lastMsg.CreatedAt
				lastAt = &t
			}

			var unread int64
			if !archived {
				unread = unreadMap[p.ID]
			}

			threads = append(threads, ChatThreadSummary{
				ProjectID:     p.ID,
				ProjectCode:   p.ProjectID,
				ProjectTitle:  p.Title,
				ProjectStatus: p.Status,
				IsArchived:    archived,
				UnreadCount:   unread,
				ContractorID:  userID,
				PeerName:      peerName,
				PeerRole:      models.RoleLandowner,
				PeerLogoURL:   peerLogo,
				LastMessage:   lastBody,
				LastAt:        lastAt,
			})
		}

		return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
	}

	// Landowner or Admin: list joined contractors across owned tenders (or all tenders for Admin).
	var projects []models.ProcurementProject
	query := db.Order("created_at DESC")
	if role != models.RoleAdmin {
		query = query.Where("owner_id = ?", userID)
	}
	if err := query.Find(&projects).Error; err != nil {
		return apperrors.Internal("Failed to load tenders.", err)
	}
	if len(projects) == 0 {
		return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
	}

	projectMap := make(map[uint]models.ProcurementProject, len(projects))
	projectIDs := make([]uint, 0, len(projects))
	for _, p := range projects {
		projectMap[p.ID] = p
		projectIDs = append(projectIDs, p.ID)
	}

	var participants []models.ProjectParticipant
	if err := db.Where("project_id IN ?", projectIDs).Order("joined_at DESC").Find(&participants).Error; err != nil {
		return apperrors.Internal("Failed to load tender participants.", err)
	}

	contractorIDSet := make(map[uint]struct{})
	for _, part := range participants {
		contractorIDSet[part.UserID] = struct{}{}
	}
	if len(contractorIDSet) == 0 {
		return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
	}

	contractorIDs := make([]uint, 0, len(contractorIDSet))
	for cid := range contractorIDSet {
		contractorIDs = append(contractorIDs, cid)
	}
	var contractors []models.User
	contractorMap := make(map[uint]models.User)
	if err := db.Select("id, full_name, company_name, company_logo_url, email, role").Where("id IN ?", contractorIDs).Find(&contractors).Error; err == nil {
		for _, cUser := range contractors {
			contractorMap[cUser.ID] = cUser
		}
	}

	lastMsgs := loadLastMessagesByThread(db, projectIDs, 0)
	unreadMap := loadUnreadChatCountsByProject(db, userID, projectIDs)

	for _, part := range participants {
		p, ok := projectMap[part.ProjectID]
		if !ok {
			continue
		}
		archived := IsProjectArchived(p)
		if !matchesScope(archived) {
			continue
		}
		cUser, hasUser := contractorMap[part.UserID]
		if hasUser && strings.EqualFold(cUser.Role, models.RoleLandowner) {
			continue
		}
		key := chatThreadKey{ProjectID: p.ID, ContractorID: part.UserID}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		peerName := "Contractor"
		peerLogo := ""
		if hasUser {
			peerName = displayUserName(cUser, peerName)
			peerLogo = cUser.CompanyLogoURL
		}

		var lastBody string
		var lastAt *time.Time
		if lastMsg, ok := lastMsgs[key]; ok {
			lastBody = lastMsg.Body
			t := lastMsg.CreatedAt
			lastAt = &t
		}

		var unread int64
		if !archived {
			unread = unreadMap[p.ID]
		}

		threads = append(threads, ChatThreadSummary{
			ProjectID:     p.ID,
			ProjectCode:   p.ProjectID,
			ProjectTitle:  p.Title,
			ProjectStatus: p.Status,
			IsArchived:    archived,
			UnreadCount:   unread,
			ContractorID:  part.UserID,
			PeerName:      peerName,
			PeerRole:      models.RoleContractor,
			PeerLogoURL:   peerLogo,
			LastMessage:   lastBody,
			LastAt:        lastAt,
		})
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, threads, "Chat threads retrieved.")
}

// ListChatMessages returns messages for a tender-contractor conversation.
func ListChatMessages(c *fiber.Ctx) error {
	return listChatMessagesWithDB(config.DB, c)
}

func listChatMessagesWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	var contractorID uint
	if role == models.RoleContractor {
		contractorID = userID
	} else {
		parsedCID, cidErr := strconv.ParseUint(strings.TrimSpace(c.Query("contractor_id")), 10, 64)
		if cidErr != nil || parsedCID == 0 {
			return apperrors.BadRequest("contractor_id query parameter is required.")
		}
		contractorID = uint(parsedCID)
	}

	var msgs []models.ChatMessage
	if err := db.
		Where("procurement_project_id = ? AND contractor_id = ?", project.ID, contractorID).
		Order("created_at ASC, id ASC").
		Limit(200).
		Find(&msgs).Error; err != nil {
		return apperrors.Internal("Failed to load chat messages.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, msgs, "Chat messages retrieved.")
}

// SendChatMessage persists a new message in a tender-contractor conversation.
func SendChatMessage(c *fiber.Ctx) error {
	return sendChatMessageWithDB(config.DB, c)
}

func sendChatMessageWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}
	if IsProjectArchived(*project) {
		return apperrors.Conflict("This conversation is archived and read-only.")
	}

	var req SendChatMessageRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	body := strings.TrimSpace(req.Body)
	if body == "" {
		return apperrors.BadRequest("Message body cannot be empty.")
	}
	if len(body) > 2000 {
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

	senderName := resolveSubmitterUsername(db, userID)
	if senderName == "" {
		senderName = role
	}

	msg := models.ChatMessage{
		ProcurementProjectID: project.ID,
		ContractorID:         contractorID,
		SenderID:             userID,
		SenderName:           senderName,
		SenderRole:           role,
		Body:                 body,
	}
	if err := db.Create(&msg).Error; err != nil {
		return apperrors.Internal("Failed to send message.", err)
	}

	// Notify the recipient ONLY for active conversations.
	if !IsProjectArchived(*project) {
		var recipientID uint
		if role == models.RoleContractor {
			if project.OwnerID != nil && *project.OwnerID != userID {
				recipientID = *project.OwnerID
			}
		} else if contractorID != userID {
			recipientID = contractorID
		}
		if recipientID > 0 {
			pid := project.ID
			snippet := body
			if len(snippet) > 120 {
				snippet = snippet[:117] + "..."
			}
			notif := models.Notification{
				UserID:    recipientID,
				ProjectID: &pid,
				Type:      models.NotificationChatMessage,
				Title:     "New message in " + projectLabel(project),
				Body:      senderName + ": " + snippet,
				Link:      "/chat?project_id=" + strconv.FormatUint(uint64(project.ID), 10) + "&contractor_id=" + strconv.FormatUint(uint64(contractorID), 10),
				IsRead:    false,
			}
			if err := db.Create(&notif).Error; err == nil {
				services.DefaultNotificationBroker.Publish(notif)
			}
		}
	}

	return apperrors.WriteSuccess(c, fiber.StatusCreated, msg, "Message sent.")
}

// MarkChatThreadRead marks unread chat notifications for a project as read for the caller.
func MarkChatThreadRead(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil || projectID == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	now := time.Now().UTC()
	if err := config.DB.Model(&models.Notification{}).
		Where("user_id = ? AND project_id = ? AND type = ? AND is_read = ?", userID, uint(projectID), models.NotificationChatMessage, false).
		Updates(map[string]any{"is_read": true, "read_at": &now}).Error; err != nil {
		return apperrors.Internal("Failed to mark chat notifications as read.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"project_id": projectID}, "Chat notifications marked as read.")
}
