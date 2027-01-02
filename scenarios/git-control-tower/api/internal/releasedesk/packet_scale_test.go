package releasedesk

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Set GCT_PACKET_SNAPSHOT to a saved desk-open JSON response to repeat this
// check against an actual comparison without reading the repository or calling AI.
func TestFullScaleReleasePackets(t *testing.T) {
	var fixture struct {
		Areas []struct{ Key, Change, Label, Tagline string }
	}
	if path := os.Getenv("GCT_PACKET_SNAPSHOT"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
	}
	var snap Snapshot
	desk := Desk{}
	sums := map[string]CachedSummary{}
	for i := 0; i < 10; i++ {
		desk.Themes.Themes = append(desk.Themes.Themes, Theme{ID: fmt.Sprintf("t%d", i), Name: fmt.Sprintf("Theme %d", i)})
	}
	n := len(fixture.Areas)
	if n == 0 {
		n = 512
	}
	for i := 0; i < n; i++ {
		a := Area{Key: fmt.Sprintf("scenarios/product-feature-%03d", i), Change: "new"}
		evidence := "Adds a searchable release history for operators."
		if len(fixture.Areas) > 0 {
			row := fixture.Areas[i]
			a.Key, a.Change, a.Label = row.Key, row.Change, row.Label
			evidence = row.Tagline
			if evidence == "" {
				evidence = fmt.Sprintf("%s is %s in the pinned comparison.", a.Key, a.Change)
			}
		}
		snap.Areas = append(snap.Areas, a)
		theme := &desk.Themes.Themes[i%10]
		theme.AreaKeys = append(theme.AreaKeys, a.Key)
		sample := boundText(evidence+" "+strings.Repeat("Extra detail about this area. ", 15), 500)
		sums[a.Key] = CachedSummary{Result: AreaSummaryResult{Tagline: boundText(evidence, 100), Claims: []Claim{{Text: sample}, {Text: "Secondary evidence."}}}}
	}
	snap.Totals.Areas = n
	themes, err := ThemesTask(&desk, &snap, sums, "Preserve existing groupings.")
	if err != nil {
		t.Fatal(err)
	}
	var grouping struct{ Areas [][]any }
	if err = json.Unmarshal(themes.Packet, &grouping); err != nil {
		t.Fatal(err)
	}
	if len(grouping.Areas) != n {
		t.Fatalf("grouping has %d areas of %d", len(grouping.Areas), n)
	}
	var response strings.Builder
	response.WriteString("<gct_release_themes>")
	for _, th := range desk.Themes.Themes {
		fmt.Fprintf(&response, `<theme name="%s" tagline="Section tagline">`, th.Name)
		for _, key := range th.AreaKeys {
			response.WriteString("<area>")
			if err := xml.EscapeText(&response, []byte(key)); err != nil {
				t.Fatal(err)
			}
			response.WriteString("</area>")
		}
		response.WriteString("</theme>")
	}
	response.WriteString("</gct_release_themes>")
	// The governed workflow accepts 30,000 characters and binds 49,152 bytes.
	if response.Len() > 30000 {
		t.Fatalf("theme XML exceeds output bound: %d bytes", response.Len())
	}
	if _, err := ValidateThemes(themes, response.String()); err != nil {
		t.Fatal(err)
	}
	draft, err := DraftTask(&desk, &snap, sums, StyleFor(&snap), "v3.3.0", "")
	if err != nil {
		t.Fatal(err)
	}
	var writing struct{ Themes []struct{ Areas [][]any } }
	if err = json.Unmarshal(draft.Packet, &writing); err != nil {
		t.Fatal(err)
	}
	valid := map[string]bool{}
	for _, id := range draft.SourceIDs {
		valid[id] = true
	}
	seen := map[string]bool{}
	for _, th := range writing.Themes {
		for index, row := range th.Areas {
			key := row[0].(string)
			claim := row[2].(string)
			if index == 0 && len(claim) < 95 {
				t.Fatalf("section lead evidence too short: %q", claim)
			}
			if seen[key] || !valid[key] || !valid[key+"#1"] || valid[key+"#2"] || len(claim) < 24 {
				t.Fatalf("incorrect evidence for %s: %q", key, claim)
			}
			seen[key] = true
		}
	}
	if len(seen) != n || len(valid) != 2*n || len(draft.Packet) > MaxPacketBytes {
		t.Fatalf("%d areas, %d refs, %d bytes", len(seen), len(valid), len(draft.Packet))
	}
	section, err := SectionTask(&desk, &snap, sums, StyleFor(&snap), &Section{ID: "overview", Kind: "overview", Markdown: "Current operator text"}, "v3.3.0", "Keep the overview concise.")
	if err != nil {
		t.Fatal(err)
	}
	if len(section.Packet) > MaxPacketBytes || len(section.SourceIDs) != len(valid) || section.SectionID != "overview" {
		t.Fatal("overview regeneration lost comparison evidence")
	}
	t.Logf("%d areas, themes input %d bytes, complete theme XML %d bytes, draft input %d bytes, %d citable area/claim references", n, len(themes.Packet), response.Len(), len(draft.Packet), len(valid))
}
