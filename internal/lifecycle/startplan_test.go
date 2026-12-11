package lifecycle

import "testing"

func TestPlanStartDecisionTable(t *testing.T) {
	cases := []struct {
		name       string
		in         startPlanInput
		wantAction startAction
		wantCauses restartCauses
	}{
		{
			name:       "authoritative healthy fresh reuses",
			in:         startPlanInput{RegistryPresent: true, RegistryAuthoritative: true, Healthy: true},
			wantAction: actionReuse,
		},
		{
			name:       "authoritative unhealthy restarts",
			in:         startPlanInput{RegistryPresent: true, RegistryAuthoritative: true},
			wantAction: actionReplace,
			wantCauses: restartCauses{unhealthy: true},
		},
		{
			name:       "authoritative healthy but stale restarts",
			in:         startPlanInput{RegistryPresent: true, RegistryAuthoritative: true, Healthy: true, FreshnessStale: true},
			wantAction: actionReplace,
			wantCauses: restartCauses{stale: true},
		},
		{
			name:       "authoritative unhealthy and stale restarts",
			in:         startPlanInput{RegistryPresent: true, RegistryAuthoritative: true, FreshnessStale: true},
			wantAction: actionReplace,
			wantCauses: restartCauses{unhealthy: true, stale: true},
		},
		{
			name:       "present but non-authoritative cleans up first",
			in:         startPlanInput{RegistryPresent: true},
			wantAction: actionReplace,
			wantCauses: restartCauses{staleRegistry: true},
		},
		{
			name:       "absent starts fresh",
			in:         startPlanInput{},
			wantAction: actionStartFresh,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := planStart(tc.in)
			if plan.Action != tc.wantAction {
				t.Fatalf("action = %v, want %v", plan.Action, tc.wantAction)
			}
			if plan.Causes != tc.wantCauses {
				t.Fatalf("causes = %+v, want %+v", plan.Causes, tc.wantCauses)
			}
		})
	}
}

func TestRestartCausePresentationIsStable(t *testing.T) {
	for _, tc := range []struct {
		causes restartCauses
		want   string
	}{
		{restartCauses{unhealthy: true}, "unhealthy"},
		{restartCauses{stale: true}, "stale"},
		{restartCauses{unhealthy: true, stale: true}, "unhealthy; stale"},
		{restartCauses{staleRegistry: true}, "stale registry instance"},
		{restartCauses{explicitRestart: true}, "restart requested"},
	} {
		if got := tc.causes.String(); got != tc.want {
			t.Errorf("cause string = %q, want %q", got, tc.want)
		}
	}
}
