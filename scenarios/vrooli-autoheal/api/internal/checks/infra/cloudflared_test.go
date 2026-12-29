// Package infra tests for cloudflared health check
// [REQ:INFRA-CLOUDFLARED-001] [REQ:TEST-SEAM-001]
package infra

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks/testutil"

	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
)

// =============================================================================
// CloudflaredCheck Unit Tests with Mock Interfaces
// =============================================================================

// Host service tests provide their own installation. A managed-only
// computer has no cloudflared executable on PATH.
type installedCloudflared struct{}

func (installedCloudflared) LookPath(name string) (string, error) {
	if name == "cloudflared" {
		return "/test/cloudflared", nil
	}
	return "", testutil.ErrCommandNotFound
}

// TestCloudflaredCheckRunWithMock_ServiceActive tests when cloudflared service is active
// [REQ:INFRA-CLOUDFLARED-001] [REQ:TEST-SEAM-001]
func TestCloudflaredCheckRunWithMock_ServiceActive(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	// Service is active
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	mockExec.Responses["vrooli scenario port app-monitor UI_PORT"] = testutil.MockResponse{
		Output: []byte(""),
		Error:  testutil.ErrCommandNotFound,
	}
	// No errors in logs (use default response)
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(""),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithLocalTestPort(0), // Disable local port test
	)

	result := check.Run(context.Background())

	if result.Status != checks.StatusOK {
		t.Errorf("Status = %v, want %v (Message: %s)", result.Status, checks.StatusOK, result.Message)
	}
	if result.CheckID != check.ID() {
		t.Errorf("CheckID = %q, want %q", result.CheckID, check.ID())
	}
}

func TestCloudflaredCheckRunWithMock_ManagedResource(t *testing.T) {
	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["vrooli resource status cloudflared --health-only --no-fast --json"] = testutil.MockResponse{
		Output: []byte(`{"success":true,"running":true,"healthy":true,"status":"healthy","serving":true}`),
	}

	check := NewCloudflaredCheck(&platform.Capabilities{Platform: platform.Linux, SupportsSystemd: true},
		WithCloudflaredExecutor(mockExec),
		WithManagedResource(true),
	)
	result := check.Run(context.Background())

	if result.Status != checks.StatusOK {
		t.Fatalf("Status = %v, want %v (Message: %s)", result.Status, checks.StatusOK, result.Message)
	}
	if result.Details["resourceHealthy"] != true || result.Details["resourceServing"] != true {
		t.Fatalf("managed resource details = %#v, want healthy and serving", result.Details)
	}
}

// TestCloudflaredCheckRunWithMock_ServiceInactive tests when cloudflared service is not active
func TestCloudflaredCheckRunWithMock_ServiceInactive(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("inactive"),
		Error:  testutil.ErrConnectionRefused,
	}

	check := NewCloudflaredCheck(caps, WithCloudflaredLookPather(installedCloudflared{}), WithCloudflaredExecutor(mockExec))
	result := check.Run(context.Background())

	if result.Status != checks.StatusCritical {
		t.Errorf("Status = %v, want %v", result.Status, checks.StatusCritical)
	}
	if result.Message != "Cloudflared service not active" {
		t.Errorf("Message = %q, want %q", result.Message, "Cloudflared service not active")
	}
}

// TestCloudflaredCheckRunWithMock_NoSystemd tests when systemd is not available
func TestCloudflaredCheckRunWithMock_NoSystemd(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: false,
	}

	mockExec := testutil.NewMockExecutor()
	check := NewCloudflaredCheck(caps, WithCloudflaredLookPather(installedCloudflared{}), WithCloudflaredExecutor(mockExec))
	result := check.Run(context.Background())

	// Without systemd, we can't verify running status (returns Warning)
	validStatuses := map[checks.Status]bool{
		checks.StatusWarning: true,
		checks.StatusOK:      true,
	}
	if !validStatuses[result.Status] {
		t.Errorf("Status = %v, want Warning or OK", result.Status)
	}
}

// TestCloudflaredCheckRunWithMock_HighErrorRate tests warning on high error rate
func TestCloudflaredCheckRunWithMock_HighErrorRate(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	// Service is active
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	// Return logs with many ERR entries (more than threshold of 10)
	errLogs := "ERR: error1\nERR: error2\nERR: error3\nERR: error4\nERR: error5\n" +
		"ERR: error6\nERR: error7\nERR: error8\nERR: error9\nERR: error10\nERR: error11\n"
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(errLogs),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithLocalTestPort(0), // Disable local port test
	)

	result := check.Run(context.Background())

	if result.Status != checks.StatusWarning {
		t.Errorf("Status = %v, want %v (high error rate)", result.Status, checks.StatusWarning)
	}
}

// TestCloudflaredCheckRecoveryActions tests recovery action availability
func TestCloudflaredCheckRecoveryActions(t *testing.T) {
	tests := []struct {
		name            string
		lastResult      *checks.Result
		expectAvailable map[string]bool
	}{
		{
			name:       "nil result",
			lastResult: nil,
			expectAvailable: map[string]bool{
				"start":       true, // Default: isInstalled=true, isRunning=false, so start is available
				"restart":     true,
				"test-tunnel": false, // Not running
				"logs":        true,
				"diagnose":    true,
			},
		},
		{
			name: "service not running",
			lastResult: &checks.Result{
				Details: map[string]interface{}{
					"installed":     true,
					"serviceStatus": "inactive",
				},
			},
			expectAvailable: map[string]bool{
				"start":       true,
				"restart":     true,
				"test-tunnel": false,
				"logs":        true,
				"diagnose":    true,
			},
		},
		{
			name: "service running",
			lastResult: &checks.Result{
				Details: map[string]interface{}{
					"installed":     true,
					"serviceStatus": "active",
				},
			},
			expectAvailable: map[string]bool{
				"start":       false, // Already running
				"restart":     true,
				"test-tunnel": true, // Available when running
				"logs":        true,
				"diagnose":    true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := NewCloudflaredCheck(testCaps())
			actions := check.RecoveryActions(tt.lastResult)

			actionMap := make(map[string]checks.RecoveryAction)
			for _, a := range actions {
				actionMap[a.ID] = a
			}

			for id, expectAvail := range tt.expectAvailable {
				action, exists := actionMap[id]
				if !exists {
					t.Errorf("Action %q not found", id)
					continue
				}
				if action.Available != expectAvail {
					t.Errorf("Action %q.Available = %v, want %v", id, action.Available, expectAvail)
				}
			}
		})
	}
}

// TestCloudflaredCheckRecoveryActionsAllSafe verifies no dangerous actions
func TestCloudflaredCheckRecoveryActionsAllSafe(t *testing.T) {
	check := NewCloudflaredCheck(testCaps())
	actions := check.RecoveryActions(nil)

	for _, a := range actions {
		if a.Dangerous {
			t.Errorf("Action %q should not be dangerous", a.ID)
		}
	}
}

// TestCloudflaredCheckExecuteAction_Start tests the start action
func TestCloudflaredCheckExecuteAction_Start(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	// Start command succeeds
	mockExec.Responses["vrooli host service start cloudflared --json"] = testutil.MockResponse{
		Output: []byte(`{"version":"v1","action":"host.service.recover","status":"verified","evidence":{"active":true}}`),
		Error:  nil,
	}
	// Verification: service is now active
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	// No errors in logs
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(""),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithLocalTestPort(0),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result := check.ExecuteAction(ctx, "start")

	if result.ActionID != "start" {
		t.Errorf("ActionID = %q, want %q", result.ActionID, "start")
	}
	if result.CheckID != check.ID() {
		t.Errorf("CheckID = %q, want %q", result.CheckID, check.ID())
	}
}

// TestCloudflaredCheckExecuteAction_Restart tests the restart action
func TestCloudflaredCheckExecuteAction_Restart(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["vrooli host service restart cloudflared --json"] = testutil.MockResponse{
		Output: []byte(`{"version":"v1","action":"host.service.recover","status":"verified","evidence":{"active":true}}`),
		Error:  nil,
	}
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(""),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithLocalTestPort(0),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result := check.ExecuteAction(ctx, "restart")

	if result.ActionID != "restart" {
		t.Errorf("ActionID = %q, want %q", result.ActionID, "restart")
	}
}

// TestCloudflaredCheckExecuteAction_Logs tests the logs action
func TestCloudflaredCheckExecuteAction_Logs(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["journalctl --no-pager -o short-iso -u cloudflared -n 100"] = testutil.MockResponse{
		Output: []byte("Jun 01 12:00:00 server cloudflared[1234]: Tunnel established\nJun 01 12:01:00 server cloudflared[1234]: Connection healthy"),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps, WithCloudflaredExecutor(mockExec))

	result := check.ExecuteAction(context.Background(), "logs")

	if !result.Success {
		t.Errorf("Success = %v, want true", result.Success)
	}
	if result.ActionID != "logs" {
		t.Errorf("ActionID = %q, want %q", result.ActionID, "logs")
	}
	if result.Message != "Retrieved cloudflared logs" {
		t.Errorf("Message = %q, want %q", result.Message, "Retrieved cloudflared logs")
	}
}

// TestCloudflaredCheckExecuteAction_Diagnose tests the diagnose action
func TestCloudflaredCheckExecuteAction_Diagnose(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["systemctl status cloudflared"] = testutil.MockResponse{
		Output: []byte("● cloudflared.service - cloudflared\n   Active: active (running)"),
		Error:  nil,
	}
	mockExec.Responses["cloudflared tunnel info"] = testutil.MockResponse{
		Output: []byte("Tunnel ID: abc123\nConnections: 4"),
		Error:  nil,
	}
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(""),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithLocalTestPort(0),
	)

	result := check.ExecuteAction(context.Background(), "diagnose")

	if !result.Success {
		t.Errorf("Success = %v, want true", result.Success)
	}
	if result.ActionID != "diagnose" {
		t.Errorf("ActionID = %q, want %q", result.ActionID, "diagnose")
	}
	if result.Message != "Diagnostic information gathered" {
		t.Errorf("Message = %q, want %q", result.Message, "Diagnostic information gathered")
	}
}

// TestCloudflaredCheckExecuteAction_UnknownAction tests unknown action handling
func TestCloudflaredCheckExecuteAction_UnknownAction(t *testing.T) {
	check := NewCloudflaredCheck(testCaps())

	result := check.ExecuteAction(context.Background(), "unknown-action")

	if result.Success {
		t.Error("Success should be false for unknown action")
	}
	if result.Error != "unknown action: unknown-action" {
		t.Errorf("Error = %q, want %q", result.Error, "unknown action: unknown-action")
	}
}

// TestCloudflaredCheckExecuteAction_StartFailure tests start action failure
func TestCloudflaredCheckExecuteAction_StartFailure(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["vrooli host service start cloudflared --json"] = testutil.MockResponse{
		Output: []byte("Failed to start cloudflared.service: Unit cloudflared.service not found."),
		Error:  testutil.ErrCommandNotFound,
	}

	check := NewCloudflaredCheck(caps, WithCloudflaredExecutor(mockExec))

	result := check.ExecuteAction(context.Background(), "start")

	if result.Success {
		t.Error("Success should be false when start fails")
	}
	if result.Message != "Failed to start cloudflared service" {
		t.Errorf("Message = %q, want %q", result.Message, "Failed to start cloudflared service")
	}
}

// TestCloudflaredSelectVerifyMethod tests verify method selection
func TestCloudflaredSelectVerifyMethod(t *testing.T) {
	tests := []struct {
		name     string
		caps     *platform.Capabilities
		expected CloudflaredVerifyCapability
	}{
		{
			name: "linux with systemd",
			caps: &platform.Capabilities{
				Platform:        platform.Linux,
				SupportsSystemd: true,
			},
			expected: CanVerifyViaSystemd,
		},
		{
			name: "linux without systemd",
			caps: &platform.Capabilities{
				Platform:        platform.Linux,
				SupportsSystemd: false,
			},
			expected: CannotVerifyRunning,
		},
		{
			name: "macos",
			caps: &platform.Capabilities{
				Platform:        platform.MacOS,
				SupportsSystemd: false,
			},
			expected: CannotVerifyRunning,
		},
		{
			name: "windows",
			caps: &platform.Capabilities{
				Platform:        platform.Windows,
				SupportsSystemd: false,
			},
			expected: CannotVerifyRunning,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SelectCloudflaredVerifyMethod(tt.caps)
			if result != tt.expected {
				t.Errorf("SelectCloudflaredVerifyMethod() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// TestCloudflaredCheckCountRecentErrors tests error counting in logs
func TestCloudflaredCheckCountRecentErrors(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	tests := []struct {
		name          string
		logOutput     string
		expectedCount int
	}{
		{
			name:          "no errors",
			logOutput:     "INFO: Connection established\nINFO: Tunnel ready",
			expectedCount: 0,
		},
		{
			name:          "some errors",
			logOutput:     "ERR: Connection failed\nINFO: Retrying\nERR: Timeout\nERR: DNS lookup failed",
			expectedCount: 3,
		},
		{
			name: "ignores origin service unreachable noise",
			logOutput: "2026-02-19T06:06:28Z ERR  error=\"Unable to reach the origin service. The service may be down or it may not be responding to traffic from cloudflared: dial tcp 127.0.0.1:36236: connect: connection refused\" connIndex=1 event=1 ingressRule=10 originService=http://localhost:36236\n" +
				"2026-02-19T06:06:28Z ERR Request failed error=\"Unable to reach the origin service. The service may be down or it may not be responding to traffic from cloudflared: dial tcp 127.0.0.1:36236: connect: connection refused\" connIndex=1 dest=https://vrooli-autoheal.itsagitime.com/api/v1/status event=0 ip=198.41.200.73 type=http\n" +
				"2026-02-19T06:06:30Z ERR Failed to serve tunnel connection error=\"quic: timeout\"",
			expectedCount: 1,
		},
		{
			name:          "empty logs",
			logOutput:     "",
			expectedCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockExec := testutil.NewMockExecutor()
			mockExec.DefaultResponse = testutil.MockResponse{
				Output: []byte(tt.logOutput),
				Error:  nil,
			}

			check := NewCloudflaredCheck(caps, WithCloudflaredExecutor(mockExec))
			count := check.countRecentErrors(context.Background())

			if count != tt.expectedCount {
				t.Errorf("countRecentErrors() = %d, want %d", count, tt.expectedCount)
			}
		})
	}
}

func TestCloudflaredCheckRunWithMock_OriginUnreachableNoiseDoesNotTriggerWarning(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	mockExec.Responses["vrooli scenario port app-monitor UI_PORT"] = testutil.MockResponse{
		Output: []byte(""),
		Error:  testutil.ErrCommandNotFound,
	}

	noiseLine := "2026-02-19T06:06:28Z ERR Request failed error=\"Unable to reach the origin service. The service may be down or it may not be responding to traffic from cloudflared: dial tcp 127.0.0.1:36236: connect: connection refused\""
	logs := ""
	for i := 0; i < 30; i++ {
		logs += noiseLine + "\n"
	}
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(logs),
		Error:  nil,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithLocalTestPort(0), // disable connectivity probe; isolate error-rate behavior
	)

	result := check.Run(context.Background())
	if result.Status != checks.StatusOK {
		t.Fatalf("Status = %v, want %v (message: %s)", result.Status, checks.StatusOK, result.Message)
	}

	got, ok := result.Details["recentErrorCount"].(int)
	if !ok {
		t.Fatalf("recentErrorCount type = %T, want int", result.Details["recentErrorCount"])
	}
	if got != 0 {
		t.Fatalf("recentErrorCount = %d, want 0", got)
	}
}

// TestCloudflaredCheckExecutorInjection verifies executor is properly injected
func TestCloudflaredCheckExecutorInjection(t *testing.T) {
	mockExec := testutil.NewMockExecutor()
	check := NewCloudflaredCheck(testCaps(), WithCloudflaredExecutor(mockExec))

	if check.executor != mockExec {
		t.Error("Executor was not properly injected")
	}
}

// TestCloudflaredCheckDefaultExecutor verifies default executor is used
func TestCloudflaredCheckDefaultExecutor(t *testing.T) {
	check := NewCloudflaredCheck(testCaps())

	if check.executor != checks.DefaultExecutor {
		t.Error("Default executor should be used when not injected")
	}
}

// TestCloudflaredCheckRun_AutoDetectsAppMonitorPort ensures local tunnel probe
// uses the current app-monitor UI port instead of a stale hardcoded default.
func TestCloudflaredCheckRun_AutoDetectsAppMonitorPort(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	mockExec.Responses["vrooli scenario port app-monitor UI_PORT"] = testutil.MockResponse{
		Output: []byte("UI_PORT=35000\n"),
		Error:  nil,
	}
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(""),
		Error:  nil,
	}

	mockHTTP := testutil.NewMockHTTPClient()
	mockHTTP.DefaultResponse = testutil.MockHTTPResponse{
		Error: testutil.ErrConnectionRefused,
	}
	mockHTTP.Responses["http://127.0.0.1:35000/"] = testutil.MockHTTPResponse{
		StatusCode: 200,
		Body:       "ok",
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithCloudflaredHTTPClient(mockHTTP),
	)

	result := check.Run(context.Background())

	if result.Status != checks.StatusOK {
		t.Fatalf("Status = %v, want %v (Message: %s)", result.Status, checks.StatusOK, result.Message)
	}

	gotPort, ok := result.Details["localTestPort"]
	if !ok {
		t.Fatalf("expected localTestPort in details, got: %+v", result.Details)
	}
	if gotPort != 35000 {
		t.Fatalf("localTestPort = %v, want 35000", gotPort)
	}
}

// TestCloudflaredCheckRun_SkipsLocalProbeWhenNoPort verifies cloudflared is
// still healthy when no stable local test port can be determined.
func TestCloudflaredCheckRun_SkipsLocalProbeWhenNoPort(t *testing.T) {
	caps := &platform.Capabilities{
		Platform:        platform.Linux,
		SupportsSystemd: true,
	}

	mockExec := testutil.NewMockExecutor()
	mockExec.Responses["systemctl is-active cloudflared"] = testutil.MockResponse{
		Output: []byte("active"),
		Error:  nil,
	}
	mockExec.Responses["vrooli scenario port app-monitor UI_PORT"] = testutil.MockResponse{
		Output: []byte(""),
		Error:  testutil.ErrCommandNotFound,
	}
	mockExec.DefaultResponse = testutil.MockResponse{
		Output: []byte(""),
		Error:  nil,
	}

	mockHTTP := testutil.NewMockHTTPClient()
	mockHTTP.DefaultResponse = testutil.MockHTTPResponse{
		Error: testutil.ErrConnectionRefused,
	}

	check := NewCloudflaredCheck(caps,
		WithCloudflaredLookPather(installedCloudflared{}),
		WithCloudflaredExecutor(mockExec),
		WithCloudflaredHTTPClient(mockHTTP),
	)

	result := check.Run(context.Background())
	if result.Status != checks.StatusOK {
		t.Fatalf("Status = %v, want %v (Message: %s)", result.Status, checks.StatusOK, result.Message)
	}
}

func TestManagedTunnelObservationDoesNotDependOnAHostBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		name      string
		status    string
		want      checks.Status
		installed bool
		restart   bool
	}{
		{"absent", `{"success":true,"running":false,"installed":false}`, checks.StatusWarning, false, false},
		{"disabled", `{"success":true,"installed":true,"running":false,"resource":{"resource":{"enabled":false}}}`, checks.StatusWarning, true, false},
		{"verified", `{"success":true,"installed":true,"running":true,"healthy":true,"serving":true}`, checks.StatusOK, true, true},
		{"down", `{"success":true,"installed":true,"running":false,"healthy":false,"serving":false}`, checks.StatusCritical, true, true},
		{"serving", `{"success":true,"installed":true,"running":true,"healthy":false,"serving":true}`, checks.StatusWarning, true, true},
		{"unknown", `{"success":false}`, checks.StatusCritical, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			executor := testutil.NewMockExecutor()
			executor.Responses["vrooli resource status cloudflared --health-only --no-fast --json"] = testutil.MockResponse{Output: []byte(tc.status)}
			check := NewCloudflaredCheck(testCaps(), WithManagedResource(true), WithCloudflaredExecutor(executor))
			result := check.Run(context.Background())
			if result.Status != tc.want || result.Details["installed"] != tc.installed || len(executor.Calls) != 1 {
				t.Fatalf("status = %v, details = %v, calls = %v", result.Status, result.Details, executor.Calls)
			}
			for _, action := range check.RecoveryActions(&result) {
				if action.ID == "restart" && action.Available != tc.restart {
					t.Errorf("unexpected restart availability %t", action.Available)
				}
				if !tc.restart && action.ID == "start" && action.Available {
					t.Errorf("unexpected start for %s", tc.name)
				}
				if !tc.installed && action.Available {
					t.Errorf("absent connector offers %s", action.ID)
				}
			}
		})
	}
}
