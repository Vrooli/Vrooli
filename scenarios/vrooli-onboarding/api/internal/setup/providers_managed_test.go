package setup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/managedhost"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

const managedFixtureBinding = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type managedFakeHost struct {
	apps   map[string]managedhost.App
	owners map[string]managedhost.DataOwner
	modes  []string
}

func (h *managedFakeHost) Apps(context.Context) ([]managedhost.App, error) {
	out := make([]managedhost.App, 0, len(h.apps))
	for _, app := range h.apps {
		out = append(out, app)
	}
	return out, nil
}

func (h *managedFakeHost) SetMode(_ context.Context, app string, mode operatorstate.Mode) error {
	if item, ok := h.apps[app]; ok {
		item.Mode = mode
		h.apps[app] = item
	}
	h.modes = append(h.modes, app+"="+string(mode))
	return nil
}

func (h *managedFakeHost) Data(_ context.Context, app string) (managedhost.DataOwner, error) {
	return h.owners[app], nil
}

type managedFakeSupervisor struct {
	plan     managedhost.SupervisorPlan
	health   managedhost.SupervisorHealth
	installs int
	unmounts int
}

func (s *managedFakeSupervisor) Describe(context.Context) (managedhost.SupervisorPlan, error) {
	return s.plan, nil
}

func (s *managedFakeSupervisor) Install(context.Context, managedhost.SupervisorPlan) (managedhost.SupervisorHealth, error) {
	s.installs++
	s.health = managedhost.SupervisorHealth{State: "running"}
	return s.health, nil
}

func (s *managedFakeSupervisor) Uninstall(context.Context, managedhost.SupervisorPlan) (managedhost.SupervisorHealth, error) {
	s.unmounts++
	s.health = managedhost.SupervisorHealth{State: "stopped"}
	return s.health, nil
}

func (s *managedFakeSupervisor) Status(context.Context) (managedhost.SupervisorHealth, error) {
	return s.health, nil
}

func supportedManagedFixture(t *testing.T) (*StaysOn, *managedFakeHost, *managedFakeSupervisor) {
	t.Helper()
	host := &managedFakeHost{
		apps: map[string]managedhost.App{
			"alpha": {ID: "alpha", Mode: operatorstate.ModeAlwaysOn},
		},
		owners: map[string]managedhost.DataOwner{
			"alpha": {Kind: managedhost.OwnerLocalAppFolder, Binding: managedFixtureBinding, DataBytes: 2048},
		},
	}
	supervisor := &managedFakeSupervisor{
		plan: managedhost.SupervisorPlan{
			UnitName: "vrooli-runtime-supervisor", UnitPath: "/fixture/systemd/user/vrooli-runtime-supervisor.service",
			Scope: "user", OwnerKind: managedhost.OwnerKindUserService, Executable: "/fixture/bin/vrooli", ExecutableSHA256: managedFixtureBinding,
			ExecutableBytes: 4096, LogPath: "/fixture/logs/runtime-supervisor.log",
			StartsAtLogin: true, Restart: "always", ElevationRequired: false,
		},
		health: managedhost.SupervisorHealth{State: "stopped"},
	}
	service := managedhost.New(managedhost.Config{
		Target: managedhost.Target{OS: "linux", Arch: "amd64"}, Principal: "unix:1000",
		StateDir: t.TempDir() + "/managed-host", Support: &managedhost.Support{Supported: true},
		Host: host, Supervisor: supervisor, BootID: func() string { return "boot-1" },
	})
	return &StaysOn{Managed: service}, host, supervisor
}

func TestStaysOnUnsupportedKeepsPlainOnDemandAndReturnsTypedEvidence(t *testing.T) {
	unsupported := managedhost.PlatformSupport(managedhost.Target{OS: "windows", Arch: "amd64"}, true)
	service := managedhost.New(managedhost.Config{
		Target: managedhost.Target{OS: "windows", Arch: "amd64"}, Principal: "unix:1000",
		Support: &managedhost.Support{Supported: false, Unsupported: unsupported},
	})
	rule := StaysOn{OnDemand: true, Managed: service}
	state, err := rule.Read(t.Context())
	if err != nil || state.Value != "on_demand" || len(state.Answers) != 0 {
		t.Fatalf("unsupported read = %+v, %v", state, err)
	}
	_, before, applyValue, blocked, err := rule.PlanChange(t.Context(), "running")
	if err != nil || before != "" || applyValue != "" || !strings.Contains(blocked, "look-only profile") {
		t.Fatalf("unsupported plan change = before %q value %q blocked %q err %v", before, applyValue, blocked, err)
	}
	if err := rule.Set(t.Context(), "running@"+strings.Repeat("a", 64)); !errors.As(err, new(*managedhost.Unsupported)) {
		t.Fatalf("unsupported set err = %v, want typed unsupported", err)
	}
}

func TestRulesUsesStaysOnReviewedSentence(t *testing.T) {
	rules := Rules{"stays-on": StaysOn{Managed: managedhost.New(managedhost.Config{
		Target: managedhost.Target{OS: "windows", Arch: "amd64"}, Principal: "unix:1000",
		Support: &managedhost.Support{Supported: false, Unsupported: managedhost.PlatformSupport(managedhost.Target{OS: "windows", Arch: "amd64"}, true)},
	})}}
	change, err := rules.Plan(t.Context(), "stays-on", "running")
	if err != nil || change.Blocked == "" || change.Sentence != "" {
		t.Fatalf("rules plan = %+v, %v", change, err)
	}
}

func TestStaysOnManagedPathBindsDigestAndRefusesDriftWithSameSentence(t *testing.T) {
	rule, host, supervisor := supportedManagedFixture(t)
	state, err := rule.Read(t.Context())
	if err != nil || state.Value != "on_demand" || len(state.Answers) != 2 {
		t.Fatalf("default read = %+v, %v", state, err)
	}
	sentence, before, token, blocked, err := rule.PlanChange(t.Context(), "running")
	if err != nil || blocked != "" || before != "on_demand" || !strings.Contains(sentence, "alpha") ||
		!strings.Contains(token, "@") || len(token) != len("running@")+64 {
		t.Fatalf("plan change = sentence %q before %q token %q blocked %q err %v", sentence, before, token, blocked, err)
	}
	planned, err := (Rules{"stays-on": *rule}).Plan(t.Context(), "stays-on", "running")
	if err != nil || planned.ApplyValue != token || planned.Sentence != sentence || planned.Before != before {
		t.Fatalf("rules plan = %+v, %v", planned, err)
	}
	if err := rule.Set(t.Context(), "running"); err == nil || !strings.Contains(err.Error(), "review identity") {
		t.Fatalf("plain value was self-approved: %v", err)
	}
	// Changing the supervisor executable identity keeps the displayed
	// sentence (same apps/bytes) but must still refuse the original digest.
	originalDigest := strings.TrimPrefix(token, "running@")
	supervisor.plan.ExecutableSHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := rule.Set(t.Context(), token); !errors.Is(err, managedhost.ErrStaleReview) {
		t.Fatalf("file change err = %v, want stale review", err)
	}
	if supervisor.installs != 0 || len(host.modes) != 0 {
		t.Fatalf("stale confirm had effects: install=%d modes=%v", supervisor.installs, host.modes)
	}
	// Re-reviewing exposes the changed runtime identity in the sentence and
	// binds a new token; the old token still refuses.
	freshSentence, _, freshToken, blocked, err := rule.PlanChange(t.Context(), "running")
	if err != nil || blocked != "" || freshToken == token || originalDigest == "" || freshSentence == sentence ||
		!strings.Contains(freshSentence, "bbbbbbbbbbbb") {
		t.Fatalf("fresh plan = %q old %q token %q blocked %q err %v", freshSentence, sentence, freshToken, blocked, err)
	}
	if err := rule.Set(t.Context(), token); !errors.Is(err, managedhost.ErrStaleReview) {
		t.Fatalf("old token accepted after change: %v", err)
	}
	token = freshToken
	if err := rule.Set(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	active, err := rule.Read(t.Context())
	if err != nil || active.Value != "running" || len(active.Answers) != 2 || supervisor.installs != 1 || len(host.modes) != 1 {
		t.Fatalf("active read = %+v, installs=%d modes=%v err=%v", active, supervisor.installs, host.modes, err)
	}
	revertSentence, before, revertToken, blocked, err := rule.PlanChange(t.Context(), "on_demand")
	if err != nil || blocked != "" || before != "running" || !strings.Contains(revertSentence, "saved data") {
		t.Fatalf("revert plan = %q %q %q %q %v", revertSentence, before, revertToken, blocked, err)
	}
	if err := rule.Set(t.Context(), revertToken); err != nil {
		t.Fatal(err)
	}
	if supervisor.unmounts != 1 || host.apps["alpha"].Mode != operatorstate.ModeWhenNeeded || host.owners["alpha"].Binding != managedFixtureBinding {
		t.Fatalf("revert effects installs/unmounts=%d/%d mode=%s owner=%+v", supervisor.installs, supervisor.unmounts, host.apps["alpha"].Mode, host.owners["alpha"])
	}
	final, err := rule.Read(t.Context())
	if err != nil || final.Value != "on_demand" {
		t.Fatalf("final read = %+v, %v", final, err)
	}
}

func TestStaysOnWindowsFullHostReviewsExplicitBootTask(t *testing.T) {
	rule, _, supervisor := supportedManagedFixture(t)
	service := rule.Managed
	service = managedhost.New(managedhost.Config{
		Target: managedhost.Target{OS: "windows", Arch: "amd64"}, Principal: "windows:S-1-5-21-1000",
		StateDir: t.TempDir() + "/managed-host", Support: &managedhost.Support{Supported: true},
		Host: &managedFakeHost{
			apps: map[string]managedhost.App{"alpha": {ID: "alpha", Mode: operatorstate.ModeAlwaysOn}},
			owners: map[string]managedhost.DataOwner{
				"alpha": {Kind: managedhost.OwnerLocalAppFolder, Binding: managedFixtureBinding, DataBytes: 2048},
			},
		},
		Supervisor: &managedFakeSupervisor{
			plan: managedhost.SupervisorPlan{
				UnitName: "VrooliRuntimeSupervisor", UnitPath: "VrooliRuntimeSupervisor", Scope: "machine",
				OwnerKind: managedhost.OwnerKindWindowsOperatorBootTask, Executable: `C:\Users\alice\.vrooli\bin\vrooli.exe`,
				ExecutableSHA256: managedFixtureBinding, ExecutableBytes: 4096, StartsAtLogin: true,
				Restart: "always", MemoryReserve: "128M", ElevationRequired: true,
			},
			health: managedhost.SupervisorHealth{State: "stopped"},
		},
		BootID: func() string { return "boot-1" },
	})
	rule = &StaysOn{Managed: service}
	sentence, before, token, blocked, err := rule.PlanChange(t.Context(), "running")
	if err != nil || blocked != "" || before != "on_demand" || !strings.Contains(sentence, "administrator approval") || !strings.Contains(token, "@") {
		t.Fatalf("Windows full plan = sentence %q before %q token %q blocked %q err %v", sentence, before, token, blocked, err)
	}
	_ = supervisor
}
