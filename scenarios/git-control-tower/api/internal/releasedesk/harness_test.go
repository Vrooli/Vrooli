package releasedesk

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/testutil"

	_ "modernc.org/sqlite"
)

// fixtureRepo is a throwaway repository in t.TempDir(). Only the fixture
// builder writes to it; the desk under test reads it through spyGit.
type fixtureRepo struct {
	t   *testing.T
	dir string
}

func (r *fixtureRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(testutil.FixtureGitEnv(), "GIT_AUTHOR_DATE=2026-11-02T10:00:00Z", "GIT_COMMITTER_DATE=2026-11-02T10:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("fixture git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *fixtureRepo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *fixtureRepo) remove(path string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.dir, filepath.FromSlash(path))); err != nil {
		r.t.Fatal(err)
	}
}

func (r *fixtureRepo) commit(title string, body ...string) {
	r.t.Helper()
	r.git("add", "-A")
	args := []string{"commit", "-q", "-m", title}
	for _, b := range body {
		args = append(args, "-m", b)
	}
	r.git(args...)
}

// newFixture builds master (v0.1.0) and an agi branch that adds a scenario,
// changes one, removes one and touches a package, with a numbered series.
func newFixture(t *testing.T) *fixtureRepo {
	t.Helper()
	r := &fixtureRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "master")
	r.git("config", "user.name", "Fixture Author")
	r.git("config", "user.email", "fixture@example.invalid")
	r.write("README.md", "# Fixture\n")
	r.write("scenarios/alpha/.vrooli/service.json", "{}\n")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries.\n\n## Usage\n\nRun it.\n")
	r.write("scenarios/alpha/cli/manifest.json", `{"commands":[{"name":"status"}]}`+"\n")
	r.write("scenarios/alpha/api/alpha.proto", "syntax = \"proto3\";\nservice AlphaService {\n  rpc GetStatus(A) returns (B);\n}\n")
	r.write("scenarios/alpha/api/main_test.go", "package main\n")
	r.write("scenarios/gone/README.md", "# Gone\n\nGone was an old experiment.\n")
	r.write("packages/kit/index.ts", "export const kit = 1;\n")
	r.commit("Initial import")
	r.git("tag", "v0.1.0")
	r.git("checkout", "-q", "-b", "agi")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries and drafts releases.\n\n## Usage\n\nRun it.\n\n## Release Desk\n\nCompare branches.\n")
	r.write("scenarios/alpha/cli/manifest.json", `{"commands":[{"name":"status"},{"name":"release"}]}`+"\n")
	r.write("scenarios/alpha/api/alpha.proto", "syntax = \"proto3\";\nservice AlphaService {\n  rpc GetStatus(A) returns (B);\n  rpc OpenDesk(A) returns (B);\n}\n")
	r.write("scenarios/alpha/api/desk_test.go", "package main\n")
	r.write("scenarios/alpha/ui/src/pages/DeskPage.tsx", "export function DeskPage() { return null }\n")
	r.commit("Alpha release desk", "Adds the desk command and API.")
	for i := 1; i <= 3; i++ {
		r.write("scenarios/beta/README.md", fmt.Sprintf("# Beta\n\nBeta writes release notes.\n\n## Step %d\n", i))
		r.write(fmt.Sprintf("scenarios/beta/part%d.go", i), "package beta\n")
		r.commit(fmt.Sprintf("Beta notes p%d", i))
	}
	r.remove("scenarios/gone")
	r.commit("Remove gone")
	r.write("packages/kit/index.ts", "export const kit = 2;\n")
	r.commit("Kit bump")
	r.git("checkout", "-q", "master")
	r.git("remote", "add", "origin", "git@github.com:example-org/example-repo.git")
	return r
}

// gitState captures everything the desk must never change.
func (r *fixtureRepo) state() string {
	r.t.Helper()
	h := sha256.New()
	fmt.Fprintln(h, r.git("for-each-ref", "--format=%(refname) %(objectname)"))
	fmt.Fprintln(h, r.git("symbolic-ref", "HEAD"))
	fmt.Fprintln(h, r.git("rev-parse", "HEAD"))
	fmt.Fprintln(h, r.git("config", "--local", "--list"))
	if idx, err := os.ReadFile(filepath.Join(r.dir, ".git", "index")); err == nil {
		fmt.Fprintf(h, "%x\n", sha256.Sum256(idx))
	}
	var files []string
	_ = filepath.WalkDir(r.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(r.dir, p)
		if d.IsDir() && rel == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			data, _ := os.ReadFile(p)
			files = append(files, fmt.Sprintf("%s %x", rel, sha256.Sum256(data)))
		}
		return nil
	})
	sort.Strings(files)
	fmt.Fprintln(h, strings.Join(files, "\n"))
	return hex.EncodeToString(h.Sum(nil))
}

// spyGit records every argv and refuses anything ReadOnly would refuse, so a
// regression fails loudly even if ExecReader's own check were removed.
type spyGit struct {
	mu    sync.Mutex
	inner ExecReader
	calls [][]string
}

func (s *spyGit) Read(ctx context.Context, dir string, stdin []byte, limit int, args ...string) ([]byte, error) {
	s.mu.Lock()
	s.calls = append(s.calls, append([]string(nil), args...))
	s.mu.Unlock()
	if err := ReadOnly(args); err != nil {
		return nil, err
	}
	return s.inner.Read(ctx, dir, stdin, limit, args...)
}

func (s *spyGit) argv() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.calls...)
}

// fakeModel is a text-only provider. It honours the owner idempotency key,
// can hold executions running to test the concurrency cap, and never sees
// anything but the bounded packet.
type fakeModel struct {
	mu         sync.Mutex
	hold       bool
	byKey      map[string]string
	execs      map[string]*fakeExec
	respond    func(Task) string
	starts     int
	cancels    int
	maxRunning int
	tasks      []Task
}

type fakeExec struct {
	id     string
	task   Task
	status string
	text   string
}

func newFakeModel() *fakeModel {
	return &fakeModel{byKey: map[string]string{}, execs: map[string]*fakeExec{}}
}

func (f *fakeModel) running() int {
	n := 0
	for _, e := range f.execs {
		if e.status == "running" {
			n++
		}
	}
	return n
}

func (f *fakeModel) Start(_ context.Context, task Task, key string) (Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id, ok := f.byKey[key]; ok {
		return f.view(f.execs[id]), nil
	}
	f.starts++
	f.tasks = append(f.tasks, task)
	e := &fakeExec{id: fmt.Sprintf("exec-%d", f.starts), task: task, status: "running"}
	f.byKey[key] = e.id
	f.execs[e.id] = e
	if !f.hold {
		f.finish(e)
	}
	if r := f.running(); r > f.maxRunning {
		f.maxRunning = r
	}
	return f.view(e), nil
}

func (f *fakeModel) finish(e *fakeExec) {
	respond := f.respond
	if respond == nil {
		respond = defaultResponse
	}
	e.text = respond(e.task)
	e.status = "succeeded"
}

func (f *fakeModel) release() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold = false
	for _, e := range f.execs {
		if e.status == "running" {
			f.finish(e)
		}
	}
}

func (f *fakeModel) Get(_ context.Context, id string, _ Task) (Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.execs[id]
	if !ok {
		return Execution{}, fmt.Errorf("unknown execution")
	}
	return f.view(e), nil
}

func (f *fakeModel) Cancel(_ context.Context, id string, _ Task) (Execution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.execs[id]
	if !ok {
		return Execution{}, fmt.Errorf("unknown execution")
	}
	f.cancels++
	if e.status == "running" {
		e.status = "cancelled"
	}
	return f.view(e), nil
}

func (f *fakeModel) view(e *fakeExec) Execution {
	return Execution{ID: e.id, Status: e.status, Text: e.text, TokensUsed: 1200, TokensKnown: true, ChargeMicroUSD: 300, ChargeKnown: true}
}

func (f *fakeModel) taskCount(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, t := range f.tasks {
		if t.Kind == kind {
			n++
		}
	}
	return n
}

// defaultResponse writes well-formed, fully cited results.
func defaultResponse(task Task) string {
	switch task.Kind {
	case "area":
		return fmt.Sprintf(`Here is the summary.
<gct_release_area><tagline>%s changed for release.</tagline>
<claim sources="%s">%s gained new behaviour.</claim>
<unknown>Exact user impact is unclear.</unknown></gct_release_area>`, task.AreaKey, task.SourceIDs[0], task.AreaKey)
	case "themes":
		var b strings.Builder
		b.WriteString("<gct_release_themes>")
		for i, key := range task.AreaKeys {
			fmt.Fprintf(&b, `<theme name="Theme %d" tagline="About %s"><area>%s</area></theme>`, i+1, key, key)
		}
		b.WriteString("</gct_release_themes>")
		return b.String()
	case "draft":
		var packet struct {
			Themes []struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Areas []struct {
					Key string `json:"key"`
				} `json:"areas"`
			} `json:"themes"`
		}
		_ = json.Unmarshal(task.Packet, &packet)
		var b strings.Builder
		b.WriteString(`<gct_release_draft><title>Vrooli v0.2.0: fixture release</title><overview sources="` + task.AreaKeys[0] + `">This release adds a desk.</overview>`)
		for _, th := range packet.Themes {
			src := th.ID
			if len(th.Areas) > 0 {
				src = th.Areas[0].Key + "#1"
			}
			fmt.Fprintf(&b, `<section theme="%s" heading="%s: tagline"><p sources="%s">Paragraph for %s.</p><bullet label="Detail" sources="%s">Bullet for %s.</bullet></section>`, th.ID, th.Name, src, th.Name, src, th.Name)
		}
		b.WriteString(`<getting_started sources="` + task.AreaKeys[0] + `">Open the desk.</getting_started><road_ahead sources="` + task.AreaKeys[0] + `">More to come.</road_ahead></gct_release_draft>`)
		return b.String()
	case "section":
		return fmt.Sprintf(`<gct_release_section heading="Regenerated heading"><p sources="%s">A rewritten paragraph.</p></gct_release_section>`, task.AreaKeys[0])
	}
	return ""
}

type harness struct {
	t     *testing.T
	repo  *fixtureRepo
	git   *spyGit
	model *fakeModel
	svc   *Service
	db    *sql.DB
	ctx   context.Context
	clock time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	repo := newFixture(t)
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_")))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	h := &harness{t: t, repo: repo, git: &spyGit{}, model: newFakeModel(), db: db, ctx: context.Background(), clock: time.Date(2026, 12, 1, 14, 2, 0, 0, time.UTC)}
	h.svc = h.newService()
	return h
}

// newService builds a fresh Service over the same database, as a restart
// would.
func (h *harness) newService() *Service {
	h.t.Helper()
	store, err := NewStore(h.ctx, h.db)
	if err != nil {
		h.t.Fatal(err)
	}
	jobs, err := reviewjobs.New(h.db)
	if err != nil {
		h.t.Fatal(err)
	}
	repo := Repo{ID: "repo-1", Dir: h.repo.dir, Name: "fixture", RemoteURL: "git@github.com:example-org/example-repo.git"}
	return &Service{
		Store:  store,
		Runner: &Runner{Jobs: jobs, Provider: h.model, Validate: ValidateResult, NewID: NewID},
		Git:    h.git,
		Repos: func(_ context.Context, id string) (Repo, error) {
			if id != repo.ID {
				return Repo{}, fmt.Errorf("unknown repository")
			}
			return repo, nil
		},
		Now:         func() time.Time { h.clock = h.clock.Add(time.Second); return h.clock },
		Concurrency: 2,
	}
}

func (h *harness) open() *Desk {
	h.t.Helper()
	desk, _, err := h.svc.OpenDesk(h.ctx, "repo-1", "master", "agi")
	if err != nil {
		h.t.Fatal(err)
	}
	return desk
}

func (h *harness) desk(id string) (*Desk, *Snapshot) {
	h.t.Helper()
	d, snap, err := h.svc.LoadDesk(h.ctx, "repo-1", id)
	if err != nil {
		h.t.Fatal(err)
	}
	return d, snap
}

// settle pumps until no AI work is in flight.
func (h *harness) settle(id string) *Desk {
	h.t.Helper()
	for i := 0; i < 50; i++ {
		active, err := h.svc.Pump(h.ctx, "repo-1", id)
		if err != nil {
			h.t.Fatal(err)
		}
		if !active {
			d, _ := h.desk(id)
			return d
		}
	}
	h.t.Fatal("desk did not settle")
	return nil
}
