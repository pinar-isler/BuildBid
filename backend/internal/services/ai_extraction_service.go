package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"

	"github.com/pinar-isler/BuildBid/validation/extraction"
	"github.com/pinar-isler/BuildBid/validation/extraction/providers"
	"github.com/pinar-isler/BuildBid/validation/matching"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	SchemaVersion = "v2"
	MaxUploadSize = 25 * 1024 * 1024 // 25 MB
)

// ExtractionCacheEntry stores raw validated AI extraction responses keyed by
// document SHA-256 + prompt version + model + schema version.
type ExtractionCacheEntry struct {
	ID              uint `gorm:"primaryKey"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CacheKey        string `gorm:"size:128;uniqueIndex;not null"`
	DocumentSHA256  string `gorm:"size:64;index;not null"`
	DocumentKind    string `gorm:"size:32;not null"`
	PromptVersion   string `gorm:"size:32;not null"`
	ModelName       string `gorm:"size:100;not null"`
	SchemaVersion   string `gorm:"size:32;not null"`
	Status          string `gorm:"size:32;not null"`
	PayloadJSON     string `gorm:"type:text;not null"`
	UnavailableJSON string `gorm:"type:text"`
}

type ExtractedQuotationLine struct {
	RawDescription       string
	Quantity             float64
	UnitOfMeasure        string
	QuotedUnitPriceMinor int64
	IsTaxIncluded        bool
}

type ExtractedQuotation struct {
	VendorName      string
	QuotationDate   time.Time
	Currency        string
	Items           []ExtractedQuotationLine
	TotalMinor      int64
	Status          string // "Completed" or "NeedsReview"
	UnavailableInfo []extraction.UnavailableField
}

type ExtractedShareholder struct {
	FullName         string
	MaskedNationalID string
	ShareFraction    string
	ComputedAreaM2   float64
}

type ExtractedTitleDeed struct {
	Province        string
	District        string
	BlockNo         string
	ParcelNo        string
	TotalAreaM2     float64
	Shareholders    []ExtractedShareholder
	Status          string
	UnavailableInfo []extraction.UnavailableField
}

var (
	cacheMigrateOnce sync.Once
	schemaLoadOnce   sync.Once
	cachedSchemasDir string
	cachedValidators *extraction.Validators
	cachedSchemaErr  error
	aiHTTPTransport  = &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          50,
		MaxIdleConnsPerHost:   20,
	}
	tcknDigitsRe = regexp.MustCompile(`\b[1-9][0-9]{10}\b`)
)

// MigrateExtractionCache creates the extraction cache table at startup.
func MigrateExtractionCache(db *gorm.DB) {
	if db == nil {
		return
	}
	cacheMigrateOnce.Do(func() {
		_ = db.AutoMigrate(&ExtractionCacheEntry{})
	})
}

func ensureCacheTable() {
	MigrateExtractionCache(config.DB)
}

func resolveSchemasDir() (string, error) {
	candidates := []string{
		"Schemas",
		"../Schemas",
		"../../Schemas",
	}
	if _, callerFile, _, ok := runtime.Caller(0); ok {
		dir := filepath.Dir(callerFile)
		candidates = append(candidates, filepath.Join(dir, "..", "..", "..", "Schemas"))
	}
	for _, p := range candidates {
		if info, err := os.Stat(filepath.Join(p, "Vendor_Quotation_Schema")); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("canonical Schemas directory not found")
}

func activeModelName() string {
	if m := strings.TrimSpace(os.Getenv("GEMINI_MODEL")); m != "" {
		return m
	}
	return providers.DefaultGeminiModel
}

func HasAIProviderConfigured() bool {
	return strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != ""
}

func loadCachedSchemas() (string, *extraction.Validators, error) {
	schemaLoadOnce.Do(func() {
		dir, err := resolveSchemasDir()
		if err != nil {
			cachedSchemaErr = err
			return
		}
		validators, err := extraction.LoadValidators(os.DirFS(dir))
		if err != nil {
			cachedSchemaErr = err
			return
		}
		cachedSchemasDir = dir
		cachedValidators = validators
	})
	return cachedSchemasDir, cachedValidators, cachedSchemaErr
}

func buildConfiguredPipeline() (*extraction.Pipeline, string, error) {
	schemasDir, validators, err := loadCachedSchemas()
	if err != nil {
		return nil, "", err
	}
	schemasFS := os.DirFS(schemasDir)

	primaryName := strings.ToLower(strings.TrimSpace(os.Getenv("AI_PROVIDER")))
	if primaryName == "" {
		primaryName = "gemini"
	}
	modelName := activeModelName()

	makeProvider := func(name, model string) (extraction.Provider, error) {
		opts := providers.Options{
			Model:     model,
			LookupEnv: os.LookupEnv,
		}
		switch name {
		case "gemini":
			if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) == "" && strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) == "" {
				return nil, errors.New("GEMINI_API_KEY or GOOGLE_API_KEY is not configured")
			}
			return providers.NewGeminiProvider(aiHTTPTransport, schemasFS, opts)
		case "openai":
			if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) == "" {
				return nil, errors.New("OPENAI_API_KEY is not configured")
			}
			return providers.NewOpenAIProvider(aiHTTPTransport, schemasFS, opts)
		default:
			return nil, fmt.Errorf("unsupported AI provider: %s", name)
		}
	}

	primary, err := makeProvider(primaryName, modelName)
	if err != nil {
		return nil, "", err
	}

	var provider extraction.Provider = primary
	if fbName := strings.ToLower(strings.TrimSpace(os.Getenv("AI_FALLBACK_PROVIDER"))); fbName != "" && fbName != primaryName {
		if secondary, fbErr := makeProvider(fbName, strings.TrimSpace(os.Getenv("OPENAI_MODEL"))); fbErr == nil {
			provider = providers.FallbackProvider{Primary: primary, Secondary: secondary}
		}
	}

	pipeline, err := extraction.NewPipeline(provider, validators, MaxUploadSize)
	if err != nil {
		return nil, "", err
	}
	return pipeline, modelName, nil
}

// MaskNationalIDKVKK validates an 11-digit Turkish ID number with the TCKN checksum
// and returns its masked form (e.g., 100******46). Synthetic identifiers are also masked.
func MaskNationalIDKVKK(raw string) string {
	return MaskNationalID(raw)
}

func sanitizeExtractionResult(kind extraction.Kind, res *extraction.Result) {
	if kind != extraction.TitleDeed || res == nil || res.Payload == nil {
		return
	}
	rawBytes, err := json.Marshal(res.Payload)
	if err != nil {
		return
	}
	sanitizedBytes, err := SanitizeTitleDeedPayloadJSON(rawBytes)
	if err != nil {
		return
	}
	var cleaned map[string]any
	if err := json.Unmarshal(sanitizedBytes, &cleaned); err == nil {
		res.Payload = cleaned
	}
}

func runCachedExtraction(ctx context.Context, rawBytes []byte, ext string, kind extraction.Kind) (extraction.Result, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}
	ensureCacheTable()
	docHash := ComputeSHA256(rawBytes)
	modelName := activeModelName()
	cacheKey := ComputeSHA256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s", docHash, kind, providers.PromptVersion, modelName, SchemaVersion)))

	if config.DB != nil {
		var cached ExtractionCacheEntry
		if err := config.DB.Where("cache_key = ?", cacheKey).First(&cached).Error; err == nil && cached.PayloadJSON != "" {
			var payload map[string]any
			if jsonErr := json.Unmarshal([]byte(cached.PayloadJSON), &payload); jsonErr == nil {
				var unavail []extraction.UnavailableField
				if cached.UnavailableJSON != "" {
					_ = json.Unmarshal([]byte(cached.UnavailableJSON), &unavail)
				}
				res := extraction.Result{
					Status:            extraction.Status(cached.Status),
					Kind:              kind,
					Payload:           payload,
					UnavailableFields: unavail,
				}
				sanitizeExtractionResult(kind, &res)
				return res, nil
			}
		}
	}

	pipeline, usedModel, err := buildConfiguredPipeline()
	if err != nil {
		return extraction.Result{}, err
	}

	tmpFile, err := os.CreateTemp("", "buildbid-extract-*"+ext)
	if err != nil {
		return extraction.Result{}, err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.Write(rawBytes); err != nil {
		_ = tmpFile.Close()
		return extraction.Result{}, err
	}
	_ = tmpFile.Close()

	res := pipeline.Run(ctx, tmpPath, kind)
	if res.Status == extraction.Failed {
		if len(res.Errors) > 0 {
			return res, errors.New(res.Errors[0].Message)
		}
		return res, errors.New("document extraction failed")
	}

	sanitizeExtractionResult(kind, &res)

	if config.DB != nil && res.Payload != nil {
		payloadBytes, _ := json.Marshal(res.Payload)
		unavailBytes, _ := json.Marshal(res.UnavailableFields)
		entry := ExtractionCacheEntry{
			CacheKey:        cacheKey,
			DocumentSHA256:  docHash,
			DocumentKind:    string(kind),
			PromptVersion:   providers.PromptVersion,
			ModelName:       usedModel,
			SchemaVersion:   SchemaVersion,
			Status:          string(res.Status),
			PayloadJSON:     string(payloadBytes),
			UnavailableJSON: string(unavailBytes),
		}
		_ = config.DB.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "cache_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"status", "payload_json", "unavailable_json", "updated_at"}),
		}).Create(&entry).Error
	}

	return res, nil
}

// ExtractQuotationDocument runs multimodal AI extraction + validation on PDF/PNG/JPEG quotes.
func ExtractQuotationDocument(ctx context.Context, rawBytes []byte, ext string) (*ExtractedQuotation, error) {
	res, err := runCachedExtraction(ctx, rawBytes, ext, extraction.Quotation)
	if err != nil {
		return nil, err
	}

	rawJSON, err := json.Marshal(res.Payload)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		VendorName     string `json:"vendorName"`
		QuotationDate  string `json:"quotationDate"`
		Currency       string `json:"currency"`
		ExtractedItems []struct {
			RawDescription  string  `json:"rawDescription"`
			Quantity        float64 `json:"quantity"`
			UnitOfMeasure   string  `json:"unitOfMeasure"`
			QuotedUnitPrice float64 `json:"quotedUnitPrice"`
			IsTaxIncluded   bool    `json:"isTaxIncluded"`
		} `json:"extractedItems"`
	}
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		return nil, err
	}

	status := "Completed"
	if res.Status == extraction.NeedsReview {
		status = "NeedsReview"
	}

	subDate := time.Now().UTC()
	if t, parseErr := time.Parse("2006-01-02", strings.TrimSpace(parsed.QuotationDate)); parseErr == nil {
		subDate = t.UTC()
	}

	out := &ExtractedQuotation{
		VendorName:      strings.TrimSpace(parsed.VendorName),
		QuotationDate:   subDate,
		Currency:        strings.TrimSpace(parsed.Currency),
		Items:           make([]ExtractedQuotationLine, 0, len(parsed.ExtractedItems)),
		Status:          status,
		UnavailableInfo: res.UnavailableFields,
	}

	for _, it := range parsed.ExtractedItems {
		unitMinor := int64(math.Round(it.QuotedUnitPrice * 100.0))
		out.TotalMinor += int64(math.Round(it.Quantity * float64(unitMinor)))
		uom := strings.TrimSpace(it.UnitOfMeasure)
		out.Items = append(out.Items, ExtractedQuotationLine{
			RawDescription:       strings.TrimSpace(it.RawDescription),
			Quantity:             it.Quantity,
			UnitOfMeasure:        uom,
			QuotedUnitPriceMinor: unitMinor,
			IsTaxIncluded:        it.IsTaxIncluded,
		})
	}

	return out, nil
}

// ExtractTitleDeedDocument runs multimodal AI extraction + KVKK TCKN masking on PDF/PNG/JPEG Tapu files.
func ExtractTitleDeedDocument(ctx context.Context, rawBytes []byte, ext string) (*ExtractedTitleDeed, error) {
	res, err := runCachedExtraction(ctx, rawBytes, ext, extraction.TitleDeed)
	if err != nil {
		return nil, err
	}

	rawJSON, err := json.Marshal(res.Payload)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		City         string  `json:"city"`
		District     string  `json:"district"`
		BlockAda     string  `json:"blockAda"`
		ParcelParsel string  `json:"parcelParsel"`
		TotalAreaM2  float64 `json:"totalAreaM2"`
		Shareholders []struct {
			NationalID    string `json:"nationalId"`
			FullName      string `json:"fullName"`
			ShareFraction string `json:"shareFraction"`
		} `json:"shareholders"`
	}
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		return nil, err
	}

	status := "Completed"
	if res.Status == extraction.NeedsReview {
		status = "NeedsReview"
	}

	out := &ExtractedTitleDeed{
		Province:        strings.TrimSpace(parsed.City),
		District:        strings.TrimSpace(parsed.District),
		BlockNo:         strings.TrimSpace(parsed.BlockAda),
		ParcelNo:        strings.TrimSpace(parsed.ParcelParsel),
		TotalAreaM2:     parsed.TotalAreaM2,
		Shareholders:    make([]ExtractedShareholder, 0, len(parsed.Shareholders)),
		Status:          status,
		UnavailableInfo: res.UnavailableFields,
	}

	for _, sh := range parsed.Shareholders {
		area := computeFractionArea(sh.ShareFraction, parsed.TotalAreaM2)
		out.Shareholders = append(out.Shareholders, ExtractedShareholder{
			FullName:         strings.TrimSpace(sh.FullName),
			MaskedNationalID: MaskNationalIDKVKK(sh.NationalID),
			ShareFraction:    strings.TrimSpace(sh.ShareFraction),
			ComputedAreaM2:   area,
		})
	}

	return out, nil
}

func computeFractionArea(fraction string, totalArea float64) float64 {
	parts := strings.Split(strings.TrimSpace(fraction), "/")
	if len(parts) != 2 {
		return 0
	}
	var num, den float64
	if _, err := fmt.Sscanf(parts[0], "%f", &num); err != nil || num < 0 {
		return 0
	}
	if _, err := fmt.Sscanf(parts[1], "%f", &den); err != nil || den <= 0 {
		return 0
	}
	return math.Round((totalArea*(num/den))*100) / 100
}

// ReconcileWithValidationMatcher uses the validation/matching package
// (0.60 candidate / 0.68 auto-match / 0.08 ambiguity margin + Turkish spec & unit rules).
func ReconcileWithValidationMatcher(qItems []models.QuotationItem, boqItems []models.MasterBOQItem) ([]models.ReconciliationRecord, error) {
	if len(boqItems) == 0 {
		return nil, errors.New("no Master BOQ items defined for project")
	}

	boqByCode := make(map[string]models.MasterBOQItem, len(boqItems))
	matcherRows := make([]matching.BOQItem, 0, len(boqItems))
	for _, b := range boqItems {
		boqByCode[b.ItemCode] = b
		matcherRows = append(matcherRows, matching.BOQItem{
			ItemCode:      b.ItemCode,
			Description:   b.Description,
			UnitOfMeasure: b.UnitOfMeasure,
		})
	}

	matcher, err := matching.NewBOQMatcher(matcherRows)
	if err != nil {
		return nil, err
	}

	records := make([]models.ReconciliationRecord, 0, len(qItems))
	for _, qItem := range qItems {
		if qItem.ReconciliationRecord != nil && qItem.ReconciliationRecord.IsHumanVerified {
			records = append(records, *qItem.ReconciliationRecord)
			continue
		}

		res := matcher.MatchItem(matching.QuotationItem{
			RawDescription: qItem.RawDescription,
			UnitOfMeasure:  qItem.UnitOfMeasure,
		})

		bestBOQ := boqItems[0]
		var confidence float64
		if len(res.Candidates) > 0 {
			confidence = round2(res.Candidates[0].Score * 100.0)
			if matchedBOQ, ok := boqByCode[res.Candidates[0].ItemCode]; ok {
				bestBOQ = matchedBOQ
			}
		}

		status := "DiscardedOrUncataloged"
		switch res.Status {
		case matching.Matched:
			status = "AutoMatched"
		case matching.Ambiguous:
			status = "PendingReview"
		case matching.Unmatched:
			status = "DiscardedOrUncataloged"
		}

		records = append(records, models.ReconciliationRecord{
			QuotationItemID:  qItem.ID,
			MasterBOQItemID:  bestBOQ.ID,
			ReconciliationID: fmt.Sprintf("REC-Q%d-B%d", qItem.ID, bestBOQ.ID),
			ConfidenceScore:  confidence,
			MatchStatus:      status,
			IsHumanVerified:  false,
		})
	}

	return records, nil
}
func ComputeSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
