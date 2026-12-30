package controlplane

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// commands gives an app a command list: "files run" and "check" run by
// themselves, "files wipe" and "files pick" need a person.
func (h *home) commands(app string) {
	rules := func(effect string, alone bool) fields { return fields{"effect": effect, "run_eligible": alone} }
	h.write(filepath.Join(h.door.root, "scenarios", app, "cli", "manifest.json"), fields{"name": app, "groups": []fields{
		{"name": "files", "commands": []fields{
			{"name": "run", "governance": rules("write", true)},
			{"name": "wipe", "governance": rules("destructive", true)},
			{"name": "pick", "governance": rules("read", false)},
		}},
		{"name": "any", "flat": true, "commands": []fields{{"name": "check", "governance": rules("read", true)}}},
		{"name": "deep", "groups": []fields{{"name": "in", "commands": []fields{{"name": "side", "governance": rules("read", true)}}}}},
	}})
}

func nightly(command ...string) Job {
	return Job{Title: "Back up my photos", App: "backup", Command: command, Schedule: operatorstate.ClockTimes{At: "02:00"}, On: true}
}

func newClockHome(t *testing.T) *home {
	h := newHome(t) // it is noon
	h.app("backup", nil)
	h.commands("backup")
	h.settings(fields{"apps": fields{"backup": fields{"mode": "when_needed"}}})
	return h
}

func TestAJobRunsOnlyACommandTheAppHasAndThatNeedsNobody(t *testing.T) {
	h := newClockHome(t)
	for command, want := range map[string]error{
		"files run --all": nil, "check": nil, "deep in side": nil,
		"files": ErrNoCommand, "run": ErrNoCommand, "files nothing": ErrNoCommand, "any check": ErrNoCommand,
		"files wipe": ErrNeedsYou, "files pick": ErrNeedsYou,
	} {
		if err := h.door.SaveJob(t.Context(), "nightly", nightly(strings.Fields(command)...)); !errors.Is(err, want) {
			t.Errorf("saving %q = %v, want %v", command, err, want)
		}
	}
	other := nightly("check")
	other.App = "nobody"
	if err := h.door.SaveJob(t.Context(), "nightly", other); !errors.Is(err, ErrNotFound) {
		t.Errorf("a job for an app that is not here = %v", err)
	}
}

func TestSavingAJobAgainReplacesAllOfIt(t *testing.T) {
	h := newClockHome(t)
	job := nightly("files", "run")
	job.Schedule.Days = []string{"mon"}
	if err := h.door.SaveJob(t.Context(), "nightly", job); err != nil {
		t.Fatal(err)
	}
	job.Schedule.Days, job.Title = nil, ""
	if err := h.door.SaveJob(t.Context(), "nightly", job); err != nil {
		t.Fatal(err)
	}
	jobs, err := h.door.Jobs(t.Context())
	if err != nil || len(jobs) != 1 || len(jobs[0].Job.Schedule.Days) != 0 || jobs[0].Job.Title != "" {
		t.Fatalf("jobs = %+v, %v; the old days or title are still there", jobs, err)
	}
}

func TestAPersonRunsAJobAndSeesHowItWent(t *testing.T) {
	h := newClockHome(t)
	if err := h.door.SaveJob(t.Context(), "nightly", nightly("files", "run")); err != nil {
		t.Fatal(err)
	}
	run, err := h.door.RunJob(t.Context(), "nightly")
	if err != nil || run.Outcome != scenarioruntime.JobDone || run.Message != "ok" || !run.Asked {
		t.Fatalf("run = %+v, %v", run, err)
	}
	h.askedFor("scenario start backup", "backup files run")
	if leases, err := h.store.ListDemandLeases(t.Context(), scenarioruntime.DemandLeaseFilter{Statuses: []string{scenarioruntime.DemandLeaseActive}}); err != nil || len(leases) != 0 {
		t.Fatalf("the app is still held after the job: %+v, %v", leases, err)
	}

	h.clock.Advance(time.Minute)
	h.fail["backup files run"] = errors.New("the disk is full")
	if run, err = h.door.RunJob(t.Context(), "nightly"); err != nil || run.Outcome != scenarioruntime.JobFailed || run.Message != "the disk is full" {
		t.Fatalf("a failing run = %+v, %v", run, err)
	}

	jobs, err := h.door.Jobs(t.Context())
	if err != nil || len(jobs) != 1 || jobs[0].Last == nil || jobs[0].Last.Outcome != scenarioruntime.JobFailed {
		t.Fatalf("jobs = %+v, %v", jobs, err)
	}
	if want := time.Date(2026, 12, 26, 2, 0, 0, 0, time.UTC); !jobs[0].NextAt.Equal(want) {
		t.Errorf("next at %s, want %s", jobs[0].NextAt, want)
	}

	if err := h.door.RemoveJob(t.Context(), "nightly"); err != nil {
		t.Fatal(err)
	}
	if jobs, _ = h.door.Jobs(t.Context()); len(jobs) != 0 {
		t.Fatalf("after removing it: %+v", jobs)
	}
	if history, err := h.door.JobHistory(t.Context(), "nightly", 0); err != nil || len(history) != 2 {
		t.Fatalf("its history = %+v, %v", history, err)
	}
	if _, err := h.door.RunJob(t.Context(), "nightly"); !errors.Is(err, ErrNoJob) {
		t.Fatalf("running a job that is gone = %v", err)
	}
}

// tick lets the clock look once and waits for what it started.
func (h *home) tick(clock *Clock) {
	h.t.Helper()
	if err := clock.tick(h.t.Context(), h.store); err != nil {
		h.t.Fatal(err)
	}
	clock.running.Wait()
}

func (h *home) outcomes() string {
	h.t.Helper()
	history, err := h.door.JobHistory(h.t.Context(), "", 0)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, run := range history {
		out = append(out, run.DueAt.Format("Mon 15:04 ")+run.Outcome)
	}
	return strings.Join(out, ", ")
}

func TestTheClockRunsAJobOnceWhenItIsDue(t *testing.T) {
	h := newClockHome(t)
	clock := NewClock(h.door, t.Logf)
	h.tick(clock) // the first look ever starts nothing
	if err := h.door.SaveJob(t.Context(), "nightly", nightly("files", "run")); err != nil {
		t.Fatal(err)
	}
	h.tick(clock)
	h.askedFor()

	h.clock.Set(time.Date(2026, 12, 26, 2, 0, 5, 0, time.UTC))
	h.tick(clock)
	h.askedFor("scenario start backup", "backup files run")
	h.tick(NewClock(h.door, t.Logf)) // also after the supervisor was replaced
	h.askedFor()
	if got := h.outcomes(); got != "Sat 02:00 done" {
		t.Fatalf("history = %s", got)
	}

	job := nightly("files", "run")
	job.On = false
	if err := h.door.SaveJob(t.Context(), "nightly", job); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(24 * time.Hour)
	h.tick(clock)
	h.askedFor()
}

func TestAJobTheComputerSleptThroughRunsOnceWhenItIsStillWanted(t *testing.T) {
	h := newClockHome(t)
	clock := NewClock(h.door, t.Logf)
	h.tick(clock)
	if err := h.door.SaveJob(t.Context(), "nightly", nightly("files", "run")); err != nil {
		t.Fatal(err)
	}

	h.clock.Set(time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)) // off for days, back in the morning
	h.tick(clock)
	h.askedFor("scenario start backup", "backup files run")
	h.clock.Set(time.Date(2026, 12, 30, 20, 0, 0, 0, time.UTC)) // and one evening: too late
	h.tick(clock)
	h.askedFor()
	if got := h.outcomes(); got != "Wed 02:00 missed, Tue 02:00 done" {
		t.Fatalf("history = %s", got)
	}
}

func TestEmbeddedJobHonorsPutAwayAndDoesNotStartAProcess(t *testing.T) {
	h := newClockHome(t)
	h.settings(fields{"apps": fields{"backup": fields{"mode": "put_away"}}})
	h.door.runEmbeddedJob = func(context.Context, string, []string) ([]byte, error) {
		t.Fatal("the app is put away")
		return nil, nil
	}
	if err := h.door.SaveJob(t.Context(), "nightly", nightly("files", "run")); err != nil {
		t.Fatal(err)
	}
	run, err := h.door.RunJob(t.Context(), "nightly")
	if err != nil || run.Outcome != scenarioruntime.JobFailed || run.Message != operatorstate.RefusePutAway("backup").Error() {
		t.Fatalf("put away job = %+v, %v", run, err)
	}
	h.askedFor()
}
