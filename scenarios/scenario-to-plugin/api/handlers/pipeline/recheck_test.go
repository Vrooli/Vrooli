package pipeline

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
	conf "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/conformance"
	confconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/conformance/conformance_v1connect"
)

type manualClock struct {
	timers chan *manualTimer
}

func newManualClock() *manualClock    { return &manualClock{timers: make(chan *manualTimer, 1)} }
func (c *manualClock) Now() time.Time { return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) }
func (c *manualClock) NewTimer(d time.Duration) schedule.Timer {
	t := &manualTimer{duration: d, ch: make(chan time.Time, 1)}
	c.timers <- t
	return t
}
func (*manualClock) NewTicker(time.Duration) schedule.Ticker { panic("unexpected ticker") }
func (*manualClock) Sleep(time.Duration)                     { panic("unexpected sleep") }

type manualTimer struct {
	duration time.Duration
	ch       chan time.Time
	stopped  bool
}

type historyOperatorProvider struct{}

func (historyOperatorProvider) Source() identity.AuthSource {
	return identity.SourceScenarioAuthenticator
}

func (historyOperatorProvider) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	if req.Header.Get("Authorization") != "Bearer history-test-operator" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	}
	return identity.Principal{Kind: identity.ActorHuman, Subject: "history-operator", Verified: true, Source: identity.SourceScenarioAuthenticator}, nil
}

func (t *manualTimer) C() <-chan time.Time      { return t.ch }
func (t *manualTimer) Stop() bool               { t.stopped = true; return true }
func (t *manualTimer) Reset(time.Duration) bool { return false }
func (t *manualTimer) fire(at time.Time)        { t.ch <- at }

func TestMonthlyRecheckerPersistsCompleteDriftAndUnavailableAndStops(t *testing.T) {
	root := fixtureRoot(t, true)
	scenarioRoot := filepath.Join(root, "scenarios", "fixture")
	if err := os.WriteFile(filepath.Join(scenarioRoot, "skills", "hello", "SKILL.md"), []byte("---\nname: hello\ndescription: Fixture skill.\n---\n\nRun the greeting.\n```bash\nfixture hello greet\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(scenarioRoot, "cli", "manifest.json")
	if err := os.WriteFile(manifestPath, []byte(`{"groups":[{"name":"hello","commands":[{"name":"greet"}]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	h := newHandler(root, db, func(context.Context) (string, error) { return t.TempDir(), nil })
	composed, err := h.Compose(context.Background(), connect.NewRequest(&comp.ComposeRequest{Scenario: "fixture", SourceRevision: "published-revision"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO plugin_publications (package_id, channel, digest, coordinate, withdrawn) VALUES (?, 'stable', ?, 'fixture://package', 0)`, composed.Msg.Package.Id, composed.Msg.Package.Digest); err != nil {
		t.Fatal(err)
	}

	clock := newManualClock()
	worker := &MonthlyRechecker{handler: h, clock: clock, logger: log.New(io.Discard, "", 0)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()

	awaitCycle := func(wantRuns int) *manualTimer {
		t.Helper()
		select {
		case timer := <-clock.timers:
			if timer.duration != MonthlyRecheckInterval {
				t.Fatalf("monthly timer duration=%s, want %s", timer.duration, MonthlyRecheckInterval)
			}
			var count int
			if err := db.QueryRow(`SELECT count(*) FROM conformance_runs WHERE package_id = ?`, composed.Msg.Package.Id).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != wantRuns {
				t.Fatalf("result count before next monthly tick=%d, want %d", count, wantRuns)
			}
			return timer
		case <-time.After(time.Second):
			t.Fatal("monthly worker did not wait for next scheduled timer")
			return nil
		}
	}

	first := awaitCycle(0)
	first.fire(clock.Now().Add(MonthlyRecheckInterval))
	second := awaitCycle(1)
	assertRun(t, db, composed.Msg.Package.Id, 1, "complete", 1, "")

	if err := os.WriteFile(manifestPath, []byte(`{"groups":[{"name":"hello","commands":[]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	second.fire(clock.Now().Add(2 * MonthlyRecheckInterval))
	third := awaitCycle(2)
	assertRun(t, db, composed.Msg.Package.Id, 2, "complete", 0, "PLG-CONF-DRIFT")

	if err := os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	third.fire(clock.Now().Add(3 * MonthlyRecheckInterval))
	fourth := awaitCycle(3)
	assertRun(t, db, composed.Msg.Package.Id, 3, "unavailable", -1, "")

	// A fresh handler can read the package and its scheduled history after a
	// restart; the worker has no hidden in-memory-only result state.
	restarted := newHandler(root, db, nil)
	if _, err := restarted.GetPackage(context.Background(), connect.NewRequest(&comp.GetPackageRequest{PackageId: composed.Msg.Package.Id})); err != nil {
		t.Fatalf("restart package lookup: %v", err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("monthly worker did not stop after cancellation")
	}
	if !fourth.stopped {
		t.Fatal("monthly timer was not stopped during shutdown")
	}
}

func assertRun(t *testing.T, db *sql.DB, packageID string, ordinal int, availability string, passed int, findingCode string) {
	t.Helper()
	var gotAvailability string
	var gotPassed sql.NullInt64
	var unavailableReason string
	var runID int64
	if err := db.QueryRow(`SELECT id, availability, passed, unavailable_reason FROM conformance_runs WHERE package_id = ? ORDER BY id LIMIT 1 OFFSET ?`, packageID, ordinal-1).Scan(&runID, &gotAvailability, &gotPassed, &unavailableReason); err != nil {
		t.Fatal(err)
	}
	if gotAvailability != availability {
		t.Fatalf("run %d availability=%q, want %q", ordinal, gotAvailability, availability)
	}
	if passed < 0 {
		if gotPassed.Valid || unavailableReason == "" {
			t.Fatalf("unavailable run should have NULL passed and a reason: passed=%+v reason=%q", gotPassed, unavailableReason)
		}
	} else if !gotPassed.Valid || int(gotPassed.Int64) != passed {
		t.Fatalf("run %d passed=%+v, want %d", ordinal, gotPassed, passed)
	}
	var findingCount int
	if findingCode != "" {
		if err := db.QueryRow(`SELECT count(*) FROM findings WHERE run_id = ? AND code = ?`, runID, findingCode).Scan(&findingCount); err != nil {
			t.Fatal(err)
		}
		if findingCount == 0 {
			t.Fatalf("run %d missing retained finding %s", ordinal, findingCode)
		}
	}
}

func TestConformanceHistoryReadbackIsBoundedReadOnlyAndRedacted(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO plugin_packages (id, scenario, source_revision, digest, artifact_root, state) VALUES ('pkg-read', 'fixture', 'r1', 'sha256:package', '/tmp/fixture', 'published')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 51; i++ {
		if _, err := db.Exec(`INSERT INTO conformance_runs (package_id, artifact_digest, passed, availability, unavailable_reason) VALUES ('pkg-read', 'sha256:old', 1, 'complete', '')`); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []struct {
		availability string
		passed       any
		reason       string
		revision     string
	}{
		{"complete", 1, "", "sha256:manifest-pass"},
		{"complete", 0, "", "sha256:manifest-drift"},
		{"unavailable", nil, "cli_manifest_unavailable", ""},
	} {
		result, err := db.Exec(`INSERT INTO conformance_runs (package_id, artifact_digest, passed, availability, unavailable_reason) VALUES ('pkg-read', 'sha256:package', ?, ?, ?)`, row.passed, row.availability, row.reason)
		if err != nil {
			t.Fatal(err)
		}
		runID, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if row.revision != "" {
			if _, err := db.Exec(`INSERT INTO manifest_pins (run_id, revision) VALUES (?, ?)`, runID, row.revision); err != nil {
				t.Fatal(err)
			}
		}
		if row.availability == "complete" && row.passed == 0 {
			secret := "sk-" + strings.Repeat("x", 16)
			if _, err := db.Exec(`INSERT INTO findings (run_id, code, message, path) VALUES (?, 'PLG-CONF-DRIFT', ?, ?)`, runID, "redacted fixture "+secret, "skills/"+secret+"/SKILL.md"); err != nil {
				t.Fatal(err)
			}
		}
	}
	h := newHandler(t.TempDir(), db, nil)
	// SECURITY.md grants reads to any operator with scenario access. Connect
	// handlers inherit that scenario boundary; exercise the actual mounted
	// service route without inventing another identity policy.
	router := mux.NewRouter()
	h.Module().Mount(router)
	authed := authn.Middleware(authn.Config{Providers: []authn.Provider{historyOperatorProvider{}}})(router)
	server := httptest.NewServer(authed)
	t.Cleanup(server.Close)
	client := confconnect.NewConformanceServiceClient(http.DefaultClient, server.URL)
	unauthorized := connect.NewRequest(&conf.GetHistoryRequest{PackageId: "pkg-read"})
	_, err = client.GetHistory(context.Background(), unauthorized)
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("missing operator identity code=%v, want unauthenticated", connect.CodeOf(err))
	}
	authorized := connect.NewRequest(&conf.GetHistoryRequest{PackageId: "pkg-read"})
	authorized.Header().Set("Authorization", "Bearer history-test-operator")
	response, err := client.GetHistory(context.Background(), authorized)
	if err != nil {
		t.Fatalf("authorized scenario-access read: %v", err)
	}
	decoded := response.Msg
	if decoded.PackageId != "pkg-read" || len(decoded.Runs) != 50 {
		t.Fatalf("history identity/count mismatch: %+v", decoded)
	}
	if decoded.Runs[0].Availability != "unavailable" || decoded.Runs[0].Passed != nil || decoded.Runs[0].UnavailableReason == "" {
		t.Fatalf("unavailable record collapsed into failure: %+v", decoded.Runs[0])
	}
	if decoded.Runs[1].Availability != "complete" || decoded.Runs[1].Passed == nil || decoded.Runs[1].Passed.Value || decoded.Runs[1].ManifestRevision != "sha256:manifest-drift" || len(decoded.Runs[1].Findings) != 1 {
		t.Fatalf("drift result missing diagnostics: %+v", decoded.Runs[1])
	}
	if strings.Contains(decoded.Runs[1].Findings[0].Message, "sk-xxxxxxxxxxxxxxxx") || !strings.Contains(decoded.Runs[1].Findings[0].Message, "[REDACTED]") {
		t.Fatalf("finding leaked or failed to redact secret-shaped diagnostic: %+v", decoded.Runs[1].Findings[0])
	}
	if strings.Contains(decoded.Runs[1].Findings[0].Path, "sk-xxxxxxxxxxxxxxxx") || !strings.Contains(decoded.Runs[1].Findings[0].Path, "[REDACTED]") {
		t.Fatalf("finding path leaked or failed to redact secret-shaped diagnostic: %+v", decoded.Runs[1].Findings[0])
	}
	if decoded.Runs[2].Availability != "complete" || decoded.Runs[2].Passed == nil || !decoded.Runs[2].Passed.Value || decoded.Runs[2].ManifestRevision != "sha256:manifest-pass" {
		t.Fatalf("passing result missing manifest pin: %+v", decoded.Runs[2])
	}
	var runCount int
	if err := db.QueryRow(`SELECT count(*) FROM conformance_runs WHERE package_id = 'pkg-read'`).Scan(&runCount); err != nil || runCount != 54 {
		t.Fatalf("history changed during read: count=%d err=%v", runCount, err)
	}
	unknownPackage := connect.NewRequest(&conf.GetHistoryRequest{PackageId: "missing"})
	unknownPackage.Header().Set("Authorization", "Bearer history-test-operator")
	_, err = client.GetHistory(context.Background(), unknownPackage)
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown package code=%v, want not_found", connect.CodeOf(err))
	}
}
