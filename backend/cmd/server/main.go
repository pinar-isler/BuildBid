package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/routes"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/etag"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/google/uuid"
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
			filepath.Join(serverDir, "..", "..", ".env"),
			filepath.Join(serverDir, "..", "..", "..", ".env"),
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

func errorHandler(c *fiber.Ctx, err error) error {
	reqID, _ := c.Locals("request_id").(string)
	if reqID == "" {
		reqID = uuid.NewString()
		c.Set("X-Request-ID", reqID)
	}

	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		if appErr.Err != nil {
			log.Printf("[req_id=%s] [%s] %s: %v", reqID, appErr.Code, appErr.Message, appErr.Err)
		}
		return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
			Error: apperrors.ErrorBody{
				Code:      appErr.Code,
				Message:   appErr.Message,
				Details:   appErr.Details,
				RequestID: reqID,
			},
		})
	}

	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		code := apperrors.CodeValidationFailed
		switch fiberErr.Code {
		case fiber.StatusRequestEntityTooLarge:
			code = apperrors.CodeFileTooLarge
		case fiber.StatusUnsupportedMediaType:
			code = apperrors.CodeFileTypeNotAllowed
		case fiber.StatusUnauthorized:
			code = apperrors.CodeAuthUnauthorized
		case fiber.StatusForbidden:
			code = apperrors.CodeAuthForbidden
		case fiber.StatusNotFound:
			code = apperrors.CodeNotFound
		case fiber.StatusConflict:
			code = apperrors.CodeConflict
		case fiber.StatusTooManyRequests:
			code = apperrors.CodeRateLimited
		case fiber.StatusInternalServerError:
			code = apperrors.CodeInternalError
		}
		msg := strings.TrimSpace(fiberErr.Message)
		if msg == "" || fiberErr.Code >= 500 {
			msg = messages.ErrInternal
		}
		if fiberErr.Code >= 500 {
			log.Printf("[req_id=%s] [%s] fiber error (%d): %v", reqID, code, fiberErr.Code, err)
		}
		return c.Status(fiberErr.Code).JSON(apperrors.ErrorEnvelope{
			Error: apperrors.ErrorBody{
				Code:      code,
				Message:   msg,
				RequestID: reqID,
			},
		})
	}

	log.Printf("[req_id=%s] [%s] unhandled error: %v", reqID, apperrors.CodeInternalError, err)
	return c.Status(fiber.StatusInternalServerError).JSON(apperrors.ErrorEnvelope{
		Error: apperrors.ErrorBody{
			Code:      apperrors.CodeInternalError,
			Message:   messages.ErrInternal,
			RequestID: reqID,
		},
	})
}

func main() {
	loadEnv()

	if _, err := services.GetJWTSecret(); err != nil {
		log.Fatalf("Startup failed: %v", err)
	}
	if err := services.ValidateDeploymentConfig(); err != nil {
		log.Fatalf("Startup failed: %v", err)
	}
	if err := services.ValidateSMTPConfig(); err != nil {
		log.Fatalf("Startup failed: %v", err)
	}
	if err := services.ValidateAIProviderConfig(); err != nil {
		log.Printf("Startup notice: AI extraction provider not active (%v). Manual entry and CSV uploads remain available.", err)
	}

	config.ConnectDatabase()
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("SKIP_STARTUP_MIGRATIONS")), "true") {
		services.MigrateExtractionCache(config.DB)
		services.SeedInitialAdmin(config.DB)
		services.SeedSampleTenders(config.DB)
	}

	app := fiber.New(fiber.Config{
		AppName:      "BuildBid API",
		BodyLimit:    25 * 1024 * 1024,
		ReadTimeout:  120 * time.Second,
		IdleTimeout:  60 * time.Second,
		WriteTimeout: 0, // Keep 0 so SSE notification streams stay open; handlers enforce their own context timeouts.
		ErrorHandler: errorHandler,
	})

	app.Use(compress.New(compress.Config{
		Level: compress.LevelBestSpeed,
		Next: func(c *fiber.Ctx) bool {
			return strings.HasPrefix(c.Path(), "/api/v1/notifications/stream")
		},
	}))
	app.Use(etag.New(etag.Config{
		Next: func(c *fiber.Ctx) bool {
			return strings.HasPrefix(c.Path(), "/api/v1/notifications/stream")
		},
	}))

	app.Use(func(c *fiber.Ctx) error {
		reqID := strings.TrimSpace(c.Get("X-Request-ID"))
		if reqID == "" {
			reqID = uuid.NewString()
		}
		c.Locals("request_id", reqID)
		c.Set("X-Request-ID", reqID)
		return c.Next()
	})
	app.Use(recover.New())
	app.Use(middleware.PerfLogger())
	app.Use(logger.New())

	routes.SetupRoutes(app)

	jobCtx, stopJob := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopJob()

	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()

		if _, err := services.ProcessTenderDeadlines(config.DB, time.Now().UTC()); err != nil {
			log.Printf("Tender deadline job error: %v", err)
		}

		for {
			select {
			case <-jobCtx.Done():
				return
			case <-ticker.C:
				if _, err := services.ProcessTenderDeadlines(config.DB, time.Now().UTC()); err != nil {
					log.Printf("Tender deadline job error: %v", err)
				}
			}
		}
	}()

	go func() {
		<-jobCtx.Done()
		_ = app.Shutdown()
	}()

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	log.Printf("BuildBid server listening on :%s", port)
	if err := app.Listen(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
