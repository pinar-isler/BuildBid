package routes

import (
	"buildbid/backend/internal/handlers"

	"github.com/gofiber/fiber/v2"
	"github.com/gin-gonic/gin"
)

func SetupRoutes(app *fiber.App) {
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
	projects.Get("/:id", handlers.GetProjectByID)
	projects.Post("/:projectId/boq-items", handlers.CreateBOQItem)
	projects.Get("/:projectId/boq-items", handlers.GetBOQItemsByProject)
	projects.Post("/:projectId/quotations", handlers.CreateQuotation)
	projects.Get("/:projectId/quotations", handlers.GetQuotationsByProject)
	projects.Get("/:projectId/comparison-matrix", handlers.GetComparisonMatrix)

	api.Get("/quotations/:id", handlers.GetQuotationByID)
	api.Post("/quotations/:id/reconcile", handlers.RunReconciliation)
	api.Patch("/reconciliations/:id", handlers.VerifyReconciliation)
}
func corsMiddleware() gin.HandlerFunc { // or http.Handler / Fiber middleware depending on router
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "http://localhost:3000")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}
