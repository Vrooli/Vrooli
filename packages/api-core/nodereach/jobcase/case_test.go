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
