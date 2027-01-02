package checkup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// Device Control asks for adb and ffprobe, and Vrooli carries no file for
// either. Both are optional: each costs its own row and nothing else.
func TestMissingToolFilesCostOnlyTheirOwnRows(t *testing.T) {
	root := testutil.Root(t)
	repo := testutil.Checkout()
	manifest, err := os.ReadFile(filepath.Join(repo, "scenarios", "device-control", ".vrooli", "service.json"))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(root, "scenarios", "device-control", ".vrooli", "service.json"), string(manifest))
	tools, _, err := hostcheck.Load(filepath.Join(root, "scenarios", "device-control", ".vrooli", "service.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name == "adb" || tool.Name == "ffprobe" {
			continue
		}
		testutil.Write(t, filepath.Join(root, "internal", "tools", tool.Name, "tool.json"), `{"name":"`+tool.Name+`","commands":["sh"]}`)
	}

	got, err := hostcheck.For(root, installation.Settings{}, installation.Closure{Scenarios: []installation.Member{{Name: "device-control"}}})
	if err != nil {
		t.Fatalf("a missing tool file failed the whole check: %v", err)
	}
	if len(got.Tools) != len(tools) {
		t.Fatalf("rows = %d, want one per declared tool (%d)", len(got.Tools), len(tools))
	}
	notKnown := map[string]bool{}
	rows := hostcheck.Inspect(root, hostcheck.Requirements{Tools: got.Tools})
	for _, row := range rows {
		if row.Status == hostcheck.NotKnown {
			notKnown[row.Name] = true
			if row.Detail == "" || row.Remediation == "" {
				t.Errorf("%s does not say why it is not known", row.Name)
			}
		}
	}
	if len(notKnown) != 2 || !notKnown["adb"] || !notKnown["ffprobe"] {
		t.Fatalf("not known = %v, want exactly adb and ffprobe", notKnown)
	}
	readiness := readinessdomain.Response{Hosts: rows}
	if verdict := verdict(readiness, Assess(readiness)); verdict != "ready" {
		t.Fatalf("two optional unknowns gave %q, want ready", verdict)
	}
}

func TestReadyNeedsEveryRequiredCheckToRunAndPass(t *testing.T) {
	cases := map[string]struct {
		hosts []readinessdomain.Host
		creds []readinessdomain.Credential
		want  string
	}{
		"nothing to check":         {want: "ready"},
		"required passed":          {hosts: []readinessdomain.Host{host("git", "tool", "ready", true)}, want: "ready"},
		"optional not known":       {hosts: []readinessdomain.Host{host("adb", "tool", hostcheck.NotKnown, false)}, want: "ready"},
		"required not known":       {hosts: []readinessdomain.Host{host("git", "tool", hostcheck.NotKnown, true)}, want: hostcheck.NotKnown},
		"required still checking":  {hosts: []readinessdomain.Host{host("credential_store", "credential_store", "pending", true)}, want: hostcheck.NotKnown},
		"required never answered":  {hosts: []readinessdomain.Host{host("credential_store", "credential_store", "unknown", true)}, want: hostcheck.NotKnown},
		"required missing wins":    {hosts: []readinessdomain.Host{host("git", "tool", hostcheck.NotKnown, true), host("curl", "tool", "missing", true)}, want: "missing"},
		"locked store":             {hosts: []readinessdomain.Host{host("credential_store", "credential_store", "locked", true)}, want: "missing"},
		"optional missing":         {hosts: []readinessdomain.Host{host("docker", "tool", "missing", false)}, want: "degraded"},
		"waits for a restart":      {hosts: []readinessdomain.Host{host("userns", "safeguard", "degraded", true)}, want: "degraded"},
		"required key checking":    {creds: []readinessdomain.Credential{credential("a", "vrooli/a", "key", true, "pending")}, want: hostcheck.NotKnown},
		"optional key checking":    {creds: []readinessdomain.Credential{credential("a", "vrooli/a", "key", false, "pending")}, want: "ready"},
		"required key not entered": {creds: []readinessdomain.Credential{credential("a", "vrooli/a", "key", true, "unconfigured")}, want: "missing"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			readiness := readinessdomain.Response{Hosts: tc.hosts, Credentials: tc.creds}
			if got := verdict(readiness, Assess(readiness)); got != tc.want {
				t.Fatalf("verdict = %q, want %q", got, tc.want)
			}
		})
	}
}
