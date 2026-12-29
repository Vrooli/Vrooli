package services

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
)

type recordingDomainPublisher struct {
	events []eventbus.DomainEvent
	err    error
}

type channelDomainPublisher struct {
	events chan eventbus.DomainEvent
	calls  atomic.Int32
}

func (p *channelDomainPublisher) PublishDomainEvent(ctx context.Context, event eventbus.DomainEvent) error {
	p.calls.Add(1)
	select {
	case p.events <- event:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestAlertNotificationOutboxRetriesSameEventAndExposesTerminalState(t *testing.T) {
	ctx := context.Background()
	clk := NewStubClock(time.Date(2026, 12, 21, 21, 30, 0, 0, time.UTC))
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	alert := &models.Alert{ID: "outbox-retry", Type: "condition", Severity: "critical", Message: "pressure", MetricName: RuleCPUUsage, Timestamp: clk.Now()}
	intent := repository.AlertNotificationIntent{ID: alert.ID + ":opened", EventType: "system_monitor.alert.notification.v1", OccurredAt: clk.Now(), PayloadJSON: `{"title":"System Monitor alert","dedupe_key":"outbox-retry:opened"}`}
	if err := repo.CreateAlertWithNotification(ctx, alert, intent); err != nil {
		t.Fatal(err)
	}
	publisher := &recordingDomainPublisher{err: errors.New("events unavailable")}
	svc := NewAlertService(&config.Config{}, repo, WithAlertClock(clk), WithAlertEventPublisher(publisher))
	svc.DispatchNotificationOutbox(ctx, 10)
	rows, err := repo.AlertNotificationOutbox(ctx, alert.ID)
	if err != nil || len(rows) != 1 || rows[0].State != "retryable_failure" || rows[0].Attempts != 1 {
		t.Fatalf("retry state = %+v, err=%v", rows, err)
	}
	first := publisher.events[0]
	publisher.err = nil
	clk.Advance(time.Second)
	svc.DispatchNotificationOutbox(ctx, 10)
	rows, err = repo.AlertNotificationOutbox(ctx, alert.ID)
	if err != nil || len(rows) != 1 || rows[0].State != "accepted" || rows[0].Attempts != 2 {
		t.Fatalf("accepted state = %+v, err=%v", rows, err)
	}
	if len(publisher.events) != 2 || !reflect.DeepEqual(first, publisher.events[1]) {
		t.Fatalf("retry changed event: %#v vs %#v", first, publisher.events)
	}

	terminalAlert := &models.Alert{ID: "outbox-terminal", Type: "condition", Severity: "critical", Message: "pressure", MetricName: RuleCPUUsage, Timestamp: clk.Now()}
	terminalIntent := repository.AlertNotificationIntent{ID: terminalAlert.ID + ":opened", EventType: intent.EventType, OccurredAt: clk.Now(), PayloadJSON: `{"dedupe_key":"outbox-terminal:opened"}`}
	if err := repo.CreateAlertWithNotification(ctx, terminalAlert, terminalIntent); err != nil {
		t.Fatal(err)
	}
	publisher.err = errors.New("permanent unavailable")
	for attempt := 1; attempt <= 10; attempt++ {
		svc.DispatchNotificationOutbox(ctx, 10)
		clk.Advance(outboxRetryDelay(attempt))
	}
	rows, err = repo.AlertNotificationOutbox(ctx, terminalAlert.ID)
	if err != nil || len(rows) != 1 || rows[0].State != "terminal_failure" || rows[0].Attempts != 10 {
		t.Fatalf("terminal state = %+v, err=%v", rows, err)
	}
}

func TestAlertNotificationOutboxLifecycleReplaysAfterRestartAndStops(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "outbox-lifecycle.db")
	repo, err := sqlite.NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 21, 45, 0, 0, time.UTC)
	alert := &models.Alert{ID: "outbox-lifecycle", Type: ConditionAlertType, Severity: SeverityCritical, Message: "source owner pressure", MetricName: RuleSustainedProcessCPU, Timestamp: now, Details: map[string]interface{}{"owner": "source-ledger", "rule_id": RuleSustainedProcessCPU}}
	intent := repository.AlertNotificationIntent{ID: alert.ID + ":opened", EventType: "system_monitor.alert.notification.v1", OccurredAt: now, PayloadJSON: `{"title":"System Monitor alert","body":"source owner pressure","category":"alert.sustained_process_cpu","urgency":"high","sensitivity":"private","dedupe_key":"outbox-lifecycle:opened","correlation":{"alert_id":"outbox-lifecycle","transition":"opened","owner_id":"source-ledger","rule_id":"sustained_process_cpu"}}`}
	if err := repo.CreateAlertWithNotification(ctx, alert, intent); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	repo, err = sqlite.NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	publisher := &channelDomainPublisher{events: make(chan eventbus.DomainEvent, 2)}
	service := NewAlertService(&config.Config{}, repo, WithAlertClock(NewStubClock(now)), WithAlertEventPublisher(publisher))
	service.StartNotificationOutbox(ctx)
	event := eventbus.DomainEvent{}
	select {
	case event = <-publisher.events:
	case <-time.After(time.Second):
		service.StopNotificationOutbox()
		t.Fatal("started dispatcher did not replay queued event")
	}
	if event.EventType != intent.EventType || event.Source != "system-monitor" || !event.Occurred.Equal(now) {
		t.Fatalf("replayed event identity/time = %+v", event)
	}
	if event.Payload["dedupe_key"] != intent.ID {
		t.Fatalf("replayed dedupe key = %v", event.Payload["dedupe_key"])
	}
	deadline := time.Now().Add(time.Second)
	for {
		rows, err := repo.AlertNotificationOutbox(ctx, alert.ID)
		if err != nil {
			service.StopNotificationOutbox()
			t.Fatal(err)
		}
		if len(rows) == 1 && rows[0].State == "accepted" {
			break
		}
		if time.Now().After(deadline) {
			service.StopNotificationOutbox()
			t.Fatalf("replayed outbox state did not become accepted: %+v", rows)
		}
		time.Sleep(5 * time.Millisecond)
	}
	service.StopNotificationOutbox()
	calls := publisher.calls.Load()
	time.Sleep(20 * time.Millisecond)
	if publisher.calls.Load() != calls {
		t.Fatalf("publisher called after worker stop: before=%d after=%d", calls, publisher.calls.Load())
	}
	if calls != 1 {
		t.Fatalf("dispatcher published %d times, want exactly 1", calls)
	}
}

type blockingAlertHTTPClient struct {
	started chan struct{}
	release chan struct{}
}

func (c blockingAlertHTTPClient) Do(*http.Request) (*http.Response, error) {
	close(c.started)
	<-c.release
	return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
}

func (p *recordingDomainPublisher) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	p.events = append(p.events, event)
	return p.err
}

func newTestAlertService(t *testing.T, clk Clock, cooldownMinutes int) *AlertService {
	t.Helper()
	cfg := &config.Config{
		Alerts: config.AlertConfig{
			CooldownMinutes: cooldownMinutes,
			MinSeverity:     2,
		},
	}
	repo := memory.NewRepository()
	return NewAlertService(cfg, repo, WithAlertClock(clk))
}

// twoAlertScenario describes a "create alert, advance the clock, create a second
// alert, then assert the active-alert count" test flow. It single-sources the
// boilerplate shared by the cooldown tests.
type twoAlertScenario struct {
	cooldownMinutes int
	firstAlert      *models.Alert
	advance         time.Duration
	secondAlert     *models.Alert
	wantActive      int
}

// runTwoAlertScenario executes the scenario and asserts the resulting active
// alert count, failing the test on any unexpected error.
func runTwoAlertScenario(t *testing.T, sc twoAlertScenario) {
	t.Helper()

	clk := NewStubClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	svc := newTestAlertService(t, clk, sc.cooldownMinutes)
	ctx := context.Background()

	if err := svc.CreateAlert(ctx, sc.firstAlert); err != nil {
		t.Fatalf("first alert failed: %v", err)
	}

	clk.Advance(sc.advance)

	if err := svc.CreateAlert(ctx, sc.secondAlert); err != nil {
		t.Fatalf("second alert failed: %v", err)
	}

	alerts, err := svc.GetActiveAlerts(ctx)
	if err != nil {
		t.Fatalf("get alerts failed: %v", err)
	}
	if len(alerts) != sc.wantActive {
		t.Errorf("expected %d active alerts, got %d", sc.wantActive, len(alerts))
	}
}

func TestAlertCooldownPreventsSpam(t *testing.T) {
	// Second alert lands inside the 5-minute cooldown and is silently dropped.
	runTwoAlertScenario(t, twoAlertScenario{
		cooldownMinutes: 5,
		firstAlert:      &models.Alert{MetricName: "cpu", Severity: "high", Message: "high cpu"},
		advance:         2 * time.Minute,
		secondAlert:     &models.Alert{MetricName: "cpu", Severity: "high", Message: "high cpu again"},
		wantActive:      1,
	})
}

func TestAlertCooldownExpires(t *testing.T) {
	// Second alert lands after the cooldown expires and is stored.
	runTwoAlertScenario(t, twoAlertScenario{
		cooldownMinutes: 5,
		firstAlert:      &models.Alert{MetricName: "memory", Severity: "critical", Message: "high memory"},
		advance:         6 * time.Minute,
		secondAlert:     &models.Alert{MetricName: "memory", Severity: "critical", Message: "high memory again"},
		wantActive:      2,
	})
}

func TestCleanupCooldowns(t *testing.T) {
	clk := NewStubClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	svc := newTestAlertService(t, clk, 5)

	ctx := context.Background()

	// Create alerts for multiple metrics
	for _, metric := range []string{"cpu", "memory", "disk"} {
		_ = svc.CreateAlert(ctx, &models.Alert{
			MetricName: metric,
			Severity:   "high",
			Message:    "test " + metric,
		})
	}

	// Verify cooldowns exist
	svc.mu.RLock()
	count := len(svc.cooldowns)
	svc.mu.RUnlock()
	if count != 3 {
		t.Fatalf("expected 3 cooldown entries, got %d", count)
	}

	// Advance past cooldown
	clk.Advance(6 * time.Minute)

	// Cleanup should remove all expired entries
	svc.CleanupCooldowns()

	svc.mu.RLock()
	count = len(svc.cooldowns)
	svc.mu.RUnlock()
	if count != 0 {
		t.Errorf("expected 0 cooldown entries after cleanup, got %d", count)
	}
}

func TestAlertDifferentMetricsNoCooldown(t *testing.T) {
	// Alerts for different metrics never share a cooldown, so both are stored.
	// The 1s advance gives the second alert a distinct auto-generated ID.
	runTwoAlertScenario(t, twoAlertScenario{
		cooldownMinutes: 5,
		firstAlert:      &models.Alert{MetricName: "cpu", Severity: "high", Message: "high cpu"},
		advance:         1 * time.Second,
		secondAlert:     &models.Alert{MetricName: "memory", Severity: "high", Message: "high memory"},
		wantActive:      2,
	})
}

func TestNotifyTransitionPublishesNotificationHubContract(t *testing.T) {
	clock := NewStubClock(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	publisher := &recordingDomainPublisher{}
	svc := NewAlertService(&config.Config{}, memory.NewRepository(), WithAlertClock(clock), WithAlertEventPublisher(publisher))
	alert := &models.Alert{
		ID: "cond_cpu_usage_host_1", Type: ConditionAlertType, Severity: SeverityCritical,
		Message: "CPU usage is 98%.", MetricName: "cpu_usage_percent",
		Details: map[string]interface{}{"rule_id": RuleCPUUsage},
	}

	svc.NotifyTransition(context.Background(), alert, AlertTransitionEscalated)

	if len(publisher.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.events))
	}
	event := publisher.events[0]
	if event.Source != "system-monitor" || event.EventType != "system_monitor.alert.notification.v1" {
		t.Fatalf("event identity = %s/%s", event.Source, event.EventType)
	}
	payload := event.Payload
	if payload["category"] != "alert.investigation" || payload["urgency"] != "high" || payload["sensitivity"] != "private" {
		t.Fatalf("notification preferences fields = %#v", payload)
	}
	if payload["dedupe_key"] != "cond_cpu_usage_host_1:escalated" {
		t.Fatalf("dedupe key = %v", payload["dedupe_key"])
	}
	correlation, ok := payload["correlation"].(map[string]string)
	if !ok || correlation["alert_id"] != alert.ID || correlation["rule_id"] != RuleCPUUsage {
		t.Fatalf("correlation = %#v", payload["correlation"])
	}
}

func TestNotifyTransitionCarriesOwnerIdentityForOwnerRoutedAlerts(t *testing.T) {
	publisher := &recordingDomainPublisher{}
	svc := NewAlertService(&config.Config{}, memory.NewRepository(), WithAlertEventPublisher(publisher))
	alert := &models.Alert{
		ID: "cond_gpu_cpu_image-tools_sd-cli_1", Type: ConditionAlertType, Severity: SeverityCritical,
		MetricName: RuleGPUCapableWorkOnCPU, Message: "Stable Diffusion is using CPU while GPU is available.",
		Details: map[string]interface{}{"rule_id": RuleGPUCapableWorkOnCPU, "owner": "image-tools", "command": "sd-cli"},
	}
	svc.NotifyTransition(context.Background(), alert, AlertTransitionOpened)
	if len(publisher.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.events))
	}
	payload := publisher.events[0].Payload
	if payload["category"] != "alert.gpu_capable_work_on_cpu" {
		t.Fatalf("category = %v", payload["category"])
	}
	correlation, ok := payload["correlation"].(map[string]string)
	if !ok || correlation["owner_id"] != "image-tools" || correlation["command"] != "sd-cli" {
		t.Fatalf("owner routing correlation = %#v", payload["correlation"])
	}
}

func TestNotifyTransitionPublishesSustainedProcessCPUOwnerEvent(t *testing.T) {
	publisher := &recordingDomainPublisher{}
	svc := NewAlertService(&config.Config{}, memory.NewRepository(), WithAlertEventPublisher(publisher))
	alert := &models.Alert{
		ID:   "cond_sustained_process_cpu_source-ledger:source-ledger-a_1797492200831789251",
		Type: ConditionAlertType, Severity: SeverityCritical,
		MetricName: RuleSustainedProcessCPU,
		Message:    "source-ledger process group source-ledger-a averaged 161.9% CPU for at least 8m0s.",
		Details: map[string]interface{}{
			"rule_id": RuleSustainedProcessCPU,
			"owner":   "source-ledger",
			"command": "source-ledger-a",
		},
	}

	svc.NotifyTransition(context.Background(), alert, AlertTransitionOpened)
	if len(publisher.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.events))
	}
	event := publisher.events[0]
	if event.Source != "system-monitor" || event.EventType != "system_monitor.alert.notification.v1" {
		t.Fatalf("event identity = %s/%s", event.Source, event.EventType)
	}
	payload := event.Payload
	if payload["category"] != "alert.sustained_process_cpu" || payload["urgency"] != "high" || payload["sensitivity"] != "private" {
		t.Fatalf("alert notification fields = %#v", payload)
	}
	if payload["dedupe_key"] != alert.ID+":opened" {
		t.Fatalf("dedupe key = %v", payload["dedupe_key"])
	}
	correlation, ok := payload["correlation"].(map[string]string)
	if !ok || correlation["alert_id"] != alert.ID || correlation["owner_id"] != "source-ledger" || correlation["rule_id"] != RuleSustainedProcessCPU || correlation["command"] != "source-ledger-a" {
		t.Fatalf("owner routing correlation = %#v", payload["correlation"])
	}
}

func TestNotifyTransitionRoutesUnattendedHeavyJobToOwner(t *testing.T) {
	publisher := &recordingDomainPublisher{}
	svc := NewAlertService(&config.Config{}, memory.NewRepository(), WithAlertEventPublisher(publisher))
	alert := &models.Alert{
		ID: "cond_unattended_image-tools_job-17_1", Type: ConditionAlertType, Severity: SeverityWarning,
		MetricName: RuleUnattendedHeavyJob, Message: "Heavy image-tools job has no live waiter.",
		Details: map[string]interface{}{"rule_id": RuleUnattendedHeavyJob, "owner_id": "image-tools", "job_id": "job-17", "operation": "text_to_image", "report_only": true},
	}
	svc.NotifyTransition(context.Background(), alert, AlertTransitionOpened)
	if len(publisher.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.events))
	}
	payload := publisher.events[0].Payload
	if payload["category"] != "alert.unattended_heavy_job" {
		t.Fatalf("category = %v", payload["category"])
	}
	correlation, ok := payload["correlation"].(map[string]string)
	if !ok || correlation["owner_id"] != "image-tools" || correlation["job_id"] != "job-17" || correlation["operation"] != "text_to_image" {
		t.Fatalf("heavy-job routing correlation = %#v", payload["correlation"])
	}
}

func TestNotifyTransitionRoutesOverdueOwnerActionWithSourceAlert(t *testing.T) {
	publisher := &recordingDomainPublisher{}
	svc := NewAlertService(&config.Config{}, memory.NewRepository(), WithAlertEventPublisher(publisher))
	alert := &models.Alert{
		ID: "cond_owner_action_image-tools_cpu-alert_1", Type: ConditionAlertType, Severity: SeverityWarning,
		MetricName: RuleOwnerActionAge, Message: "Owner action response window elapsed.",
		Details: map[string]interface{}{
			"rule_id": RuleOwnerActionAge, "owner_id": "image-tools", "source_alert_id": "cpu-alert",
			"source_rule_id": RuleSustainedProcessCPU, "report_only": true,
		},
	}
	svc.NotifyTransition(context.Background(), alert, AlertTransitionOpened)
	if len(publisher.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.events))
	}
	payload := publisher.events[0].Payload
	if payload["category"] != "alert.owner_action_age" {
		t.Fatalf("category = %v", payload["category"])
	}
	correlation, ok := payload["correlation"].(map[string]string)
	if !ok || correlation["owner_id"] != "image-tools" || correlation["source_alert_id"] != "cpu-alert" {
		t.Fatalf("owner/source correlation = %#v", payload["correlation"])
	}
}

func TestNotifyTransitionDoesNothingWithoutPublisher(t *testing.T) {
	service := NewAlertService(&config.Config{}, memory.NewRepository())
	service.NotifyTransition(context.Background(), &models.Alert{ID: "a", MetricName: RuleCPUUsage}, AlertTransitionOpened)
}

func TestWaitNotificationsReportsUnjoinedWebhookUntilCompletion(t *testing.T) {
	client := blockingAlertHTTPClient{started: make(chan struct{}), release: make(chan struct{})}
	service := NewAlertService(&config.Config{Alerts: config.AlertConfig{
		MinSeverity: 2, EnableWebhooks: true, WebhookURL: "https://example.invalid/webhook",
	}}, memory.NewRepository(), WithHTTPClient(client))
	service.NotifyTransition(context.Background(), &models.Alert{ID: "a", Severity: "high", MetricName: "cpu"}, AlertTransitionOpened)
	select {
	case <-client.started:
	case <-time.After(time.Second):
		t.Fatal("webhook worker did not start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := service.WaitNotifications(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitNotifications error = %v, want timeout while webhook is active", err)
	}
	close(client.release)
	if err := service.WaitNotifications(context.Background()); err != nil {
		t.Fatalf("WaitNotifications after delivery completion: %v", err)
	}
}

func TestThresholdEventPublishesOccurredTransition(t *testing.T) {
	clock := NewStubClock(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	publisher := &recordingDomainPublisher{}
	repo := memory.NewRepository()
	cfg := &config.Config{Alerts: config.AlertConfig{MinSeverity: 2}}
	service := NewAlertService(cfg, repo, WithAlertClock(clock), WithAlertEventPublisher(publisher))
	if err := service.SendThresholdViolation(context.Background(), &models.ThresholdViolation{
		MetricName: "disk_used_percent", CurrentValue: 96, Severity: "critical", Timestamp: clock.Now(),
	}); err != nil {
		t.Fatalf("send threshold event: %v", err)
	}
	if len(publisher.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(publisher.events))
	}
	payload := publisher.events[0].Payload
	if payload["category"] != "alert.disk_pressure" || payload["title"] != "System Monitor threshold event" {
		t.Fatalf("threshold notification = %#v", payload)
	}
	correlation, ok := payload["correlation"].(map[string]string)
	if !ok || correlation["transition"] != string(AlertTransitionOccurred) {
		t.Fatalf("threshold transition = %#v", payload["correlation"])
	}
}

func TestWebhookDeliveryBoundary(t *testing.T) {
	for _, tc := range []struct {
		status  int
		outcome string
	}{
		{202, "webhook accepted"}, {307, "webhook rejected"}, {503, "webhook rejected"}, {0, "webhook delivery unconfirmed"},
	} {
		name := http.StatusText(tc.status)
		if tc.status == 0 {
			name = "connection refused"
		}
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				data, err := io.ReadAll(r.Body)
				if err != nil || r.Method != "POST" || !bytes.Contains(data, []byte(`"metric_name":"cpu"`)) || bytes.Contains(data, []byte("private")) {
					t.Errorf("unexpected payload %s, err %v", data, err)
				}
				if r.URL.Path == "/other" {
					w.WriteHeader(204)
					return
				}
				w.Header().Set("Location", "/other")
				w.WriteHeader(tc.status)
			}))
			defer receiver.Close()
			if tc.status == 0 {
				receiver.Close()
			}
			path := filepath.Join(t.TempDir(), "alerts.sqlite")
			repo, err := sqlite.NewRepository(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.Close() })
			var logs bytes.Buffer
			svc := NewAlertService(&config.Config{Alerts: config.AlertConfig{EnableWebhooks: true, WebhookURL: receiver.URL + "/private-url", MinSeverity: 2}}, repo, WithAlertLogger(slog.New(slog.NewTextHandler(&logs, nil))))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			a := &models.Alert{MetricName: "cpu", Severity: "critical", Message: "private argument", AckedBy: "private user", Details: map[string]any{"command": "private token"}}
			if err := svc.CreateAlert(ctx, a); err != nil {
				t.Fatal(err)
			}
			svc.NotifyTransition(ctx, a, AlertTransitionResolved)
			svc.NotifyTransition(ctx, &models.Alert{Severity: "low"}, AlertTransitionOpened)
			if err := svc.WaitNotifications(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.status != 0 && requests.Load() != 1 {
				t.Fatalf("requests %d", requests.Load())
			}
			if !strings.Contains(logs.String(), tc.outcome) || !strings.Contains(logs.String(), a.ID) || strings.Contains(logs.String(), "private") {
				t.Fatal(logs.String())
			}
			if err := repo.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := sqlite.NewRepository(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			rows, err := reopened.GetActiveAlerts(ctx)
			if err != nil || len(rows) != 1 || rows[0].ID != a.ID || rows[0].Message != a.Message || rows[0].Details["command"] != "private token" {
				t.Fatalf("durable alert changed %v %v", rows, err)
			}
		})
	}
}

func TestSimultaneousAlertIdentity(t *testing.T) {
	clock := NewStubClock(time.Now())
	publisher := &recordingDomainPublisher{}
	svc := NewAlertService(&config.Config{}, memory.NewRepository(), WithAlertClock(clock), WithAlertEventPublisher(publisher))
	for _, metric := range []string{RuleCPUUsage, RuleMemoryUsage} {
		if err := svc.CreateAlert(context.Background(), &models.Alert{MetricName: metric}); err != nil {
			t.Fatal(err)
		}
	}
	if len(publisher.events) != 2 || publisher.events[0].Payload["dedupe_key"] == publisher.events[1].Payload["dedupe_key"] {
		t.Fatal("same-second events collapsed")
	}
}
