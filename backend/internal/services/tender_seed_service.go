package services

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"time"

	"buildbid/backend/internal/models"
	"gorm.io/gorm"
)

type sampleTenderSeed struct {
	ProjectID  string
	Title      string
	ClientName string
	Location   string
	Currency   string
	Status     string
}

var defaultSampleTenders = []sampleTenderSeed{
	{
		ProjectID:  "TND-2026-101",
		Title:      "Kadikoy Residential Tower Structural Works",
		ClientName: "Marmara Urban Development",
		Location:   "Kadikoy, Istanbul",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-102",
		Title:      "Besiktas Boutique Hotel Facade & MEP",
		ClientName: "Bosphorus Hospitality Group",
		Location:   "Besiktas, Istanbul",
		Currency:   "EUR",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-103",
		Title:      "Atasehir Commercial Plaza Core & Shell",
		ClientName: "Anatolia Real Estate Partners",
		Location:   "Atasehir, Istanbul",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-104",
		Title:      "Maslak Office Complex Interior Fit-Out",
		ClientName: "Kuzey Holdings A.S.",
		Location:   "Sariyer, Istanbul",
		Currency:   "USD",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-105",
		Title:      "Basaksehir Logistics Hub Steel Framing",
		ClientName: "Trakya Freight & Warehousing",
		Location:   "Basaksehir, Istanbul",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-106",
		Title:      "Urla Coastal Villas Concrete & Landscaping",
		ClientName: "Aegean Horizon Estates",
		Location:   "Urla, Izmir",
		Currency:   "EUR",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-107",
		Title:      "Cankaya Medical Annex Civil & HVAC",
		ClientName: "Central Healthcare Investments",
		Location:   "Cankaya, Ankara",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-108",
		Title:      "Nilufer Industrial Plant Expansion",
		ClientName: "Bursa Precision Manufacturing",
		Location:   "Nilufer, Bursa",
		Currency:   "USD",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-109",
		Title:      "Kartal Mixed-Use Waterfront Foundation",
		ClientName: "Sahil Construction & Land",
		Location:   "Kartal, Istanbul",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	},
	{
		ProjectID:  "TND-2026-110",
		Title:      "Bodrum Marina Retail Pavilion",
		ClientName: "Peninsula Maritime Properties",
		Location:   "Bodrum, Mugla",
		Currency:   "EUR",
		Status:     models.ProjectStatusOpen,
	},
}

func findOrCreateSeedLandowner(db *gorm.DB) (*uint, error) {
	var landowner models.User
	if err := db.Where("role = ? AND is_active = ?", models.RoleLandowner, true).Order("id ASC").First(&landowner).Error; err == nil {
		return &landowner.ID, nil
	}

	var anyLandowner models.User
	if err := db.Where("email = ?", "landowner.seed@buildbid.local").First(&anyLandowner).Error; err == nil {
		return &anyLandowner.ID, nil
	}

	randBytes := make([]byte, 16)
	_, _ = rand.Read(randBytes)
	hash, err := HashPassword("Seed-" + hex.EncodeToString(randBytes) + "!9a")
	if err != nil {
		return nil, err
	}

	verifiedAt := time.Now().UTC()
	seedUser := models.User{
		FullName:        "BuildBid Seed Landowner",
		Email:           "landowner.seed@buildbid.local",
		PasswordHash:    hash,
		Role:            models.RoleLandowner,
		CompanyName:     "BuildBid Landowners",
		IsActive:        true,
		EmailVerifiedAt: &verifiedAt,
	}
	if err := db.Create(&seedUser).Error; err != nil {
		return nil, err
	}
	return &seedUser.ID, nil
}

// SeedSampleTenders idempotently inserts realistic landowner tenders into the database
// when the project table does not already contain them, so the contractor live feed
// is backed by real database rows.
func SeedSampleTenders(db *gorm.DB) {
	if db == nil {
		return
	}

	ownerID, err := findOrCreateSeedLandowner(db)
	if err != nil {
		log.Printf("Warning: unable to resolve seed landowner: %v", err)
		return
	}

	inserted := 0
	now := time.Now().UTC()
	for i, s := range defaultSampleTenders {
		deadline := now.Add(time.Duration(14+(i%17)) * 24 * time.Hour)
		var existing models.ProcurementProject
		if err := db.Where("project_id = ?", s.ProjectID).First(&existing).Error; err == nil {
			if existing.SubmissionDeadline == nil && existing.Status == models.ProjectStatusOpen {
				pub := now
				if existing.PublishedAt != nil {
					pub = *existing.PublishedAt
				}
				_ = db.Model(&existing).Updates(map[string]any{
					"submission_deadline": deadline,
					"published_at":        pub,
				}).Error
			}
			continue
		}

		pub := now
		project := models.ProcurementProject{
			OwnerID:            ownerID,
			ProjectID:          s.ProjectID,
			Title:              s.Title,
			ClientName:         s.ClientName,
			Location:           s.Location,
			Currency:           s.Currency,
			Status:             models.ProjectStatusOpen,
			SubmissionDeadline: &deadline,
			PublishedAt:        &pub,
		}
		if err := db.Create(&project).Error; err != nil {
			log.Printf("Warning: failed to seed tender %s: %v", s.ProjectID, err)
			continue
		}
		inserted++
	}

	if inserted > 0 {
		log.Printf("Seeded %d sample landowner tenders into database", inserted)
	}
}
