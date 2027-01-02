// Package sidecar provides playwright-driver process supervision, health monitoring,
// and session recovery for the device-control API.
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
	"strings"

	"github.com/sirupsen/logrus"
	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	scenariosettings "github.com/vrooli/vrooli/scenarios/device-control/api/browser/settings"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/health"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar/supervisor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
)

// Dependencies holds all sidecar-related dependencies.
// These are nil when sidecar management is disabled (external driver configured).
type Dependencies struct {
	Runtime *browserclosure.Evidence
	// AdminSecret is the in-memory loopback credential shared with the managed
	// driver. It is intentionally not logged or persisted.
	AdminSecret string
	// Supervisor manages the playwright-driver process lifecycle.
	// Nil when using an external driver (PLAYWRIGHT_DRIVER_URL set).
	Supervisor supervisor.Supervisor

	// HealthMonitor tracks driver health and broadcasts status updates.
	// Nil when supervisor is disabled.
	HealthMonitor health.Monitor

	retainedDriverHealth supervisor.HealthChecker
}

// BuildDependencies wires up all sidecar-related dependencies.
//
// Source configurations may disable supervision to use an external driver.
// Retained and desktop launches require API supervision.
//
// Parameters:
//   - driverClient: existing driver client (used for health checking)
//   - hub: WebSocket hub for broadcasting driver status
//   - log: logger for sidecar events
func BuildDependencies(
	driverClient *driver.Client,
	hub *websocket.Hub,
	log *logrus.Logger,
	gatewayURL string,
	retained *RetainedDriver,
) (*Dependencies, error) {
	settings, err := scenariosettings.Load()
	if err != nil {
		return nil, err
	}
	supervisorCfg := supervisor.LoadConfig(settings)
	healthCfg := health.LoadConfig(settings)

	if retained != nil {
		if err := retained.validateConfig(supervisorCfg, driverClient.GetDriverURL()); err != nil {
			return nil, err
		}
	}
	desktop := os.Getenv("VROOLI_DESKTOP_MODE") == "true"
	if desktop && (retained != nil || !supervisorCfg.Enabled || driverClient.GetDriverURL() != fmt.Sprintf("http://127.0.0.1:%d", supervisorCfg.DriverPort)) {
		return nil, fmt.Errorf("desktop browser requires its supervised local driver")
	}
	if !supervisorCfg.Enabled {
		if externalURL := strings.TrimSpace(os.Getenv(driver.PlaywrightDriverEnv)); externalURL != "" {
			log.WithField("url", externalURL).Info("Sidecar supervision disabled (external driver or explicit disable)")
		} else {
			log.Info("Sidecar supervision disabled via configuration")
		}
		return &Dependencies{}, nil
	}
	if !desktop && retained == nil {
		supervisorCfg.DriverDir, err = supervisor.ResolveDriverDir(supervisorCfg.DriverDir)
		if err != nil {
			return nil, fmt.Errorf("resolve driver for startup: %w", err)
		}
	}

	// Managed sidecars need an administrative recovery secret even when the
	// operator did not configure one. Keep it in memory and pass it only to
	// the child process; external drivers retain the explicit env-var contract.
	adminSecret, err := recoveryAdminSecret()
	if err != nil {
		return nil, err
	}
	driverClient.SetAdministrativeSecret(adminSecret)

	childEnv := []string{
		fmt.Sprintf("%s=%s", driver.PlaywrightDriverAdminSecretEnv, adminSecret),
		gatewayEnvironment(gatewayURL),
	}
	childEnv = append(childEnv, driver.SidecarChannelEnvironment()...)
	browserEnv, err := browserEnvironment(driverClient, supervisorCfg, retained, desktop)
	if err != nil {
		return nil, fmt.Errorf("managed browser: %w", err)
	}
	childEnv = append(childEnv, browserEnv...)
	var process supervisor.Process
	var runtimeEvidence *browserclosure.Evidence
	healthCheck := driverClient.Health
	var retainedDriverHealth supervisor.HealthChecker
	driverDir := supervisorCfg.DriverDir
	if retained != nil {
		driverDir = retained.launch.CWD
		retainedProcess := supervisor.NewRetainedNodeProcess(retained.launch.Argv, driverDir, supervisorCfg.DriverPort, log, childEnv...)
		process = retainedProcess
		retainedDriverHealth = func(ctx context.Context) error {
			return retained.checkHealth(ctx, retainedProcess, driverClient)
		}
		healthCheck = retainedDriverHealth
	} else {
		process = supervisor.NewNodeProcess(
			supervisorCfg.NodePath, driverDir, supervisorCfg.DriverScript, supervisorCfg.DriverPort, log, childEnv...,
		)
	}

	if desktop {
		checked := &desktopProcess{Process: process, config: supervisorCfg}
		runtimeEvidence = &checked.evidence
		process = checked
	}

	// Build supervisor
	sup := supervisor.NewProcessSupervisor(supervisorCfg, process, healthCheck, log)

	// Build health monitor
	monitor := health.NewHealthMonitor(
		healthCfg,
		&driverHealthChecker{check: healthCheck},
		sup,
		driverClient.CircuitBreakerState,
		log,
	)

	// Wire monitor → existing hub
	go func() {
		for h := range monitor.Subscribe() {
			hub.BroadcastDriverStatus(h)
		}
	}()

	log.WithFields(logrus.Fields{
		"driver_dir":   driverDir,
		"driver_port":  supervisorCfg.DriverPort,
		"max_restarts": supervisorCfg.MaxRestarts,
	}).Info("Sidecar dependencies initialized")

	return &Dependencies{
		AdminSecret:          adminSecret,
		Supervisor:           sup,
		HealthMonitor:        monitor,
		retainedDriverHealth: retainedDriverHealth, Runtime: runtimeEvidence,
	}, nil
}

func gatewayEnvironment(gatewayURL string) string {
	if strings.TrimSpace(gatewayURL) == "" {
		return ""
	}
	return "AI_GATEWAY_URL=" + strings.TrimRight(gatewayURL, "/")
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

	return nil
}

// Stop stops all sidecar services gracefully.
// Safe to call when sidecar management is disabled (returns nil).
func (d *Dependencies) Stop(ctx context.Context) error {
	if d.Supervisor == nil {
		return nil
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
