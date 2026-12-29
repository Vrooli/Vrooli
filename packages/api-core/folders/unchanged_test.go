package folders

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestAFolderThatIsHomeCountsAsChangedInAnyDoubt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux keeps a time of change that programs cannot set, so elsewhere everything is copied")
	}
	film := func(folder string) string { return filepath.Join(folder, "out", "film") }
	for name, tc := range map[string]struct {
		change func(t *testing.T, folder string) error
		same   bool
	}{
		"nothing":        {func(*testing.T, string) error { return nil }, true},
		"it was read":    {func(_ *testing.T, f string) error { _, err := os.ReadFile(film(f)); return err }, true},
		"a file added":   {func(_ *testing.T, f string) error { return os.WriteFile(filepath.Join(f, "new"), nil, 0o600) }, false},
		"a folder added": {func(_ *testing.T, f string) error { return os.Mkdir(filepath.Join(f, "more"), 0o700) }, false},
		"a file gone":    {func(_ *testing.T, f string) error { return os.Remove(film(f)) }, false},
		"other contents, with size and time as before": {func(t *testing.T, f string) error {
			info, err := os.Stat(film(f))
			if err != nil {
				return err
			}
			if err := os.WriteFile(film(f), []byte("other"), 0o600); err != nil {
				return err
			}
			return os.Chtimes(film(f), info.ModTime(), info.ModTime())
		}, false},
		"a link turned": {func(_ *testing.T, f string) error {
			_ = os.Remove(filepath.Join(f, "link"))
			return os.Symlink("out", filepath.Join(f, "link"))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			folder, work := filepath.Join(t.TempDir(), "task-1"), t.TempDir()
			if err := os.MkdirAll(filepath.Join(folder, "out"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(film(folder), []byte("frame"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join("out", "film"), filepath.Join(folder, "link")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/etc", filepath.Join(folder, "outside")); err != nil {
				t.Fatal(err)
			}
			if err := Mark(folder, "t1"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * sameMoment)
			began := time.Now()
			if _, _, err := Scan(context.Background(), folder, work); err != nil {
				t.Fatal(err)
			}
			if err := tc.change(t, folder); err != nil {
				t.Fatal(err)
			}
			if got := Unchanged(context.Background(), folder, ManifestIn(work), began); got != tc.same {
				t.Fatalf("unchanged is %v", got)
			}
			if Unchanged(context.Background(), folder, ManifestIn(work), began.Add(-time.Hour)) {
				t.Fatal("written after reading began, and it counts as home")
			}
			if Unchanged(context.Background(), folder, filepath.Join(work, "missing"), began) {
				t.Fatal("nobody knows what is home, and it counts as home")
			}
		})
	}
}

func TestWhatIsHomeIsLeftOutAndSaid(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"task-1/film", "notes/task-1/film", "mine"} {
		file := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("frame"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, left, err := Scan(context.Background(), folder, t.TempDir(), "task-1")
	if err != nil || d.Files != 2 || d.Bytes != 10 || !slices.Equal(left.First, []LeftOut{{Path: "task-1", Why: AlreadyHome}}) {
		t.Fatalf("%+v %+v %v", d, left, err)
	}
	if bytes, err := Measure(context.Background(), folder, "task-1"); err != nil || bytes != 10 {
		t.Fatalf("%d bytes, %v", bytes, err)
	}
	only := t.TempDir()
	if err := os.MkdirAll(filepath.Join(only, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if bytes, _ := Measure(context.Background(), only); bytes != 0 {
		t.Fatalf("no files, and it measures %d", bytes)
	}
	if err := os.WriteFile(filepath.Join(only, "done"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if bytes, _ := Measure(context.Background(), only); bytes == 0 {
		t.Fatal("an empty file is still a file, and nothing would be copied")
	}
}
