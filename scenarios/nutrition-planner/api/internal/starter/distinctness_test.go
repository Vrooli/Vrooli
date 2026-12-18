package starter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// This is a source-catalog baseline, not qualification: ingredient IDs are
// normalized while amounts, method steps, and recipe provenance remain visible
// for human review. Similarity is a review prompt and never an automatic count.
type ingredientRecord struct {
	FoodID      string `json:"food_id"`
	Name        string `json:"name"`
	Amount      string `json:"amount"`
	Unit        string `json:"unit"`
	Preparation string `json:"preparation,omitempty"`
}

type methodRecord struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Steps []string `json:"steps"`
}

func TestPlantStarterDistinctnessBaseline(t *testing.T) {
	type record struct {
		Key          string             `json:"key"`
		Revision     int64              `json:"revision"`
		Name         string             `json:"name"`
		SourceURL    string             `json:"source_url,omitempty"`
		Attribution  string             `json:"attribution"`
		Rights       string             `json:"rights"`
		Yield        string             `json:"yield"`
		Slots        []string           `json:"meal_slots"`
		Groups       []string           `json:"groups"`
		Ingredients  []ingredientRecord `json:"ingredients"`
		Methods      []methodRecord     `json:"methods"`
		Fingerprints struct {
			Ingredients string `json:"ingredients_sha256"`
			Method      string `json:"method_sha256"`
		} `json:"fingerprints"`
		ProvenanceStatus string `json:"provenance_status"`
	}
	var records []record
	for _, m := range recipes() {
		if !hasString(m.input.Groups, "plant") {
			continue
		}
		ids := make([]string, 0, len(m.input.Ingredients))
		for _, item := range m.input.Ingredients {
			ids = append(ids, item.ID)
		}
		sort.Strings(ids)
		method := make([]string, 0)
		methods := make([]methodRecord, 0, len(m.input.Methods))
		for _, mth := range m.input.Methods {
			stepRecord := methodRecord{ID: mth.ID, Name: mth.Name}
			for _, step := range mth.Steps {
				text := normalize(step.Title + " " + step.Instruction)
				method = append(method, text)
				stepRecord.Steps = append(stepRecord.Steps, text)
			}
			methods = append(methods, stepRecord)
		}
		method = compact(method)
		source := m.source()
		if m.input.SourceURL == "" && m.input.CuratedSource == nil && source.Rights != "authorship_evidence_required" {
			t.Fatalf("recipe %s without source evidence must not claim copy rights: %+v", m.key, source)
		}
		if m.input.CuratedSource != nil && source.Rights != m.input.CuratedSource.Rights {
			t.Fatalf("recipe %s must preserve the rights evidence declared with its catalog entry: %+v", m.key, source)
		}
		if m.input.SourceURL != "" && m.input.CuratedSource == nil && source.Rights != "source_rights_review_required" {
			t.Fatalf("recipe %s with a source URL must retain pending rights review: %+v", m.key, source)
		}
		r := record{
			Key: m.key, Revision: source.Revision, Name: m.input.Name,
			SourceURL: m.input.SourceURL, Attribution: source.Attribution, Rights: source.Rights,
			Yield: m.input.CanonicalYield, Slots: sorted(m.input.MealSlots), Groups: sorted(m.input.Groups),
			Methods: methods,
			Fingerprints: struct {
				Ingredients string `json:"ingredients_sha256"`
				Method      string `json:"method_sha256"`
			}{Ingredients: fingerprint(strings.Join(ids, "\n")), Method: fingerprint(strings.Join(method, "\n"))},
			ProvenanceStatus: source.Rights,
		}
		for _, item := range m.input.Ingredients {
			r.Ingredients = append(r.Ingredients, ingredientRecord{item.ID, item.Name, item.Amount, item.Unit, item.Preparation})
		}
		records = append(records, r)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Key < records[j].Key })
	if len(records) != 101 {
		t.Fatalf("expected source baseline of 101 plant recipes, got %d", len(records))
	}
	for i := range records {
		for j := i + 1; j < len(records); j++ {
			a, b := records[i], records[j]
			if a.Fingerprints.Ingredients == b.Fingerprints.Ingredients {
				t.Logf("EXACT ingredient identity overlap %s <> %s (%s)", a.Key, b.Key, a.Fingerprints.Ingredients)
				continue
			}
			aIDs, bIDs := ingredientIDs(a.Ingredients), ingredientIDs(b.Ingredients)
			overlap := intersectionCount(aIDs, bIDs)
			denom := len(aIDs)
			if len(bIDs) > denom {
				denom = len(bIDs)
			}
			if denom > 0 && float64(overlap)/float64(denom) >= 0.7 {
				t.Logf("REVIEW ingredient overlap %s <> %s (%d shared; max=%d; method=%t)", a.Key, b.Key, overlap, denom, a.Fingerprints.Method == b.Fingerprints.Method)
			}
		}
	}
	result := struct {
		SchemaVersion int      `json:"schema_version"`
		CatalogSource string   `json:"catalog_source"`
		Revision      int64    `json:"catalog_revision"`
		RecordCount   int      `json:"record_count"`
		Records       []record `json:"records"`
	}{1, "api/internal/starter", 1, len(records), records}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("NOOCH_CATALOG_BASELINE_OUT"); path != "" {
		if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
			t.Fatalf("write catalog baseline: %v", err)
		}
	} else {
		t.Logf("JSON_BASELINE %s", encoded)
	}
}

func normalize(value string) string { return strings.Join(strings.Fields(strings.ToLower(value)), " ") }

func fingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func compact(values []string) []string {
	out := values[:0]
	for _, value := range values {
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func sorted(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func intersectionCount(a, b []string) int {
	set := make(map[string]bool, len(a))
	for _, value := range a {
		set[value] = true
	}
	n := 0
	for _, value := range b {
		if set[value] {
			n++
		}
	}
	return n
}

func ingredientIDs(items []ingredientRecord) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.FoodID)
	}
	return ids
}

func hasString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
