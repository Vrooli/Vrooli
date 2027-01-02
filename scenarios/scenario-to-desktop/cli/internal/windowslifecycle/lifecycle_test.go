package windowslifecycle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scenario-to-desktop/cli/internal/windowsguest"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/windowsevidence"
)

type fakeHost struct {
	os, arch string
	files    map[string]fakeFile
}

type fakeFile struct {
	sha  string
	size int64
}

func (f *fakeHost) Platform() (string, string) { return f.os, f.arch }
func (f *fakeHost) FileIdentity(path string) (string, int64, error) {
	file, ok := f.files[path]
	if !ok {
		return "", 0, fmt.Errorf("missing %s", path)
	}
	return file.sha, file.size, nil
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
		return []windowsevidence.Artifact{present("restore_source", rollSHA, 14), present("saved_work", rollSHA, 14)}
	default:
		return []windowsevidence.Artifact{present("update_artifact", sha([]byte("upd")), 3), present("application_executable", sha([]byte("app")), 3), present("saved_work", sha([]byte("work")), 4)}
	}
}

type fixture struct {
	casePath, caseSHA, stateDir, output string
	host                                *fakeHost
	verifier                            windowsevidence.Verifier
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	inst, rollback := []byte("installer-bytes"), []byte("rollback-bytes")
	instSHA, rollSHA := sha(inst), sha(rollback)
	actions := []windowsguest.ApprovedAction{
		{Kind: "install", Witnesses: []string{`application_executable=C:\Lab\run-1\app.exe`, `saved_work=C:\Lab\run-1\work.txt`}},
		{Kind: "update", Witnesses: []string{`update_artifact=C:\Transfer\update.exe`, `application_executable=C:\Lab\run-1\app.exe`, `saved_work=C:\Lab\run-1\work.txt`}},
		{Kind: "restore", Witnesses: []string{`restore_source=C:\Transfer\rollback.img`, `saved_work=C:\Lab\run-1\work.txt`}},
		{Kind: "removal", Witnesses: []string{`application_executable=absent`, `unrelated_data=C:\Lab\run-1\keep.txt`}},
	}
	c := windowsguest.ApprovedCase{
		SchemaVersion: windowsguest.CaseSchema, HostKind: windowsguest.HostKindDisposableLab,
		Scenario: "hello-desktop", RunID: "lab-run-1",
		SyntheticProfile: "disposable-synthetic", Target: windowsguest.GuestTarget,
		ReleaseID: "hello-desktop-1.1.0", ReleaseVersion: "1.1.0", PriorVersion: "1.0.0",
		Subject: "guest-worker-1", Prerequisites: append([]string(nil), windowsguest.SupportedPrerequisites...),
		Installer:     windowsguest.FileIdentity{Path: `C:\Transfer\setup.exe`, SHA256: instSHA, Bytes: int64(len(inst))},
		RollbackImage: windowsguest.FileIdentity{Path: `C:\Transfer\rollback.img`, SHA256: rollSHA, Bytes: int64(len(rollback))},
		LabRoot:       `C:\Lab\run-1`, DataRoot: `C:\Lab\run-1\data`,
		PersonalInstallPath: []string{`C:\Users\guest\AppData\Local\Programs\Hello\Hello.exe`},
		AssociationProbes:   []string{`HKCU\Software\Classes\.hello`},
		Actions:             actions,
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
	if err := writer.Append(windowsguest.EventPreflight, "", "", "preflight", &windowsguest.Receipt{Kind: "preflight", HostKind: c.HostKind, CaseSHA256: caseSHA, AssociationsDigest: sha([]byte("assoc"))}); err != nil {
		t.Fatal(err)
	}
	evidenceDir := filepath.Join(stateDir, "evidence")
	if err := os.MkdirAll(filepath.Join(evidenceDir, "recordings"), 0o700); err != nil {
		t.Fatal(err)
	}
	var recordings []windowsevidence.Recording
	for _, action := range actions {
		for _, scope := range windowsguest.RequiredConsents[action.Kind] {
			if err := writer.Append(windowsguest.EventConsent, action.Kind, scope, "", &windowsguest.Receipt{Kind: "consent", HostKind: c.HostKind, Action: action.Kind, Scope: scope, CaseSHA256: caseSHA}); err != nil {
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
			Continuous: true, MarkerTimeBasis: windowsevidence.MarkerTimeBasis,
			Release:   windowsevidence.Release{ID: c.ReleaseID, Version: c.ReleaseVersion},
			Artifacts: requiredArtifacts(action.Kind, instSHA, rollSHA),
		}
		if action.Kind == "install" {
			rec.Release.ArtifactSHA256 = &instSHA
		}
		if action.Kind == "update" {
			updateSHA := sha([]byte("upd"))
			rec.Release.ArtifactSHA256 = &updateSHA
			rec.Release.PriorVersion = c.PriorVersion
		}
		required := windowsevidence.RequiredPhases(action.Kind)
		for i, id := range required {
			rec.Phases = append(rec.Phases, windowsevidence.Phase{ID: id, Label: id, StartedMs: int64(i * 1000)})
		}
		recordings = append(recordings, rec)
		if err := writer.Append(windowsguest.EventActionCompleted, action.Kind, "", "", &windowsguest.Receipt{
			Kind: "recording", HostKind: c.HostKind, RecordingID: rec.ID, Action: action.Kind, SHA256: sha(video), Bytes: int64(len(video)),
			DurationMs: 5000, Width: 1280, Height: 720, AssociationsDigest: sha([]byte("assoc")),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Append(windowsguest.EventComplete, "", "", "complete", &windowsguest.Receipt{Kind: "case", HostKind: c.HostKind, CaseSHA256: caseSHA}); err != nil {
		t.Fatal(err)
	}
	pack := windowsevidence.Pack{
		SchemaVersion: windowsevidence.SchemaVersion, RunID: c.RunID, Scenario: c.Scenario,
		SyntheticProfile: c.SyntheticProfile, Subject: c.Subject, CaseSHA256: caseSHA,
		Consent:    windowsevidence.Consent{OptIn: true, SyntheticProfileAcknowledged: true, NoSecretsAttested: true, InteractiveSessionAttested: true, NoElevationAttested: true},
		OS:         windowsevidence.OSInfo{Family: "windows", Version: "11", Build: "22631", Architecture: "x64", Edition: "Pro"},
		Target:     windowsguest.GuestTarget,
		Producer:   windowsevidence.Producer{Tool: windowsevidence.RecorderToolID, Version: "1.0.0", FFmpeg: "x", FFprobe: "y"},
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
			c.Installer.Path:     {sha: instSHA, size: int64(len(inst))},
			c.RollbackImage.Path: {sha: rollSHA, size: int64(len(rollback))},
		},
	}
	verifier := windowsevidence.Verifier{Inspect: func(context.Context, string) (windowsevidence.MediaInspection, error) {
		return windowsevidence.MediaInspection{Container: "mov,mp4", Codec: "h264", Width: 1280, Height: 720, FrameRate: "15/1", FrameCount: 75, DurationMs: 5000, UsefulFrame: true}, nil
	}}
	return fixture{
		casePath: casePath, caseSHA: caseSHA, stateDir: stateDir,
		output: filepath.Join(root, "lifecycle.tar.gz"), host: host, verifier: verifier,
	}
}

func (f fixture) request() Request {
	return Request{
		Installer: `C:/Transfer/setup.exe`, InstallerDigest: "sha256:" + strings.Repeat("a", 64),
		Scenario: "hello-desktop", RunID: "lab-run-1", SyntheticProfile: "disposable-synthetic",
		Output: f.output, GuestCase: f.casePath, GuestCaseDigest: f.caseSHA,
		GuestEvidence: f.stateDir, GuestSubject: "guest-worker-1",
	}
}

func TestLifecycleQualifyValidatesAttendedEvidenceAndWritesBundle(t *testing.T) {
	f := newFixture(t)
	req := f.request()
	// Reviewed installer digest must match the immutable case.
	c, _, _, err := windowsguest.LoadCase(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	req.InstallerDigest = c.Installer.SHA256
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	outcome, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier, Now: func() time.Time { return now }}, req)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if outcome.ExitCode != 0 || outcome.Result.Status != "passed" {
		t.Fatalf("outcome = %#v", outcome)
	}
	raw, err := os.ReadFile(f.output)
	if err != nil {
		t.Fatal(err)
	}
	result, assertion, err := DecodeBundle(raw)
	if err != nil {
		t.Fatalf("DecodeBundle() error = %v", err)
	}
	if result.Status != "passed" || len(result.Phases) != 5 || !strings.HasPrefix(assertion.ResultDigest, "sha256:") {
		t.Fatalf("result = %#v assertion = %#v", result, assertion)
	}
}

func TestLifecycleQualifyRefusesInstallerDigestAloneAndInvalidProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*fixture, *Request)
		want   string
	}{
		{"installer path and digest alone", func(_ *fixture, r *Request) {
			r.GuestCase, r.GuestCaseDigest, r.GuestEvidence, r.GuestSubject = "", "", "", ""
		}, "installer path and digest alone"},
		{"missing case", func(_ *fixture, r *Request) { r.GuestCase = filepath.Join(t.TempDir(), "absent.json") }, "read approved case"},
		{"wrong case digest", func(_ *fixture, r *Request) { r.GuestCaseDigest = "sha256:" + strings.Repeat("b", 64) }, "case digest does not match"},
		{"wrong subject", func(_ *fixture, r *Request) { r.GuestSubject = "other-worker" }, "subject does not match"},
		{"swapped installer path", func(_ *fixture, r *Request) { r.Installer = `C:/Transfer/other.exe` }, "do not match the immutable"},
		{"swapped installer digest", func(_ *fixture, r *Request) { r.InstallerDigest = "sha256:" + strings.Repeat("b", 64) }, "do not match the immutable"},
		{"missing evidence directory", func(_ *fixture, r *Request) { r.GuestEvidence = filepath.Join(t.TempDir(), "missing") }, "nothing to resume"},
		{"output aliases case", func(f *fixture, r *Request) { r.Output = f.casePath }, "new file"},
		{"non-native host", func(f *fixture, _ *Request) { f.host.os = "linux" }, "native windows/amd64"},
		{"bad media", func(f *fixture, _ *Request) {
			f.verifier.Inspect = func(context.Context, string) (windowsevidence.MediaInspection, error) {
				return windowsevidence.MediaInspection{Container: "mov,mp4", Width: 1280, Height: 720, DurationMs: 5000, UsefulFrame: false}, nil
			}
		}, "useful application frames"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			c, _, _, err := windowsguest.LoadCase(f.casePath)
			if err != nil {
				t.Fatal(err)
			}
			req := f.request()
			req.InstallerDigest = c.Installer.SHA256
			tc.mutate(&f, &req)
			if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if _, statErr := os.Lstat(f.output); !os.IsNotExist(statErr) {
				t.Fatalf("refusal created output, stat = %v", statErr)
			}
		})
	}
}

func TestLifecycleQualifyRefusesDuplicateOrSameVersionOrAmbiguousCase(t *testing.T) {
	f := newFixture(t)
	raw, err := os.ReadFile(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	var base windowsguest.ApprovedCase
	if err := json.Unmarshal(raw, &base); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(*windowsguest.ApprovedCase)
		want   string
	}{
		{"same version update", func(c *windowsguest.ApprovedCase) { c.PriorVersion = c.ReleaseVersion }, "distinct prior_version"},
		{"identical installer and rollback", func(c *windowsguest.ApprovedCase) { c.RollbackImage.SHA256 = c.Installer.SHA256 }, "distinct identities"},
		{"missing prerequisite", func(c *windowsguest.ApprovedCase) { c.Prerequisites = []string{"owner_license"} }, "exact supported owner prerequisites"},
		{"personal profile", func(c *windowsguest.ApprovedCase) { c.SyntheticProfile = "default" }, "private synthetic lab profile"},
		{"unsupported update witness", func(c *windowsguest.ApprovedCase) {
			c.Actions[1].Witnesses[0] = `update_artifact=C:\Transfer\..\evil.exe`
		}, "path traversal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			changed.Actions = append([]windowsguest.ApprovedAction(nil), base.Actions...)
			tc.change(&changed)
			data, _ := json.Marshal(changed)
			casePath := filepath.Join(t.TempDir(), "bad-case.json")
			if err := os.WriteFile(casePath, data, 0o600); err != nil {
				t.Fatal(err)
			}
			req := f.request()
			req.InstallerDigest = base.Installer.SHA256
			req.GuestCase = casePath
			req.GuestCaseDigest = sha(data)
			if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, req); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLifecycleQualifyRejectsIncompleteOrTamperedEvidence(t *testing.T) {
	f := newFixture(t)
	req := f.request()
	c, _, _, err := windowsguest.LoadCase(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	req.InstallerDigest = c.Installer.SHA256
	// Remove the complete event so the durable chain is incomplete/invalid.
	eventsPath := filepath.Join(f.stateDir, "events.jsonl")
	raw, err := os.ReadFile(eventsPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if err := os.WriteFile(eventsPath, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, req); err == nil {
		t.Fatal("tampered/incomplete evidence must be rejected")
	}
}

func validRequestForFixture(t *testing.T, f fixture) Request {
	t.Helper()
	c, _, _, err := windowsguest.LoadCase(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	req := f.request()
	req.InstallerDigest = c.Installer.SHA256
	return req
}

func finishedFixtureBundle(t *testing.T, f fixture) []byte {
	t.Helper()
	req := validRequestForFixture(t, f)
	if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier, Now: func() time.Time {
		return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	}}, req); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	raw, err := os.ReadFile(f.output)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func bundleMembers(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	expanded, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(bytes.NewReader(expanded))
	members := map[string][]byte{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		members[header.Name] = data
	}
	return members
}

type testMember struct {
	name string
	data []byte
}

func buildBundle(t *testing.T, members []testMember) []byte {
	t.Helper()
	var expanded bytes.Buffer
	archive := tar.NewWriter(&expanded)
	for _, member := range members {
		if err := archive.WriteHeader(&tar.Header{Name: member.name, Mode: 0o600, Size: int64(len(member.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(member.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(expanded.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return compressed.Bytes()
}

func TestLifecycleQualifyCrossOwnerControllerCompatibility(t *testing.T) {
	f := newFixture(t)
	raw := finishedFixtureBundle(t, f)
	req := validRequestForFixture(t, f)
	c, _, caseSHA, err := windowsguest.LoadCase(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	job := jobcase.Job{
		NodeID: "win-trial", EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)),
		OS: "windows", Arch: "amd64", RequestID: "lifecycle-1",
		Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify, TimeoutSeconds: 300,
		Args: []string{
			"--installer", req.Installer, "--installer-digest", req.InstallerDigest,
			"--scenario", req.Scenario, "--run-id", req.RunID, "--synthetic-profile", req.SyntheticProfile,
			"--guest-case", req.GuestCase, "--guest-case-digest", req.GuestCaseDigest,
			"--guest-evidence", req.GuestEvidence, "--guest-subject", req.GuestSubject,
		},
	}
	result, assertion, err := jobcase.DecodeLifecycleBundle(raw)
	if err != nil {
		t.Fatalf("controller DecodeLifecycleBundle() error = %v", err)
	}
	if !result.Matches(job, "passed", 0, "windows", "amd64") {
		t.Fatal("serialized CLI result does not satisfy the reviewed controller job")
	}
	if !assertion.ValidFor(sha(rawResultJSON(t, raw))) {
		t.Fatal("serialized CLI assertion does not bind the result bytes")
	}
	end := time.Unix(2000000000, 0)
	scope, err := job.Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	evidence := jobcase.Evidence{
		Scope: scope, RunID: "run", NodeID: job.NodeID, RequestID: job.RequestID,
		OS: job.OS, Arch: job.Arch, Verb: job.Verb, Status: "passed", ExitCode: 0,
		FinishedAt: end.Add(-time.Second), SourceDigest: sha(raw), LifecycleQualification: &result,
	}
	if err := evidence.Check(job, "worker", scope, "run"); err != nil {
		t.Fatalf("serialized CLI evidence rejected by controller: %v", err)
	}
	if c.Subject != "guest-worker-1" || caseSHA == "" {
		t.Fatal("fixture identity changed")
	}
	for name, mutate := range map[string]func(*jobcase.Job){
		"changed subject": func(j *jobcase.Job) { j.Args[17] = "other-guest" },
		"changed case digest": func(j *jobcase.Job) {
			j.Args[13] = "sha256:" + strings.Repeat("f", 64)
		},
		"changed installer digest": func(j *jobcase.Job) {
			j.Args[3] = "sha256:" + strings.Repeat("f", 64)
		},
	} {
		changed := job
		changed.Args = append([]string(nil), job.Args...)
		mutate(&changed)
		if newScope, err := changed.Scope("worker", end); err == nil && newScope == scope {
			t.Fatalf("%s did not change the signed scope", name)
		}
		if err := evidence.Check(changed, "worker", scope, "run"); err == nil {
			t.Fatalf("%s was accepted by the controller contract", name)
		}
	}
}

func rawResultJSON(t *testing.T, raw []byte) []byte {
	t.Helper()
	return bundleMembers(t, raw)["lifecycle-qualification-result.json"]
}

func TestDecodeBundleRejectsAmbiguousMissingOrMixedProof(t *testing.T) {
	f := newFixture(t)
	raw := finishedFixtureBundle(t, f)
	members := bundleMembers(t, raw)
	resultJSON := members["lifecycle-qualification-result.json"]
	assertionJSON := members["machine-assertion.json"]
	freshAssertion := func(result []byte) []byte {
		var assertion jobcase.LifecycleMachineAssertion
		if err := json.Unmarshal(assertionJSON, &assertion); err != nil {
			t.Fatal(err)
		}
		assertion.ResultDigest = sha(result)
		data, err := json.Marshal(assertion)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	cases := map[string][]byte{
		"duplicate field": buildBundle(t, []testMember{
			{"lifecycle-qualification-result.json", append([]byte(`"scenario":"hello-desktop",`), resultJSON...)},
			{"machine-assertion.json", assertionJSON},
		}),
		"ambiguous case field": buildBundle(t, []testMember{
			{"lifecycle-qualification-result.json", append([]byte(`"Scenario":"other",`), resultJSON...)},
			{"machine-assertion.json", assertionJSON},
		}),
		"missing member": buildBundle(t, []testMember{
			{"lifecycle-qualification-result.json", resultJSON},
		}),
		"mixed assertion digest": buildBundle(t, []testMember{
			{"lifecycle-qualification-result.json", resultJSON},
			{"machine-assertion.json", freshAssertion(append(append([]byte(nil), resultJSON...), ' '))},
		}),
		"duplicate member": buildBundle(t, []testMember{
			{"lifecycle-qualification-result.json", resultJSON},
			{"machine-assertion.json", assertionJSON},
			{"machine-assertion.json", assertionJSON},
		}),
	}
	// The duplicate-field payloads above prepend a field before the opening
	// brace only when the original starts with '{'; wrap correctly instead.
	for name, rawBundle := range cases {
		if name == "duplicate field" || name == "ambiguous case field" {
			prefix := `"scenario":"hello-desktop",`
			if name == "ambiguous case field" {
				prefix = `"Scenario":"other",`
			}
			mutated := append([]byte("{"), append([]byte(prefix), resultJSON[1:]...)...)
			rawBundle = buildBundle(t, []testMember{
				{"lifecycle-qualification-result.json", mutated},
				{"machine-assertion.json", freshAssertion(mutated)},
			})
		}
		if _, _, err := DecodeBundle(rawBundle); err == nil {
			t.Fatalf("%s bundle was accepted", name)
		}
		if _, _, err := jobcase.DecodeLifecycleBundle(rawBundle); err == nil {
			t.Fatalf("%s bundle was accepted by controller decoder", name)
		}
	}
}

func TestLifecycleQualifyRefusesDuplicateCaseKeysAndMixedRecordingIdentity(t *testing.T) {
	f := newFixture(t)
	rawCase, err := os.ReadFile(f.casePath)
	if err != nil {
		t.Fatal(err)
	}
	duplicated := append([]byte(`"subject":"guest-worker-1",`), rawCase[1:]...)
	duplicated = append([]byte("{"), duplicated...)
	badCase := filepath.Join(t.TempDir(), "duplicate-case.json")
	if err := os.WriteFile(badCase, duplicated, 0o600); err != nil {
		t.Fatal(err)
	}
	req := validRequestForFixture(t, f)
	req.GuestCase = badCase
	req.GuestCaseDigest = sha(duplicated)
	if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, req); err == nil {
		t.Fatal("duplicate JSON keys in approved case were accepted")
	}

	for name, mutate := range map[string]func(*windowsevidence.Pack){
		"recording identity": func(p *windowsevidence.Pack) { p.Recordings[0].ID = "rec-other-1" },
		"subject":            func(p *windowsevidence.Pack) { p.Subject = "other-guest" },
		"case digest":        func(p *windowsevidence.Pack) { p.CaseSHA256 = "sha256:" + strings.Repeat("f", 64) },
		"missing recording":  func(p *windowsevidence.Pack) { p.Recordings = p.Recordings[:len(p.Recordings)-1] },
		"release identity":   func(p *windowsevidence.Pack) { p.Recordings[0].Release.Version = "9.9.9" },
		"prior version":      func(p *windowsevidence.Pack) { p.Recordings[1].Release.PriorVersion = "2.2.2" },
		"duplicate recording kind": func(p *windowsevidence.Pack) {
			p.Recordings[1].Kind = p.Recordings[0].Kind
		},
		"rollback reused as update": func(p *windowsevidence.Pack) {
			rollback := ""
			for _, artifact := range p.Recordings[2].Artifacts {
				if artifact.Role == "restore_source" {
					rollback = artifact.SHA256
				}
			}
			p.Recordings[1].Release.ArtifactSHA256 = &rollback
			p.Recordings[1].Artifacts[0].SHA256 = rollback
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			manifestPath := filepath.Join(f.stateDir, "evidence", "evidence.json")
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var pack windowsevidence.Pack
			if err := json.Unmarshal(raw, &pack); err != nil {
				t.Fatal(err)
			}
			mutate(&pack)
			changed, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifestPath, changed, 0o600); err != nil {
				t.Fatal(err)
			}
			req := validRequestForFixture(t, f)
			if _, err := Run(context.Background(), Runtime{Host: f.host, Verifier: f.verifier}, req); err == nil {
				t.Fatalf("%s was accepted", name)
			}
			if _, err := os.Lstat(f.output); !os.IsNotExist(err) {
				t.Fatalf("refusal created output: %v", err)
			}
		})
	}
}
