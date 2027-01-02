package windowslifecycle

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scenario-to-desktop/cli/internal/windowsguest"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/windowsevidence"
)

func newOwnerFixture(t *testing.T, overrides ...[]windowsguest.ApprovedAction) fixture {
	t.Helper()
	root := t.TempDir()
	inst, rollback, source, baseline := []byte("installer-bytes"), []byte("rollback-bytes"), []byte("old-app"), []byte("baseline")
	instSHA, rollSHA, sourceSHA, baselineSHA := sha(inst), sha(rollback), sha(source), sha(baseline)
	oldTarget := `C:\Users\owner\AppData\Local\Programs\VrooliOld`
	newTarget := `C:\Users\owner\AppData\Local\Programs\Vrooli`
	priorDigest := sha([]byte("prior-installer"))
	actions := []windowsguest.ApprovedAction{
		{Kind: "install", Witnesses: []string{`installer=C:\Transfer\setup.exe`, `application_executable=` + newTarget + `\Vrooli.exe`, `saved_work=C:\Users\owner\AppData\Local\Vrooli\profile\work.txt`}},
		{Kind: "update", Witnesses: []string{`update_artifact=C:\Transfer\update.exe`, `application_executable=` + newTarget + `\Vrooli.exe`, `saved_work=C:\Users\owner\AppData\Local\Vrooli\profile\work.txt`}},
	}
	if len(overrides) > 0 {
		actions = overrides[0]
	}
	c := windowsguest.ApprovedCase{
		SchemaVersion: windowsguest.CaseSchema, HostKind: windowsguest.HostKindOwnerLaptop,
		Scenario: "hello-desktop", RunID: "owner-run-1", SyntheticProfile: "disposable-synthetic",
		Target: windowsguest.GuestTarget, ReleaseID: "hello-desktop-1.1.0", ReleaseVersion: "1.1.0", PriorVersion: "1.0.0",
		Subject: "owner-laptop-1", Prerequisites: append([]string(nil), windowsguest.OwnerLaptopPrerequisites...),
		Installer:     windowsguest.FileIdentity{Path: `C:\Transfer\setup.exe`, SHA256: instSHA, Bytes: int64(len(inst))},
		RollbackImage: windowsguest.FileIdentity{Path: `C:\Transfer\rollback.img`, SHA256: rollSHA, Bytes: int64(len(rollback))},
		LabRoot:       `C:\Users\owner\AppData\Local\VrooliEvidence\run-1`, DataRoot: `C:\Users\owner\AppData\Local\VrooliEvidence\run-1\data`,
		PersonalInstallPath: []string{`C:\VrooliSentinels\personal-exclusion-sentinel`},
		AssociationProbes:   []string{`HKCU\Software\Classes\.vrooli`},
		ExistingMachine: &windowsguest.ExistingMachine{
			Scope:                windowsguest.ExistingMachineScope,
			SourceApp:            windowsguest.FileIdentity{Path: oldTarget + `\Vrooli.exe`, SHA256: sourceSHA, Bytes: int64(len(source))},
			PriorInstallerDigest: priorDigest,
			RecoverableBaseline:  windowsguest.FileIdentity{Path: `C:\Users\owner\AppData\Local\Vrooli\baseline\vrooli.zip`, SHA256: baselineSHA, Bytes: int64(len(baseline))},
			OwnedTargets:         []string{oldTarget, newTarget},
			OwnedWindowTargets: []windowsguest.FileIdentity{
				{Path: `C:\Transfer\setup.exe`, SHA256: instSHA, Bytes: int64(len(inst))},
				{Path: newTarget + `\Vrooli.exe`, SHA256: sha([]byte("app")), Bytes: 3},
			},
			AppProfilePaths:         []string{`C:\Users\owner\AppData\Local\Vrooli\profile`},
			ProfilePaths:            []string{`C:\Users\owner\AppData\Local\VrooliSentinels\profile-protected`},
			PreservedPaths:          []string{`C:\Users\owner\AppData\Local\VrooliSentinels\outside-protected.dat`},
			PreservedRegistration:   []string{`HKLM\Software\Vendor\Unrelated`},
			OwnedRegistrationProbes: []string{`HKLM\Software\Vrooli`},
			PriorAllUsersInstall:    true,
		},
		Actions: actions,
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	casePath := filepath.Join(root, "case.json")
	if err := os.WriteFile(casePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	caseValue, _, caseSHA, err := windowsguest.LoadCase(casePath)
	if err != nil {
		t.Fatalf("LoadCase() error = %v", err)
	}
	stateDir := filepath.Join(root, "state")
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	writer, _, err := windowsguest.OpenWriter(stateDir, caseValue, caseSHA, now, false)
	if err != nil {
		t.Fatal(err)
	}
	assoc := sha([]byte("assoc"))
	preserved := sha([]byte("preserved"))
	ownedReg := sha([]byte("owned-reg"))
	if err := writer.Append(windowsguest.EventPreflight, "", "", "preflight", &windowsguest.Receipt{
		Kind: "preflight", HostKind: c.HostKind, CaseSHA256: caseSHA, AssociationsDigest: assoc,
		PreservedDigest: preserved, OwnedTargetsDigest: sha([]byte("owned-before")), OwnedRegistrationDigest: ownedReg,
		SourceAppSHA256: sourceSHA, BaselineSHA256: baselineSHA, PriorInstallerSHA256: priorDigest,
	}); err != nil {
		t.Fatal(err)
	}
	evidenceDir := filepath.Join(stateDir, "evidence")
	if err := os.MkdirAll(filepath.Join(evidenceDir, "recordings"), 0o700); err != nil {
		t.Fatal(err)
	}
	var recordings []windowsevidence.Recording
	for _, action := range actions {
		for _, scope := range windowsguest.RequiredConsents[action.Kind] {
			if err := writer.Append(windowsguest.EventConsent, action.Kind, scope, "", &windowsguest.Receipt{
				Kind: "consent", HostKind: c.HostKind, Action: action.Kind, Scope: scope, CaseSHA256: caseSHA,
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Append(windowsguest.EventActionStarted, action.Kind, "", "", nil); err != nil {
			t.Fatal(err)
		}
		video := []byte("mp4-" + action.Kind)
		rel := "recordings/" + action.Kind + ".mp4"
		if err := os.WriteFile(filepath.Join(evidenceDir, filepath.FromSlash(rel)), video, 0o600); err != nil {
			t.Fatal(err)
		}
		rec := windowsevidence.Recording{
			ID: "rec-" + action.Kind + "-1", Kind: action.Kind, Path: rel,
			SHA256: sha(video), Bytes: int64(len(video)), DurationMs: 5000, Width: 1280, Height: 720, FPS: 15,
			Continuous: true, MarkerTimeBasis: windowsevidence.OwnedWindowMarkerTimeBasis,
			CaptureMode: windowsevidence.OwnedWindowCaptureMode, ClipCount: 1,
			Release:   windowsevidence.Release{ID: c.ReleaseID, Version: c.ReleaseVersion},
			Artifacts: requiredArtifacts(action.Kind, instSHA, rollSHA),
		}
		if action.Kind == "install" {
			rec.Release.ArtifactSHA256 = &instSHA
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []windowsevidence.Discontinuity{{
				AtMs: 1500, GapMs: 100, Reason: "target_switched",
				FromSHA256: instSHA, ToSHA256: sha([]byte("app")),
			}}
		}
		if action.Kind == "update" {
			updateSHA := sha([]byte("upd"))
			rec.Release.ArtifactSHA256 = &updateSHA
			rec.Release.PriorVersion = c.PriorVersion
		}
		for i, id := range windowsevidence.RequiredPhases(action.Kind) {
			rec.Phases = append(rec.Phases, windowsevidence.Phase{ID: id, Label: id, StartedMs: int64(i * 1000)})
		}
		recordings = append(recordings, rec)
		if err := writer.Append(windowsguest.EventActionCompleted, action.Kind, "", "", &windowsguest.Receipt{
			Kind: "recording", HostKind: c.HostKind, RecordingID: rec.ID, Action: action.Kind,
			SHA256: sha(video), Bytes: int64(len(video)), DurationMs: 5000, Width: 1280, Height: 720,
			AssociationsDigest: assoc, PreservedDigest: preserved,
			OwnedTargetsDigest: sha([]byte("owned-after-" + action.Kind)), OwnedRegistrationDigest: ownedReg,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Append(windowsguest.EventComplete, "", "", "complete", &windowsguest.Receipt{
		Kind: "case", HostKind: c.HostKind, CaseSHA256: caseSHA,
	}); err != nil {
		t.Fatal(err)
	}
	pack := windowsevidence.Pack{
		SchemaVersion: windowsevidence.SchemaVersion, HostKind: c.HostKind, RunID: c.RunID, Scenario: c.Scenario,
		SyntheticProfile: c.SyntheticProfile, Subject: c.Subject, CaseSHA256: caseSHA,
		Consent:    windowsevidence.Consent{OptIn: true, SyntheticProfileAcknowledged: true, NoSecretsAttested: true, InteractiveSessionAttested: true, NoElevationAttested: true},
		OS:         windowsevidence.OSInfo{Family: "windows", Version: "11", Build: "22631", Architecture: "x64", Edition: "Pro"},
		Target:     windowsguest.GuestTarget,
		Producer:   windowsevidence.Producer{Tool: windowsguest.RecorderToolID, Version: "1.0.0", FFmpeg: "x", FFprobe: "y"},
		Recordings: recordings,
	}
	manifest, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evidenceDir, "evidence.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{
		os: "windows", arch: "amd64",
		files: map[string]fakeFile{
			c.Installer.Path:                           {sha: instSHA, size: int64(len(inst))},
			c.RollbackImage.Path:                       {sha: rollSHA, size: int64(len(rollback))},
			c.ExistingMachine.SourceApp.Path:           {sha: sourceSHA, size: int64(len(source))},
			c.ExistingMachine.RecoverableBaseline.Path: {sha: baselineSHA, size: int64(len(baseline))},
		},
	}
	verifier := windowsevidence.Verifier{Inspect: func(context.Context, string) (windowsevidence.MediaInspection, error) {
		return windowsevidence.MediaInspection{Container: "mov,mp4", Codec: "h264", Width: 1280, Height: 720, FrameRate: "15/1", FrameCount: 75, DurationMs: 5000, UsefulFrame: true}, nil
	}}
	return fixture{
		casePath: casePath, caseSHA: caseSHA, stateDir: stateDir,
		output: filepath.Join(root, "owner-lifecycle.tar.gz"), host: host, verifier: verifier,
	}
}

func TestLifecycleQualifyOwnerLaptopProducesDistinctExistingMachineProof(t *testing.T) {
	f := newOwnerFixture(t)
	req := f.request()
	c, _, _, err := windowsguest.LoadCase(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	req.RunID = c.RunID
	req.InstallerDigest = c.Installer.SHA256
	req.GuestSubject = c.Subject
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	outcome, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier, Now: func() time.Time { return now }}, req)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if outcome.HostKind != windowsguest.HostKindOwnerLaptop || outcome.OwnerResult == nil || !outcome.OwnerResult.Valid() {
		t.Fatalf("owner outcome = %#v", outcome)
	}
	raw, err := os.ReadFile(f.output)
	if err != nil {
		t.Fatal(err)
	}
	result, assertion, err := DecodeOwnerBundle(raw)
	if err != nil {
		t.Fatalf("DecodeOwnerBundle() error = %v", err)
	}
	if result.Authority != OwnerAuthority || result.ProofAuthority || result.CleanInstallProof || !result.Valid() {
		t.Fatalf("owner result = %#v", result)
	}
	if assertion.DisposableWorker || assertion.CleanInstallProof || !assertion.ValidFor(sha(rawResultMember(t, raw, OwnerBundleResultMember))) {
		t.Fatalf("owner assertion = %#v", assertion)
	}
	// The Bridge disposable-lab contract must never accept the owner proof.
	if _, _, err := jobcase.DecodeLifecycleBundle(raw); err == nil {
		t.Fatal("owner-laptop bundle was accepted by the disposable Bridge decoder")
	}
	if _, _, err := DecodeBundle(raw); err == nil {
		t.Fatal("owner-laptop bundle was accepted by the disposable CLI decoder")
	}

	changed := req
	changed.Output = filepath.Join(t.TempDir(), "changed.tar.gz")
	changed.InstallerDigest = "sha256:" + strings.Repeat("f", 64)
	if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, changed); err == nil ||
		!strings.Contains(err.Error(), "do not match the immutable owner-laptop guest case") {
		t.Fatalf("changed installer digest error = %v", err)
	}
}

func TestLifecycleQualifyOwnerLaptopInstallOnlyProducesDistinctOwnerProof(t *testing.T) {
	newTarget := `C:\Users\owner\AppData\Local\Programs\Vrooli`
	actions := []windowsguest.ApprovedAction{{
		Kind: "install",
		Witnesses: []string{
			`installer=C:\Transfer\setup.exe`,
			`application_executable=` + newTarget + `\Vrooli.exe`,
			`saved_work=C:\Users\owner\AppData\Local\Vrooli\profile\work.txt`,
		},
	}}
	f := newOwnerFixture(t, actions)
	req := f.request()
	c, _, _, err := windowsguest.LoadCase(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	req.RunID = c.RunID
	req.InstallerDigest = c.Installer.SHA256
	req.GuestSubject = c.Subject
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	outcome, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier, Now: func() time.Time { return now }}, req)
	if err != nil {
		t.Fatalf("install-only Run() error = %v", err)
	}
	if outcome.OwnerResult == nil || !outcome.OwnerResult.Valid() || len(outcome.OwnerResult.Phases) != 1 || outcome.OwnerResult.Phases[0].Phase != "install" {
		t.Fatalf("install-only owner outcome = %#v", outcome.OwnerResult)
	}
	raw, err := os.ReadFile(f.output)
	if err != nil {
		t.Fatal(err)
	}
	result, assertion, err := DecodeOwnerBundle(raw)
	if err != nil || !result.Valid() || result.CleanInstallProof || assertion.DisposableWorker || assertion.CleanInstallProof {
		t.Fatalf("install-only owner bundle result=%#v assertion=%#v err=%v", result, assertion, err)
	}
}

func TestLifecycleQualifyOwnerLaptopRefusesUnprovenCapture(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*windowsguest.ApprovedCase, *windowsevidence.Pack)
		want   string
	}{
		{"generic desktop media", func(_ *windowsguest.ApprovedCase, pack *windowsevidence.Pack) {
			rec := &pack.Recordings[0]
			rec.CaptureMode = ""
			rec.ClipCount = 0
			rec.Continuous = true
			rec.MarkerTimeBasis = windowsevidence.MarkerTimeBasis
			rec.Discontinuities = nil
		}, "capture_mode"},
		{"unbound application digest", func(_ *windowsguest.ApprovedCase, pack *windowsevidence.Pack) {
			rec := &pack.Recordings[0]
			for i := range rec.Artifacts {
				if rec.Artifacts[i].Role == "application_executable" {
					rec.Artifacts[i].SHA256 = sha([]byte("unapproved-app"))
				}
			}
		}, "absent from approved"},
		{"unbound discontinuity digest", func(c *windowsguest.ApprovedCase, pack *windowsevidence.Pack) {
			rec := &pack.Recordings[0]
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []windowsevidence.Discontinuity{{
				AtMs: 1500, GapMs: 100, Reason: "target_switched",
				FromSHA256: c.ExistingMachine.OwnedWindowTargets[0].SHA256,
				ToSHA256:   sha([]byte("unapproved-target")),
			}}
		}, "absent from approved"},
		{"installer mismatch", func(_ *windowsguest.ApprovedCase, pack *windowsevidence.Pack) {
			rec := &pack.Recordings[0]
			other := sha([]byte("unapproved-installer"))
			rec.Release.ArtifactSHA256 = &other
			for i := range rec.Artifacts {
				if rec.Artifacts[i].Role == "installer" {
					rec.Artifacts[i].SHA256 = other
				}
			}
		}, "installer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnerFixture(t)
			c, _, _, err := windowsguest.LoadCase(f.casePath)
			if err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(f.stateDir, "evidence", "evidence.json")
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var pack windowsevidence.Pack
			if err := json.Unmarshal(raw, &pack); err != nil {
				t.Fatal(err)
			}
			tc.mutate(&c, &pack)
			updated, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifestPath, updated, 0o600); err != nil {
				t.Fatal(err)
			}
			req := f.request()
			req.RunID = c.RunID
			req.InstallerDigest = c.Installer.SHA256
			req.GuestSubject = c.Subject
			req.Output = filepath.Join(t.TempDir(), "owner.tar.gz")
			if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Run() error = %v, want %q", err, tc.want)
			}
			if _, statErr := os.Lstat(req.Output); !os.IsNotExist(statErr) {
				t.Fatalf("refused owner qualification created output: %v", statErr)
			}
		})
	}
}

func rawResultMember(t *testing.T, raw []byte, member string) []byte {
	t.Helper()
	members := bundleMembers(t, raw)
	data, ok := members[member]
	if !ok {
		t.Fatalf("missing bundle member %q", member)
	}
	return data
}
