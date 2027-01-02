package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

const (
	processHealthParameterA = 2000
)

func (a *App) collectProcessHealthSnapshot() maintenance.HealthSnapshot {
	snapshot, err := a.processSnapshot()
	if err != nil {
		return maintenance.HealthSnapshot{
			ZombieStatus:  "unknown",
			ZombieEmoji:   "❔",
			OrphanStatus:  "unknown",
			OrphanEmoji:   "❔",
			OverallStatus: "unknown",
		}
	}
	return snapshot.HealthSnapshot()
}

func (a *App) getEnhancedProcessMetrics() map[string]interface{} {
	snapshot, err := a.processSnapshot()
	if err != nil {
		return map[string]interface{}{
			"tracked_processes": 0,
			"running_tracked":   0,
			"child_processes":   0,
			"total_processes":   0,
			"zombie_processes":  0,
			"orphan_processes":  0,
		}
	}
	return map[string]interface{}{
		"tracked_processes": snapshot.TrackedProcesses,
		"running_tracked":   snapshot.RunningTracked,
		"child_processes":   snapshot.ChildProcesses,
		"total_processes":   snapshot.TotalProcesses,
		"zombie_processes":  snapshot.ZombieProcesses,
		"orphan_processes":  snapshot.OrphanProcesses,
	}
}

func (a *App) DiscoverScenarioPorts(scenarioName string) map[string]int {
	detail, err := a.Scenarios.Detail(scenarioName)
	if err != nil {
		return map[string]int{}
	}
	if detail.Details.Status != apiScenarioRunning {
		return map[string]int{}
	}
	out := make(map[string]int, len(detail.Details.Ports))
	for k, v := range detail.Details.Ports {
		out[k] = v
	}
	return out
}

func checkForkBomb() error {
	output, err := shell.Output(shell.Spec{
		Name: "ps",
		Args: []string{"aux"},
	})
	if err != nil {
		return err
	}
	if strings.Count(string(output), "\n") > processHealthParameterA {
		return &vroolierr.Error{
			Code:       "system_overload",
			Category:   "Runtime",
			HTTPStatus: http.StatusServiceUnavailable,
			Message:    "system overload: too many processes",
		}
	}
	return nil
}

func (a *App) discoverRunningScenarios() ([]RunningScenario, error) {
	views, err := a.Scenarios.Running()
	if err != nil {
		return nil, err
	}
	result := make([]RunningScenario, 0, len(views))
	for _, item := range views {
		result = append(result, RunningScenario{
			Name:      item.Name,
			Status:    item.Status,
			Processes: item.Processes,
			StartedAt: item.StartedAt,
			Runtime:   item.Runtime,
			Ports:     item.Ports,
		})
	}
	return result, nil
}

func (a *App) loadScenarioRuntime(name string) (scenario.Scenario, process.ScenarioRuntime, scenario.RuntimeDetails, error) {
	detail, err := a.Scenarios.Detail(name)
	if err != nil {
		return scenario.Scenario{}, process.ScenarioRuntime{}, scenario.RuntimeDetails{}, err
	}
	return detail.Scenario, detail.Runtime, detail.Details, nil
}

func (a *App) PerformHealthCheck(check HealthCheckConfig, scenarioName string, ports map[string]int) error {
	switch check.Type {
	case "http":
		return a.performHTTPHealthCheck(check, ports)
	case "postgres":
		return a.performPostgresHealthCheck(check)
	default:
		return &vroolierr.Error{
			Code:       "unsupported_healthcheck_type",
			Category:   "Usage",
			HTTPStatus: http.StatusBadRequest,
			Message:    fmt.Sprintf("unsupported health check type: %s", check.Type),
		}
	}
}

func (a *App) performHTTPHealthCheck(check HealthCheckConfig, ports map[string]int) error {
	target := check.Target
	for varName, port := range ports {
		replacement := strconv.Itoa(port)
		target = strings.ReplaceAll(target, "${"+varName+"}", replacement)
		target = strings.ReplaceAll(target, "$"+varName, replacement)
	}
	if _, err := url.Parse(target); err != nil {
		return &vroolierr.Error{Code: "invalid_healthcheck_url", Category: "Usage", HTTPStatus: http.StatusBadRequest, Message: fmt.Sprintf("invalid URL: %s", target), Err: err}
	}
	timeout := time.Duration(check.Timeout) * time.Millisecond
	if timeout == 0 {
		timeout = tuning.ServiceHealthTimeout()
	}
	resp, err := (&http.Client{Timeout: timeout}).Get(target)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &vroolierr.Error{Code: "http_healthcheck_failed", Category: "Runtime", HTTPStatus: http.StatusBadGateway, Message: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	return nil
}

func (a *App) performPostgresHealthCheck(check HealthCheckConfig) error {
	timeout := time.Duration(check.Timeout) * time.Millisecond
	if timeout == 0 {
		timeout = tuning.HealthCheckTimeout()
	}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.ProcessHealthCheckTimeout(timeout))
	defer cancel()
	// A valid resource response is authoritative, including a healthy result.
	if checked, err := a.postgresResourceStatus(ctx); checked {
		return err
	}
	address := "127.0.0.1:5432"
	if parsed, err := parsePostgresAddress(check.Target); err == nil && parsed != "" {
		address = parsed
	}
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return &vroolierr.Error{Code: "postgres_healthcheck_failed", Category: "Runtime", HTTPStatus: http.StatusServiceUnavailable, Message: fmt.Sprintf("postgres health check failed for %q", address), Err: err}
	}
	_ = conn.Close()
	return nil
}

func (a *App) postgresResourceStatus(ctx context.Context) (bool, error) {
	if _, err := a.LookPathFn("vrooli"); err != nil {
		return false, nil
	}
	output, err := a.CommandFn(ctx, "vrooli", "resource", "status", "postgres", "--json")
	if err != nil {
		return false, nil
	}
	var status struct {
		Running   bool  `json:"running"`
		Healthy   *bool `json:"healthy"`
		Installed bool  `json:"installed"`
	}
	if err := json.Unmarshal(output, &status); err != nil {
		return false, nil
	}
	if !status.Installed {
		return true, postgresStatusError("postgres_not_installed", "postgres resource not installed")
	}
	if !status.Running {
		return true, postgresStatusError("postgres_not_running", "postgres resource not running")
	}
	if status.Healthy != nil && !*status.Healthy {
		return true, postgresStatusError("postgres_unhealthy", "postgres resource unhealthy")
	}
	return true, nil
}

func postgresStatusError(code, message string) error {
	return &vroolierr.Error{Code: code, Category: "Runtime", HTTPStatus: http.StatusServiceUnavailable, Message: message}
}

func parsePostgresAddress(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", nil
	}
	if hasPostgresScheme(target) {
		u, err := url.Parse(target)
		if err != nil {
			return "", err
		}
		host := u.Hostname()
		if host == "" {
			return "", nil
		}
		port := u.Port()
		if port == "" {
			port = "5432"
		}
		return net.JoinHostPort(host, port), nil
	}
	if strings.Contains(target, ":") {
		host, port, err := net.SplitHostPort(target)
		if err == nil && host != "" && port != "" {
			return net.JoinHostPort(host, port), nil
		}
		return "", err
	}
	return "", nil
}

func hasPostgresScheme(target string) bool {
	scheme, _, ok := strings.Cut(target, "://")
	return ok && (scheme == "postgres" || scheme == "postgresql")
}
