package supervision

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/api-core/coreset"
)

func TestAnAppWithoutAReadableFileStaysInTheSet(t *testing.T) {
	report := computeFrom(t.TempDir(), coreset.Authority{Seed: []string{"writer"}, TrustedBase: []string{"writer"}})
	if len(report.Members) != 1 || report.Members[0].Name != "writer" || report.LoadErrors["writer"] == "" {
		t.Fatalf("report = %+v, want writer with the reason its needs are unknown", report)
	}
}

func computeFrom(root string, authority coreset.Authority) coreset.Report {
	return Compute(Input{Authority: authority, Load: FromFolder(root)})
}

func TestComputeSharedDependencyUsesStrongestSupervisionIntent(t *testing.T) {
	root := t.TempDir()
	writeManifest := func(name, body string) {
		t.Helper()
		dir := filepath.Join(root, name, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The try_start parent sorts first deliberately. The later required edge
	// must still upgrade the shared member to the critical supervision mode.
	writeManifest("a-optional", `{"service":{"name":"a-optional"},"dependencies":{"scenarios":{"shared":{"enabled":true,"required":false,"startup_policy":"try_start"}}}}`)
	writeManifest("z-required", `{"service":{"name":"z-required"},"dependencies":{"scenarios":{"shared":{"enabled":true,"required":true,"startup_policy":"must_start"}}}}`)
	writeManifest("shared", `{"service":{"name":"shared"}}`)

	report := computeFrom(root, coreset.Authority{Seed: []string{"a-optional", "z-required"}, TrustedBase: []string{"a-optional", "z-required"}})
	if report.ClosureDigest == "" || !strings.HasPrefix(report.ClosureDigest, "sha256:") {
		t.Fatalf("closure digest = %q", report.ClosureDigest)
	}
	again := computeFrom(root, coreset.Authority{Seed: []string{"z-required", "a-optional"}, TrustedBase: []string{"z-required", "a-optional"}})
	if report.ClosureDigest != again.ClosureDigest {
		t.Fatalf("seed input order changed closure digest: %s != %s", report.ClosureDigest, again.ClosureDigest)
	}
	for _, member := range report.Members {
		if member.Name == "shared" && member.Kind == coreset.MemberKindScenario {
			if member.SupervisionIntent != coreset.IntentMustStart {
				t.Fatalf("shared supervision intent = %q, want %q; report=%+v", member.SupervisionIntent, coreset.IntentMustStart, report)
			}
			if len(member.AttributionChain) < 2 || member.AttributionChain[len(member.AttributionChain)-1].Source != coreset.SourceLocked {
				t.Fatalf("shared attribution chain lost its source: %+v", member.AttributionChain)
			}
			return
		}
	}
	t.Fatalf("shared dependency missing from supervision report: %+v", report)
}

func TestWhatAPersonDecidedNarrowsTheSet(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"home": `{"service":{"name":"home"},"dependencies":{
			"scenarios":{"away":{"enabled":true,"required":true},"sleeper":{"enabled":true,"startup_policy":"try_start"},"held":{"enabled":true,"required":true}},
			"resources":{"music":{"enabled":true,"startup_policy":"try_start"},"records":{"enabled":true,"required":true}}}}`,
		"away": `{"service":{"name":"away"}}`, "sleeper": `{"service":{"name":"sleeper"}}`, "held": `{"service":{"name":"held"}}`,
	} {
		dir := filepath.Join(root, name, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report := Compute(Input{
		Authority: coreset.Authority{Seed: []string{"home"}},
		Load:      FromFolder(root),
		Refuses:   func(id coreset.ComponentID) bool { return id.Name == "away" || id.Name == "music" },
		Sleeps:    func(id coreset.ComponentID) bool { return id.Name == "sleeper" || id.Name == "held" },
	})
	var names []string
	for _, member := range report.Members {
		names = append(names, member.Name)
		if source := member.AttributionChain[len(member.AttributionChain)-1].Source; source != coreset.SourceAlwaysOn {
			t.Errorf("%s is kept up because of %q, want %q", member.Name, source, coreset.SourceAlwaysOn)
		}
	}
	slices.Sort(names)
	if want := []string{"held", "home", "records"}; !slices.Equal(names, want) {
		t.Fatalf("kept up = %v, want %v", names, want)
	}
}

func TestComputeOptionalCycleKeepsTheFullClosure(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		dir := filepath.Join(root, name, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The 2026-11-20 shape: two scenarios that optionally start each other, plus a dependency only one of them reaches.
	write("ring-a", `{"service":{"name":"ring-a"},"dependencies":{"scenarios":{"ring-b":{"enabled":true,"required":false,"startup_policy":"try_start"},"leaf":{"enabled":true,"required":true,"startup_policy":"must_start"}}}}`)
	write("ring-b", `{"service":{"name":"ring-b"},"dependencies":{"scenarios":{"ring-a":{"enabled":true,"required":false,"startup_policy":"try_start"}}}}`)
	write("leaf", `{"service":{"name":"leaf"}}`)

	report := computeFrom(root, coreset.Authority{Seed: []string{"ring-a"}, TrustedBase: []string{"ring-a"}})
	if msg, ok := report.LoadErrors["closure"]; ok {
		t.Fatalf("optional cycle fell back to the seed set: %s", msg)
	}
	for _, want := range []string{"ring-b", "leaf"} {
		found := false
		for _, m := range report.Members {
			if m.Name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s missing from supervision closure: %+v", want, report.Members)
		}
	}
}
