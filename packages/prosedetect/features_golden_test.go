package prosedetect

import (
	"encoding/json"
	"os"
	"testing"
)

// A shipped calibration is only as stable as the feature math under it. This
// test pins the exact vector for fixed inputs. If textmetrics changes a formula
// or this file changes one, the pin fails and every fitted calibration must be
// refit — which is the correct, loud outcome. Regenerate deliberately with
// PROSEDETECT_UPDATE_GOLDEN=1 and bump FeatureVersion.

type goldenCase struct {
	Text      string    `json:"text"`
	Words     int       `json:"words"`
	Sentences int       `json:"sentences"`
	Features  []Feature `json:"features"`
}

type goldenFile struct {
	Version string       `json:"version"`
	Cases   []goldenCase `json:"cases"`
}

var goldenTexts = []string{
	"",
	"Short one. Two words here.",
	"Contractions make a voice, don't they? I'd say it's the small words that carry a person.",
	humanSample,
	slopSample,
}

func TestFeaturesGolden(t *testing.T) {
	const path = "features_golden_test.json"
	current := goldenFile{Version: FeatureVersion}
	for _, text := range goldenTexts {
		vector := Features(text)
		current.Cases = append(current.Cases, goldenCase{
			Text: text, Words: vector.Words, Sentences: vector.Sentences, Features: vector.Features,
		})
	}
	if os.Getenv("PROSEDETECT_UPDATE_GOLDEN") == "1" {
		body, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(body, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Skip("golden vector file updated")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden vector file missing; run PROSEDETECT_UPDATE_GOLDEN=1 go test ./... (%v)", err)
	}
	var want goldenFile
	if err := json.Unmarshal(body, &want); err != nil {
		t.Fatal(err)
	}
	if want.Version != FeatureVersion {
		t.Fatalf("golden version %q != %q; regenerate", want.Version, FeatureVersion)
	}
	if len(want.Cases) != len(current.Cases) {
		t.Fatalf("golden case count changed: %d vs %d", len(want.Cases), len(current.Cases))
	}
	for i, got := range current.Cases {
		w := want.Cases[i]
		if got.Text != w.Text || got.Words != w.Words || got.Sentences != w.Sentences {
			t.Errorf("case %d shape changed: got %+v want %+v", i, got, w)
		}
		if len(got.Features) != len(w.Features) {
			t.Fatalf("case %d feature count changed", i)
		}
		for j := range got.Features {
			if got.Features[j] != w.Features[j] {
				t.Errorf("case %d feature %s changed: got %v want %v", i, got.Features[j].Name, got.Features[j].Value, w.Features[j].Value)
			}
		}
	}
}
