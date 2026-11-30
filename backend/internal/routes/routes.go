package routes

import (
	"os"

	"buildbid/backend/internal/handlers"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func SetupRoutes(app *fiber.App) {
	corsOrigin := os.Getenv("CORS_ORIGIN")
	if corsOrigin == "" {
		corsOrigin = "http://localhost:3000"
	}

	app.Use(cors.New(cors.Config{
		AllowOrigins: corsOrigin,
		AllowHeaders: "Origin, Content-Type, Accept, Authorization",
		AllowMethods: "GET, POST, PUT, PATCH, DELETE, OPTIONS",
	}))

	app.Get("/health", func(c *fiber.Ctx) error {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"status":  "ok",
			"service": "buildbid-backend",
		})
	})

	api := app.Group("/api/v1")
	api.Get("/", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"message": "BuildBid API v1 ready",
		})
	})

	projects := api.Group("/projects")
	projects.Post("/", handlers.CreateProject)
	projects.Get("/", handlers.GetProjects)
	projects.Get("/lookup/:code", handlers.LookupProjectByCode)
	projects.Get("/:id", handlers.GetProjectByID)
	projects.Post("/:projectId/boq-items", handlers.CreateBOQItem)
	projects.Post("/:projectId/boq-items/upload", handlers.UploadBOQCSV)
	projects.Get("/:projectId/boq-items", handlers.GetBOQItemsByProject)
	projects.Post("/:projectId/quotations", handlers.CreateQuotation)
	projects.Post("/:projectId/quotations/upload", handlers.UploadQuotationFile)
	projects.Get("/:projectId/quotations", handlers.GetQuotationsByProject)
	projects.Get("/:projectId/comparison-matrix", handlers.GetComparisonMatrix)
	projects.Get("/:projectId/title-deed", handlers.GetTitleDeedByProject)
	projects.Post("/:projectId/title-deed", handlers.UpsertTitleDeedByProject)
	projects.Post("/:projectId/title-deed/upload", handlers.UploadTitleDeedFile)
	projects.Delete("/:id", handlers.DeleteProject)

	api.Get("/quotations/:id", handlers.GetQuotationByID)
	api.Get("/quotations/:id/reconciliations", handlers.GetReconciliationsByQuotation)
	api.Post("/quotations/:id/reconcile", handlers.RunReconciliation)
	api.Patch("/reconciliations/:id", handlers.VerifyReconciliation)
}