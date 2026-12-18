package handlers

import (
	"fmt"
	"io"
	"log"
	"math"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type ShareholderInput struct {
	FullName         string  `json:"full_name"`
	MaskedNationalID string  `json:"masked_national_id"`
	ShareFraction    string  `json:"share_fraction"`
	ComputedAreaM2   float64 `json:"computed_area_m2"`
}

type UpsertTitleDeedRequest struct {
	Province     string             `json:"province"`
	District     string             `json:"district"`
	Neighborhood string             `json:"neighborhood"`
	BlockNo      string             `json:"block_no"`
	ParcelNo     string             `json:"parcel_no"`
	SheetNo      string             `json:"sheet_no"`
	TotalAreaM2  float64            `json:"total_area_m2"`
	LandUseType  string             `json:"land_use_type"`
	Shareholders []ShareholderInput `json:"shareholders"`
}

func maskNationalID(raw string) string {
	return services.MaskNationalIDKVKK(raw)
}

func parseFractionArea(fraction string, totalArea float64) float64 {
	parts := strings.Split(strings.TrimSpace(fraction), "/")
	if len(parts) != 2 {
		return 0
	}
	num, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	den, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil || den <= 0 {
		return 0
	}
	return math.Round((totalArea*(num/den))*100) / 100
}

// GetTitleDeedByProject returns the title deed and shareholder equity records for a project.
func GetTitleDeedByProject(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var deed models.TitleDeedRecord
	if err := config.DB.
		Preload("ShareholderEquities").
		Where("procurement_project_id = ?", project.ID).
		First(&deed).Error; err != nil {
		return apperrors.NotFound("Title deed record not found for this tender.")
	}

	return c.Status(fiber.StatusOK).JSON(deed)
}

// UpsertTitleDeedByProject creates or updates the title deed and shareholder records for a project.
func UpsertTitleDeedByProject(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var req UpsertTitleDeedRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	if req.Province == "" || req.District == "" || req.BlockNo == "" || req.ParcelNo == "" || req.TotalAreaM2 <= 0 {
		return apperrors.BadRequest("province, district, block_no, parcel_no, and positive total_area_m2 are required.")
	}

	var saved models.TitleDeedRecord
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.TitleDeedRecord
		findErr := tx.Where("procurement_project_id = ?", project.ID).First(&existing).Error

		if findErr == nil {
			existing.Province = req.Province
			existing.District = req.District
			existing.Neighborhood = req.Neighborhood
			existing.BlockNo = req.BlockNo
			existing.ParcelNo = req.ParcelNo
			existing.SheetNo = req.SheetNo
			existing.TotalAreaM2 = req.TotalAreaM2
			existing.LandUseType = req.LandUseType
			if err := tx.Save(&existing).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("title_deed_record_id = ?", existing.ID).Delete(&models.ShareholderEquity{}).Error; err != nil {
				return err
			}
			saved = existing
		} else {
			saved = models.TitleDeedRecord{
				ProcurementProjectID: project.ID,
				TitleDeedID:          fmt.Sprintf("TAPU-P%d-%s-%s", project.ID, req.BlockNo, req.ParcelNo),
				Province:             req.Province,
				District:             req.District,
				Neighborhood:         req.Neighborhood,
				BlockNo:              req.BlockNo,
				ParcelNo:             req.ParcelNo,
				SheetNo:              req.SheetNo,
				TotalAreaM2:          req.TotalAreaM2,
				LandUseType:          req.LandUseType,
			}
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
		}

		if len(req.Shareholders) > 0 {
			equities := make([]models.ShareholderEquity, 0, len(req.Shareholders))
			for idx, sh := range req.Shareholders {
				area := sh.ComputedAreaM2
				if area <= 0 {
					area = parseFractionArea(sh.ShareFraction, req.TotalAreaM2)
				}
				equities = append(equities, models.ShareholderEquity{
					TitleDeedRecordID: saved.ID,
					ShareholderID:     fmt.Sprintf("SH-%d-%d", saved.ID, idx+1),
					FullName:          sh.FullName,
					MaskedNationalID:  maskNationalID(sh.MaskedNationalID),
					ShareFraction:     sh.ShareFraction,
					ComputedAreaM2:    area,
				})
			}
			if err := tx.Create(&equities).Error; err != nil {
				return err
			}
			saved.ShareholderEquities = equities
		}
		services.SanitizeTitleDeedRecord(&saved)

		return nil
	})

	if err != nil {
		return apperrors.Internal("Failed to save title deed record.", err)
	}

	return c.Status(fiber.StatusOK).JSON(saved)
}

func UploadTitleDeedFile(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	if fileHeader.Size <= 0 || fileHeader.Size > services.MaxUploadBytes {
		return apperrors.BadRequest("Uploaded file size is invalid or exceeds 25 MB limit.")
	}

	f, err := fileHeader.Open()
	if err != nil {
		return apperrors.Internal("Failed to open uploaded Tapu file.", err)
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(io.LimitReader(f, services.MaxUploadBytes+1))
	if err != nil {
		return apperrors.Internal("Failed to read uploaded Tapu file.", err)
	}
	if _, valErr := services.ValidateUpload(fileHeader.Filename, rawBytes, services.PurposeTitleDeed); valErr != nil {
		return valErr
	}

	validated, appErr := services.ValidateUpload(fileHeader.Filename, rawBytes, services.PurposeTitleDeed)
	if appErr != nil {
		return appErr
	}

	ext := strings.ToLower(validated.Extension)
	if ext == ".jpg" {
		ext = ".jpeg"
	}

	if !services.HasAIProviderConfigured() {
		return apperrors.New(fiber.StatusServiceUnavailable, apperrors.CodeExtractionUnavailable, "Document extraction service is currently unavailable. Please enter title deed details manually or configure an AI provider.")
	}

	extracted, aiErr := services.ExtractTitleDeedDocument(c.UserContext(), validated.Bytes, ext)
	if aiErr != nil {
		log.Printf("title deed extraction failed for project %d (%s): %v", project.ID, validated.SanitizedName, aiErr)
		return apperrors.New(fiber.StatusServiceUnavailable, apperrors.CodeExtractionUnavailable, "Document extraction provider failed. Please try again later or enter title deed details manually.").Wrap(aiErr)
	}

	province := strings.TrimSpace(extracted.Province)
	district := strings.TrimSpace(extracted.District)
	blockNo := strings.TrimSpace(extracted.BlockNo)
	parcelNo := strings.TrimSpace(extracted.ParcelNo)
	totalArea := extracted.TotalAreaM2
	shareholders := extracted.Shareholders

	if province == "" || district == "" || blockNo == "" || parcelNo == "" || totalArea <= 0 {
		return apperrors.New(fiber.StatusUnprocessableEntity, apperrors.CodeExtractionNeedsRev, "Extracted title deed is missing required fields and needs manual review.")
	}

	var saved models.TitleDeedRecord
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.TitleDeedRecord
		if tx.Where("procurement_project_id = ?", project.ID).First(&existing).Error == nil {
			tx.Unscoped().Where("title_deed_record_id = ?", existing.ID).Delete(&models.ShareholderEquity{})
			tx.Unscoped().Delete(&existing)
		}

		saved = models.TitleDeedRecord{
			ProcurementProjectID: project.ID,
			TitleDeedID:          fmt.Sprintf("TAPU-P%d-%s-%s-%s", project.ID, blockNo, parcelNo, validated.SHA256[:8]),
			Province:             province,
			District:             district,
			BlockNo:              blockNo,
			ParcelNo:             parcelNo,
			TotalAreaM2:          totalArea,
		}
		services.SanitizeTitleDeedRecord(&saved)
		if err := tx.Create(&saved).Error; err != nil {
			return err
		}

		if len(shareholders) > 0 {
			equities := make([]models.ShareholderEquity, 0, len(shareholders))
			for idx, sh := range shareholders {
				equities = append(equities, models.ShareholderEquity{
					TitleDeedRecordID: saved.ID,
					ShareholderID:     fmt.Sprintf("SH-%d-%d", saved.ID, idx+1),
					FullName:          sh.FullName,
					MaskedNationalID:  maskNationalID(sh.MaskedNationalID),
					ShareFraction:     sh.ShareFraction,
					ComputedAreaM2:    sh.ComputedAreaM2,
				})
			}
			if err := tx.Create(&equities).Error; err != nil {
				return err
			}
			saved.ShareholderEquities = equities
		}
		return nil
	})

	if err != nil {
		return apperrors.Internal("Failed to process uploaded Tapu document.", err)
	}

	return c.Status(fiber.StatusCreated).JSON(saved)
}
