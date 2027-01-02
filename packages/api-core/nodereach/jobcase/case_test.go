package jobcase_test

import (
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/nodereach/jobcase"
)

func desktop() jobcase.Job {
	return jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "approved", OS: "windows", Arch: "amd64", Scenario: "scenario-to-desktop", Verb: jobcase.Validate,
		RequestID: "attempt-1", TimeoutSeconds: 120, Args: []string{"--artifact", "C:/Vrooli Test/build.exe", "--artifact-digest", "sha256:" + strings.Repeat("a", 64), "--scenario", "vrooli-onboarding", "--journey", "launch"}}
}

func TestCaseScopeBindsOneExactApproval(t *testing.T) {
	end := time.Unix(2000000000, 0)
	scope, err := desktop().Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jobcase.Deadline(scope)
	if err != nil || !parsed.Equal(end) {
		t.Fatalf("deadline = %v (%v)", parsed, err)
	}
	for name, change := range map[string]func(*jobcase.Job){
		"node":       func(j *jobcase.Job) { j.NodeID = "other" },
		"key":        func(j *jobcase.Job) { j.EnrollmentKeyDigest = "sha256:" + strings.Repeat("b", 64) },
		"generation": func(j *jobcase.Job) { j.EnrollmentGeneration++ },
		"candidate":  func(j *jobcase.Job) { j.Args[3] = "sha256:" + strings.Repeat("b", 64) },
		"journey":    func(j *jobcase.Job) { j.Args[7] = "other" },
		"arch":       func(j *jobcase.Job) { j.Arch = "arm64" },
		"retry":      func(j *jobcase.Job) { j.RequestID = "attempt-2" },
		"duration":   func(j *jobcase.Job) { j.TimeoutSeconds++ },
	} {
		j := desktop()
		change(&j)
		got, err := j.Scope("worker", end)
		if err != nil || got == scope {
			t.Errorf("%s did not change scope (%v)", name, err)
		}
	}
	for _, input := range []struct {
		subject string
		until   time.Time
	}{{"someone", end}, {"worker", end.Add(time.Second)}} {
		if got, err := desktop().Scope(input.subject, input.until); err != nil || got == scope {
			t.Errorf("caller or deadline failed to bind (%v)", err)
		}
	}
}

func TestCaseScopeRefusesUnreviewableJobs(t *testing.T) {
	for name, change := range map[string]func(*jobcase.Job){
		"command":             func(j *jobcase.Job) { j.Verb = "host reboot" },
		"binary":              func(j *jobcase.Job) { j.Scenario = "another" },
		"deadline":            func(j *jobcase.Job) { j.TimeoutSeconds = 0 },
		"duration":            func(j *jobcase.Job) { j.TimeoutSeconds = 901 },
		"missing key":         func(j *jobcase.Job) { j.RequestID = "" },
		"wrong OS":            func(j *jobcase.Job) { j.OS = "linux" },
		"digest":              func(j *jobcase.Job) { j.Args[3] = "latest" },
		"duplication":         func(j *jobcase.Job) { j.Args = append(j.Args, "--journey", "other") },
		"override":            func(j *jobcase.Job) { j.Args = append(j.Args, "--evidence-output", "output") },
		"escape":              func(j *jobcase.Job) { j.Args[1] = "C:/approved/../other.exe" },
		"remote path":         func(j *jobcase.Job) { j.Args[1] = "//server/share/app.exe" },
		"alternate stream":    func(j *jobcase.Job) { j.Args[1] = "C:/approved/app.exe:other.exe" },
		"trailing dot":        func(j *jobcase.Job) { j.Args[1] = "C:/apps./candidate.exe" },
		"trailing space":      func(j *jobcase.Job) { j.Args[1] = "C:/apps /candidate.exe" },
		"device name":         func(j *jobcase.Job) { j.Args[1] = "C:/apps/CON.exe" },
		"unsupported profile": func(j *jobcase.Job) { j.Args = append(j.Args, "--profile", "desktop-session") },
		"interpreter":         func(j *jobcase.Job) { j.Args[1] = "C:/approved/build.ps1" },
		"extra inventory options": func(j *jobcase.Job) {
			j.Scenario = "vrooli"
			j.Verb = jobcase.Inventory
			j.Args = []string{"--json", "--unsafe"}
		},
	} {
		j := desktop()
		change(&j)
		if _, err := j.Scope("worker", time.Unix(2000000000, 0)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestCaseEvidenceRequiresSavedInputAndMatchingReceipt(t *testing.T) {
	job := desktop()
	end := time.Unix(2000000000, 0)
	scope, err := job.Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	want, err := job.Desktop()
	if err != nil {
		t.Fatal(err)
	}
	result := jobcase.Evidence{Scope: scope, RunID: "run", NodeID: job.NodeID, RequestID: job.RequestID, OS: job.OS, Arch: job.Arch, Verb: job.Verb, Status: "passed", FinishedAt: end.Add(-time.Second), SourceDigest: "sha256:" + strings.Repeat("d", 64), Launch: &want}
	check := func(e jobcase.Evidence) error { return e.Check(job, "worker", scope, "run") }
	if err := check(result); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*jobcase.Evidence){
		"another assignment": func(e *jobcase.Evidence) { e.Scope += "0" },
		"run":                func(e *jobcase.Evidence) { e.RunID = "elsewhere" },
		"device":             func(e *jobcase.Evidence) { e.NodeID = "elsewhere" },
		"late":               func(e *jobcase.Evidence) { e.FinishedAt = end },
		"bad digest":         func(e *jobcase.Evidence) { e.SourceDigest = "missing" },
		"contradictory exit": func(e *jobcase.Evidence) { e.ExitCode = 7 },
		"launch":             func(e *jobcase.Evidence) { e.Launch = nil },
		"wrong binary": func(e *jobcase.Evidence) {
			other := *e.Launch
			other.Digest = "sha256:" + strings.Repeat("e", 64)
			e.Launch = &other
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := result
			mutate(&e)
			if check(e) == nil {
				t.Fatal("accepted uncorrelated evidence")
			}
		})
	}
	job.EnrollmentGeneration++
	if check(result) == nil {
		t.Fatal("accepted evidence from a different enrollment")
	}
}

func qualification() jobcase.Job {
	return jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "approved", OS: "windows", Arch: "amd64", Scenario: "scenario-to-desktop", Verb: jobcase.QualifyWindows,
		RequestID: "evidence-1", TimeoutSeconds: 120, Args: []string{"--pack", "C:/Vrooli Evidence/run.zip", "--pack-digest", "sha256:" + strings.Repeat("a", 64), "--scenario", "hello-desktop", "--run-id", "install-run-1"}}
}

func TestQualificationScopeBindsTheExistingPackOnly(t *testing.T) {
	end := time.Unix(2000000000, 0)
	scope, err := qualification().Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*jobcase.Job){
		"node":       func(j *jobcase.Job) { j.NodeID = "other" },
		"key":        func(j *jobcase.Job) { j.EnrollmentKeyDigest = "sha256:" + strings.Repeat("b", 64) },
		"generation": func(j *jobcase.Job) { j.EnrollmentGeneration++ },
		"pack":       func(j *jobcase.Job) { j.Args[1] = "C:/Vrooli Evidence/other.zip" },
		"digest":     func(j *jobcase.Job) { j.Args[3] = "sha256:" + strings.Repeat("b", 64) },
		"scenario":   func(j *jobcase.Job) { j.Args[5] = "other" },
		"run":        func(j *jobcase.Job) { j.Args[7] = "install-run-2" },
		"retry":      func(j *jobcase.Job) { j.RequestID = "evidence-2" },
		"duration":   func(j *jobcase.Job) { j.TimeoutSeconds++ },
	} {
		j := qualification()
		change(&j)
		got, err := j.Scope("worker", end)
		if err != nil || got == scope {
			t.Errorf("%s did not change scope (%v)", name, err)
		}
	}
	for _, input := range []struct {
		subject string
		until   time.Time
	}{{"someone", end}, {"worker", end.Add(time.Second)}} {
		if got, err := qualification().Scope(input.subject, input.until); err != nil || got == scope {
			t.Errorf("caller or deadline failed to bind (%v)", err)
		}
	}
}

func TestQualificationRefusesCaptureStartingAndUnreviewableJobs(t *testing.T) {
	for name, change := range map[string]func(*jobcase.Job){
		"command":        func(j *jobcase.Job) { j.Verb = "host reboot" },
		"scenario":       func(j *jobcase.Job) { j.Scenario = "another" },
		"capture flag":   func(j *jobcase.Job) { j.Args = append(j.Args, "--opt-in", "1") },
		"record flag":    func(j *jobcase.Job) { j.Args = append(j.Args, "--record", "install") },
		"output flag":    func(j *jobcase.Job) { j.Args = append(j.Args, "--qualification-output", "out") },
		"duplication":    func(j *jobcase.Job) { j.Args = append(j.Args, "--run-id", "install-run-2") },
		"missing run":    func(j *jobcase.Job) { j.Args = j.Args[:6] },
		"executable":     func(j *jobcase.Job) { j.Args[1] = "C:/Vrooli Evidence/run.exe" },
		"relative":       func(j *jobcase.Job) { j.Args[1] = "run.zip" },
		"remote path":    func(j *jobcase.Job) { j.Args[1] = "//server/share/run.zip" },
		"traversal":      func(j *jobcase.Job) { j.Args[1] = "C:/approved/../run.zip" },
		"alternate":      func(j *jobcase.Job) { j.Args[1] = "C:/approved/run.zip:other.zip" },
		"trailing dot":   func(j *jobcase.Job) { j.Args[1] = "C:/apps./run.zip" },
		"trailing space": func(j *jobcase.Job) { j.Args[1] = "C:/apps /run.zip" },
		"device name":    func(j *jobcase.Job) { j.Args[1] = "C:/apps/CON.zip" },
		"digest":         func(j *jobcase.Job) { j.Args[3] = "latest" },
		"uppercase":      func(j *jobcase.Job) { j.Args[5] = "Hello-Desktop" },
		"arm64":          func(j *jobcase.Job) { j.Arch = "arm64" },
		"wrong OS":       func(j *jobcase.Job) { j.OS = "linux" },
		"duration":       func(j *jobcase.Job) { j.TimeoutSeconds = 901 },
	} {
		j := qualification()
		change(&j)
		if _, err := j.Scope("worker", time.Unix(2000000000, 0)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestQualificationEvidenceRequiresMatchingTypedResult(t *testing.T) {
	job := qualification()
	end := time.Unix(2000000000, 0)
	scope, err := job.Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	result := &jobcase.QualificationResult{SchemaVersion: jobcase.QualificationSchema, Scenario: "hello-desktop", RunID: "install-run-1",
		PackSHA256: "sha256:" + strings.Repeat("a", 64), ManifestSHA256: "sha256:" + strings.Repeat("b", 64),
		Status: "passed", ExitCode: 0, OS: "windows", Arch: "amd64", SyntheticProfile: "evidence-guest", Target: "windows-x64",
		Authority: "private_capture_only",
		Recordings: []jobcase.QualificationRecording{{RecordingID: "install-1", Kind: "install", Checksum: "sha256:" + strings.Repeat("d", 64),
			Bytes: 1024, DurationMs: 4200, Width: 1280, Height: 720}}}
	evidence := jobcase.Evidence{Scope: scope, RunID: "run", NodeID: job.NodeID, RequestID: job.RequestID, OS: job.OS, Arch: job.Arch,
		Verb: job.Verb, Status: "passed", ExitCode: 0, FinishedAt: end.Add(-time.Second), SourceDigest: "sha256:" + strings.Repeat("f", 64), Qualification: result}
	if err := evidence.Check(job, "worker", scope, "run"); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*jobcase.Evidence){
		"missing result": func(e *jobcase.Evidence) { e.Qualification = nil },
		"launch leak":    func(e *jobcase.Evidence) { e.Launch = &jobcase.Validation{Scenario: "hello-desktop"} },
		"scenario":       func(e *jobcase.Evidence) { c := *e.Qualification; c.Scenario = "other"; e.Qualification = &c },
		"run":            func(e *jobcase.Evidence) { c := *e.Qualification; c.RunID = "other-run-1"; e.Qualification = &c },
		"pack": func(e *jobcase.Evidence) {
			c := *e.Qualification
			c.PackSHA256 = "sha256:" + strings.Repeat("e", 64)
			e.Qualification = &c
		},
		"manifest":  func(e *jobcase.Evidence) { c := *e.Qualification; c.ManifestSHA256 = "missing"; e.Qualification = &c },
		"status":    func(e *jobcase.Evidence) { c := *e.Qualification; c.Status = "failed"; e.Qualification = &c },
		"authority": func(e *jobcase.Evidence) { c := *e.Qualification; c.Authority = "validation"; e.Qualification = &c },
		"proof":     func(e *jobcase.Evidence) { c := *e.Qualification; c.ProofAuthority = true; e.Qualification = &c },
		"no install": func(e *jobcase.Evidence) {
			c := *e.Qualification
			c.Recordings[0].Kind = "update"
			e.Qualification = &c
		},
		"recording id": func(e *jobcase.Evidence) {
			c := *e.Qualification
			c.Recordings[0].RecordingID = "x"
			e.Qualification = &c
		},
		"recording hash": func(e *jobcase.Evidence) {
			c := *e.Qualification
			c.Recordings[0].Checksum = "missing"
			e.Qualification = &c
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := evidence
			copyResult := *result
			copyResult.Recordings = append([]jobcase.QualificationRecording(nil), result.Recordings...)
			changed.Qualification = &copyResult
			mutate(&changed)
			if changed.Check(job, "worker", scope, "run") == nil {
				t.Fatal("accepted uncorrelated qualification evidence")
			}
		})
	}
}

func TestQualificationOutputLimitMatchesOnlyTheTypedResultBundle(t *testing.T) {
	if limit, ok := jobcase.QualificationLimit(jobcase.QualificationBundle, "application/gzip", "--qualification-output", 1<<20); !ok || limit != jobcase.MaxQualificationBytes {
		t.Fatalf("qualification limit = %d, %v", limit, ok)
	}
	if _, ok := jobcase.QualificationLimit(jobcase.Bundle, "application/gzip", "--evidence-output", 1<<20); ok {
		t.Fatal("accepted the validator bundle as a qualification output")
	}
	if _, ok := jobcase.QualificationLimit(jobcase.QualificationBundle, "application/gzip", "--evidence-output", 0); ok {
		t.Fatal("accepted a zero qualification budget")
	}
}

func TestCaseStartRequiresTheFullBudgetWithinSevenDays(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	if !jobcase.AllowsStart(now, now.Add(30*time.Second), 30) || !jobcase.AllowsStart(now, now.Add(7*24*time.Hour), 900) {
		t.Fatal("rejected a complete timeout inside the request ceiling")
	}
	for _, d := range []time.Duration{-time.Second, 0, 30*time.Second - time.Nanosecond, 7*24*time.Hour + time.Nanosecond} {
		if jobcase.AllowsStart(now, now.Add(d), 30) {
			t.Fatalf("accepted a start with %s remaining", d)
		}
	}
	for _, invalid := range []int64{0, -1, 901, 1 << 62} {
		if jobcase.AllowsStart(now, now.Add(time.Hour), invalid) {
			t.Fatalf("accepted timeout %d", invalid)
		}
	}
}

func TestDesktopApprovesALocalizedWindowsPath(t *testing.T) {
	j := desktop()
	j.Args[1] = "C:/Managed apps/Résumé 杏/試験.exe"
	j.Args = append(j.Args, "--profile", "normal")
	if _, err := j.Scope("worker", time.Unix(2000000000, 0)); err != nil {
		t.Fatalf("localized Windows path was refused: %v", err)
	}
}

func lifecycle() jobcase.Job {
	return jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "lab", OS: "windows", Arch: "amd64", Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify,
		RequestID: "lifecycle-1", TimeoutSeconds: 600, Args: []string{
			"--installer", "C:/Vrooli Lab/hello-desktop-setup.exe",
			"--installer-digest", "sha256:" + strings.Repeat("a", 64),
			"--scenario", "hello-desktop", "--run-id", "lab-run-1", "--synthetic-profile", "disposable-synthetic",
			"--guest-case", "C:/Vrooli Lab/attended/case.json",
			"--guest-case-digest", "sha256:" + strings.Repeat("b", 64),
			"--guest-evidence", "C:/Vrooli Lab/attended/evidence",
			"--guest-subject", "guest-worker-1",
		}}
}

func TestLifecycleScopeBindsOnlyTheExactAttendedCase(t *testing.T) {
	end := time.Unix(2000000000, 0)
	scope, err := lifecycle().Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*jobcase.Job){
		"node":        func(j *jobcase.Job) { j.NodeID = "other" },
		"key":         func(j *jobcase.Job) { j.EnrollmentKeyDigest = "sha256:" + strings.Repeat("b", 64) },
		"generation":  func(j *jobcase.Job) { j.EnrollmentGeneration++ },
		"installer":   func(j *jobcase.Job) { j.Args[1] = "C:/Vrooli Lab/other.exe" },
		"digest":      func(j *jobcase.Job) { j.Args[3] = "sha256:" + strings.Repeat("b", 64) },
		"scenario":    func(j *jobcase.Job) { j.Args[5] = "other" },
		"run":         func(j *jobcase.Job) { j.Args[7] = "lab-run-2" },
		"profile":     func(j *jobcase.Job) { j.Args[9] = "other-synthetic" },
		"guest case":  func(j *jobcase.Job) { j.Args[11] = "C:/Vrooli Lab/attended/other.json" },
		"case digest": func(j *jobcase.Job) { j.Args[13] = "sha256:" + strings.Repeat("c", 64) },
		"guest evid":  func(j *jobcase.Job) { j.Args[15] = "C:/Vrooli Lab/attended/swapped" },
		"guest subj":  func(j *jobcase.Job) { j.Args[17] = "guest-worker-2" },
		"retry":       func(j *jobcase.Job) { j.RequestID = "lifecycle-2" },
		"duration":    func(j *jobcase.Job) { j.TimeoutSeconds++ },
	} {
		j := lifecycle()
		change(&j)
		got, err := j.Scope("worker", end)
		if err != nil || got == scope {
			t.Errorf("%s did not change scope (%v)", name, err)
		}
	}
	for _, input := range []struct {
		subject string
		until   time.Time
	}{{"someone", end}, {"worker", end.Add(time.Second)}} {
		if got, err := lifecycle().Scope(input.subject, input.until); err != nil || got == scope {
			t.Errorf("caller or deadline failed to bind (%v)", err)
		}
	}
}

func TestLifecycleBaseParserStaysCompatibleWithOwnerCLIButBridgeRefusesInstallerAlone(t *testing.T) {
	base := lifecycle()
	base.Args = base.Args[:10]
	if _, err := base.Lifecycle(); err != nil {
		t.Fatalf("owner CLI base Lifecycle() refused its five reviewed args: %v", err)
	}
	if _, err := base.LifecycleCase(); err == nil {
		t.Fatal("Bridge LifecycleCase accepted installer path and digest alone")
	}
	if _, err := base.Scope("worker", time.Unix(2000000000, 0)); err == nil {
		t.Fatal("Bridge scope accepted installer path and digest alone")
	}
}

func TestLifecycleRefusesInstallerAloneCaptureAndUnreviewableInputs(t *testing.T) {
	for name, change := range map[string]func(*jobcase.Job){
		"command":             func(j *jobcase.Job) { j.Verb = "host reboot" },
		"scenario":            func(j *jobcase.Job) { j.Scenario = "another" },
		"capture flag":        func(j *jobcase.Job) { j.Args = append(j.Args, "--record", "install") },
		"opt-in flag":         func(j *jobcase.Job) { j.Args = append(j.Args, "--opt-in", "1") },
		"output flag":         func(j *jobcase.Job) { j.Args = append(j.Args, "--lifecycle-output", "out") },
		"duplication":         func(j *jobcase.Job) { j.Args = append(j.Args, "--run-id", "lab-run-2") },
		"installer alone":     func(j *jobcase.Job) { j.Args = j.Args[:10] },
		"missing subject":     func(j *jobcase.Job) { j.Args = j.Args[:16] },
		"missing evidence":    func(j *jobcase.Job) { j.Args = append(j.Args[:14], j.Args[16:]...) },
		"missing case":        func(j *jobcase.Job) { j.Args = append(j.Args[:10], j.Args[12:]...) },
		"empty subject":       func(j *jobcase.Job) { j.Args[17] = "" },
		"subject case":        func(j *jobcase.Job) { j.Args[17] = "Guest-Worker" },
		"swapped evidence":    func(j *jobcase.Job) { j.Args[11], j.Args[15] = j.Args[15], j.Args[11] },
		"same case/evidence":  func(j *jobcase.Job) { j.Args[15] = "C:/Vrooli Lab/attended/case.json" },
		"case not json":       func(j *jobcase.Job) { j.Args[11] = "C:/Vrooli Lab/attended/case.txt" },
		"workspace case":      func(j *jobcase.Job) { j.Args[11] = "C:/workspace/attended/case.json" },
		"workspace evidence":  func(j *jobcase.Job) { j.Args[15] = "C:/repos/attended/evidence" },
		"workspace installer": func(j *jobcase.Job) { j.Args[1] = "C:/workspace/setup.exe" },
		"git evidence":        func(j *jobcase.Job) { j.Args[15] = "C:/lab/.git/evidence" },
		"script installer":    func(j *jobcase.Job) { j.Args[1] = "C:/Vrooli Lab/setup.ps1" },
		"relative":            func(j *jobcase.Job) { j.Args[1] = "setup.exe" },
		"remote path":         func(j *jobcase.Job) { j.Args[1] = "//server/share/setup.exe" },
		"traversal":           func(j *jobcase.Job) { j.Args[1] = "C:/approved/../setup.exe" },
		"alternate stream":    func(j *jobcase.Job) { j.Args[1] = "C:/approved/setup.exe:other.exe" },
		"trailing dot":        func(j *jobcase.Job) { j.Args[1] = "C:/apps./setup.exe" },
		"device name":         func(j *jobcase.Job) { j.Args[1] = "C:/apps/CON.exe" },
		"digest":              func(j *jobcase.Job) { j.Args[3] = "latest" },
		"case digest":         func(j *jobcase.Job) { j.Args[13] = "latest" },
		"scenario case":       func(j *jobcase.Job) { j.Args[5] = "Hello-Desktop" },
		"profile case":        func(j *jobcase.Job) { j.Args[9] = "Disposable" },
		"personal profile":    func(j *jobcase.Job) { j.Args[9] = "default" },
		"arm64":               func(j *jobcase.Job) { j.Arch = "arm64" },
		"wrong OS":            func(j *jobcase.Job) { j.OS = "linux" },
		"duration":            func(j *jobcase.Job) { j.TimeoutSeconds = 901 },
	} {
		j := lifecycle()
		change(&j)
		if _, err := j.Scope("worker", time.Unix(2000000000, 0)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func lifecycleResult() *jobcase.LifecycleResult {
	return &jobcase.LifecycleResult{SchemaVersion: jobcase.LifecycleSchema, Scenario: "hello-desktop", RunID: "lab-run-1",
		InstallerSHA256: "sha256:" + strings.Repeat("a", 64), Status: "passed", ExitCode: 0, OS: "windows", Arch: "amd64",
		SyntheticProfile: "disposable-synthetic", Target: "windows-x64", Authority: jobcase.LifecycleAuthority,
		Phases: []jobcase.LifecyclePhase{
			{Phase: "install", Status: "passed", ExitCode: 0, DurationMs: 10},
			{Phase: "launch", Status: "passed", ExitCode: 0, DurationMs: 0},
			{Phase: "update", Status: "passed", ExitCode: 0, DurationMs: 12},
			{Phase: "restore", Status: "passed", ExitCode: 0, DurationMs: 13},
			{Phase: "removal", Status: "passed", ExitCode: 0, DurationMs: 14},
		}}
}

func TestLifecycleEvidenceRequiresExactCompletePassedProof(t *testing.T) {
	job := lifecycle()
	end := time.Unix(2000000000, 0)
	scope, err := job.Scope("worker", end)
	if err != nil {
		t.Fatal(err)
	}
	result := lifecycleResult()
	evidence := jobcase.Evidence{Scope: scope, RunID: "run", NodeID: job.NodeID, RequestID: job.RequestID, OS: job.OS, Arch: job.Arch,
		Verb: job.Verb, Status: "passed", ExitCode: 0, FinishedAt: end.Add(-time.Second), SourceDigest: "sha256:" + strings.Repeat("f", 64), LifecycleQualification: result}
	if err := evidence.Check(job, "worker", scope, "run"); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*jobcase.Evidence){
		"missing result": func(e *jobcase.Evidence) { e.LifecycleQualification = nil },
		"launch leak":    func(e *jobcase.Evidence) { e.Launch = &jobcase.Validation{Scenario: "hello-desktop"} },
		"evidence leak":  func(e *jobcase.Evidence) { e.Qualification = &jobcase.QualificationResult{Scenario: "hello-desktop"} },
		"expired":        func(e *jobcase.Evidence) { e.FinishedAt = end },
		"wrong OS":       func(e *jobcase.Evidence) { e.OS = "linux" },
		"wrong arch":     func(e *jobcase.Evidence) { e.Arch = "arm64" },
		"scenario": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Scenario = "other"
			e.LifecycleQualification = &c
		},
		"run": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.RunID = "lab-run-2"
			e.LifecycleQualification = &c
		},
		"installer": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.InstallerSHA256 = "sha256:" + strings.Repeat("b", 64)
			e.LifecycleQualification = &c
		},
		"profile": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.SyntheticProfile = "other-synthetic"
			e.LifecycleQualification = &c
		},
		"failed status": func(e *jobcase.Evidence) {
			e.Status, e.ExitCode = "failed", 7
			c := *e.LifecycleQualification
			c.Status, c.ExitCode = "failed", 7
			e.LifecycleQualification = &c
		},
		"failed passed status": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Status = "failed"
			e.LifecycleQualification = &c
		},
		"authority": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Authority = "release"
			e.LifecycleQualification = &c
		},
		"proof": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.ProofAuthority = true
			e.LifecycleQualification = &c
		},
		"partial phases": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Phases = c.Phases[:4]
			e.LifecycleQualification = &c
		},
		"out of order": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Phases = append([]jobcase.LifecyclePhase(nil), c.Phases...)
			c.Phases[1], c.Phases[2] = c.Phases[2], c.Phases[1]
			e.LifecycleQualification = &c
		},
		"skipped phase": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Phases = append([]jobcase.LifecyclePhase(nil), c.Phases...)
			c.Phases[3].Status = "skipped"
			e.LifecycleQualification = &c
		},
		"contradictory phase": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Phases = append([]jobcase.LifecyclePhase(nil), c.Phases...)
			c.Phases[0].ExitCode = 1
			e.LifecycleQualification = &c
		},
		"negative duration": func(e *jobcase.Evidence) {
			c := *e.LifecycleQualification
			c.Phases = append([]jobcase.LifecyclePhase(nil), c.Phases...)
			c.Phases[0].DurationMs = -1
			e.LifecycleQualification = &c
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := evidence
			copyResult := *result
			copyResult.Phases = append([]jobcase.LifecyclePhase(nil), result.Phases...)
			changed.LifecycleQualification = &copyResult
			changed.Status, changed.ExitCode = "passed", 0
			mutate(&changed)
			if changed.Check(job, "worker", scope, "run") == nil {
				t.Fatal("accepted uncorrelated lifecycle evidence")
			}
		})
	}
}

func TestLifecycleLimitMatchesOnlyTheTypedResultBundle(t *testing.T) {
	if limit, ok := jobcase.LifecycleLimit(jobcase.LifecycleBundle, "application/gzip", "--lifecycle-output", 1<<20); !ok || limit != jobcase.MaxLifecycleBytes {
		t.Fatalf("lifecycle limit = %d, %v", limit, ok)
	}
	if _, ok := jobcase.LifecycleLimit(jobcase.QualificationBundle, "application/gzip", "--lifecycle-output", 1<<20); ok {
		t.Fatal("accepted the evidence review bundle as a lifecycle output")
	}
	if _, ok := jobcase.LifecycleLimit(jobcase.LifecycleBundle, "application/gzip", "--qualification-output", 0); ok {
		t.Fatal("accepted a zero lifecycle budget")
	}
}
