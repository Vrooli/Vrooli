package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestSavedAudit replays the operator's hand classifications when the work
// folder is present. It is opt-in because delivered brands change this data.
func TestSavedAudit(t *testing.T) {
	file := os.Getenv("BRAND_AUDIT")
	if file == "" {
		t.Skip("set BRAND_AUDIT to the audit JSON")
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var rows []struct{ S, Truth string }
	if e = json.Unmarshal(data, &rows); e != nil {
		t.Fatal(e)
	}
	expected := map[string]string{"template icon": "tpl", "own icon": "own", "no icon linked": "missing", "link broken": "broken", "no web page": "na", "partly template": "part"}
	counts := map[string]int{}
	for _, r := range rows {
		a, e := Inspect(r.S, filepath.Join("../../../../", r.S), Policy{})
		if e != nil {
			t.Error(e)
			continue
		}
		if a.Kind != expected[r.Truth] {
			t.Errorf("%s: got %s, expected %s", r.S, a.Kind, r.Truth)
		}
		counts[a.Kind]++
		if a.Answers["tab"].Kind == "w" {
			t.Log(r.S, a.Answers["tab"].Text)
		}
	}
	t.Log(len(rows), counts)
}
