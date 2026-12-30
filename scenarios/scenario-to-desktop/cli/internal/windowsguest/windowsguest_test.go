package windowsguest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/windowsevidence"
)

type fakeHost struct {
	interactive  bool
	elevated     bool
	prompt       bool
	files        map[string]fakeFile
	personal     map[string]bool
	associations string
	recorder     func(RecorderRequest) error
	calls        []string
	disk         int64
	diskFn       func(root string) (int64, error)
	footprint    int64
	hostErr      error
	checkHosts   []string
	pathDigest   func([]string) (string, error)
	rootStates   map[string]OwnerPathObservation
	rootProbeErr error
}

type fakeFile struct {
	sha  string
	size int64
}

func (f *fakeHost) Platform() (string, string) { return "windows", "amd64" }
func (f *fakeHost) CheckHost(c ApprovedCase) error {
	return f.CheckOwnerHostPhase(c, OwnerRootPhasePreflight)
}

func (f *fakeHost) CheckOwnerHostPhase(c ApprovedCase, phase OwnerRootPhase) error {
	f.checkHosts = append(f.checkHosts, c.HostKind)
	if f.hostErr != nil {
		return f.hostErr
	}
	if c.HostKind == HostKindOwnerLaptop {
		return ValidateOwnerHostRootsForPhase(c, f, phase)
	}
	return nil
}

func (f *fakeHost) ObserveOwnerPath(path string) (OwnerPathObservation, error) {
	if f.rootProbeErr != nil {
		return OwnerPathObservation{}, f.rootProbeErr
	}
	if f.rootStates != nil {
		if obs, ok := f.rootStates[normalizeWindows(path)]; ok {
			return obs, nil
		}
	}
	return OwnerPathObservation{
		Exists: true, IsDir: !strings.HasSuffix(strings.ToLower(path), ".exe"), ParentExists: true,
	}, nil
}
func (f *fakeHost) PathSetDigest(paths []string) (string, error) {
	if f.pathDigest != nil {
		return f.pathDigest(paths)
	}
	return sha([]byte("paths:" + strings.Join(paths, "|"))), nil
}
func (f *fakeHost) Interactive() (bool, error) { return f.interactive, nil }
func (f *fakeHost) Elevated() (bool, error)    { return f.elevated, nil }
func (f *fakeHost) SecurityPromptVisible() (bool, error) {
	return f.prompt, nil
}
func (f *fakeHost) FileIdentity(path string) (string, int64, error) {
	file, ok := f.files[path]
	if !ok {
		return "", 0, fmt.Errorf("missing %s", path)
	}
	return file.sha, file.size, nil
}
func (f *fakeHost) PersonalInstallPresent(path string) (bool, error) {
	return f.personal[path], nil
}
func (f *fakeHost) DirectoryFootprint(string) (int64, error) { return f.footprint, nil }
func (f *fakeHost) DiskFree(root string) (int64, error) {
	if f.diskFn != nil {
		return f.diskFn(root)
	}
	return f.disk, nil
}
func (f *fakeHost) Associations([]string) (string, error) { return f.associations, nil }
func (f *fakeHost) RunRecorder(req RecorderRequest) error {
	f.calls = append(f.calls, req.Kind)
	if f.recorder != nil {
		return f.recorder(req)
	}
	return nil
}

type fakePrompter struct {
	deny  map[string]bool
	calls []string
}

func (p *fakePrompter) Confirm(action, scope, _ string) (bool, error) {
	p.calls = append(p.calls, action+":"+scope)
	return !p.deny[action+":"+scope], nil
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func requiredArtifacts(kind, instSHA, rollSHA string) []windowsevidence.Artifact {
	present := func(role, digest string, size int64) windowsevidence.Artifact {
		return windowsevidence.Artifact{Role: role, State: "present", SHA256: digest, Bytes: size}
	}
	switch kind {
	case "install":
		return []windowsevidence.Artifact{present("installer", instSHA, 15), present("application_executable", sha([]byte("app")), 3), present("saved_work", sha([]byte("work")), 4)}
	case "removal":
		return []windowsevidence.Artifact{{Role: "application_executable", State: "absent"}, present("unrelated_data", sha([]byte("kept")), 4)}
	case "restore":
		return []windowsevidence.Artifact{present("restore_source", rollSHA, 14), present("saved_work", sha([]byte("work")), 4)}
	case "update":
		return []windowsevidence.Artifact{present("update_artifact", sha([]byte("upd")), 3), present("application_executable", sha([]byte("app")), 3), present("saved_work", sha([]byte("work")), 4)}
	default:
		return []windowsevidence.Artifact{present("application_executable", sha([]byte("app")), 3), present("saved_work", sha([]byte("work")), 4)}
	}
}

func recorderPack(t *testing.T, req RecorderRequest, output, instSHA, rollSHA string, host *fakeHost) {
	t.Helper()
	video := []byte("mp4-video-" + req.Kind)
	videoPath := filepath.Join(output, "recordings", req.Kind+".mp4")
	if err := os.WriteFile(videoPath, video, 0o600); err != nil {
		t.Fatal(err)
	}
	host.files[videoPath] = fakeFile{sha: sha(video), size: int64(len(video))}
	required := windowsevidence.RequiredPhases(req.Kind)
	phases := make([]windowsevidence.Phase, 0, len(required))
	for i, id := range required {
		phases = append(phases, windowsevidence.Phase{ID: id, Label: id, StartedMs: int64(i * 1000)})
	}
	release := windowsevidence.Release{ID: req.ReleaseID, Version: req.ReleaseVersion}
	if req.Kind == "install" {
		release.ArtifactSHA256 = &instSHA
	}
	if req.Kind == "update" {
		if req.PriorVersion != "" {
			release.PriorVersion = req.PriorVersion
		} else {
			release.PriorVersion = "0.9.0"
		}
		updateSHA := sha([]byte("upd"))
		release.ArtifactSHA256 = &updateSHA
	}
	rec := windowsevidence.Recording{
		ID: "rec-" + req.Kind + "-1", Kind: req.Kind, Path: "recordings/" + req.Kind + ".mp4",
		SHA256: sha(video), Bytes: int64(len(video)), DurationMs: 5000, Width: 1280, Height: 720, FPS: 15,
		Continuous: true, MarkerTimeBasis: windowsevidence.MarkerTimeBasis,
		Release: release, Phases: phases, Artifacts: requiredArtifacts(req.Kind, instSHA, rollSHA),
	}
	if req.HostKind == HostKindOwnerLaptop {
		rec.CaptureMode = windowsevidence.OwnedWindowCaptureMode
		rec.MarkerTimeBasis = windowsevidence.OwnedWindowMarkerTimeBasis
		rec.ClipCount = 1
		if req.Kind == "install" {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []windowsevidence.Discontinuity{{
				AtMs: 1500, GapMs: 100, Reason: "target_switched",
				FromSHA256: instSHA, ToSHA256: sha([]byte("app")),
			}}
		}
	}
	pack := windowsevidence.Pack{
		SchemaVersion: windowsevidence.SchemaVersion, HostKind: req.HostKind, RunID: req.RunID, Scenario: req.Scenario,
		SyntheticProfile: req.Profile, Subject: req.GuestSubject, CaseSHA256: req.GuestCaseDigest,
		Consent:    windowsevidence.Consent{OptIn: true, SyntheticProfileAcknowledged: true, NoSecretsAttested: true, InteractiveSessionAttested: true, NoElevationAttested: true},
		OS:         windowsevidence.OSInfo{Family: "windows", Version: "11", Build: "22631", Architecture: "x64", Edition: "Pro"},
		Target:     GuestTarget,
		Producer:   windowsevidence.Producer{Tool: windowsevidence.RecorderToolID, Version: "1.0.0", FFmpeg: "x", FFprobe: "y"},
		Recordings: []windowsevidence.Recording{rec},
	}
	manifestPath := filepath.Join(output, "evidence.json")
	if existing, err := os.ReadFile(manifestPath); err == nil {
		var old windowsevidence.Pack
		if json.Unmarshal(existing, &old) == nil {
			pack.Recordings = append(old.Recordings, rec)
		}
	}
	raw, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// bindTempCaseRoots keeps the synthetic Windows case shape on Linux while
// binding the approved lab/data roots to the case-owned temporary directory on
// native Windows. Windows state and evidence are children of the approved data
// root, and all filesystem writes stay under the temporary directory.
func bindTempCaseRoots(dir string, c *ApprovedCase) string {
	if runtime.GOOS == "windows" {
		c.LabRoot = filepath.Join(dir, "lab")
		c.DataRoot = filepath.Join(c.LabRoot, "data")
		return filepath.Join(c.DataRoot, "state")
	}
	return filepath.Join(dir, "state")
}

func fixture(t *testing.T, actions []ApprovedAction) (string, string, *fakeHost) {
	t.Helper()
	dir := t.TempDir()
	inst, rollback := []byte("installer-bytes"), []byte("rollback-bytes")
	instSHA, rollSHA := sha(inst), sha(rollback)
	caseValue := ApprovedCase{
		SchemaVersion: CaseSchema, HostKind: HostKindDisposableLab, Scenario: "hello-desktop", RunID: "win-run-1", SyntheticProfile: "evidence-guest",
		Target: GuestTarget, ReleaseID: "hello-desktop-1.0.0", ReleaseVersion: "1.0.0",
		Subject: "guest-worker-1", Prerequisites: append([]string(nil), SupportedPrerequisites...),
		Installer:     FileIdentity{Path: `C:\Transfer\setup.exe`, SHA256: instSHA, Bytes: int64(len(inst))},
		RollbackImage: FileIdentity{Path: `C:\Transfer\rollback.img`, SHA256: rollSHA, Bytes: int64(len(rollback))},
		LabRoot:       `C:\Lab\run-1`, DataRoot: `C:\Lab\run-1\data`,
		PersonalInstallPath: []string{`C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe`},
		AssociationProbes:   []string{`HKCU\Software\Classes\.hello`},
		Actions:             actions,
	}
	stateDir := bindTempCaseRoots(dir, &caseValue)
	output := filepath.Join(stateDir, "evidence")
	if err := os.MkdirAll(filepath.Join(output, "recordings"), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(caseValue)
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
			caseValue.Installer.Path:     {sha: instSHA, size: int64(len(inst))},
			caseValue.RollbackImage.Path: {sha: rollSHA, size: int64(len(rollback))},
		},
		personal: map[string]bool{}, associations: sha([]byte("stable")), disk: 1000, footprint: 10,
	}
	host.recorder = func(req RecorderRequest) error {
		recorderPack(t, req, output, instSHA, rollSHA, host)
		return nil
	}
	return casePath, stateDir, host
}

func standardActions() []ApprovedAction {
	return []ApprovedAction{
		{Kind: "install", Witnesses: []string{`application_executable=C:\Lab\run-1\app.exe`, `saved_work=C:\Lab\run-1\work.txt`}},
		{Kind: "removal", Witnesses: []string{`application_executable=absent`, `unrelated_data=C:\Lab\run-1\keep.txt`}},
	}
}

func TestWindowsGuestRunsApprovedActionsWithConsentAndReceipts(t *testing.T) {
	actions := standardActions()[:1]
	casePath, stateDir, host := fixture(t, actions)
	prompter := &fakePrompter{}
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	outcome, err := Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir, Now: now}, false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if outcome.Status != "complete" || strings.Join(outcome.Completed, ",") != "install" {
		t.Fatalf("outcome = %#v", outcome)
	}
	if strings.Join(host.calls, ",") != "install" || len(prompter.calls) != 5 {
		t.Fatalf("calls = %v consent = %v", host.calls, prompter.calls)
	}
	if _, err := VerifyOnly(casePath, stateDir); err != nil {
		t.Fatalf("VerifyOnly() error = %v", err)
	}
	outcome, err = Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir, Now: now}, true)
	if err != nil || outcome.Status != "complete" || len(host.calls) != 1 {
		t.Fatalf("resume complete outcome=%#v err=%v calls=%v", outcome, err, host.calls)
	}
}

func TestWindowsGuestResumeSkipsCompletedActionsAndRunsRemaining(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions())
	prompter := &fakePrompter{}
	now := func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) }
	interrupted := false
	_, err := Run(casePath, Runtime{
		Host: host, Prompter: prompter, StateDir: stateDir, Now: now,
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
	outcome, err := Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir, Now: now}, true)
	if err != nil {
		t.Fatalf("resume error = %v", err)
	}
	if outcome.Status != "complete" || strings.Join(outcome.Completed, ",") != "install,removal" {
		t.Fatalf("outcome = %#v", outcome)
	}
	if strings.Join(host.calls, ",") != "install,removal" {
		t.Fatalf("recorder should not rerun install: %v", host.calls)
	}
	if _, err := VerifyOnly(casePath, stateDir); err != nil {
		t.Fatalf("VerifyOnly() error = %v", err)
	}
}

func TestWindowsGuestRefusals(t *testing.T) {
	installScopes := RequiredConsents["install"]
	for _, tc := range []struct {
		name    string
		mutate  func(*fakeHost, *fakePrompter)
		want    string
		consent int
		record  int
	}{
		{"security prompt", func(h *fakeHost, _ *fakePrompter) { h.prompt = true }, "security_prompt", 0, 0},
		{"elevated", func(h *fakeHost, _ *fakePrompter) { h.elevated = true }, "elevated", 0, 0},
		{"non-interactive", func(h *fakeHost, _ *fakePrompter) { h.interactive = false }, "non_interactive", 0, 0},
		{"personal install", func(h *fakeHost, _ *fakePrompter) {
			h.personal[`C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe`] = true
		}, "personal_install_present", 0, 0},
		{"installer changed", func(h *fakeHost, _ *fakePrompter) {
			h.files[`C:\Transfer\setup.exe`] = fakeFile{sha: sha([]byte("changed")), size: 15}
		}, "artifact_digest_mismatch", 0, 0},
		{"rollback changed", func(h *fakeHost, _ *fakePrompter) {
			h.files[`C:\Transfer\rollback.img`] = fakeFile{sha: sha([]byte("changed")), size: 14}
		}, "artifact_digest_mismatch", 0, 0},
		{"consent declined", func(_ *fakeHost, p *fakePrompter) { p.deny = map[string]bool{"install:" + installScopes[0]: true} }, "consent_", 1, 0},
		{"associations changed", func(h *fakeHost, _ *fakePrompter) {
			original := h.recorder
			h.recorder = func(req RecorderRequest) error {
				if err := original(req); err != nil {
					return err
				}
				h.associations = sha([]byte("changed"))
				return nil
			}
		}, "associations changed", 5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			casePath, stateDir, host := fixture(t, standardActions()[:1])
			prompter := &fakePrompter{}
			tc.mutate(host, prompter)
			_, err := Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir}, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if len(prompter.calls) != tc.consent || len(host.calls) != tc.record {
				t.Fatalf("consent = %v record = %v", prompter.calls, host.calls)
			}
		})
	}
}

func TestWindowsGuestRefusesTamperedState(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err != nil {
		t.Fatal(err)
	}
	tamper := filepath.Join(stateDir, "events.jsonl")
	raw, err := os.ReadFile(tamper)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tamper, append([]byte(nil), raw[:len(raw)-1]...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyOnly(casePath, stateDir); err == nil || !strings.Contains(err.Error(), "state does not match") {
		t.Fatalf("tamper err = %v", err)
	}
}

func TestCaseRefusesRestoreWithoutRollbackImageWitness(t *testing.T) {
	inst := []byte("installer-bytes")
	rollback := []byte("rollback-bytes")
	value := ApprovedCase{
		SchemaVersion: CaseSchema, HostKind: HostKindDisposableLab, Scenario: "hello-desktop", RunID: "win-run-1", SyntheticProfile: "evidence-guest",
		Target: GuestTarget, ReleaseID: "hello-desktop-1.0.0", ReleaseVersion: "1.0.0",
		Subject: "guest-worker-1", Prerequisites: append([]string(nil), SupportedPrerequisites...),
		Installer:     FileIdentity{Path: `C:\Transfer\setup.exe`, SHA256: sha(inst), Bytes: int64(len(inst))},
		RollbackImage: FileIdentity{Path: `C:\Transfer\rollback.img`, SHA256: sha(rollback), Bytes: int64(len(rollback))},
		LabRoot:       `C:\Lab\run-1`, DataRoot: `C:\Lab\run-1\data`,
		Actions: []ApprovedAction{
			{Kind: "install", Witnesses: []string{`application_executable=C:\Lab\run-1\app.exe`, `saved_work=C:\Lab\run-1\work.txt`}},
			{Kind: "restore", Witnesses: []string{`restore_source=C:\Transfer\other.img`, `saved_work=C:\Lab\run-1\work.txt`}},
		},
	}
	if err := ValidateCase(value); err == nil || !strings.Contains(err.Error(), "rollback image") {
		t.Fatalf("err = %v, want rollback refusal", err)
	}
}

func TestWindowsGuestExplicitRefusalCannotBecomeVerifiedProof(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	prompter := &fakePrompter{deny: map[string]bool{"install:" + RequiredConsents["install"][0]: true}}
	if _, err := Run(casePath, Runtime{Host: host, Prompter: prompter, StateDir: stateDir}, false); err == nil {
		t.Fatal("declined consent did not refuse the action")
	}
	if _, err := VerifyAttended(context.Background(), casePath, shaFile(t, casePath), stateDir, "guest-worker-1", testVerifier()); err == nil || !strings.Contains(err.Error(), "not complete") {
		t.Fatalf("explicitly refused state error = %v, want not complete", err)
	}
	// Forging only the state document cannot hide the refusal event chain.
	statePath := filepath.Join(stateDir, "state.json")
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state State
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	state.Status = "complete"
	state.Completed = []string{"install"}
	forged, _ := json.Marshal(state)
	if err := os.WriteFile(statePath, forged, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyOnly(casePath, stateDir); err == nil || !strings.Contains(err.Error(), "state fields do not match") {
		t.Fatalf("forged state error = %v", err)
	}
}

func shaFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha(raw)
}

func testVerifier() windowsevidence.Verifier {
	return windowsevidence.Verifier{Inspect: func(context.Context, string) (windowsevidence.MediaInspection, error) {
		return windowsevidence.MediaInspection{Container: "mov,mp4", Codec: "h264", Width: 1280, Height: 720, FrameRate: "15/1", FrameCount: 75, DurationMs: 5000, UsefulFrame: true}, nil
	}}
}

func TestWindowsGuestVerifyOnlyBindsRecordingIdentity(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	if _, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyAttended(context.Background(), casePath, shaFile(t, casePath), stateDir, "guest-worker-1", testVerifier()); err != nil {
		t.Fatalf("valid attended proof rejected: %v", err)
	}
	manifestPath := filepath.Join(stateDir, "evidence", "evidence.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var pack windowsevidence.Pack
	if err := json.Unmarshal(raw, &pack); err != nil {
		t.Fatal(err)
	}
	pack.Recordings[0].ID = "rec-substituted-1"
	changed, _ := json.Marshal(pack)
	if err := os.WriteFile(manifestPath, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyOnly(casePath, stateDir); err == nil || !strings.Contains(err.Error(), "receipt does not match") {
		t.Fatalf("substituted recording identity error = %v", err)
	}
	if _, err := VerifyAttended(context.Background(), casePath, shaFile(t, casePath), stateDir, "guest-worker-1", testVerifier()); err == nil {
		t.Fatal("substituted recording identity was accepted by attended verification")
	}
}

func TestCaseRejectsDuplicateKeysAndMachineRegistryScope(t *testing.T) {
	casePath, _, _ := fixture(t, standardActions()[:1])
	raw, err := os.ReadFile(casePath)
	if err != nil {
		t.Fatal(err)
	}
	dup := append([]byte(`"subject":"guest-worker-1",`), raw[1:]...)
	dup = append([]byte("{"), dup...)
	if _, err := DecodeCase(dup); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate case keys error = %v", err)
	}
	value, err := DecodeCase(raw)
	if err != nil {
		t.Fatal(err)
	}
	value.AssociationProbes = []string{`HKLM\Software\Classes\.hello`}
	if err := ValidateCase(value); err == nil || !strings.Contains(err.Error(), "per-user HKCU") {
		t.Fatalf("machine registry probe error = %v", err)
	}
}
