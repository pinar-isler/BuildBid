package routes

import (
	"log"
	"os"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/handlers"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

func buildAllowedCORSOrigins(rawEnv string) string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 6)
	add := func(o string) {
		norm := strings.TrimRight(strings.TrimSpace(o), "/")
		if norm == "" || norm == "*" {
			return
		}
		key := strings.ToLower(norm)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, norm)
	}
	for _, part := range strings.Split(rawEnv, ",") {
		add(part)
	}
	// Always allow the known local dev and production Vercel origins so a stale
	// shell environment variable cannot lock out the deployed frontend.
	add("http://localhost:3000")
	add("https://build-bid-rho.vercel.app")
	add("https://build-bid-buidlbid.vercel.app")
	return strings.Join(out, ",")
}

func SetupRoutes(app *fiber.App) {
	corsOrigin := buildAllowedCORSOrigins(os.Getenv("CORS_ORIGIN"))
	log.Printf("[CORS] AllowOrigins=%s", corsOrigin)

	app.Use(cors.New(cors.Config{
		AllowOrigins:     corsOrigin,
		AllowCredentials: true,
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization, X-Request-ID",
		AllowMethods:     "GET, POST, PUT, PATCH, DELETE, OPTIONS",
	}))

	app.Get("/health", func(c *fiber.Ctx) error {
		return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
			"status":  "ok",
			"service": "buildbid-backend",
		}, "Service healthy.")
	})

	api := app.Group("/api/v1")
	api.Get("/", func(c *fiber.Ctx) error {
		return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
			"service": "buildbid-api",
			"version": "v1",
		}, "BuildBid API v1 ready.")
	})

	authRateLimit := limiter.New(limiter.Config{
		Max:        20,
		Expiration: 1 * time.Minute,
		LimitReached: func(c *fiber.Ctx) error {
			return apperrors.New(fiber.StatusTooManyRequests, apperrors.CodeRateLimited, messages.ErrRateLimited)
		},
	})

	auth := api.Group("/auth")
	auth.Post("/signup", handlers.Signup)
	auth.Post("/signup/request-code", authRateLimit, handlers.SignupRequestCode)
	auth.Post("/signup/verify", authRateLimit, handlers.SignupVerifyCode)
	auth.Post("/login", authRateLimit, handlers.Login)
	auth.Post("/login/request-code", authRateLimit, handlers.LoginRequestCode)
	auth.Post("/login/verify", authRateLimit, handlers.LoginVerifyCode)
	auth.Post("/forgot-password/request-code", authRateLimit, handlers.ForgotPasswordRequestCode)
	auth.Post("/forgot-password/reset", authRateLimit, handlers.ForgotPasswordReset)
	auth.Post("/logout", handlers.Logout)
	auth.Get("/me", middleware.RequireAuth, handlers.Me)
	auth.Get("/upload-token", middleware.RequireAuth, handlers.GetUploadToken)
	auth.Patch("/profile", middleware.RequireAuth, handlers.UpdateProfile)
	auth.Post("/profile/logo", middleware.RequireAuth, handlers.UploadProfileLogo)
	auth.Delete("/profile/logo", middleware.RequireAuth, handlers.DeleteProfileLogo)
	auth.Post("/companies", middleware.RequireAuth, handlers.AddUserCompany)
	auth.Patch("/companies/:id/default", middleware.RequireAuth, handlers.SetDefaultUserCompany)
	auth.Delete("/companies/:id", middleware.RequireAuth, handlers.DeleteUserCompany)
	auth.Post("/change-password", middleware.RequireAuth, handlers.ChangePassword)
	auth.Post("/change-password-credentials", authRateLimit, handlers.ChangePasswordWithCredentials)

	protected := api.Group("/", middleware.RequireAuth)
	nh := handlers.NewNotificationHandler(config.DB)

	notifications := protected.Group("/notifications")
	notifications.Get("/", nh.List)
	notifications.Get("/stream", nh.Stream)
	notifications.Get("/unread-count", nh.GetUnreadCount)
	notifications.Get("/preferences", handlers.GetNotificationPreferences)
	notifications.Put("/preferences", handlers.UpdateNotificationPreferences)
	notifications.Patch("/read-all", nh.MarkAllRead)
	notifications.Patch("/:id/read", nh.MarkRead)

	projects := protected.Group("/projects")
	projects.Post("/", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.CreateProject)
	projects.Get("/", handlers.GetProjects)
	projects.Get("/feed", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.GetAvailableTendersFeed)
	projects.Get("/unread-summary", nh.GetProjectsUnreadSummary)
	projects.Get("/lookup/:code", handlers.LookupProjectByCode)
	projects.Post("/:id/join", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.JoinProject)
	projects.Post("/:id/watch", middleware.RequireRole(models.RoleContractor), handlers.WatchTender)
	projects.Delete("/:id/watch", middleware.RequireRole(models.RoleContractor), handlers.UnwatchTender)
	projects.Get("/:id/bid-template.csv", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.DownloadBidTemplateCSV)
	projects.Get("/:id/bid-draft", middleware.RequireRole(models.RoleContractor), handlers.GetBidDraft)
	projects.Put("/:id/bid-draft", middleware.RequireRole(models.RoleContractor), handlers.SaveBidDraft)
	projects.Post("/:id/bid-draft/submit", middleware.RequireRole(models.RoleContractor), handlers.SubmitBidDraft)
	projects.Post("/:id/notifications/read", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), nh.MarkProjectNotificationsRead)
	projects.Post("/:id/publish", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.PublishProject)
	projects.Patch("/:id/deadline", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.ExtendProjectDeadline)
	projects.Post("/:id/close", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.CloseProject)
	projects.Post("/:id/reopen", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.ReopenProject)
	projects.Post("/:id/award", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.AwardProject)
	projects.Get("/:id/events", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetProjectEvents)
	projects.Get("/:id", handlers.GetProjectByID)
	projects.Delete("/:id", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.DeleteProject)

	protected.Get("/my-bids", middleware.RequireRole(models.RoleContractor), handlers.GetMyBids)
	protected.Get("/contractor/watchlist", middleware.RequireRole(models.RoleContractor), handlers.ListWatchedTenders)
	protected.Post("/quotations/:id/withdraw", middleware.RequireRole(models.RoleContractor), handlers.WithdrawQuotation)
	protected.Get("/quotations/:id/receipt", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.GetQuotationReceipt)

	review := protected.Group("/review-queue", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin))
	review.Get("/", handlers.GetReviewQueue)
	review.Get("/summary", handlers.GetReviewQueueSummary)
	review.Post("/actions", handlers.PostReviewQueueActions)

	projects.Post("/:projectId/boq-items", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.CreateBOQItem)
	projects.Post("/:projectId/boq-items/upload", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.UploadBOQCSV)
	projects.Get("/:projectId/boq-items", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetBOQItemsByProject)

	projects.Post("/:projectId/quotations", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.CreateQuotation)
	projects.Post("/:projectId/quotations/upload", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.UploadQuotationFile)
	projects.Post("/:projectId/quotations/upload-batch", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.UploadQuotationBatch)
	projects.Get("/:projectId/quotations", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.GetQuotationsByProject)

	projects.Get("/:projectId/comparison-matrix", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetComparisonMatrix)
	projects.Post("/:projectId/smart-match", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.RunProjectSmartMatch)
	projects.Get("/:projectId/activity", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetProjectActivity)
	projects.Get("/:projectId/title-deed", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetTitleDeedByProject)
	projects.Get("/:projectId/title-deed/revisions", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetTitleDeedRevisions)
	projects.Post("/:projectId/title-deed", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.UpsertTitleDeedByProject)
	projects.Post("/:projectId/title-deed/upload", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.UploadTitleDeedFile)

	contractorInv := protected.Group("/contractor/inventory", middleware.RequireRole(models.RoleContractor))
	contractorInv.Get("/", handlers.ListContractorInventory)
	contractorInv.Post("/", handlers.CreateContractorInventoryItem)
	contractorInv.Post("/upload-csv", handlers.UploadContractorInventoryCSV)
	contractorInv.Post("/precheck", handlers.PrecheckQuotationAgainstInventory)
	contractorInv.Patch("/:id", handlers.UpdateContractorInventoryItem)
	contractorInv.Put("/:id", handlers.UpdateContractorInventoryItem)
	contractorInv.Delete("/:id", handlers.DeleteContractorInventoryItem)

	protected.Get("/quotations/:id", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.GetQuotationByID)
	protected.Get("/quotations/:id/document", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.DownloadQuotationDocument)
	protected.Delete("/quotations/:id", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.DeleteQuotation)
	protected.Get("/quotations/:id/reconciliations", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.GetReconciliationsByQuotation)
	protected.Post("/quotations/:id/reconcile", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.RunReconciliation)
	protected.Post("/quotations/:id/reconciliations/bulk", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.BulkVerifyReconciliations)
	protected.Patch("/reconciliations/:id", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.VerifyReconciliation)

	protected.Get("/chat/threads", handlers.ListChatThreads)
	protected.Get("/chat/attachments/:id", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.DownloadChatAttachment)
	protected.Get("/chat/quick-replies", handlers.ListQuickReplies)
	protected.Post("/chat/quick-replies", handlers.CreateQuickReply)
	protected.Delete("/chat/quick-replies/:id", handlers.DeleteQuickReply)
	projects.Get("/:projectId/chat/messages", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.ListChatMessages)
	projects.Get("/:projectId/chat/messages/search", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.SearchChatMessages)
	projects.Post("/:projectId/chat/messages", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.SendChatMessage)
	projects.Post("/:projectId/chat/messages/upload", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.UploadChatMessageWithAttachments)
	projects.Patch("/:projectId/chat/messages/:msgId", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.EditChatMessage)
	projects.Delete("/:projectId/chat/messages/:msgId", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.DeleteChatMessage)
	projects.Post("/:projectId/chat/typing", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.SendChatTyping)
	projects.Post("/:projectId/chat/read", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.MarkChatThreadRead)
	projects.Patch("/:projectId/chat/archive", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.ArchiveChatThread)
	projects.Patch("/:projectId/chat/mute", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.MuteChatThread)
	projects.Post("/:projectId/chat/report", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.ReportChatThread)
	projects.Delete("/:projectId/chat", middleware.RequireRole(models.RoleContractor, models.RoleLandowner), handlers.DeleteChatThread)
	projects.Get("/:projectId/announcements", middleware.RequireRole(models.RoleContractor, models.RoleLandowner, models.RoleAdmin), handlers.ListAnnouncements)
	projects.Post("/:projectId/announcements", middleware.RequireRole(models.RoleLandowner, models.RoleAdmin), handlers.CreateAnnouncement)

	admin := protected.Group("/admin", middleware.RequireRole(models.RoleAdmin))
	admin.Get("/users", handlers.AdminListUsers)
	admin.Patch("/users/:id/role", handlers.AdminUpdateUserRole)
	admin.Patch("/users/:id/status", handlers.AdminUpdateUserStatus)
	admin.Delete("/users/:id", handlers.AdminDeleteUser)
	admin.Get("/tenders", handlers.AdminListTenders)
	admin.Delete("/tenders/:id", handlers.AdminDeleteTender)
	admin.Get("/stats", handlers.AdminGetStats)
	admin.Get("/chat-reports", handlers.AdminListChatReports)
	admin.Get("/chat-reports/:id/messages", handlers.AdminReadReportedChatMessages)
}
