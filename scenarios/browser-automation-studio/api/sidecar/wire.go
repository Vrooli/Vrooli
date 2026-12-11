// Package sidecar provides playwright-driver process supervision, health monitoring,
// and session recovery for the browser-automation-studio API.
//
// The sidecar system manages the playwright-driver as a child process, automatically
// restarting it on crashes and providing real-time health status to the UI.
package sidecar

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	autosession "github.com/vrooli/browser-automation-studio/automation/session"
	"github.com/vrooli/browser-automation-studio/internal/enums"
	"github.com/vrooli/browser-automation-studio/sidecar/health"
	"github.com/vrooli/browser-automation-studio/sidecar/recovery"
	"github.com/vrooli/browser-automation-studio/sidecar/supervisor"
	"github.com/vrooli/browser-automation-studio/websocket"
	"github.com/vrooli/scenarioconfig-go"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
)

// Dependencies holds all sidecar-related dependencies.
// These are nil when sidecar management is disabled (external driver configured).
type Dependencies struct {
	// AdminSecret is the in-memory loopback credential shared with the managed
	// driver. It is intentionally not logged or persisted.
	AdminSecret string
	// Supervisor manages the playwright-driver process lifecycle.
	// Nil when using an external driver (PLAYWRIGHT_DRIVER_URL set).
	Supervisor supervisor.Supervisor

	// HealthMonitor tracks driver health and broadcasts status updates.
	// Nil when supervisor is disabled.
	HealthMonitor health.Monitor

	// CheckpointManager handles recording session checkpointing for crash recovery.
	// Nil when supervisor is disabled.
	CheckpointManager recovery.Manager

	// Store is the checkpoint persistence layer.
	// Nil when supervisor is disabled.
	Store recovery.Store

	retainedDriverHealth supervisor.HealthChecker
}

func recoveryActionsFromTimelineEntries(entries []*bastimeline.TimelineEntry) ([]recovery.RecordedAction, string) {
	actions := make([]recovery.RecordedAction, 0, len(entries))
	var currentURL string
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		definition := entry.GetAction()
		selector, value := "", ""
		switch params := definition.GetParams().(type) {
		case *basactions.ActionDefinition_Click:
			selector = params.Click.GetSelector()
		case *basactions.ActionDefinition_Input:
			selector, value = params.Input.GetSelector(), params.Input.GetValue()
		case *basactions.ActionDefinition_Navigate:
			value = params.Navigate.GetUrl()
		case *basactions.ActionDefinition_SelectOption:
			selector = params.SelectOption.GetSelector()
			value = params.SelectOption.GetValue()
		}
		timestamp := time.Now()
		if entry.GetTimestamp() != nil {
			timestamp = entry.GetTimestamp().AsTime()
		}
		url := entry.GetTelemetry().GetUrl()
		actions = append(actions, recovery.RecordedAction{Type: enums.ActionTypeToString(definition.GetType()), Selector: selector, Value: value, URL: url, Timestamp: timestamp})
		if url != "" {
			currentURL = url
		}
	}
	return actions, currentURL
}

// BuildDependencies wires up all sidecar-related dependencies.
//
// Source and desktop configurations may disable supervision to use an
// externally managed driver. Retained launches require API supervision.
//
// Parameters:
//   - db: database connection for checkpoint storage
//   - driverClient: existing driver client (used for health checking)
//   - hub: WebSocket hub for broadcasting driver status
//   - log: logger for sidecar events
func BuildDependencies(
	db *sqlx.DB,
	driverClient *driver.Client,
	sessions *autosession.Manager,
	hub *websocket.Hub,
	log *logrus.Logger,
	gatewayURL string,
	retained *RetainedDriver,
) (*Dependencies, error) {
	settings, err := loadScenarioSettings()
	if err != nil {
		return nil, err
	}
	supervisorCfg := supervisor.LoadConfig(settings)
	healthCfg := health.LoadConfig(settings)
	recoveryCfg := recovery.LoadConfig(settings)

	if retained != nil {
		if err := retained.validateConfig(supervisorCfg, driverClient.GetDriverURL()); err != nil {
			return nil, err
		}
	}
	if !supervisorCfg.Enabled {
		if externalURL := strings.TrimSpace(os.Getenv(driver.PlaywrightDriverEnv)); externalURL != "" {
			log.WithField("url", externalURL).Info("Sidecar supervision disabled (external driver or explicit disable)")
		} else {
			log.Info("Sidecar supervision disabled via configuration")
		}
		return &Dependencies{}, nil
	}

	// Managed sidecars need an administrative recovery secret even when the
	// operator did not configure one. Keep it in memory and pass it only to
	// the child process; external drivers retain the explicit env-var contract.
	adminSecret, err := recoveryAdminSecret()
	if err != nil {
		return nil, err
	}
	driverClient.SetAdministrativeSecret(adminSecret)

	// 1. Build checkpoint store (SQLite)
	checkpointStore := recovery.NewSQLiteStore(db, log)

	// Run migrations for checkpoint table
	if err := checkpointStore.Migrate(context.Background()); err != nil {
		log.WithError(err).Warn("Failed to migrate checkpoint table, recovery may not work")
	}

	childEnv := []string{
		fmt.Sprintf("%s=%s", driver.PlaywrightDriverAdminSecretEnv, adminSecret),
		gatewayEnvironment(gatewayURL),
	}
	var process *supervisor.NodeProcess
	healthCheck := driverClient.Health
	var retainedDriverHealth supervisor.HealthChecker
	driverDir := supervisorCfg.DriverDir
	if retained != nil {
		driverDir = retained.launch.CWD
		process = supervisor.NewRetainedNodeProcess(retained.launch.Argv, driverDir, supervisorCfg.DriverPort, log, childEnv...)
		retainedDriverHealth = func(ctx context.Context) error {
			return retained.checkHealth(ctx, process, driverClient)
		}
		healthCheck = retainedDriverHealth
	} else {
		process = supervisor.NewNodeProcess(
			supervisorCfg.NodePath, driverDir, supervisorCfg.DriverScript, supervisorCfg.DriverPort, log, childEnv...,
		)
	}

	// 4. Build supervisor
	sup := supervisor.NewProcessSupervisor(supervisorCfg, process, healthCheck, log)

	// 5. Build health monitor
	monitor := health.NewHealthMonitor(
		healthCfg,
		&driverHealthChecker{check: healthCheck},
		sup,
		driverClient.CircuitBreakerState,
		log,
	)

	// 6. Build checkpoint manager
	actionSource := func(ctx context.Context, sessionID string) ([]recovery.RecordedAction, string, error) {
		if sessions == nil {
			return nil, "", fmt.Errorf("session broker unavailable")
		}
		owned, ok := sessions.Get(sessionID)
		if !ok {
			return nil, "", fmt.Errorf("recording session is not owned by this API")
		}
		resp, err := owned.GetRecordedActionsResponse(ctx)
		if err != nil {
			return nil, "", err
		}

		if len(resp.TimelineEntries) > 0 {
			actions, currentURL := recoveryActionsFromTimelineEntries(resp.TimelineEntries)
			return actions, currentURL, nil
		}

		// Legacy driver responses may still contain recorded-action JSON.
		actions := make([]recovery.RecordedAction, len(resp.Actions))
		var currentURL string
		for i, a := range resp.Actions {
			// Extract selector string from SelectorSet
			var selector string
			if a.Selector != nil {
				selector = a.Selector.Primary
			}

			// Extract value from payload if present
			var value string
			if payload, ok := a.Payload["value"]; ok {
				if s, ok := payload.(string); ok {
					value = s
				}
			}

			// Parse timestamp
			timestamp := time.Now()
			if a.Timestamp != "" {
				if parsed, err := time.Parse(time.RFC3339, a.Timestamp); err == nil {
					timestamp = parsed
				}
			}

			actions[i] = recovery.RecordedAction{
				Type:      a.ActionType,
				Selector:  selector,
				Value:     value,
				URL:       a.URL,
				Timestamp: timestamp,
			}
			if a.URL != "" {
				currentURL = a.URL
			}
		}
		return actions, currentURL, nil
	}

	checkpointMgr := recovery.NewCheckpointManager(
		recoveryCfg,
		checkpointStore,
		actionSource,
		log,
	)

	// 7. Wire monitor → existing hub
	go func() {
		for h := range monitor.Subscribe() {
			hub.BroadcastDriverStatus(h)
		}
	}()

	log.WithFields(logrus.Fields{
		"driver_dir":          driverDir,
		"driver_port":         supervisorCfg.DriverPort,
		"max_restarts":        supervisorCfg.MaxRestarts,
		"checkpoint_enabled":  recoveryCfg.Enabled,
		"checkpoint_interval": recoveryCfg.CheckpointInterval,
	}).Info("Sidecar dependencies initialized")

	return &Dependencies{
		AdminSecret:          adminSecret,
		Supervisor:           sup,
		HealthMonitor:        monitor,
		CheckpointManager:    checkpointMgr,
		Store:                checkpointStore,
		retainedDriverHealth: retainedDriverHealth,
	}, nil
}

func gatewayEnvironment(gatewayURL string) string {
	if strings.TrimSpace(gatewayURL) == "" {
		return ""
	}
	return "AI_GATEWAY_URL=" + strings.TrimRight(gatewayURL, "/")
}

func loadScenarioSettings() (map[string]any, error) {
	scenarioRoot, err := scenarioRootDir()
	if err != nil {
		return nil, err
	}
	return scenarioconfig.Load(
		filepath.Join(scenarioRoot, ".vrooli", "config.json"),
		filepath.Join(scenarioRoot, ".vrooli", "config.schema.json"),
	)
}

// scenarioRootDir resolves the scenario checkout directory. The lifecycle
// exports VROOLI_SCENARIO_DIR (and VROOLI_ROOT) to the api process; the
// runtime.Caller fallback only works for non-trimpath builds, because
// -trimpath rewrites source paths to module paths.
func scenarioRootDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("VROOLI_SCENARIO_DIR")); dir != "" {
		return filepath.Clean(dir), nil
	}
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return filepath.Join(root, "scenarios", "browser-automation-studio"), nil
	}
	_, source, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(source) {
		return "", fmt.Errorf("locate browser-automation-studio scenario root: set VROOLI_SCENARIO_DIR")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(source), "../..")), nil
}

func recoveryAdminSecret() (string, error) {
	if configured := strings.TrimSpace(os.Getenv(driver.PlaywrightDriverAdminSecretEnv)); configured != "" {
		return configured, nil
	}
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate playwright-driver administrative recovery secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

// Start starts all sidecar services.
// Safe to call when sidecar management is disabled (returns nil).
func (d *Dependencies) Start(ctx context.Context) error {
	if d.Supervisor == nil {
		return nil
	}

	// Start supervisor (spawns playwright-driver)
	if err := d.Supervisor.Start(ctx); err != nil {
		return err
	}

	// Start health monitor
	if err := d.HealthMonitor.Start(ctx); err != nil {
		return err
	}

	// Start checkpoint manager
	if err := d.CheckpointManager.Start(ctx); err != nil {
		return err
	}

	return nil
}

// Stop stops all sidecar services gracefully.
// Safe to call when sidecar management is disabled (returns nil).
func (d *Dependencies) Stop(ctx context.Context) error {
	if d.Supervisor == nil {
		return nil
	}

	// Stop checkpoint manager first (stops background workers)
	if d.CheckpointManager != nil {
		// Ignore error - continue shutdown regardless
		_ = d.CheckpointManager.Stop()
	}

	// Stop health monitor
	if d.HealthMonitor != nil {
		// Ignore error - continue shutdown regardless
		_ = d.HealthMonitor.Stop()
	}

	// Stop supervisor (kills playwright-driver)
	if d.Supervisor != nil {
		if err := d.Supervisor.Stop(ctx); err != nil {
			return err
		}
	}

	return nil
}

// IsEnabled returns true if sidecar management is active.
func (d *Dependencies) IsEnabled() bool {
	return d.Supervisor != nil
}

// CheckRetainedDriver reports readiness of the current supervised generation.
func (d *Dependencies) CheckRetainedDriver(ctx context.Context) error {
	if !d.Supervisor.State().IsHealthy() {
		return fmt.Errorf("retained Playwright driver supervisor is %s", d.Supervisor.State())
	}
	return d.retainedDriverHealth(ctx)
}

// driverHealthChecker implements health.Checker by wrapping the driver probe.
type driverHealthChecker struct {
	check supervisor.HealthChecker
}

// driverHealthEndpointResponse represents the response from playwright-driver's /health endpoint.
type driverHealthEndpointResponse struct {
	Status           string `json:"status"`
	Ready            bool   `json:"ready"`
	Sessions         int    `json:"sessions"`
	ActiveRecordings int    `json:"active_recordings"`
	Version          string `json:"version"`
	UptimeMS         int64  `json:"uptime_ms"`
	Browser          struct {
		Healthy bool    `json:"healthy"`
		Version string  `json:"version"`
		Error   *string `json:"error,omitempty"`
	} `json:"browser"`
}

// Check implements health.Checker.
func (c *driverHealthChecker) Check(ctx context.Context) (*health.DriverHealthResponse, error) {
	// Make request to driver's /health endpoint
	resp, err := c.fetchDriverHealth(ctx)
	if err != nil {
		return nil, err
	}

	// Map driver status to health status
	var status string
	switch resp.Status {
	case "ok":
		status = "healthy"
	case "degraded":
		status = "degraded"
	default:
		status = "unhealthy"
	}

	// Map browser status
	var browserStatus string
	if resp.Browser.Healthy {
		browserStatus = "running"
	} else if resp.Browser.Error != nil && *resp.Browser.Error == "Browser not yet verified" {
		browserStatus = "starting"
	} else {
		browserStatus = "crashed"
	}

	return &health.DriverHealthResponse{
		Status:         status,
		ActiveSessions: resp.Sessions,
		BrowserStatus:  browserStatus,
		Uptime:         resp.UptimeMS,
		LastError:      resp.Browser.Error,
	}, nil
}

// fetchDriverHealth makes a request to the driver's /health endpoint.
func (c *driverHealthChecker) fetchDriverHealth(ctx context.Context) (*driverHealthEndpointResponse, error) {
	// First use the simple health check to verify connectivity
	if err := c.check(ctx); err != nil {
		return nil, err
	}

	// For now, return a basic response since we verified connectivity
	// In the future, we can parse the full /health response body
	return &driverHealthEndpointResponse{
		Status:   "ok",
		Ready:    true,
		Sessions: 0,
		Browser: struct {
			Healthy bool    `json:"healthy"`
			Version string  `json:"version"`
			Error   *string `json:"error,omitempty"`
		}{
			Healthy: true,
		},
		UptimeMS: 0,
	}, nil
}

// compile-time check
var _ health.Checker = (*driverHealthChecker)(nil)
