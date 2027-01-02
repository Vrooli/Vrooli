package services

// DOC: docs/concepts/ARCHITECTURE.md#alerting

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

// AlertService manages alerts and notifications
type AlertService struct {
	logger         logx.Logger
	config         *config.Config
	repo           repository.AlertRepository
	events         domainEventPublisher
	clock          Clock
	httpClient     HTTPDoer
	cooldown       time.Duration
	mu             sync.RWMutex
	cooldowns      map[string]time.Time
	notificationWG sync.WaitGroup
	outboxMu       sync.Mutex
	outboxCancel   context.CancelFunc
	outboxWG       sync.WaitGroup
}

// AlertOption configures an AlertService.
type AlertOption func(*AlertService)

// AlertTransition is one persisted alert lifecycle edge or point-in-time
// event. Threshold records use occurred because they are already resolved
// when written; condition alerts move through opened, severity_changed,
// escalated, and resolved.
type AlertTransition string

const (
	AlertTransitionOpened         AlertTransition = "opened"
	AlertTransitionOccurred       AlertTransition = "occurred"
	AlertTransitionSeverityChange AlertTransition = "severity_changed"
	AlertTransitionEscalated      AlertTransition = "escalated"
	AlertTransitionResolved       AlertTransition = "resolved"
)

type domainEventPublisher interface {
	PublishDomainEvent(context.Context, eventbus.DomainEvent) error
}

// WithAlertClock sets the clock used by the alert service.
func WithAlertClock(c Clock) AlertOption {
	return func(s *AlertService) { s.clock = c }
}

// WithAlertLogger sets the structured logger used for alert operations.
func WithAlertLogger(logger logx.Logger) AlertOption {
	return func(s *AlertService) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithAlertEventPublisher sets the Vrooli Events publisher used for
// Notification Hub requests. A nil publisher keeps alerts durable while
// notifications are unavailable.
func WithAlertEventPublisher(p domainEventPublisher) AlertOption {
	return func(s *AlertService) { s.events = p }
}

// WithHTTPClient injects the optional legacy webhook transport.
func WithHTTPClient(c HTTPDoer) AlertOption {
	return func(s *AlertService) {
		if c != nil {
			s.httpClient = c
		}
	}
}

// NewAlertService creates a new alert service.
func NewAlertService(cfg *config.Config, repo repository.AlertRepository, opts ...AlertOption) *AlertService {
	cooldown := 0
	if cfg != nil {
		cooldown = cfg.Alerts.CooldownMinutes
	}
	s := &AlertService{
		logger: logx.Default(),
		config: cfg,
		repo:   repo,
		clock:  RealClock{},
		httpClient: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		cooldown:  time.Duration(cooldown) * time.Minute,
		cooldowns: make(map[string]time.Time),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateAlert creates a new alert
func (s *AlertService) CreateAlert(ctx context.Context, alert *models.Alert) error {
	// Generate ID if not set
	if alert.ID == "" {
		alert.ID = "alert_" + rand.Text()
	}

	// Check cooldown
	if !s.checkCooldown(alert.MetricName) {
		s.logger.Info("alert suppressed by cooldown", "metric", alert.MetricName)
		return nil
	}

	transition := AlertTransitionOpened
	if alert.ResolvedAt != nil {
		transition = AlertTransitionOccurred
	}
	if err := s.persistTransition(ctx, alert, transition, true); err != nil {
		return fmt.Errorf("failed to create alert: %w", err)
	}
	// Update cooldown
	s.updateCooldown(alert.MetricName)

	return nil
}

// OpenConditionAlert persists a lifecycle-managed condition alert and sends
// notifications. Unlike CreateAlert it applies no per-metric cooldown: the
// evaluator already guarantees one open alert per rule/key, and a cooldown
// here would silently drop the record the evaluator then believes is open.
func (s *AlertService) OpenConditionAlert(ctx context.Context, alert *models.Alert) error {
	return s.persistTransition(ctx, alert, AlertTransitionOpened, true)
}

// UpdateAlertTransition commits a condition alert update and its notification
// intent in the same repository transaction when the repository supports the
// durable outbox.
func (s *AlertService) UpdateAlertTransition(ctx context.Context, alert *models.Alert, transition AlertTransition) error {
	return s.persistTransition(ctx, alert, transition, false)
}

func (s *AlertService) persistTransition(ctx context.Context, alert *models.Alert, transition AlertTransition, create bool) error {
	var intent *repository.AlertNotificationIntent
	if s.events != nil {
		intent = s.notificationIntent(alert, transition)
	}
	if outbox, ok := s.repo.(repository.AlertNotificationOutboxRepository); ok && intent != nil {
		var err error
		if create {
			err = outbox.CreateAlertWithNotification(ctx, alert, *intent)
		} else {
			err = outbox.UpdateAlertWithNotification(ctx, alert, *intent)
		}
		if err != nil {
			return err
		}
		// This first attempt preserves current latency. The durable worker below
		// handles failures and process restarts without changing event semantics.
		s.sendLegacyNotifications(alert, transition)
		s.DispatchNotificationOutbox(ctx, 50)
		return nil
	}
	var err error
	if create {
		err = s.repo.CreateAlert(ctx, alert)
	} else {
		err = s.repo.UpdateAlert(ctx, alert)
	}
	if err != nil {
		return err
	}
	s.NotifyTransition(ctx, alert, transition)
	return nil
}

func (s *AlertService) notificationIntent(alert *models.Alert, transition AlertTransition) *repository.AlertNotificationIntent {
	if alert == nil {
		return nil
	}
	category := alertNotificationCategory(alert)
	if transition == AlertTransitionEscalated {
		category = "alert.investigation"
	}
	if category == "" {
		return nil
	}
	urgency := "normal"
	if alert.Severity == SeverityCritical || alert.Severity == "high" {
		urgency = "high"
	}
	title := "System Monitor alert"
	switch transition {
	case AlertTransitionOccurred:
		title = "System Monitor threshold event"
	case AlertTransitionResolved:
		title = "System Monitor alert resolved"
	case AlertTransitionEscalated:
		title = "System Monitor alert escalated"
	}
	body := alert.Message
	if body == "" {
		body = alert.MetricName + " alert " + string(transition)
	}
	correlation := map[string]string{"alert_id": alert.ID, "transition": string(transition)}
	if ruleID, ok := alert.Details["rule_id"].(string); ok && ruleID != "" {
		correlation["rule_id"] = ruleID
	}
	if owner := alert.OwnerID(); owner != "" {
		correlation["owner_id"] = owner
	}
	for _, field := range []string{"command", "job_id", "operation", "source_alert_id", "source_rule_id"} {
		if value, ok := alert.Details[field].(string); ok && value != "" {
			correlation[field] = value
		}
	}
	dedupeKey := alert.ID + ":" + string(transition)
	payload := map[string]any{"title": title, "body": body, "category": category, "urgency": urgency, "sensitivity": "private", "dedupe_key": dedupeKey, "correlation": correlation}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return &repository.AlertNotificationIntent{ID: dedupeKey, EventType: "system_monitor.alert.notification.v1", OccurredAt: s.clock.Now().UTC(), PayloadJSON: string(encoded)}
}

// DispatchNotificationOutbox attempts due events in order. Retries replay the
// exact persisted domain event, whose Vrooli Events ID is deterministic.
func (s *AlertService) DispatchNotificationOutbox(ctx context.Context, limit int) {
	outbox, ok := s.repo.(repository.AlertNotificationOutboxRepository)
	if !ok || s.events == nil {
		return
	}
	s.outboxMu.Lock()
	defer s.outboxMu.Unlock()
	items, err := outbox.PendingAlertNotifications(ctx, s.clock.Now().UTC(), limit)
	if err != nil {
		s.logger.Warn("load alert notification outbox failed", "error", err)
		return
	}
	for _, item := range items {
		var payload map[string]any
		if err := json.Unmarshal([]byte(item.PayloadJSON), &payload); err != nil {
			_ = outbox.RecordAlertNotificationAttempt(ctx, item.ID, s.clock.Now(), false, true, err.Error(), nil)
			continue
		}
		err := s.events.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "system-monitor", EventType: item.EventType, Occurred: item.OccurredAt, Payload: payload})
		now := s.clock.Now().UTC()
		if err == nil {
			_ = outbox.RecordAlertNotificationAttempt(ctx, item.ID, now, true, false, "", nil)
			continue
		}
		terminal := item.Attempts+1 >= 10
		next := now.Add(outboxRetryDelay(item.Attempts + 1))
		var nextPtr *time.Time
		if !terminal {
			nextPtr = &next
		}
		_ = outbox.RecordAlertNotificationAttempt(ctx, item.ID, now, false, terminal, err.Error(), nextPtr)
		s.logger.Warn("alert notification outbox publish failed", "dedupe_key", item.ID, "terminal", terminal, "error", err)
	}
}

func outboxRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 9 {
		attempt = 9
	}
	d := time.Second * time.Duration(1<<(attempt-1))
	if d > 5*time.Minute {
		return 5 * time.Minute
	}
	return d
}

func (s *AlertService) StartNotificationOutbox(parent context.Context) {
	if _, ok := s.repo.(repository.AlertNotificationOutboxRepository); !ok || s.events == nil {
		return
	}
	s.outboxMu.Lock()
	defer s.outboxMu.Unlock()
	if s.outboxCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.outboxCancel = cancel
	s.outboxWG.Add(1)
	go func() {
		defer s.outboxWG.Done()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		s.DispatchNotificationOutbox(ctx, 50)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.DispatchNotificationOutbox(ctx, 50)
			}
		}
	}()
}

func (s *AlertService) StopNotificationOutbox() {
	s.outboxMu.Lock()
	cancel := s.outboxCancel
	s.outboxCancel = nil
	s.outboxMu.Unlock()
	if cancel != nil {
		cancel()
		s.outboxWG.Wait()
	}
}

// NotifyTransition publishes a persisted alert lifecycle transition to
// Notification Hub. Alert state remains authoritative here; delivery
// preferences and channels belong to Notification Hub.
func (s *AlertService) NotifyTransition(ctx context.Context, alert *models.Alert, transition AlertTransition) {
	if alert == nil {
		return
	}
	s.sendLegacyNotifications(alert, transition)
	intent := s.notificationIntent(alert, transition)
	if intent == nil || s.events == nil {
		return
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(intent.PayloadJSON), &payload); err != nil {
		return
	}
	if raw, ok := payload["correlation"].(map[string]any); ok {
		correlation := make(map[string]string, len(raw))
		for key, value := range raw {
			if text, ok := value.(string); ok {
				correlation[key] = text
			}
		}
		payload["correlation"] = correlation
	}
	if err := s.events.PublishDomainEvent(ctx, eventbus.DomainEvent{Source: "system-monitor", EventType: intent.EventType, Occurred: intent.OccurredAt, Payload: payload}); err != nil {
		s.logger.Warn("failed to publish notification event", "dedupe_key", intent.ID, "error", err)
	}
}

func (s *AlertService) sendLegacyNotifications(alert *models.Alert, transition AlertTransition) {
	if alert == nil || (transition != AlertTransitionOpened && transition != AlertTransitionOccurred) || !s.shouldNotify(alert) {
		return
	}
	// Snapshot only the external contract before the evaluator resumes.
	// Never share mutable evidence or send operator notes and command lines.
	snapshot := models.Alert{ID: alert.ID, Type: alert.Type, Severity: alert.Severity,
		MetricName: alert.MetricName, MetricValue: alert.MetricValue, Timestamp: alert.Timestamp,
		Message: alert.MetricName + " alert " + string(transition)}
	if alert.ResolvedAt != nil {
		resolved := *alert.ResolvedAt
		snapshot.ResolvedAt = &resolved
	}
	s.notificationWG.Add(1)
	go func() { defer s.notificationWG.Done(); s.sendNotifications(&snapshot) }()
}

// WaitNotifications joins webhook delivery workers that were admitted before
// the lifecycle fence closed. Callers must first stop alert producers and drain
// admitted requests so no new worker can be added while waiting.
func (s *AlertService) WaitNotifications(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.notificationWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NotifySignal publishes an operator-worthy signal that has no alert row,
// such as a storage-writer episode. The caller owns transition detection and
// must pass a stable subject key so repeat observations deduplicate.
func (s *AlertService) NotifySignal(ctx context.Context, title, body, category, urgency, dedupeKey string, correlation map[string]string) {
	s.publishNotification(ctx, title, body, category, urgency, dedupeKey, correlation)
}

func (s *AlertService) publishNotification(ctx context.Context, title, body, category, urgency, dedupeKey string, correlation map[string]string) {
	if s == nil || s.events == nil {
		return
	}
	payload := map[string]any{
		"title": title, "body": body, "category": category,
		"urgency": urgency, "sensitivity": "private", "dedupe_key": dedupeKey,
		"correlation": correlation,
	}
	if err := s.events.PublishDomainEvent(ctx, eventbus.DomainEvent{
		Source: "system-monitor", EventType: "system_monitor.alert.notification.v1",
		Occurred: s.clock.Now().UTC(), Payload: payload,
	}); err != nil {
		s.logger.Warn("failed to publish notification event", "dedupe_key", dedupeKey, "error", err)
	}
}

// shouldNotify preserves optional direct webhook delivery. Per-category
// preferences for first-party operator notifications remain in Notification
// Hub and do not change this external integration.
func (s *AlertService) shouldNotify(alert *models.Alert) bool {
	if s == nil || s.config == nil || alert == nil {
		return false
	}
	if !s.config.Alerts.EnableEmail && (!s.config.Alerts.EnableWebhooks || s.config.Alerts.WebhookURL == "") {
		return false
	}
	severity, ok := map[string]int{"low": 1, "warning": 2, "medium": 2, "high": 3, "critical": 4}[alert.Severity]
	if !ok {
		severity = 1
	}
	return severity >= s.config.Alerts.MinSeverity
}

func (s *AlertService) sendNotifications(alert *models.Alert) {
	if s.config.Alerts.EnableWebhooks && s.config.Alerts.WebhookURL != "" {
		s.sendWebhook(alert)
	}
	if s.config.Alerts.EnableEmail {
		s.logger.Warn("email alert delivery is not implemented", "alert_id", alert.ID)
	}
}

func (s *AlertService) sendWebhook(alert *models.Alert) {
	data, err := json.Marshal(map[string]any{
		"type": "system_alert", "alert": alert, "timestamp": s.clock.Now(),
		"system_name": s.config.Server.ServiceName,
	})
	if err != nil {
		s.logger.Error("failed to marshal webhook payload", "error", err)
		return
	}
	req, err := http.NewRequest(http.MethodPost, s.config.Alerts.WebhookURL, bytes.NewReader(data))
	if err != nil {
		s.logger.Error("invalid webhook configuration", "alert_id", alert.ID)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		s.logger.Error("webhook delivery unconfirmed", "alert_id", alert.ID)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		s.logger.Warn("webhook rejected", "status_code", resp.StatusCode, "alert_id", alert.ID)
		return
	}
	s.logger.Info("webhook accepted", "status_code", resp.StatusCode, "alert_id", alert.ID)
}

func alertNotificationCategory(alert *models.Alert) string {
	ruleID, _ := alert.Details["rule_id"].(string)
	if ruleID == "" {
		ruleID = alert.MetricName
	}
	switch ruleID {
	case RuleMetricsSnapshot, RuleCPUUsage, RuleMemoryUsage, RuleTCPConnections,
		RuleGPUUsage, RuleMemoryPressure, RuleOrphanedAgents, RuleSustainedProcessCPU,
		RuleGPUCapableWorkOnCPU, RuleUnattendedHeavyJob, RuleOwnerActionAge:
		return "alert." + ruleID
	case "storage_writer_hot", "storage_writer_cool":
		return "alert.storage_writer"
	case "disk_used_percent", "disk_space", "disk_pressure":
		return "alert.disk_pressure"
	case "cpu":
		return "alert.cpu_usage"
	case "anomaly":
		return "alert.investigation"
	default:
		if alert.Type == "anomaly" {
			return "alert.investigation"
		}
		return ""
	}
}

// SendAnomaly records an anomaly as a point-in-time event alert. Event
// records are created resolved: the open/resolved lifecycle belongs to the
// condition alert that raised the anomaly, not to the event.
func (s *AlertService) SendAnomaly(ctx context.Context, anomaly *models.Anomaly) error {
	at := anomaly.DetectedAt
	alert := &models.Alert{
		ID:         fmt.Sprintf("alert_%s_%d", anomaly.Type, s.clock.Now().UnixNano()),
		Type:       "anomaly",
		Severity:   anomaly.Severity,
		Message:    anomaly.Description,
		MetricName: anomaly.Type,
		Details:    anomaly.MetricData,
		Timestamp:  anomaly.DetectedAt,
		ResolvedAt: &at,
	}
	// No per-metric cooldown: an anomaly is raised once per escalated
	// condition alert, and the cooldown map is keyed by metric names that
	// threshold events share.
	// The condition transition already publishes the operator notification.
	// Keep the anomaly event durable without sending a duplicate notice.
	return s.repo.CreateAlert(ctx, alert)
}

// SendThresholdViolation sends an alert for a threshold violation
func (s *AlertService) SendThresholdViolation(ctx context.Context, violation *models.ThresholdViolation) error {
	resolvedAt := violation.Timestamp
	alert := &models.Alert{
		ID:          "alert_threshold_" + violation.MetricName + "_" + rand.Text(),
		Type:        "threshold_violation",
		Severity:    violation.Severity,
		Message:     fmt.Sprintf("%s threshold violated: %.2f (threshold: %.2f)", violation.MetricName, violation.CurrentValue, violation.ThresholdValue),
		MetricName:  violation.MetricName,
		MetricValue: violation.CurrentValue,
		Details: map[string]interface{}{
			"violation_type": violation.ViolationType,
			"trend":          violation.Trend,
			"duration":       violation.Duration,
		},
		Timestamp: violation.Timestamp,
		// A violation is a band-transition event, not an open condition;
		// condition alerts (AlertEvaluator) own the open/resolved lifecycle.
		// Recording it resolved keeps event history without leaving rows
		// that never close.
		ResolvedAt: &resolvedAt,
	}

	return s.CreateAlert(ctx, alert)
}

// GetActiveAlerts retrieves all active (unresolved) alerts
func (s *AlertService) GetActiveAlerts(ctx context.Context) ([]*models.Alert, error) {
	return s.repo.GetActiveAlerts(ctx)
}

// ResolveAlert marks an alert as resolved
func (s *AlertService) ResolveAlert(ctx context.Context, id string) error {
	return s.repo.ResolveAlert(ctx, id)
}

// checkCooldown checks if an alert is in cooldown period
func (s *AlertService) checkCooldown(metricName string) bool {
	s.mu.RLock()
	lastAlert, exists := s.cooldowns[metricName]
	s.mu.RUnlock()

	if !exists {
		return true
	}

	return s.clock.Since(lastAlert) > s.cooldown
}

// updateCooldown updates the cooldown timestamp for a metric
func (s *AlertService) updateCooldown(metricName string) {
	s.mu.Lock()
	s.cooldowns[metricName] = s.clock.Now()
	s.mu.Unlock()
}

// CleanupCooldowns removes expired cooldown entries
func (s *AlertService) CleanupCooldowns() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()

	for metric, lastAlert := range s.cooldowns {
		if now.Sub(lastAlert) > s.cooldown {
			delete(s.cooldowns, metric)
		}
	}
}
