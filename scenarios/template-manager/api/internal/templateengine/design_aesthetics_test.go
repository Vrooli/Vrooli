package templateengine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestCanonicalAestheticTablesCarrySourceBackedRelationsAndFailures(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	known, issues := loadDesignAesthetics(root)
	if len(issues) != 0 {
		t.Fatalf("canonical aesthetic catalogue issues = %#v", issues)
	}
	if len(known) != 84 {
		t.Fatalf("selectable aesthetics = %d, want 84", len(known))
	}

	wantRows := map[string]int{
		"brand-object-fusions": 8, "design-history-timeline": 10, "futurisms": 13,
		"historic-movements": 17, "mood-print-looks": 10, "neighbouring-looks": 19,
		"poster-look-fusions": 5, "poster-looks-tested-recipes": 23, "reference-seeds": 20,
		"screen-internet": 16, "style-fusions": 8, "surfaces-materials-finishes": 21,
	}
	paths, err := filepath.Glob(filepath.Join(root, "templates", "design", "aesthetics", "*.json"))
	if err != nil || len(paths) != len(wantRows) {
		t.Fatalf("aesthetic table files = %d, want 12 (error: %v)", len(paths), err)
	}
	allIDs := make(map[string]struct{})
	comparisons := map[string]aestheticTestRecord{}
	rows, failures := 0, 0
	for table, expected := range wantRows {
		path := filepath.Join(root, "templates", "design", "aesthetics", table+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var catalog struct {
			Records []aestheticTestRecord `json:"records"`
		}
		if err := json.Unmarshal(data, &catalog); err != nil {
			t.Fatalf("decode %s: %v", table, err)
		}
		if len(catalog.Records) != expected {
			t.Errorf("%s records = %d, want %d", table, len(catalog.Records), expected)
		}
		rows += len(catalog.Records)
		for _, record := range catalog.Records {
			if _, exists := allIDs[record.ID]; exists {
				t.Errorf("duplicate record id %q", record.ID)
			}
			allIDs[record.ID] = struct{}{}
			if record.Kind == "comparison" {
				comparisons[record.Fields["pair"]] = record
			}
			wantFailures := []string{}
			for field, value := range record.Fields {
				if value != "" && (strings.Contains(field, "risk") || strings.Contains(field, "fail") || strings.Contains(field, "never") || strings.Contains(field, "avoid")) {
					wantFailures = append(wantFailures, value)
				}
			}
			sort.Strings(wantFailures)
			gotFailures := append([]string{}, record.FailureModes...)
			sort.Strings(gotFailures)
			if !reflect.DeepEqual(gotFailures, wantFailures) {
				t.Errorf("%s failureModes do not match its source fields: got %q, want %q", record.ID, gotFailures, wantFailures)
			}
			if len(wantFailures) > 0 {
				failures++
			}
		}
	}
	if rows != 170 {
		t.Fatalf("L12 table rows = %d, want the 170 source rows", rows)
	}
	if failures != 36 {
		t.Fatalf("source-backed failure modes = %d records, want 36", failures)
	}

	wantComparisons := map[string][]string{
		"Neo-Swiss / Japanese Swiss":                             {"neo-swiss", "japanese-swiss"},
		"Space age / synthwave / Y2K":                            {"space-age", "futurisms-80s-synthwave-vhs", "futurisms-y2k-futurism-y2k-chrome-later-cybercore"},
		"Ukiyo-e / Japanese Swiss":                               {"mood-print-looks-ukiyo-e", "japanese-swiss"},
		"Botanical / old masters":                                {"botanical", "poster-look-fusions-old-masters-oil-c-1400-1700"},
		"Hard tech / American dynamism / space age":              {"hard-tech", "american-dynamism", "space-age"},
		"Hard tech / tech spec":                                  {"hard-tech", "tech-spec"},
		"Chrome or glass: look or finish?":                       {"soft-focus-screened", "neo-swiss"},
		"Supergraphics / neo-Swiss stripes":                      {"supergraphics", "neo-swiss"},
		"Supergraphics / line and spectrum":                      {"supergraphics", "line-and-spectrum"},
		"Space age / ethereal":                                   {"space-age", "ethereal-night-glow"},
		"Neo-Swiss / bitmap poster":                              {"neo-swiss", "bitmap-editorial"},
		"Neo-Swiss / editorial brutalism":                        {"neo-swiss", "editorial-brutalism"},
		"Magazine cover / torn paper":                            {"magazine-cover", "torn-paper-portrait"},
		"Magazine cover / halftone poem / duotone anime":         {"magazine-cover", "halftone-poem", "duotone-anime"},
		"American dynamism / visible grid":                       {"american-dynamism", "visible-grid"},
		"Halftone poem / second world":                           {"halftone-poem", "second-world"},
		"Neo-Swiss / grainy gradient":                            {"neo-swiss", "grainy-gradient"},
		"Soft focus / motion blur sports":                        {"soft-focus-bare", "motion-blur-sports-poster-micrographics"},
		"Neubrutalism / web brutalism / neo-Swiss \"brutalist\"": {"screen-internet-neubrutalism", "screen-internet-web-brutalism", "neo-swiss"},
	}
	if len(comparisons) != 19 {
		t.Fatalf("comparison rows = %d, want 19", len(comparisons))
	}
	for pair, want := range wantComparisons {
		record, exists := comparisons[pair]
		if !exists {
			t.Errorf("missing comparison row %q", pair)
			continue
		}
		got := append([]string{}, record.DistinctFrom...)
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s distinctFrom = %q, want %q", pair, got, want)
		}
	}
	clay, err := os.ReadFile(filepath.Join(root, "templates/design/aesthetics/screen-internet.json"))
	if err != nil {
		t.Fatal(err)
	}
	var screen struct {
		Records []aestheticTestRecord `json:"records"`
	}
	if err := json.Unmarshal(clay, &screen); err != nil {
		t.Fatal(err)
	}
	var clayLinks []string
	for _, record := range screen.Records {
		if record.ID == "screen-internet-claymorphism" {
			clayLinks = record.DistinctFrom
		}
	}
	if !reflect.DeepEqual(clayLinks, []string{"screen-internet-neumorphism-viral-2020"}) {
		t.Errorf("Claymorphism distinctFrom = %q; L12 explicitly contrasts it with neumorphism", clayLinks)
	}
}

type aestheticTestRecord struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"`
	Fields       map[string]string `json:"fields"`
	DistinctFrom []string          `json:"distinctFrom"`
	FailureModes []string          `json:"failureModes"`
}

func TestAestheticSchemaRequiresBothSemanticFields(t *testing.T) {
	root := t.TempDir()
	copyAestheticSchema(t, root)
	for _, field := range []string{"distinctFrom", "failureModes"} {
		record := map[string]any{
			"id": "sample", "name": "Sample", "kind": "aesthetic", "look": map[string]string{
				"picture": "", "ground": "", "headlineFace": "", "colors": "", "repeatingDevice": "",
			}, "fields": map[string]string{}, "distinctFrom": []string{}, "failureModes": []string{}, "sources": []string{"test"},
		}
		delete(record, field)
		document := map[string]any{"id": "fixture", "source": "test", "section": "test", "records": []any{record}}
		if err := validateJSONSchema(root, "design-aesthetics.schema.json", document); err == nil {
			t.Errorf("schema accepted record without %s", field)
		}
	}
}

func TestAestheticLoaderRejectsRemovedAndUnknownComparisonRelations(t *testing.T) {
	for _, test := range []struct {
		name       string
		references []string
		want       string
	}{
		{name: "removed mapping", references: []string{}, want: "comparison must identify at least two aesthetic ids"},
		{name: "unknown id", references: []string{"missing-look", "known-look-aa"}, want: `unknown aesthetic id "missing-look"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			copyAestheticSchema(t, root)
			records := make([]map[string]any, 0, 61)
			for i := 0; i < 60; i++ {
				records = append(records, map[string]any{
					"id": "known-look", "name": "Known look", "kind": "aesthetic",
					"look":   map[string]string{"picture": "", "ground": "", "headlineFace": "", "colors": "", "repeatingDevice": ""},
					"fields": map[string]string{}, "distinctFrom": []string{}, "failureModes": []string{}, "sources": []string{"test"},
				})
			}
			// Keep ids unique while meeting the catalogue floor.
			for i := range records {
				records[i]["id"] = "known-look-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
			}
			records = append(records, map[string]any{
				"id": "comparison", "name": "Known comparison", "kind": "comparison", "fields": map[string]string{"pair": "A / B"},
				"distinctFrom": test.references, "failureModes": []string{}, "sources": []string{"test"},
			})
			document := map[string]any{"id": "fixture", "source": "test", "section": "test", "records": records}
			data, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(root, "templates/design/aesthetics/fixture.json"), string(data))
			_, issues := loadDesignAesthetics(root)
			joined := joinDesignIssues(issues)
			if !strings.Contains(joined, test.want) {
				t.Fatalf("loadDesignAesthetics() issues = %s, want %q", joined, test.want)
			}
		})
	}
}

func copyAestheticSchema(t *testing.T, root string) {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "schemas", "design-aesthetics.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".vrooli/schemas/design-aesthetics.schema.json"), string(schema))
}
