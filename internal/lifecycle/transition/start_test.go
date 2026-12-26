package transition

import "testing"

func TestReplayStart(t *testing.T) {
	// Recorded decisions from the old planStart, including the caller's
	// explicit restart override and setup's forced stale verdict.
	cases := []struct {
		facts         Facts
		before, after Action
	}{
		{Facts{Ensure, Absent, "", Unknown, ""}, Launch, Launch},
		{Facts{Ensure, Registered, "", Unknown, ""}, Reconcile, Reconcile},
		{Facts{Ensure, Authoritative, Serving, Current, ""}, Reuse, Reuse},
		{Facts{Ensure, Authoritative, Unavailable, Current, ""}, Replace, Replace},
		{Facts{Ensure, Authoritative, Unavailable, Stale, ""}, Replace, Replace},
		{Facts{Ensure, Authoritative, Serving, Stale, ""}, Replace, Reuse},
		{Facts{Restart, Authoritative, Serving, Current, ""}, Replace, Replace},
		{Facts{ForceSetup, Authoritative, Serving, Stale, ""}, Replace, Replace},
		{Facts{RefreshDependency, Authoritative, Serving, Stale, ""}, Replace, Replace},
	}
	for _, tc := range cases {
		got := Decide(tc.facts)
		if got != tc.after {
			t.Errorf("%+v: got %s, want %s", tc.facts, got, tc.after)
		}
		if got != tc.before {
			t.Logf("intentional change %+v: %s -> %s", tc.facts, tc.before, got)
		}
	}
}

func TestIncompleteEvidence(t *testing.T) {
	for in, want := range map[Facts]Action{
		{Restart, Unverified, Serving, Stale, ""}:    Block,
		{ForceSetup, Unverified, Serving, Stale, ""}: Block,
		{Restart, Authoritative, "", Unknown, ""}:    Replace,
		{}:                                       Block,
		{Ensure, Authoritative, "", Unknown, ""}: Block,
		{RefreshDependency, Authoritative, Serving, Unknown, ""}: Reuse,
		{RefreshDependency, Authoritative, Serving, Current, ""}: Reuse,
		{ForceSetup, Authoritative, Serving, Current, ""}:        Replace,
		{Restart, Absent, "", Unknown, ""}:                       Launch,
	} {
		if got := Decide(in); got != want {
			t.Errorf("%+v: got %s, want %s", in, got, want)
		}
	}
}

func TestStopDecisionTable(t *testing.T) {
	for in, want := range map[Facts]Action{
		{Intent: Stop, Presence: Authoritative, Demand: DemandActive}:          Retire,
		{Intent: Stop, Presence: Absent}:                                       Reconcile,
		{Intent: Stop, Presence: Registered}:                                   Reconcile,
		{Intent: Stop, Presence: Unverified}:                                   Block,
		{Intent: Stop, Presence: Authoritative, Demand: DemandClaimed}:         Block,
		{Intent: Restart, Presence: Authoritative, Demand: DemandClaimed}:      Block,
		{Intent: DemandStop, Presence: Authoritative, Demand: DemandActive}:    Block,
		{Intent: DemandStop, Presence: Authoritative, Demand: DemandUnclaimed}: Block,
		{Intent: DemandStop, Presence: Unverified, Demand: DemandClaimed}:      Block,
		{Intent: DemandStop, Presence: Authoritative, Demand: DemandClaimed}:   Retire,
	} {
		if got := Decide(in); got != want {
			t.Errorf("%+v: got %s want %s", in, got, want)
		}
	}
}
