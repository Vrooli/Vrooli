package controlplane

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestAnAppIsDescribedByItsModeAndWhatRuns(t *testing.T) {
	h := newHome(t)
	for _, id := range []string{"fresh", "kept", "sleepy", "away"} {
		h.app(id, nil)
	}
	h.settings(fields{"apps": fields{"kept": fields{"mode": "always_on"}, "sleepy": fields{"mode": "when_needed"}, "away": fields{"mode": "put_away"}}})
	apps, err := h.door.Apps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]State{"fresh": StateNotInstalled, "kept": StateStopped, "sleepy": StateAsleep, "away": StateOff}
	if len(apps) != len(want) {
		t.Fatalf("apps = %+v", apps)
	}
	for _, app := range apps {
		if app.State != want[app.ID] || (app.Trouble != "") != (app.State == StateStopped) {
			t.Errorf("%s = %+v, want %s", app.ID, app, want[app.ID])
		}
	}

	instance := h.start("kept", "")
	claim, err := h.store.AcquirePortClaim(t.Context(), scenarioruntime.PortClaim{InstanceID: instance.InstanceID, Scenario: "kept", PortName: "ui", EnvVar: "UI_PORT", Port: 35123})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.appState("kept"); got.State != StateRunning || got.URL != "" {
		t.Fatalf("its screen is not there yet: %+v", got)
	}
	if _, err := h.store.BindPortClaim(t.Context(), claim.ClaimID); err != nil {
		t.Fatal(err)
	}
	h.healthy(instance, scenarioruntime.HealthStatusUnhealthy)
	if got := h.appState("kept"); got.State != StateTrouble || got.URL != "http://localhost:35123" || got.Trouble == "" {
		t.Fatalf("not answering: %+v", got)
	}
	if _, err := h.door.App(t.Context(), "nothing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an app that does not exist: %v", err)
	}
}

func TestAComputerWhereNothingWasRecordedReadsAsEmpty(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.engine("records", "Records")
	h.door.dbPath += ".missing"
	if got := h.appState("notes"); got.State != StateNotInstalled {
		t.Errorf("app = %+v", got)
	}
	if got := h.engineState("records"); got.State != StateUnknown {
		t.Errorf("engine = %+v", got)
	}
	if _, err := os.Stat(h.door.dbPath); !os.IsNotExist(err) {
		t.Errorf("reading made a record: %v", err)
	}
}

// watch records whole days of use, the newest one today.
func (h *home) watch(app string, days int, sample scenarioruntime.AppUseSample) {
	h.t.Helper()
	sample.Scenario, sample.Seconds = app, 7200
	for day := range days {
		if err := h.store.AddAppUse(h.t.Context(), h.clock.Now().AddDate(0, 0, -day), []scenarioruntime.AppUseSample{sample}); err != nil {
			h.t.Fatal(err)
		}
	}
}

func TestSleepIsSuggestedAfterAWeekInWhichAnAppDidNothingAlone(t *testing.T) {
	type sample = scenarioruntime.AppUseSample
	for _, test := range []struct {
		name, mode string
		days       int
		sample     sample
		alone      bool
		want       Mode
	}{
		{name: "used now and then", mode: "always_on", days: 7, sample: sample{Open: true}, want: operatorstate.ModeWhenNeeded},
		{name: "never opened", mode: "always_on", days: 7, want: operatorstate.ModeWhenNeeded},
		{name: "a day too few", mode: "always_on", days: 6},
		{name: "worked by itself once", mode: "always_on", days: 7, alone: true},
		{name: "nobody could tell", mode: "always_on", days: 7, sample: sample{Unseen: true}},
		{name: "already sleeps", mode: "when_needed", days: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newHome(t)
			h.app("notes", nil)
			h.settings(fields{"apps": fields{"notes": fields{"mode": test.mode}}})
			h.watch("notes", test.days, test.sample)
			if test.alone {
				if err := h.store.AddAppUse(t.Context(), h.clock.Now(), []sample{{Scenario: "notes", Seconds: 5, Busy: true}}); err != nil {
					t.Fatal(err)
				}
			}
			use := h.appState("notes").Use
			if use.Suggested != test.want || (use.SuggestedReason != "") != (test.want != "") {
				t.Fatalf("use = %+v, want suggestion %q", use, test.want)
			}
		})
	}
}

func TestLastOpenedLooksFurtherBackThanAWeek(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	opened := h.clock.Now().AddDate(0, 0, -20)
	if err := h.store.AddAppUse(t.Context(), opened, []scenarioruntime.AppUseSample{{Scenario: "notes", Seconds: 60, Open: true}}); err != nil {
		t.Fatal(err)
	}
	if use := h.appState("notes").Use; !use.LastOpenedAt.Equal(opened) || use.OpenMinutes != 0 || use.DaysWatched != 0 {
		t.Fatalf("use = %+v", use)
	}
}

func (h *home) setMode(app string, mode Mode) error {
	h.t.Helper()
	return h.door.SetMode(h.t.Context(), app, mode)
}

func TestAModeIsStoredAndThenMadeSo(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)

	if err := h.setMode("notes", operatorstate.ModeAlwaysOn); err != nil {
		t.Fatal(err)
	}
	h.askedFor("scenario start notes")
	if err := h.setMode("notes", operatorstate.ModeWhenNeeded); err != nil {
		t.Fatal(err)
	}
	h.askedFor()
	if instance, active := h.running("notes"); !active || instance.SupervisionPolicy != scenarioruntime.SupervisionPolicyDemand {
		t.Fatalf("it should run on and be allowed to sleep: %v %+v", active, instance)
	}
	if claimed, err := h.store.ClaimDemandStopCandidates(t.Context(), h.clock.Now().Add(scenarioruntime.DemandIdleGrace-time.Second), "quiet"); err != nil || len(claimed) != 0 {
		t.Fatalf("it sleeps before its quiet spell is over: %+v, %v", claimed, err)
	}
	if err := h.setMode("notes", operatorstate.ModePutAway); err != nil {
		t.Fatal(err)
	}
	h.askedFor("scenario stop notes")
	if h.modeOf("notes") != operatorstate.ModePutAway {
		t.Fatalf("stored mode = %q", h.modeOf("notes"))
	}
	if err := h.setMode("notes", operatorstate.ModePutAway); err != nil {
		t.Fatal(err)
	}
	h.askedFor() // it is off already
}

func TestAModeStaysWhatThePersonChoseWhenTheAppDoesNotStart(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.fail["scenario start notes"] = errRefused
	err := h.setMode("notes", operatorstate.ModeAlwaysOn)
	if !errors.Is(err, errRefused) || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("SetMode = %v", err)
	}
	if h.modeOf("notes") != operatorstate.ModeAlwaysOn {
		t.Fatalf("stored mode = %q", h.modeOf("notes"))
	}
}

func TestAnAppVrooliCannotRunWithoutKeepsItsMode(t *testing.T) {
	h := newHome(t)
	h.app("house", fields{"system_required": true})
	for _, mode := range []Mode{operatorstate.ModePutAway, operatorstate.ModeWhenNeeded} {
		if err := h.setMode("house", mode); !errors.Is(err, ErrLocked) {
			t.Errorf("SetMode(%s) = %v, want ErrLocked", mode, err)
		}
	}
	h.askedFor()
	if h.modeOf("house") != "" {
		t.Fatalf("a mode was stored: %q", h.modeOf("house"))
	}
	if err := h.setMode("house", "sometimes"); err == nil {
		t.Fatal("an unknown mode was accepted")
	}
}

func TestMovingOverKeepsWhatRunsRunningAndCanBeUndone(t *testing.T) {
	h := newHome(t)
	h.app("house", fields{"system_required": true})
	h.app("notes", nil, "@helper")
	for _, id := range []string{"helper", "open", "restarted", "off", "once", "never"} {
		h.app(id, nil)
	}
	h.settings(fields{
		"version": "1.3.0", "core": fields{"seed": []string{"house", "notes"}},
		"scenarios": fields{"off": fields{"enabled": false}, "restarted": fields{"enabled": true, "auto_restart": true}},
	})
	before, err := os.ReadFile(h.state)
	if err != nil {
		t.Fatal(err)
	}
	once := h.start("once", "")
	if _, err := h.store.StopLease(t.Context(), once.InstanceID, once.Generation, "done"); err != nil {
		t.Fatal(err)
	}
	open := h.start("open", scenarioruntime.SupervisionPolicyManaged)

	want := map[string]Mode{
		"notes": operatorstate.ModeAlwaysOn, "helper": operatorstate.ModeAlwaysOn, "open": operatorstate.ModeWhenNeeded,
		"restarted": operatorstate.ModeAlwaysOn, "off": operatorstate.ModePutAway, "once": operatorstate.ModeWhenNeeded,
	}
	check := func(move Move) {
		t.Helper()
		if len(move.Changes) != len(want) {
			t.Fatalf("changes = %+v, want %v", move.Changes, want)
		}
		for _, change := range move.Changes {
			if change.Mode != want[change.App] || change.Why == "" {
				t.Errorf("%+v, want mode %q", change, want[change.App])
			}
		}
	}
	plan, err := h.door.PlanMove(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	check(plan)
	if now, _ := os.ReadFile(h.state); string(now) != string(before) || plan.MovedAt != "" {
		t.Fatal("looking at the plan changed something")
	}

	if err := h.door.RememberPlan(plan); err != nil {
		t.Fatal(err)
	}
	late := h.start("never", "")
	_, err = h.door.MoveOver(t.Context(), plan.Plan, "")
	if !errors.Is(err, ErrOtherPlan) || !strings.Contains(err.Error(), "never was no mode and is now when_needed") || strings.Contains(err.Error(), "helper") {
		t.Fatalf("a move by a list that changed = %v", err)
	}
	if _, err := h.door.MoveOver(t.Context(), "made-up", ""); !errors.Is(err, ErrOtherPlan) {
		t.Fatalf("a move by a list nobody saw = %v", err)
	}
	if now, _ := os.ReadFile(h.state); string(now) != string(before) {
		t.Fatal("a refused move changed the settings")
	}
	if _, err := h.store.StopLease(t.Context(), late.InstanceID, late.Generation, "done"); err != nil {
		t.Fatal(err)
	}
	want["never"] = operatorstate.ModeWhenNeeded // it has run now
	if plan, err = h.door.PlanMove(t.Context()); err != nil {
		t.Fatal(err)
	}

	done, err := h.door.MoveOver(t.Context(), plan.Plan, "")
	if err != nil || done.MovedAt == "" {
		t.Fatalf("MoveOver = %+v, %v", done, err)
	}
	check(done)
	h.askedFor() // nothing starts or stops
	if instance, active := h.running("open"); !active || instance.InstanceID != open.InstanceID || instance.SupervisionPolicy != scenarioruntime.SupervisionPolicyDemand {
		t.Fatalf("the same open app should keep running and be able to sleep: %+v", instance)
	}
	if _, err := h.door.MoveOver(t.Context(), plan.Plan, ""); !errors.Is(err, operatorstate.ErrModesMoved) {
		t.Fatalf("a second move = %v", err)
	}

	undone, err := h.door.UndoMove(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if h.modeOf("once") != "" || h.modeOf("off") != operatorstate.ModePutAway || len(undone.Lost) != 0 {
		t.Fatalf("after the undo once = %q, off = %q, lost %+v", h.modeOf("once"), h.modeOf("off"), undone.Lost)
	}
	h.askedFor()
}

func TestWhatRunsIsNeverGuessedFromARecordThatCannotBeRead(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.settings(fields{"version": "1.3.0", "core": fields{"seed": []string{"notes"}}})
	h.start("notes", "")
	testenv.StampSQLiteUserVersion(t, h.door.dbPath, scenarioruntime.SchemaVersion-2)
	before, err := os.ReadFile(h.state)
	if err != nil {
		t.Fatal(err)
	}
	for name, ask := range map[string]func() error{
		"the plan":    func() error { _, err := h.door.PlanMove(t.Context()); return err },
		"the move":    func() error { _, err := h.door.MoveOver(t.Context(), "any", ""); return err },
		"the apps":    func() error { _, err := h.door.Apps(t.Context()); return err },
		"the engines": func() error { _, err := h.door.Engines(t.Context()); return err },
		"a mode":      func() error { return h.setMode("notes", operatorstate.ModePutAway) },
		"the jobs":    func() error { _, err := h.door.Jobs(t.Context()); return err },
		"the history": func() error { _, err := h.door.JobHistory(t.Context(), "", 5); return err },
	} {
		if err := ask(); !errors.Is(err, scenarioruntime.ErrRegistryOutdated) {
			t.Errorf("%s with an older record = %v, want a refusal", name, err)
		}
	}
	if now, _ := os.ReadFile(h.state); string(now) != string(before) {
		t.Error("a refusal changed the settings")
	}
	h.askedFor()
}

func TestAnAppThatSomebodyUsesGoesOnWithoutAMode(t *testing.T) {
	for _, held := range []bool{true, false} {
		h := newHome(t)
		h.app("notes", nil)
		h.app("reader", nil, "@notes")
		h.settings(fields{"apps": fields{"notes": fields{"mode": "always_on"}, "reader": fields{"mode": "always_on"}}})
		h.start("notes", scenarioruntime.SupervisionPolicyManaged)
		h.start("reader", scenarioruntime.SupervisionPolicyManaged)
		if held {
			consumer := scenarioruntime.DependencyConsumerID("reader", "")
			if _, err := h.store.AcquireDemandLease(t.Context(), scenarioruntime.DemandLease{
				LeaseID: scenarioruntime.DependencyLeaseID(consumer, "notes", ""), Scenario: "notes", ConsumerID: consumer, Kind: scenarioruntime.DemandLeaseDependency, RequestID: "test",
			}, time.Hour); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.door.ClearMode(t.Context(), "notes"); err != nil {
			t.Fatal(err)
		}
		h.askedFor()
		instance, active := h.running("notes")
		if !active || h.modeOf("notes") != "" {
			t.Fatalf("held %v: runs %v, mode %q", held, active, h.modeOf("notes"))
		}
		if maySleep := instance.SupervisionPolicy == scenarioruntime.SupervisionPolicyDemand; maySleep != held {
			t.Errorf("held %v: it may sleep = %v", held, maySleep)
		}
	}
}

func TestAModeCanBeTakenAwayAsIfNeverChosen(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.app("house", fields{"system_required": true})
	if err := h.setMode("notes", operatorstate.ModeAlwaysOn); err != nil {
		t.Fatal(err)
	}
	h.askedFor("scenario start notes")
	for range 2 { // the second time there is nothing to take away
		if err := h.door.ClearMode(t.Context(), "notes"); err != nil {
			t.Fatal(err)
		}
	}
	h.askedFor("scenario stop notes")
	if h.modeOf("notes") != "" {
		t.Fatalf("mode = %q", h.modeOf("notes"))
	}
	h.settings(fields{"apps": fields{"gone": fields{"mode": "always_on"}}})
	if err := h.door.ClearMode(t.Context(), "gone"); err != nil || h.modeOf("gone") != "" {
		t.Errorf("an app whose files are gone keeps its mode: %v", err)
	}
	if err := h.door.ClearMode(t.Context(), "house"); !errors.Is(err, ErrLocked) {
		t.Errorf("a locked app = %v", err)
	}
	if err := h.door.ClearMode(t.Context(), "nothing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such app = %v", err)
	}
}
