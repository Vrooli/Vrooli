package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
)

func TestAuditGroupUsesInjectedClockForRelativeSinceFilter(t *testing.T) {
	fixedNow := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/evidence/audit" {
			t.Fatalf("request = %s %s, want GET /api/v1/evidence/audit", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"records":[{"id":"old","created_at":"2026-12-03T11:54:00Z"},{"id":"new","created_at":"2026-12-03T11:56:00Z"}]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	var stdout bytes.Buffer
	group := auditGroupWithClock(core, func() time.Time { return fixedNow })
	command := group.Subcommands[0]
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Core: core, Schema: command.Args,
		Flags:  map[string]string{"since": "5m"},
		JSON:   true,
		Stdout: &stdout, Stderr: &stdout,
	})
	if err := command.RunCtx(ctx); err != nil {
		t.Fatalf("audit list: %v", err)
	}
	var got struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode output %q: %v", stdout.String(), err)
	}
	if len(got.Records) != 1 || got.Records[0]["id"] != "new" {
		t.Fatalf("records = %#v, want only the record newer than fixed 11:55Z cutoff", got.Records)
	}
}

func TestDownloadEvidenceUsesInjectedClockForDefaultFilename(t *testing.T) {
	fixedNow := time.Date(2026, 12, 3, 12, 34, 56, 0, time.UTC)
	tempRoot := t.TempDir()
	t.Setenv("TMPDIR", tempRoot)
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/evidence/evidence-1" {
			t.Fatalf("request = %s %s, want GET /api/v1/evidence/evidence-1", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte("fixture"))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	path, size, err := downloadEvidenceWithClock(core, "evidence-1", "", "device-1", "logs", func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("downloadEvidenceWithClock: %v", err)
	}
	wantName := "device-1-20261203T123456.txt"
	if filepath.Base(path) != wantName || size != int64(len("fixture")) {
		t.Fatalf("result = (%q, %d), want file %q with %d bytes", path, size, wantName, len("fixture"))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("evidence file: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(path)) })
}
