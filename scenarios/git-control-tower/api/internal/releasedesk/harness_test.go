package releasedesk

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"git-control-tower/internal/reviewjobs"

	_ "modernc.org/sqlite"
)

// fixtureRepo models the small Git history needed by releasedesk tests.
// Filesystem writes model the work tree; refs, commits, and index state remain
// in memory, so fixture setup never launches Git or creates repository state.
type fixtureRepo struct {
	t       *testing.T
	dir     string
	mu      sync.Mutex
	refs    map[string]string
	tags    map[string]string
	head    string
	index   map[string]string
	commits map[string]fixtureCommit
	serial  int
}

type fixtureCommit struct {
	parents []string
	title   string
	body    string
	tree    map[string][]byte
	when    time.Time
}

func (r *fixtureRepo) git(args ...string) string {
	r.t.Helper()
	if len(args) == 0 {
		r.t.Fatal("empty synthetic git command")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch args[0] {
	case "init", "config", "remote":
		return ""
	case "tag":
		if len(args) > 1 {
			r.tags[args[1]] = r.headCommitLocked()
		}
	case "checkout":
		if len(args) > 1 && args[1] == "--orphan" {
			r.head = args[2]
			r.index = map[string]string{}
			_ = os.RemoveAll(r.dir)
			_ = os.MkdirAll(r.dir, 0o755)
			return ""
		}
		for i, arg := range args {
			if arg == "-B" && i+2 < len(args) {
				branch, target := args[i+1], args[i+2]
				id := r.resolveLocked(target)
				r.refs[branch] = id
				r.head = branch
				r.checkoutTreeLocked(id)
				return ""
			}
		}
		branch := args[len(args)-1]
		if id, ok := r.refs[branch]; ok {
			r.head = branch
			r.checkoutTreeLocked(id)
		}
	case "reset":
		if len(args) > 2 && args[1] == "--hard" {
			id := r.resolveLocked(args[2])
			if r.head != "" {
				r.refs[r.head] = id
			}
			r.checkoutTreeLocked(id)
		}
	case "branch":
		if len(args) == 4 && args[1] == "-f" {
			r.refs[args[2]] = r.resolveLocked(args[3])
		}
	case "add":
		if len(args) > 1 && args[1] == "-A" {
			r.index = r.readWorktreeLocked()
		}
	case "commit":
		title, body := "", ""
		for i := 1; i < len(args); i++ {
			if args[i] == "-m" && i+1 < len(args) {
				if title == "" {
					title = args[i+1]
				} else {
					body += args[i+1] + "\n"
				}
				i++
			}
		}
		r.commitLocked(title, body)
	case "ls-files":
		if len(args) > 1 && args[1] == "--stage" {
			paths := sortedKeys(r.index)
			var lines []string
			for _, p := range paths {
				lines = append(lines, "100644 "+fixtureBlobID(r.index[p])+" 0\t"+p)
			}
			return strings.Join(lines, "\n")
		}
	case "status":
		work := r.readWorktreeLocked()
		paths := sortedKeys(work)
		for _, p := range paths {
			if _, tracked := r.index[p]; !tracked {
				return "?? " + p
			}
		}
	default:
		r.t.Fatalf("unsupported synthetic fixture command %q", args)
	}
	return ""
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
	r.mu.Lock()
	defer r.mu.Unlock()
	r.index = r.readWorktreeLocked()
	r.commitLocked(title, strings.Join(body, "\n"))
}

func fixtureBlobID(content string) string {
	return fmt.Sprintf("%040x", sha1.Sum([]byte(content)))
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (r *fixtureRepo) readWorktreeLocked() map[string]string {
	files := map[string]string{}
	_ = filepath.WalkDir(r.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(r.dir, path)
		if relErr != nil {
			return relErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		files[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	return files
}

func (r *fixtureRepo) headCommitLocked() string {
	if r.head == "" {
		return ""
	}
	return r.refs[r.head]
}

func (r *fixtureRepo) commitLocked(title, body string) string {
	parents := []string{}
	if parent := r.headCommitLocked(); parent != "" {
		parents = append(parents, parent)
	}
	tree := map[string][]byte{}
	for path, content := range r.index {
		tree[path] = []byte(content)
	}
	r.serial++
	identity := fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%d", r.serial, strings.Join(parents, ","), title, body, time.Date(2026, 11, 2, 10, 0, r.serial, 0, time.UTC).Unix())
	id := fmt.Sprintf("%040x", sha1.Sum([]byte(identity)))
	c := fixtureCommit{parents: parents, title: title, body: body, tree: tree, when: time.Date(2026, 11, 2, 10, 0, r.serial, 0, time.UTC)}
	r.commits[id] = c
	if r.head != "" {
		r.refs[r.head] = id
	}
	r.checkoutTreeLocked(id)
	return id
}

func (r *fixtureRepo) checkoutTreeLocked(id string) {
	if id == "" {
		return
	}
	commit, ok := r.commits[id]
	if !ok {
		return
	}
	_ = os.RemoveAll(r.dir)
	_ = os.MkdirAll(r.dir, 0o755)
	r.index = map[string]string{}
	for path, content := range commit.tree {
		full := filepath.Join(r.dir, filepath.FromSlash(path))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, content, 0o644)
		r.index[path] = string(content)
	}
}

func (r *fixtureRepo) resolveLocked(ref string) string {
	ref = strings.TrimSuffix(ref, "^{commit}")
	ref = strings.TrimPrefix(ref, "refs/heads/")
	ref = strings.TrimPrefix(ref, "refs/tags/")
	if ref == "HEAD" {
		return r.headCommitLocked()
	}
	if strings.HasPrefix(ref, "HEAD~") {
		n, _ := strconv.Atoi(strings.TrimPrefix(ref, "HEAD~"))
		id := r.headCommitLocked()
		for ; n > 0 && id != ""; n-- {
			id = r.commits[id].parents[0]
		}
		return id
	}
	if tilde := strings.LastIndex(ref, "~"); tilde > 0 {
		n, err := strconv.Atoi(ref[tilde+1:])
		if err == nil {
			id := r.resolveLocked(ref[:tilde])
			for ; n > 0 && id != ""; n-- {
				id = r.commits[id].parents[0]
			}
			return id
		}
	}
	if id, ok := r.refs[ref]; ok {
		return id
	}
	if id, ok := r.tags[ref]; ok {
		return id
	}
	if _, ok := r.commits[ref]; ok {
		return ref
	}
	return ""
}

func (r *fixtureRepo) Read(ctx context.Context, dir string, stdin []byte, limit int, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ReadOnly(args); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("empty synthetic git command")
	}
	var out []byte
	switch args[0] {
	case "rev-parse":
		id := r.resolveLocked(strings.TrimSuffix(args[len(args)-1], "^{commit}"))
		if id == "" {
			return nil, fmt.Errorf("unknown ref")
		}
		out = []byte(id + "\n")
	case "merge-base":
		if len(args) > 1 && args[1] == "--is-ancestor" {
			if len(args) < 4 {
				return nil, fmt.Errorf("missing ancestry refs")
			}
			ancestor, descendant := r.resolveLocked(args[2]), r.resolveLocked(args[3])
			if ancestor != "" && r.ancestorSetLocked(descendant)[ancestor] {
				return nil, nil
			}
			return nil, &GitError{Args: args, Stderr: "not an ancestor", ExitStatus: 1}
		}
		if len(args) < 3 {
			return nil, fmt.Errorf("missing refs")
		}
		base, head := r.resolveLocked(args[1]), r.resolveLocked(args[2])
		ancestors := r.ancestorSetLocked(base)
		for _, id := range r.historyLocked(head) {
			if ancestors[id] {
				out = []byte(id + "\n")
				break
			}
		}
		if len(out) == 0 {
			return nil, &GitError{Args: args, Stderr: "no common history", ExitStatus: 1}
		}
	case "rev-list":
		parts := strings.Split(args[len(args)-1], "..")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid range")
		}
		from, to := r.resolveLocked(parts[0]), r.resolveLocked(parts[1])
		set := r.ancestorSetLocked(from)
		n := 0
		for _, id := range r.historyLocked(to) {
			if !set[id] {
				n++
			}
		}
		out = []byte(fmt.Sprintf("%d\n", n))
	case "describe":
		id := r.resolveLocked(args[len(args)-1])
		ancestors := r.ancestorSetLocked(id)
		for tag, tagged := range r.tags {
			if ancestors[tagged] {
				out = []byte(tag + "\n")
				break
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("no matching tag")
		}
	case "ls-tree":
		id := r.resolveLocked(args[len(args)-1])
		c, ok := r.commits[id]
		if !ok {
			return nil, fmt.Errorf("unknown commit")
		}
		for _, path := range sortedKeys(bytesToStrings(c.tree)) {
			content := c.tree[path]
			fmt.Fprintf((*fixtureBuffer)(&out), "100644 blob %s %d\t%s\x00", fixtureBlobID(string(content)), len(content), path)
		}
	case "cat-file":
		for _, raw := range bytes.Split(bytes.TrimSpace(stdin), []byte{'\n'}) {
			if len(raw) == 0 {
				continue
			}
			blob := string(raw)
			var content []byte
			ok := false
			if !ok {
				for _, c := range r.commits {
					for _, b := range c.tree {
						if fixtureBlobID(string(b)) == blob {
							content = b
							ok = true
							break
						}
					}
					if ok {
						break
					}
				}
			}
			if !ok {
				continue
			}
			out = append(out, []byte(fmt.Sprintf("%s blob %d\n", blob, len(content)))...)
			out = append(out, content...)
			out = append(out, '\n')
		}
	case "diff":
		separator := len(args)
		for i, arg := range args {
			if arg == "--" {
				separator = i
				break
			}
		}
		refArgs := args[:separator]
		if len(refArgs) < 3 {
			return nil, fmt.Errorf("missing diff refs")
		}
		from, to := r.resolveLocked(refArgs[len(refArgs)-2]), r.resolveLocked(refArgs[len(refArgs)-1])
		left, right := r.commits[from].tree, r.commits[to].tree
		if separator < len(args) && !strings.Contains(strings.Join(args, " "), "--raw") && !strings.Contains(strings.Join(args, " "), "--numstat") {
			path := strings.TrimPrefix(args[len(args)-1], ":(literal)")
			old, oldOK := left[path]
			next, nextOK := right[path]
			if !oldOK && !nextOK {
				break
			}
			oldLines, newLines := strings.Split(strings.TrimSuffix(string(old), "\n"), "\n"), strings.Split(strings.TrimSuffix(string(next), "\n"), "\n")
			fmt.Fprintf((*fixtureBuffer)(&out), "diff --git a/%s b/%s\nindex %s..%s 100644\n--- a/%s\n+++ b/%s\n@@ -1,%d +1,%d @@\n", path, path, fixtureBlobID(string(old))[:7], fixtureBlobID(string(next))[:7], path, path, len(oldLines), len(newLines))
			if oldOK {
				for _, line := range oldLines {
					fmt.Fprintf((*fixtureBuffer)(&out), "-%s\n", line)
				}
			}
			if nextOK {
				for _, line := range newLines {
					fmt.Fprintf((*fixtureBuffer)(&out), "+%s\n", line)
				}
			}
			break
		}
		paths := map[string]bool{}
		for p := range left {
			paths[p] = true
		}
		for p := range right {
			paths[p] = true
		}
		keys := make([]string, 0, len(paths))
		for p := range paths {
			keys = append(keys, p)
		}
		sort.Strings(keys)
		for _, path := range keys {
			old, oldOK := left[path]
			next, nextOK := right[path]
			if oldOK && nextOK && string(old) == string(next) {
				continue
			}
			status, oldID, newID, added, removed := "M", fixtureBlobID(string(old)), fixtureBlobID(string(next)), 0, 0
			if !oldOK {
				status, oldID = "A", strings.Repeat("0", 40)
			}
			if !nextOK {
				status, newID = "D", strings.Repeat("0", 40)
			}
			if len(args) > 1 && args[1] == "--raw" {
				out = append(out, []byte(fmt.Sprintf(":100644 100644 %s %s %s\x00%s\x00", oldID, newID, status, path))...)
				continue
			}
			if nextOK {
				added = strings.Count(string(next), "\n")
			}
			if oldOK {
				removed = strings.Count(string(old), "\n")
			}
			out = append(out, []byte(fmt.Sprintf("%d\t%d\t%s\x00", added, removed, path))...)
		}
	case "log":
		from, to := r.rangeArgsLocked(args)
		baseSet := r.ancestorSetLocked(from)
		history := r.historyLocked(to)
		format := ""
		for _, arg := range args {
			if strings.HasPrefix(arg, "--format=") {
				format = strings.TrimPrefix(arg, "--format=")
			}
		}
		for _, id := range history {
			if baseSet[id] {
				continue
			}
			c := r.commits[id]
			if strings.Contains(strings.Join(args, " "), "--name-only") {
				out = append(out, []byte(strings.ReplaceAll(format, "%H", id))...)
				out = append(out, 0)
				parentTree := map[string][]byte{}
				if len(c.parents) > 0 {
					parentTree = r.commits[c.parents[0]].tree
				}
				for _, p := range changedFixturePaths(parentTree, c.tree) {
					out = append(out, []byte(p)...)
					out = append(out, 0)
				}
			} else {
				parents := strings.Join(c.parents, " ")
				body := c.body
				formatted := strings.NewReplacer("%H", id, "%P", parents, "%an", "Fixture Author", "%aI", c.when.Format(time.RFC3339), "%s", c.title, "%b", body).Replace(format)
				out = append(out, []byte(formatted)...)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported synthetic git command %q", args[0])
	}
	if len(out) > limit {
		return nil, fmt.Errorf("synthetic output exceeds limit")
	}
	return out, nil
}

func bytesToStrings(tree map[string][]byte) map[string]string {
	out := map[string]string{}
	for p, b := range tree {
		out[p] = string(b)
	}
	return out
}
func (r *fixtureRepo) ancestorSetLocked(id string) map[string]bool {
	out := map[string]bool{}
	for _, item := range r.historyLocked(id) {
		out[item] = true
	}
	return out
}
func (r *fixtureRepo) historyLocked(id string) []string {
	var out []string
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		out = append(out, id)
		c, ok := r.commits[id]
		if !ok || len(c.parents) == 0 {
			break
		}
		id = c.parents[0]
	}
	return out
}
func (r *fixtureRepo) rangeArgsLocked(args []string) (string, string) {
	for _, a := range args {
		if strings.Contains(a, "..") {
			p := strings.SplitN(a, "..", 2)
			return r.resolveLocked(p[0]), r.resolveLocked(p[1])
		}
	}
	return "", r.headCommitLocked()
}
func changedFixturePaths(a, b map[string][]byte) []string {
	keys := map[string]bool{}
	for p := range a {
		keys[p] = true
	}
	for p := range b {
		keys[p] = true
	}
	var out []string
	for p := range keys {
		if string(a[p]) != string(b[p]) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

type fixtureBuffer []byte

func (b *fixtureBuffer) Write(p []byte) (int, error) { *b = append(*b, p...); return len(p), nil }

// newFixture builds master (v0.1.0) and an agi branch that adds a scenario,
// changes one, removes one and touches a package, with a numbered series.
func newFixture(t *testing.T) *fixtureRepo {
	t.Helper()
	r := &fixtureRepo{t: t, dir: t.TempDir(), refs: map[string]string{}, tags: map[string]string{}, index: map[string]string{}, commits: map[string]fixtureCommit{}, head: "master"}
	r.write("README.md", "# Fixture\n")
	r.write("scenarios/alpha/.vrooli/service.json", "{}\n")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha tracks deliveries.\n\n## Usage\n\nRun it.\n")
	r.write("scenarios/alpha/cli/manifest.json", `{"commands":[{"name":"status"}]}`+"\n")
	r.write("scenarios/alpha/api/alpha.proto", "syntax = \"proto3\";\nservice AlphaService {\n  rpc GetStatus(A) returns (B);\n}\n")
	r.write("scenarios/alpha/api/main_test.go", "package main\n")
	r.write("scenarios/gone/README.md", "# Gone\n\nGone was an old experiment.\n")
	r.write("packages/kit/index.ts", "export const kit = 1;\n")
	r.commit("Initial import")
	r.mu.Lock()
	r.tags["v0.1.0"] = r.headCommitLocked()
	r.refs["agi"] = r.refs["master"]
	r.head = "agi"
	r.mu.Unlock()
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
	r.mu.Lock()
	r.head = "master"
	r.checkoutTreeLocked(r.refs["master"])
	r.mu.Unlock()
	return r
}

// gitState captures everything the desk must never change.
func (r *fixtureRepo) state() string {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	h := sha256.New()
	for _, ref := range sortedKeys(r.refs) {
		fmt.Fprintf(h, "%s %s\n", ref, r.refs[ref])
	}
	for _, tag := range sortedKeys(r.tags) {
		fmt.Fprintf(h, "TAG %s %s\n", tag, r.tags[tag])
	}
	fmt.Fprintf(h, "HEAD %s\n", r.head)
	for _, path := range sortedKeys(r.index) {
		fmt.Fprintf(h, "INDEX %s %s\n", path, fixtureBlobID(r.index[path]))
	}
	var files []string
	_ = filepath.WalkDir(r.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(r.dir, p)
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

// spyGit records every argv and refuses anything ReadOnly would refuse before
// asking the in-memory repository model for a response.
type spyGit struct {
	mu    sync.Mutex
	inner GitReader
	calls [][]string
}

func (s *spyGit) Read(ctx context.Context, dir string, stdin []byte, limit int, args ...string) ([]byte, error) {
	s.mu.Lock()
	s.calls = append(s.calls, append([]string(nil), args...))
	s.mu.Unlock()
	if err := ReadOnly(args); err != nil {
		return nil, err
	}
	if s.inner == nil {
		return nil, fmt.Errorf("synthetic reader is not configured")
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
	getErr     error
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
	if f.getErr != nil {
		return Execution{}, f.getErr
	}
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
	h := &harness{t: t, repo: repo, git: &spyGit{inner: repo}, model: newFakeModel(), db: db, ctx: context.Background(), clock: time.Date(2026, 12, 1, 14, 2, 0, 0, time.UTC)}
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
