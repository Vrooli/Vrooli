package supervision

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/coreset"
)

func TestComputeAlwaysRetainsOperationalRecoveryPlane(t *testing.T) {
	report := Compute("", coreset.Authority{Seed: []string{"writer"}, TrustedBase: []string{"writer"}})

	for _, name := range coreset.RequiredOperationalScenarios {
		if !contains(report.Seed, name) || !contains(report.CoreSet, name) || !contains(report.TrustedBase, name) {
			t.Errorf("required operational scenario %q missing from report: %+v", name, report)
		}
	}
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

	report := Compute(root, coreset.Authority{Seed: []string{"a-optional", "z-required"}, TrustedBase: []string{"a-optional", "z-required"}})
	if report.ClosureDigest == "" || !strings.HasPrefix(report.ClosureDigest, "sha256:") {
		t.Fatalf("closure digest = %q", report.ClosureDigest)
	}
	again := Compute(root, coreset.Authority{Seed: []string{"z-required", "a-optional"}, TrustedBase: []string{"z-required", "a-optional"}})
	if report.ClosureDigest != again.ClosureDigest {
		t.Fatalf("seed input order changed closure digest: %s != %s", report.ClosureDigest, again.ClosureDigest)
	}
	for _, member := range report.Members {
		if member.Name == "shared" && member.Kind == coreset.MemberKindScenario {
			if member.SupervisionIntent != coreset.IntentMustStart {
				t.Fatalf("shared supervision intent = %q, want %q; report=%+v", member.SupervisionIntent, coreset.IntentMustStart, report)
			}
			if len(member.AttributionChain) < 2 || member.AttributionChain[len(member.AttributionChain)-1].Source != "core.seed" {
				t.Fatalf("shared attribution chain lost its seed source: %+v", member.AttributionChain)
			}
			return
		}
	}
	t.Fatalf("shared dependency missing from supervision report: %+v", report)
}

func TestComputeImportantRootIsMonitorOnlyWhileCoreRemainsAutoStart(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"core-app":      `{"service":{"name":"core-app"}}`,
		"important-app": `{"service":{"name":"important-app"}}`,
	} {
		dir := filepath.Join(root, name, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report := Compute(root, coreset.Authority{
		Seed: []string{"core-app"}, TrustedBase: []string{"core-app"},
		Important:   []coreset.ComponentID{{Kind: coreset.MemberKindScenario, Name: "important-app"}},
		CoreMembers: []coreset.ComponentID{{Kind: coreset.MemberKindResource, Name: "core-db"}},
	})
	intents := map[string]string{}
	for _, member := range report.Members {
		intents[member.Kind+":"+member.Name] = member.SupervisionIntent
	}
	if intents["scenario:core-app"] != coreset.IntentMustStart {
		t.Fatalf("core intent=%q; want must_start", intents["scenario:core-app"])
	}
	if intents["resource:core-db"] != coreset.IntentMustStart {
		t.Fatalf("core resource intent=%q; want must_start", intents["resource:core-db"])
	}
	if intents["scenario:important-app"] != coreset.IntentTryStart {
		t.Fatalf("important intent=%q; want try_start", intents["scenario:important-app"])
	}
	var important coreset.Member
	for _, member := range report.Members {
		if member.Name == "important-app" {
			important = member
			break
		}
	}
	if len(important.AttributionChain) == 0 || important.AttributionChain[len(important.AttributionChain)-1].Source != "core.important" {
		t.Fatalf("important root attribution=%+v", important.AttributionChain)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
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

	report := Compute(root, coreset.Authority{Seed: []string{"ring-a"}, TrustedBase: []string{"ring-a"}})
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
