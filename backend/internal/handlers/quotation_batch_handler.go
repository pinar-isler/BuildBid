package handlers

import (
	"fmt"
	"strconv"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type BatchQuotationFileResult struct {
	Filename       string                  `json:"filename"`
	Cached         bool                    `json:"cached"`
	AutoReconciled bool                    `json:"auto_reconciled"`
	Quotation      *models.VendorQuotation `json:"quotation,omitempty"`
	Error          string                  `json:"error,omitempty"`
	Code           string                  `json:"code,omitempty"`
}

// UploadQuotationBatch validates and processes multiple quotation files in a single request.
func UploadQuotationBatch(c *fiber.Ctx) error {
	return uploadQuotationBatchWithDB(config.DB, c)
}

func uploadQuotationBatchWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	if appErr := enforceTenderAcceptsSubmissions(project, time.Now().UTC()); appErr != nil {
		return appErr
	}

	form, err := c.MultipartForm()
	if err != nil || form == nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	files := form.File["files"]
	if len(files) == 0 {
		files = form.File["file"]
	}
	if len(files) == 0 {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}
	if len(files) > defaultMaxBatchFiles {
		return apperrors.BadRequest(fmt.Sprintf("Batch upload supports at most %d files per request.", defaultMaxBatchFiles))
	}

	requestedVendor := c.FormValue("vendor_name")
	submissionDate := c.FormValue("submission_date")

	results := make([]BatchQuotationFileResult, 0, len(files))
	succeeded := 0
	failed := 0

	for _, fileHeader := range files {
		itemRes, appErr := processSingleQuotationUpload(
			c,
			db,
			project,
			userID,
			role,
			fileHeader,
			requestedVendor,
			submissionDate,
		)
		if appErr != nil {
			failed++
			results = append(results, BatchQuotationFileResult{
				Filename: fileHeader.Filename,
				Error:    appErr.Message,
				Code:     appErr.Code,
			})
			continue
		}
		succeeded++
		results = append(results, *itemRes)
	}

	if succeeded == 0 {
		firstErr := "All files in the batch failed validation."
		firstCode := apperrors.CodeValidationFailed
		if len(results) > 0 && results[0].Error != "" {
			firstErr = results[0].Error
			if results[0].Code != "" {
				firstCode = results[0].Code
			}
		}
		return apperrors.New(fiber.StatusUnprocessableEntity, firstCode, firstErr)
	}

	return apperrors.WriteSuccess(c, fiber.StatusCreated, fiber.Map{
		"total":     len(files),
		"succeeded": succeeded,
		"failed":    failed,
		"results":   results,
	}, fmt.Sprintf("Processed %d of %d quotation files.", succeeded, len(files)))
}
