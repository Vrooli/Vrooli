package binaryfetch

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// folderArchive is a program with something large beside it.
func folderArchive(t *testing.T, program string) []byte {
	t.Helper()
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	files := tar.NewWriter(zipped)
	large := make([]byte, 6<<20)
	_, _ = rand.Read(large)
	for name, content := range map[string][]byte{"bin/tool": []byte(program + strings.Repeat("#", 2048)), "lib/large": large} {
		if err := files.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := files.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func serving(t *testing.T, archive []byte, answer http.HandlerFunc) Target {
	t.Helper()
	if answer == nil {
		answer = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) }
	}
	server := httptest.NewServer(answer)
	t.Cleanup(server.Close)
	return Target{Name: "tool", URL: server.URL, SHA256: fmt.Sprintf("%x", sha256.Sum256(archive)), Archive: "tar.gz", Layout: "dir", BinPath: "bin/tool"}
}

// only fails when anything but the named folders is in dir.
func only(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("in %s: %v, want %v", dir, got, want)
	}
}

func says(t *testing.T, opt, program string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(opt, "bin", "tool"))
	if err != nil || !strings.HasPrefix(string(got), program+"#") {
		t.Fatalf("the program is %.20q (%v), want %q", got, err, program)
	}
	if info, err := os.Stat(filepath.Join(opt, "lib", "large")); err != nil || info.Size() != 6<<20 {
		t.Fatalf("a part is missing: %v", err)
	}
}

// Many Linux computers have /tmp in memory, so a disk of its own.
func TestAFolderIsFetchedWhenTheTemporaryFolderIsAnotherDisk(t *testing.T) {
	parent := t.TempDir()
	other, err := os.MkdirTemp("/dev/shm", "binaryfetch-test-")
	if err != nil {
		t.Skipf("no second disk here: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(other) })
	if err := os.Mkdir(filepath.Join(parent, "probe"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(parent, "probe"), filepath.Join(other, "probe")); !errors.Is(err, syscall.EXDEV) {
		t.Skipf("not a second disk: %v", err)
	}
	t.Setenv("TMPDIR", other)
	archive := folderArchive(t, "one")
	opt, tree := filepath.Join(parent, "opt", "tool"), filepath.Join(parent, "trees", "tool")
	if _, err := FetchDir(t.Context(), serving(t, archive, nil), opt, nil); err != nil {
		t.Fatal(err)
	}
	if err := FetchTree(t.Context(), serving(t, archive, nil), tree, nil); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{opt, tree} {
		says(t, dir, "one")
		only(t, filepath.Dir(dir), "tool")
	}
	only(t, other)
}

func TestAFetchThatFailsLeavesTheFolderFromBefore(t *testing.T) {
	opt := filepath.Join(t.TempDir(), "opt", "tool")
	if _, err := FetchDir(t.Context(), serving(t, folderArchive(t, "one"), nil), opt, nil); err != nil {
		t.Fatal(err)
	}
	wrong := serving(t, folderArchive(t, "two"), nil)
	wrong.SHA256 = strings.Repeat("0", 64)
	if _, err := FetchDir(t.Context(), wrong, opt, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v", err)
	}
	says(t, opt, "one")
	only(t, filepath.Dir(opt), "tool")
}

const smallDiskEnv, childEnv = "BINARYFETCH_TEST_SMALL_DISK", "BINARYFETCH_TEST_CHILD"

// This one fills a real disk, a small one of its own.
func TestAFullDiskLeavesTheFolderFromBefore(t *testing.T) {
	small := os.Getenv(smallDiskEnv)
	if small == "" {
		dir := t.TempDir()
		command := exec.CommandContext(t.Context(), "bwrap", "--dev-bind", "/", "/", "--size", strconv.Itoa(16<<20), "--tmpfs", dir, "--setenv", smallDiskEnv, dir,
			os.Args[0], "-test.run=^TestAFullDiskLeavesTheFolderFromBefore$", "-test.v")
		output, err := command.CombinedOutput()
		if !strings.Contains(string(output), "=== RUN") {
			t.Skipf("this computer cannot make a small disk: %v %s", err, output)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		return
	}
	opt := filepath.Join(small, "opt", "tool")
	if _, err := FetchDir(t.Context(), serving(t, folderArchive(t, "one"), nil), opt, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := FetchDir(t.Context(), serving(t, folderArchive(t, "two"), nil), opt, nil); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("err = %v", err)
	}
	says(t, opt, "one")
	only(t, filepath.Dir(opt), "tool")
}

func TestFetchingChild(t *testing.T) {
	order := strings.Split(os.Getenv(childEnv), "|")
	if len(order) != 3 {
		t.Skip("only runs as the child of the next test")
	}
	_, err := FetchDir(context.Background(), Target{Name: "tool", URL: order[0], SHA256: order[1], Archive: "tar.gz", Layout: "dir", BinPath: "bin/tool"}, order[2], nil)
	t.Fatalf("it was not stopped: %v", err)
}

func TestWhatAKilledFetchLeftIsClearedAndNothingElse(t *testing.T) {
	parent, archive := t.TempDir(), folderArchive(t, "one")
	opt := filepath.Join(parent, "tool")
	half := make(chan struct{})
	stopping := serving(t, archive, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive[:len(archive)/2])
		w.(http.Flusher).Flush()
		close(half)
		<-r.Context().Done()
	})
	child := exec.Command(os.Args[0], "-test.run=^TestFetchingChild$")
	child.Env = append(os.Environ(), childEnv+"="+strings.Join([]string{stopping.URL, stopping.SHA256, opt}, "|"))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	<-half
	_ = child.Process.Kill()
	_ = child.Wait()
	left, err := os.ReadDir(parent)
	if err != nil || len(left) != 1 || !strings.HasPrefix(left[0].Name(), ".tool.binaryfetch-") {
		t.Fatalf("it was not stopped in the middle: %v, %v", left, err)
	}
	others := []string{".tool-of-mine.binaryfetch-1", ".tool.mine", "binaryfetch-1"}
	for _, name := range others {
		if err := os.Mkdir(filepath.Join(parent, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := FetchDir(t.Context(), serving(t, archive, nil), opt, nil); err != nil {
		t.Fatal(err)
	}
	says(t, opt, "one")
	only(t, parent, append(others, "tool")...)
}

func TestAFolderThatCannotGetItsNameGivesThePlaceBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fault is made with a missing folder, which reads differently there")
	}
	parent := t.TempDir()
	dest := filepath.Join(parent, "tool")
	if err := os.MkdirAll(filepath.Join(dest, "kept"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := placeTree(filepath.Join(parent, "never-there"), dest, t.TempDir()); err == nil {
		t.Fatal("placed nothing")
	}
	only(t, dest, "kept")
}
