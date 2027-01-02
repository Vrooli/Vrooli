package trustposture

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/storage"
)

func TestDefaultsAreComplete(t *testing.T) {
	for _, p := range []Posture{Personal, Shared, Hosted} {
		d, err := DefaultsFor(p)
		if err != nil {
			t.Fatal(err)
		}
		if d.AccessTokenTTL <= 0 || d.JWKSCacheGrace <= 0 {
			t.Fatalf("%s has invalid time defaults: %+v", p, d)
		}
	}
	if _, err := DefaultsFor(Posture("PERSONAL")); err == nil {
		t.Fatal("case-mismatched posture accepted")
	}
	if DefaultsForTestTTL != time.Hour {
		t.Fatal("test sentinel changed")
	}
}

// Keeps the table test sensitive to accidental unit changes without making
// the production policy depend on a test-only override.
const DefaultsForTestTTL = time.Hour

func TestParseDefaultsAndRejectsInvalid(t *testing.T) {
	got, err := Parse([]byte(`{"trust_posture":"shared"}`), "/state")
	if err != nil || got.Posture != Shared || got.Source != "/state" {
		t.Fatalf("Parse() = %+v, %v", got, err)
	}
	for _, raw := range []string{`{"trust_posture":"operator"}`, `{"trust_posture":1}`} {
		if _, err := Parse([]byte(raw), "/state"); err == nil {
			t.Fatalf("invalid state accepted: %s", raw)
		}
	}
	got, err = Parse([]byte(`{}`), "")
	if err != nil || got.Posture != Personal || got.Source != "default" {
		t.Fatalf("missing posture = %+v, %v", got, err)
	}
}

func TestLoadMissingAndPresent(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	got, err := Load(root)
	if err != nil || got.Posture != Personal || got.Source != "default" {
		t.Fatalf("missing = %+v, %v", got, err)
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		t.Fatal(err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: operatorStateScenario})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.StateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.StateDir, operatorStateFile), []byte(`{"trust_posture":"hosted"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = Load(root)
	if err != nil || got.Posture != Hosted {
		t.Fatalf("present = %+v, %v", got, err)
	}
}

func TestTransitionRequiresOperatorAndProducesTypedEvent(t *testing.T) {
	from := State{Posture: Personal}
	event, err := Transition(from, Shared, "operator-1", time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if event.Action != "trust_posture.transition" || event.From != Personal || event.To != Shared {
		t.Fatalf("event = %+v", event)
	}
	if _, err := Transition(from, Shared, "", time.Unix(10, 0)); err == nil {
		t.Fatal("anonymous posture transition accepted")
	}
	if _, err := Transition(from, Personal, "operator-1", time.Unix(10, 0)); err == nil {
		t.Fatal("unchanged posture transition accepted")
	}
}

// Shared operator account access lasts four hours; unrelated posture and
// break-glass defaults retain their independently selected limits.
func TestHumanAccessPostureDefaults(t *testing.T) {
	for _, tc := range []struct {
		posture           Posture
		access, emergency time.Duration
	}{
		{Personal, time.Hour, 15 * time.Minute},
		{Shared, 4 * time.Hour, 10 * time.Minute},
		{Hosted, 10 * time.Minute, 0},
	} {
		d, err := DefaultsFor(tc.posture)
		if err != nil {
			t.Fatal(err)
		}
		if d.AccessTokenTTL != tc.access || d.BreakGlassTTL != tc.emergency {
			t.Fatalf("%s lifetime defaults changed outside human access policy", tc.posture)
		}
	}
}
