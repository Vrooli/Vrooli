package appdata

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mine are the copies that only a person deletes.
func (c computer) mine() []Copy {
	c.Helper()
	copies, err := c.store().Copies()
	c.must(err)
	var mine []Copy
	for _, kept := range copies {
		if kept.Mine() {
			mine = append(mine, kept)
		}
	}
	return mine
}

func (c computer) inCopy(kept Copy, name string) string {
	return filepath.Join(c.store().in(kept, "data"), name)
}

// folder is something to put in place, as another computer would send it.
func (c computer) folder(content string) string {
	c.Helper()
	dir := c.TempDir()
	c.write(filepath.Join(dir, "data", "app.db"), content)
	return dir
}

func TestEmptyStorageRootAndEmptyWorkFolderAreDifferent(t *testing.T) {
	c := newComputer(t)
	store := c.store()
	c.must(os.MkdirAll(c.data(""), 0o700))
	look, err := store.Look(t.Context())
	c.must(err)
	if !look.Nothing {
		t.Fatal("a storage root by itself counted as work")
	}
	c.must(os.Mkdir(c.data("Inbox"), 0o700))
	look, err = store.Look(t.Context())
	c.must(err)
	if look.Nothing || look.Bytes != 0 {
		t.Fatal("a zero-byte work folder was lost from the review")
	}
	kept, err := store.Replace(t.Context(), c.folder("next"), Left{Why: WhyReplaced})
	c.must(err)
	c.tidy()
	if !kept.Mine() || !isFolder(c.inCopy(kept, "Inbox")) {
		t.Fatal("cleanup deleted the person's empty work folder")
	}
	_, err = store.PutBack(t.Context(), kept.ID(), Left{Why: WhyReplaced})
	c.must(err)
	if !isFolder(c.data("Inbox")) {
		t.Fatal("the empty work folder was not restored")
	}
}

// tidy is what the installer does after every change, as harsh as it can be.
func (c computer) tidy() {
	c.Helper()
	c.must(c.store().Prune(func(Copy) bool { return false }))
}

func TestWhatIsReplacedIsKeptUntilAPersonDeletesIt(t *testing.T) {
	for _, why := range []Why{WhyReplaced, WhyCutOff, WhyArrived, "a reason from a later Vrooli", ""} {
		t.Run(string(why), func(t *testing.T) {
			c := newComputer(t)
			c.write(c.data("app.db"), "a week of work")
			c.write(c.config("look.json"), "dark")
			kept, err := c.store().Replace(t.Context(), c.folder("older"), Left{Release: "2.0.0-abc", Why: why})
			c.must(err)
			c.want(c.data("app.db"), "older")
			c.gone(c.config("look.json"))
			c.tidy()
			mine := c.mine()
			if len(mine) != 1 || mine[0].ID() != kept.ID() || mine[0].Release != "2.0.0-abc" || mine[0].KeptAt.IsZero() || mine[0].Bytes == 0 {
				t.Fatalf("kept %+v", mine)
			}
			c.want(c.inCopy(kept, "app.db"), "a week of work")
			c.want(filepath.Join(c.store().path(kept.ID()), "config", "look.json"), "dark")
			c.must(c.store().Drop(kept.ID()))
			c.gone(c.store().path(kept.ID()))
		})
	}
}

func TestVrooliDeletesOnlyItsOwnCopies(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	before, err := c.store().Keep(t.Context(), Left{Release: "1.0.0-abc"})
	c.must(err)
	c.write(c.data("app.db"), "changed by one that never answered")
	silent, err := c.store().PutBack(t.Context(), before.ID(), Left{Release: "2.0.0-abc", Why: WhySilent})
	c.must(err)
	c.tidy()
	c.gone(c.store().path(before.ID()))
	c.gone(c.store().path(silent.ID()))
	c.want(c.data("app.db"), "first")
}

func TestTheSameDataMakesNoCopy(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	kept, err := c.store().Replace(t.Context(), c.folder("first"), Left{Why: WhyReplaced})
	c.must(err)
	if kept.Why != "" || len(c.mine()) != 0 {
		t.Errorf("kept %+v", kept)
	}
	// One byte is enough to be something else.
	_, err = c.store().Replace(t.Context(), c.folder("firsT"), Left{Why: WhyReplaced})
	c.must(err)
	if mine := c.mine(); len(mine) != 1 {
		t.Errorf("kept %+v", mine)
	}
}

func TestWhatIsNotThereIsNotACopyOfAPerson(t *testing.T) {
	c := newComputer(t)
	kept, err := c.store().Replace(t.Context(), c.folder("arrived"), Left{Why: WhyArrived})
	c.must(err)
	if !kept.Nothing || len(c.mine()) != 0 {
		t.Errorf("kept %+v", kept)
	}
	// And going back to nothing works too.
	_, err = c.store().TakeBack(t.Context(), kept.ID(), Left{Why: WhySilent})
	c.must(err)
	c.gone(c.data("app.db"))
}

// elsewhere moves the app's data to another folder and leaves a link, as people
// do when a disk is full.
func (c computer) elsewhere(dir string) string {
	c.Helper()
	to := filepath.Join(dir, "moved")
	c.must(os.Rename(filepath.Dir(c.data("x")), to))
	c.must(os.Symlink(to, filepath.Dir(c.data("x"))))
	return to
}

// secondDisk is a folder on another disk than the home, where there is one.
func secondDisk(t *testing.T, home string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "appdata-test-")
	if err != nil {
		t.Skip("this computer has no second disk to try")
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if sameDisk(dir, home) {
		t.Skip("this computer has no second disk to try")
	}
	return dir
}

func TestDataOnAnotherDiskIsCopiedAndPutBack(t *testing.T) {
	for name, place := range map[string]func(*testing.T, string) string{
		"same disk":   func(t *testing.T, _ string) string { return t.TempDir() },
		"second disk": secondDisk,
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer(t)
			c.write(c.data("app.db"), "first")
			disk := place(t, c.home)
			if name == "second disk" {
				// A rename cannot go from one disk to another.
				c.must(os.CopyFS(filepath.Join(disk, "moved"), os.DirFS(filepath.Dir(c.data("x")))))
				c.must(os.RemoveAll(filepath.Dir(c.data("x"))))
				c.must(os.Symlink(filepath.Join(disk, "moved"), filepath.Dir(c.data("x"))))
			} else {
				c.elsewhere(disk)
			}
			moved := filepath.Join(disk, "moved")
			look, err := c.store().Look(t.Context())
			c.must(err)
			if look.Bytes != 5 || look.Nothing || len(look.Linked) != 1 || look.Linked[0] != moved {
				t.Errorf("look = %+v", look)
			}
			before, err := c.store().Keep(t.Context(), Left{Release: "1.0.0-abc"})
			c.must(err)
			c.want(c.inCopy(before, "app.db"), "first")
			c.write(c.data("app.db"), "second")
			kept, err := c.store().TakeBack(t.Context(), before.ID(), Left{Release: "2.0.0-abc", Why: WhyCutOff})
			c.must(err)
			c.want(filepath.Join(moved, "app.db"), "first")
			c.want(c.inCopy(kept, "app.db"), "second")
			folder := c.store().Folder(kept)
			if name != "second disk" {
				folder = filepath.Join(folder, "data")
			}
			c.want(filepath.Join(folder, "app.db"), "second")
			if !isLink(filepath.Dir(c.data("x"))) {
				t.Error("the link is gone")
			}
			// Nothing comes in, and the link must still lead somewhere.
			_, err = c.store().Replace(t.Context(), t.TempDir(), Left{Why: WhyReplaced})
			c.must(err)
			c.gone(filepath.Join(moved, "app.db"))
			if _, err := c.store().Look(t.Context()); err != nil {
				t.Error(err)
			}
			// What a copy has on the other disk is deleted with it.
			copies, err := c.store().Copies()
			c.must(err)
			for _, kept := range copies {
				c.must(c.store().Drop(kept.ID()))
			}
			if left, err := os.ReadDir(disk); err != nil || len(left) != 1 {
				t.Errorf("left on the other disk: %v, %v", left, err)
			}
		})
	}
}

func TestADiskThatIsNotThereIsNotAnEmptyApp(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	moved := c.elsewhere(t.TempDir())
	c.must(os.Rename(moved, moved+"-unplugged"))
	var refused Refusal
	if _, err := c.store().Look(t.Context()); !errors.As(err, &refused) || !strings.Contains(err.Error(), "Connect it first") {
		t.Errorf("look: %v", err)
	}
	if _, err := c.store().Keep(t.Context(), Left{}); !errors.As(err, &refused) {
		t.Errorf("keep: %v", err)
	}
	if _, err := c.store().Replace(t.Context(), c.folder("older"), Left{}); !errors.As(err, &refused) {
		t.Errorf("replace: %v", err)
	}
	c.want(filepath.Join(moved+"-unplugged", "app.db"), "first")

	// The same when the link is further up.
	c = newComputer(t)
	c.must(os.MkdirAll(filepath.Join(c.home, ".vrooli"), 0o755))
	c.must(os.Symlink(filepath.Join(t.TempDir(), "gone"), filepath.Join(c.home, ".vrooli", "data")))
	if _, err := c.store().Look(t.Context()); !errors.As(err, &refused) {
		t.Errorf("look: %v", err)
	}
}

// The data moved to a second disk, a copy stayed there, and the data moved on.
// Without that disk the copy looks like one of nothing.
func TestACopyOnADiskThatIsNotThereIsNotPutBack(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "years of work")
	disk := secondDisk(t, c.home)
	live, moved := filepath.Dir(c.data("x")), filepath.Join(disk, "drive", "moved")
	c.must(os.MkdirAll(filepath.Dir(moved), 0o755))
	c.must(os.CopyFS(moved, os.DirFS(live)))
	c.must(os.RemoveAll(live))
	c.must(os.Symlink(moved, live))
	kept, err := c.store().Replace(t.Context(), c.folder("older"), Left{Why: WhyReplaced})
	c.must(err)
	if kept.Elsewhere["data"] == "" {
		t.Fatalf("the copy is not on the second disk: %+v", kept)
	}
	c.must(os.Remove(live))
	c.write(c.data("app.db"), "back at home")
	c.must(os.Rename(filepath.Join(disk, "drive"), filepath.Join(disk, "unplugged")))

	for name, put := range map[string]func(context.Context, string, Left) (Copy, error){"put back": c.store().PutBack, "taken back": c.store().TakeBack} {
		if _, err := put(t.Context(), kept.ID(), Left{Why: WhyReplaced}); !errors.As(err, new(Refusal)) || !strings.Contains(err.Error(), "Connect it first") {
			t.Errorf("%s: %v", name, err)
		}
		c.want(c.data("app.db"), "back at home")
	}
	c.must(os.Rename(filepath.Join(disk, "unplugged"), filepath.Join(disk, "drive")))
	_, err = c.store().PutBack(t.Context(), kept.ID(), Left{Why: WhyReplaced})
	c.must(err)
	c.want(c.data("app.db"), "years of work")
}

func TestLinksThatLeadOutAreNamedAndLeftAlone(t *testing.T) {
	c := newComputer(t)
	outside := t.TempDir()
	c.write(filepath.Join(outside, "photo"), "x")
	c.write(c.data("app.db"), "first")
	c.must(os.Symlink(outside, c.data("photos")))
	c.must(os.Symlink("app.db", c.data("same-place")))
	look, err := c.store().Look(t.Context())
	c.must(err)
	if len(look.Outside) != 1 || look.Outside[0] != outside {
		t.Errorf("outside = %v", look.Outside)
	}
	c.must(c.store().Delete())
	c.gone(c.data("app.db"))
	c.want(filepath.Join(outside, "photo"), "x")
}

func TestDeletingEverythingFollowsAMovedFolderAndTakesTheCopies(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	_, err := c.store().Replace(t.Context(), c.folder("older"), Left{Why: WhyReplaced})
	c.must(err)
	moved := c.elsewhere(t.TempDir())
	c.must(c.store().Delete())
	c.gone(filepath.Join(moved, "app.db"))
	c.gone(filepath.Dir(c.data("x")))
	if copies, err := c.store().Copies(); err != nil || len(copies) != 0 {
		t.Errorf("copies %v, %v", copies, err)
	}
}

func TestASwapThatCannotBeginChangesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	parent := filepath.Dir(filepath.Dir(c.data("x")))
	c.must(os.Chmod(parent, 0o500))
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	if _, err := c.store().Replace(t.Context(), c.folder("older"), Left{Why: WhyReplaced}); err == nil {
		t.Error("replaced in a folder that cannot be changed")
	}
	var refused Refusal
	if _, err := c.store().Keep(t.Context(), Left{}); !errors.As(err, &refused) {
		t.Errorf("a change was allowed that could not be taken back: %v", err)
	}
	c.want(c.data("app.db"), "first")
	c.must(c.start())
	entries, err := os.ReadDir(c.store().dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, entry := range entries {
		t.Errorf("left behind: %s", entry.Name())
	}
}

func (c computer) config(name string) string {
	return filepath.Join(c.home, ".vrooli", "config", "vrooli", app, name)
}

// A person removes an app and wants what it kept earlier back in its place. That
// copy is theirs, so it is copied there and stays a copy.
func TestRemovingWithAnOlderCopyLeavesThatCopy(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "older work")
	older, err := c.store().Replace(t.Context(), c.folder("newer work"), Left{Why: WhyReplaced})
	c.must(err)
	c.must(c.store().WriteTry(Try{Removing: true, Release: "2.0.0-abc", Wanted: older.ID()}))
	c.must(c.store().Settle(t.Context(), WhyCutOff))

	c.want(c.data("app.db"), "older work")
	c.tidy()
	kept := map[string]string{}
	for _, one := range c.mine() {
		content, err := os.ReadFile(c.inCopy(one, "app.db"))
		c.must(err)
		kept[one.ID()] = string(content)
	}
	if len(kept) != 2 || kept[older.ID()] != "older work" || !slices.Contains(slices.Collect(maps.Values(kept)), "newer work") {
		t.Errorf("kept %v", kept)
	}
}

// refusing lets nothing get the name of one place.
type refusing struct {
	realDisk
	place string
}

func (r refusing) Rename(from, to string) error {
	if to == r.place {
		return errors.New("refused by the test")
	}
	return r.realDisk.Rename(from, to)
}

// What another computer sent was being put in place when that failed halfway:
// what was there is a copy already, and nothing is in its place yet. Whoever
// changes the app next would copy nothing, so that is finished first.
func TestAChangeFinishesWhatFailedHalfwayBeforeItCopies(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	bad := c.store()
	bad.disk = refusing{place: filepath.Dir(c.data("x"))}
	if _, err := bad.Replace(t.Context(), c.folder("sent"), Left{Why: WhyArrived}); err == nil {
		t.Fatal("it did not fail")
	}
	c.gone(c.data("app.db"))

	unlock, err := c.store().Lock(t.Context())
	c.must(err)
	defer unlock()
	c.want(c.data("app.db"), "sent")
	c.gone(c.store().path(SwapFile))
	before, err := c.store().Keep(t.Context(), Left{Release: "1.0.0-abc"})
	c.must(err)
	c.want(c.inCopy(before, "app.db"), "sent")
	if mine := c.mine(); len(mine) != 1 || mine[0].Why != WhyArrived {
		t.Errorf("kept %+v", mine)
	} else {
		c.want(c.inCopy(mine[0], "app.db"), "first")
	}
}
