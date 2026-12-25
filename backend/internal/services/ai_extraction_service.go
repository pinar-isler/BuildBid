package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
	RawDescription          string
	Quantity                float64
	UnitOfMeasure           string
	QuotedUnitPriceMinor    int64
	ExtractedLineTotalMinor *int64
	IsTaxIncluded           bool
	TaxRatePct              *float64
}

type ExtractedQuotation struct {
	VendorName                string
	QuotationDate             time.Time
	Currency                  string
	TaxRatePct                *float64
	Items                     []ExtractedQuotationLine
	TotalMinor                int64
	PrintedSubtotalMinor      *int64
	CalculatedSubtotalMinor   int64
	DiscountMinor             int64
	DiscountPct               *float64
	VATAmountMinor            *int64
	PrintedGrandTotalMinor    *int64
	CalculatedGrandTotalMinor int64
	FinancialDiscrepancyMinor int64
	FinancialWarning          string
	Status                    string // "Completed" or "NeedsReview"
	UnavailableInfo           []extraction.UnavailableField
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
	Neighborhood    string
	BlockNo         string
	ParcelNo        string
	SheetNo         string
	TotalAreaM2     float64
	LandUseType     string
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
		ResponseHeaderTimeout: 65 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          50,
		MaxIdleConnsPerHost:   20,
	}
	tcknDigitsRe = regexp.MustCompile(`\b[1-9][0-9]{10}\b`)
	// Limit concurrent outbound AI calls to 2 to avoid Gemini/OpenAI burst 429 rate limits during batch uploads.
	aiCallSem = make(chan struct{}, 2)
)

// MigrateExtractionCache creates the extraction cache table at startup.
func MigrateExtractionCache(db *gorm.DB) {
	if db == nil {
		return
	}
	cacheMigrateOnce.Do(func() {
		if strings.EqualFold(strings.TrimSpace(os.Getenv("SKIP_STARTUP_MIGRATIONS")), "true") {
			return
		}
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

func activeProviderName() string {
	p := strings.ToLower(strings.TrimSpace(os.Getenv("AI_PROVIDER")))
	if p == "" {
		return "gemini"
	}
	return p
}

func activeModelName() string {
	switch activeProviderName() {
	case "openai":
		if m := strings.TrimSpace(os.Getenv("OPENAI_MODEL")); m != "" {
			return m
		}
		return providers.DefaultOpenAIModel
	default:
		if m := strings.TrimSpace(os.Getenv("GEMINI_MODEL")); m != "" {
			return m
		}
		return providers.DefaultGeminiModel
	}
}

// ValidateAIProviderConfig verifies provider-specific credentials for the selected AI_PROVIDER (SEC-05).
func ValidateAIProviderConfig() error {
	switch activeProviderName() {
	case "gemini":
		if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) == "" && strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) == "" {
			return errors.New("AI_PROVIDER=gemini requires GEMINI_API_KEY or GOOGLE_API_KEY")
		}
		return nil
	case "openai":
		if strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) == "" {
			return errors.New("AI_PROVIDER=openai requires OPENAI_API_KEY")
		}
		return nil
	default:
		return fmt.Errorf("unsupported AI_PROVIDER: %s", activeProviderName())
	}
}

func HasAIProviderConfigured() bool {
	return ValidateAIProviderConfig() == nil
}

// BuildExtractionCacheKey computes a cache key incorporating content hash, kind, provider,
// actual model identity, prompt version, schema version, and processing settings (SEC-05).
func BuildExtractionCacheKey(docHash string, kind extraction.Kind, providerName, modelName, promptVersion, schemaVersion, settings string) string {
	return ComputeSHA256([]byte(fmt.Sprintf(
		"%s|%s|%s|%s|%s|%s|%s",
		docHash, kind, strings.ToLower(strings.TrimSpace(providerName)), strings.TrimSpace(modelName),
		strings.TrimSpace(promptVersion), strings.TrimSpace(schemaVersion), strings.TrimSpace(settings),
	)))
}

// InvalidateExtractionCache removes cached extraction rows for a document hash (or all rows if empty).
func InvalidateExtractionCache(db *gorm.DB, docHash string) error {
	if db == nil {
		return nil
	}
	if strings.TrimSpace(docHash) == "" {
		return db.Where("1 = 1").Delete(&ExtractionCacheEntry{}).Error
	}
	return db.Where("document_sha256 = ?", strings.TrimSpace(docHash)).Delete(&ExtractionCacheEntry{}).Error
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
			Model:       model,
			Timeout:     60 * time.Second,
			MaxRetries:  3,
			BackoffBase: 2 * time.Second,
			LookupEnv:   os.LookupEnv,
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
		ctx, cancel = context.WithTimeout(ctx, 95*time.Second)
		defer cancel()
	}
	ensureCacheTable()
	docHash := ComputeSHA256(rawBytes)
	providerName := activeProviderName()
	modelName := activeModelName()
	processingSettings := fmt.Sprintf("max=%d|fallback=%s", MaxUploadSize, strings.ToLower(strings.TrimSpace(os.Getenv("AI_FALLBACK_PROVIDER"))))
	cacheKey := BuildExtractionCacheKey(docHash, kind, providerName, modelName, providers.PromptVersion, SchemaVersion, processingSettings)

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

	// Acquire global AI concurrency slot so parallel batch uploads don't trigger provider burst 429s.
	select {
	case aiCallSem <- struct{}{}:
		defer func() { <-aiCallSem }()
	case <-ctx.Done():
		return extraction.Result{}, ctx.Err()
	}

	var res extraction.Result
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return res, ctx.Err()
			case <-timer.C:
			}
		}
		res = pipeline.Run(ctx, tmpPath, kind)
		if res.Status != extraction.Failed {
			break
		}
		errSummary := formatExtractionErrors(res.Errors)
		log.Printf("[AI_EXTRACT] attempt %d failed (kind=%s, model=%s, sha=%s): %s", attempt+1, kind, usedModel, docHash[:8], errSummary)
	}
	if res.Status == extraction.Failed {
		if len(res.Errors) > 0 {
			return res, errors.New(formatExtractionErrors(res.Errors))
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

func formatExtractionErrors(errs []extraction.ExtractionError) string {
	if len(errs) == 0 {
		return "document extraction failed"
	}
	parts := make([]string, 0, len(errs))
	for _, e := range errs {
		if e.Pointer != "" {
			parts = append(parts, fmt.Sprintf("[%s @ %s] %s", e.Code, e.Pointer, e.Message))
		} else if e.Code != "" {
			parts = append(parts, fmt.Sprintf("[%s] %s", e.Code, e.Message))
		} else {
			parts = append(parts, e.Message)
		}
	}
	return strings.Join(parts, "; ")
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
		VendorName      string   `json:"vendorName"`
		QuotationDate   string   `json:"quotationDate"`
		Currency        string   `json:"currency"`
		TaxRatePct      *float64 `json:"taxRatePct"`
		PrintedSubtotal *float64 `json:"subtotal"`
		DiscountAmount  *float64 `json:"discountAmount"`
		DiscountPct     *float64 `json:"discountPct"`
		VATAmount       *float64 `json:"vatAmount"`
		PrintedTotal    *float64 `json:"grandTotal"`
		ExtractedItems  []struct {
			RawDescription  string   `json:"rawDescription"`
			Quantity        float64  `json:"quantity"`
			UnitOfMeasure   string   `json:"unitOfMeasure"`
			QuotedUnitPrice float64  `json:"quotedUnitPrice"`
			LineTotal       *float64 `json:"lineTotal"`
			IsTaxIncluded   bool     `json:"isTaxIncluded"`
			TaxRatePct      *float64 `json:"taxRatePct"`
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
		Currency:        strings.ToUpper(strings.TrimSpace(parsed.Currency)),
		TaxRatePct:      parsed.TaxRatePct,
		DiscountPct:     parsed.DiscountPct,
		Items:           make([]ExtractedQuotationLine, 0, len(parsed.ExtractedItems)),
		Status:          status,
		UnavailableInfo: res.UnavailableFields,
	}

	finLines := make([]FinancialLineInput, 0, len(parsed.ExtractedItems))
	for _, it := range parsed.ExtractedItems {
		unitMinor := ToMinorUnits(it.QuotedUnitPrice)
		var extLineMinor *int64
		if it.LineTotal != nil {
			m := ToMinorUnits(*it.LineTotal)
			extLineMinor = &m
		}
		lineTax := it.TaxRatePct
		if lineTax == nil {
			lineTax = parsed.TaxRatePct
		}
		uom := strings.TrimSpace(it.UnitOfMeasure)
		out.Items = append(out.Items, ExtractedQuotationLine{
			RawDescription:          strings.TrimSpace(it.RawDescription),
			Quantity:                it.Quantity,
			UnitOfMeasure:           uom,
			QuotedUnitPriceMinor:    unitMinor,
			ExtractedLineTotalMinor: extLineMinor,
			IsTaxIncluded:           it.IsTaxIncluded,
			TaxRatePct:              lineTax,
		})
		finLines = append(finLines, FinancialLineInput{
			Description:             strings.TrimSpace(it.RawDescription),
			Quantity:                it.Quantity,
			UnitPriceMinor:          unitMinor,
			ExtractedLineTotalMinor: extLineMinor,
			IsTaxIncluded:           it.IsTaxIncluded,
		})
	}

	var printedSub, vatMinor, printedGrand *int64
	if parsed.PrintedSubtotal != nil {
		m := ToMinorUnits(*parsed.PrintedSubtotal)
		printedSub = &m
	}
	if parsed.VATAmount != nil {
		m := ToMinorUnits(*parsed.VATAmount)
		vatMinor = &m
	}
	if parsed.PrintedTotal != nil {
		m := ToMinorUnits(*parsed.PrintedTotal)
		printedGrand = &m
	}
	var discMinor int64
	if parsed.DiscountAmount != nil && *parsed.DiscountAmount > 0 {
		discMinor = ToMinorUnits(*parsed.DiscountAmount)
	}

	finRes := ReconcileQuotationFinancials(FinancialReconciliationInput{
		Lines:                  finLines,
		PrintedSubtotalMinor:   printedSub,
		DiscountMinor:          discMinor,
		DiscountPct:            parsed.DiscountPct,
		TaxRatePct:             parsed.TaxRatePct,
		PrintedVATAmountMinor:  vatMinor,
		PrintedGrandTotalMinor: printedGrand,
	})
	out.PrintedSubtotalMinor = printedSub
	out.CalculatedSubtotalMinor = finRes.CalculatedSubtotalMinor
	out.DiscountMinor = finRes.DiscountMinor
	out.VATAmountMinor = vatMinor
	out.PrintedGrandTotalMinor = printedGrand
	out.CalculatedGrandTotalMinor = finRes.CalculatedGrandTotalMinor
	out.FinancialDiscrepancyMinor = finRes.DiscrepancyMinor
	out.FinancialWarning = strings.Join(finRes.Warnings, "; ")
	if printedGrand != nil {
		out.TotalMinor = *printedGrand
	} else {
		out.TotalMinor = finRes.CalculatedGrandTotalMinor
	}
	if finRes.NeedsReview {
		out.Status = "NeedsReview"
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
		Province     string  `json:"province"`
		District     string  `json:"district"`
		Neighborhood string  `json:"neighborhood"`
		Mahalle      string  `json:"mahalle"`
		BlockAda     string  `json:"blockAda"`
		BlockNo      string  `json:"blockNo"`
		ParcelParsel string  `json:"parcelParsel"`
		ParcelNo     string  `json:"parcelNo"`
		SheetNo      string  `json:"sheetNo"`
		SheetPafta   string  `json:"sheetPafta"`
		Pafta        string  `json:"pafta"`
		LandUseType  string  `json:"landUseType"`
		LandUse      string  `json:"landUse"`
		Nitelik      string  `json:"nitelik"`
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

	firstNonEmpty := func(vals ...string) string {
		for _, v := range vals {
			if t := strings.TrimSpace(v); t != "" {
				return t
			}
		}
		return ""
	}

	status := "Completed"
	if res.Status == extraction.NeedsReview || len(res.UnavailableFields) > 0 {
		status = "NeedsReview"
	}

	out := &ExtractedTitleDeed{
		Province:        firstNonEmpty(parsed.City, parsed.Province),
		District:        strings.TrimSpace(parsed.District),
		Neighborhood:    firstNonEmpty(parsed.Neighborhood, parsed.Mahalle),
		BlockNo:         firstNonEmpty(parsed.BlockAda, parsed.BlockNo),
		ParcelNo:        firstNonEmpty(parsed.ParcelParsel, parsed.ParcelNo),
		SheetNo:         firstNonEmpty(parsed.SheetNo, parsed.SheetPafta, parsed.Pafta),
		TotalAreaM2:     parsed.TotalAreaM2,
		LandUseType:     firstNonEmpty(parsed.LandUseType, parsed.LandUse, parsed.Nitelik),
		Shareholders:    make([]ExtractedShareholder, 0, len(parsed.Shareholders)),
		Status:          status,
		UnavailableInfo: res.UnavailableFields,
	}

	valInputs := make([]TapuShareholderValidationInput, 0, len(parsed.Shareholders))
	for _, sh := range parsed.Shareholders {
		valInputs = append(valInputs, TapuShareholderValidationInput{
			FullName:         strings.TrimSpace(sh.FullName),
			MaskedNationalID: sh.NationalID,
			ShareFraction:    strings.TrimSpace(sh.ShareFraction),
		})
	}
	valRes := ValidateTapuOwnership(parsed.TotalAreaM2, valInputs)
	if !valRes.Valid || valRes.NeedsReview {
		out.Status = "NeedsReview"
	}
	withIDCount := 0
	for idx, sh := range parsed.Shareholders {
		area := 0.0
		if idx < len(valRes.Shareholders) {
			area = valRes.Shareholders[idx].DerivedAreaM2
		}
		maskedID := MaskNationalIDKVKK(sh.NationalID)
		if maskedID == "" {
			// Fallback: if the model placed an already-masked ID or 11-digit ID inside fullName, extract it.
			if extracted := extractEmbeddedID(sh.FullName); extracted != "" {
				maskedID = MaskNationalIDKVKK(extracted)
			}
		}
		if maskedID != "" {
			withIDCount++
		}
		out.Shareholders = append(out.Shareholders, ExtractedShareholder{
			FullName:         strings.TrimSpace(sh.FullName),
			MaskedNationalID: maskedID,
			ShareFraction:    strings.TrimSpace(sh.ShareFraction),
			ComputedAreaM2:   area,
		})
	}
	log.Printf("Tapu extracted: province=%q district=%q block=%q parcel=%q shareholders=%d with_id=%d status=%s",
		out.Province, out.District, out.BlockNo, out.ParcelNo, len(out.Shareholders), withIDCount, out.Status)

	return out, nil
}

var embeddedIDRe = regexp.MustCompile(`(\*{2,}[-*]?\*{2,}[-*]?[0-9A-Za-z]{2,}|[1-9][0-9]{1,2}\*{5,7}[0-9]{2}|[1-9][0-9]{10})`)

func extractEmbeddedID(text string) string {
	m := embeddedIDRe.FindString(text)
	return strings.TrimSpace(m)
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

		// FIN-06 deterministic safety gate: technical spec conflicts never auto-match,
		// and unverified specs or incompatible units require human review.
		if status == "AutoMatched" || status == "PendingReview" {
			spec := CheckMaterialSpecCompatibility(qItem.RawDescription, bestBOQ.Description)
			if !spec.Compatible {
				status = "DiscardedOrUncataloged"
				confidence = 0
			} else if status == "AutoMatched" {
				unitOK, _ := UnitsCompatible(qItem.UnitOfMeasure, bestBOQ.UnitOfMeasure)
				if spec.NeedsReview || !unitOK {
					status = "PendingReview"
				}
			}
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
