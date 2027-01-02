package firstjob

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// syntheticProject is a reusable integration fixture for the original
// developer job. It is one real temporary project on disk and two independent
// stand-ins for the apps that own the work:
//
//   - localAgents owns the coding agent's copy, its review identity and the
//     keep/discard decision.
//   - localCopies owns protected copies, the project's one allowed test
//     command, and undo.
//
// Tests never touch an operator project, start a real agent, use the network,
// or change machine settings. The test command is the toolkit's real offline
// Go command run only inside a temporary copy. The project itself is held
// unchanged until keep, and every review digest is computed from the bytes of
// the copy rather than supplied by a test.

const (
	fixtureBrokenSum = "package sums\nfunc Sum(a, b int) int { return a - b }\n"
	fixtureFixedSum  = "package sums\nfunc Sum(a, b int) int { return a + b }\n"
)

type syntheticProject struct {
	t        *testing.T
	root     string
	home     string
	original string
	allowed  []string
	helpers  []setup.Helper

	mu     sync.Mutex
	calls  []string
	store  *Store
	clock  *fixtureClock
	copies *localCopies
	agents *localAgents
}

type fixtureClock struct {
	mu   sync.Mutex
	jobs map[string]controlplane.Job
}

func (c *fixtureClock) Jobs(context.Context) ([]controlplane.JobStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var list []controlplane.JobStatus
	for id, job := range c.jobs {
		list = append(list, controlplane.JobStatus{ID: id, Job: job})
	}
	return list, nil
}

func (c *fixtureClock) SaveJob(_ context.Context, id string, job controlplane.Job) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.jobs[id] = job
	return nil
}

func (c *fixtureClock) RemoveJob(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.jobs, id)
	return nil
}

func newSyntheticProject(t *testing.T) *syntheticProject {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	original := filepath.Join(home, "sums")
	write(t, filepath.Join(original, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(original, "go.mod"), "module sums\n\ngo 1.21\n")
	write(t, filepath.Join(original, "sum.go"), fixtureBrokenSum)
	write(t, filepath.Join(original, "sum_test.go"), `package sums
import "testing"
func TestZero(t *testing.T) {if Sum(1,0)!=1{t.Error("wrong zero")}}
func TestPlus(t *testing.T) {if Sum(1,2)!=3{t.Error("wrong sum")}}
`)
	yes := true
	f := &syntheticProject{
		t: t, root: root, home: home, original: original,
		allowed: slices.Clone(kit("go").Command),
		helpers: []setup.Helper{{ID: "claude", Name: "Claude Code", Here: true, SignedIn: &yes, Role: "code.default.claude"}},
		store:   &Store{Dir: func(context.Context) (string, error) { return filepath.Join(root, "state"), nil }},
		clock:   &fixtureClock{jobs: map[string]controlplane.Job{}},
	}
	f.copies = &localCopies{fixture: f, dir: filepath.Join(root, "copies"), undo: map[string]undoEntry{}, copies: map[string]string{}, baselines: map[string]map[string][]byte{}}
	f.agents = &localAgents{fixture: f, runs: map[string]*fixtureRun{}, edit: true, said: Undecided}
	return f
}

func (f *syntheticProject) note(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *syntheticProject) did(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, call)
}

func (f *syntheticProject) readOriginal(name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.original, name))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f *syntheticProject) service() *Service {
	service := New(Config{
		Projects: Projects{Home: f.home}, Agents: f.agents, Copies: f.copies, Clock: f.clock, Store: f.store,
		Now: func() time.Time { return today }, Helpers: func(context.Context) []setup.Helper { return f.helpers },
		Preferred: func(context.Context) string { return "" },
	})
	service.every = time.Millisecond
	f.t.Cleanup(func() {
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

func (f *syntheticProject) start(service *Service, choices map[string]string, key string) Run {
	f.t.Helper()
	if choices == nil {
		choices = map[string]string{}
	}
	if choices["project"] == "" {
		choices["project"] = "sums"
	}
	started, err := service.Start(context.Background(), "fix-tests", choices, key)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.wait(service, started.ID)
}

func (f *syntheticProject) wait(service *Service, id string) Run {
	f.t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		run, err := service.Get(context.Background(), id)
		if err != nil {
			f.t.Fatal(err)
		}
		if run.State != Working {
			return run
		}
		time.Sleep(2 * time.Millisecond)
	}
	f.t.Fatal("the synthetic job did not finish")
	return Run{}
}

// localCopies is the copy and test owner. It creates protected copies, runs
// only the explicit allowed command on a copy, and owns undo snapshots.
type localCopies struct {
	fixture  *syntheticProject
	readyErr error
	dir      string
	// beforeAgain lets a test simulate a test run or an outside edit changing
	// the copy between the review and the recheck.
	beforeAgain func(copyDir string)

	mu        sync.Mutex
	next      int
	copies    map[string]string
	baselines map[string]map[string][]byte
	undo      map[string]undoEntry
}

type undoEntry struct {
	baseline map[string][]byte
	kept     map[string][]byte
}

func (c *localCopies) Ready(context.Context) error { return c.readyErr }

func (c *localCopies) allow(command []string) error {
	if !slices.Equal(command, c.fixture.allowed) {
		return fmt.Errorf("the test command %v is not the allowed command %v", command, c.fixture.allowed)
	}
	return nil
}

func (c *localCopies) makeCopyLocked(original string) (string, string, error) {
	if filepath.Clean(original) != c.fixture.original {
		return "", "", errors.New("a copy must be made from the chosen project")
	}
	c.next++
	id := fmt.Sprintf("copy-%d", c.next)
	dir := filepath.Join(c.dir, id)
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return "", "", err
	}
	if err := os.CopyFS(dir, os.DirFS(original)); err != nil {
		_ = os.RemoveAll(dir)
		return "", "", err
	}
	c.copies[id] = dir
	c.baselines[id] = readTree(dir)
	return id, dir, nil
}

func (c *localCopies) Try(ctx context.Context, folder string, command []string, env map[string]string) (Said, error) {
	if err := c.allow(command); err != nil {
		return Said{}, err
	}
	if filepath.Clean(folder) != c.fixture.original {
		return Said{}, errors.New("a check may only copy the chosen project")
	}
	c.fixture.note("try")
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return Said{}, err
	}
	dir, err := os.MkdirTemp(c.dir, "check-")
	if err != nil {
		return Said{}, err
	}
	defer os.RemoveAll(dir)
	if err := os.CopyFS(dir, os.DirFS(folder)); err != nil {
		return Said{}, err
	}
	return c.fixture.run(ctx, dir, command, env)
}

func (c *localCopies) Again(ctx context.Context, copy, folder string, command []string, env map[string]string) (Said, error) {
	if err := c.allow(command); err != nil {
		return Said{}, err
	}
	if filepath.Clean(folder) != c.fixture.original {
		return Said{}, errors.New("the recheck belongs to the chosen project")
	}
	c.mu.Lock()
	dir, ok := c.copies[copy]
	hook := c.beforeAgain
	c.mu.Unlock()
	if !ok || dir == "" || filepath.Clean(dir) == filepath.Clean(folder) || filepath.Clean(dir) == c.fixture.original {
		return Said{}, errors.New("tests must run on the agent's protected copy, never on the original")
	}
	if inside, err := filepath.Rel(c.dir, dir); err != nil || inside == "." || !filepath.IsLocal(inside) {
		return Said{}, errors.New("tests must run on a protected copy")
	}
	c.fixture.note("again")
	if hook != nil {
		hook(dir)
	}
	return c.fixture.run(ctx, dir, command, env)
}

func (c *localCopies) CanUndo(_ context.Context, copy string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.undo[copy]
	return ok, nil
}

func (c *localCopies) Undo(_ context.Context, copy string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.undo[copy]
	if !ok {
		return errors.New("there is nothing to undo for this copy")
	}
	var changed []string
	for name, kept := range entry.kept {
		current, err := os.ReadFile(filepath.Join(c.fixture.original, name))
		if err != nil || string(current) != string(kept) {
			changed = append(changed, name)
		}
	}
	if len(changed) > 0 {
		sort.Strings(changed)
		return &ChangedSince{Files: changed}
	}
	for name, original := range entry.baseline {
		if err := writeFileLocked(filepath.Join(c.fixture.original, name), original); err != nil {
			return err
		}
	}
	delete(c.undo, copy)
	c.fixture.note("undo")
	return nil
}

// localAgents is the coding agent owner. It works on a copy made by the copy
// owner, derives the review digest from the real bytes it changed, rechecks
// the expected digest before keep or discard, and never edits the original
// except through a verified keep.
type localAgents struct {
	fixture  *syntheticProject
	readyErr error
	// omitDigest simulates a manager that cannot confirm its changed files.
	omitDigest bool
	reviewErr  error
	keepErr    error
	discardErr error
	stopErr    error
	hold       chan struct{}
	edit       bool

	mu      sync.Mutex
	nextT   int
	nextR   int
	tasks   []Task
	runs    map[string]*fixtureRun
	said    Decision
	stopped map[string]bool
}

type fixtureRun struct {
	copyID string
	dir    string
}

func (a *localAgents) Ready(context.Context) error { return a.readyErr }

func (a *localAgents) Register(_ context.Context, task Task) (string, error) {
	if task.Key == "" || task.Role == "" {
		return "", errors.New("a task needs a key and a chosen role")
	}
	if filepath.Clean(task.Folder) != a.fixture.original {
		return "", errors.New("a task must point at the chosen project")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextT++
	task.ID = fmt.Sprintf("task-%d", a.nextT)
	a.tasks = append(a.tasks, task)
	a.fixture.note("register")
	return task.ID, nil
}

func (a *localAgents) Start(_ context.Context, task Task) (string, error) {
	if task.ID == "" || task.Key == "" || task.Role == "" {
		return "", errors.New("a run needs a registered task and a supported worker")
	}
	if task.Role != a.fixture.helpers[0].Role || filepath.Clean(task.Folder) != a.fixture.original {
		return "", errors.New("the worker or project is not authorized for this job")
	}
	a.fixture.mu.Lock()
	c := a.fixture.copies
	c.mu.Lock()
	copyID, dir, err := c.makeCopyLocked(task.Folder)
	c.mu.Unlock()
	a.fixture.mu.Unlock()
	if err != nil {
		return "", err
	}
	if a.edit {
		if err := writeFileLocked(filepath.Join(dir, "sum.go"), []byte(fixtureFixedSum)); err != nil {
			return "", err
		}
	}
	a.mu.Lock()
	a.nextR++
	id := fmt.Sprintf("run-%d", a.nextR)
	a.runs[id] = &fixtureRun{copyID: copyID, dir: dir}
	a.mu.Unlock()
	a.fixture.note("start")
	return id, nil
}

func (a *localAgents) run(id string) (*fixtureRun, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	run, ok := a.runs[id]
	return run, ok
}

func (a *localAgents) Progress(ctx context.Context, id string, after int64) (Progress, error) {
	run, ok := a.run(id)
	if !ok {
		return Progress{}, errors.New("there is no such agent run")
	}
	a.mu.Lock()
	hold := a.hold
	a.mu.Unlock()
	if hold != nil {
		select {
		case <-ctx.Done():
			return Progress{}, ctx.Err()
		case <-hold:
		}
	}
	a.fixture.note("progress")
	return Progress{
		Copy: run.copyID, Ended: true, Next: after + 1,
		Acts: []Act{
			{Kind: Writes, Subject: filepath.Join(a.fixture.original, "sum.go")},
			{Kind: Runs, Subject: strings.Join(a.fixture.allowed, " ")},
		},
	}, nil
}

func (a *localAgents) review(run *fixtureRun) (Review, error) {
	if a.reviewErr != nil {
		return Review{}, a.reviewErr
	}
	files, content, err := diffTrees(a.fixture.original, run.dir)
	if err != nil {
		return Review{}, err
	}
	if a.omitDigest {
		return Review{Files: files}, nil
	}
	return Review{Files: files, PatchSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}, nil
}

func (a *localAgents) Review(_ context.Context, id string) (Review, error) {
	run, ok := a.run(id)
	if !ok {
		return Review{}, errors.New("there is no such agent run")
	}
	return a.review(run)
}

func (a *localAgents) Keep(_ context.Context, id, expectedPatchSHA256 string) error {
	a.mu.Lock()
	keepErr := a.keepErr
	a.mu.Unlock()
	if keepErr != nil {
		a.fixture.note("keep-refused")
		return keepErr
	}
	run, ok := a.run(id)
	if !ok {
		return errors.New("there is no such agent run")
	}
	current, err := a.review(run)
	if err != nil {
		return err
	}
	if expectedPatchSHA256 == "" || expectedPatchSHA256 != current.PatchSHA256 {
		a.fixture.note("keep-refused")
		return ErrReviewChanged
	}
	// The original must still be the bytes the copy was made from.
	a.fixture.copies.mu.Lock()
	baseline := a.fixture.copies.baselines[run.copyID]
	for name, before := range baseline {
		now, err := os.ReadFile(filepath.Join(a.fixture.original, name))
		if err != nil || string(now) != string(before) {
			a.fixture.copies.mu.Unlock()
			return errors.New("the original project changed while the copy was being worked on")
		}
	}
	kept := map[string][]byte{}
	original := map[string][]byte{}
	for _, file := range current.Files {
		data, err := os.ReadFile(filepath.Join(run.dir, file.Path))
		if err != nil {
			a.fixture.copies.mu.Unlock()
			return err
		}
		prior, err := os.ReadFile(filepath.Join(a.fixture.original, file.Path))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			a.fixture.copies.mu.Unlock()
			return err
		}
		kept[file.Path], original[file.Path] = data, prior
		if err := writeFileLocked(filepath.Join(a.fixture.original, file.Path), data); err != nil {
			a.fixture.copies.mu.Unlock()
			return err
		}
	}
	a.fixture.copies.undo[run.copyID] = undoEntry{baseline: original, kept: kept}
	a.fixture.copies.mu.Unlock()
	a.fixture.note("keep")
	return nil
}

func (a *localAgents) Discard(_ context.Context, id, expectedPatchSHA256 string) error {
	a.mu.Lock()
	discardErr := a.discardErr
	run, ok := a.runs[id]
	a.mu.Unlock()
	if discardErr != nil {
		return discardErr
	}
	if !ok {
		return errors.New("there is no such agent run")
	}
	current, err := a.review(run)
	if err != nil {
		return err
	}
	if expectedPatchSHA256 == "" || expectedPatchSHA256 != current.PatchSHA256 {
		return ErrReviewChanged
	}
	a.fixture.copies.mu.Lock()
	delete(a.fixture.copies.copies, run.copyID)
	delete(a.fixture.copies.baselines, run.copyID)
	a.fixture.copies.mu.Unlock()
	_ = os.RemoveAll(run.dir)
	a.fixture.note("discard")
	return nil
}

func (a *localAgents) Decided(context.Context, string) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.said, nil
}

func (a *localAgents) Stop(context.Context, string) error {
	a.fixture.note("stop")
	a.mu.Lock()
	stopped := a.stopErr
	a.mu.Unlock()
	return stopped
}

func (f *syntheticProject) run(ctx context.Context, dir string, command []string, env map[string]string) (Said, error) {
	if len(command) == 0 {
		return Said{}, errors.New("there is no allowed test command")
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-buildvcs=false")
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		if ctx.Err() != nil {
			return Said{}, ctx.Err()
		}
		return Said{}, err
	}
	return Said{Output: string(output), ExitCode: cmd.ProcessState.ExitCode()}, nil
}

func writeFileLocked(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func readTree(root string) map[string][]byte {
	tree := map[string][]byte{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), ".git") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil {
			tree[filepath.ToSlash(rel)] = data
		}
		return nil
	})
	return tree
}

func diffTrees(original, copyDir string) ([]File, string, error) {
	before, after := readTree(original), readTree(copyDir)
	var names []string
	for name := range before {
		names = append(names, name)
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var files []File
	var sections []string
	for _, name := range names {
		old, hasOld := before[name]
		now, hasNow := after[name]
		if hasOld && hasNow && string(old) == string(now) {
			continue
		}
		section, added, removed := unifiedDiff(name, string(old), string(now), !hasOld, !hasNow)
		files = append(files, File{Path: name, Added: added, Removed: removed, Diff: section})
		sections = append(sections, section)
	}
	return files, strings.Join(sections, "\n"), nil
}

// unifiedDiff writes one simple unified patch section from real file bytes.
// It handles the whole file as one hunk, which is enough for the synthetic
// fixture and keeps the patch readable by people and tests.
func unifiedDiff(name, old, now string, addedFile, deletedFile bool) (string, int, int) {
	oldLines, newLines := splitLines(old), splitLines(now)
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	removed := oldLines[prefix : len(oldLines)-suffix]
	added := newLines[prefix : len(newLines)-suffix]
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", name, name)
	if addedFile {
		b.WriteString("--- /dev/null\n")
	} else {
		fmt.Fprintf(&b, "--- a/%s\n", name)
	}
	if deletedFile {
		b.WriteString("+++ /dev/null\n")
	} else {
		fmt.Fprintf(&b, "+++ b/%s\n", name)
	}
	oldStart, newStart := prefix+1, prefix+1
	if len(oldLines) == 0 {
		oldStart = 0
	}
	if len(newLines) == 0 {
		newStart = 0
	}
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, len(oldLines), newStart, len(newLines))
	for _, line := range oldLines[:prefix] {
		fmt.Fprintf(&b, " %s\n", line)
	}
	for _, line := range removed {
		fmt.Fprintf(&b, "-%s\n", line)
	}
	for _, line := range added {
		fmt.Fprintf(&b, "+%s\n", line)
	}
	for _, line := range oldLines[len(oldLines)-suffix:] {
		fmt.Fprintf(&b, " %s\n", line)
	}
	return strings.TrimSuffix(b.String(), "\n"), len(added), len(removed)
}

func splitLines(text string) []string {
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

var _ Agents = (*localAgents)(nil)
var _ Copies = (*localCopies)(nil)
