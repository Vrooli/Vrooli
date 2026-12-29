package firstjob

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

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
	f := newSyntheticProject(t)
	service := f.service()
	// A free report runs the real tests on a copy and never touches the project
	// or begins to need a coding agent. It also proves the copy owner only runs
	// the explicit toolkit command.
	f.agents.readyErr = errAway
	report := f.start(service, map[string]string{"what": "tell"}, "report")
	if report.State != Ready || report.Before == nil || !slices.Equal(report.Before.Failing, []string{"TestPlus"}) || report.Summary != "1 of 2 tests fails. Nothing was changed." || !strings.Contains(report.Next, "TestPlus") || f.did("start") {
		t.Fatalf("free report %+v", report)
	}
	if f.readOriginal("sum.go") != fixtureBrokenSum {
		t.Fatal("the report changed the original project")
	}
	// A fix uses a supported worker on a protected copy. The original stays as
	// it was until keep, and the visible diff and digest come from the copy.
	f.agents.readyErr = nil
	service = f.service()
	run := f.start(service, map[string]string{"what": "fix"}, "fix")
	if run.State != Ready || run.Before == nil || run.After == nil || run.Before.Failed != 1 || run.After.Failed != 0 || run.After.Passed != 2 || len(run.Files) != 1 || run.Files[0].Path != "sum.go" || run.Told != "" || !strings.Contains(run.Files[0].Diff, "+func Sum(a, b int) int { return a + b }") || run.PatchSHA256 == "" {
		t.Fatalf("fix %+v", run)
	}
	if f.readOriginal("sum.go") != fixtureBrokenSum {
		t.Fatal("the fix changed the original before keep")
	}
	if f.did("keep") {
		t.Fatal("the fix was kept without approval")
	}
	kept, err := service.Keep(t.Context(), run.ID)
	if err != nil || kept.State != Kept || !service.CanUndo(t.Context(), kept) {
		t.Fatalf("keep %v %v", kept, err)
	}
	if f.readOriginal("sum.go") != fixtureFixedSum {
		t.Fatal("keep did not put the reviewed fix into the project")
	}
	undone, err := service.Undo(t.Context(), run.ID)
	if err != nil || undone.State != Undone || service.CanUndo(t.Context(), undone) || f.readOriginal("sum.go") != fixtureBrokenSum {
		t.Fatalf("undo %+v %v, original %q", undone, err, f.readOriginal("sum.go"))
	}
	// The copy owner rejects a command that is not the project's allowed test.
	if _, err := f.copies.Try(t.Context(), f.original, []string{"sh", "-c", "true"}, nil); err == nil {
		t.Fatal("an arbitrary command was allowed")
	}
	// The recheck refuses the original project as if it were a copy.
	if _, err := f.copies.Again(t.Context(), f.original, f.original, f.allowed, nil); err == nil {
		t.Fatal("tests ran on the original project")
	}
}

func TestIntegrationMissingAndChangedProofCannotKeep(t *testing.T) {
	t.Run("missing review proof", func(t *testing.T) {
		f := newSyntheticProject(t)
		f.agents.omitDigest = true
		run := f.start(f.service(), map[string]string{}, "missing-now")
		if run.State != Failed || run.Error == "" || !strings.Contains(run.Error, "complete list of changed files") || f.did("keep") || f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatalf("missing proof %+v", run)
		}
	})
	t.Run("missing persisted proof", func(t *testing.T) {
		f := newSyntheticProject(t)
		service := f.service()
		run := f.start(service, map[string]string{}, "missing-later")
		if run.State != Ready || run.PatchSHA256 == "" {
			t.Fatalf("setup %+v", run)
		}
		run.PatchSHA256 = ""
		if err := f.store.Save(run); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrState) || !errors.Is(err, ErrReviewUnavailable) || f.did("keep") {
			t.Fatalf("keep without proof: %v", err)
		}
		if _, err := service.Discard(t.Context(), run.ID); !errors.Is(err, ErrState) || !errors.Is(err, ErrReviewUnavailable) || f.did("discard") {
			t.Fatalf("discard without proof: %v", err)
		}
		if f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatal("missing proof changed the project")
		}
	})
	t.Run("changed proof before keep", func(t *testing.T) {
		f := newSyntheticProject(t)
		service := f.service()
		run := f.start(service, map[string]string{}, "changed")
		if run.State != Ready {
			t.Fatalf("setup %+v", run)
		}
		f.copies.mu.Lock()
		copyDir := f.copies.copies[run.Copy]
		f.copies.mu.Unlock()
		if err := writeFileLocked(filepath.Join(copyDir, "sum.go"), []byte("package sums\nfunc Sum(a, b int) int { return a + b + 1 }\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrState) || !errors.Is(err, ErrReviewChanged) || f.did("keep") {
			t.Fatalf("keep after change: %v", err)
		}
		if _, err := service.Discard(t.Context(), run.ID); !errors.Is(err, ErrState) || !errors.Is(err, ErrReviewChanged) || f.did("discard") {
			t.Fatalf("discard after change: %v", err)
		}
		if f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatal("changed proof changed the project")
		}
	})
	t.Run("test changed the copy", func(t *testing.T) {
		f := newSyntheticProject(t)
		f.copies.beforeAgain = func(copyDir string) {
			_ = writeFileLocked(filepath.Join(copyDir, "sum.go"), []byte(fixtureBrokenSum+"\n// test edited\n"))
		}
		run := f.start(f.service(), map[string]string{"ask": "save"}, "during")
		if run.State != Failed || f.did("keep") || !strings.Contains(run.Error, "stayed the same") || f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatalf("test edit escaped review: %+v", run)
		}
	})
}

func TestIntegrationCancellationAndRefusal(t *testing.T) {
	t.Run("stop while the worker is working", func(t *testing.T) {
		f := newSyntheticProject(t)
		f.agents.hold = make(chan struct{})
		service := f.service()
		started, err := service.Start(t.Context(), "fix-tests", map[string]string{"project": "sums"}, "stop")
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for !f.did("start") && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if !f.did("start") {
			t.Fatal("the agent never started")
		}
		run, err := service.Stop(t.Context(), started.ID)
		if err != nil || run.State != Stopped || !f.did("stop") || !f.did("discard") || run.Summary != "You stopped it. Your project was not touched." {
			t.Fatalf("stop %+v, %v, calls %v", run, err, f.calls)
		}
		if f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatal("cancelling changed the project")
		}
		if _, err := service.Keep(t.Context(), started.ID); !errors.Is(err, ErrState) {
			t.Fatalf("cancelled work could be kept: %v", err)
		}
	})
	t.Run("refused answer in the other app", func(t *testing.T) {
		f := newSyntheticProject(t)
		f.agents.keepErr = ErrAskThere
		service := f.service()
		service.Page = func(_ context.Context, run string) string { return "http://agents/runs/" + run }
		run := f.start(service, map[string]string{}, "refuse")
		if run.State != Ready {
			t.Fatalf("setup %+v", run)
		}
		if _, err := service.Keep(t.Context(), run.ID); !errors.Is(err, ErrAskThere) || !strings.Contains(err.Error(), "http://agents/runs/run-1") || f.did("keep") {
			t.Fatalf("refusal: %v", err)
		}
		if f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatal("a refused keep changed the project")
		}
		if current, err := service.Get(t.Context(), run.ID); err != nil || current.State != Ready {
			t.Fatalf("refusal moved the run: %+v, %v", current, err)
		}
		if discarded, err := service.Discard(t.Context(), run.ID); err != nil || discarded.State != Discarded || f.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatalf("discard after refusal: %+v, %v", discarded, err)
		}
	})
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
