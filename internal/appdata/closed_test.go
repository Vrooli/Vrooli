package appdata

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// closed is a folder with something in it that this user may not open, as an
// app makes one that runs as another user.
func (c computer) closed(dir string) {
	c.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		c.Skip("no folder can be closed to this user")
	}
	c.write(filepath.Join(dir, "inside"), "still here")
	c.mode(dir, 0)
}

func (c computer) mode(path string, mode os.FileMode) {
	c.Helper()
	c.must(os.Chmod(path, mode))
	// It may have moved by then.
	c.Cleanup(func() {
		_ = filepath.WalkDir(c.home, func(path string, _ os.DirEntry, _ error) error {
			_ = os.Chmod(path, 0o700)
			return nil
		})
	})
}

// refused wants a sentence for a person that names the place.
func (c computer) refused(err error, place string) {
	c.Helper()
	if err == nil || !strings.Contains(err.Error(), place) || !strings.Contains(err.Error(), "Give yourself access") || strings.Contains(err.Error(), "permission denied") {
		c.Errorf("%v does not say what to do about %s", err, place)
	}
}

// tried is an app whose new release was started and then cut off.
func (c computer) tried() string {
	c.Helper()
	kept, err := c.store().Keep(c.Context(), Left{Release: "1"})
	c.must(err)
	c.must(c.store().WriteTry(Try{Release: release, Started: true, Before: kept.ID()}))
	return kept.ID()
}

func TestAClosedFolderKeepsNoAppFromStarting(t *testing.T) {
	for _, inBoth := range []bool{false, true} {
		c := newComputer(t)
		c.write(c.data("app.db"), "before")
		if inBoth {
			c.write(c.data("zz/inside"), "still here")
		}
		c.tried()
		if !inBoth {
			c.write(c.data("app.db"), "of the new one")
		}
		c.closed(c.data("zz"))
		c.must(c.start())
		c.want(c.data("app.db"), "before")
		c.must(c.start())
		copies := c.mine()
		if len(copies) != 1 || copies[0].Nothing {
			t.Fatalf("what was there is kept as %+v", copies)
		}
		c.tidy()
		zz := c.inCopy(copies[0], "zz")
		c.refused(c.store().Drop(copies[0].ID()), zz)
		if len(c.mine()) != 1 {
			t.Error("a copy that can't be deleted is no longer listed")
		}
		c.refused(c.store().MayUse(t.Context(), copies[0].ID()), zz)
		c.must(os.Chmod(zz, 0o700))
		c.want(filepath.Join(zz, "inside"), "still here")
		c.must(c.store().Drop(copies[0].ID()))
		c.gone(zz)
	}
}

// Nobody can say that there is nothing in it.
func TestACopyWithOnlyAClosedFolderIsNotEmpty(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "before")
	c.tried()
	c.must(os.Remove(c.data("app.db")))
	c.closed(c.data("zz"))
	c.must(c.start())
	if copies := c.mine(); len(copies) != 1 {
		t.Errorf("a person is not told about it: %+v", copies)
	}
}

func TestAClosedFolderIsNamedBeforeAnythingChanges(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "mine")
	c.closed(c.data("zz"))
	_, err := c.store().Look(t.Context())
	c.refused(err, c.data("zz"))
	c.refused(c.store().Delete(), c.data("zz"))
	c.want(c.data("app.db"), "mine")
	_, err = c.store().Keep(t.Context(), Left{})
	c.refused(err, c.data("zz"))
	c.must(os.Chmod(c.data("zz"), 0o700))
	c.mode(c.data("zz/inside"), 0)
	_, err = c.store().Look(t.Context())
	c.refused(err, c.data("zz/inside"))
}

// To move a folder elsewhere, one has to have the right to change it.
func TestAFolderThatCannotBeMovedStaysWhole(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "before")
	before := c.tried()
	c.write(c.data("app.db"), "of the new one")
	c.closed(c.data("zz"))
	c.must(os.Chmod(c.data("zz"), 0o700))
	c.mode(c.data(""), 0o500)
	c.refused(c.start(), strings.TrimSuffix(c.data(""), "/"))
	c.gone(c.store().path(SwapFile))
	c.want(c.data("app.db"), "of the new one")
	unlock, err := c.store().Lock(t.Context())
	c.must(err)
	unlock()
	_, err = c.store().Look(t.Context())
	c.refused(err, strings.TrimSuffix(c.data(""), "/"))
	_, err = c.store().Keep(t.Context(), Left{})
	c.refused(err, strings.TrimSuffix(c.data(""), "/"))
	c.must(c.store().Leave(before))
	c.tidy()
	if len(c.mine()) != 1 {
		t.Error("the copy from before is gone")
	}
	c.must(os.Chmod(c.data(""), 0o700))
	c.must(c.start())
	c.want(c.data("app.db"), "before")
}
