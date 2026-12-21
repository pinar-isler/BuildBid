package services

import (
	"fmt"
	"math"
	"strings"
)

// UnitDimension groups physically compatible measurement units.
type UnitDimension string

const (
	DimUnknown UnitDimension = "unknown"
	DimArea    UnitDimension = "area"
	DimVolume  UnitDimension = "volume"
	DimMass    UnitDimension = "mass"
	DimLength  UnitDimension = "length"
	DimCount   UnitDimension = "count"
	DimLiquid  UnitDimension = "liquid"
	DimLumpSum UnitDimension = "lump_sum"
	DimSet     UnitDimension = "set"
	DimPack    UnitDimension = "pack"
	DimBag     UnitDimension = "bag"
	DimBox     UnitDimension = "box"
	DimRoll    UnitDimension = "roll"
	DimPallet  UnitDimension = "pallet"
	DimTime    UnitDimension = "time"
)

// NormalizedUnit holds the canonical representation of a construction unit.
type NormalizedUnit struct {
	Raw          string        `json:"raw"`
	Canonical    string        `json:"canonical"`
	Dimension    UnitDimension `json:"dimension"`
	FactorToBase float64       `json:"factor_to_base"`
	Known        bool          `json:"known"`
}

type unitDef struct {
	canonical string
	dim       UnitDimension
	factor    float64 // multiplier to dimension's base unit
}

var unitAliasTable = map[string]unitDef{
	// Area (base: m2)
	"m2":            {canonical: "m2", dim: DimArea, factor: 1},
	"m²":            {canonical: "m2", dim: DimArea, factor: 1},
	"m^2":           {canonical: "m2", dim: DimArea, factor: 1},
	"sqm":           {canonical: "m2", dim: DimArea, factor: 1},
	"sq m":          {canonical: "m2", dim: DimArea, factor: 1},
	"sq.m":          {canonical: "m2", dim: DimArea, factor: 1},
	"sq. m":         {canonical: "m2", dim: DimArea, factor: 1},
	"metrekare":     {canonical: "m2", dim: DimArea, factor: 1},
	"square meter":  {canonical: "m2", dim: DimArea, factor: 1},
	"square meters": {canonical: "m2", dim: DimArea, factor: 1},
	"square metre":  {canonical: "m2", dim: DimArea, factor: 1},
	"square metres": {canonical: "m2", dim: DimArea, factor: 1},

	// Volume (base: m3)
	"m3":           {canonical: "m3", dim: DimVolume, factor: 1},
	"m³":           {canonical: "m3", dim: DimVolume, factor: 1},
	"m^3":          {canonical: "m3", dim: DimVolume, factor: 1},
	"cbm":          {canonical: "m3", dim: DimVolume, factor: 1},
	"metrekup":     {canonical: "m3", dim: DimVolume, factor: 1},
	"metreküp":     {canonical: "m3", dim: DimVolume, factor: 1},
	"cubic meter":  {canonical: "m3", dim: DimVolume, factor: 1},
	"cubic meters": {canonical: "m3", dim: DimVolume, factor: 1},
	"cubic metre":  {canonical: "m3", dim: DimVolume, factor: 1},
	"cubic metres": {canonical: "m3", dim: DimVolume, factor: 1},

	// Mass (base: kg)
	"kg":        {canonical: "kg", dim: DimMass, factor: 1},
	"kgs":       {canonical: "kg", dim: DimMass, factor: 1},
	"kilogram":  {canonical: "kg", dim: DimMass, factor: 1},
	"kilograms": {canonical: "kg", dim: DimMass, factor: 1},
	"kilo":      {canonical: "kg", dim: DimMass, factor: 1},
	"g":         {canonical: "g", dim: DimMass, factor: 0.001},
	"gr":        {canonical: "g", dim: DimMass, factor: 0.001},
	"gram":      {canonical: "g", dim: DimMass, factor: 0.001},
	"grams":     {canonical: "g", dim: DimMass, factor: 0.001},
	"ton":       {canonical: "ton", dim: DimMass, factor: 1000},
	"tons":      {canonical: "ton", dim: DimMass, factor: 1000},
	"tonne":     {canonical: "ton", dim: DimMass, factor: 1000},
	"tonnes":    {canonical: "ton", dim: DimMass, factor: 1000},
	"t":         {canonical: "ton", dim: DimMass, factor: 1000},

	// Length (base: m)
	"m":          {canonical: "m", dim: DimLength, factor: 1},
	"mt":         {canonical: "m", dim: DimLength, factor: 1},
	"mtr":        {canonical: "m", dim: DimLength, factor: 1},
	"metre":      {canonical: "m", dim: DimLength, factor: 1},
	"metres":     {canonical: "m", dim: DimLength, factor: 1},
	"meter":      {canonical: "m", dim: DimLength, factor: 1},
	"meters":     {canonical: "m", dim: DimLength, factor: 1},
	"lm":         {canonical: "m", dim: DimLength, factor: 1},
	"rm":         {canonical: "m", dim: DimLength, factor: 1},
	"mtul":       {canonical: "m", dim: DimLength, factor: 1},
	"metretul":   {canonical: "m", dim: DimLength, factor: 1},
	"metretül":   {canonical: "m", dim: DimLength, factor: 1},
	"cm":         {canonical: "cm", dim: DimLength, factor: 0.01},
	"santimetre": {canonical: "cm", dim: DimLength, factor: 0.01},
	"centimeter": {canonical: "cm", dim: DimLength, factor: 0.01},
	"centimetre": {canonical: "cm", dim: DimLength, factor: 0.01},
	"mm":         {canonical: "mm", dim: DimLength, factor: 0.001},
	"milimetre":  {canonical: "mm", dim: DimLength, factor: 0.001},
	"millimeter": {canonical: "mm", dim: DimLength, factor: 0.001},
	"millimetre": {canonical: "mm", dim: DimLength, factor: 0.001},

	// Count (base: ea)
	"ea":     {canonical: "ea", dim: DimCount, factor: 1},
	"each":   {canonical: "ea", dim: DimCount, factor: 1},
	"adet":   {canonical: "ea", dim: DimCount, factor: 1},
	"ad":     {canonical: "ea", dim: DimCount, factor: 1},
	"ad.":    {canonical: "ea", dim: DimCount, factor: 1},
	"pc":     {canonical: "ea", dim: DimCount, factor: 1},
	"pcs":    {canonical: "ea", dim: DimCount, factor: 1},
	"piece":  {canonical: "ea", dim: DimCount, factor: 1},
	"pieces": {canonical: "ea", dim: DimCount, factor: 1},
	"unit":   {canonical: "ea", dim: DimCount, factor: 1},
	"units":  {canonical: "ea", dim: DimCount, factor: 1},
	"no":     {canonical: "ea", dim: DimCount, factor: 1},
	"nos":    {canonical: "ea", dim: DimCount, factor: 1},

	// Liquid volume (base: l)
	"l":      {canonical: "l", dim: DimLiquid, factor: 1},
	"lt":     {canonical: "l", dim: DimLiquid, factor: 1},
	"liter":  {canonical: "l", dim: DimLiquid, factor: 1},
	"liters": {canonical: "l", dim: DimLiquid, factor: 1},
	"litre":  {canonical: "l", dim: DimLiquid, factor: 1},
	"litres": {canonical: "l", dim: DimLiquid, factor: 1},
	"ml":     {canonical: "ml", dim: DimLiquid, factor: 0.001},

	// Non-convertible discrete/scope units — never auto-converted to ea or mass
	"ls":       {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"lump sum": {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"lump_sum": {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"lumpsum":  {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"goturu":   {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"götürü":   {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"lot":      {canonical: "lump_sum", dim: DimLumpSum, factor: 1},
	"job":      {canonical: "lump_sum", dim: DimLumpSum, factor: 1},

	"set":   {canonical: "set", dim: DimSet, factor: 1},
	"sets":  {canonical: "set", dim: DimSet, factor: 1},
	"takim": {canonical: "set", dim: DimSet, factor: 1},
	"takım": {canonical: "set", dim: DimSet, factor: 1},
	"kit":   {canonical: "set", dim: DimSet, factor: 1},

	"pack":    {canonical: "pack", dim: DimPack, factor: 1},
	"packs":   {canonical: "pack", dim: DimPack, factor: 1},
	"pkg":     {canonical: "pack", dim: DimPack, factor: 1},
	"package": {canonical: "pack", dim: DimPack, factor: 1},
	"paket":   {canonical: "pack", dim: DimPack, factor: 1},

	"bag":   {canonical: "bag", dim: DimBag, factor: 1},
	"bags":  {canonical: "bag", dim: DimBag, factor: 1},
	"torba": {canonical: "bag", dim: DimBag, factor: 1},
	"cuval": {canonical: "bag", dim: DimBag, factor: 1},
	"çuval": {canonical: "bag", dim: DimBag, factor: 1},

	"box":   {canonical: "box", dim: DimBox, factor: 1},
	"boxes": {canonical: "box", dim: DimBox, factor: 1},
	"kutu":  {canonical: "box", dim: DimBox, factor: 1},

	"roll":  {canonical: "roll", dim: DimRoll, factor: 1},
	"rolls": {canonical: "roll", dim: DimRoll, factor: 1},
	"rulo":  {canonical: "roll", dim: DimRoll, factor: 1},

	"pallet":  {canonical: "pallet", dim: DimPallet, factor: 1},
	"pallets": {canonical: "pallet", dim: DimPallet, factor: 1},
	"palet":   {canonical: "pallet", dim: DimPallet, factor: 1},

	// Time (base: day)
	"day":   {canonical: "day", dim: DimTime, factor: 1},
	"days":  {canonical: "day", dim: DimTime, factor: 1},
	"gun":   {canonical: "day", dim: DimTime, factor: 1},
	"gün":   {canonical: "day", dim: DimTime, factor: 1},
	"hour":  {canonical: "hour", dim: DimTime, factor: 1.0 / 24.0},
	"hours": {canonical: "hour", dim: DimTime, factor: 1.0 / 24.0},
	"saat":  {canonical: "hour", dim: DimTime, factor: 1.0 / 24.0},
}

func foldTurkishUnit(s string) string {
	s = strings.TrimSpace(s)
	// Handle Turkish dotted/dotless I before lowercasing.
	s = strings.ReplaceAll(s, "İ", "i")
	s = strings.ReplaceAll(s, "I", "i")
	s = strings.ReplaceAll(s, "ı", "i")
	s = strings.ToLower(s)
	s = strings.Join(strings.Fields(s), " ")
	return s
}

// NormalizeUnit normalizes a construction unit string to a canonical code and physical dimension.
func NormalizeUnit(raw string) NormalizedUnit {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return NormalizedUnit{Raw: raw, Canonical: "", Dimension: DimUnknown, FactorToBase: 0, Known: false}
	}
	key := foldTurkishUnit(trimmed)
	if def, ok := unitAliasTable[key]; ok {
		return NormalizedUnit{
			Raw:          trimmed,
			Canonical:    def.canonical,
			Dimension:    def.dim,
			FactorToBase: def.factor,
			Known:        true,
		}
	}
	// Try without trailing punctuation (e.g. "kg." or "m2.")
	keyNoDot := strings.TrimRight(key, ".")
	if def, ok := unitAliasTable[keyNoDot]; ok {
		return NormalizedUnit{
			Raw:          trimmed,
			Canonical:    def.canonical,
			Dimension:    def.dim,
			FactorToBase: def.factor,
			Known:        true,
		}
	}
	return NormalizedUnit{
		Raw:          trimmed,
		Canonical:    keyNoDot,
		Dimension:    DimUnknown,
		FactorToBase: 0,
		Known:        false,
	}
}

// ConvertQuantity converts qty from fromRaw unit to toRaw unit when physically valid.
// Incompatible dimensions (e.g. m2 -> m3, set -> ea, lump_sum -> ea, bag -> kg), unknown
// units, and missing units are never silently converted and return ok=false with a clear reason.
func ConvertQuantity(qty float64, fromRaw, toRaw string) (float64, bool, string) {
	if math.IsNaN(qty) || math.IsInf(qty, 0) {
		return 0, false, "invalid_quantity"
	}
	from := NormalizeUnit(fromRaw)
	to := NormalizeUnit(toRaw)

	if from.Canonical == "" || to.Canonical == "" {
		return 0, false, "missing_unit"
	}
	if !from.Known || !to.Known {
		return 0, false, fmt.Sprintf("unknown_unit:%s->%s", from.Raw, to.Raw)
	}
	if from.Canonical == to.Canonical {
		return qty, true, ""
	}
	if from.Dimension != to.Dimension {
		return 0, false, fmt.Sprintf("incompatible_units:%s(%s)->%s(%s)", from.Canonical, from.Dimension, to.Canonical, to.Dimension)
	}
	if from.FactorToBase <= 0 || to.FactorToBase <= 0 {
		return 0, false, "non_convertible_unit"
	}
	converted := qty * (from.FactorToBase / to.FactorToBase)
	// Round to 6 decimals to avoid IEEE-754 noise like 2.0000000000000004
	converted = math.Round(converted*1e6) / 1e6
	return converted, true, ""
}

// UnitsCompatible reports whether two units can be converted cleanly without extra physical info.
func UnitsCompatible(a, b string) (bool, string) {
	_, ok, reason := ConvertQuantity(1, a, b)
	return ok, reason
}
