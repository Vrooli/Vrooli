package hostreq

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

func TestResolvePlatformMatrixRetainsOperatorConfigAcrossManifestRecovery(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	operatorState := []byte(`{"version":"1.0.0","updated_at":"2026-11-22T00:00:00Z","host_safeguards":{"netconsole":{"opted_in":true,"config":{"target":"4200@192.0.2.10/eth0,4200@198.51.100.20/00:11:22:33:44:55"}}}}`)
	statePath := operatorStatePathForTest(t, root)
	if err := os.WriteFile(statePath, operatorState, 0o600); err != nil {
		t.Fatal(err)
	}
	testscenario.WriteProjectService(t, root, scenario.ServiceManifest{Service: scenario.ServiceMetadata{Name: "vrooli"}})
	scenarioPath := filepath.Join(root, "scenarios", "desktop-target")
	manifest := scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "desktop-target"},
		HostTools: []hostreqspec.Declaration{{
			Name: "triposr-source", Required: true, Reason: "pinned Linux data profile", When: []string{"develop"},
		}},
		HostSafeguards: []hostreqspec.Declaration{{
			Name: "netconsole", Required: false, Reason: "saved host telemetry target", When: []string{"develop"},
		}},
	}
	testscenario.WriteScenarioService(t, root, "desktop-target", manifest)
	manifestPath := filepath.Join(scenarioPath, ".vrooli", "service.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}

	resolve := func(platform string) Resolution {
		t.Helper()
		result, err := Resolve(root, home, ResolveOptions{
			ExcludeRoot: true, Environment: "production", When: "develop", Resources: "none", Scenarios: "none",
			ScenarioPaths: []string{scenarioPath}, Platform: platform, Architecture: "amd64",
		})
		if err != nil {
			t.Fatalf("Resolve(%q): %v", platform, err)
		}
		return result
	}
	const savedTarget = "4200@192.0.2.10/eth0,4200@198.51.100.20/00:11:22:33:44:55"
	for _, tc := range []struct {
		platform string
		wantOS   string
		eligible bool
	}{
		{platform: "linux", wantOS: "linux", eligible: true},
		{platform: "macos", wantOS: "macos", eligible: false},
		{platform: "darwin", wantOS: "macos", eligible: false},
		{platform: "windows", wantOS: "windows", eligible: false},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			result := resolve(tc.platform)
			tool := findRequirement(t, result.Tools, "triposr-source")
			if !hostreqspec.ContainsPlatform(tool.Platforms, "linux") {
				t.Fatalf("tool platform declaration = %v, want Linux-only support retained", tool.Platforms)
			}
			verdict := EvaluateEligibility(tool, TierDesktop, tc.wantOS, "amd64", true, true)
			if (verdict.Verdict == EligibilityEligible) != tc.eligible {
				t.Fatalf("%s eligibility = %+v, want eligible=%v", tc.platform, verdict, tc.eligible)
			}
			if !tc.eligible && !strings.Contains(verdict.Reason, `supports platforms linux; target platform is "`+tc.wantOS+`"`) {
				t.Fatalf("unsupported platform reason = %q", verdict.Reason)
			}
			safeguard := findRequirement(t, result.Safeguards, "netconsole")
			if got, ok := safeguard.ConfigString("target"); !ok || got != savedTarget {
				t.Fatalf("saved operator configuration = %q, %v; want same target on %s", got, ok, tc.platform)
			}
			if safeguard.OperatorChoice != hostreqspec.OperatorChoiceOptedIn || safeguard.Bundling != hostreqspec.BundlingProhibited {
				t.Fatalf("safeguard state = %+v; expected opted-in host-only capability", safeguard)
			}
		})
	}

	beforeLoss, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(root, home, ResolveOptions{ExcludeRoot: true, Resources: "none", Scenarios: "none", ScenarioPaths: []string{scenarioPath}, Platform: "linux"}); err == nil || !strings.Contains(err.Error(), "load scenario at") {
		t.Fatalf("missing scenario contract error = %v", err)
	}
	afterLoss, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(beforeLoss, afterLoss) {
		t.Fatalf("manifest loss changed saved operator work: err=%v", err)
	}
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, manifestBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := resolve("linux")
	if got, ok := findRequirement(t, recovered.Safeguards, "netconsole").ConfigString("target"); !ok || got != savedTarget {
		t.Fatalf("saved target after manifest recovery = %q, %v", got, ok)
	}
	if _, err := Resolve(root, home, ResolveOptions{Platform: "plan9"}); err == nil || !strings.Contains(err.Error(), "supported platforms are linux, macos, and windows") {
		t.Fatalf("unsupported OS selection error = %v", err)
	}
	if _, err := ResolveSafeguard(root, "netconsole", "plan9"); err == nil || !strings.Contains(err.Error(), "supported platforms are linux, macos, and windows") {
		t.Fatalf("focused safeguard unsupported OS selection error = %v", err)
	}
	finalState, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(beforeLoss, finalState) {
		t.Fatalf("unsupported OS selection changed saved operator work: err=%v", err)
	}
}
