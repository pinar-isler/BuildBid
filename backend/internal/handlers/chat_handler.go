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
	ProjectID    uint       `json:"project_id"`
	ProjectCode  string     `json:"project_code"`
	ProjectTitle string     `json:"project_title"`
	ContractorID uint       `json:"contractor_id"`
	PeerName     string     `json:"peer_name"`
	PeerRole     string     `json:"peer_role"`
	LastMessage  string     `json:"last_message,omitempty"`
	LastAt       *time.Time `json:"last_at,omitempty"`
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

		for _, p := range projects {
			peerName := "Tender Owner"
			if p.OwnerID != nil {
				if owner, ok := ownerMap[*p.OwnerID]; ok {
					peerName = displayUserName(owner, peerName)
				}
			}

			var lastMsg models.ChatMessage
			var lastBody string
			var lastAt *time.Time
			if err := db.Where("procurement_project_id = ? AND contractor_id = ?", p.ID, userID).
				Order("created_at DESC, id DESC").First(&lastMsg).Error; err == nil {
				lastBody = lastMsg.Body
				t := lastMsg.CreatedAt
				lastAt = &t
			}

			threads = append(threads, ChatThreadSummary{
				ProjectID:    p.ID,
				ProjectCode:  p.ProjectID,
				ProjectTitle: p.Title,
				ContractorID: userID,
				PeerName:     peerName,
				PeerRole:     models.RoleLandowner,
				LastMessage:  lastBody,
				LastAt:       lastAt,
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
	if err := db.Select("id, full_name, company_name, email, role").Where("id IN ?", contractorIDs).Find(&contractors).Error; err == nil {
		for _, cUser := range contractors {
			contractorMap[cUser.ID] = cUser
		}
	}

	for _, part := range participants {
		p, ok := projectMap[part.ProjectID]
		if !ok {
			continue
		}
		cUser, hasUser := contractorMap[part.UserID]
		if hasUser && strings.EqualFold(cUser.Role, models.RoleLandowner) {
			continue
		}
		peerName := "Contractor"
		if hasUser {
			peerName = displayUserName(cUser, peerName)
		}

		var lastMsg models.ChatMessage
		var lastBody string
		var lastAt *time.Time
		if err := db.Where("procurement_project_id = ? AND contractor_id = ?", p.ID, part.UserID).
			Order("created_at DESC, id DESC").First(&lastMsg).Error; err == nil {
			lastBody = lastMsg.Body
			t := lastMsg.CreatedAt
			lastAt = &t
		}

		threads = append(threads, ChatThreadSummary{
			ProjectID:    p.ID,
			ProjectCode:  p.ProjectID,
			ProjectTitle: p.Title,
			ContractorID: part.UserID,
			PeerName:     peerName,
			PeerRole:     models.RoleContractor,
			LastMessage:  lastBody,
			LastAt:       lastAt,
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

	return apperrors.WriteSuccess(c, fiber.StatusCreated, msg, "Message sent.")
}
