package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureAllDirs(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	r := mustResolver(t, ResolverConfig{AppID: "vrooli", EnvGet: mapEnv(nil)})

	paths, err := EnsureAllDirs(r, Options{ScenarioID: "demo", RootOverride: tmp}, 0)
	if err != nil {
		t.Fatalf("EnsureAllDirs() error = %v", err)
	}

	for _, p := range []string{paths.ConfigDir, paths.DataDir, paths.CredentialDir, paths.CacheDir, paths.LogsDir, paths.StateDir} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat(%q) error = %v", p, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", p)
		}
		if p == paths.CredentialDir && info.Mode().Perm() != 0o700 {
			t.Fatalf("credential directory mode = %v, want 0700", info.Mode().Perm())
		}
	}
}

func TestCredentialStorageHelpersEnforcePrivateModes(t *testing.T) {
	r := mustResolver(t, ResolverConfig{AppID: "vrooli", EnvGet: mapEnv(nil)})
	dir, err := EnsureCredentialDir(r, Options{ScenarioID: "demo", RootOverride: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("credential directory mode=%v, want 0700", info.Mode().Perm())
	}
	for _, parent := range []string{filepath.Dir(dir), filepath.Dir(filepath.Dir(dir))} {
		info, err := os.Stat(parent)
		if err != nil {
			t.Fatalf("credential parent %s: %v", parent, err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("credential parent %s mode=%v, want 0700", parent, info.Mode().Perm())
		}
	}
	file := filepath.Join(dir, "recovery-password")
	if err := WriteCredentialFile(file, []byte("synthetic-secret")); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("credential file mode=%v, want 0600", info.Mode().Perm())
	}
}

func TestEnsureClassDir(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	r := mustResolver(t, ResolverConfig{AppID: "vrooli", EnvGet: mapEnv(nil)})

	p, err := EnsureClassDir(r, Options{ScenarioID: "demo", RootOverride: tmp}, ClassLogs, 0)
	if err != nil {
		t.Fatalf("EnsureClassDir() error = %v", err)
	}

	if p != filepath.Join(tmp, "logs", "vrooli", "demo") {
		t.Fatalf("path = %q", p)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	target := filepath.Join(tmp, "nested", "state.json")

	if err := WriteFileAtomic(target, []byte("first"), 0); err != nil {
		t.Fatalf("WriteFileAtomic(first) error = %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(first) error = %v", err)
	}
	if string(data) != "first" {
		t.Fatalf("first write content = %q", string(data))
	}

	if err := WriteFileAtomic(target, []byte("second"), 0); err != nil {
		t.Fatalf("WriteFileAtomic(second) error = %v", err)
	}
	data, err = os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(second) error = %v", err)
	}
	if string(data) != "second" {
		t.Fatalf("second write content = %q", string(data))
	}
}

func TestWriteReaderAtomicStreamsAndPublishes(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "nested", "artifact.bin")
	size, err := WriteReaderAtomic(target, bytes.NewReader(bytes.Repeat([]byte("x"), 1<<20)), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if size != 1<<20 {
		t.Fatalf("size=%d want %d", size, 1<<20)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != size || info.Mode().Perm() != 0o600 {
		t.Fatalf("published file size=%d mode=%o", info.Size(), info.Mode().Perm())
	}
}

func TestWriteReaderAtomicPreservesPriorFileOnReadError(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "artifact.bin")
	if err := os.WriteFile(target, []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteReaderAtomic(target, errorReader{}, 0o600); err == nil {
		t.Fatal("expected source read error")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "prior" {
		t.Fatalf("prior target changed: %q err=%v", got, err)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, os.ErrInvalid }

func TestWriteFileAtomicInRootContainsWrites(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := WriteFileAtomicInRoot(root, "nested/state.json", []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomicInRoot(root, "nested/state.json", []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("nested/state.json")
	if err != nil || string(data) != "second" {
		t.Fatalf("read: %q %v", data, err)
	}
	if err := WriteFileAtomicInRoot(root, "../escape", []byte("bad"), 0600); err == nil {
		t.Fatal("traversal accepted")
	}
	outside := t.TempDir()
	if err := root.Symlink(outside, "linked"); err != nil {
		t.Skip(err)
	}
	if err := WriteFileAtomicInRoot(root, "linked/escape", []byte("bad"), 0600); err == nil {
		t.Fatal("symlink escape accepted")
	}
	files, err := os.ReadDir(outside)
	if err != nil || len(files) != 0 {
		t.Fatalf("outside changed: %v %v", files, err)
	}
	files, err = rootEntries(root, "nested")
	if err != nil || len(files) != 1 {
		t.Fatalf("staging leaked: %v %v", files, err)
	}
}

func rootEntries(root *os.Root, path string) ([]os.DirEntry, error) {
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.ReadDir(-1)
}

func TestCreateTempFileIsPrivateAndExclusive(t *testing.T) {
	root := t.TempDir()
	for range 2 {
		f, err := CreateTempFile(root, "archive-*")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString("private"); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(f.Name())
		if err != nil || filepath.Dir(f.Name()) != root || runtime.GOOS != "windows" && info.Mode().Perm() != SecretFilePerm {
			t.Fatalf("temporary file %v, %v", info, err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 2 {
		t.Fatalf("reuse: %v, %v", entries, err)
	}
	if _, err := CreateTempFile(filepath.Join(root, "absent"), "archive-*"); err == nil {
		t.Fatal("created a parent implicitly")
	}
}

func TestScratchFileOnlyAccessibleThroughHandle(t *testing.T) {
	for _, prefix := range []string{"../", "a/b", "a\\b", "C:"} {
		if _, err := CreateScratchFile(prefix); err == nil {
			t.Fatalf("allowed non-local prefix %q", prefix)
		}
	}
	f, err := CreateScratchFile("private-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("private"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(f.Name()); err == nil {
		t.Fatal("read open file through another handle")
	}
	var b [7]byte
	if _, err := f.ReadAt(b[:], 0); err != nil || string(b[:]) != "private" {
		t.Fatal(string(b[:]), err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.Name()); !os.IsNotExist(err) {
		t.Fatalf("file survived close: %v", err)
	}
}
