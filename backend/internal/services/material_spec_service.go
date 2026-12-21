package services

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// MaterialSpecs captures deterministic technical attributes extracted from an English or Turkish description.
type MaterialSpecs struct {
	ConcreteGrades map[string]struct{} // e.g. C25, C30
	SteelGrades    map[string]struct{} // e.g. B420C, B500C, S235
	MaterialTypes  map[string]struct{} // e.g. pvc, aluminium, steel, wood, aerated_concrete, brick, ceramic
	ThicknessMM    map[int]struct{}    // thickness/dimension measurements normalized to mm*10 (tenths of mm)
	FireResistant  *bool               // true if explicitly fire-rated/resistant, false if explicitly standard/non-fire
	Ratings        map[string]struct{} // e.g. kw:12, kg:25, amp:32, ip:65
	HasDoorOrWin   bool                // true when item is a door or window (makes fire rating & material type critical)
}

// SpecCompatibilityResult reports whether two material descriptions are technically compatible.
type SpecCompatibilityResult struct {
	Compatible     bool     `json:"compatible"`
	NeedsReview    bool     `json:"needs_review"`
	ConflictReason string   `json:"conflict_reason,omitempty"`
	ReviewReason   string   `json:"review_reason,omitempty"`
	SharedSpecs    []string `json:"shared_specs,omitempty"`
}

var (
	concreteGradeRe = regexp.MustCompile(`\bc\s*(16|20|25|30|35|40|45|50)(?:\s*/\s*\d{2})?\b`)
	steelGradeRe    = regexp.MustCompile(`\b(b420[abc]?|b500[abc]?|s235|s275|s355|s420|s500|st37|st52|aisi\s*304|aisi\s*316)\b`)
	dimSingleRe     = regexp.MustCompile(`\b(\d+(?:[.,]\d+)?)\s*(mm|cm)\b`)
	dimMultiRe      = regexp.MustCompile(`\b(\d+(?:[.,]\d+)?)\s*[x×]\s*(\d+(?:[.,]\d+)?)\s*(mm|cm)?\b`)
	ratingKWRe      = regexp.MustCompile(`\b(\d+(?:[.,]\d+)?)\s*kw\b`)
	ratingKGRe      = regexp.MustCompile(`\b(\d+(?:[.,]\d+)?)\s*kg\b`)
	fireRatingRe    = regexp.MustCompile(`\b(ei\s*\d{2,3}|f\s*(?:30|60|90|120)|fire[\s-]*resistant|fire[\s-]*rated|fireproof|fire[\s-]*door|yangina\s*dayanikli|yangin\s*kapisi|yangin\s*dayanimli)\b`)
	standardDoorRe  = regexp.MustCompile(`\b(standard|standart|normal|interior|ic\s*kapi|oda\s*kapisi)\b`)
)

func foldMaterialText(s string) string {
	s = strings.TrimSpace(s)
	replacer := strings.NewReplacer(
		"İ", "i", "I", "i", "ı", "i",
		"Ğ", "g", "ğ", "g",
		"Ü", "u", "ü", "u",
		"Ş", "s", "ş", "s",
		"Ö", "o", "ö", "o",
		"Ç", "c", "ç", "c",
	)
	s = strings.ToLower(replacer.Replace(s))
	return s
}

func containsWordOrPhrase(text string, phrases ...string) bool {
	for _, p := range phrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

// ExtractMaterialSpecs extracts technical attributes deterministically from EN/TR material descriptions.
func ExtractMaterialSpecs(raw string) MaterialSpecs {
	text := foldMaterialText(raw)
	specs := MaterialSpecs{
		ConcreteGrades: make(map[string]struct{}),
		SteelGrades:    make(map[string]struct{}),
		MaterialTypes:  make(map[string]struct{}),
		ThicknessMM:    make(map[int]struct{}),
		Ratings:        make(map[string]struct{}),
	}

	for _, m := range concreteGradeRe.FindAllStringSubmatch(text, -1) {
		specs.ConcreteGrades["C"+m[1]] = struct{}{}
	}
	for _, m := range steelGradeRe.FindAllStringSubmatch(text, -1) {
		grade := strings.ToUpper(strings.ReplaceAll(m[1], " ", ""))
		specs.SteelGrades[grade] = struct{}{}
	}

	// Material family detection (English + Turkish)
	if containsWordOrPhrase(text, "upvc", "pvc", "plastik") {
		specs.MaterialTypes["pvc"] = struct{}{}
	}
	if containsWordOrPhrase(text, "aluminium", "aluminum", "aluminyum") {
		specs.MaterialTypes["aluminium"] = struct{}{}
	}
	if containsWordOrPhrase(text, "gazbeton", "ytong", "aerated concrete", "aac") {
		specs.MaterialTypes["aerated_concrete"] = struct{}{}
	}
	if containsWordOrPhrase(text, "tugla", "brick") {
		specs.MaterialTypes["brick"] = struct{}{}
	}
	if containsWordOrPhrase(text, "celik", "steel", "galvaniz") {
		specs.MaterialTypes["steel"] = struct{}{}
	}
	if containsWordOrPhrase(text, "ahsap", "wood", "wooden", "timber", "mdf", "laminat", "laminate") {
		specs.MaterialTypes["wood"] = struct{}{}
	}
	if containsWordOrPhrase(text, "seramik", "ceramic", "porselen", "porcelain") {
		specs.MaterialTypes["ceramic"] = struct{}{}
	}
	if containsWordOrPhrase(text, "granit", "granite", "mermer", "marble") {
		specs.MaterialTypes["stone"] = struct{}{}
	}
	if containsWordOrPhrase(text, "alcipan", "gypsum", "drywall", "plasterboard") {
		specs.MaterialTypes["gypsum"] = struct{}{}
	}
	if containsWordOrPhrase(text, "bakir", "copper") {
		specs.MaterialTypes["copper"] = struct{}{}
	}

	if containsWordOrPhrase(text, "door", "kapi", "window", "pencere", "dograma") {
		specs.HasDoorOrWin = true
	}

	// Fire resistance detection
	if fireRatingRe.MatchString(text) {
		v := true
		specs.FireResistant = &v
		for _, m := range fireRatingRe.FindAllStringSubmatch(text, -1) {
			tok := strings.ReplaceAll(strings.ToLower(m[1]), " ", "")
			if strings.HasPrefix(tok, "ei") || strings.HasPrefix(tok, "f") {
				specs.Ratings["fire:"+tok] = struct{}{}
			}
		}
	} else if standardDoorRe.MatchString(text) {
		v := false
		specs.FireResistant = &v
	}

	// Dimensions / thickness normalized to tenths of a millimeter
	for _, m := range dimSingleRe.FindAllStringSubmatch(text, -1) {
		val, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil || val <= 0 {
			continue
		}
		mm := val
		if m[2] == "cm" {
			mm = val * 10
		}
		specs.ThicknessMM[int(math.Round(mm*10))] = struct{}{}
	}
	for _, m := range dimMultiRe.FindAllStringSubmatch(text, -1) {
		a, errA := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		b, errB := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", "."), 64)
		if errA != nil || errB != nil || a <= 0 || b <= 0 {
			continue
		}
		mult := 1.0
		if m[3] == "cm" {
			mult = 10.0
		}
		specs.Ratings[fmt.Sprintf("dim:%dx%d", int(math.Round(a*mult)), int(math.Round(b*mult)))] = struct{}{}
	}
	for _, m := range ratingKWRe.FindAllStringSubmatch(text, -1) {
		specs.Ratings["kw:"+strings.ReplaceAll(m[1], ",", ".")] = struct{}{}
	}
	for _, m := range ratingKGRe.FindAllStringSubmatch(text, -1) {
		specs.Ratings["kg:"+strings.ReplaceAll(m[1], ",", ".")] = struct{}{}
	}

	return specs
}

// Signature produces a compact canonical string of extracted technical specs for identity keys.
func (s MaterialSpecs) Signature() string {
	var parts []string
	appendSet := func(prefix string, m map[string]struct{}) {
		if len(m) == 0 {
			return
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts = append(parts, prefix+":"+strings.Join(keys, "+"))
	}
	appendSet("cg", s.ConcreteGrades)
	appendSet("sg", s.SteelGrades)
	appendSet("mt", s.MaterialTypes)
	if len(s.ThicknessMM) > 0 {
		nums := make([]int, 0, len(s.ThicknessMM))
		for k := range s.ThicknessMM {
			nums = append(nums, k)
		}
		sort.Ints(nums)
		strNums := make([]string, len(nums))
		for i, n := range nums {
			strNums[i] = strconv.Itoa(n)
		}
		parts = append(parts, "th:"+strings.Join(strNums, "+"))
	}
	if s.FireResistant != nil && *s.FireResistant {
		parts = append(parts, "fire:1")
	}
	appendSet("rt", s.Ratings)
	return strings.Join(parts, ";")
}

func setsOverlapStr(a, b map[string]struct{}) ([]string, bool) {
	var shared []string
	for k := range a {
		if _, ok := b[k]; ok {
			shared = append(shared, k)
		}
	}
	sort.Strings(shared)
	return shared, len(shared) > 0
}

func setsOverlapInt(a, b map[int]struct{}) bool {
	for k := range a {
		if _, ok := b[k]; ok {
			return true
		}
	}
	return false
}

// CheckMaterialSpecCompatibility runs deterministic technical-spec conflict checks before accepting a match.
func CheckMaterialSpecCompatibility(aRaw, bRaw string) SpecCompatibilityResult {
	a := ExtractMaterialSpecs(aRaw)
	b := ExtractMaterialSpecs(bRaw)

	res := SpecCompatibilityResult{Compatible: true}

	// 1. Concrete grade (e.g. C30 vs C25)
	if len(a.ConcreteGrades) > 0 && len(b.ConcreteGrades) > 0 {
		if shared, ok := setsOverlapStr(a.ConcreteGrades, b.ConcreteGrades); ok {
			res.SharedSpecs = append(res.SharedSpecs, shared...)
		} else {
			return SpecCompatibilityResult{
				Compatible:     false,
				ConflictReason: "concrete_grade_mismatch",
			}
		}
	} else if len(a.ConcreteGrades) != len(b.ConcreteGrades) {
		res.NeedsReview = true
		res.ReviewReason = "concrete_grade_unverified"
	}

	// 2. Steel / reinforcement grade (e.g. B420C vs B500C)
	if len(a.SteelGrades) > 0 && len(b.SteelGrades) > 0 {
		if shared, ok := setsOverlapStr(a.SteelGrades, b.SteelGrades); ok {
			res.SharedSpecs = append(res.SharedSpecs, shared...)
		} else {
			return SpecCompatibilityResult{
				Compatible:     false,
				ConflictReason: "steel_grade_mismatch",
			}
		}
	} else if len(a.SteelGrades) != len(b.SteelGrades) {
		res.NeedsReview = true
		res.ReviewReason = "steel_grade_unverified"
	}

	// 3. Material type (e.g. PVC vs Aluminium, aerated concrete vs brick, steel vs wood)
	if len(a.MaterialTypes) > 0 && len(b.MaterialTypes) > 0 {
		if shared, ok := setsOverlapStr(a.MaterialTypes, b.MaterialTypes); ok {
			res.SharedSpecs = append(res.SharedSpecs, shared...)
		} else {
			return SpecCompatibilityResult{
				Compatible:     false,
				ConflictReason: "material_type_mismatch",
			}
		}
	} else if len(a.MaterialTypes) != len(b.MaterialTypes) && (a.HasDoorOrWin || b.HasDoorOrWin) {
		res.NeedsReview = true
		res.ReviewReason = "material_type_unverified"
	}

	// 4. Fire resistance (fire-resistant door vs standard door, or asymmetric fire rating)
	aFire := a.FireResistant != nil && *a.FireResistant
	bFire := b.FireResistant != nil && *b.FireResistant
	if aFire != bFire {
		return SpecCompatibilityResult{
			Compatible:     false,
			ConflictReason: "fire_rating_mismatch",
		}
	}

	// 5. Dimensions / thickness (e.g. 10 cm vs 20 cm aerated concrete, 12.5 mm vs 15 mm gypsum)
	if len(a.ThicknessMM) > 0 && len(b.ThicknessMM) > 0 {
		if !setsOverlapInt(a.ThicknessMM, b.ThicknessMM) {
			return SpecCompatibilityResult{
				Compatible:     false,
				ConflictReason: "dimension_mismatch",
			}
		}
	} else if len(a.ThicknessMM) != len(b.ThicknessMM) {
		res.NeedsReview = true
		res.ReviewReason = "dimension_unverified"
	}

	// 6. Capacity/rating prefix conflicts (e.g. kw:12 vs kw:24, kg:25 vs kg:50, dim:600x1000 vs dim:800x1200)
	byPrefix := func(m map[string]struct{}) map[string]map[string]struct{} {
		out := make(map[string]map[string]struct{})
		for k := range m {
			parts := strings.SplitN(k, ":", 2)
			if len(parts) != 2 {
				continue
			}
			if out[parts[0]] == nil {
				out[parts[0]] = make(map[string]struct{})
			}
			out[parts[0]][parts[1]] = struct{}{}
		}
		return out
	}
	aPref := byPrefix(a.Ratings)
	bPref := byPrefix(b.Ratings)
	for pref, aVals := range aPref {
		if bVals, ok := bPref[pref]; ok {
			if _, overlap := setsOverlapStr(aVals, bVals); !overlap {
				return SpecCompatibilityResult{
					Compatible:     false,
					ConflictReason: "rating_mismatch:" + pref,
				}
			}
		}
	}

	return res
}
