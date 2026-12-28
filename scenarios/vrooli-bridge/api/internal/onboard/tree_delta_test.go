package onboard

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"vrooli-bridge/internal/onboard/ssh"
)

// localShellStream runs the remote ship commands in a local POSIX shell with
// HOME pointed at a temp directory, so the tests exercise the exact commands a
// node receives.
func localShellStream(home string) func(context.Context, ssh.ConnectionConfig, string, ssh.StreamOptions) (ssh.Result, error) {
	return func(ctx context.Context, _ ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Env = append(os.Environ(), "HOME="+home)
		switch {
		case opts.StdinReader != nil:
			cmd.Stdin = opts.StdinReader
		case opts.Stdin != nil:
			cmd.Stdin = bytes.NewReader(opts.Stdin)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code, err = exitErr.ExitCode(), nil
		}
		for _, line := range strings.Split(stdout.String(), "\n") {
			if line != "" && opts.OnStdoutLine != nil {
				opts.OnStdoutLine(line)
			}
		}
		return ssh.Result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: code}, err
	}
}

type memShipRecords map[string]shipRecord

func (m memShipRecords) Load(key string) (shipRecord, bool) { r, ok := m[key]; return r, ok }
func (m memShipRecords) Save(key string, r shipRecord) error {
	m[key] = r
	return nil
}

func writeShipFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func repoFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func ship(t *testing.T, d *sshDriver, repo string) (SyncResult, error) {
	t.Helper()
	files := repoFiles(t, repo)
	_, entries, err := digestFileEntries(repo, files)
	if err != nil {
		t.Fatal(err)
	}
	return d.SyncTree(context.Background(), SyncParams{
		Conn: Conn{Host: "node", Port: 22, User: "owner"}, Platform: NodePlatform{OS: "linux", Arch: "amd64"},
		RepoDir: repo, Files: files, Entries: entries,
	})
}

func shipOnce(t *testing.T, d *sshDriver, repo string) SyncResult {
	t.Helper()
	res, err := ship(t, d, repo)
	if err != nil {
		t.Fatalf("ship: %v", err)
	}
	return res
}

func gitBase(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, append([]string{"add", "--"}, files...), {"-c", "user.email=test@example.invalid", "-c", "user.name=test", "commit", "-qm", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("%s should be gone: %v", path, err)
	}
}

// Only what differs is sent, what an earlier version left behind goes, and
// every path the node owns stays: the databases in the tree and the checkout's
// own .git base.
func TestSyncTreeSendsOnlyWhatDiffersAndKeepsNodeOwnedPaths(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	dest := filepath.Join(home, "vrooli")
	writeShipFile(t, filepath.Join(repo, "a.txt"), "one", 0o644)
	writeShipFile(t, filepath.Join(repo, "dir", "b.txt"), "two", 0o644)
	writeShipFile(t, filepath.Join(repo, "run it.sh"), "#!/bin/sh\n", 0o755)
	writeShipFile(t, filepath.Join(dest, "scenarios", "app", "data", "app.db"), "node data", 0o600)
	for _, side := range []string{repo, dest} {
		writeShipFile(t, filepath.Join(side, ".gitignore"), "scenarios/*/data/\n", 0o644)
	}
	writeShipFile(t, filepath.Join(dest, "stale-from-older-source.go"), "package stale\n", 0o644)
	gitBase(t, dest, ".gitignore", "stale-from-older-source.go")
	madeThere := filepath.Join(dest, "scenarios", "made-there", "main.go")
	writeShipFile(t, madeThere, "package mine\n", 0o644)
	// Leftovers of the retired designs are cleared by the probe.
	writeShipFile(t, filepath.Join(home, ".vrooli.bridge-old-123", "stale"), "x", 0o644)
	writeShipFile(t, filepath.Join(home, ".vrooli.bridge-ship-digest"), "x", 0o644)

	d := &sshDriver{stream: localShellStream(home), shipRecords: memShipRecords{}}
	first := shipOnce(t, d, repo)
	if first.ResolvedDestDir != dest || first.FilesTransferred != 3 {
		t.Fatalf("first ship = %+v, want 3 files into %s", first, dest)
	}
	// No earlier ship is on record, so nothing goes yet.
	if first.FilesDeleted != 0 || !slices.Equal(first.Unrecorded, []string{"scenarios"}) {
		t.Fatalf("without a record = %+v, want nothing removed and the folder named", first)
	}
	gone(t, filepath.Join(home, ".vrooli.bridge-old-123"))
	gone(t, filepath.Join(home, ".vrooli.bridge-ship-digest"))
	if got := readFile(t, filepath.Join(dest, "dir", "b.txt")); got != "two" {
		t.Fatalf("dir/b.txt = %q", got)
	}
	if info, err := os.Stat(filepath.Join(dest, "run it.sh")); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("the script lost its executable bit: %v %v", info, err)
	}
	if len(first.Replaced) != 0 {
		t.Fatalf("nothing of theirs was replaced: %+v", first)
	}
	if again := shipOnce(t, d, repo); again.FilesTransferred != 0 || again.BytesTransferred != 0 || again.FilesDeleted != 1 {
		t.Fatalf("nothing changed here, and one old committed file is over there: %+v", again)
	}
	gone(t, filepath.Join(dest, "stale-from-older-source.go"))

	writeShipFile(t, filepath.Join(repo, "a.txt"), "one, edited", 0o644)
	if err := os.RemoveAll(filepath.Join(repo, "dir")); err != nil {
		t.Fatal(err)
	}
	writeShipFile(t, filepath.Join(repo, "c.txt"), "three", 0o644)
	if second := shipOnce(t, d, repo); second.FilesTransferred != 2 || second.FilesDeleted != 1 {
		t.Fatalf("second ship = %+v, want the 2 that differ and 1 removed", second)
	}
	if got := readFile(t, filepath.Join(dest, "a.txt")); got != "one, edited" {
		t.Fatalf("a.txt = %q", got)
	}
	gone(t, filepath.Join(dest, "dir"))
	if got := readFile(t, filepath.Join(dest, "scenarios", "app", "data", "app.db")); got != "node data" {
		t.Fatalf("node-owned database changed: %q", got)
	}
	if got := readFile(t, madeThere); got != "package mine\n" {
		t.Fatalf("somebody's new app on that computer changed: %q", got)
	}
	if got := readFile(t, filepath.Join(dest, ".git", "HEAD")); !strings.HasPrefix(got, "ref:") {
		t.Fatalf("node .git base changed: %q", got)
	}

	// Something on the node changed a delivered file: that one is sent again,
	// whatever the control plane remembers.
	writeShipFile(t, filepath.Join(dest, "c.txt"), "changed over there", 0o644)
	if err := os.Chmod(filepath.Join(dest, "run it.sh"), 0o644); err != nil {
		t.Fatal(err)
	}
	third := shipOnce(t, d, repo)
	if third.FilesTransferred != 2 || readFile(t, filepath.Join(dest, "c.txt")) != "three" {
		t.Fatalf("third ship = %+v", third)
	}
	// What somebody wrote over there is not lost, and it is named.
	if !slices.Equal(third.Replaced, []string{"c.txt"}) || !strings.HasPrefix(third.KeptIn, dest+"-kept") {
		t.Fatalf("third ship = %+v, want c.txt kept beside the checkout", third)
	}
	if got := readFile(t, filepath.Join(third.KeptIn, "c.txt")); got != "changed over there" {
		t.Fatalf("kept copy = %q", got)
	}
}

// A transfer that breaks off leaves the version the node runs in place, and the
// next try sends only what didn't arrive. What arrived for nothing is removed.
func TestSyncTreeGoesOnAfterABrokenTransfer(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	dest := filepath.Join(home, "vrooli")
	for _, name := range []string{"a", "b", "c", "d"} {
		writeShipFile(t, filepath.Join(repo, name), "old "+name, 0o644)
	}
	whole := localShellStream(home)
	d := &sshDriver{stream: whole, shipRecords: memShipRecords{}}
	shipOnce(t, d, repo)

	for _, name := range []string{"a", "b", "c", "e"} {
		writeShipFile(t, filepath.Join(repo, name), "new "+name, 0o644)
	}
	d.stream = func(ctx context.Context, cfg ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error) {
		if opts.StdinReader == nil {
			return whole(ctx, cfg, command, opts)
		}
		// The line breaks after two files.
		writeShipFile(t, filepath.Join(dest, "a"), "new a", 0o644)
		writeShipFile(t, filepath.Join(dest, "e"), "new e", 0o644)
		return ssh.Result{ExitCode: 255, Stderr: "Timeout, server not responding."}, nil
	}
	if _, err := ship(t, d, repo); err == nil {
		t.Fatal("a broken transfer must be reported")
	}
	for name, want := range map[string]string{"b": "old b", "c": "old c", "d": "old d"} {
		if got := readFile(t, filepath.Join(dest, name)); got != want {
			t.Fatalf("%s = %q: the running version must stay whole", name, got)
		}
	}

	d.stream = whole
	if err := os.Remove(filepath.Join(repo, "e")); err != nil {
		t.Fatal(err)
	}
	if res := shipOnce(t, d, repo); res.FilesTransferred != 2 || res.FilesDeleted != 1 {
		t.Fatalf("next try = %+v, want only b and c sent and e removed", res)
	}
	gone(t, filepath.Join(dest, "e"))
}

// Bridge takes back only what is still exactly what it delivered or what was
// committed there. Private folders sent by an earlier version are such a case.
func TestSyncTreeLeavesAloneWhatWasChangedOverThere(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	dest := filepath.Join(home, "vrooli")
	for _, name := range []string{"keep.txt", "output/as-sent.txt", "output/edited.txt", "link-target"} {
		writeShipFile(t, filepath.Join(repo, filepath.FromSlash(name)), "sent "+name, 0o644)
	}
	for _, name := range []string{"link", "moved-link"} {
		if err := os.Symlink("link-target", filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeShipFile(t, filepath.Join(dest, "committed.txt"), "base", 0o644)
	writeShipFile(t, filepath.Join(dest, "committed-edited.txt"), "base", 0o644)
	gitBase(t, dest, "committed.txt", "committed-edited.txt")
	writeShipFile(t, filepath.Join(dest, "committed-edited.txt"), "their own work", 0o644)

	d := &sshDriver{stream: localShellStream(home), shipRecords: memShipRecords{}}
	shipOnce(t, d, repo)
	if again := shipOnce(t, d, repo); again.FilesTransferred != 0 || again.FilesDeleted != 1 {
		t.Fatalf("links are compared too, and only committed.txt goes: %+v", again)
	}
	gone(t, filepath.Join(dest, "committed.txt"))

	writeShipFile(t, filepath.Join(dest, "output", "edited.txt"), "their own work", 0o644)
	writeShipFile(t, filepath.Join(dest, "output", "made-there.txt"), "their own work", 0o644)
	moved := filepath.Join(dest, "moved-link")
	if err := errors.Join(os.Remove(moved), os.Symlink("keep.txt", moved)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.RemoveAll(filepath.Join(repo, "output")), os.Remove(filepath.Join(repo, "link")), os.Remove(filepath.Join(repo, "moved-link"))); err != nil {
		t.Fatal(err)
	}
	res := shipOnce(t, d, repo)
	if want := []string{"moved-link", "output/edited.txt"}; res.FilesDeleted != 2 || !slices.Equal(res.Kept, want) {
		t.Fatalf("result = %+v, want 2 removed and %v kept", res, want)
	}
	if text := shipSummary(res, 2, nil); !strings.Contains(text, "output/edited.txt") {
		t.Fatalf("the result must name what stayed: %q", text)
	}
	gone(t, filepath.Join(dest, "output", "as-sent.txt"))
	gone(t, filepath.Join(dest, "link"))
	for _, name := range []string{"output/edited.txt", "output/made-there.txt", "committed-edited.txt"} {
		if got := readFile(t, filepath.Join(dest, filepath.FromSlash(name))); got != "their own work" {
			t.Fatalf("%s = %q", name, got)
		}
	}

	// Where something new has to go, their work stops the ship before any change.
	writeShipFile(t, filepath.Join(repo, "output", "edited.txt", "inside"), "x", 0o644)
	writeShipFile(t, filepath.Join(repo, "keep.txt"), "newer", 0o644)
	if _, err := ship(t, d, repo); err == nil || !strings.Contains(err.Error(), "output/edited.txt") {
		t.Fatalf("err = %v, want the file named", err)
	}
	if got := readFile(t, filepath.Join(dest, "keep.txt")); got != "sent keep.txt" {
		t.Fatalf("something was changed although the ship had to stop: %q", got)
	}
}

// After a ship that broke off, the older version of a file may still be there.
// It is Bridge's own and goes when the file is gone here.
func TestSyncTreeRecognisesTheOlderVersionAfterABrokenTransfer(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	dest := filepath.Join(home, "vrooli")
	whole := localShellStream(home)
	d := &sshDriver{stream: whole, shipRecords: memShipRecords{}}
	writeShipFile(t, filepath.Join(repo, "a"), "old", 0o644)
	writeShipFile(t, filepath.Join(repo, "b"), "old", 0o644)
	shipOnce(t, d, repo)
	writeShipFile(t, filepath.Join(repo, "a"), "new", 0o644)
	d.stream = func(ctx context.Context, cfg ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error) {
		if opts.StdinReader == nil {
			return whole(ctx, cfg, command, opts)
		}
		return ssh.Result{ExitCode: 255}, nil
	}
	if _, err := ship(t, d, repo); err == nil {
		t.Fatal("a broken transfer must be reported")
	}
	d.stream = whole
	if err := os.Remove(filepath.Join(repo, "a")); err != nil {
		t.Fatal(err)
	}
	if res := shipOnce(t, d, repo); res.FilesDeleted != 1 || len(res.Kept) != 0 {
		t.Fatalf("result = %+v, want the older a removed", res)
	}
	gone(t, filepath.Join(dest, "a"))
}

// A file may become a folder, and a folder a file.
func TestSyncTreeClearsWhatStandsInTheWay(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	writeShipFile(t, filepath.Join(repo, "one"), "file", 0o644)
	writeShipFile(t, filepath.Join(repo, "two", "x"), "in a folder", 0o644)
	d := &sshDriver{stream: localShellStream(home), shipRecords: memShipRecords{}}
	shipOnce(t, d, repo)
	for _, name := range []string{"one", "two"} {
		if err := os.RemoveAll(filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeShipFile(t, filepath.Join(repo, "one", "x"), "in a folder", 0o644)
	writeShipFile(t, filepath.Join(repo, "two"), "file", 0o644)
	shipOnce(t, d, repo)
	if got := readFile(t, filepath.Join(home, "vrooli", "one", "x")) + readFile(t, filepath.Join(home, "vrooli", "two")); got != "in a folderfile" {
		t.Fatalf("got %q", got)
	}
}

func TestLeftoversNeverNameAPathOutsideTheCheckout(t *testing.T) {
	before, after := leftovers([]string{"kept"}, []string{"kept", "gone", "../escape", "/abs", "a/./b"})
	if len(before) != 0 || strings.Join(after, ",") != "gone" {
		t.Fatalf("before %v, after %v: want only the path inside the checkout", before, after)
	}
}

// With this project's own contract: what a copy for another computer is made of.
func TestShipPolicySendsTheProductAndNoPrivateWork(t *testing.T) {
	policy, err := loadShipPolicy(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	committed := []string{"go.mod", "cli/main.go", "scenarios/app/api/main.go", "scenarios/app/data/seed.json"}
	others := []string{
		"scenarios/new-app/api/main.go", "internal/new/new.go", "cli/new.go", // work in progress
		"output/letter.pdf", "artifacts/shot.png", "TODAY.md", // the person's own
		"scenarios/app/data/app.db", ".vrooli/evidence/run.json", "scenarios/app/coverage/x.html", // each computer's own
	}
	got := strings.Join(policy.source(committed, others), " ")
	want := "cli/main.go cli/new.go go.mod internal/new/new.go scenarios/app/api/main.go scenarios/app/data/seed.json scenarios/new-app/api/main.go"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if !policy.nodeOwned("scenarios/app/data/app.db") || policy.nodeOwned("scenarios/app/api/main.go") {
		t.Fatal("an app's data belongs to the computer it is on, its source doesn't")
	}
	if policy.nodeOwned("output/game/data/world.dat") {
		t.Error("a private file sent by mistake would stay on the other computer for good")
	}
}

func TestShipPolicyLeavesProtoSelectionsOnTheirOwnComputer(t *testing.T) {
	policy, err := loadShipPolicy(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const stamp = "packages/proto/gen/.vrooli-proto-artifact.json"
	const descriptor = "packages/proto/gen/descriptor/image.binpb"
	for _, sources := range [][]string{
		policy.source([]string{descriptor, stamp}, nil),
		policy.source([]string{descriptor}, []string{stamp}),
	} {
		if !slices.Equal(sources, []string{descriptor}) {
			t.Fatalf("shipped Proto files = %v, want only the generated descriptor", sources)
		}
	}
	if !policy.nodeOwned(stamp) {
		t.Fatal("an old ship record would remove the node's own selection stamp")
	}
}
