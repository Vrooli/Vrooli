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
	wantWindows := `$env:VROOLI_INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.ps1'; irm https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.ps1 -ErrorAction Stop -OutFile "$env:TEMP\vrooli-bridge-node.ps1"; & "$env:TEMP\vrooli-bridge-node.ps1" -ControlPlaneUrl 'http://swarminator:18767' -Profile 'minimal' -NodeName 'my laptop'`
	if resolved.Commands.Windows != wantWindows {
		t.Fatalf("windows command:\n got %q\nwant %q", resolved.Commands.Windows, wantWindows)
	}
	if resolved.Command(TargetUnix) != wantUnix || resolved.Command(TargetWindows) != wantWindows {
		t.Fatal("Command did not select the resolved wrapper")
	}
}

func TestResolveSetsAComputerUpToRunAppsUnlessChosenOtherwise(t *testing.T) {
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
	if !strings.Contains(resolved.Commands.Unix, "--profile 'production'") || !strings.Contains(resolved.Commands.Windows, "-Profile 'production'") {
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
	got := ApprovalCommand("req one", []string{"amber", "two", "leaf"})
	want := "vrooli-bridge pair approve 'req one' --preset inventory --confirm amber --confirm two --confirm leaf"
	if got != want {
		t.Fatalf("ApprovalCommand = %q, want %q", got, want)
	}
}

func TestApprovalNeedsTheRequestAndAllThreeWords(t *testing.T) {
	if ApprovalCommand("", []string{"lamp", "river", "seven"}) != "" {
		t.Error("offered approval without a request id")
	}
	for _, words := range [][]string{nil, {"lamp", "river"}, {"lamp", " ", "seven"}, {"lamp", "river", "seven", "extra"}} {
		if ApprovalCommand("req", words) != "" {
			t.Errorf("offered approval with %v", words)
		}
	}
}

func TestMinimalInvitationKeepsTheReleaseAndLocalLimit(t *testing.T) {
	req := Request{
		ControlPlaneURL: "https://bridge.example.test",
		Profile:         "minimal", Limit: "look-only", ReleaseVersion: "v1.2.3-rc.1",
		InstallBaseURL: "https://raw.githubusercontent.com/Fork/Vrooli/main/install",
	}
	resolved, err := Resolve(req)
	if err != nil || !resolved.Matches(req) {
		t.Fatalf("unexpected resolution: %+v, %v", resolved, err)
	}
	const base = "https://raw.githubusercontent.com/Fork/Vrooli/v1.2.3-rc.1/install"
	for command, parts := range map[string][]string{
		resolved.Commands.Unix:    {base + "/bridge-node.sh", base + "/install.sh", "VROOLI_VERSION='v1.2.3-rc.1'", "--limit 'look-only'", "--profile 'minimal'", "BRIDGE_PAIRING_CODE=''"},
		resolved.Commands.Windows: {base + "/bridge-node.ps1", base + "/install.ps1", "-Version 'v1.2.3-rc.1'", "-Limit 'look-only'", "-Profile 'minimal'", "if ($env:BRIDGE_PAIRING_CODE)", "-ErrorAction Stop"},
	} {
		for _, part := range parts {
			if !strings.Contains(command, part) {
				t.Errorf("missing %q from %q", part, command)
			}
		}
	}
	for _, change := range []func(*Resolved){
		func(r *Resolved) { r.Version = "unknown" },
		func(r *Resolved) { r.Profile = "production" },
		func(r *Resolved) { r.Limit = "" },
		func(r *Resolved) { r.ReleaseVersion = "edge" },
		func(r *Resolved) { r.Commands.Unix = "" },
		func(r *Resolved) { r.Commands.Windows += " -Limit full-control" },
	} {
		changed := resolved
		change(&changed)
		if changed.Matches(req) {
			t.Errorf("accepted an unexpected command: %+v", changed)
		}
	}
}

func TestInvalidLimitsAndFloatingVersionsDoNotProduceCommands(t *testing.T) {
	for _, req := range []Request{
		{Limit: "read-only"}, {Limit: " "}, {ReleaseVersion: "edge"}, {ReleaseVersion: "latest"},
		{ReleaseVersion: "v1"}, {ReleaseVersion: "v1.2.3/../main"},
		{ReleaseVersion: "v1.2.3", InstallBaseURL: "https://example.test/v2.0.0/install"},
		{ReleaseVersion: "v1.2.3", InstallBaseURL: "http://example.test/main/install"},
	} {
		req.ControlPlaneURL = "https://desktop.example.test"
		if got, err := Resolve(req); err == nil || got.Commands != (Commands{}) {
			t.Errorf("accepted %+v: %+v, %v", req, got, err)
		}
	}
}

func TestResolveCarriesTheControllerReleaseSource(t *testing.T) {
	req := Request{
		ControlPlaneURL: "http://192.168.1.173:18767",
		Profile:         "minimal", Limit: "look-only", ReleaseVersion: "v1.2.3",
		InstallBaseURL: "https://raw.githubusercontent.com/Fork/Vrooli/main/install",
		ReleaseBaseURL: "https://releases.example.test/v1.2.3",
	}
	resolved, err := Resolve(req)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.ReleaseBaseURL != "https://releases.example.test/v1.2.3" || !resolved.Matches(req) {
		t.Fatalf("release base not carried: %#v", resolved)
	}
	if !strings.Contains(resolved.Commands.Unix, `VROOLI_RELEASE_BASE_URL='https://releases.example.test/v1.2.3'`) {
		t.Fatalf("unix release base missing: %q", resolved.Commands.Unix)
	}
	if !strings.Contains(resolved.Commands.Windows, `-ReleaseBaseUrl 'https://releases.example.test/v1.2.3'`) {
		t.Fatalf("windows release base missing: %q", resolved.Commands.Windows)
	}
	// A changed or insecure release origin must not be accepted as a match.
	changed := resolved
	changed.ReleaseBaseURL = "https://elsewhere.example.test/v1.2.3"
	if changed.Matches(req) {
		t.Fatal("accepted a different release base")
	}
	for _, bad := range []string{"http://releases.example.test/v1.2.3", "https://user:pass@releases.example.test", "https://releases.example.test/v1.2.3?x=1"} {
		if _, err := Resolve(Request{ControlPlaneURL: "http://cp:18767", ReleaseBaseURL: bad}); err == nil {
			t.Errorf("accepted release base %q", bad)
		}
	}
	// A controller may serve its own release over its own HTTP origin because
	// the controller is the trust anchor for that LAN download.
	local, err := Resolve(Request{ControlPlaneURL: "http://192.168.1.173:18767", ReleaseBaseURL: "http://192.168.1.173:18767/public/bridge/release/v1.2.3"})
	if err != nil || local.ReleaseBaseURL != "http://192.168.1.173:18767/public/bridge/release/v1.2.3" {
		t.Fatalf("controller-served release base rejected: %#v, %v", local, err)
	}
}

func TestInventoryGrantMatchesExactly(t *testing.T) {
	for _, scopes := range [][]string{{"vrooli:read", "vrooli-bridge:read"}, {"vrooli-bridge:read", "vrooli:read"}} {
		if !IsInventory(scopes) {
			t.Errorf("refused %v", scopes)
		}
	}
	for _, scopes := range [][]string{nil, {"*"}, {"*:read"}, {"vrooli:*", "vrooli-bridge:read"}, {"vrooli:read"}, {"vrooli:read", "vrooli:read"}, {"vrooli:read", "vrooli-bridge:read", "demo:read"}} {
		if IsInventory(scopes) {
			t.Errorf("accepted %v", scopes)
		}
	}
}

func TestPrivateLANTLSEndpointMatchesOnlyTheDirectPrivateListener(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://192.168.1.20:18767":      true,
		"https://10.0.0.9:18767/":         true,
		"https://172.16.0.2:18767":        true,
		"https://127.0.0.1:18767":         true,
		"https://[fd00::1]:18767":         true,
		"http://192.168.1.20:18767":       false,
		"https://192.168.1.20:8443":       false,
		"https://192.168.1.20":            false,
		"https://desk.example.test:18767": false,
		"https://8.8.8.8:18767":           false,
		"https://user@192.168.1.20:18767": false,
		"https://192.168.1.20:18767/api":  false,
		"https://192.168.1.20:18767?x=1":  false,
		"https://192.168.1.20:18767#x":    false,
	} {
		if got := PrivateLANTLSEndpoint(raw); got != want {
			t.Errorf("PrivateLANTLSEndpoint(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestResolveDoesNotPassAgentFlagsToBootstrapScripts(t *testing.T) {
	req := Request{
		ControlPlaneURL: "https://192.168.1.20:18767/",
		Profile:         "minimal", Limit: "look-only", ReleaseVersion: "v1.2.3",
		InstallBaseURL: "https://raw.githubusercontent.com/Vrooli/Vrooli/main/install",
	}
	resolved, err := Resolve(req)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if strings.Contains(resolved.Commands.Windows, "--lan-tls") || !resolved.Matches(req) {
		t.Fatalf("bootstrap should preserve the URL without unsupported agent flags: %#v", resolved)
	}
	if strings.Contains(resolved.Commands.Unix, "--lan-tls") {
		t.Fatalf("UNIX command opted into Windows-only transport: %q", resolved.Commands.Unix)
	}
	for _, ordinary := range []string{
		"http://192.168.1.20:18767",
		"https://192.168.1.20:8443",
		"https://desk.example.test:18767",
		"https://8.8.8.8:18767",
	} {
		other := req
		other.ControlPlaneURL = ordinary
		got, err := Resolve(other)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", ordinary, err)
		}
		if strings.Contains(got.Commands.Windows, "--lan-tls") || strings.Contains(got.Commands.Unix, "--lan-tls") {
			t.Errorf("ordinary link %q was upgraded: %#v", ordinary, got.Commands)
		}
		if !got.Matches(other) {
			t.Errorf("ordinary link %q did not match its resolution", ordinary)
		}
	}
}
