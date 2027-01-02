package firstjob

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// repeatClock is the integration fixture joining the Onboarding first-job
// service to the real controlplane Door and Clock. The runtime registry and
// operator settings are temporary private files; the only process started is
// the synthetic project's own offline Go tests or the test's command fixture.
// The command fixture parses the same repeated CLI line the clock persists and
// calls the Onboarding service in-process instead of starting a live service.
type repeatClock struct {
	t         *testing.T
	project   *syntheticProject
	root      string
	home      string
	dbPath    string
	statePath string
	clock     *repeatTime

	mu         sync.Mutex
	door       *controlplane.Door
	service    *Service
	dispatches []string
	dispatched int
}

// repeatTime is the isolated controllable time function for the clock and the
// operator settings in this test.
type repeatTime struct {
	mu  sync.Mutex
	now time.Time
}

func (c *repeatTime) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *repeatTime) Set(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = at.UTC()
}

const repeatNow = "2026-12-25T12:00:00Z"

func newRepeatClock(t *testing.T) *repeatClock {
	t.Helper()
	project := newSyntheticProject(t)
	root := filepath.Join(project.root, "installation")
	home := filepath.Join(project.root, "runtime-home")
	dbPath := filepath.Join(project.root, "private", "runtime.db")
	statePath := filepath.Join(project.root, "private", operatorstate.StateFile)
	write(t, filepath.Join(root, "scenarios", "vrooli-onboarding", ".vrooli", "service.json"),
		`{"service":{"name":"vrooli-onboarding"},"dependencies":{"resources":{},"scenarios":{}}}`)
	write(t, filepath.Join(root, "scenarios", "vrooli-onboarding", "cli", "manifest.json"),
		`{"name":"vrooli-onboarding","groups":[{"name":"job","commands":[{"name":"start","governance":{"effect":"write","run_eligible":true}}]}]}`)
	write(t, statePath, `{"version":"1.4.0","apps":{"vrooli-onboarding":{"mode":"always_on"}}}`)
	start, err := time.Parse(time.RFC3339, repeatNow)
	if err != nil {
		t.Fatal(err)
	}
	h := &repeatClock{
		t: t, project: project, root: root, home: home, dbPath: dbPath, statePath: statePath,
		clock: &repeatTime{now: start.UTC()},
	}
	h.reopen()
	return h
}

// reopen makes a fresh Door, Clock owner and Onboarding service over the same
// private state and registry. It is a process recreation, not a second
// scheduler: the existing controlplane Clock reads the persisted contract.
func (h *repeatClock) reopen() {
	h.t.Helper()
	state := operatorstate.New(operatorstate.Config{
		RepoRoot:  h.root,
		StatePath: func(context.Context) (string, error) { return h.statePath, nil },
		Now:       h.clock.Now, MayMove: func() (bool, error) { return true, nil },
	})
	h.mu.Lock()
	door := controlplane.OpenWith(h.root, h.home, controlplane.Config{
		DBPath: h.dbPath, Now: h.clock.Now, State: state, RunEmbeddedJob: h.command,
	})
	h.door = door
	h.mu.Unlock()
	svc := h.serviceWith(door)
	h.mu.Lock()
	h.service = svc
	h.mu.Unlock()
}

func (h *repeatClock) serviceWith(clock Clock) *Service {
	h.t.Helper()
	p := h.project
	service := New(Config{
		Projects: Projects{Home: p.home}, Agents: p.agents, Copies: p.copies, Clock: clock, Store: p.store,
		Now: func() time.Time { return today }, Helpers: func(context.Context) []setup.Helper { return p.helpers },
		Preferred: func(context.Context) string { return "" },
	})
	service.every = time.Millisecond
	h.t.Cleanup(func() {
		service.mu.Lock()
		var all []*drive
		for _, one := range service.driving {
			all = append(all, one)
		}
		service.mu.Unlock()
		for _, one := range all {
			one.cancel()
			<-one.done
		}
	})
	return service
}

func (h *repeatClock) tick(clock *controlplane.Clock) error {
	h.t.Helper()
	return clock.Tick(h.t.Context())
}

func (h *repeatClock) command(ctx context.Context, app string, command []string) ([]byte, error) {
	h.t.Helper()
	args := append([]string{app}, command...)
	line := strings.Join(args, " ")
	if len(args) >= 4 && args[0] == "vrooli-onboarding" && args[1] == "job" && args[2] == "start" {
		jobID, choices, wait := parseJobStart(args[3:])
		if !wait {
			return nil, errors.New("scheduled job omitted --wait")
		}
		h.mu.Lock()
		h.dispatches = append(h.dispatches, line)
		h.dispatched++
		attempt := h.dispatched
		service := h.service
		h.mu.Unlock()
		if service == nil {
			return nil, errors.New("the onboarding service is not there")
		}
		run, err := service.Start(ctx, jobID, choices, fmt.Sprintf("clock-repeat-%d", attempt))
		if err != nil {
			return nil, err
		}
		for {
			current, err := service.Get(ctx, run.ID)
			if err != nil {
				return nil, err
			}
			if current.State != Working {
				if current.State != Ready {
					return nil, fmt.Errorf("%s", current.Error)
				}
				return []byte(current.Summary), nil
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(2 * time.Millisecond):
			}
		}
	}
	return nil, fmt.Errorf("the fixture does not answer %q", line)
}

func parseJobStart(args []string) (string, map[string]string, bool) {
	job := ""
	wait := false
	choices := map[string]string{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--job":
			i++
			if i < len(args) {
				job = args[i]
			}
		case "--choice":
			i++
			if i < len(args) {
				if name, value, ok := strings.Cut(args[i], "="); ok {
					choices[name] = value
				}
			}
		case "--wait":
			wait = true
		}
	}
	return job, choices, wait
}

func (h *repeatClock) dispatchCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dispatched
}

func (h *repeatClock) currentDoor() *controlplane.Door {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.door
}

func (h *repeatClock) currentService() *Service {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.service
}

func (h *repeatClock) repeatID(t *testing.T) string {
	t.Helper()
	service := h.currentService()
	saved, err := service.SaveRepeat(t.Context(), "", "fix-tests", map[string]string{"project": "sums", "what": "tell"}, operatorstate.ClockTimes{At: "02:00"}, true)
	if err != nil {
		t.Fatalf("saving the real report repeat: %v", err)
	}
	return saved.ID
}

func TestARealFirstJobRepeatSurvivesRecreationAndConcurrentTicks(t *testing.T) {
	h := newRepeatClock(t)
	ctx := h.t.Context()
	// A first look records the watermark and starts nothing.
	if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
		t.Fatal(err)
	}
	id := h.repeatID(t)
	door := h.currentDoor()
	jobs, err := door.Jobs(ctx)
	if err != nil || len(jobs) != 1 || jobs[0].ID != id || !jobs[0].Job.On || jobs[0].NextAt.IsZero() {
		t.Fatalf("saved repeat is %+v, %v", jobs, err)
	}
	if got := strings.Join(jobs[0].Job.Command, " "); !strings.Contains(got, "job start --job fix-tests") || !strings.Contains(got, "what=tell") || !strings.Contains(got, "--wait") {
		t.Fatalf("the clock command is %q", got)
	}

	// Process recreation over the same private files: the persisted repeat is
	// still there and a new clock owns it.
	h.reopen()
	h.clock.Set(time.Date(2026, 12, 26, 2, 0, 5, 0, time.UTC))
	// Two independent Doors and Clocks look at the same due time together.
	// The shared registry's due-time identity must allow one launch only.
	var waiting sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		door := controlplane.OpenWith(h.root, h.home, controlplane.Config{
			DBPath: h.dbPath, Now: h.clock.Now, RunEmbeddedJob: h.command,
			State: operatorstate.New(operatorstate.Config{
				RepoRoot: h.root, StatePath: func(context.Context) (string, error) { return h.statePath, nil },
				Now: h.clock.Now, MayMove: func() (bool, error) { return true, nil },
			}),
		})
		clock := controlplane.NewClock(door, t.Logf)
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			<-start
			errs <- clock.Tick(ctx)
		}()
	}
	close(start)
	waiting.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := h.dispatchCount(); got != 1 {
		t.Fatalf("concurrent ticks launched %d first jobs, want one", got)
	}
	history, err := h.currentDoor().JobHistory(ctx, id, 0)
	if err != nil || len(history) != 1 || history[0].Outcome != "done" || !strings.Contains(history[0].Message, "1 of 2 tests fails") {
		t.Fatalf("clock history is %+v, %v", history, err)
	}
	if h.project.readOriginal("sum.go") != fixtureBrokenSum || !h.project.did("try") {
		t.Fatal("the report repeat did not run the real offline fixtures")
	}

	// Another recreation at the same due time must not launch it again.
	h.reopen()
	if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
		t.Fatal(err)
	}
	if got := h.dispatchCount(); got != 1 {
		t.Fatalf("recreated clock launched again: %d", got)
	}
	repeats, err := h.currentService().Repeats(ctx, "web-console")
	if err != nil || len(repeats) != 1 || !repeats[0].On || !repeats[0].LastWorked || repeats[0].LastResult != "It worked." || repeats[0].NextAt.IsZero() {
		t.Fatalf("reopened repeat is %+v, %v", repeats, err)
	}
}

func TestDisabledUnavailableAndStaleRepeatsNeverPromiseWork(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		h := newRepeatClock(t)
		if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
			t.Fatal(err)
		}
		id := h.repeatID(t)
		service := h.currentService()
		off, err := service.SaveRepeat(t.Context(), id, "", nil, operatorstate.ClockTimes{At: "02:00"}, false)
		if err != nil || off.On {
			t.Fatalf("disable repeat %+v, %v", off, err)
		}
		jobs, err := h.currentDoor().Jobs(t.Context())
		if err != nil || len(jobs) != 1 || jobs[0].Job.On || !jobs[0].NextAt.IsZero() {
			t.Fatalf("disabled repeat still promises a time: %+v, %v", jobs, err)
		}
		h.clock.Set(time.Date(2026, 12, 26, 2, 0, 5, 0, time.UTC))
		if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
			t.Fatal(err)
		}
		if h.dispatchCount() != 0 || h.project.did("try") {
			t.Fatalf("a disabled repeat ran: %d, %v", h.dispatchCount(), h.project.calls)
		}
		repeats, err := service.Repeats(t.Context(), "web-console")
		if err != nil || len(repeats) != 1 || repeats[0].On || repeats[0].LastResult != "" || !repeats[0].NextAt.IsZero() {
			t.Fatalf("disabled repeat read back as %+v, %v", repeats, err)
		}
	})

	t.Run("unavailable at dispatch", func(t *testing.T) {
		h := newRepeatClock(t)
		if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
			t.Fatal(err)
		}
		id := h.repeatID(t)
		h.project.copies.readyErr = ErrNoDriver
		h.clock.Set(time.Date(2026, 12, 26, 2, 0, 5, 0, time.UTC))
		if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
			t.Fatal(err)
		}
		history, err := h.currentDoor().JobHistory(t.Context(), id, 0)
		if err != nil || len(history) != 1 || history[0].Outcome != "failed" || !strings.Contains(history[0].Message, "driver") {
			t.Fatalf("unavailable repeat history is %+v, %v", history, err)
		}
		if h.project.did("try") || h.project.did("start") || h.project.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatal("an unavailable repeat performed work")
		}
		repeats, err := h.currentService().Repeats(t.Context(), "web-console")
		if err != nil || len(repeats) != 1 || repeats[0].LastWorked || repeats[0].LastResult != "It did not work." {
			t.Fatalf("unavailable repeat read back as %+v, %v", repeats, err)
		}
	})

	t.Run("stale helper terms", func(t *testing.T) {
		h := newRepeatClock(t)
		if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
			t.Fatal(err)
		}
		service := h.currentService()
		saved, err := service.SaveRepeat(t.Context(), "", "fix-tests", map[string]string{"project": "sums", "what": "fix"}, operatorstate.ClockTimes{At: "02:00"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if jobs, err := h.currentDoor().Jobs(t.Context()); err != nil || len(jobs) != 1 || jobs[0].ID != saved.ID {
			t.Fatalf("saved stale repeat is %+v, %v", jobs, err)
		}
		h.project.helpers[0].Role = "different-role"
		h.clock.Set(time.Date(2026, 12, 26, 2, 0, 5, 0, time.UTC))
		if err := h.tick(controlplane.NewClock(h.currentDoor(), t.Logf)); err != nil {
			t.Fatal(err)
		}
		history, err := h.currentDoor().JobHistory(t.Context(), saved.ID, 0)
		if err != nil || len(history) != 1 || history[0].Outcome != "failed" || !strings.Contains(history[0].Message, "changed") {
			t.Fatalf("stale repeat history is %+v, %v", history, err)
		}
		if h.project.did("try") || h.project.did("start") || h.project.readOriginal("sum.go") != fixtureBrokenSum {
			t.Fatal("a stale repeat ran")
		}
		repeats, err := service.Repeats(t.Context(), "web-console")
		if err != nil || len(repeats) != 1 || repeats[0].LastWorked || repeats[0].LastResult != "It did not work." {
			t.Fatalf("stale repeat read back as %+v, %v", repeats, err)
		}
	})
}
