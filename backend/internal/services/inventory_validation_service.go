package services

import (
	"math"
	"strings"
	"unicode"

	"buildbid/backend/internal/models"
)

// Inventory validation statuses distinguishing material matching from stock availability.
const (
	InventoryStatusMatched           = "MATCHED"
	InventoryStatusInsufficientStock = "INSUFFICIENT_STOCK"
	InventoryStatusOutOfStock        = "OUT_OF_STOCK"
	InventoryStatusMissing           = "MISSING"
	InventoryStatusNeedsReview       = "NEEDS_REVIEW"
)

// InventoryCheckInput is a normalized quotation line to check against contractor inventory.
type InventoryCheckInput struct {
	ItemCode       string
	RawDescription string
	Quantity       float64
	Unit           string
}

// InventoryLineEvaluation holds per-line matching and stock sufficiency results.
type InventoryLineEvaluation struct {
	RawDescription           string  `json:"raw_description"`
	Quantity                 float64 `json:"quantity"`
	Unit                     string  `json:"unit"`
	InInventory              bool    `json:"in_inventory"`
	Status                   string  `json:"status"`
	MatchType                string  `json:"match_type"`
	MatchConfidence          float64 `json:"match_confidence"`
	MatchedItemID            *uint   `json:"matched_item_id,omitempty"`
	MatchedItemCode          string  `json:"matched_item_code,omitempty"`
	MatchedItemName          string  `json:"matched_item_name,omitempty"`
	NormalizedUnit           string  `json:"normalized_unit,omitempty"`
	RequiredQuantity         float64 `json:"required_quantity"`
	CombinedRequiredQuantity float64 `json:"combined_required_quantity"`
	AvailableQuantity        float64 `json:"available_quantity"`
	StockQuantity            float64 `json:"stock_quantity"` // kept for backward compatibility
	ShortageQuantity         float64 `json:"shortage_quantity"`
	ReviewReason             string  `json:"review_reason,omitempty"`
}

// InventoryAggregateSummary summarizes combined demand for an inventory item across all lines.
type InventoryAggregateSummary struct {
	InventoryItemID          uint    `json:"inventory_item_id"`
	ItemCode                 string  `json:"item_code,omitempty"`
	ItemName                 string  `json:"item_name"`
	Unit                     string  `json:"unit"`
	LineCount                int     `json:"line_count"`
	CombinedRequiredQuantity float64 `json:"combined_required_quantity"`
	AvailableQuantity        float64 `json:"available_quantity"`
	ShortageQuantity         float64 `json:"shortage_quantity"`
	Status                   string  `json:"status"`
}

// InventoryValidationReport summarizes a full quotation check against contractor inventory.
type InventoryValidationReport struct {
	InventorySize     int                         `json:"inventory_size"`
	TotalItems        int                         `json:"total_items"`
	MatchedCount      int                         `json:"matched_count"`
	InsufficientCount int                         `json:"insufficient_count"`
	OutOfStockCount   int                         `json:"out_of_stock_count"`
	MissingCount      int                         `json:"missing_count"`
	NeedsReviewCount  int                         `json:"needs_review_count"`
	CanSubmit         bool                        `json:"can_submit"`
	RequiresInventory bool                        `json:"requires_inventory"`
	Items             []InventoryLineEvaluation   `json:"items"`
	AggregatedByItem  []InventoryAggregateSummary `json:"aggregated_by_item,omitempty"`
}

// NormalizeInventoryName normalizes Turkish/English material names for indexing and comparison.
func NormalizeInventoryName(s string) string {
	s = foldMaterialText(s)
	replacer := strings.NewReplacer(
		"-", " ", "_", " ", "/", " ", "(", " ", ")", " ", ",", " ", ".", " ",
	)
	s = replacer.Replace(s)
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if unicode.IsSpace(r) && !lastSpace && b.Len() > 0 {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// BuildInventoryIdentityKey creates a stable uniqueness key per contractor.
// When an explicit material code/SKU exists, code identifies the product.
// Otherwise name + canonical unit + extracted technical spec signature distinguish variants
// (e.g. "Concrete" C25 vs C30 or 10cm vs 20cm blocks are kept as distinct records).
func BuildInventoryIdentityKey(itemCode, itemName, description, unit string) string {
	code := strings.ToLower(strings.TrimSpace(itemCode))
	if code != "" {
		return "code:" + code
	}
	normName := NormalizeInventoryName(itemName)
	normUnit := NormalizeUnit(unit).Canonical
	specSig := ExtractMaterialSpecs(itemName + " " + description).Signature()
	key := "name:" + normName + "|u:" + normUnit
	if specSig != "" {
		key += "|s:" + specSig
	}
	if len(key) > 300 {
		key = key[:300]
	}
	return key
}

func inventoryTokens(norm string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, tok := range strings.Fields(norm) {
		if len(tok) >= 2 {
			out[tok] = struct{}{}
		}
	}
	return out
}

type inventoryCandidateMatch struct {
	item         *models.ContractorInventoryItem
	matchType    string
	confidence   float64
	needsReview  bool
	reviewReason string
}

// MatchInventoryCandidate matches a quotation line against a contractor's inventory while
// enforcing technical specification compatibility (INV-03).
func MatchInventoryCandidate(input InventoryCheckInput, inventory []models.ContractorInventoryItem) inventoryCandidateMatch {
	if len(inventory) == 0 {
		return inventoryCandidateMatch{matchType: "none"}
	}
	queryText := strings.TrimSpace(input.RawDescription)
	normQuery := NormalizeInventoryName(queryText)
	normCode := strings.ToLower(strings.TrimSpace(input.ItemCode))

	// 1. Exact SKU / item code match (still verifies explicit technical spec compatibility).
	if normCode != "" {
		for i := range inventory {
			it := &inventory[i]
			if !it.IsAvailable {
				continue
			}
			if strings.ToLower(strings.TrimSpace(it.ItemCode)) == normCode {
				spec := CheckMaterialSpecCompatibility(queryText, it.ItemName+" "+it.Description)
				if !spec.Compatible {
					return inventoryCandidateMatch{
						item:         it,
						matchType:    "code_spec_conflict",
						confidence:   0.5,
						needsReview:  true,
						reviewReason: spec.ConflictReason,
					}
				}
				return inventoryCandidateMatch{
					item:         it,
					matchType:    "code",
					confidence:   1.0,
					needsReview:  spec.NeedsReview,
					reviewReason: spec.ReviewReason,
				}
			}
		}
	}

	if normQuery == "" {
		return inventoryCandidateMatch{matchType: "none"}
	}

	// 2. Exact normalized name or embedded code match, gated by spec compatibility.
	var exactMatches []*models.ContractorInventoryItem
	for i := range inventory {
		it := &inventory[i]
		if !it.IsAvailable {
			continue
		}
		itemNorm := it.NormalizedName
		if itemNorm == "" {
			itemNorm = NormalizeInventoryName(it.ItemName)
		}
		if itemNorm == normQuery {
			spec := CheckMaterialSpecCompatibility(queryText, it.ItemName+" "+it.Description)
			if !spec.Compatible {
				continue
			}
			exactMatches = append(exactMatches, it)
		}
	}
	if len(exactMatches) == 1 {
		it := exactMatches[0]
		spec := CheckMaterialSpecCompatibility(queryText, it.ItemName+" "+it.Description)
		return inventoryCandidateMatch{
			item:         it,
			matchType:    "exact",
			confidence:   1.0,
			needsReview:  spec.NeedsReview,
			reviewReason: spec.ReviewReason,
		}
	}
	if len(exactMatches) > 1 {
		// Try disambiguating by unit compatibility.
		var unitMatches []*models.ContractorInventoryItem
		for _, it := range exactMatches {
			if ok, _ := UnitsCompatible(input.Unit, it.Unit); ok {
				unitMatches = append(unitMatches, it)
			}
		}
		if len(unitMatches) == 1 {
			it := unitMatches[0]
			spec := CheckMaterialSpecCompatibility(queryText, it.ItemName+" "+it.Description)
			return inventoryCandidateMatch{
				item:         it,
				matchType:    "exact",
				confidence:   0.98,
				needsReview:  spec.NeedsReview,
				reviewReason: spec.ReviewReason,
			}
		}
		return inventoryCandidateMatch{
			item:         exactMatches[0],
			matchType:    "ambiguous",
			confidence:   0.7,
			needsReview:  true,
			reviewReason: "multiple_inventory_candidates",
		}
	}

	// 3. Token overlap & substring similarity — ALWAYS gated by CheckMaterialSpecCompatibility.
	queryTokens := inventoryTokens(normQuery)
	if len(queryTokens) == 0 {
		return inventoryCandidateMatch{matchType: "none"}
	}

	type scoredCandidate struct {
		item        *models.ContractorInventoryItem
		score       float64
		matchType   string
		needsReview bool
		reason      string
	}
	var candidates []scoredCandidate

	for i := range inventory {
		it := &inventory[i]
		if !it.IsAvailable {
			continue
		}
		itemText := strings.TrimSpace(it.ItemName + " " + it.Description)
		spec := CheckMaterialSpecCompatibility(queryText, itemText)
		if !spec.Compatible {
			// Hard deterministic rejection on technical spec conflict (C30 vs C25, PVC vs Aluminium, etc.)
			continue
		}

		itemNorm := it.NormalizedName
		if itemNorm == "" {
			itemNorm = NormalizeInventoryName(it.ItemName)
		}
		itemTokens := inventoryTokens(itemNorm + " " + NormalizeInventoryName(it.Description))
		if len(itemTokens) == 0 {
			continue
		}

		shared := 0
		for tok := range queryTokens {
			if _, ok := itemTokens[tok]; ok {
				shared++
			}
		}
		if shared == 0 {
			continue
		}

		// Compute Jaccard + coverage score.
		union := len(queryTokens) + len(itemTokens) - shared
		jaccard := float64(shared) / float64(union)
		coverage := math.Max(float64(shared)/float64(len(queryTokens)), float64(shared)/float64(len(itemTokens)))
		score := 0.5*jaccard + 0.5*coverage

		mType := "fuzzy"
		if itemNorm != "" && (strings.Contains(normQuery, itemNorm) || strings.Contains(itemNorm, normQuery)) {
			mType = "partial"
			if score < 0.85 {
				score = 0.85
			}
		}

		if score >= 0.5 {
			needsRev := spec.NeedsReview
			reason := spec.ReviewReason
			if !needsRev && score < 0.80 {
				needsRev = true
				reason = "low_confidence_match"
			}
			candidates = append(candidates, scoredCandidate{
				item:        it,
				score:       math.Round(score*1000) / 1000,
				matchType:   mType,
				needsReview: needsRev,
				reason:      reason,
			})
		}
	}

	if len(candidates) == 0 {
		return inventoryCandidateMatch{matchType: "none"}
	}

	// Pick top two candidates to detect ambiguity.
	best := candidates[0]
	secondScore := -1.0
	for _, cand := range candidates[1:] {
		if cand.score > best.score {
			secondScore = best.score
			best = cand
		} else if cand.score > secondScore {
			secondScore = cand.score
		}
	}

	if secondScore >= 0 && math.Abs(best.score-secondScore) < 0.05 {
		return inventoryCandidateMatch{
			item:         best.item,
			matchType:    "ambiguous",
			confidence:   best.score,
			needsReview:  true,
			reviewReason: "ambiguous_material_match",
		}
	}

	return inventoryCandidateMatch{
		item:         best.item,
		matchType:    best.matchType,
		confidence:   best.score,
		needsReview:  best.needsReview,
		reviewReason: best.reason,
	}
}

// EvaluateInventoryForLines validates all quotation lines against the contractor's complete
// inventory, performing unit normalization (INV-02), spec conflict checks (INV-03),
// repeated-material demand aggregation (INV-04), and stock sufficiency checks (INV-01).
func EvaluateInventoryForLines(lines []InventoryCheckInput, inventory []models.ContractorInventoryItem) InventoryValidationReport {
	report := InventoryValidationReport{
		InventorySize:     len(inventory),
		TotalItems:        len(lines),
		RequiresInventory: len(inventory) > 0,
		Items:             make([]InventoryLineEvaluation, len(lines)),
	}

	type lineMatchInfo struct {
		cand          inventoryCandidateMatch
		convertedQty  float64
		unitOK        bool
		unitReason    string
		normalizedUOM string
	}

	matchedInfo := make([]lineMatchInfo, len(lines))
	combinedDemand := make(map[uint]float64)
	lineCountsByItem := make(map[uint]int)
	itemByID := make(map[uint]*models.ContractorInventoryItem)
	itemOrder := make([]uint, 0)

	// Pass 1: Match each line, convert quantity into the inventory item's unit, and aggregate demand.
	for i, line := range lines {
		cand := MatchInventoryCandidate(line, inventory)
		if cand.item == nil {
			matchedInfo[i] = lineMatchInfo{cand: cand}
			continue
		}
		convQty, unitOK, unitReason := ConvertQuantity(line.Quantity, line.Unit, cand.item.Unit)
		invUnit := NormalizeUnit(cand.item.Unit).Canonical
		if invUnit == "" {
			invUnit = cand.item.Unit
		}
		matchedInfo[i] = lineMatchInfo{
			cand:          cand,
			convertedQty:  convQty,
			unitOK:        unitOK,
			unitReason:    unitReason,
			normalizedUOM: invUnit,
		}

		// Aggregate demand across all lines pointing to this inventory item with compatible units.
		if unitOK && !cand.needsReview {
			if _, exists := itemByID[cand.item.ID]; !exists {
				itemByID[cand.item.ID] = cand.item
				itemOrder = append(itemOrder, cand.item.ID)
			}
			combinedDemand[cand.item.ID] = math.Round((combinedDemand[cand.item.ID]+convQty)*1e6) / 1e6
			lineCountsByItem[cand.item.ID]++
		}
	}

	// Pass 2: Evaluate stock sufficiency using the aggregated demand for each matched item.
	for i, line := range lines {
		info := matchedInfo[i]
		eval := InventoryLineEvaluation{
			RawDescription:   line.RawDescription,
			Quantity:         line.Quantity,
			Unit:             line.Unit,
			MatchType:        info.cand.matchType,
			MatchConfidence:  info.cand.confidence,
			RequiredQuantity: line.Quantity,
		}

		if info.cand.item == nil {
			eval.Status = InventoryStatusMissing
			eval.InInventory = false
			report.MissingCount++
			report.Items[i] = eval
			continue
		}

		idCopy := info.cand.item.ID
		eval.MatchedItemID = &idCopy
		eval.MatchedItemCode = info.cand.item.ItemCode
		eval.MatchedItemName = info.cand.item.ItemName
		eval.NormalizedUnit = info.normalizedUOM
		eval.AvailableQuantity = info.cand.item.StockQuantity
		eval.StockQuantity = info.cand.item.StockQuantity

		if info.cand.needsReview {
			eval.Status = InventoryStatusNeedsReview
			eval.InInventory = false
			eval.ReviewReason = info.cand.reviewReason
			report.NeedsReviewCount++
			report.Items[i] = eval
			continue
		}

		if !info.unitOK {
			eval.Status = InventoryStatusNeedsReview
			eval.InInventory = false
			eval.ReviewReason = info.unitReason
			report.NeedsReviewCount++
			report.Items[i] = eval
			continue
		}

		eval.InInventory = true
		eval.RequiredQuantity = info.convertedQty
		combinedReq := combinedDemand[info.cand.item.ID]
		eval.CombinedRequiredQuantity = combinedReq
		available := info.cand.item.StockQuantity

		switch {
		case combinedReq > 0 && available <= 0:
			eval.Status = InventoryStatusOutOfStock
			eval.ShortageQuantity = math.Round(combinedReq*1e6) / 1e6
			report.OutOfStockCount++
		case combinedReq > available+1e-9:
			eval.Status = InventoryStatusInsufficientStock
			eval.ShortageQuantity = math.Round((combinedReq-available)*1e6) / 1e6
			report.InsufficientCount++
		default:
			eval.Status = InventoryStatusMatched
			eval.ShortageQuantity = 0
			report.MatchedCount++
		}

		report.Items[i] = eval
	}

	// Build aggregated summary per inventory item.
	if len(itemOrder) > 0 {
		report.AggregatedByItem = make([]InventoryAggregateSummary, 0, len(itemOrder))
		for _, id := range itemOrder {
			it := itemByID[id]
			comb := combinedDemand[id]
			avail := it.StockQuantity
			status := InventoryStatusMatched
			shortage := 0.0
			if comb > 0 && avail <= 0 {
				status = InventoryStatusOutOfStock
				shortage = comb
			} else if comb > avail+1e-9 {
				status = InventoryStatusInsufficientStock
				shortage = math.Round((comb-avail)*1e6) / 1e6
			}
			report.AggregatedByItem = append(report.AggregatedByItem, InventoryAggregateSummary{
				InventoryItemID:          id,
				ItemCode:                 it.ItemCode,
				ItemName:                 it.ItemName,
				Unit:                     NormalizeUnit(it.Unit).Canonical,
				LineCount:                lineCountsByItem[id],
				CombinedRequiredQuantity: comb,
				AvailableQuantity:        avail,
				ShortageQuantity:         shortage,
				Status:                   status,
			})
		}
	}

	report.CanSubmit = report.TotalItems > 0 &&
		report.MatchedCount == report.TotalItems &&
		report.InsufficientCount == 0 &&
		report.OutOfStockCount == 0 &&
		report.MissingCount == 0 &&
		report.NeedsReviewCount == 0

	return report
}
