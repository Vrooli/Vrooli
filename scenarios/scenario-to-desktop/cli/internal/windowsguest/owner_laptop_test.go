package windowsguest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/windowsevidence"
)

func ownerActions() []ApprovedAction {
	app := `C:\Users\owner\AppData\Local\Programs\Vrooli\Vrooli.exe`
	return []ApprovedAction{
		{Kind: "install", Witnesses: []string{`installer=C:\Transfer\setup.exe`, `application_executable=` + app, `saved_work=C:\Users\owner\AppData\Local\Vrooli\profile\work.txt`}},
		{Kind: "update", Witnesses: []string{`update_artifact=C:\Transfer\update.exe`, `application_executable=` + app, `saved_work=C:\Users\owner\AppData\Local\Vrooli\profile\work.txt`}},
	}
}

func validOwnerCase(t *testing.T) ApprovedCase {
	t.Helper()
	inst, rollback, source, baseline := []byte("installer-bytes"), []byte("rollback-bytes"), []byte("old-app"), []byte("baseline")
	oldTarget := `C:\Users\owner\AppData\Local\Programs\VrooliOld`
	newTarget := `C:\Users\owner\AppData\Local\Programs\Vrooli`
	return ApprovedCase{
		SchemaVersion: CaseSchema, HostKind: HostKindOwnerLaptop,
		Scenario: "hello-desktop", RunID: "owner-run-1", SyntheticProfile: "disposable-synthetic",
		Target: GuestTarget, ReleaseID: "hello-desktop-1.1.0", ReleaseVersion: "1.1.0", PriorVersion: "1.0.0",
		Subject: "owner-laptop-1", Prerequisites: append([]string(nil), OwnerLaptopPrerequisites...),
		Installer:     FileIdentity{Path: `C:\Transfer\setup.exe`, SHA256: sha(inst), Bytes: int64(len(inst))},
		RollbackImage: FileIdentity{Path: `C:\Transfer\rollback.img`, SHA256: sha(rollback), Bytes: int64(len(rollback))},
		LabRoot:       `C:\Users\owner\AppData\Local\VrooliEvidence\run-1`, DataRoot: `C:\Users\owner\AppData\Local\VrooliEvidence\run-1\data`,
		PersonalInstallPath: []string{`C:\VrooliSentinels\personal-exclusion-sentinel`},
		AssociationProbes:   []string{`HKCU\Software\Classes\.vrooli`},
		ExistingMachine: &ExistingMachine{
			Scope:                ExistingMachineScope,
			SourceApp:            FileIdentity{Path: oldTarget + `\Vrooli.exe`, SHA256: sha(source), Bytes: int64(len(source))},
			PriorInstallerDigest: sha([]byte("prior-installer")),
			RecoverableBaseline:  FileIdentity{Path: `C:\Users\owner\AppData\Local\Vrooli\baseline\vrooli.zip`, SHA256: sha(baseline), Bytes: int64(len(baseline))},
			OwnedTargets:         []string{oldTarget, newTarget},
			OwnedWindowTargets: []FileIdentity{
				{Path: `C:\Transfer\setup.exe`, SHA256: sha(inst), Bytes: int64(len(inst))},
				{Path: newTarget + `\Vrooli.exe`, SHA256: sha([]byte("app")), Bytes: 3},
			},
			AppProfilePaths:         []string{`C:\Users\owner\AppData\Local\Vrooli\profile`},
			ProfilePaths:            []string{`C:\Users\owner\AppData\Local\VrooliSentinels\profile-protected`},
			PreservedPaths:          []string{`C:\Users\owner\AppData\Local\VrooliSentinels\outside-protected.dat`},
			PreservedRegistration:   []string{`HKLM\Software\Vendor\Unrelated`},
			OwnedRegistrationProbes: []string{`HKLM\Software\Vrooli`},
			PriorAllUsersInstall:    true,
		},
		Actions: ownerActions(),
	}
}

func ownerFixture(t *testing.T, overrides ...[]ApprovedAction) (string, string, *fakeHost, ApprovedCase) {
	t.Helper()
	c := validOwnerCase(t)
	if len(overrides) > 0 {
		c.Actions = overrides[0]
	}
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	output := filepath.Join(stateDir, "evidence")
	if err := os.MkdirAll(filepath.Join(output, "recordings"), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	casePath := filepath.Join(dir, "case.json")
	if err := os.WriteFile(casePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{
		interactive: true,
		files: map[string]fakeFile{
			c.Installer.Path:                           {sha: c.Installer.SHA256, size: c.Installer.Bytes},
			c.RollbackImage.Path:                       {sha: c.RollbackImage.SHA256, size: c.RollbackImage.Bytes},
			c.ExistingMachine.SourceApp.Path:           {sha: c.ExistingMachine.SourceApp.SHA256, size: c.ExistingMachine.SourceApp.Bytes},
			c.ExistingMachine.RecoverableBaseline.Path: {sha: c.ExistingMachine.RecoverableBaseline.SHA256, size: c.ExistingMachine.RecoverableBaseline.Bytes},
		},
		personal:     map[string]bool{c.PersonalInstallPath[0]: true},
		associations: sha([]byte("stable")), disk: 1000, footprint: 10,
	}
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		t.Fatal(err)
	}
	host.rootStates = map[string]OwnerPathObservation{
		normalizeWindows(plan.FutureInstallRoot): {Exists: false, ParentExists: true},
		normalizeWindows(plan.FutureAppPath):     {Exists: false, ParentExists: true},
	}
	host.recorder = func(req RecorderRequest) error {
		recorderPack(t, req, output, c.Installer.SHA256, c.RollbackImage.SHA256, host)
		if req.Kind == "install" {
			host.files[plan.FutureAppPath] = fakeFile{sha: planAppSHA(c), size: planAppBytes(c)}
			host.rootStates[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: true, IsDir: true, ParentExists: true}
			host.rootStates[normalizeWindows(plan.FutureAppPath)] = OwnerPathObservation{Exists: true, IsDir: false, ParentExists: true}
			host.rootStates[normalizeWindows(plan.SourceRoot)] = OwnerPathObservation{Exists: false, ParentExists: true}
			host.rootStates[normalizeWindows(c.ExistingMachine.SourceApp.Path)] = OwnerPathObservation{Exists: false, ParentExists: false}
		}
		return nil
	}
	return casePath, stateDir, host, c
}

func planAppSHA(c ApprovedCase) string {
	target, _ := OwnerInstallApplicationTarget(c)
	return target.SHA256
}

func planAppBytes(c ApprovedCase) int64 {
	target, _ := OwnerInstallApplicationTarget(c)
	return target.Bytes
}

func TestOwnerLaptopExistingMachineRunsWithPersonalDataAndAllUsersPriorInstall(t *testing.T) {
	casePath, stateDir, host, c := ownerFixture(t)
	var sawRequest RecorderRequest
	original := host.recorder
	host.recorder = func(req RecorderRequest) error {
		sawRequest = req
		if err := original(req); err != nil {
			return err
		}
		raw, err := os.ReadFile(req.WindowIdentityPath)
		if err != nil {
			return err
		}
		var targets ownedWindowTargets
		if err := json.Unmarshal(raw, &targets); err != nil {
			return err
		}
		if targets.SchemaVersion != WindowTargetsSchema || len(targets.Targets) != len(c.ExistingMachine.OwnedWindowTargets) {
			return fmt.Errorf("window target document is not the exact approved identity: %#v", targets)
		}
		for i, target := range targets.Targets {
			approved := c.ExistingMachine.OwnedWindowTargets[i]
			if target.Path != approved.Path || target.SHA256 != approved.SHA256 {
				return fmt.Errorf("window target %d is not the exact approved identity: %#v", i, target)
			}
		}
		return nil
	}
	prompter := &fakePrompter{}
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	outcome, err := Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir, Now: now,
		Recorder: `C:\Kit\Record-WindowsLifecycle.ps1`}, false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if outcome.Status != "complete" || strings.Join(outcome.Completed, ",") != "install,update" {
		t.Fatalf("outcome = %#v", outcome)
	}
	if sawRequest.HostKind != HostKindOwnerLaptop || !sawRequest.OwnedWindowOnly || sawRequest.WindowIdentityPath == "" {
		t.Fatalf("owner recorder request = %#v", sawRequest)
	}
	if sawRequest.PriorVersion != "1.0.0" {
		t.Fatalf("update request carried prior version %q", sawRequest.PriorVersion)
	}
	args, err := RecorderArgs(sawRequest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(args, " "), "-OwnedWindowOnly -WindowIdentityPath") {
		t.Fatalf("owner args missing mode: %v", args)
	}
	missing := sawRequest
	missing.OwnedWindowOnly, missing.WindowIdentityPath = false, ""
	if _, err := RecorderArgs(missing); err == nil {
		t.Fatal("owner recorder request without owned-window mode was accepted")
	}
	if _, err := VerifyOnly(casePath, stateDir); err != nil {
		t.Fatalf("VerifyOnly() error = %v", err)
	}
	if _, err := VerifyAttended(context.Background(), casePath, shaFile(t, casePath), stateDir, c.Subject, testVerifier()); err != nil {
		t.Fatalf("VerifyAttended() error = %v", err)
	}
}

func TestOwnerLaptopResumesAndCancellationIsTerminal(t *testing.T) {
	casePath, stateDir, host, _ := ownerFixture(t)
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	interrupted := false
	_, err := Run(casePath, Runtime{
		Host: host, Prompter: &fakePrompter{}, StateDir: stateDir, Now: now,
		OnActionComplete: func(kind string) error {
			if kind == "install" && !interrupted {
				interrupted = true
				return fmt.Errorf("simulated power loss")
			}
			return nil
		},
	}, false)
	if err == nil || !interrupted {
		t.Fatalf("err = %v interrupted = %v", err, interrupted)
	}
	outcome, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir, Now: now}, true)
	if err != nil || outcome.Status != "complete" || strings.Join(outcome.Completed, ",") != "install,update" {
		t.Fatalf("resume outcome = %#v err = %v", outcome, err)
	}
	if strings.Join(host.calls, ",") != "install,update" {
		t.Fatalf("resume reran completed action: %v", host.calls)
	}
	if _, err := VerifyOnly(casePath, stateDir); err != nil {
		t.Fatalf("VerifyOnly() after retirement/resume error = %v", err)
	}

	cancelPath, cancelState, cancelHost, _ := ownerFixture(t)
	prompter := &fakePrompter{deny: map[string]bool{"install:" + RequiredConsents["install"][0]: true}}
	cancelOutcome, err := Run(cancelPath, Runtime{Host: cancelHost, Prompter: prompter, StateDir: cancelState, Now: now}, false)
	if err == nil || cancelOutcome.Status != "refused" || len(cancelHost.calls) != 0 {
		t.Fatalf("cancellation outcome=%#v err=%v calls=%v", cancelOutcome, err, cancelHost.calls)
	}
	if _, err := VerifyAttended(context.Background(), cancelPath, shaFile(t, cancelPath), cancelState, "owner-laptop-1", testVerifier()); err == nil {
		t.Fatal("cancelled owner case became verified proof")
	}
}

func TestOwnerLaptopRefusesOutsideScopeMutationAndReparseHost(t *testing.T) {
	casePath, stateDir, host, c := ownerFixture(t)
	original := host.recorder
	mutated := false
	host.pathDigest = func(paths []string) (string, error) {
		key := "paths:" + strings.Join(paths, "|")
		if mutated && len(paths) > 0 && paths[0] == c.ExistingMachine.ProfilePaths[0] {
			key += ":changed"
		}
		return sha([]byte(key)), nil
	}
	host.recorder = func(req RecorderRequest) error {
		if err := original(req); err != nil {
			return err
		}
		mutated = true
		return nil
	}
	_, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false)
	if err == nil || !strings.Contains(err.Error(), "outside-scope personal or profile data changed") {
		t.Fatalf("preservation error = %v", err)
	}

	reparsePath, reparseState, reparseHost, _ := ownerFixture(t)
	reparseHost.hostErr = fmt.Errorf("reparse escape refused")
	_, err = Run(reparsePath, Runtime{Host: reparseHost, Prompter: &fakePrompter{}, StateDir: reparseState}, false)
	if err == nil || !strings.Contains(err.Error(), "host_refused") {
		t.Fatalf("reparse host error = %v", err)
	}
}

func mutateOwnerManifest(t *testing.T, stateDir string, mutate func(*windowsevidence.Pack, ApprovedCase)) {
	t.Helper()
	path := filepath.Join(stateDir, "evidence", "evidence.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var pack windowsevidence.Pack
	if err := json.Unmarshal(raw, &pack); err != nil {
		t.Fatal(err)
	}
	caseValue, _, _, err := LoadCase(filepath.Join(filepath.Dir(stateDir), "case.json"))
	if err != nil {
		t.Fatal(err)
	}
	mutate(&pack, caseValue)
	updated, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, updated, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOwnerLaptopRejectsGenericDesktopUnboundClipsAndDigests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*windowsevidence.Recording, ApprovedCase)
		want   string
	}{
		{"generic desktop capture", func(rec *windowsevidence.Recording, _ ApprovedCase) {
			rec.CaptureMode = ""
			rec.ClipCount = 0
			rec.Continuous = true
			rec.MarkerTimeBasis = windowsevidence.MarkerTimeBasis
			rec.Discontinuities = nil
		}, "capture_mode"},
		{"unbound application digest", func(rec *windowsevidence.Recording, _ ApprovedCase) {
			for i := range rec.Artifacts {
				if rec.Artifacts[i].Role == "application_executable" {
					rec.Artifacts[i].SHA256 = sha([]byte("unapproved-app"))
				}
			}
		}, "absent from approved"},
		{"unbound discontinuity digest", func(rec *windowsevidence.Recording, c ApprovedCase) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []windowsevidence.Discontinuity{{
				AtMs: 1500, GapMs: 100, Reason: "target_switched",
				FromSHA256: c.ExistingMachine.OwnedWindowTargets[0].SHA256,
				ToSHA256:   sha([]byte("unapproved-target")),
			}}
		}, "absent from approved"},
		{"installer mismatch", func(rec *windowsevidence.Recording, _ ApprovedCase) {
			other := sha([]byte("unapproved-installer"))
			rec.Release.ArtifactSHA256 = &other
			for i := range rec.Artifacts {
				if rec.Artifacts[i].Role == "installer" {
					rec.Artifacts[i].SHA256 = other
				}
			}
		}, "installer"},
		{"installer digest reused as application identity", func(rec *windowsevidence.Recording, c ApprovedCase) {
			for i := range rec.Artifacts {
				if rec.Artifacts[i].Role == "application_executable" {
					rec.Artifacts[i].SHA256 = c.Installer.SHA256
				}
			}
		}, "pinned post-install"},
		{"cross-kind artifact role", func(rec *windowsevidence.Recording, _ ApprovedCase) {
			rec.Artifacts = append(rec.Artifacts, windowsevidence.Artifact{
				Role: "update_artifact", State: "present", SHA256: sha([]byte("upd")), Bytes: 3,
			})
		}, "cross-kind"},
		{"missing installer window switch", func(rec *windowsevidence.Recording, _ ApprovedCase) {
			rec.ClipCount = 1
			rec.Continuous = true
			rec.Discontinuities = nil
		}, "installer window then"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			casePath, stateDir, host, _ := ownerFixture(t)
			original := host.recorder
			host.recorder = func(req RecorderRequest) error {
				if err := original(req); err != nil {
					return err
				}
				mutateOwnerManifest(t, stateDir, func(pack *windowsevidence.Pack, c ApprovedCase) {
					tc.mutate(&pack.Recordings[0], c)
				})
				return nil
			}
			if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Run() error = %v, want %q", err, tc.want)
			}
		})
	}
	// Offline verification/reimport path must reject the same unproven pack.
	casePath, stateDir, host, c := ownerFixture(t)
	if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err != nil {
		t.Fatal(err)
	}
	mutateOwnerManifest(t, stateDir, func(pack *windowsevidence.Pack, _ ApprovedCase) {
		rec := &pack.Recordings[0]
		rec.CaptureMode = ""
		rec.ClipCount = 0
		rec.Continuous = true
		rec.MarkerTimeBasis = windowsevidence.MarkerTimeBasis
		rec.Discontinuities = nil
	})
	if _, err := VerifyAttended(context.Background(), casePath, shaFile(t, casePath), stateDir, c.Subject, testVerifier()); err == nil || !strings.Contains(err.Error(), "capture_mode") {
		t.Fatalf("VerifyAttended() error = %v", err)
	}
	if _, err := VerifyOnly(casePath, stateDir); err == nil || !strings.Contains(err.Error(), "capture_mode") {
		t.Fatalf("VerifyOnly() error = %v", err)
	}
}

func TestOwnerLaptopCurrentUserInstallExampleTemplateParsesExactly(t *testing.T) {
	path := filepath.Join("testdata", "owner-laptop-current-user-install.example.json")
	c, raw, digest, err := LoadCase(path)
	if err != nil {
		t.Fatalf("LoadCase(example template) error = %v", err)
	}
	decoded, err := DecodeCase(raw)
	if err != nil || decoded.HostKind != HostKindOwnerLaptop || digest == "" {
		t.Fatalf("DecodeCase(example template) = %#v err=%v", decoded, err)
	}
	if strings.Join(c.Prerequisites, ",") != strings.Join(OwnerLaptopPrerequisites, ",") {
		t.Fatalf("template prerequisites = %v", c.Prerequisites)
	}
	if containsString(c.Prerequisites, "clean_disposable_lab") {
		t.Fatal("owner template requires disposable lab prerequisite")
	}
	installerTarget := false
	for _, target := range c.ExistingMachine.OwnedWindowTargets {
		if samePath(target.Path, c.Installer.Path) {
			if target.SHA256 != c.Installer.SHA256 || target.Bytes != c.Installer.Bytes {
				t.Fatal("installer window target does not match exact installer identity")
			}
			installerTarget = true
		}
	}
	if !installerTarget {
		t.Fatal("template lacks exact installer capture window")
	}
	futureApp, err := OwnerInstallApplicationTarget(c)
	if err != nil {
		t.Fatalf("OwnerInstallApplicationTarget() error = %v", err)
	}
	if samePath(futureApp.Path, c.ExistingMachine.SourceApp.Path) || samePath(futureApp.Path, c.Installer.Path) ||
		futureApp.SHA256 == c.Installer.SHA256 || futureApp.SHA256 == c.ExistingMachine.SourceApp.SHA256 {
		t.Fatalf("future application target is not distinct: %#v", futureApp)
	}
	if len(c.Actions) != 1 || c.Actions[0].Kind != "install" {
		t.Fatalf("current-user install template actions = %#v", c.Actions)
	}
	if !strings.Contains(c.ExistingMachine.SourceApp.Path, `\Program Files\`) ||
		!strings.Contains(futureApp.Path, `\AppData\Local\Programs\`) {
		t.Fatalf("template must model all-users Program Files prior to per-user install: source=%s future=%s", c.ExistingMachine.SourceApp.Path, futureApp.Path)
	}
	if !c.ExistingMachine.PriorAllUsersInstall || len(c.ExistingMachine.OwnedRegistrationProbes) == 0 {
		t.Fatalf("template must declare realistic all-users owned registration probes: %#v", c.ExistingMachine.OwnedRegistrationProbes)
	}
	roles, err := actionWitnessRoles(c.Actions[0])
	if err != nil || roles["saved_work"] == "" || !underAnyTarget(c.ExistingMachine.AppProfilePaths, roles["saved_work"]) {
		t.Fatalf("template saved_work must be in app-owned test profile: roles=%v err=%v", roles, err)
	}
	for _, forbidden := range []string{"Pictures", "family", "Documents\\Personal", "notes.txt"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("template must not instruct reading private data: found %q", forbidden)
		}
	}
	priorRefs := map[string]bool{
		c.Installer.SHA256: true, c.RollbackImage.SHA256: true,
		c.ExistingMachine.PriorInstallerDigest: true, c.ExistingMachine.RecoverableBaseline.SHA256: true,
		c.ExistingMachine.SourceApp.SHA256: true, futureApp.SHA256: true,
	}
	if len(priorRefs) != 6 {
		t.Fatalf("template backup/installer/application identities are not all distinct: %v", priorRefs)
	}
}

func TestOwnerLaptopInstallOnlyRunsWithFuturePinnedAppAndHumanConsents(t *testing.T) {
	actions := ownerActions()[:1]
	casePath, stateDir, host, c := ownerFixture(t, actions)
	prompter := &fakePrompter{}
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	outcome, err := Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir, Now: now}, false)
	if err != nil {
		t.Fatalf("install-only owner Run() error = %v", err)
	}
	if outcome.Status != "complete" || strings.Join(outcome.Completed, ",") != "install" {
		t.Fatalf("install-only outcome = %#v", outcome)
	}
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		t.Fatal(err)
	}
	if host.rootStates[normalizeWindows(plan.SourceRoot)].Exists {
		t.Fatal("source root was not retired at completion")
	}
	wantConsents := make([]string, 0, len(RequiredConsents["install"]))
	for _, scope := range RequiredConsents["install"] {
		wantConsents = append(wantConsents, "install:"+scope)
	}
	if strings.Join(prompter.calls, ",") != strings.Join(wantConsents, ",") {
		t.Fatalf("owner install consents = %v want %v", prompter.calls, wantConsents)
	}
	if _, err := VerifyOnly(casePath, stateDir); err != nil {
		t.Fatalf("VerifyOnly() error = %v", err)
	}
	if _, err := VerifyAttended(context.Background(), casePath, shaFile(t, casePath), stateDir, c.Subject, testVerifier()); err != nil {
		t.Fatalf("VerifyAttended() error = %v", err)
	}
}

type mapOwnerPathProbe struct {
	states map[string]OwnerPathObservation
}

func (p mapOwnerPathProbe) ObserveOwnerPath(path string) (OwnerPathObservation, error) {
	if obs, ok := p.states[normalizeWindows(path)]; ok {
		return obs, nil
	}
	return OwnerPathObservation{Exists: true, IsDir: !strings.HasSuffix(strings.ToLower(path), ".exe"), ParentExists: true}, nil
}

func TestOwnerInstallRootValidationAllowsOnlyPinnedMissingFutureRoot(t *testing.T) {
	c := validOwnerCase(t)
	c.Actions = c.Actions[:1]
	if err := ValidateCase(c); err != nil {
		t.Fatal(err)
	}
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		t.Fatalf("OwnerInstallRootPlan() error = %v", err)
	}
	if samePath(plan.SourceRoot, plan.FutureInstallRoot) {
		t.Fatalf("plan source and future roots must differ: %#v", plan)
	}
	base := func() mapOwnerPathProbe {
		return mapOwnerPathProbe{states: map[string]OwnerPathObservation{
			normalizeWindows(plan.FutureInstallRoot): {Exists: false, ParentExists: true},
			normalizeWindows(plan.FutureAppPath):     {Exists: false, ParentExists: true},
		}}
	}
	if err := ValidateOwnerHostRoots(c, base()); err != nil {
		t.Fatalf("pinned missing future root rejected: %v", err)
	}
	for name, mutate := range map[string]func(map[string]OwnerPathObservation){
		"arbitrary missing source root": func(states map[string]OwnerPathObservation) {
			states[normalizeWindows(plan.SourceRoot)] = OwnerPathObservation{Exists: false, ParentExists: true}
		},
		"missing parent of future root": func(states map[string]OwnerPathObservation) {
			states[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: false, ParentExists: false}
		},
		"hidden parent of future root": func(states map[string]OwnerPathObservation) {
			states[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: false, ParentExists: true, ParentHidden: true}
		},
		"hidden future root": func(states map[string]OwnerPathObservation) {
			states[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: true, IsDir: true, Hidden: true, ParentExists: true}
		},
		"reparse future app": func(states map[string]OwnerPathObservation) {
			states[normalizeWindows(plan.FutureAppPath)] = OwnerPathObservation{Exists: true, Reparse: true, ParentExists: true}
		},
		"hidden sentinel": func(states map[string]OwnerPathObservation) {
			sentinel := c.ExistingMachine.PreservedPaths[0]
			states[normalizeWindows(sentinel)] = OwnerPathObservation{Exists: true, Hidden: true, ParentExists: true}
		},
		"protected sentinel reparse": func(states map[string]OwnerPathObservation) {
			sentinel := c.ExistingMachine.ProfilePaths[0]
			states[normalizeWindows(sentinel)] = OwnerPathObservation{Exists: true, IsDir: true, Reparse: true, ParentExists: true}
		},
	} {
		t.Run(name, func(t *testing.T) {
			probe := mapOwnerPathProbe{states: map[string]OwnerPathObservation{}}
			for k, v := range base().states {
				probe.states[k] = v
			}
			mutate(probe.states)
			if err := ValidateOwnerHostRoots(c, probe); err == nil {
				t.Fatal("invalid owner root state was accepted")
			}
		})
	}
	// The future install root cannot share the existing verified source root.
	sameRoot := validOwnerCase(t)
	sameRoot.ExistingMachine.OwnedTargets = []string{`C:\Users\owner\AppData\Local\Programs\VrooliOld`}
	sameRoot.ExistingMachine.SourceApp.Path = `C:\Users\owner\AppData\Local\Programs\VrooliOld\Old.exe`
	sameRoot.ExistingMachine.OwnedWindowTargets[1].Path = `C:\Users\owner\AppData\Local\Programs\VrooliOld\New.exe`
	sameRoot.Actions[0].Witnesses[1] = `application_executable=C:\Users\owner\AppData\Local\Programs\VrooliOld\New.exe`
	if err := ValidateCase(sameRoot); err == nil || !strings.Contains(err.Error(), "source root") {
		t.Fatalf("same source/future root error = %v", err)
	}
}

func TestOwnerLaptopRetirementCompletionRules(t *testing.T) {
	c := validOwnerCase(t)
	c.Actions = c.Actions[:1]
	if err := ValidateCase(c); err != nil {
		t.Fatal(err)
	}
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		t.Fatal(err)
	}
	completionStates := func() mapOwnerPathProbe {
		return mapOwnerPathProbe{states: map[string]OwnerPathObservation{
			normalizeWindows(plan.SourceRoot):                  {Exists: false, ParentExists: true},
			normalizeWindows(c.ExistingMachine.SourceApp.Path): {Exists: false, ParentExists: false},
			normalizeWindows(plan.FutureInstallRoot):           {Exists: true, IsDir: true, ParentExists: true},
			normalizeWindows(plan.FutureAppPath):               {Exists: true, IsDir: false, ParentExists: true},
		}}
	}
	if !OwnerRetirementEligible(c, plan) {
		t.Fatal("all-users prior to distinct current-user replacement should be retirement eligible")
	}
	if err := ValidateOwnerHostRootsForPhase(c, completionStates(), OwnerRootPhaseCompletion); err != nil {
		t.Fatalf("valid retired source root rejected at completion: %v", err)
	}
	// Residual old directory is fine only when old binary is gone.
	residual := completionStates()
	residual.states[normalizeWindows(plan.SourceRoot)] = OwnerPathObservation{Exists: true, IsDir: true, ParentExists: true}
	if err := ValidateOwnerHostRootsForPhase(c, residual, OwnerRootPhaseCompletion); err != nil {
		t.Fatalf("residual retired old directory rejected: %v", err)
	}
	oldBinaryPresent := completionStates()
	oldBinaryPresent.states[normalizeWindows(plan.SourceRoot)] = OwnerPathObservation{Exists: true, IsDir: true, ParentExists: true}
	oldBinaryPresent.states[normalizeWindows(c.ExistingMachine.SourceApp.Path)] = OwnerPathObservation{Exists: true, IsDir: false, ParentExists: true}
	if err := ValidateOwnerHostRootsForPhase(c, oldBinaryPresent, OwnerRootPhaseCompletion); err == nil ||
		!strings.Contains(err.Error(), "old source application binary is still present") {
		t.Fatalf("old binary present error = %v", err)
	}
	// Preflight never gets the retirement exception before first install.
	preflightStates := completionStates()
	preflightStates.states[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: false, ParentExists: true}
	preflightStates.states[normalizeWindows(plan.FutureAppPath)] = OwnerPathObservation{Exists: false, ParentExists: true}
	if err := ValidateOwnerHostRootsForPhase(c, preflightStates, OwnerRootPhasePreflight); err == nil ||
		!strings.Contains(err.Error(), "source root") {
		t.Fatalf("preflight missing source root error = %v", err)
	}
	// Same-root replacement is never eligible; validation/plan refuse it.
	sameRoot := validOwnerCase(t)
	sameRoot.ExistingMachine.OwnedTargets = []string{`C:\Users\owner\AppData\Local\Programs\VrooliOld`}
	sameRoot.ExistingMachine.SourceApp.Path = `C:\Users\owner\AppData\Local\Programs\VrooliOld\Old.exe`
	sameRoot.ExistingMachine.OwnedWindowTargets[1].Path = `C:\Users\owner\AppData\Local\Programs\VrooliOld\New.exe`
	sameRoot.Actions[0].Witnesses[1] = `application_executable=C:\Users\owner\AppData\Local\Programs\VrooliOld\New.exe`
	if _, err := OwnerInstallRootPlan(sameRoot); err == nil || !strings.Contains(err.Error(), "source root") {
		t.Fatalf("same-root plan error = %v", err)
	}
	if err := ValidateCase(sameRoot); err == nil || !strings.Contains(err.Error(), "source root") {
		t.Fatalf("same-root validation error = %v", err)
	}
	// Non-all-users baselines do not get the retirement exception.
	nonAllUsers := validOwnerCase(t)
	nonAllUsers.Actions = nonAllUsers.Actions[:1]
	nonAllUsers.ExistingMachine.PriorAllUsersInstall = false
	nonAllUsers.ExistingMachine.OwnedRegistrationProbes = nil
	if err := ValidateOwnerHostRootsForPhase(nonAllUsers, completionStates(), OwnerRootPhaseCompletion); err == nil ||
		!strings.Contains(err.Error(), "source root") {
		t.Fatalf("non-all-users retirement error = %v", err)
	}
	// Unrelated missing owned target and missing future roots are still refused.
	unrelated := completionStates()
	unrelatedCase := validOwnerCase(t)
	unrelatedCase.Actions = unrelatedCase.Actions[:1]
	extraEm := *unrelatedCase.ExistingMachine
	extraEm.OwnedTargets = append(append([]string(nil), extraEm.OwnedTargets...), `C:\VrooliOwnedExtra`)
	unrelatedCase.ExistingMachine = &extraEm
	unrelated.states[normalizeWindows(`C:\VrooliOwnedExtra`)] = OwnerPathObservation{Exists: false, ParentExists: true}
	if err := ValidateOwnerHostRootsForPhase(unrelatedCase, unrelated, OwnerRootPhaseCompletion); err == nil ||
		!strings.Contains(err.Error(), "must already exist") {
		t.Fatalf("unrelated missing target error = %v", err)
	}
	missingFuture := completionStates()
	missingFuture.states[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: false, ParentExists: true}
	if err := ValidateOwnerHostRootsForPhase(c, missingFuture, OwnerRootPhaseCompletion); err == nil ||
		!strings.Contains(err.Error(), "must already exist") {
		t.Fatalf("missing future root completion error = %v", err)
	}
	missingFutureApp := completionStates()
	missingFutureApp.states[normalizeWindows(plan.FutureAppPath)] = OwnerPathObservation{Exists: false, ParentExists: false}
	if err := ValidateOwnerHostRootsForPhase(c, missingFutureApp, OwnerRootPhaseCompletion); err == nil ||
		!strings.Contains(err.Error(), "must exist as a file at completion") {
		t.Fatalf("missing future app completion error = %v", err)
	}
}

func TestOwnerLaptopRunRejectsOldBinaryStillPresent(t *testing.T) {
	casePath, stateDir, host, _ := ownerFixture(t, ownerActions()[:1])
	original := host.recorder
	host.recorder = func(req RecorderRequest) error {
		if err := original(req); err != nil {
			return err
		}
		c, _, _, err := LoadCase(casePath)
		if err != nil {
			return err
		}
		plan, err := OwnerInstallRootPlan(c)
		if err != nil {
			return err
		}
		host.rootStates[normalizeWindows(plan.SourceRoot)] = OwnerPathObservation{Exists: true, IsDir: true, ParentExists: true}
		host.rootStates[normalizeWindows(c.ExistingMachine.SourceApp.Path)] = OwnerPathObservation{Exists: true, IsDir: false, ParentExists: true}
		return nil
	}
	if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err == nil ||
		!strings.Contains(err.Error(), "old source application binary is still present") {
		t.Fatalf("Run() old binary present error = %v", err)
	}
}

func TestOwnerLaptopPreflightRefusesRetiredSourceBeforeInstall(t *testing.T) {
	casePath, stateDir, host, c := ownerFixture(t, ownerActions()[:1])
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		t.Fatal(err)
	}
	host.rootStates[normalizeWindows(plan.SourceRoot)] = OwnerPathObservation{Exists: false, ParentExists: true}
	host.rootStates[normalizeWindows(c.ExistingMachine.SourceApp.Path)] = OwnerPathObservation{Exists: false, ParentExists: false}
	if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err == nil ||
		!strings.Contains(err.Error(), "existing verified source root must already exist") {
		t.Fatalf("preflight retired source error = %v", err)
	}
}

func TestOwnerLaptopRefusesMismatchedAlreadyPresentFutureApp(t *testing.T) {
	casePath, stateDir, host, c := ownerFixture(t, ownerActions()[:1])
	target, err := OwnerInstallApplicationTarget(c)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		t.Fatal(err)
	}
	host.rootStates[normalizeWindows(plan.FutureInstallRoot)] = OwnerPathObservation{Exists: true, IsDir: true, ParentExists: true}
	host.rootStates[normalizeWindows(target.Path)] = OwnerPathObservation{Exists: true, IsDir: false, ParentExists: true}
	host.personal[target.Path] = true
	host.files[target.Path] = fakeFile{sha: sha([]byte("wrong-installed-app")), size: target.Bytes}
	if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err == nil || !strings.Contains(err.Error(), "future_app_mismatch") {
		t.Fatalf("mismatched pre-existing future app error = %v", err)
	}
}

func TestOwnerLaptopCaseValidationRequiresExplicitOwnedScope(t *testing.T) {
	base := validOwnerCase(t)
	if err := ValidateCase(base); err != nil {
		t.Fatalf("valid owner case rejected: %v", err)
	}
	for _, tc := range []struct {
		name   string
		change func(*ApprovedCase)
		want   string
	}{
		{"missing host kind", func(c *ApprovedCase) { c.HostKind = "" }, "host_kind"},
		{"owner missing existing machine", func(c *ApprovedCase) { c.ExistingMachine = nil }, "existing_machine"},
		{"disposable carrying owner scope", func(c *ApprovedCase) {
			c.HostKind = HostKindDisposableLab
			c.Prerequisites = append([]string(nil), SupportedPrerequisites...)
		}, "existing_machine"},
		{"wrong scope", func(c *ApprovedCase) { c.ExistingMachine.Scope = "personal" }, "vrooli_owned_only"},
		{"missing prior version", func(c *ApprovedCase) { c.PriorVersion = "" }, "prior_version"},
		{"clean disposable lab prerequisite refused", func(c *ApprovedCase) {
			c.Prerequisites = append([]string(nil), SupportedPrerequisites...)
		}, "clean_disposable_lab"},
		{"missing dedicated prerequisite", func(c *ApprovedCase) {
			c.Prerequisites = append([]string(nil), OwnerLaptopPrerequisites[:len(OwnerLaptopPrerequisites)-1]...)
		}, "exact supported owner prerequisites"},
		{"source app outside owned target", func(c *ApprovedCase) {
			c.ExistingMachine.SourceApp.Path = `C:\Users\owner\Documents\Vrooli.exe`
		}, "owned target"},
		{"window target outside owned target", func(c *ApprovedCase) {
			c.ExistingMachine.OwnedWindowTargets[1].Path = `C:\Users\owner\Documents\Vrooli.exe`
		}, "inside an approved owned target"},
		{"installer window identity mismatch", func(c *ApprovedCase) {
			c.ExistingMachine.OwnedWindowTargets[0].SHA256 = sha([]byte("wrong-installer"))
		}, "exact case.Installer"},
		{"arbitrary installer target", func(c *ApprovedCase) {
			c.ExistingMachine.OwnedWindowTargets[0].Path = `C:\Transfer\other.exe`
		}, "arbitrary folders are refused"},
		{"installer folder claimed as owned target", func(c *ApprovedCase) {
			c.ExistingMachine.OwnedTargets = append(c.ExistingMachine.OwnedTargets, `C:\Transfer`)
		}, "installer file or its folder"},
		{"missing installer capture window", func(c *ApprovedCase) {
			c.ExistingMachine.OwnedWindowTargets = c.ExistingMachine.OwnedWindowTargets[1:]
		}, "installer capture window"},
		{"install app witness mismatch", func(c *ApprovedCase) {
			c.Actions[0].Witnesses[1] = `application_executable=C:\Users\owner\AppData\Local\Programs\Vrooli\Other.exe`
		}, "pinned in existing_machine.owned_window_targets"},
		{"install app target equals source app", func(c *ApprovedCase) {
			sourcePath := `C:\Users\owner\AppData\Local\Programs\VrooliOld\Vrooli.exe`
			c.ExistingMachine.OwnedWindowTargets[1].Path = sourcePath
			c.Actions[0].Witnesses[1] = `application_executable=` + sourcePath
		}, "post-install path distinct from source_app"},
		{"cross-kind install witness role", func(c *ApprovedCase) {
			c.Actions[0].Witnesses = append(c.Actions[0].Witnesses, `update_artifact=C:\Transfer\update.exe`)
		}, "does not allow witness role"},
		{"removal claims personal path", func(c *ApprovedCase) {
			c.Actions = append(c.Actions, ApprovedAction{Kind: "removal", Witnesses: []string{`application_executable=absent`, `unrelated_data=` + c.PersonalInstallPath[0]}})
		}, "outside-scope personal"},
		{"removal claims installer as unrelated", func(c *ApprovedCase) {
			c.Actions = append(c.Actions, ApprovedAction{Kind: "removal", Witnesses: []string{`application_executable=absent`, `unrelated_data=C:\Transfer\setup.exe`}})
		}, "cannot claim the installer"},
		{"personal overlap owned target", func(c *ApprovedCase) {
			c.PersonalInstallPath = []string{`C:\Users\owner\AppData\Local\Programs\Vrooli\notes.txt`}
		}, "personal_install_paths cannot overlap"},
		{"profile overlap evidence root", func(c *ApprovedCase) {
			c.ExistingMachine.ProfilePaths = []string{`C:\Users\owner\AppData\Local\VrooliEvidence\run-1\profile`}
		}, "evidence data root"},
		{"preserved HKCR refused", func(c *ApprovedCase) {
			c.ExistingMachine.PreservedRegistration = []string{`HKCR\Vrooli`}
		}, "HKLM"},
		{"all users baseline required", func(c *ApprovedCase) {
			c.ExistingMachine.OwnedRegistrationProbes = nil
		}, "owned_registration_probes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			em := *base.ExistingMachine
			em.OwnedTargets = append([]string(nil), base.ExistingMachine.OwnedTargets...)
			em.OwnedWindowTargets = append([]FileIdentity(nil), base.ExistingMachine.OwnedWindowTargets...)
			em.ProfilePaths = append([]string(nil), base.ExistingMachine.ProfilePaths...)
			em.PreservedPaths = append([]string(nil), base.ExistingMachine.PreservedPaths...)
			em.PreservedRegistration = append([]string(nil), base.ExistingMachine.PreservedRegistration...)
			em.OwnedRegistrationProbes = append([]string(nil), base.ExistingMachine.OwnedRegistrationProbes...)
			changed.ExistingMachine = &em
			changed.PersonalInstallPath = append([]string(nil), base.PersonalInstallPath...)
			changed.Actions = make([]ApprovedAction, len(base.Actions))
			for i, action := range base.Actions {
				changed.Actions[i] = ApprovedAction{Kind: action.Kind, Witnesses: append([]string(nil), action.Witnesses...)}
			}
			tc.change(&changed)
			if err := ValidateCase(changed); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	installOnly := validOwnerCase(t)
	installOnly.Actions = installOnly.Actions[:1]
	if err := ValidateCase(installOnly); err != nil {
		t.Fatalf("owner install-only case rejected: %v", err)
	}
}
