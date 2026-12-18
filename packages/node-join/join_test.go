package nodejoin

import (
	"strings"
	"testing"
)

func TestResolveRendersExactCopyableCommands(t *testing.T) {
	resolved, err := Resolve(Request{
		ControlPlaneURL: "http://swarminator:18767/",
		NodeName:        "my laptop",
		Profile:         "presence",
		InstallBaseURL:  "https://raw.githubusercontent.com/Fork/Vrooli/main/install/",
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Version != SchemaVersion || resolved.Profile != "minimal" || resolved.ControlPlaneURL != "http://swarminator:18767" {
		t.Fatalf("resolved metadata = %#v", resolved)
	}
	if resolved.InstallBaseURL != "https://raw.githubusercontent.com/Fork/Vrooli/main/install" {
		t.Fatalf("install base = %q", resolved.InstallBaseURL)
	}
	wantUnix := "curl -fsSL https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.sh | VROOLI_INSTALL_SCRIPT_URL='https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.sh' sh -s -- --control-plane-url 'http://swarminator:18767' --profile 'minimal' --node-name 'my laptop'"
	if resolved.Commands.Unix != wantUnix {
		t.Fatalf("unix command:\n got %q\nwant %q", resolved.Commands.Unix, wantUnix)
	}
	wantWindows := `$env:VROOLI_INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.ps1'; irm https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.ps1 -OutFile "$env:TEMP\vrooli-bridge-node.ps1"; & "$env:TEMP\vrooli-bridge-node.ps1" -ControlPlaneUrl 'http://swarminator:18767' -Profile 'minimal' -NodeName 'my laptop'`
	if resolved.Commands.Windows != wantWindows {
		t.Fatalf("windows command:\n got %q\nwant %q", resolved.Commands.Windows, wantWindows)
	}
	if resolved.Command(TargetUnix) != wantUnix || resolved.Command(TargetWindows) != wantWindows {
		t.Fatal("Command did not select the resolved wrapper")
	}
}

func TestResolveDefaultsToMinimalAndCanonicalBase(t *testing.T) {
	resolved, err := Resolve(Request{ControlPlaneURL: "https://bridge.example.test"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Profile != DefaultProfile || resolved.InstallBaseURL != DefaultInstallBaseURL {
		t.Fatalf("defaults = profile %q base %q", resolved.Profile, resolved.InstallBaseURL)
	}
	if strings.Contains(resolved.Commands.Unix, "--node-name") || strings.Contains(resolved.Commands.Windows, "-NodeName") {
		t.Fatal("blank node name emitted a node-name flag")
	}
	if !strings.Contains(resolved.Commands.Unix, "--profile 'minimal'") || !strings.Contains(resolved.Commands.Windows, "-Profile 'minimal'") {
		t.Fatal("default profile was not rendered into both commands")
	}
}

func TestResolveQuotesApostrophesAndPairingCodeEnv(t *testing.T) {
	resolved, err := Resolve(Request{
		ControlPlaneURL: "http://cp/o'brien:18767",
		NodeName:        "O'Brien laptop",
		Profile:         "development",
		PairingCode:     "AB'12-CD34",
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !strings.Contains(resolved.Commands.Unix, `--control-plane-url 'http://cp/o'\''brien:18767'`) {
		t.Fatalf("unix control-plane quoting = %q", resolved.Commands.Unix)
	}
	if !strings.Contains(resolved.Commands.Unix, `--node-name 'O'\''Brien laptop'`) {
		t.Fatalf("unix node-name quoting = %q", resolved.Commands.Unix)
	}
	if !strings.Contains(resolved.Commands.Unix, `BRIDGE_PAIRING_CODE='AB'\''12-CD34'`) {
		t.Fatalf("unix pairing code env = %q", resolved.Commands.Unix)
	}
	if !strings.Contains(resolved.Commands.Windows, `-ControlPlaneUrl 'http://cp/o''brien:18767'`) {
		t.Fatalf("windows control-plane quoting = %q", resolved.Commands.Windows)
	}
	if !strings.Contains(resolved.Commands.Windows, `$env:BRIDGE_PAIRING_CODE = 'AB''12-CD34'`) {
		t.Fatalf("windows pairing code env = %q", resolved.Commands.Windows)
	}
	for _, command := range []string{resolved.Commands.Unix, resolved.Commands.Windows} {
		if strings.Contains(command, "pair redeem") || strings.Contains(command, "--code") {
			t.Fatalf("pairing code leaked into join argv: %q", command)
		}
	}
}

func TestResolveRejectsInvalidInputs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		request Request
		want    string
	}{
		{"missing endpoint", Request{}, "required"},
		{"bad scheme", Request{ControlPlaneURL: "ssh://bridge.test"}, "http:// or https://"},
		{"credentials", Request{ControlPlaneURL: "http://user:pass@bridge.test"}, "credentials"},
		{"query", Request{ControlPlaneURL: "http://bridge.test/?x=1"}, "query or fragment"},
		{"unknown profile", Request{ControlPlaneURL: "http://bridge.test", Profile: "staging"}, "unknown setup profile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Resolve(tc.request); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Resolve error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestParseTargetAcceptsOperatorSpellings(t *testing.T) {
	for _, raw := range []string{"", "unix", "linux", "macOS", "darwin"} {
		if target, err := ParseTarget(raw); err != nil || target != TargetUnix {
			t.Fatalf("ParseTarget(%q) = %q, %v", raw, target, err)
		}
	}
	for _, raw := range []string{"windows", "Win", " WINDOWS "} {
		if target, err := ParseTarget(raw); err != nil || target != TargetWindows {
			t.Fatalf("ParseTarget(%q) = %q, %v", raw, target, err)
		}
	}
	if _, err := ParseTarget("plan9"); err == nil || !strings.Contains(err.Error(), "unix or windows") {
		t.Fatalf("ParseTarget(plan9) error = %v", err)
	}
}

func TestApprovalCommandQuotesUnsafeTokens(t *testing.T) {
	got := ApprovalCommand("req one", []string{"amber", "two"}, "operate")
	want := "vrooli-bridge pair approve 'req one' --preset operate --confirm amber --confirm two"
	if got != want {
		t.Fatalf("ApprovalCommand = %q, want %q", got, want)
	}
}
