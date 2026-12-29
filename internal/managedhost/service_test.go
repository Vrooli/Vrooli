package managedhost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

type fakeHost struct {
	apps       map[string]App
	owners     map[string]DataOwner
	dataErr    map[string]error
	setCalls   []string
	updateData bool
}

func (h *fakeHost) Apps(context.Context) ([]App, error) {
	out := make([]App, 0, len(h.apps))
	for _, app := range h.apps {
		out = append(out, app)
	}
	slices.SortFunc(out, func(a, b App) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (h *fakeHost) SetMode(_ context.Context, app string, mode operatorstate.Mode) error {
	if item, ok := h.apps[app]; ok {
		item.Mode = mode
		h.apps[app] = item
	}
	h.setCalls = append(h.setCalls, app+"="+string(mode))
	return nil
}

func (h *fakeHost) Data(_ context.Context, app string) (DataOwner, error) {
	if err := h.dataErr[app]; err != nil {
		return DataOwner{}, err
	}
	owner, ok := h.owners[app]
	if !ok {
		return DataOwner{}, errors.New("no data owner fixture")
	}
	if h.updateData {
		owner.DataBytes += 10
	}
	return owner, nil
}

type fakeSupervisor struct {
	plan          SupervisorPlan
	health        SupervisorHealth
	describeCalls int
	describeErr   error
	installCalls  int
	uninstall     int
	statusCalls   int
	failInstall   int
	failUninstall error
	installErr    error
}

func (s *fakeSupervisor) Describe(context.Context) (SupervisorPlan, error) {
	s.describeCalls++
	return s.plan, s.describeErr
}

func (s *fakeSupervisor) Install(context.Context, SupervisorPlan) (SupervisorHealth, error) {
	s.installCalls++
	if s.failInstall > 0 {
		s.failInstall--
		return SupervisorHealth{}, errors.New("fixture install failure")
	}
	if s.installErr != nil {
		return SupervisorHealth{}, s.installErr
	}
	s.health = SupervisorHealth{State: "running", Detail: "fixture running"}
	return s.health, nil
}

func (s *fakeSupervisor) Uninstall(context.Context, SupervisorPlan) (SupervisorHealth, error) {
	s.uninstall++
	if s.failUninstall != nil {
		return SupervisorHealth{}, s.failUninstall
	}
	s.health = SupervisorHealth{State: "stopped", Detail: "fixture removed"}
	return s.health, nil
}

func (s *fakeSupervisor) Status(context.Context) (SupervisorHealth, error) {
	s.statusCalls++
	return s.health, nil
}

const (
	bindingA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	bindingB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func fixture(t *testing.T) (*Service, *fakeHost, *fakeSupervisor, *string) {
	t.Helper()
	host := &fakeHost{
		apps: map[string]App{
			"alpha":  {ID: "alpha", Mode: operatorstate.ModeAlwaysOn},
			"beta":   {ID: "beta", Mode: operatorstate.ModeWhenNeeded},
			"locked": {ID: "locked", Mode: operatorstate.ModeAlwaysOn, Locked: true},
		},
		owners: map[string]DataOwner{
			"alpha": {Kind: OwnerLocalAppFolder, Binding: bindingA, DataBytes: 1234},
			"beta":  {Kind: OwnerLocalAppFolder, Binding: bindingB, DataBytes: 99},
		},
	}
	supervisor := &fakeSupervisor{
		plan: SupervisorPlan{
			UnitName: "vrooli-runtime-supervisor", UnitPath: "/tmp/fixture/systemd/user/vrooli-runtime-supervisor.service",
			Scope: "user", OwnerKind: OwnerKindUserService, Executable: "/tmp/fixture/bin/vrooli", ExecutableSHA256: bindingA,
			ExecutableBytes: 4096, LogPath: "/tmp/fixture/logs/runtime-supervisor.log",
			StartsAtLogin: true, Restart: "always", ElevationRequired: false,
		},
		health: SupervisorHealth{State: "running"},
	}
	boot := "boot-1"
	service := New(Config{
		Target: Target{OS: "linux", Arch: "amd64"}, Principal: "unix:1000",
		StateDir: filepath.Join(t.TempDir(), "managed-host"), Support: &Support{Supported: true},
		Host: host, Supervisor: supervisor, BootID: func() string { return boot },
	})
	return service, host, supervisor, &boot
}

func TestReviewPlansMeasuredCostsControlsAndOwnershipWithoutMutation(t *testing.T) {
	service, _, _, _ := fixture(t)
	plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Supported || plan.Action != ActionEnable || len(plan.Apps) != 1 || plan.Apps[0].App != "alpha" || plan.Apps[0].Binding != bindingA {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Costs.BackgroundProcesses != 1 || !plan.Costs.StartsAtLogin || plan.Costs.ElevationRequired ||
		plan.Costs.NetworkAccess || plan.Costs.Pairing || plan.Costs.SelectedApps != 1 ||
		plan.Costs.SavedDataBytes != 1234 || plan.Costs.SupervisorExecutableBytes != 4096 {
		t.Fatalf("costs = %+v", plan.Costs)
	}
	if !validDigest(plan.ReviewSHA256) || !strings.Contains(plan.Sentence(), "alpha") || !strings.Contains(plan.Sentence(), "1.2 KiB") {
		t.Fatalf("review identity/sentence = %q %q", plan.ReviewSHA256, plan.Sentence())
	}
	for _, id := range []string{"revert", "data_owner", "no_elevation", "no_network", "restart"} {
		if !slices.ContainsFunc(plan.Controls, func(c Control) bool { return c.ID == id }) {
			t.Fatalf("missing control %q in %+v", id, plan.Controls)
		}
	}
	if _, err := os.Stat(filepath.Join(service.cfg.StateDir, enrollmentFile)); !os.IsNotExist(err) {
		t.Fatalf("review wrote enrollment: %v", err)
	}
	if _, err := os.Stat(filepath.Join(service.cfg.StateDir, pendingFile)); !os.IsNotExist(err) {
		t.Fatalf("review wrote pending marker: %v", err)
	}
	again, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil || again.ReviewSHA256 != plan.ReviewSHA256 {
		t.Fatalf("review is not deterministic: %q vs %q, %v", again.ReviewSHA256, plan.ReviewSHA256, err)
	}
	service.cfg.Host.(*fakeHost).updateData = true
	grown, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil || grown.ReviewSHA256 != plan.ReviewSHA256 || grown.Costs.SavedDataBytes != 1244 {
		t.Fatalf("live data bytes changed review digest or cost: %+v, %v", grown.Costs, err)
	}
	service.cfg.Host.(*fakeHost).owners["alpha"] = DataOwner{Kind: OwnerLocalAppFolder, Binding: bindingB, DataBytes: 1234}
	changed, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil || changed.ReviewSHA256 == plan.ReviewSHA256 {
		t.Fatalf("owner binding change did not change review digest: %+v, %v", changed, err)
	}
}

func TestConfirmRefusesStaleReviewAndResumesInterruptedPlan(t *testing.T) {
	service, host, supervisor, _ := fixture(t)
	plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil {
		t.Fatal(err)
	}
	host.owners["alpha"] = DataOwner{Kind: OwnerLocalAppFolder, Binding: bindingB, DataBytes: 1234}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("stale confirm err = %v, want ErrStaleReview", err)
	}
	if supervisor.installCalls != 0 || len(host.setCalls) != 0 {
		t.Fatalf("stale confirm had effects: install=%d set=%v", supervisor.installCalls, host.setCalls)
	}
	// Restore the reviewed ownership and make the first install fail.
	host.owners["alpha"] = DataOwner{Kind: OwnerLocalAppFolder, Binding: bindingA, DataBytes: 1234}
	supervisor.failInstall = 1
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); err == nil {
		t.Fatal("failed install was reported as success")
	}
	if _, err := os.Stat(filepath.Join(service.cfg.StateDir, pendingFile)); err != nil {
		t.Fatalf("pending marker missing after interruption: %v", err)
	}
	if _, err := os.Stat(filepath.Join(service.cfg.StateDir, enrollmentFile)); !os.IsNotExist(err) {
		t.Fatalf("enrollment written before effects: %v", err)
	}
	status, err := service.Status(t.Context())
	if err != nil || status.State != StatePending || !status.Pending {
		t.Fatalf("status after interruption = %+v, %v", status, err)
	}
	outcome, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256})
	if err != nil || outcome.Enrollment == nil || outcome.Enrollment.State != StateRunning || outcome.Enrollment.Revision != 1 {
		t.Fatalf("resume outcome = %+v, %v", outcome, err)
	}
	if len(host.setCalls) != 1 || host.setCalls[0] != "alpha=always_on" {
		t.Fatalf("app mode effects = %v", host.setCalls)
	}
	if _, err := os.Stat(filepath.Join(service.cfg.StateDir, pendingFile)); !os.IsNotExist(err) {
		t.Fatalf("pending marker remained: %v", err)
	}
	same, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil || same.Action != ActionNone {
		t.Fatalf("active review = %+v, %v", same, err)
	}
	unchanged, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: same.ReviewSHA256})
	if err != nil || !unchanged.Unchanged {
		t.Fatalf("idempotent confirm = %+v, %v", unchanged, err)
	}
}

func TestRevertToPrivateOperationKeepsAppsAndData(t *testing.T) {
	service, host, supervisor, _ := fixture(t)
	plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); err != nil {
		t.Fatal(err)
	}
	ownerBefore := host.owners["alpha"]
	revert, err := service.Review(t.Context(), Request{Desired: DesiredOnDemand})
	if err != nil || revert.Action != ActionRevert || len(revert.Apps) != 1 || revert.Apps[0].App != "alpha" {
		t.Fatalf("revert plan = %+v, %v", revert, err)
	}
	if !strings.Contains(revert.Sentence(), "saved data") || revert.Costs.BackgroundProcesses != 0 {
		t.Fatalf("revert sentence/costs = %q %+v", revert.Sentence(), revert.Costs)
	}
	outcome, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredOnDemand}, ReviewSHA256: revert.ReviewSHA256})
	if err != nil || outcome.Enrollment == nil || outcome.Enrollment.State != StateReverted {
		t.Fatalf("revert outcome = %+v, %v", outcome, err)
	}
	if supervisor.uninstall != 1 {
		t.Fatalf("uninstall calls = %d", supervisor.uninstall)
	}
	if host.apps["alpha"].Mode != operatorstate.ModeWhenNeeded {
		t.Fatalf("alpha mode = %s, want when_needed", host.apps["alpha"].Mode)
	}
	if host.owners["alpha"] != ownerBefore {
		t.Fatalf("revert touched saved data owner: %+v", host.owners["alpha"])
	}
	plain, err := service.Status(t.Context())
	if err != nil || plain.State != StateOnDemand || plain.Health != HealthOK {
		t.Fatalf("reverted status = %+v, %v", plain, err)
	}
	noop, err := service.Review(t.Context(), Request{Desired: DesiredOnDemand})
	if err != nil || noop.Action != ActionNone {
		t.Fatalf("no-op revert = %+v, %v", noop, err)
	}
}

func TestTypedUnsupportedEvidencePrecedesAnyOwnerEffect(t *testing.T) {
	for _, tc := range []struct {
		name    string
		target  Target
		minimal bool
		code    string
	}{
		{"windows minimal", Target{OS: "windows", Arch: "amd64"}, true, "minimal_desktop_profile_not_supported"},
		{"packaged minimal desktop", Target{OS: "linux", Arch: "amd64"}, true, "minimal_desktop_profile_not_supported"},
		{"unsupported platform", Target{OS: "plan9", Arch: "amd64"}, false, "platform_supervisor_unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unsupported := PlatformSupport(tc.target, tc.minimal)
			if unsupported == nil || unsupported.Code != tc.code || unsupported.Action == "" || len(unsupported.Evidence) == 0 {
				t.Fatalf("support = %+v", unsupported)
			}
			service := New(Config{Target: tc.target, Principal: "unix:1000", StateDir: "", Support: &Support{Supported: false, Unsupported: unsupported}})
			status, err := service.Status(t.Context())
			if err != nil || status.Supported || status.Health != HealthUnsupported || status.Unsupported == nil || status.Unsupported.Code != tc.code {
				t.Fatalf("status = %+v, %v", status, err)
			}
			plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
			var typed *Unsupported
			if !errors.As(err, &typed) || typed.Code != tc.code || plan.Supported || plan.Unsupported == nil {
				t.Fatalf("review = %+v, %v", plan, err)
			}
			if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); !errors.As(err, &typed) {
				t.Fatalf("confirm err = %v, want typed unsupported", err)
			}
			recovery, err := service.Reconcile(t.Context())
			if !errors.As(err, &typed) || recovery.Status.Supported {
				t.Fatalf("reconcile = %+v, %v", recovery, err)
			}
		})
	}
}

func TestStatusDetectsOwnershipDivergenceAndReconcileRecoversAfterReboot(t *testing.T) {
	service, host, supervisor, boot := fixture(t)
	plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); err != nil {
		t.Fatal(err)
	}
	// Simulate a computer restart that lost the app's always-on mode and
	// stopped the per-user runtime.
	*boot = "boot-2"
	alpha := host.apps["alpha"]
	alpha.Mode = operatorstate.ModeWhenNeeded
	host.apps["alpha"] = alpha
	supervisor.health = SupervisorHealth{State: "stopped", Detail: "runtime stopped after boot"}
	status, err := service.Status(t.Context())
	if err != nil || !status.BootChanged || status.State != StateStopped || status.Health != HealthDegraded || status.Remediation == "" {
		t.Fatalf("post-boot status = %+v, %v", status, err)
	}
	recovery, err := service.Reconcile(t.Context())
	if err != nil || !recovery.Recovered || !recovery.Reinstalled || !slices.Equal(recovery.RestoredApps, []string{"alpha"}) {
		t.Fatalf("recovery = %+v, %v", recovery, err)
	}
	if host.apps["alpha"].Mode != operatorstate.ModeAlwaysOn || supervisor.installCalls != 2 {
		t.Fatalf("recovered mode=%s installCalls=%d", host.apps["alpha"].Mode, supervisor.installCalls)
	}
	record, found, err := readEnrollment(service.cfg.StateDir)
	if err != nil || !found || record.BootID != "boot-2" || record.RecoveryCount != 1 || record.Revision != 2 {
		t.Fatalf("recovery record = %+v, found=%v, err=%v", record, found, err)
	}
	healthy, err := service.Status(t.Context())
	if err != nil || healthy.State != StateRunning || healthy.Health != HealthOK || healthy.BootChanged {
		t.Fatalf("healthy status = %+v, %v", healthy, err)
	}
	// Divergence is detected and refused without touching the supervisor.
	host.owners["alpha"] = DataOwner{Kind: OwnerLocalAppFolder, Binding: bindingB, DataBytes: 1234}
	diverged, err := service.Status(t.Context())
	if err != nil || diverged.State != StateDiverged || diverged.Health != HealthDegraded || !strings.Contains(diverged.Detail, "alpha") {
		t.Fatalf("diverged status = %+v, %v", diverged, err)
	}
	before := supervisor.installCalls
	post, err := service.Reconcile(t.Context())
	if err != nil || post.Recovered || post.Status.State != StateDiverged || supervisor.installCalls != before {
		t.Fatalf("reconcile after divergence = %+v, install=%d, %v", post, supervisor.installCalls, err)
	}
}

func TestInterruptedRetryRefusesStaleState(t *testing.T) {
	service, host, supervisor, _ := fixture(t)
	plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil {
		t.Fatal(err)
	}
	supervisor.failInstall = 1
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); err == nil {
		t.Fatal("expected fixture failure")
	}
	// A changed supervisor executable identity refuses resuming the old plan.
	supervisor.plan.ExecutableSHA256 = bindingB
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("resume with changed runtime err = %v, want ErrStaleReview", err)
	}
	supervisor.plan.ExecutableSHA256 = bindingA
	host.owners["alpha"] = DataOwner{Kind: OwnerLocalAppFolder, Binding: bindingB, DataBytes: 1234}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("resume with changed owner err = %v, want ErrStaleReview", err)
	}
	if _, err := service.Review(t.Context(), Request{Desired: DesiredRunning}); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("review with changed owner err = %v, want ErrStaleReview", err)
	}
}

func TestReconcileWithoutEnrollmentDoesNotCreateStateOrCallOwners(t *testing.T) {
	service, _, supervisor, _ := fixture(t)
	service.cfg.StateDir = filepath.Join(t.TempDir(), "absent-managed-host")
	recovery, err := service.Reconcile(t.Context())
	if err != nil || recovery.Recovered || recovery.Status.State != StateOnDemand {
		t.Fatalf("recovery = %+v, %v", recovery, err)
	}
	if _, err := os.Stat(service.cfg.StateDir); !os.IsNotExist(err) {
		t.Fatalf("reconcile created state directory: %v", err)
	}
	if supervisor.installCalls != 0 || supervisor.uninstall != 0 || supervisor.statusCalls != 0 {
		t.Fatalf("reconcile without enrollment touched supervisor: %+v", supervisor)
	}
}

func TestSupportForUsesInstalledFactsAndRealOwnerReadiness(t *testing.T) {
	full := func() InstalledHost {
		return InstalledHost{
			Profile: ProfileFull, SourceRoot: t.TempDir(), CatalogRoot: t.TempDir(), ScenarioManifests: 4,
			CanonicalExecutable: filepath.Join(t.TempDir(), "vrooli"), ReleaseProfile: ProfileFull,
		}
	}
	_, _, supervisor, _ := fixture(t)
	target := Target{OS: "linux", Arch: "amd64"}

	minimal := full()
	minimal.ReleaseProfile = ProfileMinimal
	support := SupportFor(t.Context(), target, minimal, supervisor)
	if support.Supported || support.Unsupported == nil || support.Unsupported.Code != "minimal_desktop_profile_not_supported" || supervisor.describeCalls != 0 {
		t.Fatalf("minimal support = %+v, describe calls=%d", support, supervisor.describeCalls)
	}
	partial := full()
	partial.ScenarioManifests = 0
	support = SupportFor(t.Context(), target, partial, supervisor)
	if support.Supported || support.Unsupported == nil || support.Unsupported.Code != "full_local_install_required" || supervisor.describeCalls != 0 {
		t.Fatalf("partial support = %+v, describe calls=%d", support, supervisor.describeCalls)
	}
	ready := full()
	support = SupportFor(t.Context(), target, ready, supervisor)
	if !support.Supported || support.Unsupported != nil {
		t.Fatalf("ready support = %+v", support)
	}
	supervisor.describeErr = errors.New("owner unavailable")
	support = SupportFor(t.Context(), target, ready, supervisor)
	if support.Supported || support.Unsupported == nil || support.Unsupported.Code != "supervisor_owner_not_ready" {
		t.Fatalf("unready support = %+v", support)
	}
	// A machine boot task cannot masquerade as the per-user owner.
	supervisor.describeErr = nil
	supervisor.plan.OwnerKind = OwnerKindUserService
	supervisor.plan.Scope, supervisor.plan.ElevationRequired = "machine", true
	support = SupportFor(t.Context(), target, ready, supervisor)
	if support.Supported || support.Unsupported == nil || support.Unsupported.Code != "supervisor_not_local_account_owner" {
		t.Fatalf("silent elevated support = %+v", support)
	}
}

func TestWindowsFullHostUsesExplicitReviewedBootTaskAndRefusesFallback(t *testing.T) {
	previous := platformSupportsNativeOperatorTask
	t.Cleanup(func() { platformSupportsNativeOperatorTask = previous })
	platformSupportsNativeOperatorTask = func() bool { return false }

	service, host, supervisor, _ := fixture(t)
	service.cfg.Target = Target{OS: "windows", Arch: "amd64"}
	service.cfg.Principal = "windows:S-1-5-21-1000"
	facts := InstalledHost{
		Profile: ProfileFull, SourceRoot: t.TempDir(), CatalogRoot: t.TempDir(), ScenarioManifests: 7,
		CanonicalExecutable: filepath.Join(t.TempDir(), "vrooli.exe"), ReleaseProfile: ProfileFull,
	}
	supervisor.plan = SupervisorPlan{
		UnitName: "VrooliRuntimeSupervisor", UnitPath: "VrooliRuntimeSupervisor", Scope: "machine",
		OwnerKind: OwnerKindWindowsOperatorBootTask, Executable: "/tmp/vrooli.exe", ExecutableSHA256: bindingA,
		ExecutableBytes: 4096, LogPath: "/tmp/logs/runtime-supervisor.log", StartsAtLogin: true,
		Restart: "always", MemoryReserve: "128M", ElevationRequired: true,
	}
	if support := SupportFor(t.Context(), service.cfg.Target, facts, supervisor); support.Supported || support.Unsupported == nil || support.Unsupported.Code != "windows_local_supervisor_owner_unavailable" {
		t.Fatalf("unavailable Windows owner = %+v", support)
	}
	platformSupportsNativeOperatorTask = func() bool { return true }
	if support := SupportFor(t.Context(), service.cfg.Target, facts, supervisor); !support.Supported {
		t.Fatalf("full Windows capability = %+v", support)
	}
	plan, err := service.Review(t.Context(), Request{Desired: DesiredRunning})
	if err != nil || !plan.Supported || !plan.Costs.ElevationRequired || plan.Costs.Scope != "machine" || plan.Supervisor.OwnerKind != OwnerKindWindowsOperatorBootTask {
		t.Fatalf("Windows review = %+v, %v", plan, err)
	}
	if !strings.Contains(plan.Sentence(), "administrator approval") || !strings.Contains(plan.Sentence(), "least privilege") {
		t.Fatalf("Windows sentence does not disclose elevation: %q", plan.Sentence())
	}
	if !slices.ContainsFunc(plan.Controls, func(c Control) bool { return c.ID == "elevated_boot_task" }) ||
		slices.ContainsFunc(plan.Controls, func(c Control) bool { return c.ID == "no_elevation" }) {
		t.Fatalf("Windows controls are not truthful: %+v", plan.Controls)
	}
	if _, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredRunning}, ReviewSHA256: plan.ReviewSHA256}); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(t.Context())
	if err != nil || status.State != StateRunning || status.Health != HealthOK {
		t.Fatalf("Windows running status = %+v, %v", status, err)
	}
	// Changing the executable identity after enrollment is a stale receipt.
	supervisor.plan.ExecutableSHA256 = bindingB
	drifted, err := service.Status(t.Context())
	if err != nil || drifted.State != StateDiverged || drifted.Health != HealthDegraded {
		t.Fatalf("stale binary status = %+v, %v", drifted, err)
	}
	before := supervisor.installCalls
	recovery, err := service.Reconcile(t.Context())
	if err != nil || recovery.Recovered || supervisor.installCalls != before {
		t.Fatalf("reconcile after stale binary = %+v installs=%d err=%v", recovery, supervisor.installCalls, err)
	}
	supervisor.plan.ExecutableSHA256 = bindingA
	revert, err := service.Review(t.Context(), Request{Desired: DesiredOnDemand})
	if err != nil || revert.Action != ActionRevert || !strings.Contains(revert.Sentence(), "boot task") {
		t.Fatalf("Windows revert plan = %+v, %v", revert, err)
	}
	outcome, err := service.Confirm(t.Context(), ConfirmRequest{Request: Request{Desired: DesiredOnDemand}, ReviewSHA256: revert.ReviewSHA256})
	if err != nil || outcome.Enrollment == nil || outcome.Enrollment.State != StateReverted || host.apps["alpha"].Mode != operatorstate.ModeWhenNeeded {
		t.Fatalf("Windows revert = %+v, %v", outcome, err)
	}
}
