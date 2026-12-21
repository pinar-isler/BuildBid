package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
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
	"gorm.io/gorm/clause"
)

type ShareholderInput struct {
	FullName         string   `json:"full_name"`
	MaskedNationalID string   `json:"masked_national_id"`
	ShareFraction    string   `json:"share_fraction"`
	ComputedAreaM2   *float64 `json:"computed_area_m2,omitempty"`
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
	MarkVerified bool               `json:"mark_verified,omitempty"`
	Shareholders []ShareholderInput `json:"shareholders"`
}

func maskNationalID(raw string) string {
	return services.MaskNationalIDKVKK(raw)
}

func recordTitleDeedRevisionInTx(tx *gorm.DB, deed *models.TitleDeedRecord, changeSource string, actorID uint) error {
	snapBytes, err := json.Marshal(deed)
	if err != nil {
		return err
	}
	rev := models.TitleDeedRevision{
		ProcurementProjectID: deed.ProcurementProjectID,
		TitleDeedRecordID:    deed.ID,
		RevisionNumber:       max(1, deed.RevisionNumber),
		ChangeSource:         changeSource,
		ActorUserID:          actorID,
		SourceDocumentSHA256: deed.SourceDocumentSHA256,
		ExtractionStatus:     deed.ExtractionStatus,
		OwnershipStatus:      deed.OwnershipStatus,
		IsHumanVerified:      deed.IsHumanVerified,
		SnapshotJSON:         string(snapBytes),
	}
	return tx.Create(&rev).Error
}

// hydrateTapuOwnershipMetadata computes ownership status, allocated %, and unallocated area
// for legacy title deed rows that were created before TAP-03 columns were persisted.
func hydrateTapuOwnershipMetadata(deed *models.TitleDeedRecord) {
	if deed == nil || deed.TotalAreaM2 <= 0 {
		return
	}
	needsHydration := strings.TrimSpace(deed.OwnershipStatus) == "" ||
		strings.EqualFold(strings.TrimSpace(deed.OwnershipStatus), "UNKNOWN") ||
		(deed.AllocatedPct == 0 && len(deed.ShareholderEquities) > 0)
	if !needsHydration {
		return
	}
	inputs := make([]services.TapuShareholderValidationInput, 0, len(deed.ShareholderEquities))
	for _, sh := range deed.ShareholderEquities {
		inputs = append(inputs, services.TapuShareholderValidationInput{
			FullName:         sh.FullName,
			MaskedNationalID: sh.MaskedNationalID,
			ShareFraction:    sh.ShareFraction,
		})
	}
	valRes := services.ValidateTapuOwnership(deed.TotalAreaM2, inputs)
	deed.OwnershipStatus = valRes.OwnershipStatus
	deed.AllocatedPct = valRes.AllocatedPct
	deed.UnallocatedAreaM2 = valRes.UnallocatedAreaM2
	if strings.TrimSpace(deed.ValidationWarnings) == "" && len(valRes.Warnings) > 0 {
		deed.ValidationWarnings = strings.Join(valRes.Warnings, "; ")
	}
	if strings.TrimSpace(deed.ExtractionStatus) == "" {
		deed.ExtractionStatus = "Extracted"
	}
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

	hydrateTapuOwnershipMetadata(&deed)
	return c.Status(fiber.StatusOK).JSON(deed)
}

// GetTitleDeedRevisions returns the immutable revision history for a project's title deed (TAP-06).
func GetTitleDeedRevisions(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var revisions []models.TitleDeedRevision
	if err := config.DB.
		Where("procurement_project_id = ?", project.ID).
		Order("revision_number DESC, id DESC").
		Limit(50).
		Find(&revisions).Error; err != nil {
		return apperrors.Internal("Failed to load title deed revision history.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, revisions, "Title deed revision history retrieved.")
}

// UpsertTitleDeedByProject creates or updates the title deed and shareholder records for a project.
// Implements TAP-01 (rational fraction validation), TAP-02 (server-derived areas),
// TAP-03 (total ownership sum validation), TAP-04 (human verification vs review status),
// TAP-05 (full fields & leading zero preservation), and TAP-06 (revision history).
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

	province := strings.TrimSpace(req.Province)
	district := strings.TrimSpace(req.District)
	neighborhood := strings.TrimSpace(req.Neighborhood)
	blockNo := strings.TrimSpace(req.BlockNo)
	parcelNo := strings.TrimSpace(req.ParcelNo)
	sheetNo := strings.TrimSpace(req.SheetNo)
	landUseType := strings.TrimSpace(req.LandUseType)

	if province == "" || district == "" || blockNo == "" || parcelNo == "" || math.IsNaN(req.TotalAreaM2) || math.IsInf(req.TotalAreaM2, 0) || req.TotalAreaM2 <= 0 {
		return apperrors.BadRequest("province, district, block_no, parcel_no, and positive finite total_area_m2 are required.")
	}

	valInputs := make([]services.TapuShareholderValidationInput, 0, len(req.Shareholders))
	for _, sh := range req.Shareholders {
		valInputs = append(valInputs, services.TapuShareholderValidationInput{
			FullName:              sh.FullName,
			MaskedNationalID:      sh.MaskedNationalID,
			ShareFraction:         sh.ShareFraction,
			SubmittedComputedArea: sh.ComputedAreaM2,
		})
	}
	valRes := services.ValidateTapuOwnership(req.TotalAreaM2, valInputs)
	if !valRes.Valid {
		return apperrors.BadRequest(strings.Join(valRes.Errors, "; "))
	}

	// TAP-04: Distinguish human-verified complete records from incomplete/needs-review records.
	extractionStatus := "Manual"
	isVerified := false
	var verifiedBy *uint
	var verifiedAt *time.Time
	if valRes.NeedsReview {
		extractionStatus = "NeedsReview"
	} else if req.MarkVerified || valRes.OwnershipStatus == services.TapuOwnershipComplete {
		extractionStatus = "Verified"
		isVerified = true
		uid := userID
		now := time.Now().UTC()
		verifiedBy = &uid
		verifiedAt = &now
	}

	var saved models.TitleDeedRecord
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.TitleDeedRecord
		findErr := tx.Unscoped().Where("procurement_project_id = ?", project.ID).First(&existing).Error

		if findErr == nil {
			existing.DeletedAt = gorm.DeletedAt{}
			existing.Province = province
			existing.District = district
			existing.Neighborhood = neighborhood
			existing.BlockNo = blockNo
			existing.ParcelNo = parcelNo
			existing.SheetNo = sheetNo
			existing.TotalAreaM2 = math.Round(req.TotalAreaM2*100) / 100
			existing.LandUseType = landUseType
			existing.ExtractionStatus = extractionStatus
			existing.OwnershipStatus = valRes.OwnershipStatus
			existing.AllocatedPct = valRes.AllocatedPct
			existing.UnallocatedAreaM2 = valRes.UnallocatedAreaM2
			existing.IsHumanVerified = isVerified
			existing.VerifiedByUserID = verifiedBy
			existing.VerifiedAt = verifiedAt
			existing.ValidationWarnings = strings.Join(valRes.Warnings, "; ")
			existing.RevisionNumber = max(1, existing.RevisionNumber) + 1
			services.SanitizeTitleDeedRecord(&existing)
			if err := tx.Unscoped().Omit(clause.Associations).Save(&existing).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("title_deed_record_id = ?", existing.ID).Delete(&models.ShareholderEquity{}).Error; err != nil {
				return err
			}
			saved = existing
		} else {
			saved = models.TitleDeedRecord{
				ProcurementProjectID: project.ID,
				TitleDeedID:          fmt.Sprintf("TAPU-P%d-%s-%s", project.ID, blockNo, parcelNo),
				Province:             province,
				District:             district,
				Neighborhood:         neighborhood,
				BlockNo:              blockNo,
				ParcelNo:             parcelNo,
				SheetNo:              sheetNo,
				TotalAreaM2:          math.Round(req.TotalAreaM2*100) / 100,
				LandUseType:          landUseType,
				ExtractionStatus:     extractionStatus,
				OwnershipStatus:      valRes.OwnershipStatus,
				AllocatedPct:         valRes.AllocatedPct,
				UnallocatedAreaM2:    valRes.UnallocatedAreaM2,
				IsHumanVerified:      isVerified,
				VerifiedByUserID:     verifiedBy,
				VerifiedAt:           verifiedAt,
				ValidationWarnings:   strings.Join(valRes.Warnings, "; "),
				RevisionNumber:       1,
			}
			services.SanitizeTitleDeedRecord(&saved)
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
		}

		if len(valRes.Shareholders) > 0 {
			equities := make([]models.ShareholderEquity, 0, len(valRes.Shareholders))
			for idx, sh := range valRes.Shareholders {
				equities = append(equities, models.ShareholderEquity{
					TitleDeedRecordID: saved.ID,
					ShareholderID:     fmt.Sprintf("SH-%d-R%d-%d", saved.ID, saved.RevisionNumber, idx+1),
					FullName:          sh.FullName,
					MaskedNationalID:  maskNationalID(sh.MaskedNationalID),
					ShareFraction:     sh.NormalizedFraction,
					ComputedAreaM2:    sh.DerivedAreaM2,
				})
			}
			if err := tx.Create(&equities).Error; err != nil {
				return err
			}
			saved.ShareholderEquities = equities
		}
		services.SanitizeTitleDeedRecord(&saved)
		return recordTitleDeedRevisionInTx(tx, &saved, "MANUAL_UPSERT", userID)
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

	return persistExtractedTitleDeed(c, config.DB, project, userID, validated.SHA256, extracted)
}

// persistExtractedTitleDeed validates and stores an AI-extracted Tapu with full revision tracking (TAP-01..TAP-06).
func persistExtractedTitleDeed(
	c *fiber.Ctx,
	db *gorm.DB,
	project *models.ProcurementProject,
	actorUserID uint,
	docSHA256 string,
	extracted *services.ExtractedTitleDeed,
) error {
	province := strings.TrimSpace(extracted.Province)
	district := strings.TrimSpace(extracted.District)
	neighborhood := strings.TrimSpace(extracted.Neighborhood)
	blockNo := strings.TrimSpace(extracted.BlockNo)
	parcelNo := strings.TrimSpace(extracted.ParcelNo)
	sheetNo := strings.TrimSpace(extracted.SheetNo)
	landUseType := strings.TrimSpace(extracted.LandUseType)
	totalArea := extracted.TotalAreaM2

	if province == "" || district == "" || blockNo == "" || parcelNo == "" || math.IsNaN(totalArea) || math.IsInf(totalArea, 0) || totalArea <= 0 {
		return apperrors.New(fiber.StatusUnprocessableEntity, apperrors.CodeExtractionNeedsRev, "Extracted title deed is missing required fields and needs manual review.")
	}

	valInputs := make([]services.TapuShareholderValidationInput, 0, len(extracted.Shareholders))
	for _, sh := range extracted.Shareholders {
		valInputs = append(valInputs, services.TapuShareholderValidationInput{
			FullName:         sh.FullName,
			MaskedNationalID: sh.MaskedNationalID,
			ShareFraction:    sh.ShareFraction,
		})
	}
	valRes := services.ValidateTapuOwnership(totalArea, valInputs)

	// TAP-03: Total ownership > 100% cannot be accepted silently.
	if valRes.Exceeds100 {
		return apperrors.New(fiber.StatusUnprocessableEntity, apperrors.CodeExtractionNeedsRev, strings.Join(valRes.Errors, "; "))
	}

	// TAP-04: Never automatically mark AI-extracted data as human-verified; preserve NEEDS_REVIEW & warnings.
	warnings := append([]string{}, valRes.Warnings...)
	if !valRes.Valid {
		warnings = append(warnings, valRes.Errors...)
	}
	extractionStatus := "Extracted"
	if strings.EqualFold(extracted.Status, "NeedsReview") || len(extracted.UnavailableInfo) > 0 || !valRes.Valid || valRes.NeedsReview {
		extractionStatus = "NeedsReview"
	}

	unavailableJSON := ""
	if len(extracted.UnavailableInfo) > 0 {
		if b, err := json.Marshal(extracted.UnavailableInfo); err == nil {
			unavailableJSON = string(b)
		}
	}

	overwriteVerified := strings.EqualFold(strings.TrimSpace(c.Query("overwrite_verified")), "true")
	var saved models.TitleDeedRecord
	var conflictErr *apperrors.AppError

	err := db.Transaction(func(tx *gorm.DB) error {
		var existing models.TitleDeedRecord
		findErr := tx.Unscoped().Where("procurement_project_id = ?", project.ID).First(&existing).Error
		if findErr == nil {
			if existing.DeletedAt.Time.IsZero() && existing.IsHumanVerified && !overwriteVerified {
				conflictErr = apperrors.Conflict("This tender already has a human-verified title deed. Pass overwrite_verified=true to create a new revision without losing history.")
				return conflictErr
			}
			existing.DeletedAt = gorm.DeletedAt{}
			existing.Province = province
			existing.District = district
			existing.Neighborhood = neighborhood
			existing.BlockNo = blockNo
			existing.ParcelNo = parcelNo
			existing.SheetNo = sheetNo
			existing.TotalAreaM2 = math.Round(totalArea*100) / 100
			existing.LandUseType = landUseType
			existing.ExtractionStatus = extractionStatus
			existing.OwnershipStatus = valRes.OwnershipStatus
			existing.AllocatedPct = valRes.AllocatedPct
			existing.UnallocatedAreaM2 = valRes.UnallocatedAreaM2
			existing.IsHumanVerified = false
			existing.VerifiedByUserID = nil
			existing.VerifiedAt = nil
			existing.SourceDocumentSHA256 = docSHA256
			existing.UnavailableFields = unavailableJSON
			existing.ValidationWarnings = strings.Join(warnings, "; ")
			existing.RevisionNumber = max(1, existing.RevisionNumber) + 1
			services.SanitizeTitleDeedRecord(&existing)
			if err := tx.Unscoped().Omit(clause.Associations).Save(&existing).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Where("title_deed_record_id = ?", existing.ID).Delete(&models.ShareholderEquity{}).Error; err != nil {
				return err
			}
			saved = existing
		} else {
			shortHash := docSHA256
			if len(shortHash) > 8 {
				shortHash = shortHash[:8]
			}
			saved = models.TitleDeedRecord{
				ProcurementProjectID: project.ID,
				TitleDeedID:          fmt.Sprintf("TAPU-P%d-%s-%s-%s", project.ID, blockNo, parcelNo, shortHash),
				Province:             province,
				District:             district,
				Neighborhood:         neighborhood,
				BlockNo:              blockNo,
				ParcelNo:             parcelNo,
				SheetNo:              sheetNo,
				TotalAreaM2:          math.Round(totalArea*100) / 100,
				LandUseType:          landUseType,
				ExtractionStatus:     extractionStatus,
				OwnershipStatus:      valRes.OwnershipStatus,
				AllocatedPct:         valRes.AllocatedPct,
				UnallocatedAreaM2:    valRes.UnallocatedAreaM2,
				IsHumanVerified:      false,
				SourceDocumentSHA256: docSHA256,
				UnavailableFields:    unavailableJSON,
				ValidationWarnings:   strings.Join(warnings, "; "),
				RevisionNumber:       1,
			}
			services.SanitizeTitleDeedRecord(&saved)
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
		}

		if len(valRes.Shareholders) > 0 {
			equities := make([]models.ShareholderEquity, 0, len(valRes.Shareholders))
			for idx, sh := range valRes.Shareholders {
				equities = append(equities, models.ShareholderEquity{
					TitleDeedRecordID: saved.ID,
					ShareholderID:     fmt.Sprintf("SH-%d-R%d-%d", saved.ID, saved.RevisionNumber, idx+1),
					FullName:          sh.FullName,
					MaskedNationalID:  maskNationalID(sh.MaskedNationalID),
					ShareFraction:     sh.NormalizedFraction,
					ComputedAreaM2:    sh.DerivedAreaM2,
				})
			}
			if err := tx.Create(&equities).Error; err != nil {
				return err
			}
			saved.ShareholderEquities = equities
		}
		services.SanitizeTitleDeedRecord(&saved)
		return recordTitleDeedRevisionInTx(tx, &saved, "AI_UPLOAD", actorUserID)
	})

	if conflictErr != nil {
		return conflictErr
	}
	if err != nil {
		log.Printf("persistExtractedTitleDeed failed for project %d: %v", project.ID, err)
		return apperrors.Internal("Failed to process uploaded Tapu document.", err)
	}

	return c.Status(fiber.StatusCreated).JSON(saved)
}
