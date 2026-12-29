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
