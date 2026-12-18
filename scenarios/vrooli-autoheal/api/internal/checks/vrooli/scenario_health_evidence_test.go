package vrooli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks/testutil"
)

// Readiness refusals must retain their actual cause through monitoring and
// action verification; a bare degraded enum conceals a startup/restart loop.
func TestScenarioHealthEvidenceRetainsStartupReadinessCause(t *testing.T) {
	executor := testutil.NewMockExecutor()
	executor.Responses["vrooli scenario status test-scenario --json"] = testutil.MockResponse{Output: []byte(`{"success":true,"scenario":{"name":"test-scenario","status":"running","health_status":"degraded","health_error":"functional: startup initializing: in_flight_runs"}}`)}
	check := NewScenarioCheck("test-scenario", true, WithScenarioExecutor(executor), WithScenarioRecoveryPolling(5*time.Millisecond, time.Millisecond, 0))
	result := check.Run(t.Context())
	if result.Details["healthError"] != "functional: startup initializing: in_flight_runs" || result.Status != checks.StatusWarning {
		t.Fatalf("startup evidence lost: %+v", result)
	}
	verification := check.verifyRecovery(context.Background(), checks.ActionResult{ActionID: "restart", CheckID: check.ID()}, "restart", time.Now())
	if verification.Success || !strings.Contains(verification.Output, "functional: startup initializing: in_flight_runs") {
		t.Fatalf("failed readiness verification lost actual cause: %+v", verification)
	}
}

func TestScenarioCheckAutoHealEligibilityDistinguishesDegradationFromFailure(t *testing.T) {
	tests := []struct {
		name       string
		statusJSON string
		probe      ComponentProbeState
		wantStatus checks.Status
		wantAuto   *bool
	}{
		{
			name:       "degraded with reachable UI stays diagnostic only",
			statusJSON: `{"success":true,"scenario":{"name":"test-scenario","status":"running","health_status":"degraded","health_error":"functional: backup posture degraded","ports":{"UI_PORT":21000}}}`,
			probe:      ComponentProbeOK,
			wantStatus: checks.StatusWarning,
			wantAuto:   boolPointer(false),
		},
		{
			name:       "degraded without component evidence stays diagnostic only",
			statusJSON: `{"success":true,"scenario":{"name":"test-scenario","status":"running","health_status":"degraded","health_error":"functional: backup posture degraded"}}`,
			probe:      ComponentProbeSkipped,
			wantStatus: checks.StatusWarning,
			wantAuto:   boolPointer(false),
		},
		{
			name:       "failed UI is actionable",
			statusJSON: `{"success":true,"scenario":{"name":"test-scenario","status":"running","health_status":"degraded","health_error":"functional: backup posture degraded","ports":{"UI_PORT":21000}}}`,
			probe:      ComponentProbeUnreachable,
			wantStatus: checks.StatusWarning,
			wantAuto:   boolPointer(true),
		},
		{
			name:       "stopped critical scenario remains eligible by default",
			statusJSON: `{"success":true,"scenario":{"name":"test-scenario","status":"stopped","health_status":"unhealthy"}}`,
			wantStatus: checks.StatusCritical,
		},
		{
			name:       "running but critically unhealthy scenario remains eligible by default",
			statusJSON: `{"success":true,"scenario":{"name":"test-scenario","status":"running","health_status":"unhealthy"}}`,
			wantStatus: checks.StatusCritical,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			executor := testutil.NewMockExecutor()
			executor.Responses["vrooli scenario status test-scenario --json"] = testutil.MockResponse{Output: []byte(tt.statusJSON)}
			check := NewScenarioCheck("test-scenario", true,
				WithScenarioExecutor(executor),
				WithScenarioComponentProbe(func(context.Context, int32) ComponentProbeState { return tt.probe }),
			)

			result := check.Run(context.Background())
			if result.Status != tt.wantStatus {
				t.Fatalf("status = %v, want %v; result: %+v", result.Status, tt.wantStatus, result)
			}
			if tt.wantAuto != nil {
				got, ok := result.Details["autoHealEligible"].(bool)
				if !ok || got != *tt.wantAuto {
					t.Errorf("autoHealEligible = %v, want %t", result.Details["autoHealEligible"], *tt.wantAuto)
				}
			} else if eligible, ok := result.Details["autoHealEligible"].(bool); ok && !eligible {
				t.Errorf("critical finding was explicitly vetoed from auto-heal: %+v", result.Details)
			}

			if tt.wantStatus == checks.StatusWarning {
				if result.Details["healthError"] != "functional: backup posture degraded" {
					t.Errorf("healthError = %v, want original diagnostic", result.Details["healthError"])
				}
				if tt.probe != ComponentProbeUnreachable {
					foundManualRestart := false
					for _, action := range check.RecoveryActions(&result) {
						if action.ID == "restart" && action.Available {
							foundManualRestart = true
						}
					}
					if !foundManualRestart {
						t.Error("generic degraded warning should retain the available manual restart action")
					}
				}
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }
