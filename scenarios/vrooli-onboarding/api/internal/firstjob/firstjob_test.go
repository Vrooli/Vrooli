package firstjob

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

var (
	today   = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	errAway = errors.New("not there")
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// project puts a repository with one file in a home folder.
func project(t *testing.T, home, id, file, text string, changed time.Time) {
	t.Helper()
	path := filepath.Join(home, id)
	write(t, filepath.Join(path, ".git", "HEAD"), "ref: refs/heads/main")
	write(t, filepath.Join(path, file), text)
	for _, name := range []string{".git/HEAD", "."} {
		if err := os.Chtimes(filepath.Join(path, name), changed, changed); err != nil {
			t.Fatal(err)
		}
	}
}

func ids(projects []Project) []string {
	var all []string
	for _, one := range projects {
		all = append(all, one.ID)
	}
	return all
}

func TestProjectsAreFoundInTheHomeFolderOnly(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	at := func(days int) time.Time { return today.AddDate(0, 0, -days) }
	project(t, home, "work/api", "go.mod", "module api", at(1))
	project(t, home, "shop", "package.json", `{"scripts":{"test":"vitest run"}}`, at(3))
	project(t, home, "a/b/c/deep", "Cargo.toml", "", at(5))
	project(t, home, "tool", "pyproject.toml", "", at(9))
	write(t, filepath.Join(home, "tool", "tests", "test_a.py"), "")
	if err := os.Chtimes(filepath.Join(home, "tool"), at(9), at(9)); err != nil {
		t.Fatal(err)
	}
	// None of these is a project we can run.
	project(t, home, "a/b/c/d/too-deep", "go.mod", "", at(0))
	project(t, home, "no-tests", "package.json", `{"scripts":{"build":"tsc"}}`, at(0))
	project(t, home, "empty-tests", "package.json", `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`, at(0))
	project(t, home, "words", "README.md", "", at(0))
	project(t, home, ".cache/hidden", "go.mod", "", at(0))
	project(t, home, "shop/node_modules/left", "go.mod", "", at(0))
	project(t, home, "Vrooli", "go.mod", "", at(0))
	write(t, filepath.Join(home, "no-history", "go.mod"), "")
	project(t, outside, "secret", "go.mod", "", at(0))
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(home, "link")); err != nil {
		t.Skip("no links here")
	}
	for _, name := range []string{"shop"} {
		if err := os.Chtimes(filepath.Join(home, name), at(3), at(3)); err != nil {
			t.Fatal(err)
		}
	}
	finder := Projects{Home: home, Skip: []string{filepath.Join(home, "Vrooli")}}
	if got, want := ids(finder.Find(context.Background())), []string{"work/api", "shop", "a/b/c/deep", "tool"}; !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
	for _, id := range []string{"", ".", "..", "../" + filepath.Base(outside) + "/secret", "link", "/etc", filepath.Join(outside, "secret"), "words", "no-history", "work", "Vrooli", ".cache/hidden", "shop/node_modules/left", "work/../shop"} {
		if _, err := finder.Open(id); !errors.Is(err, ErrProject) {
			t.Errorf("%q opens: %v", id, err)
		}
	}
	if one, err := finder.Open("work/api"); err != nil || one.Name != "api" {
		t.Errorf("%+v, %v", one, err)
	}
}

func TestLookingForProjectsEnds(t *testing.T) {
	home := t.TempDir()
	project(t, home, "one", "go.mod", "", today)
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if got := (Projects{Home: home}).Find(ended); len(got) != 0 {
		t.Errorf("it goes on after its end: %v", ids(got))
	}
}

func TestTheProjectsOwnToolRunsItsTests(t *testing.T) {
	home := t.TempDir()
	for lock, want := range map[string]string{"": "npm test", "pnpm-lock.yaml": "pnpm test", "yarn.lock": "yarn test"} {
		name := "p" + strings.ReplaceAll(lock, ".", "-")
		project(t, home, name, "package.json", `{"scripts":{"test":"jest"}}`, today)
		if lock != "" {
			write(t, filepath.Join(home, name, lock), "")
		}
		one, err := (Projects{Home: home}).Open(name)
		if err != nil || strings.Join(one.kit.Command, " ") != want {
			t.Errorf("%s runs %v, %v", lock, one.kit.Command, err)
		}
	}
}

func TestWhenAProjectWasChanged(t *testing.T) {
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.Local) // A Friday.
	for want, at := range map[string]time.Time{
		"Changed today.": now.Add(-30 * time.Minute), "Changed yesterday.": now.Add(-2 * time.Hour), "Changed on Tuesday.": now.AddDate(0, 0, -3),
		"Changed on 2 November.": time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local), "Changed in March 2025.": time.Date(2025, 3, 2, 9, 0, 0, 0, time.Local),
	} {
		if got := ago(at, now); got != want {
			t.Errorf("%v is %q, want %q", at, got, want)
		}
	}
}

func kit(id string) toolkit {
	return kits.Toolkits[slices.IndexFunc(kits.Toolkits, func(kit toolkit) bool { return kit.ID == id })]
}

func TestTestsAreCounted(t *testing.T) {
	event := func(action, test string) string {
		return `{"Action":"` + action + `","Package":"p","Test":"` + test + `"}` + "\n"
	}
	for name, one := range map[string]struct {
		kit  string
		said Said
		want Checks
	}{
		"go, parts count and their parent does not": {"go", Said{ExitCode: 1, Output: event("pass", "TestA") + event("fail", "TestB/one") + event("pass", "TestB/two") + event("fail", "TestB") + event("fail", "")}, Checks{Passed: 2, Failed: 1, Counted: true, Failing: []string{"TestB/one"}}},
		"go, a package that does not build":         {"go", Said{ExitCode: 1, Output: event("pass", "TestA") + `{"Action":"fail","Package":"broken"}`}, Checks{Passed: 1, Failed: 1, Counted: true, Failing: []string{"broken"}}},
		"vitest":                                    {"node", Said{ExitCode: 1, Output: " Test Files  1 failed | 2 passed (3)\n\x1b[2m      Tests \x1b[22m \x1b[31m2 failed\x1b[39m | 41 passed (43)\n"}, Checks{Passed: 41, Failed: 2, Counted: true}},
		"jest":                                      {"node", Said{ExitCode: 1, Output: "Tests:       1 failed, 1 skipped, 9 passed, 11 total\n"}, Checks{Passed: 9, Failed: 1, Counted: true}},
		"mocha":                                     {"node", Said{Output: "  12 passing (30ms)\n"}, Checks{Passed: 12, Counted: true}},
		"node's own":                                {"node", Said{ExitCode: 1, Output: "ℹ pass 7\nℹ fail 1\n"}, Checks{Passed: 7, Failed: 1, Counted: true}},
		"rust adds up":                              {"rust", Said{Output: "test result: ok. 3 passed; 0 failed;\ntest result: ok. 4 passed; 0 failed;\n"}, Checks{Passed: 7, Counted: true}},
		"python":                                    {"python", Said{ExitCode: 1, Output: "2 failed, 8 passed, 1 warning in 0.12s\n"}, Checks{Passed: 8, Failed: 2, Counted: true}},
		"words nobody knows, good exit":             {"node", Said{Output: "all fine"}, Checks{}},
		"words nobody knows, bad exit":              {"node", Said{ExitCode: 3, Output: "oh no"}, Checks{}},
		"a bad end is never all good":               {"python", Said{ExitCode: 2, Output: "8 passed"}, Checks{Passed: 8}},
		"too slow is not a result":                  {"python", Said{TimedOut: true, Output: "8 passed"}, Checks{Passed: 8}},
		"empty suite":                               {"python", Said{Output: "0 passed"}, Checks{}},
	} {
		got := kit(one.kit).count(one.said)
		if got.Passed != one.want.Passed || got.Failed != one.want.Failed || got.Counted != one.want.Counted || !slices.Equal(got.Failing, one.want.Failing) {
			t.Errorf("%s: %+v, want %+v", name, got, one.want)
		}
	}
}

func TestAnAgentReadsTheEndInPlainText(t *testing.T) {
	output := `{"Action":"output","Output":"want 4\n"}` + "\n" + `{"Action":"output","Output":"got 5\n"}`
	if got := kit("go").tail(Said{Output: output}, 100); got != "want 4\ngot 5" {
		t.Errorf("it reads %q", got)
	}
	if got := kit("rust").tail(Said{Output: strings.Repeat("é", 50)}, 11); got != "..."+strings.Repeat("é", 5) {
		t.Errorf("it reads %q", got)
	}
}

// workshop is a small computer: agents, copies and a clock in memory.
type workshop struct {
	t              *testing.T
	mu             sync.Mutex
	home           string
	store          *Store
	helpers        []setup.Helper
	before         Said
	after          Said
	files          []File
	patch          string
	duringTest     string
	duringDecision string
	approvedPatch  string
	rejectedPatch  string
	progress       []Progress
	tasks          []Task
	calls          []string
	silent         error
	agents         error
	keepErr        error
	undoErr        error
	// said is what the person answered in the app itself.
	said Decision
	// hold keeps the agent working until it is closed.
	hold chan struct{}
	jobs map[string]controlplane.Job
	last map[string]*controlplane.JobRun
}

func (w *workshop) note(call string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, call)
}

func (w *workshop) did(call string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Contains(w.calls, call)
}

type agents struct{ *workshop }

func (a agents) Ready(context.Context) error { return a.agents }
func (a agents) Register(context.Context, Task) (string, error) {
	a.note("register")
	return "task-1", nil
}
func (a agents) Start(_ context.Context, task Task) (string, error) {
	a.note("start")
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tasks = append(a.tasks, task)
	return "run-1", nil
}

func (a agents) Progress(_ context.Context, _ string, after int64) (Progress, error) {
	if a.hold != nil {
		select {
		case <-a.hold:
		default:
			return Progress{Copy: "copy-1", Next: after}, nil
		}
	}
	if after >= int64(len(a.progress)) {
		return Progress{Copy: "copy-1", Ended: true, Next: after}, nil
	}
	now := a.progress[after]
	now.Next = after + 1
	return now, nil
}
func (a agents) Review(context.Context, string) (Review, error) {
	return Review{Files: a.files, PatchSHA256: a.patch}, nil
}
func (a agents) Keep(_ context.Context, _ string, digest string) error {
	a.approvedPatch = digest
	a.note("keep")
	if a.duringDecision != "" {
		a.patch = a.duringDecision
	}
	return a.keepErr
}
func (a agents) Discard(_ context.Context, _ string, digest string) error {
	a.rejectedPatch = digest
	a.note("discard")
	if a.duringDecision != "" {
		a.patch = a.duringDecision
	}
	return a.keepErr
}
func (a agents) Decided(context.Context, string) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.said, nil
}
func (a agents) Stop(context.Context, string) error { a.note("stop"); return nil }

type boxes struct{ *workshop }

func (b boxes) Ready(context.Context) error { return b.silent }
func (b boxes) Try(context.Context, string, []string, map[string]string) (Said, error) {
	b.note("try")
	return b.before, nil
}
func (b boxes) Again(context.Context, string, string, []string, map[string]string) (Said, error) {
	b.note("again")
	if b.duringTest != "" {
		b.patch = b.duringTest
	}
	return b.after, nil
}
func (b boxes) CanUndo(context.Context, string) (bool, error) { return b.undoErr == nil, nil }
func (b boxes) Undo(context.Context, string) error            { b.note("undo"); return b.undoErr }

func (w *workshop) Jobs(context.Context) ([]controlplane.JobStatus, error) {
	var list []controlplane.JobStatus
	for id, job := range w.jobs {
		list = append(list, controlplane.JobStatus{ID: id, Job: job, Last: w.last[id]})
	}
	return list, nil
}
func (w *workshop) SaveJob(_ context.Context, id string, job controlplane.Job) error {
	w.jobs[id] = job
	return nil
}
func (w *workshop) RemoveJob(_ context.Context, id string) error { delete(w.jobs, id); return nil }

func newWorkshop(t *testing.T) *workshop {
	yes := true
	dir := t.TempDir()
	w := &workshop{
		t: t, home: t.TempDir(), jobs: map[string]controlplane.Job{}, last: map[string]*controlplane.JobRun{},
		store:   &Store{Dir: func(context.Context) (string, error) { return dir, nil }},
		helpers: []setup.Helper{{ID: "claude", Name: "Claude Code", Here: true, SignedIn: &yes, Role: "code.default.claude"}},
		before:  Said{ExitCode: 1, Output: "2 failed, 8 passed"}, after: Said{Output: "10 passed"},
		patch: strings.Repeat("a", 64),
		files: []File{{Path: "sum.py", Added: 1, Removed: 1, Diff: "-a\n+b"}},
	}
	project(t, w.home, "sums", "setup.py", "", today)
	write(t, filepath.Join(w.home, "sums", "tests", "test_sum.py"), "")
	return w
}

func (w *workshop) service() *Service {
	service := New(Config{
		Projects: Projects{Home: w.home}, Agents: agents{w}, Copies: boxes{w}, Clock: w, Store: w.store, Now: func() time.Time { return today },
		Helpers: func(context.Context) []setup.Helper { return w.helpers }, Preferred: func(context.Context) string { return "" },
	})
	service.every = time.Millisecond
	w.t.Cleanup(func() {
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

func (w *workshop) wait(service *Service, id string) Run {
	w.t.Helper()
	for range 5000 {
		run, err := service.Get(context.Background(), id)
		if err != nil {
			w.t.Fatal(err)
		}
		if run.State != Working {
			return run
		}
		time.Sleep(time.Millisecond)
	}
	w.t.Fatal("it does not end")
	return Run{}
}

func (w *workshop) run(choices map[string]string) (*Service, Run) {
	w.t.Helper()
	service := w.service()
	if choices["project"] == "" {
		choices["project"] = "sums"
	}
	started, err := service.Start(context.Background(), "fix-tests", choices, "key")
	if err != nil {
		w.t.Fatal(err)
	}
	return service, w.wait(service, started.ID)
}

func text(run Run) string {
	var all []string
	for _, line := range run.Lines {
		all = append(all, line.Text)
	}
	return strings.Join(all, " ")
}

func TestAJobWorksOnACopyAndWaitsForAYes(t *testing.T) {
	w := newWorkshop(t)
	w.progress = []Progress{
		{Copy: "copy-1", Acts: []Act{{Kind: Reads, Subject: filepath.Join("/box", w.home, "sums", "sum.py")}, {Kind: Runs, Subject: "ls -la"}}},
		{Copy: "copy-1", Acts: []Act{{Kind: Writes, Subject: "sum.py"}, {Kind: Runs, Subject: "bash -c 'python3 -m pytest -q'"}, {Kind: Reads, Subject: "/etc/hosts"}}},
	}
	service, run := w.run(map[string]string{})
	if run.State != Ready || run.Before.Failed != 2 || run.After.Failed != 0 || len(run.Files) != 1 {
		t.Fatalf("it ends as %+v", run)
	}
	if want := "Running tests on a copy of sums. 2 of 10 tests fail. Claude Code looks for the cause. Reads sum.py. Changes sum.py. Runs the tests again. Checking the result ourselves. All 10 tests pass."; text(run) != want {
		t.Errorf("it says\n%s\nwant\n%s", text(run), want)
	}
	if w.did("keep") {
		t.Fatal("it was saved without a yes")
	}
	task := w.tasks[0]
	if task.Role != "code.default.claude" || task.Folder != filepath.Join(w.home, "sums") || strings.ContainsAny(task.Prompt, "{}") || !strings.Contains(task.Prompt, "2 failed, 8 passed") || !strings.Contains(task.Prompt, "python3 -m pytest") {
		t.Errorf("the agent is told %+v", task)
	}
	if run, err := service.Keep(context.Background(), run.ID); err != nil || run.State != Kept || !service.CanUndo(context.Background(), run) {
		t.Fatalf("keep gives %s, %v", run.State, err)
	}
	if run, err := service.Undo(context.Background(), run.ID); err != nil || run.State != Undone || service.CanUndo(context.Background(), run) {
		t.Errorf("undo gives %s, %v", run.State, err)
	}
	// The same answer twice is one answer, and another one comes too late.
	if run, err := service.Undo(context.Background(), run.ID); err != nil || run.State != Undone {
		t.Errorf("a second undo gives %s, %v", run.State, err)
	}
	if _, err := service.Keep(context.Background(), run.ID); !errors.Is(err, ErrState) {
		t.Errorf("keeping what was undone gives %v", err)
	}
}

// The app with the agents may want the answer itself. Then we say where, and take
// over what was said there.
func TestAnAnswerGivenInTheOtherAppCounts(t *testing.T) {
	for said, want := range map[Decision]State{SaidYes: Kept, SaidNo: Discarded} {
		w := newWorkshop(t)
		service, run := w.run(map[string]string{})
		service.Page = func(_ context.Context, run string) string { return "http://agents/runs/" + run }
		w.keepErr = ErrAskThere
		if _, err := service.Keep(context.Background(), run.ID); !errors.Is(err, ErrAskThere) || !strings.Contains(err.Error(), "http://agents/runs/run-1") || strings.Contains(err.Error(), "changed") {
			t.Errorf("it says %v", err)
		}
		if run, _ := service.Get(context.Background(), run.ID); run.State != Ready {
			t.Errorf("without an answer it is %s", run.State)
		}
		w.mu.Lock()
		w.said = said
		w.mu.Unlock()
		if run, err := service.Get(context.Background(), run.ID); err != nil || run.State != want {
			t.Errorf("after the answer there it is %s, %v", run.State, err)
		}
	}
}

func TestACopyThatIsStillThereIsSaid(t *testing.T) {
	w := newWorkshop(t)
	service, run := w.run(map[string]string{})
	w.keepErr = ErrAskThere
	if _, err := service.Discard(context.Background(), run.ID); !errors.Is(err, ErrAskThere) || !strings.Contains(err.Error(), "discard it there") {
		t.Errorf("unconfirmed discard: %v", err)
	}
	if current, err := service.Get(t.Context(), run.ID); err != nil || current.State != Ready || w.rejectedPatch != run.PatchSHA256 {
		t.Fatalf("refusal changed the review: %s, %v", current.State, err)
	}
	w.said = SaidNo
	if current, err := service.Get(t.Context(), run.ID); err != nil || current.State != Discarded {
		t.Fatalf("external refusal was lost: %s, %v", current.State, err)
	}
}

func TestUndoNamesWhatWasChangedSince(t *testing.T) {
	w := newWorkshop(t)
	service, run := w.run(map[string]string{})
	if _, err := service.Keep(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	w.undoErr = &ChangedSince{Files: []string{"sum.py"}}
	_, err := service.Undo(context.Background(), run.ID)
	var changed *ChangedSince
	if !errors.As(err, &changed) || !strings.Contains(err.Error(), "sum.py") {
		t.Errorf("it says %v", err)
	}
	if run, _ := service.Get(context.Background(), run.ID); run.State != Kept {
		t.Errorf("it is %s", run.State)
	}
}

func TestTellingNeedsNoAgent(t *testing.T) {
	w := newWorkshop(t)
	w.helpers, w.agents = nil, errAway
	_, run := w.run(map[string]string{"what": "tell"})
	if run.State != Ready || len(run.Files) != 0 || w.did("start") || run.Summary != "2 of 10 tests fail. Nothing was changed." {
		t.Errorf("it ends as %+v", run)
	}
}

func TestNothingToFixUsesNoAgent(t *testing.T) {
	w := newWorkshop(t)
	w.before = Said{Output: "10 passed"}
	service, run := w.run(map[string]string{})
	if run.State != Ready || w.did("start") || run.Summary != "All 10 tests pass. There is nothing to fix." {
		t.Errorf("it ends as %+v", run)
	}
	if _, err := service.Keep(context.Background(), run.ID); !errors.Is(err, ErrState) {
		t.Errorf("nothing can be kept: %v", err)
	}
}

// Saved by itself only when every test passes, and still possible to undo.
func TestSavingByItself(t *testing.T) {
	for name, one := range map[string]struct {
		after   Said
		keepErr error
		want    State
	}{
		"all pass":            {Said{Output: "10 passed"}, nil, Kept},
		"one still fails":     {Said{ExitCode: 1, Output: "1 failed, 9 passed"}, nil, Ready},
		"the project changed": {Said{Output: "10 passed"}, errAway, Ready},
	} {
		w := newWorkshop(t)
		w.after, w.keepErr = one.after, one.keepErr
		service, run := w.run(map[string]string{"ask": "save"})
		if run.State != one.want || (one.want == Kept) != service.CanUndo(context.Background(), run) {
			t.Errorf("%s: it ends as %+v", name, run)
		}
	}
}

func TestWhatIsMissingIsSaidWithTheFreeWayFirst(t *testing.T) {
	no := false
	start := func(w *workshop) string {
		_, err := w.service().Start(context.Background(), "fix-tests", map[string]string{"project": "sums"}, "key")
		var blocked *Blocked
		if !errors.As(err, &blocked) || w.did("start") {
			t.Fatalf("it starts: %v", err)
		}
		return err.Error()
	}
	w := newWorkshop(t)
	w.helpers = nil
	if said := start(w); !strings.HasPrefix(said, "No coding agent works on this computer yet.") || strings.Index(said, "That is free") > strings.Index(said, "add one") {
		t.Errorf("it says %q", said)
	}
	w = newWorkshop(t)
	w.helpers[0].SignedIn, w.helpers[0].Missing = &no, "You are signed out of it."
	if said := start(w); !strings.HasPrefix(said, "Claude Code cannot work yet. You are signed out of it.") || !strings.Contains(said, "That is free") {
		t.Errorf("it says %q", said)
	}
	w = newWorkshop(t)
	w.silent, w.agents = errAway, errAway
	if said := start(w); !strings.Contains(said, "safe copies does not answer") || !strings.Contains(said, "gives work to coding agents does not answer") {
		t.Errorf("it says %q", said)
	}
}

func TestStartingTwiceIsOneRun(t *testing.T) {
	w := newWorkshop(t)
	w.hold = make(chan struct{})
	service := w.service()
	choices := map[string]string{"project": "sums"}
	first, err := service.Start(context.Background(), "fix-tests", choices, "one")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := service.Start(context.Background(), "fix-tests", choices, "one"); err != nil || again.ID != first.ID {
		t.Errorf("the same yes gives %s, %v", again.ID, err)
	}
	if _, err := service.Start(context.Background(), "fix-tests", choices, "two"); !errors.Is(err, ErrState) {
		t.Errorf("a second job on one project gives %v", err)
	}
	close(w.hold)
	w.wait(service, first.ID)
}

func TestAnswersThatAreNotInTheListAreRefused(t *testing.T) {
	w := newWorkshop(t)
	for name, choices := range map[string]map[string]string{
		"no project": {}, "outside": {"project": "../x"}, "odd answer": {"project": "sums", "what": "fly"}, "odd question": {"project": "sums", "colour": "red"}, "odd agent": {"project": "sums", "who": "nobody"},
	} {
		if _, err := w.service().Start(context.Background(), "fix-tests", choices, name); !errors.Is(err, ErrChoice) && !errors.Is(err, ErrProject) {
			t.Errorf("%s gives %v", name, err)
		}
	}
	if _, err := w.service().Start(context.Background(), "nothing", nil, "k"); !errors.Is(err, ErrNoJob) {
		t.Errorf("an unknown job gives %v", err)
	}
}

func TestStoppingThrowsTheCopyAway(t *testing.T) {
	w := newWorkshop(t)
	w.hold = make(chan struct{})
	service := w.service()
	started, err := service.Start(context.Background(), "fix-tests", map[string]string{"project": "sums"}, "key")
	if err != nil {
		t.Fatal(err)
	}
	for !w.did("start") {
		time.Sleep(time.Millisecond)
	}
	for range 5000 {
		if run, _ := service.Get(context.Background(), started.ID); run.AgentRun != "" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	run, err := service.Stop(context.Background(), started.ID)
	if err != nil || run.State != Stopped || !w.did("stop") || !w.did("discard") {
		t.Errorf("it is %+v, %v, after %v", run, err, w.calls)
	}
	if _, err := service.Stop(context.Background(), started.ID); !errors.Is(err, ErrState) {
		t.Errorf("a second stop gives %v", err)
	}
	if run, _ := service.Get(context.Background(), started.ID); run.State != Stopped {
		t.Errorf("it is %s after that", run.State)
	}
}

func TestAFailedAgentLeavesTheProjectAlone(t *testing.T) {
	w := newWorkshop(t)
	w.progress = []Progress{{Copy: "copy-1", Ended: true, Failed: true, Why: "token expired: abc"}}
	_, run := w.run(map[string]string{})
	if run.State != Failed || !w.did("discard") || run.Next == "" || strings.Contains(run.Error+run.Next, "abc") {
		t.Errorf("it ends as %+v", run)
	}
	w = newWorkshop(t)
	w.files = nil
	if _, run := w.run(map[string]string{}); run.State != Failed || run.Error != "The coding agent found no fix, so nothing was changed." {
		t.Errorf("without a change it ends as %+v", run)
	}
}

// The program may be started again in the middle. The work goes on, and no second
// agent is paid.
func TestARunGoesOnAfterARestart(t *testing.T) {
	w := newWorkshop(t)
	checks := Checks{Passed: 8, Failed: 2, Counted: true}
	cut := Run{ID: "20261225T120000-0123456789ab", Key: "key", Job: "fix-tests", State: Working, Stage: stageFix, AgentRun: "run-1", Before: &checks, Choices: map[string]string{"project": "sums", "what": "fix", "ask": "show"}, StartedAt: today}
	if err := w.store.Save(cut); err != nil {
		t.Fatal(err)
	}
	if run := w.wait(w.service(), cut.ID); run.State != Ready || w.did("start") || w.did("try") {
		t.Errorf("it ends as %+v after %v", run, w.calls)
	}
}

func TestRestartWhileDispatchingReusesTheRegisteredTask(t *testing.T) {
	w := newWorkshop(t)
	run := Run{ID: "20261225T120000-0123456789ab", Key: "key", Job: "fix-tests", AgentTask: "accepted-task", State: Working, Stage: stageFix, Before: &Checks{Failed: 2, Passed: 8, Counted: true}, Role: w.helpers[0].Role, Choices: map[string]string{"project": "sums", "what": "fix", "who": w.helpers[0].ID, "ask": "show"}, StartedAt: today}
	if err := w.store.Save(run); err != nil {
		t.Fatal(err)
	}
	ended := w.wait(w.service(), run.ID)
	if ended.State != Ready || w.did("register") || len(w.tasks) != 1 || w.tasks[0].Key != run.ID || w.tasks[0].ID != run.AgentTask {
		t.Errorf("retry changed the request: %v, %+v", ended, w.tasks)
	}
}

func TestOnlyRunsAreRead(t *testing.T) {
	w := newWorkshop(t)
	for _, id := range []string{"", "../settings", "20261225T120000-0123456789ab"} {
		if _, err := w.store.Load(id); !errors.Is(err, ErrNoRun) {
			t.Errorf("%q gives %v", id, err)
		}
	}
	dir, _ := w.store.folder()
	write(t, filepath.Join(dir, "20261225T120000-000000000000.json"), "{half")
	if err := w.store.Save(Run{ID: "20261225T120001-000000000000"}); err != nil {
		t.Fatal(err)
	}
	if runs, err := w.store.List(); err != nil || len(runs) != 1 {
		t.Errorf("one broken file hides the rest: %v, %v", runs, err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dir, "20261225T120001-000000000000.json")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("others can read a run: %v, %v", info.Mode(), err)
		}
	}
}

func TestTheFormIsFilledIn(t *testing.T) {
	w := newWorkshop(t)
	form, err := w.service().Form(context.Background(), "web-console")
	if err != nil || len(form.GetBlockers()) != 0 {
		t.Fatalf("%v, %v", form.GetBlockers(), err)
	}
	if got, want := setup.Read(form.GetParagraph(), form.GetRules()), "Run the tests in sums and fix what fails. Claude Code does the work. Show me before saving."; got != want {
		t.Errorf("it reads %q, want %q", got, want)
	}
	if form, err := w.service().Form(context.Background(), "image-tools"); err != nil || form.GetJobId() != "" {
		t.Errorf("an app without a job gives %v, %v", form, err)
	}
	// The agents that do not work yet are shown too, each with what it needs.
	away := setup.Helper{ID: "away", Name: "Away", Cost: "You pay.", Missing: "It is not on this computer yet.", MendURL: "https://example.com/away"}
	w.helpers = append(w.helpers, away)
	form, _ = w.service().Form(context.Background(), "web-console")
	who := form.GetRules()[slices.IndexFunc(form.GetRules(), func(rule *setupv1.Rule) bool { return rule.GetId() == "who" })]
	if last := who.GetChoices()[1]; who.GetValue() != "claude" || last.GetAvailable() || last.GetDetail() != away.Missing || form.GetHelpers()[1].GetMendUrl() != away.MendURL {
		t.Errorf("it is offered as %v, %v", who, form.GetHelpers())
	}
	w.home, w.helpers = t.TempDir(), []setup.Helper{away}
	form, _ = w.service().Form(context.Background(), "web-console")
	if len(form.GetBlockers()) != 2 {
		t.Errorf("on an empty computer it says %v", form.GetBlockers())
	}
}

func TestARepeatIsALineTheTerminalKnows(t *testing.T) {
	w := newWorkshop(t)
	w.jobs["app-updates"] = controlplane.Job{App: "vrooli-onboarding", Command: []string{"setup", "update-apps"}}
	service, ctx := w.service(), context.Background()
	weekly := operatorstate.ClockTimes{At: "02:00", Days: []string{"sun"}}
	saved, err := service.SaveRepeat(ctx, "", "fix-tests", map[string]string{"project": "sums", "ask": "save"}, weekly, true)
	if err != nil {
		t.Fatal(err)
	}
	job := w.jobs[saved.ID]
	if want := "job start --job fix-tests --choice ask=save --choice helper-terms=code.default.claude@included --choice project=sums --choice what=fix --choice who=claude --wait"; strings.Join(job.Command, " ") != want || job.App != "vrooli-onboarding" {
		t.Errorf("the clock runs %v of %s", job.Command, job.App)
	}
	if saved.Title != "Run the tests in sums and fix what fails" || saved.App != "web-console" {
		t.Errorf("it is %+v", saved)
	}
	if list, err := service.Repeats(ctx, "web-console"); err != nil || len(list) != 1 {
		t.Errorf("the list is %v, %v", list, err)
	}
	if list, _ := service.Repeats(ctx, "image-tools"); len(list) != 0 {
		t.Errorf("another app has %v", list)
	}
	if changed, err := service.SaveRepeat(ctx, saved.ID, "fix-tests", map[string]string{"project": "sums"}, weekly, false); err != nil || changed.ID != saved.ID || changed.On {
		t.Errorf("a change gives %+v, %v", changed, err)
	}
	// Another job on the clock is not ours to change.
	if err := service.RemoveRepeat(ctx, "app-updates"); !errors.Is(err, ErrNoRepeat) {
		t.Errorf("removing another job gives %v", err)
	}
	if _, err := service.SaveRepeat(ctx, "app-updates", "fix-tests", map[string]string{"project": "sums"}, weekly, true); !errors.Is(err, ErrNoRepeat) {
		t.Errorf("replacing another job gives %v", err)
	}
	if _, err := service.SaveRepeat(ctx, "", "fix-tests", map[string]string{"project": "sums"}, operatorstate.ClockTimes{At: "late"}, true); !errors.Is(err, ErrChoice) {
		t.Errorf("an odd time gives %v", err)
	}
	if err := service.RemoveRepeat(ctx, saved.ID); err != nil || len(w.jobs) != 1 {
		t.Errorf("removing leaves %v, %v", w.jobs, err)
	}
}

func TestRepeatRefusesAChangedPriceOrRole(t *testing.T) {
	for _, change := range []string{"price", "role"} {
		w := newWorkshop(t)
		s := w.service()
		repeat, err := s.SaveRepeat(t.Context(), "", "fix-tests", map[string]string{"project": "sums"}, operatorstate.ClockTimes{At: "09:00"}, true)
		if err != nil {
			t.Fatal(err)
		}
		args := w.jobs[repeat.ID].Command
		answers := map[string]string{}
		for i, arg := range args {
			if arg == "--choice" {
				k, v, _ := strings.Cut(args[i+1], "=")
				answers[k] = v
			}
		}
		switch change {
		case "price":
			w.helpers[0].Extra = true
		case "role":
			w.helpers[0].Role = "different"
		}
		if _, err := s.Start(t.Context(), "fix-tests", answers, change); err == nil || !strings.Contains(err.Error(), "cost has changed") || w.did("try") || w.did("start") {
			t.Errorf("a repeat could run after a %s change: %v", change, err)
		}
	}
}

type delayedStop struct {
	agents
	stopping, finish chan struct{}
}

func (a delayedStop) Stop(ctx context.Context, _ string) error {
	close(a.stopping)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-a.finish:
		return errors.New("not confirmed")
	}
}

func TestPollingWhileStoppingCannotResumeTheJob(t *testing.T) {
	w := newWorkshop(t)
	s := w.service()
	a := delayedStop{agents{w}, make(chan struct{}), make(chan struct{})}
	s.Agents = a
	cut := Run{ID: "20261225T120000-0123456789ab", Job: "fix-tests", State: Working, Stage: stageFix, AgentRun: "run-1", Choices: map[string]string{"project": "sums"}}
	if err := s.Store.Save(cut); err != nil {
		t.Fatal(err)
	}
	result := make(chan Run, 1)
	go func() { run, _ := s.Stop(t.Context(), cut.ID); result <- run }()
	select {
	case <-a.stopping:
	case <-time.After(3 * time.Second):
		t.Fatal("did not try to stop")
	}
	polled, err := s.Get(t.Context(), cut.ID)
	_, second := s.Stop(t.Context(), cut.ID)
	close(a.finish)
	ended := <-result
	if err != nil || polled.State != Working || !errors.Is(second, ErrState) || ended.State != Failed || ended.Next == "" || !strings.Contains(ended.Error, "could not confirm") || w.did("discard") || w.did("again") {
		t.Errorf("stopping: %+v, %v, %v, %+v, %v", polled, err, second, ended, w.calls)
	}
}

func TestALastResultIsSaidInWords(t *testing.T) {
	job, _ := jobByID("fix-tests")
	for outcome, want := range map[string]string{"done": "It worked.", "failed": "It did not work.", "missed": "It did not run, because this computer was off or asleep."} {
		status := controlplane.JobStatus{Last: &controlplane.JobRun{Outcome: outcome}}
		if got := repeatOf(status, job); got.LastResult != want || got.LastWorked != (outcome == "done") {
			t.Errorf("%s is %+v", outcome, got)
		}
	}
	if repeatOf(controlplane.JobStatus{}, job).LastResult != "" {
		t.Error("a job that never ran has a result")
	}
}

// The command in the data files really counts what a real test run says.
func TestARealTestRunIsCounted(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go here")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module sums\n\ngo 1.21\n")
	write(t, filepath.Join(dir, "sum_test.go"), "package sums\n\nimport \"testing\"\n\nfunc TestGood(t *testing.T) {}\nfunc TestBad(t *testing.T) { t.Error(\"no\") }\n")
	command := exec.Command(kit("go").Command[0], kit("go").Command[1:]...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	output, _ := command.Output()
	if got := kit("go").count(Said{ExitCode: command.ProcessState.ExitCode(), Output: string(output)}); got.Passed != 1 || got.Failed != 1 || !slices.Equal(got.Failing, []string{"TestBad"}) {
		t.Errorf("counted %+v in %s", got, output)
	}
}

func TestARepeatNeedsVerifiedReadiness(t *testing.T) {
	schedule := operatorstate.ClockTimes{At: "02:00"}
	w := newWorkshop(t)
	w.silent = ErrNoDriver
	service := w.service()
	for _, what := range []string{"fix", "tell"} {
		_, err := service.SaveRepeat(t.Context(), "", "fix-tests", map[string]string{"project": "sums", "what": what}, schedule, true)
		var blocked *Blocked
		if !errors.As(err, &blocked) || !strings.Contains(err.Error(), "driver") || len(w.jobs) != 0 {
			t.Errorf("repeat with no copy driver (%s): %v, %v", what, err, w.jobs)
		}
	}

	w = newWorkshop(t)
	w.agents = errAway
	service = w.service()
	if _, err := service.SaveRepeat(t.Context(), "", "fix-tests", map[string]string{"project": "sums", "what": "fix"}, schedule, true); err == nil || !strings.Contains(err.Error(), "coding agents does not answer") || len(w.jobs) != 0 {
		t.Fatalf("a fix repeat was promised without its worker: %v, %v", err, w.jobs)
	}
	saved, err := service.SaveRepeat(t.Context(), "", "fix-tests", map[string]string{"project": "sums", "what": "tell"}, schedule, true)
	if err != nil || len(w.jobs) != 1 {
		t.Fatalf("a report repeat with a ready copy: %+v, %v, %v", saved, err, w.jobs)
	}
	before := slices.Clone(w.jobs[saved.ID].Command)

	// Turning a repeat off must not need the unavailable apps or project.
	w.silent, w.home = ErrNoDriver, t.TempDir()
	off, err := service.SaveRepeat(t.Context(), saved.ID, "", nil, schedule, false)
	if err != nil || off.On || w.jobs[saved.ID].On || !slices.Equal(w.jobs[saved.ID].Command, before) {
		t.Fatalf("stopping a repeat was blocked: %+v, %v, %v", off, err, w.jobs[saved.ID])
	}
	if _, err := service.SaveRepeat(t.Context(), "not-ours", "", nil, schedule, false); !errors.Is(err, ErrNoRepeat) {
		t.Errorf("stopping another job gives %v", err)
	}
}

func TestAWorkerWithoutARoleIsUnavailableWithGuidance(t *testing.T) {
	w := newWorkshop(t)
	w.helpers[0].Role = ""
	service := w.service()
	form, err := service.Form(t.Context(), "web-console")
	if err != nil || len(form.GetBlockers()) == 0 || !strings.Contains(strings.Join(form.GetBlockers(), " "), "no role") {
		t.Fatalf("form blockers %v, %v", form.GetBlockers(), err)
	}
	who := form.GetRules()[slices.IndexFunc(form.GetRules(), func(rule *setupv1.Rule) bool { return rule.GetId() == "who" })]
	if who.GetChoices()[0].GetAvailable() || !strings.Contains(who.GetChoices()[0].GetDetail(), "no role") {
		t.Errorf("an unsupported worker is offered as %v", who.GetChoices()[0])
	}
	if _, err := service.Start(t.Context(), "fix-tests", map[string]string{"project": "sums"}, "no-role"); err == nil || !strings.Contains(err.Error(), "no role") || !strings.Contains(err.Error(), "That is free") {
		t.Errorf("starting without a supported role gives %v", err)
	}
	started, err := service.Start(t.Context(), "fix-tests", map[string]string{"project": "sums", "what": "tell"}, "tell")
	if err != nil {
		t.Fatal(err)
	}
	if run := w.wait(service, started.ID); run.State != Ready || w.did("start") {
		t.Errorf("the free report still needs a role: %+v", run)
	}
}
