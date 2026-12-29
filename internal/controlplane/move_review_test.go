package controlplane

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestReviewRunningAppsAndKeepOnlySelectedListeners(t *testing.T) {
	h := newHome(t)
	ctx := t.Context()
	for _, app := range []string{"mail", "desk", "never", "off", "watch"} {
		h.app(app, nil)
	}
	h.settings(fields{"version": "1.3.0", "core": fields{"seed": []string{"watch"}}, "scenarios": fields{"off": fields{"enabled": false}}})
	mail := h.start("mail", scenarioruntime.SupervisionPolicyDemand)
	desk := h.start("desk", scenarioruntime.SupervisionPolicyManaged)
	h.start("watch", "")
	base, err := h.door.PlanMove(ctx)
	if err != nil || !slices.Equal(base.Review, []string{"desk", "mail"}) || !slices.Equal(base.Unset, []string{"never"}) {
		t.Fatalf("review = %+v, %v", base, err)
	}
	for _, choice := range []string{"missing", "mail,,desk", "off", "watch", "never"} {
		if _, err := base.Keeping(choice); err == nil {
			t.Errorf("accepted %q", choice)
		}
	}
	all, err := base.Keeping("all")
	if err != nil || !slices.Equal(all.KeepOn, base.Review) {
		t.Fatalf("keep all: %+v, %v", all, err)
	}
	chosen, err := base.Keeping("mail")
	if err != nil || chosen.Plan == base.Plan || chosen.Plan == all.Plan || len(base.KeepOn) > 0 {
		t.Fatalf("choices: %+v, %v", chosen, err)
	}
	if _, err := h.door.MoveOver(ctx, chosen.Plan, "desk"); !errors.Is(err, ErrOtherPlan) {
		t.Fatalf("substituted choice: %v", err)
	}
	done, err := h.door.MoveOver(ctx, chosen.Plan, "mail")
	if err != nil || done.Plan != chosen.Plan || h.modeOf("mail") != operatorstate.ModeAlwaysOn || h.modeOf("desk") != operatorstate.ModeWhenNeeded || h.modeOf("off") != operatorstate.ModePutAway {
		t.Fatalf("recorded plan: %+v, %v", done, err)
	}
	for _, want := range []struct {
		old    scenarioruntime.Instance
		policy string
	}{{mail, scenarioruntime.SupervisionPolicyManaged}, {desk, scenarioruntime.SupervisionPolicyDemand}} {
		got, ok := h.running(want.old.Scenario)
		if !ok || got.InstanceID != want.old.InstanceID || got.SupervisionPolicy != want.policy {
			t.Errorf("continuity: %+v did not match %+v", got, want)
		}
	}
	h.askedFor()
}

func TestPreviewReadsPriorRegistryWithoutMigratingOrMutating(t *testing.T) {
	h := newHome(t)
	h.app("open", nil)
	h.settings(fields{"version": "1.3.0", "core": fields{}})
	h.start("open", scenarioruntime.SupervisionPolicyManaged)
	testenv.StampSQLiteUserVersion(t, h.door.dbPath, scenarioruntime.SchemaVersion-1)
	for range 2 {
		preview, err := h.door.PlanMove(t.Context())
		if err != nil || preview.Registry != scenarioruntime.SchemaVersion-1 || !slices.Equal(preview.Review, []string{"open"}) {
			t.Fatalf("preview = %+v, %v", preview, err)
		}
		if _, err := h.door.openReader(t.Context()); !errors.Is(err, scenarioruntime.ErrRegistryOutdated) {
			t.Fatalf("preview changed ordinary reader: %v", err)
		}
	}
	h.askedFor()
}

func TestPlanRejectsActivityThatChangedAfterReview(t *testing.T) {
	h := newHome(t)
	h.app("mail", nil)
	h.settings(fields{"version": "1.3.0", "core": fields{}})
	current := h.start("mail", "")
	plan, err := h.door.PlanMove(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.door.RememberPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.StopLease(t.Context(), current.InstanceID, current.Generation, "finished"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.door.MoveOver(t.Context(), plan.Plan, ""); !errors.Is(err, ErrOtherPlan) {
		t.Fatalf("accepted a different review list: %v", err)
	}
	if needed, err := h.door.settings().NeedsMove(t.Context()); err != nil || !needed {
		t.Fatal("settings changed")
	}
}

func TestUnreadableAppBlocksMigration(t *testing.T) {
	h := newHome(t)
	h.app("missing", nil)
	h.settings(fields{"version": "1.3.0", "core": fields{"seed": []string{"missing"}}})
	if err := os.WriteFile(h.door.root+"/scenarios/missing/.vrooli/service.json", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.door.PlanMove(t.Context()); err == nil {
		t.Fatal("accepted incomplete catalog")
	}
}

func TestNewSettingsAreNeverProposedForAnOlderMove(t *testing.T) {
	h := newHome(t)
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": "put_away"}}})
	h.start("notes", "")
	p, err := h.door.PlanMove(t.Context())
	if err != nil || !p.Current || len(p.Changes) != 0 || p.Plan != "" {
		t.Fatalf("unexpected proposal: %+v, %v", p, err)
	}
	if _, err := h.door.MoveOver(t.Context(), p.Plan, ""); err == nil || h.modeOf("notes") != operatorstate.ModePutAway {
		t.Fatal("current mode was overwritten")
	}
}

func TestUndoMoveRestoresSupervisionOnlyForTheSameRunningInstances(t *testing.T) {
	h := newHome(t)
	ctx := t.Context()
	for _, name := range []string{"open", "keep", "replaced", "already-asleep"} {
		h.app(name, nil)
	}
	h.settings(fields{"version": "1.3.0", "core": fields{}})
	const demand = scenarioruntime.SupervisionPolicyDemand
	const managed = scenarioruntime.SupervisionPolicyManaged
	open := h.start("open", managed)
	keep := h.start("keep", demand)
	replaced := h.start("replaced", managed)
	already := h.start("already-asleep", demand)
	plan, err := h.door.PlanMove(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = plan.Keeping("keep")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.door.MoveOver(ctx, plan.Plan, "keep"); err != nil {
		t.Fatal(err)
	}
	check := func(was scenarioruntime.Instance, policy string) {
		t.Helper()
		got, ok := h.running(was.Scenario)
		if !ok || got.InstanceID != was.InstanceID || got.Generation != was.Generation || got.SupervisionPolicy != policy {
			t.Errorf("%s policy %s, want same running instance with %s", was.Scenario, got.SupervisionPolicy, policy)
		}
	}
	check(open, demand)
	check(keep, managed)
	check(replaced, demand)
	check(already, demand)
	if _, err := h.store.StopLease(ctx, replaced.InstanceID, replaced.Generation, "done"); err != nil {
		t.Fatal(err)
	}
	newer := h.start("replaced", demand)
	if _, err := h.door.UndoMove(ctx); err != nil {
		t.Fatal(err)
	}
	check(open, managed)
	check(keep, demand)
	check(already, demand)
	check(newer, demand)
	h.askedFor()
}
