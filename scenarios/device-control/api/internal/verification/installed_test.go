package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func TestDesktopVerificationRequiresPackagedRuntime(t *testing.T) { // [REQ:DVC-P0-031]
	for _, dir := range []string{"", "resources/playwright", t.TempDir()} {
		w := newWorker(environment.MapReader{"VROOLI_DESKTOP_MODE": "true", "PLAYWRIGHT_BROWSERS_PATH": dir})
		if w.reason != "worker_assets_unavailable" || w.provisioned() {
			t.Fatalf("desktop accepted missing, relative or incomplete runtime %q", dir)
		}
	}
}

// Qualify the installed artifact in a clean home with an isolated owner
// namespace. There is no live socket or public DNS in this journey.
func TestInstalledVerificationClient(t *testing.T) {
	client := os.Getenv("VROOLI_INSTALLED_VERIFICATION_CLIENT")
	if client == "" {
		t.Skip("requires an extracted service client")
	}
	s, _ := fixtureService(t)
	s.policy = loadPolicy(environment.OSReader{})
	if os.Getenv("VROOLI_EXPECT_MISSING_SETTINGS") == "1" {
		if s.policy.slots(time.Now()) != 0 {
			t.Fatal("missing release settings acquired local or leased capacity")
		}
		t.Log("READY missing retained settings close admission")
		return
	}
	w := newWorker(environment.OSReader{})
	s.origins = []string{"https://example.com"}
	good := fixtureTLS(t, string(healthy))
	pages := map[string]source{"candidate": fixtureTLS(t, string(broken))}
	sample := os.Getenv("VROOLI_VERIFICATION_SAMPLE_DIR")
	var sampleInput []byte
	if sample != "" {
		read := func(name string) []byte {
			t.Helper()
			body, err := os.ReadFile(filepath.Join(sample, name))
			if err != nil {
				t.Fatal(err)
			}
			return body
		}
		sampleInput = read("check.json")
		if in, err := contract.ParseInput(sampleInput); err != nil || in.URL != "https://example.com/release" {
			t.Fatal("use the isolated https://example.com/release sample URL and a valid check.json")
		}
		for _, name := range []string{"before", "after"} {
			pages["sample-"+name] = fixtureTLS(t, string(read(name+".html")))
		}
	}
	s.execute = func(ctx context.Context, in contract.Input, r *contract.Report, _ source) map[string][]byte {
		if in.Fixture() {
			return w.execute(ctx, in, r, openBroker)
		}
		connect := pages[r.Key]
		if connect == nil {
			connect = good
		}
		return w.execute(ctx, in, r, connect)
	}
	t.Setenv("VROOLI_VARIANT", "verify-"+uuid.NewString()[:8])
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "device-control")
	listener, err := localhttp.Listen(localhttp.ScenarioNamespace("device-control"))
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: router(s), ReadHeaderTimeout: time.Second}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	defer func() { _ = server.Close(); <-done }()
	dir := t.TempDir()
	if out := os.Getenv("VROOLI_VERIFICATION_FIXTURE_OUTPUT"); out != "" {
		dir = out
	}
	run := func(want int, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), client, args...)
		cmd.Dir = dir
		raw, err := cmd.CombinedOutput()
		var status *exec.ExitError
		if (err != nil && !errors.As(err, &status)) || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("expected exit %d: %v %s", want, err, raw)
		}
		t.Logf("exit %d %s", want, raw)
		return raw
	}
	if os.Getenv("VROOLI_EXPECT_VERIFICATION_REFUSAL") == "1" {
		if !bytes.Contains(run(2, "--ready"), []byte("worker_assets_unavailable")) {
			t.Fatal("expected worker integrity refusal")
		}
		return
	}
	run(0, "--ready")
	input := []byte(`{"url":"https://example.com/release","profile":"standard","expect_text":"Ready","interaction":{"click":"Show details","expect_text":"Details"}}`)
	if err := os.WriteFile(filepath.Join(dir, "check.json"), input, 0o600); err != nil {
		t.Fatal(err)
	}
	run(0, "--ci", "check.json", "--key", "baseline", "--out", "baseline")
	run(1, "--ci", "check.json", "--key", "candidate", "--out", "candidate", "--against", "baseline")
	run(0, "--ci", "check.json", "--key", "repair", "--out", "repair", "--against", "candidate")
	for _, pair := range []struct {
		dir                string
		regressions, fixes int
	}{{"candidate", 12, 0}, {"repair", 0, 12}} {
		data, err := os.ReadFile(filepath.Join(dir, pair.dir, "comparison.json"))
		var diff contract.Comparison
		if err != nil || json.Unmarshal(data, &diff) != nil || diff.Regressions != pair.regressions || diff.Fixes != pair.fixes || len(diff.Evidence) != 2 {
			t.Fatalf("unexpected change set for %s", pair.dir)
		}
	}
	run(2, "--ci", "check.json", "--key", "repair", "--out", "baseline")
	// Preserve the baseline used as an example. Substitute a changed image
	// only in an isolated copy and ensure we refuse before starting a job.
	badDir := t.TempDir()
	if err := os.CopyFS(badDir, os.DirFS(filepath.Join(dir, "baseline"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "evidence", "mobile.jpg"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(run(2, "--ci", "check.json", "--key", "changed", "--out", "invalid", "--against", badDir), []byte("previous evidence")) {
		t.Fatal("expected changed baseline refusal")
	}
	if sample != "" {
		dir = filepath.Join(dir, "sample")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "check.json"), sampleInput, 0o600); err != nil {
			t.Fatal(err)
		}
		run(1, "--ci", "check.json", "--key", "sample-before", "--out", "before")
		run(0, "--ci", "check.json", "--key", "sample-after", "--out", "after", "--against", "before")
		// The optional public sample omits private diagnostics. Leave ordinary
		// local CI reports intact. LPBS verifies the resulting bytes against
		// its own buyer manifest before projecting a downloadable example.
		for _, stage := range []string{"before", "after"} {
			file := filepath.Join(dir, stage, "report.json")
			raw, err := os.ReadFile(file)
			var report contract.Report
			if err != nil || json.Unmarshal(raw, &report) != nil || report.SiteGrant != nil ||
				report.Key != "" || !report.EvidenceExpiresAt.IsZero() {
				t.Fatal("expected a self-contained synthetic report")
			}
			report.Reason = ""
			safe, err := json.MarshalIndent(report, "", "  ")
			if err != nil || os.WriteFile(file, safe, 0o600) != nil {
				t.Fatal("could not prepare the public sample report")
			}
		}
		t.Log("READY before and after sample verified by the installed client")
	}
}
