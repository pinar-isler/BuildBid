package services

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"buildbid/backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PriceVariance, yapay zekâdan bağımsız deterministik fiyat sapma metriklerini tutar.
type PriceVariance struct {
	QuotedUnitPrice    float64 `json:"quoted_unit_price"`
	EstimatedUnitPrice float64 `json:"estimated_unit_price"`
	UnitVariance       float64 `json:"unit_variance"`
	VariancePercent    float64 `json:"variance_percent"`
}

// ReconciliationResult, tek bir teklif kalemi için eşleştirme ve varyans çıktısını temsil eder.
type ReconciliationResult struct {
	Record   models.ReconciliationRecord `json:"record"`
	Variance PriceVariance               `json:"variance"`
}

func round2(val float64) float64 {
	return math.Round(val*100) / 100
}

// LevenshteinDistance iki metin arasındaki karakter düzenleme mesafesini hesaplar (Türkçe karakter uyumlu).
func LevenshteinDistance(a, b string) int {
	ra := []rune(strings.ToLower(strings.TrimSpace(a)))
	rb := []rune(strings.ToLower(strings.TrimSpace(b)))

	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)

	for j := 0; j <= lb; j++ {
		prev[j] = j
	}

	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost

			minVal := del
			if ins < minVal {
				minVal = ins
			}
			if sub < minVal {
				minVal = sub
			}
			curr[j] = minVal
		}
		copy(prev, curr)
	}

	return prev[lb]
}

// CalculateTextSimilarity Levenshtein mesafesini 0-100 arası benzerlik yüzdesine çevirir.
func CalculateTextSimilarity(a, b string) float64 {
	ra := []rune(strings.ToLower(strings.TrimSpace(a)))
	rb := []rune(strings.ToLower(strings.TrimSpace(b)))
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 100.0
	}
	dist := LevenshteinDistance(a, b)
	return (1.0 - float64(dist)/float64(maxLen)) * 100.0
}

// CalculateUnitScore birim eşleşmesini kontrol eder (eşleşirse 100, değilse 0).
func CalculateUnitScore(u1, u2 string) float64 {
	if strings.EqualFold(strings.TrimSpace(u1), strings.TrimSpace(u2)) {
		return 100.0
	}
	return 0.0
}

// CalculatePriceScore teklif fiyatı ile tahmini birim fiyat arasındaki sapmaya göre 0-100 arası puan verir.
func CalculatePriceScore(quoted, estimated float64) float64 {
	if estimated <= 0 {
		return 0.0
	}
	diffRatio := math.Abs(quoted-estimated) / estimated
	if diffRatio >= 1.0 {
		return 0.0
	}
	return (1.0 - diffRatio) * 100.0
}

// CalculateHybridScore RAD ağırlıklarına göre (Metin %60, Birim %25, Fiyat %15) hibrit güven skoru hesaplar.
func CalculateHybridScore(qItem models.QuotationItem, boqItem models.MasterBOQItem) float64 {
	textScore := CalculateTextSimilarity(qItem.RawDescription, boqItem.Description)
	unitScore := CalculateUnitScore(qItem.UnitOfMeasure, boqItem.UnitOfMeasure)
<<<<<<< HEAD
	priceScore := CalculatePriceScore(float64(qItem.QuotedUnitPrice), boqItem.EstimatedUnitPrice)
=======
	priceScore := CalculatePriceScore(float64(qItem.QuotedUnitPrice), float64(boqItem.EstimatedUnitPrice))
>>>>>>> 87e872b873f60012f6b5fa7cc7111ccb4b65c1fb

	hybrid := (textScore * 0.60) + (unitScore * 0.25) + (priceScore * 0.15)
	return round2(hybrid)
}

// DetermineMatchStatus hibrit skora göre eşleşme durumunu belirler.
func DetermineMatchStatus(score float64) string {
	switch {
	case score >= 85.0:
		return "AutoMatched"
	case score >= 60.0:
		return "PendingReview"
	default:
		return "DiscardedOrUncataloged"
	}
}

// CalculatePriceVariance birim fiyat farkını ve yüzdesel sapmayı deterministik olarak hesaplar.
func CalculatePriceVariance(quoted, estimated float64) PriceVariance {
	q := round2(quoted)
	e := round2(estimated)
	diff := round2(q - e)

	var pct float64
	if e > 0 {
		pct = round2((diff / e) * 100.0)
	}

	return PriceVariance{
		QuotedUnitPrice:    q,
		EstimatedUnitPrice: e,
		UnitVariance:       diff,
		VariancePercent:    pct,
	}
}

// FindBestBOQMatch verilen teklif kalemi için en yüksek hibrit skora sahip MasterBOQItem'ı bulur.
func FindBestBOQMatch(qItem models.QuotationItem, boqItems []models.MasterBOQItem) (models.MasterBOQItem, float64, error) {
	if len(boqItems) == 0 {
		return models.MasterBOQItem{ID: 0}, 0, errors.New("karşılaştırılacak Master BOQ kalemi bulunamadı")
	}

	bestItem := boqItems[0]
	bestScore := CalculateHybridScore(qItem, bestItem)

	for i := 1; i < len(boqItems); i++ {
		score := CalculateHybridScore(qItem, boqItems[i])
		if score > bestScore {
			bestScore = score
			bestItem = boqItems[i]
		}
	}

	return bestItem, bestScore, nil
}

// ReconcileQuotationItems teklif kalemlerini Master BOQ ile eşleştirir ve ACID transaction içinde kaydeder.
func ReconcileQuotationItems(
	db *gorm.DB,
	quotationItems []models.QuotationItem,
	boqItems []models.MasterBOQItem,
) ([]ReconciliationResult, error) {
	if db == nil {
		return nil, errors.New("veritabanı bağlantısı boş olamaz")
	}
	if len(quotationItems) == 0 {
		return []ReconciliationResult{}, nil
	}
	if len(boqItems) == 0 {
		return nil, errors.New("proje için Master BOQ kalemi tanımlı değil")
	}

	results := make([]ReconciliationResult, 0, len(quotationItems))

	err := db.Transaction(func(tx *gorm.DB) error {
		for _, qItem := range quotationItems {
			bestBOQ, score, err := FindBestBOQMatch(qItem, boqItems)
			if err != nil {
				return err
			}

			status := DetermineMatchStatus(score)
			verified := status == "AutoMatched"

			recID := fmt.Sprintf("REC-%s", uuid.NewString()[:8])

			record := models.ReconciliationRecord{
				QuotationItemID:  qItem.ID,
				MasterBOQItemID:  bestBOQ.ID,
				ReconciliationID: recID,
				ConfidenceScore:  score,
				MatchStatus:      status,
				IsHumanVerified:  verified,
			}

			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "quotation_item_id"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"master_boq_item_id",
					"confidence_score",
					"match_status",
					"is_human_verified",
					"updated_at",
				}),
			}).Create(&record).Error; err != nil {
				return fmt.Errorf("reconciliation kaydı yazılamadı (quotation_item_id=%d): %w", qItem.ID, err)
			}

			if err := tx.Where("quotation_item_id = ?", qItem.ID).First(&record).Error; err != nil {
				return err
			}

<<<<<<< HEAD
			variance := CalculatePriceVariance(float64(qItem.QuotedUnitPrice), bestBOQ.EstimatedUnitPrice)
=======
			variance := CalculatePriceVariance(float64(qItem.QuotedUnitPrice), float64(bestBOQ.EstimatedUnitPrice))
>>>>>>> 87e872b873f60012f6b5fa7cc7111ccb4b65c1fb

			results = append(results, ReconciliationResult{
				Record:   record,
				Variance: variance,
			})
		}
		return nil
	})

	if err != nil {
		return nil, err
	}

	return results, nil
}
