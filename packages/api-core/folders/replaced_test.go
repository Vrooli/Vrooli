package folders

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// swapping is a folder that is about to take the place of a person's folder.
type swapping struct {
	t      *testing.T
	to     string // where the person's folder is
	folder string // the new one, where it comes from
	work   string
	d      Description
	source *Source
}

func newSwapping(t *testing.T, to string) *swapping {
	t.Helper()
	put(t, to, "theirs")
	return swappingFrom(t, makeFolder(t, 3, 100), to)
}

func swappingFrom(t *testing.T, folder, to string) *swapping {
	t.Helper()
	s := &swapping{t: t, to: to, folder: folder}
	s.work, s.d = scan(t, folder)
	var err error
	if s.source, err = OpenSource(folder, s.work, s.d); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.source.Close() })
	t.Cleanup(func() { _ = removeTree(StageDir("x", to)) }) // It has a folder that forbids clearing it.
	was, tries := rename, putBackEvery
	putBackEvery = time.Millisecond
	t.Cleanup(func() { rename, putBackEvery = was, tries })
	return s
}

func put(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "deep", "file"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *swapping) open() *Receiver {
	s.t.Helper()
	receiver, err := OpenReceiver("x", s.d, Destination{Path: s.to, IfThere: IfThereReplace}, &Rooms{})
	if err != nil {
		s.t.Fatal(err)
	}
	return receiver
}

func (s *swapping) full() *Receiver {
	s.t.Helper()
	receiver := s.open()
	fill(s.t, s.source, receiver, s.d.Pieces())
	return receiver
}

// theirs checks that a person's folder is at dir, as it was.
func (s *swapping) theirs(dir string) {
	s.t.Helper()
	if data, err := os.ReadFile(filepath.Join(dir, "deep", "file")); err != nil || string(data) != "theirs" {
		s.t.Fatalf("the person's folder is not at %s: %q, %v", dir, data, err)
	}
}

// only checks that nothing but the named folders is left beside the place.
func (s *swapping) only(names ...string) {
	s.t.Helper()
	entries, err := os.ReadDir(filepath.Dir(s.to))
	if err != nil {
		s.t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		found = append(found, entry.Name())
	}
	if strings.Join(found, "|") != strings.Join(names, "|") {
		s.t.Fatalf("left there: %v, want %v", found, names)
	}
}

// failing makes the renames that no accepts fail.
func failing(no func(from, to string) bool) {
	rename = func(from, to string) error {
		if no(from, to) {
			return errors.New("a program has it open")
		}
		return os.Rename(from, to)
	}
}

func fromStage(from, _ string) bool { return filepath.Base(from) == filesDir }

func TestAReplacedFolderComesBackWhenPlacingFails(t *testing.T) {
	s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
	receiver := s.full()
	failing(fromStage)
	if err := receiver.Finish(context.Background()); ReasonOf(err) != ReasonCannotWrite {
		t.Fatal(err)
	}
	s.theirs(s.to)

	// Tried again it works, and only then the old one goes.
	rename = os.Rename
	if err := receiver.Finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Discard(); err != nil {
		t.Fatal(err)
	}
	requireSame(t, s.to, s.work, s.d)
	s.only("there")
}

func TestAFailedReplacementIsClearedWithoutTheOldFolder(t *testing.T) {
	for name, clear := range map[string]func(*Receiver, string) error{
		"by the receiver":  func(r *Receiver, _ string) error { return r.Discard() },
		"after a restart":  func(r *Receiver, to string) error { r.Close(); return DiscardStage("x", to) },
		"by its name only": func(r *Receiver, to string) error { r.Close(); return RemoveTree(StageDir("x", to)) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
			receiver := s.full()
			failing(fromStage)
			if err := receiver.Finish(context.Background()); err == nil {
				t.Fatal("it was placed")
			}
			if err := clear(receiver, s.to); err != nil {
				t.Fatal(err)
			}
			s.theirs(s.to)
			s.only("there")
		})
	}
}

// Neither rename works, so the old folder has to stay beside its place.
func TestAFolderThatCannotGoBackIsNamedAndKept(t *testing.T) {
	s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
	aside := setAside("x", s.to)
	receiver := s.full()
	failing(func(from, to string) bool { return fromStage(from, to) || from == aside })
	err := receiver.Finish(context.Background())
	if ReasonOf(err) != ReasonCannotWrite || !strings.Contains(err.Error(), aside) {
		t.Fatalf("it does not say where the folder is: %v", err)
	}
	s.theirs(aside)
	for range 2 {
		var kept *NotPutBack
		if err := receiver.Discard(); !errors.As(err, &kept) || kept.At != aside || kept.Place != s.to {
			t.Fatalf("clearing up says %v", err)
		}
		s.theirs(aside)
		s.only("replaced-x")
	}

	// The next chance is taken, also when the stage is long gone.
	rename = os.Rename
	if err := DiscardStage("x", s.to); err != nil {
		t.Fatal(err)
	}
	s.theirs(s.to)
	s.only("there")
}

// Somebody put a folder where the old one was. Both are a person's.
func TestAFolderIsNotPutBackOverAnother(t *testing.T) {
	s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
	aside := setAside("x", s.to)
	receiver := s.full()
	failing(func(from, to string) bool {
		if fromStage(from, to) {
			put(t, s.to, "new work")
		}
		return fromStage(from, to)
	})
	if err := receiver.Finish(context.Background()); err == nil || !strings.Contains(err.Error(), aside) {
		t.Fatal(err)
	}
	rename = os.Rename
	if err := receiver.Finish(context.Background()); ReasonOf(err) != ReasonAlreadyThere || !strings.Contains(err.Error(), aside) {
		t.Fatalf("tried again: %v", err)
	}
	if err := receiver.Discard(); err == nil {
		t.Fatal("clearing up does not say that a folder is still aside")
	}
	s.theirs(aside)
	if data, _ := os.ReadFile(filepath.Join(s.to, "deep", "file")); string(data) != "new work" {
		t.Fatalf("the folder there now holds %q", data)
	}
	s.only("replaced-x", "there")
}

const (
	endsAfter = "FOLDERS_TEST_ENDS_AFTER_RENAME"
	endsPlace = "FOLDERS_TEST_PLACE"
	endsFrom  = "FOLDERS_TEST_FROM"
)

// TestEndsWhileReplacing is the program that is killed in the next test.
func TestEndsWhileReplacing(t *testing.T) {
	moment := os.Getenv(endsAfter)
	if moment == "" {
		t.Skip("only runs as the program another test kills")
	}
	s := swappingFrom(t, os.Getenv(endsFrom), os.Getenv(endsPlace))
	receiver := s.full()
	rename = func(from, to string) error {
		err := os.Rename(from, to)
		if (moment == "new") == fromStage(from, to) {
			os.Exit(3)
		}
		return err
	}
	_ = receiver.Finish(context.Background())
}

// killed runs the replacement in a program that ends right after one of its
// two renames.
func (s *swapping) killed(moment string) {
	s.t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestEndsWhileReplacing$")
	cmd.Env = append(os.Environ(), endsAfter+"="+moment, endsPlace+"="+s.to, endsFrom+"="+s.folder)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		s.t.Fatalf("it ended with %v: %s", err, out)
	}
}

func TestAProgramThatEndsWhileReplacingLosesNothing(t *testing.T) {
	between := func(t *testing.T) *swapping {
		s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
		s.killed("old")
		if _, err := os.Lstat(s.to); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("it did not end between the two: %v", err)
		}
		return s
	}
	t.Run("between the two, then cleared", func(t *testing.T) {
		s := between(t)
		if err := DiscardStage("x", s.to); err != nil {
			t.Fatal(err)
		}
		s.theirs(s.to)
		s.only("there")
	})
	t.Run("between the two, then only started again", func(t *testing.T) {
		s := between(t)
		if at := PlacedAt("x", s.to); at != "" {
			t.Fatalf("it is said to stand at %s", at)
		}
		if err := PutBack("x", s.to); err != nil {
			t.Fatal(err)
		}
		s.theirs(s.to)
	})
	t.Run("between the two, then finished", func(t *testing.T) {
		s := between(t)
		receiver := s.open()
		s.theirs(s.to)
		if err := receiver.Finish(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		requireSame(t, s.to, s.work, s.d)
		s.only("there")
	})
	t.Run("between the two, then something else is sent", func(t *testing.T) {
		s := between(t)
		_, other := scan(t, makeFolder(t, 5, 70))
		receiver, err := OpenReceiver("x", other, Destination{Path: s.to, IfThere: IfThereReplace}, &Rooms{})
		if err != nil {
			t.Fatal(err)
		}
		s.theirs(s.to)
		if err := receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		s.theirs(s.to)
		s.only("there")
	})
	for name, after := range map[string]func(*swapping){
		"cleared": func(s *swapping) {
			if err := DiscardStage("x", s.to); err != nil {
				s.t.Fatal(err)
			}
		},
		"opened": func(s *swapping) {
			if err := PutBack("x", s.to); err != nil {
				s.t.Fatal(err)
			}
			if at := PlacedAt("x", s.to); at != s.to {
				s.t.Fatalf("the new folder stands, and is said to be at %q", at)
			}
			receiver := s.open()
			if receiver.Placed() != s.to {
				s.t.Fatalf("the new folder stands, and it says %q", receiver.Placed())
			}
			if err := receiver.Discard(); err != nil {
				s.t.Fatal(err)
			}
		},
	} {
		t.Run("after both, then "+name, func(t *testing.T) {
			s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
			s.killed("new")
			after(s)
			requireSame(t, s.to, s.work, s.d)
			s.only("there")
		})
	}
}

// Cancelling waits for the swap, so it finds either folder whole in the place.
func TestCancellingWhileReplacingLeavesOneWholeFolder(t *testing.T) {
	for round := range 40 {
		s := newSwapping(t, filepath.Join(t.TempDir(), "there"))
		receiver := s.full()
		receiver.FinishSoon(context.Background())
		time.Sleep(time.Duration(round) * 50 * time.Microsecond)
		if err := receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		if receiver.Placed() != "" {
			requireSame(t, s.to, s.work, s.d)
		} else {
			s.theirs(s.to)
		}
		s.only("there")
	}
}

// The place is on another disk than everything else, or is a link that leads
// to one.
func TestReplacingOnAnotherDisk(t *testing.T) {
	const disk = "/dev/shm"
	if runtime.GOOS != "linux" || sameDisk(t, disk, t.TempDir()) {
		t.Skip("there is no second disk to use here")
	}
	other, err := os.MkdirTemp(disk, "folders-test-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = removeTree(other) })
	for name, x := range map[string]struct {
		fails bool
		to    func(t *testing.T) string
	}{
		"placed":             {false, func(*testing.T) string { return filepath.Join(other, "a", "there") }},
		"failed":             {true, func(*testing.T) string { return filepath.Join(other, "b", "there") }},
		"a link to it":       {false, func(t *testing.T) string { return linkTo(t, filepath.Join(other, "c")) }},
		"a link to it fails": {true, func(t *testing.T) string { return linkTo(t, filepath.Join(other, "d")) }},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSwapping(t, x.to(t))
			receiver := s.full()
			if x.fails {
				failing(fromStage)
			}
			if err := receiver.Finish(context.Background()); (err != nil) != x.fails {
				t.Fatal(err)
			}
			if err := receiver.Discard(); err != nil {
				t.Fatal(err)
			}
			if x.fails {
				s.theirs(s.to)
			} else {
				requireSame(t, s.to, s.work, s.d)
			}
			s.only("there")
		})
	}
	// Only the link was replaced. What it led to is somebody's folder still.
	(&swapping{t: t}).theirs(filepath.Join(other, "c"))
}

func linkTo(t *testing.T, folder string) string {
	t.Helper()
	put(t, folder, "theirs")
	link := filepath.Join(t.TempDir(), "there")
	if err := os.Symlink(folder, link); err != nil {
		t.Skip(err)
	}
	return link
}

func sameDisk(t *testing.T, a, b string) bool {
	t.Helper()
	probe := filepath.Join(b, "probe")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(probe)
	to := filepath.Join(a, "folders-test-probe")
	defer os.Remove(to)
	return os.Rename(probe, to) == nil
}
