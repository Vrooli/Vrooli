package drills_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	drills "data-backup-manager/internal/drills"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

// TestDB3FailedDrillReachesOneIsolatedNotificationHubNotice follows the real
// DBM -> Vrooli Events -> Notification Hub path. Both consumer services run as
// subprocesses with private SQLite files and an empty Notification Hub inbox;
// the deliberately missing snapshot is synthetic and cannot start a restore.
func TestDB3FailedDrillReachesOneIsolatedNotificationHubNotice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	root := dbmRepoRoot(t)
	scratch, err := os.MkdirTemp("", "db3-notice-integration-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratch) })
	for _, name := range []string{"home", "tmp", "events-data", "hub-data", "bin"} {
		if err := os.MkdirAll(filepath.Join(scratch, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	eventsBinary := filepath.Join(scratch, "bin", "vrooli-events-api")
	hubBinary := filepath.Join(scratch, "bin", "notification-hub-api")
	buildIsolatedAPI(t, ctx, filepath.Join(root, "scenarios/vrooli-events/api"), eventsBinary)
	buildIsolatedAPI(t, ctx, filepath.Join(root, "scenarios/notification-hub/api"), hubBinary)

	eventsPort, err := availablePort()
	if err != nil {
		t.Fatal(err)
	}
	hubPort, err := availablePort()
	if err != nil {
		t.Fatal(err)
	}
	eventsURL := "http://127.0.0.1:" + eventsPort
	hubURL := "http://127.0.0.1:" + hubPort
	secret := "db3-isolated-integration-secret-" + filepath.Base(scratch)
	baseEnv := isolatedRuntimeEnv(scratch, root)
	eventsEnv := appendEnv(baseEnv,
		"API_PORT="+eventsPort,
		"SCENARIO_NAME=vrooli-events",
		"VROOLI_SCENARIO=vrooli-events",
		"SCENARIO_DATA_DIR="+filepath.Join(scratch, "events-data"),
		"DB_PATH="+filepath.Join(scratch, "events-data", "events.db"),
		"VROOLI_EVENTS_WEBHOOK_SECRET="+secret,
	)
	eventsLog := filepath.Join(scratch, "events-api.log")
	eventsProc := startIsolatedService(t, eventsBinary, filepath.Join(root, "scenarios/vrooli-events/api"), eventsEnv, eventsLog)
	waitForHealth(t, ctx, eventsProc, eventsURL, eventsLog)

	hubEnv := appendEnv(baseEnv,
		"API_PORT="+hubPort,
		"SCENARIO_NAME=notification-hub",
		"VROOLI_SCENARIO=notification-hub",
		"SCENARIO_DATA_DIR="+filepath.Join(scratch, "hub-data"),
		"VROOLI_EVENTS_API_BASE="+eventsURL,
		"VROOLI_EVENTS_WEBHOOK_SECRET="+secret,
		"VROOLI_NOTIFICATION_RECIPIENT=db3-isolated-test-recipient",
	)
	hubLog := filepath.Join(scratch, "notification-hub-api.log")
	hubProc := startIsolatedService(t, hubBinary, filepath.Join(root, "scenarios/notification-hub/api"), hubEnv, hubLog)
	waitForHTTPListener(t, ctx, hubProc, hubURL, hubLog)
	waitForHubSubscription(t, ctx, eventsURL, hubURL)

	dbPath, err := isolatedHubDBPath(scratch)
	if err != nil {
		t.Fatal(err)
	}
	transport := &statusRecordingTransport{base: http.DefaultTransport}
	publisher := &eventsNoticePublisher{client: eventbus.Client{
		BaseURL:    eventsURL,
		HTTPClient: &http.Client{Transport: transport, Timeout: 10 * time.Second},
	}}
	baseRepo := newDrillRepo(t)
	now := time.Now().UTC().Add(-45 * time.Second)
	drillIDKey := "db3-isolated-notice-" + filepath.Base(scratch)
	firstSvc := drills.NewService(drills.Deps{
		Repo:      &failFirstNotificationMark{Repository: baseRepo},
		Plans:     fakePlans{plan: drills.Plan{ID: "db3-isolated-plan", TargetIDs: []string{"synthetic-no-snapshot"}, DestinationIDs: []string{"synthetic-destination"}, Enabled: true}},
		Snapshots: fakeSnapshots{}, Restores: fakeRestores{done: make(chan struct{})},
		Notifications: publisher, Clock: fixedClock{now: now}, BaseContext: ctx,
	})
	drill, err := firstSvc.Run(ctx, "db3-isolated-plan", "synthetic-no-snapshot", "synthetic-destination", drillIDKey, false)
	if err != nil {
		t.Fatalf("inject synthetic no-snapshot failure: %v", err)
	}
	if drill.Status != drills.StatusFailed {
		t.Fatalf("synthetic drill status = %s, want failed", drill.Status)
	}
	if err := firstSvc.Shutdown(context.Background()); err != nil {
		t.Fatalf("stop first drill service: %v", err)
	}

	// The Hub has received the event before process restart. The injected mark
	// failure leaves its durable producer outbox pending, so startup
	// reconciliation republishes the exact same event ID through Events.
	notice := waitForIsolatedHubNotice(t, ctx, dbPath, drill.ID)
	secondSvc := drills.NewService(drills.Deps{
		Repo: baseRepo, Plans: fakePlans{plan: drills.Plan{ID: "db3-isolated-plan", TargetIDs: []string{"synthetic-no-snapshot"}, DestinationIDs: []string{"synthetic-destination"}, Enabled: true}},
		Snapshots: fakeSnapshots{}, Restores: fakeRestores{done: make(chan struct{})},
		Notifications: publisher, Clock: fixedClock{now: now}, BaseContext: ctx,
	})
	if err := secondSvc.Reconcile(ctx); err != nil {
		t.Fatalf("restart reconciliation: %v", err)
	}
	if err := secondSvc.Shutdown(context.Background()); err != nil {
		t.Fatalf("stop restarted drill service: %v", err)
	}
	if pending, err := baseRepo.ListPendingNotifications(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("producer outbox after replay = %d pending, err=%v", len(pending), err)
	}
	statuses := transport.snapshot()
	if len(statuses) != 2 || statuses[0] != http.StatusAccepted || statuses[1] != http.StatusConflict {
		t.Fatalf("Events publish statuses after initial delivery and restart replay = %v, want [202 409]", statuses)
	}
	if count, err := isolatedHubNoticeCount(dbPath, drill.ID); err != nil || count != 1 {
		t.Fatalf("Notification Hub durable notice count after restart replay = %d, err=%v; want exactly one", count, err)
	}
	t.Logf("DB3_DRILL_NOTICE_RECEIPT PASS schema=research-desk.db3-real-notification-delivery/v1 drill_id=%s event_id=%s notification_id=%s hub_notice_count=1 initial_events_status=202 restart_replay_events_status=409 dbm_process_restart=verified user_delivery=none isolated_databases=true", drill.ID, notice.EventID, notice.ID)
}

type eventsNoticePublisher struct{ client eventbus.Client }

func (p *eventsNoticePublisher) Enabled() bool { return p.client.Enabled() }
func (p *eventsNoticePublisher) PublishDomainEvent(ctx context.Context, event eventbus.DomainEvent) error {
	return p.client.PublishDomainEvent(ctx, event)
}

type statusRecordingTransport struct {
	base  http.RoundTripper
	mu    sync.Mutex
	codes []int
}

func (t *statusRecordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil {
		t.mu.Lock()
		t.codes = append(t.codes, resp.StatusCode)
		t.mu.Unlock()
	}
	return resp, err
}
func (t *statusRecordingTransport) snapshot() []int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]int(nil), t.codes...)
}

type failFirstNotificationMark struct {
	drills.Repository
	mu   sync.Mutex
	fail bool
}

func (r *failFirstNotificationMark) MarkNotificationsSent(ctx context.Context, ids []string, at time.Time) error {
	r.mu.Lock()
	if !r.fail {
		r.fail = true
		r.mu.Unlock()
		return errors.New("injected lost producer acknowledgement after Events accepted notice")
	}
	r.mu.Unlock()
	return r.Repository.MarkNotificationsSent(ctx, ids, at)
}

type isolatedHubNotice struct{ ID, EventID, Category, Title, DedupeKey string }

func buildIsolatedAPI(t *testing.T, ctx context.Context, apiDir, output string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", output, ".")
	cmd.Dir = apiDir
	combined, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build isolated API from %s: %v\n%s", apiDir, err, tailText(string(combined), 6000))
	}
}

type isolatedService struct {
	cmd     *exec.Cmd
	done    chan struct{}
	mu      sync.Mutex
	waitErr error
	log     string
}

func startIsolatedService(t *testing.T, binary, workDir string, env []string, logPath string) *isolatedService {
	t.Helper()
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = workDir, env, logFile, logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start isolated API %s: %v", binary, err)
	}
	proc := &isolatedService{cmd: cmd, done: make(chan struct{}), log: logPath}
	go func() {
		err := cmd.Wait()
		_ = logFile.Close()
		proc.mu.Lock()
		proc.waitErr = err
		proc.mu.Unlock()
		close(proc.done)
	}()
	t.Cleanup(proc.stop)
	return proc
}

func (p *isolatedService) stop() {
	select {
	case <-p.done:
		return
	default:
	}
	_ = p.cmd.Process.Signal(os.Interrupt)
	select {
	case <-p.done:
	case <-time.After(8 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

func (p *isolatedService) exited() (bool, error) {
	select {
	case <-p.done:
		p.mu.Lock()
		defer p.mu.Unlock()
		return true, p.waitErr
	default:
		return false, nil
	}
}

func waitForHealth(t *testing.T, ctx context.Context, proc *isolatedService, baseURL, logPath string) {
	t.Helper()
	waitForHTTP(t, ctx, proc, baseURL, logPath, true)
}

// waitForHTTPListener only establishes that the isolated API process is
// serving requests. Notification Hub's production /health includes the
// external owner-identity service as a critical dependency, which is
// intentionally not started in this isolated integration; 503 therefore
// means the listener is alive but its unrelated external verifier is absent.
func waitForHTTPListener(t *testing.T, ctx context.Context, proc *isolatedService, baseURL, logPath string) {
	t.Helper()
	waitForHTTP(t, ctx, proc, baseURL, logPath, false)
}

func waitForHTTP(t *testing.T, ctx context.Context, proc *isolatedService, baseURL, logPath string, requireHealthy bool) {
	t.Helper()
	client := &http.Client{Timeout: time.Second}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if exited, err := proc.exited(); exited {
			t.Fatalf("isolated service exited before health: %v\n%s", err, readLog(logPath))
		}
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
		response, err := client.Do(request)
		if err == nil {
			_ = response.Body.Close()
			if !requireHealthy || response.StatusCode >= 200 && response.StatusCode < 300 {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("isolated service did not become healthy: %v\n%s", ctx.Err(), readLog(logPath))
		case <-ticker.C:
		}
	}
}

func waitForHubSubscription(t *testing.T, ctx context.Context, eventsURL, hubURL string) {
	t.Helper()
	client, err := eventbus.NewSubscriptionClient(eventsURL, &http.Client{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		subs, err := client.ListSubscriptions(ctx, "notification-hub")
		if err == nil {
			for _, sub := range subs {
				if sub.Name == "notification-hub-notifications" && sub.Enabled && sub.EventPattern == "**.notification.v1" && strings.HasPrefix(sub.DeliveryTarget, hubURL+"/api/v1/integrations/events") {
					return
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("isolated Notification Hub subscription not ready: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitForIsolatedHubNotice(t *testing.T, ctx context.Context, dbPath, drillID string) isolatedHubNotice {
	t.Helper()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		notice, count, err := queryIsolatedHubNotice(dbPath, drillID)
		if err == nil && count == 1 && notice.ID != "" {
			if notice.Category != "backup-recovery-needs-attention" || notice.Title != "Recovery drill failed" || notice.DedupeKey != "recovery-drill-failed:"+drillID {
				t.Fatalf("isolated Hub record does not match the injected failed drill: %+v", notice)
			}
			return notice
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Notification Hub did not persist one isolated notice (count=%d, err=%v)", count, err)
		case <-ticker.C:
		}
	}
}

func isolatedHubNoticeCount(dbPath, drillID string) (int, error) {
	_, count, err := queryIsolatedHubNotice(dbPath, drillID)
	return count, err
}

func queryIsolatedHubNotice(dbPath, drillID string) (isolatedHubNotice, int, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return isolatedHubNotice{}, 0, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	var count int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM notifications WHERE source_scenario = ? AND category = ? AND dedupe_key = ?`, "data-backup-manager", "backup-recovery-needs-attention", "recovery-drill-failed:"+drillID).Scan(&count)
	if err != nil || count == 0 {
		return isolatedHubNotice{}, count, err
	}
	var n isolatedHubNotice
	err = db.QueryRowContext(ctx, `SELECT id, idempotency_key, category, title, dedupe_key FROM notifications WHERE source_scenario = ? AND category = ? AND dedupe_key = ?`, "data-backup-manager", "backup-recovery-needs-attention", "recovery-drill-failed:"+drillID).Scan(&n.ID, &n.EventID, &n.Category, &n.Title, &n.DedupeKey)
	return n, count, err
}

func isolatedHubDBPath(scratch string) (string, error) {
	values := map[string]string{
		"SCENARIO_NAME": "notification-hub", "VROOLI_SCENARIO": "notification-hub",
		"SCENARIO_DATA_DIR": filepath.Join(scratch, "hub-data"), "HOME": filepath.Join(scratch, "home"),
	}
	return storage.SQLitePath(storage.SQLiteConfig{Scenario: "notification-hub", AppID: "vrooli", Profile: storage.ProfileAuto, EnvGet: func(key string) string { return values[key] }})
}

func dbmRepoRoot(t *testing.T) string {
	t.Helper()
	// Test Genie may execute a workspace from either the repo root or the
	// scenario/API directory. Resolve from the explicit runtime root first,
	// then walk the current directory, rather than assuming a checkout-relative
	// runtime.Caller path (which -trimpath deliberately removes).
	candidates := []string{os.Getenv("VROOLI_ROOT")}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal("resolve test working directory:", err)
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		candidates = append(candidates, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	for _, root := range candidates {
		if root == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "scenarios", "vrooli-events", "api", "main.go")); err == nil {
			return root
		}
	}
	t.Fatal("resolve repository root: no VROOLI_ROOT or working-directory ancestor contains scenarios/vrooli-events/api/main.go")
	return ""
}

func buildIsolatedAPIEnv() []string {
	keys := []string{"PATH", "GOCACHE", "GOMODCACHE", "GOROOT", "GOTOOLCHAIN", "GOFLAGS"}
	var env []string
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	return env
}

func isolatedRuntimeEnv(scratch, root string) []string {
	values := map[string]string{}
	for _, pair := range buildIsolatedAPIEnv() {
		key, value, _ := strings.Cut(pair, "=")
		values[key] = value
	}
	values["HOME"] = filepath.Join(scratch, "home")
	values["TMPDIR"] = filepath.Join(scratch, "tmp")
	values["VROOLI_ROOT"] = root
	values["VROOLI_LIFECYCLE_MANAGED"] = "true"
	values["VROOLI_API_SKIP_STALE_CHECK"] = "true"
	values["NOTIFICATION_HUB_SEMANTIC"] = "0"
	var env []string
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return env
}

func appendEnv(base []string, overrides ...string) []string {
	values := map[string]string{}
	for _, pair := range append(append([]string(nil), base...), overrides...) {
		key, value, _ := strings.Cut(pair, "=")
		values[key] = value
	}
	var env []string
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return env
}

func availablePort() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	return port, err
}

func readLog(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("read isolated service log: %v", err)
	}
	return tailText(string(data), 6000)
}

func tailText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[len(value)-limit:]
}
