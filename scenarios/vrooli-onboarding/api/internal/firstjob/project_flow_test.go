package firstjob

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// copyTrial stands in for the two external services. Both test runs use a
// real project in a temporary home and the commands from the toolkit.
type copyTrial struct {
	*workshop
	trial, work string
}

const brokenSum = "package sums\nfunc Sum(a, b int) int { return a - b }\n"
const fixedSum = "package sums\nfunc Sum(a, b int) int { return a + b }\n"

func (c copyTrial) Ready(context.Context) error                    { return nil }
func (c copyTrial) Register(context.Context, Task) (string, error) { return "temporary-task", nil }
func (c copyTrial) Start(_ context.Context, task Task) (string, error) {
	if err := os.CopyFS(c.work, os.DirFS(task.Folder)); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(c.work, "sum.go"), []byte(fixedSum), 0600); err != nil {
		return "", err
	}
	c.note("stand-in edited copy")
	return "stand-in", nil
}
func (c copyTrial) Progress(context.Context, string, int64) (Progress, error) {
	return Progress{Copy: c.work, Ended: true}, nil
}
func (c copyTrial) Review(context.Context, string) (Review, error) {
	return Review{PatchSHA256: strings.Repeat("b", 64), Files: []File{{Path: "sum.go", Added: 1, Removed: 1, Diff: "-return a - b\n+return a + b"}}}, nil
}
func (c copyTrial) Keep(context.Context, string, string) error {
	data, err := os.ReadFile(filepath.Join(c.work, "sum.go"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.home, "sums", "sum.go"), data, 0600)
}
func (c copyTrial) Undo(context.Context, string) error {
	original, err := os.ReadFile(filepath.Join(c.trial, "sum.go"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.home, "sums", "sum.go"), original, 0600)
}
func (c copyTrial) Decided(context.Context, string) (Decision, error) { return Undecided, nil }
func (c copyTrial) CanUndo(context.Context, string) (bool, error)     { return true, nil }
func (c copyTrial) Stop(context.Context, string) error                { return nil }
func (c copyTrial) Discard(context.Context, string, string) error     { return nil }
func (c copyTrial) Try(ctx context.Context, folder string, cmd []string, env map[string]string) (Said, error) {
	if err := os.CopyFS(c.trial, os.DirFS(folder)); err != nil {
		return Said{}, err
	}
	return c.Again(ctx, c.trial, folder, cmd, env)
}
func (c copyTrial) Again(ctx context.Context, copy, folder string, cmd []string, env map[string]string) (Said, error) {
	if copy == folder || copy != c.trial && copy != c.work {
		return Said{}, errors.New("tests must run on a copy")
	}
	command := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	command.Dir = copy
	command.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-buildvcs=false")
	for k, value := range env {
		command.Env = append(command.Env, k+"="+value)
	}
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return Said{}, err
	}
	return Said{Output: string(output), ExitCode: command.ProcessState.ExitCode()}, nil
}

func TestOfflineGoDoesNotTreatMissingToolsAsCodeToFix(t *testing.T) {
	kit := kit("go")
	if kit.Env["GOPROXY"] != "off" || kit.Env["GOTOOLCHAIN"] != "local" {
		t.Fatalf("Go could request a toolchain or module download: %v", kit.Env)
	}
	p := Project{kit: kit}
	for output, hint := range map[string]string{
		"go: go.mod requires go >= 1.23 (running go 1.21.13; GOTOOLCHAIN=local)": "go.mod",
		"private.example/dependency: module lookup disabled by GOPROXY=off":      "vendor",
	} {
		checks, err := p.checked(Said{ExitCode: 1, Output: output}, nil)
		var missing *trouble
		if checks.Counted || !errors.As(err, &missing) || !strings.Contains(missing.Next, hint) || strings.Contains(missing.Sentence+missing.Next, "private.example") {
			t.Fatalf("offline test prerequisite: %+v, %+v", checks, missing)
		}
	}
}

func TestFirstJobAgainstProjectOnDisk(t *testing.T) {
	w := newWorkshop(t)
	dir := filepath.Join(w.home, "sums")
	write(t, filepath.Join(dir, "go.mod"), "module sums\n\ngo 1.23\n")
	write(t, filepath.Join(dir, "sum.go"), brokenSum)
	write(t, filepath.Join(dir, "sum_test.go"), `package sums
import "testing"
func TestZero(t *testing.T) {if Sum(1,0)!=1{t.Error("wrong zero")}}
func TestPlus(t *testing.T) {if Sum(1,2)!=3{t.Error("wrong sum")}}
`)
	read := func(want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "sum.go"))
		if err != nil || string(data) != want {
			t.Fatalf("project file %q, %v", data, err)
		}
	}
	exercise := func(what string) (*Service, Run) {
		t.Helper()
		service := w.service()
		cp := copyTrial{w, t.TempDir(), t.TempDir()}
		service.Agents, service.Copies = cp, cp
		form, err := service.Form(t.Context(), jobs.Jobs[0].App)
		if err != nil || len(form.GetBlockers()) != 0 {
			t.Fatalf("form %v, %v", form, err)
		}
		choices := map[string]string{}
		for _, rule := range form.Rules {
			choices[rule.Id] = rule.Value
		}
		choices["what"] = what
		r, err := service.Start(t.Context(), form.JobId, choices, what)
		if err != nil {
			t.Fatal(err)
		}
		// The compiler may have an empty cache on a clean machine.
		service.mu.Lock()
		now := service.driving[r.ID]
		service.mu.Unlock()
		if now != nil {
			select {
			case <-now.done:
			case <-time.After(2 * time.Minute):
				t.Fatal("copy test did not finish")
			}
		}
		return service, w.wait(service, r.ID)
	}
	_, report := exercise("tell")
	if report.State != Ready || report.Before == nil || !slices.Equal(report.Before.Failing, []string{"TestPlus"}) || report.Summary != "1 of 2 tests fails. Nothing was changed." || !strings.Contains(report.Next, "TestPlus") || w.did("stand-in edited copy") {
		t.Fatalf("free report %+v", report)
	}
	read(brokenSum)
	t.Log(report.Summary, report.Next)
	service, run := exercise("fix")
	if run.State != Ready || run.Before == nil || run.After == nil || run.Before.Failed != 1 || run.After.Failed != 0 || run.After.Passed != 2 || len(run.Files) != 1 || run.Told != "" {
		t.Fatalf("fix %+v", run)
	}
	read(brokenSum)
	t.Log(run.Summary, "Stand-in changed only the copy.")
	if kept, err := service.Keep(t.Context(), run.ID); err != nil || kept.State != Kept || !service.CanUndo(t.Context(), kept) {
		t.Fatalf("keep %v %v", kept, err)
	}
	read(fixedSum)
	if undone, err := service.Undo(t.Context(), run.ID); err != nil || undone.State != Undone {
		t.Fatalf("undo %v %v", undone, err)
	}
	read(brokenSum)
	t.Log("Keep put the fix in the temporary project. Undo restored the original bytes.")
}

func TestUnverifiedResultsNeverStartOrKeepWork(t *testing.T) {
	for name, said := range map[string]Said{
		"empty": {}, "no tests": {Output: "0 passed"}, "unknown": {Output: "all done"}, "timeout": {TimedOut: true, Output: "10 passed"}, "failed command": {ExitCode: 2, Output: "no tests"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorkshop(t)
			w.before = said
			_, run := w.run(map[string]string{"ask": "save"})
			if run.State != Failed || run.Next == "" || w.did("start") || w.did("keep") {
				t.Errorf("unverified baseline %+v", run)
			}
			w = newWorkshop(t)
			w.after = said
			_, run = w.run(map[string]string{"ask": "save"})
			if run.State != Failed || run.Next == "" || w.did("keep") || run.After != nil {
				t.Errorf("unverified recheck %+v", run)
			}
		})
	}
	w := newWorkshop(t)
	w.after = Said{Output: "1 passed"}
	_, run := w.run(map[string]string{"ask": "save"})
	if run.State != Failed || w.did("keep") || !strings.Contains(run.Error, "Fewer") {
		t.Errorf("tests disappeared and it returned %+v", run)
	}
}

func TestConsentBindsTheCodingAgent(t *testing.T) {
	for _, change := range []string{"disappeared", "signed out", "changed role", "new charge"} {
		t.Run(change, func(t *testing.T) {
			w := newWorkshop(t)
			service := w.service()
			calls := 0
			service.Helpers = func(context.Context) []setup.Helper {
				calls++
				current := slices.Clone(w.helpers)
				if calls > 1 {
					switch change {
					case "disappeared":
						current[0].ID = "someone-else"
					case "signed out":
						current[0].Missing = "Signed out."
					case "changed role":
						current[0].Role = "some-other-role"
					case "new charge":
						current[0].Extra = true
					}
				}
				return current
			}
			started, err := service.Start(t.Context(), jobs.Jobs[0].ID, map[string]string{"project": "sums", "who": w.helpers[0].ID}, "one")
			if err != nil {
				t.Fatal(err)
			}
			run := w.wait(service, started.ID)
			if run.State != Failed || run.Next == "" || w.did("start") {
				t.Fatalf("started without consent %+v", run)
			}
		})
	}
	w := newWorkshop(t)
	w.helpers[0].Extra = true
	service := w.service()
	if _, err := service.Start(t.Context(), jobs.Jobs[0].ID, map[string]string{"project": "sums"}, "one"); err == nil || !strings.Contains(err.Error(), "cost extra") {
		t.Fatalf("implicit charge %v", err)
	}
	if _, err := service.SaveRepeat(t.Context(), "", jobs.Jobs[0].ID, map[string]string{"project": "sums"}, operatorstate.ClockTimes{At: "10:00"}, true); err == nil || len(w.jobs) > 0 {
		t.Fatal("implicit metered repeat")
	}
	service.Helpers = func(context.Context) []setup.Helper { panic("a free report asked about a coding agent") }
	started, err := service.Start(t.Context(), jobs.Jobs[0].ID, map[string]string{"project": "sums", "what": "tell", "who": "stale"}, "one")
	if err != nil {
		t.Fatal(err)
	}
	if run := w.wait(service, started.ID); run.State != Ready || w.did("start") {
		t.Fatalf("report unavailable %+v", run)
	}
}

func TestFormDistinguishesCommonAndAgentOnlyBlockers(t *testing.T) {
	for name, issue := range map[string]struct {
		agent, copy error
		noProject   bool
		report      bool
	}{
		"agent offline": {agent: errAway, report: true}, "sandbox offline": {copy: errAway}, "missing driver": {copy: ErrNoDriver}, "missing project": {noProject: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorkshop(t)
			w.agents, w.silent = issue.agent, issue.copy
			if issue.noProject {
				w.home = t.TempDir()
			}
			service := w.service()
			probes := 0
			service.Helpers = func(context.Context) []setup.Helper { probes++; return w.helpers }
			form, err := service.Form(t.Context(), jobs.Jobs[0].App)
			if err != nil || len(form.Blockers) == 0 || probes != 1 {
				t.Fatalf("blockers %v, probes %d, err %v", form.GetBlockers(), probes, err)
			}
			seen := 0
			for _, rule := range form.Rules {
				if rule.Id != "what" {
					continue
				}
				for _, choice := range rule.Choices {
					seen++
					want := choice.Value == "tell" && issue.report
					if choice.Available != want || (!want && choice.Detail == "") {
						t.Errorf("availability %v", choice)
					}
				}
			}
			if seen != 2 {
				t.Fatalf("got %d choices", seen)
			}
		})
	}
}

func TestOnlyTheReviewedChangesCanBeKept(t *testing.T) {
	w := newWorkshop(t)
	service, run := w.run(map[string]string{})
	w.files = []File{{Path: "sum.py", Diff: "-user\n+different"}}
	if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrState) || w.did("keep") {
		t.Fatalf("kept a different patch: %v", err)
	}
}

func TestIdenticalKeysCannotStandForDifferentChoices(t *testing.T) {
	w := newWorkshop(t)
	service, run := w.run(map[string]string{})
	if _, err := service.Start(t.Context(), run.Job, map[string]string{"project": "sums", "ask": "save"}, run.Key); !errors.Is(err, ErrChoice) {
		t.Errorf("different choices accepted: %v", err)
	}
	if _, err := service.Start(t.Context(), run.Job, run.Choices, ""); !errors.Is(err, ErrChoice) {
		t.Errorf("empty key accepted: %v", err)
	}
}

func TestKeepAndDiscardUseThePersistedReview(t *testing.T) {
	t.Run("same files with changed patch", func(t *testing.T) {
		w := newWorkshop(t)
		service, run := w.run(map[string]string{})
		if run.PatchSHA256 == "" || run.PatchSHA256 != w.patch {
			t.Fatal("review was not recorded")
		}
		w.patch = strings.Repeat("b", 64)
		if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrState) || w.did("keep") {
			t.Fatalf("accepted a later patch: %v", err)
		}
		w.keepErr = ErrState
		result, err := service.Discard(t.Context(), run.ID)
		if !errors.Is(err, ErrState) || w.did("discard") {
			t.Fatalf("lost the reviewed identity on discard: %+v, %v", result, err)
		}
	})
	t.Run("older review", func(t *testing.T) {
		w := newWorkshop(t)
		service, run := w.run(map[string]string{})
		run.PatchSHA256 = ""
		if err := w.store.Save(run); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrState) || w.did("keep") {
			t.Fatalf("old review was silently replaced: %v", err)
		}
		result, err := service.Discard(t.Context(), run.ID)
		if !errors.Is(err, ErrState) || w.did("discard") {
			t.Fatalf("discard used unreviewed contents: %+v, %v", result, err)
		}
	})
	t.Run("the test changed the patch", func(t *testing.T) {
		w := newWorkshop(t)
		original := w.patch
		w.duringTest = strings.Repeat("c", 64)
		w.keepErr = ErrState
		_, run := w.run(map[string]string{"ask": "save"})
		if run.State != Failed || w.did("keep") || w.rejectedPatch != original || !strings.Contains(run.Next, "may still be there") {
			t.Fatalf("test edit escaped review: %+v", run)
		}
	})
	t.Run("fresh review", func(t *testing.T) {
		w := newWorkshop(t)
		_, run := w.run(map[string]string{"ask": "save"})
		if run.State != Kept || w.approvedPatch != w.patch {
			t.Fatalf("missing review on authorized save: %+v", run)
		}
	})
	t.Run("manager cannot verify", func(t *testing.T) {
		w := newWorkshop(t)
		w.keepErr = ErrReviewUnavailable
		service, run := w.run(map[string]string{"ask": "save"})
		if run.State != Ready || !strings.Contains(run.Next, "exact changes") {
			t.Fatalf("unverified save: %+v", run)
		}
		if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrReviewUnavailable) || !errors.Is(err, ErrState) {
			t.Fatalf("missing recovery: %v", err)
		}
	})
}

func TestDecisionFailureChecksForANewerPatchWithoutRetry(t *testing.T) {
	for _, name := range []string{"keep", "discard"} {
		t.Run(name, func(t *testing.T) {
			w := newWorkshop(t)
			service, run := w.run(map[string]string{})
			w.keepErr = errors.New("unknown outcome")
			w.duringDecision = strings.Repeat("a1", 32)
			decide := service.Keep
			if name == "discard" {
				decide = service.Discard
			}
			if _, err := decide(t.Context(), run.ID); !errors.Is(err, ErrReviewChanged) || !errors.Is(err, ErrState) {
				t.Fatalf("missing new-review message: %v", err)
			}
			reloaded, err := w.store.Load(run.ID)
			if err != nil || reloaded.State != Ready || reloaded.PatchSHA256 != run.PatchSHA256 {
				t.Fatalf("unconfirmed decision advanced a job: %+v, %v", reloaded, err)
			}
			attempts := 0
			for _, call := range w.calls {
				if call == name {
					attempts++
				}
			}
			if attempts != 1 {
				t.Fatalf("%d decision attempts", attempts)
			}
		})
	}
}
