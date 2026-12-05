package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/routes"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/joho/godotenv"
)

func loadEnv() {
	candidates := []string{
		".env",
		"backend/.env",
		"../.env",
		"../../.env",
	}

	if _, callerFile, _, ok := runtime.Caller(0); ok {
		serverDir := filepath.Dir(callerFile)
		candidates = append(candidates,
			filepath.Join(serverDir, "..", "..", ".env"),       // BuildBid/backend/.env
			filepath.Join(serverDir, "..", "..", "..", ".env"), // BuildBid/.env
		)
	}

	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			if err := godotenv.Load(path); err == nil {
				log.Printf("Loaded environment variables from %s", path)
				return
			}
		}
	}

	log.Println("No .env file loaded; using system environment variables")
}

func main() {
	loadEnv()

	config.ConnectDatabase()

	app := fiber.New(fiber.Config{
		AppName:   "BuildBid API",
		BodyLimit: 25 * 1024 * 1024, // 25 MB max upload size
	})

	app.Use(recover.New())
	app.Use(logger.New())

	routes.SetupRoutes(app)

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	log.Printf("BuildBid server listening on :%s", port)
	if err := app.Listen(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}