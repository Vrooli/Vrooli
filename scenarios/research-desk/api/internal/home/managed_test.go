package home

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
)

func TestOpenCodeSnapshotRetainsManagedStartAcrossOutage(t *testing.T) {
	f := newFixture(t)
	const id = "local-models-w1-20261111"
	dir := filepath.Dir(f.charter(id))
	writeFile(t, filepath.Join(dir, PacketFile), `{"schema":"research-desk.packet/v1","commission_id":"local-models-w1-20261111","spec":{"manager_runtime":"agent-manager","manager_runner":"opencode","allowance_hours":1}}`)
	launch := managedLaunchFixture(id)
	data, _ := json.Marshal(launch)
	writeFile(t, filepath.Join(dir, LaunchFile), string(data))
	f.codexHome(t, "foreign", []goalRow{{"other", "Work " + f.charter(id) + ": now", "complete", base}}, nil)
	state := StateLive
	deps := Deps{Clock: f.clock, Procs: f.procs, OpenCodeManager: func(_ context.Context, runID, sessionID, charter string) (ManagedObservation, error) {
		if runID != "managed" || sessionID != "ses" || charter != f.charter(id) {
			t.Fatal("foreign run requested")
		}
		if state == StateUnknown {
			return ManagedObservation{}, errors.New("offline")
		}
		return ManagedObservation{WaitAttention: "delivery held", RepeatedStep: true, State: state, Detail: string(state), Ended: base.Add(time.Hour)}, nil
	}}
	reader := NewReader(Config{ResearchDir: f.research, CodexDir: f.codex}, deps)
	for _, want := range []State{StateLive, StatePaused, StateUnknown, StateStopped} {
		state = want
		snap, err := reader.Snapshot(context.Background(), Options{})
		if err != nil {
			t.Fatal(err)
		}
		c := snap.Commission(id)
		if want == StateUnknown {
			if c.ObservedManager != nil {
				t.Fatalf("outage supplied a live observation: %+v", c.ObservedManager)
			}
		} else if c.ObservedManager == nil || *c.ObservedManager != (ObservedManager{RunID: "managed", SessionID: "ses"}) {
			t.Fatalf("missing observed identity for %s: %+v", want, c.ObservedManager)
		}
		if c.State != want || c.Session != nil || !c.Started.Known || !c.Started.Value.Equal(base) || !c.AllowanceEnd.Value.Equal(base.Add(time.Hour)) || c.NeverStarted.Assertable || c.Ended.Known != (want == StateStopped) {
			t.Fatalf("want %s got %+v", want, c)
		}
		if strings.Contains(strings.Join(c.Flags, " "), "Repeated next step") != (want == StateLive) {
			t.Fatalf("unexpected review flags for %s: %v", want, c.Flags)
		}
		if strings.Contains(strings.Join(c.Flags, " "), "delivery held") {
			t.Fatalf("delivery warning after expiry: %v", c.Flags)
		}
		if want == StateLive && !strings.Contains(strings.Join(c.Flags, " "), "Allowance expired") {
			t.Fatalf("missing wind-down flag %v", c.Flags)
		}
	}

	state = StatePaused
	deps.Clock = schedule.NewFake(base.Add(30 * time.Minute))
	fresh := NewReader(Config{ResearchDir: f.research, CodexDir: f.codex}, deps)
	before, readErr := fresh.Snapshot(context.Background(), Options{})
	if readErr != nil || !strings.Contains(strings.Join(before.Commission(id).Flags, " "), "delivery held") {
		t.Fatalf("missing delivery warning during allowance: %v", readErr)
	}

	// A backdated handoff must never shift the allowance or permit a sweep.
	launch.Steps[0].At = base.Add(-time.Second)
	data, err := json.Marshal(launch)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, LaunchFile), string(data))
	snap, err := reader.Snapshot(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c := snap.Commission(id); c.State != StateUnknown || c.Started.Known || c.AllowanceEnd.Known {
		t.Fatalf("accepted mismatched authority and handoff times: %+v", c)
	}
}

func TestManagedNativeReceiptKeepsManagerWhenReviewerNamesCharter(t *testing.T) {
	launch := &LaunchRecord{ManagerRuntime: "agent-manager", ManagedRunID: "root", WebConsoleSessionID: "manager", ThreadID: "goal"}
	records := CodexRecords{Goals: []Goal{
		{SessionID: "manager", ThreadID: "goal", Created: base, Status: "active"},
		{SessionID: "review", ThreadID: "other", Created: base.Add(time.Hour), Status: "complete", Objective: "Review /charter"},
	}}
	matches := recognize("commission", []string{"/charter"}, launch, LaunchFile, records, base)
	if len(matches) != 2 || matches[0].GoalStatus != "active" || matches[1].Kind != MatchRelated {
		t.Fatalf("managed goal displaced: %+v", matches)
	}
}

func managedLaunchFixture(id string) LaunchRecord {
	auth := EffectAuthority{Operation: "research.launch", Target: "research-desk:commission/" + id, CheckedAt: base}
	return LaunchRecord{Schema: LaunchSchema, CommissionID: id, LaunchedBy: "desk", ManagerRuntime: "agent-manager", ManagerRunner: "opencode", ManagedRunID: "managed", GoalDelivery: "prompt_carried", ManagedSessionID: "ses", Authority: &auth, ManagedChecks: []EffectAuthority{auth}, Steps: []LaunchStep{{Step: "goal_sent", At: base}, {Step: "goal_verified", At: base.Add(time.Second)}}}
}

func TestManagedObservationsIsolateSlowRun(t *testing.T) {
	var commissions []*Commission
	for _, id := range []string{"slow", "ready"} {
		l := managedLaunchFixture(id)
		l.ManagedRunID = id
		commissions = append(commissions, &Commission{ID: id, Launch: &l, Spec: &PacketSpec{ManagerRunner: "opencode", ManagerRuntime: "agent-manager"}})
	}
	ready := make(chan struct{})
	deriveEngines(context.Background(), commissions, deriveEnv{now: base.Add(time.Hour)}, func(ctx context.Context, id, _, _ string) (ManagedObservation, error) {
		if id == "slow" {
			select {
			case <-ready:
			case <-ctx.Done():
				return ManagedObservation{}, ctx.Err()
			}
		} else {
			close(ready)
		}
		return ManagedObservation{State: StatePaused}, nil
	})
	for _, c := range commissions {
		if c.State != StatePaused {
			t.Fatalf("%s observation lost: %s", c.ID, c.StateRule)
		}
	}
}
