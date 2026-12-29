package appdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
)

// fault is what goes wrong at one step.
type fault string

const (
	fails     fault = "fails"
	noRoom    fault = "finds no room"
	failsLate fault = "is done and reports a failure"
	killed    fault = "is never reached"
)

var (
	errFault = errors.New("the disk did not do it")
	errDead  = errors.New("the program is gone")
)

// badDisk is the real one until step at. From a kill on it does nothing any
// more, as if the program had ended there.
type badDisk struct {
	realDisk
	store     Store
	at, steps int
	fault     fault
	// next is a second fault, so many steps after the first.
	next      int
	nextFault fault
	dead      bool
	// far is a second disk.
	far string
	// wrong are things that no step may ever do.
	wrong []string
}

func (d *badDisk) step(do func() error, half func()) error {
	if d.dead {
		return errDead
	}
	d.steps++
	what := d.fault
	switch d.steps {
	case d.at:
	case d.at + d.next:
		what = d.nextFault
	default:
		return do()
	}
	switch what {
	case fails:
		half()
		return errFault
	case noRoom:
		return &fs.PathError{Op: "write", Err: syscall.ENOSPC}
	case failsLate:
		return errors.Join(do(), errFault)
	case killed:
		half()
		d.dead = true
	}
	return errDead
}

func nothing() {}

func (d *badDisk) Mkdir(dir string, mode fs.FileMode) error {
	return d.step(func() error { return os.MkdirAll(dir, mode) }, nothing)
}

func (d *badDisk) Rename(from, to string) error {
	return d.step(func() error {
		if d.far != "" && strings.HasPrefix(from, d.far) != strings.HasPrefix(to, d.far) {
			return syscall.EXDEV
		}
		if exists(to) {
			d.wrong = append(d.wrong, "renamed onto "+to)
		}
		return os.Rename(from, to)
	}, nothing)
}

// deletes is never right while a swap is on record, except for that record. The
// one of the change around it says nothing that the swap needs.
func (d *badDisk) deletes(path string) {
	if record := d.store.path(SwapFile); !d.dead && path != record && path != d.store.path(TryFile) && exists(record) && exists(path) {
		d.wrong = append(d.wrong, "deleted "+path+" in the middle")
	}
}

func (d *badDisk) Remove(path string) error {
	d.deletes(path)
	return d.step(func() error { return d.realDisk.Remove(path) }, nothing)
}

func (d *badDisk) RemoveAll(path string) error {
	d.deletes(path)
	return d.step(func() error { return os.RemoveAll(path) }, func() {
		// Half of it is gone already.
		_ = filepath.WalkDir(path, func(file string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			_ = os.Remove(file)
			return fs.SkipAll
		})
	})
}

func (d *badDisk) CopyFile(from, to string, info fs.FileInfo) error {
	return d.step(func() error { return d.realDisk.CopyFile(from, to, info) }, func() { _ = os.WriteFile(to, []byte("hal"), 0o600) })
}

func (d *badDisk) Symlink(leadsTo, path string) error {
	return d.step(func() error { return os.Symlink(leadsTo, path) }, nothing)
}

func (d *badDisk) Write(path string, data []byte) error {
	return d.step(func() error {
		return errors.Join(os.WriteFile(path+".new", data, 0o600), os.Rename(path+".new", path))
	}, nothing)
}

func (d *badDisk) SyncDir(string) error  { return d.step(func() error { return nil }, nothing) }
func (d *badDisk) SyncTree(string) error { return d.step(func() error { return nil }, nothing) }

// version is everything an app kept at one time.
type version map[string]string

var (
	first  = version{"data/app.db": "first", "config/look": "first"}
	second = version{"data/app.db": "second", "state/seen": "second"}
	third  = version{"data/app.db": "third", "config/look": "third", "state/seen": "third"}
	// left lies in the folder of an earlier Vrooli release, and older where the
	// app looks now. A database never gets the journal of another one.
	left    = version{"data/app.db": "years", "data/app.db-wal": "of the years", "data/files/one": "one", "data/same": "same"}
	older   = version{"data/app.db": "first", "data/app.db-wal": "of the first", "data/app.db-shm": "of the first", "data/files/one": "older", "data/same": "same", "config/look": "first"}
	carried = version{"data/app.db": "years", "data/app.db-wal": "of the years", "data/files/one": "one", "data/same": "same", "config/look": "first",
		"data/app.db.older": "first", "data/app.db-wal.older": "of the first", "data/app.db-shm.older": "of the first", "data/files.older/one": "older"}
	none = version{}
)

// small is a home with nothing but one app in it.
type small struct {
	home, far string
	store     Store
	// path is where the app itself is: in the newest Vrooli release.
	path string
}

func (c small) live(name string) string {
	place, rest, _ := strings.Cut(name, "/")
	return filepath.Join(c.home, ".vrooli", place, "vrooli", app, rest)
}

func (c small) save(files version) error {
	var failures []error
	for name, content := range files {
		path := c.live(name)
		failures = append(failures, os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(content), 0o600))
	}
	return errors.Join(failures...)
}

// becomes is what a release does to the data of the one before.
func (c small) becomes(files version) error {
	var failures []error
	for _, old := range []version{first, second, third} {
		for name := range old {
			if err := os.Remove(c.live(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(append(failures, c.save(files))...)
}

// has is what lies in the three places, found through where.
func has(where func(place string) string) (version, error) {
	found := version{}
	for _, place := range placeNames {
		root := where(place)
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || entry.IsDir() {
				return err
			}
			content, err := os.ReadFile(path)
			relative, _ := filepath.Rel(root, path)
			found[place+"/"+filepath.ToSlash(relative)] = string(content)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

// everywhere is what is in use, and then every copy a person can see.
func (c small) everywhere() ([]version, error) {
	live, err := has(func(place string) string { return strings.TrimSuffix(c.live(place+"/"), "/") })
	if err != nil {
		return nil, err
	}
	all := []version{live}
	copies, err := c.store.Copies()
	if err != nil {
		return nil, err
	}
	for _, kept := range copies {
		one, err := has(func(place string) string { return c.store.in(kept, place) })
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, nil
}

func holds(all []version, want version) bool {
	return slices.ContainsFunc(all, func(one version) bool {
		for name, content := range want {
			if one[name] != content {
				return false
			}
		}
		return true
	})
}

// change is one thing that Vrooli does to an app's data, as the installer does
// it: with what it does itself when a step fails.
type change struct {
	name string
	// before makes the home. The app keeps the first version then.
	before func(c small) error
	do     func(s Store, c small) error
	// after are the versions that may be in use in the end, done the one when
	// nothing went wrong.
	after []version
	done  version
	// kept can never be gone.
	kept []version
	// left stays in the folder of the earlier release, whatever happens.
	left version
}

const release = "2.0.0-abc"

func locked(s Store, t *testing.T, do func() error) error {
	unlock, err := s.Lock(t.Context())
	if err != nil {
		return err
	}
	defer unlock()
	return do()
}

// tries is an update that ends with a release that did what to the data, and
// wanted is the older copy that a person asked for with it.
func tries(t *testing.T, s Store, c small, wanted string) error {
	try := Try{Release: release, WasRunning: true, Wanted: wanted, SameRelease: wanted != ""}
	if err := s.WriteTry(try); err != nil {
		return err
	}
	if wanted != "" {
		left := Left{Release: "1.0.0-abc", Why: WhyReplaced, KeptAt: s.NextCopy()}
		try.Before = Copy{KeptAt: left.KeptAt}.ID()
		if err := s.WriteTry(try); err != nil {
			return err
		}
		if _, err := s.PutBack(t.Context(), wanted, left); err != nil {
			return err
		}
	} else {
		kept, err := s.Keep(t.Context(), Left{Release: "1.0.0-abc"})
		if err != nil {
			return err
		}
		try.Before = kept.ID()
		if err := s.WriteTry(try); err != nil {
			return err
		}
	}
	try.Started = true
	if err := s.WriteTry(try); err != nil {
		return err
	}
	if wanted != "" {
		return nil
	}
	return c.becomes(second)
}

func gives(s Store, t *testing.T, why Why) error {
	return s.Settle(t.Context(), why)
}

func tidies(s Store, err error) error {
	if err == nil {
		err = s.EndTry()
	}
	if err == nil {
		err = s.Prune(func(Copy) bool { return false })
	}
	return err
}

// theThird is a copy of a person's with the third version in it.
func (c small) theThird() (string, error) {
	copies, err := c.store.records()
	for _, kept := range copies {
		if kept.Why == WhyReplaced && kept.Release == "3" {
			return kept.ID(), err
		}
	}
	return "", errors.Join(err, errors.New("the third version is not there"))
}

func withThird(c small) error {
	if err := c.save(third); err != nil {
		return err
	}
	kept, err := c.store.Keep(context.Background(), Left{Release: "3"})
	if err != nil {
		return err
	}
	kept.Why = WhyReplaced
	return errors.Join(c.store.record(kept), c.becomes(first))
}

// before is the data folder in an earlier Vrooli release.
func (c small) before(name string) string {
	return filepath.Join(storage.ReleaseFolderDataDir(repocontract.SourceRootInCache(c.home, "old"), app), strings.TrimPrefix(name, "data/"))
}

func withLeft(c small) error {
	root := repocontract.SourceRootInCache(c.home, "new")
	receipt, err := json.Marshal(releaseinstall.Receipt{SchemaVersion: releaseinstall.ReceiptSchemaVersion, Version: "2.0.0", SourceRoot: root, DataOutside: true, DataLeftIn: repocontract.SourceRootInCache(c.home, "old")})
	failures := []error{err, os.MkdirAll(filepath.Dir(releaseinstall.ReceiptPath(c.home)), 0o700), os.WriteFile(releaseinstall.ReceiptPath(c.home), receipt, 0o600), c.save(older)}
	for name, content := range left {
		failures = append(failures, os.MkdirAll(filepath.Dir(c.before(name)), 0o700), os.WriteFile(c.before(name), []byte(content), 0o600))
	}
	return errors.Join(failures...)
}

func changes(t *testing.T) []change {
	return []change{
		{name: "an update that never answers", after: []version{first}, done: first, kept: []version{first},
			do: func(s Store, c small) error {
				return locked(s, t, func() error {
					_ = tries(t, s, c, "")
					return tidies(s, gives(s, t, WhySilent))
				})
			}},
		{name: "an update that nobody ended", after: []version{first}, kept: []version{first},
			do: func(s Store, c small) error {
				return locked(s, t, func() error { return tries(t, s, c, "") })
			}},
		{name: "an older copy that is taken", before: withThird, after: []version{first, third}, done: third, kept: []version{first, third},
			do: func(s Store, c small) error {
				id, err := c.theThird()
				if err != nil {
					return err
				}
				return locked(s, t, func() error {
					if tries(t, s, c, id) == nil {
						return tidies(s, nil)
					}
					return tidies(s, gives(s, t, WhySilent))
				})
			}},
		{name: "an older copy that never answers", before: withThird, after: []version{first}, done: first, kept: []version{first, third},
			do: func(s Store, c small) error {
				id, err := c.theThird()
				if err != nil {
					return err
				}
				return locked(s, t, func() error {
					_ = tries(t, s, c, id)
					return tidies(s, gives(s, t, WhySilent))
				})
			}},
		{name: "a removal that leaves an older copy", before: withThird, after: []version{first, third}, done: third, kept: []version{first, third},
			do: func(s Store, c small) error {
				id, err := c.theThird()
				if err != nil {
					return err
				}
				return locked(s, t, func() error {
					if err := s.WriteTry(Try{Release: "1.0.0-abc", Removing: true, Wanted: id}); err != nil {
						return err
					}
					return tidies(s, gives(s, t, WhyCutOff))
				})
			}},
		{name: "a removal with everything", before: withThird, after: []version{first, none}, done: none,
			do: func(s Store, c small) error {
				return locked(s, t, func() error {
					if err := s.WriteTry(Try{Release: "1.0.0-abc", Removing: true, DeleteData: true}); err != nil {
						return err
					}
					return tidies(s, gives(s, t, WhyCutOff))
				})
			}},
		{name: "a start after an update of Vrooli", before: withLeft, after: []version{carried}, done: carried, kept: []version{carried}, left: left,
			do: func(s Store, c small) error { return s.beforeStart(t.Context(), c.path) }},
		{name: "an update of an app that Vrooli had left behind", before: withLeft, after: []version{carried}, done: carried, kept: []version{carried}, left: left,
			do: func(s Store, c small) error {
				return locked(s, t, func() error {
					if err := s.CarryOut(t.Context(), c.path); err != nil {
						return err
					}
					_ = tries(t, s, c, "")
					return tidies(s, gives(s, t, WhySilent))
				})
			}},
		{name: "what another computer sent", after: []version{first, third}, done: third, kept: []version{first},
			before: func(c small) error {
				// It left from here once, so it may come back.
				if _, err := c.store.HandOver(context.Background(), "out", false, stands); err != nil {
					return err
				}
				there := small{home: filepath.Join(c.home, "there")}
				there.store = Open(there.home, filepath.Join(there.home, ".vrooli", "apps"), app)
				if err := there.save(third); err != nil {
					return err
				}
				parcel, err := there.store.HandOver(context.Background(), "back", false, stands)
				if err != nil {
					return err
				}
				return errors.Join(os.MkdirAll(filepath.Dir(c.arrived()), 0o700), os.Rename(parcel.Folder, c.arrived()),
					os.WriteFile(filepath.Join(c.home, "digest"), []byte(parcel.Digest), 0o600))
			},
			do: func(s Store, c small) error {
				digest, err := os.ReadFile(filepath.Join(c.home, "digest"))
				if err != nil {
					return err
				}
				return s.TakeIn(t.Context(), Parcel{Folder: c.arrived(), Digest: string(digest)}, "back", []string{filepath.Dir(c.arrived())}, stands)
			}},
	}
}

func (c small) arrived() string { return filepath.Join(ArrivedDir(c.store.appsRoot), "back") }

// memory is where thousands of small homes are quick.
func memory(t *testing.T) string {
	if dir, err := os.MkdirTemp("/dev/shm", "appdata-test-"); err == nil {
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		return dir
	}
	return t.TempDir()
}

var homes atomic.Int64

func (one change) home(root string, linked bool) (small, error) {
	c := small{home: filepath.Join(root, fmt.Sprint(homes.Add(1)))}
	c.store = Open(c.home, filepath.Join(c.home, ".vrooli", "apps"), app)
	c.path = filepath.Join(repocontract.SourceRootInCache(c.home, "new"), "scenarios", app)
	c.store.disk = &badDisk{store: c.store}
	if err := c.save(first); err != nil {
		return c, err
	}
	if linked {
		// The data was moved to another disk.
		c.far = filepath.Join(c.home, "far")
		place := strings.TrimSuffix(c.live("data/"), "/")
		if err := errors.Join(os.Mkdir(c.far, 0o700), os.Rename(place, filepath.Join(c.far, "moved")), os.Symlink(filepath.Join(c.far, "moved"), place)); err != nil {
			return c, err
		}
		c.store.disk = &badDisk{store: c.store, far: c.far}
	}
	if one.before == nil {
		return c, nil
	}
	return c, one.before(c)
}

func (c small) on(at int, what fault) (Store, *badDisk) {
	s := c.store
	d := &badDisk{store: c.store, at: at, fault: what, far: c.far}
	s.disk = d
	return s, d
}

// trouble is one case: a fault, somebody at work, a start, somebody at work
// again, and then a start on a disk that is well. A second fault comes in the
// first start or, inside, in the same program as the first one.
type trouble struct {
	at, then         int
	fault, thenFault fault
	inside, work     bool
}

func (tr trouble) String() string {
	return fmt.Sprintf("step %d %s, then step %d %s (inside %v), work %v", tr.at, tr.fault, tr.then, tr.thenFault, tr.inside, tr.work)
}

// suffer returns how many steps the change and the start after it have.
func (one change) suffer(t *testing.T, root string, linked bool, tr trouble) (steps, more int, err error) {
	c, err := one.home(root, linked)
	if err != nil {
		return 0, 0, fmt.Errorf("the home was not made: %w", err)
	}
	defer os.RemoveAll(c.home)
	s, d := c.on(tr.at, tr.fault)
	if tr.inside {
		d.next, d.nextFault = tr.then, tr.thenFault
		tr.then = 0
	}
	did := one.do(s, c)
	wrong := d.wrong
	if tr.at == 0 && did != nil {
		return 0, 0, fmt.Errorf("without any fault: %w", did)
	}
	kept := slices.Clone(one.kept)
	made := func(name string) error {
		if !tr.work {
			return nil
		}
		note := version{"data/" + name: "made by somebody " + name}
		kept = append(kept, note)
		if len(one.kept) == 0 {
			kept = nil // A person said that everything goes.
		}
		// A link that leads nowhere for a moment stops nobody.
		if place, err := os.Readlink(strings.TrimSuffix(c.live("data/"), "/")); err == nil {
			if err := os.MkdirAll(place, 0o700); err != nil {
				return err
			}
		}
		return c.save(note)
	}
	if err := made("one"); err != nil {
		return 0, 0, err
	}
	again, e := c.on(tr.then, tr.thenFault)
	_ = again.beforeStart(t.Context(), c.path)
	wrong = append(wrong, e.wrong...)
	if err := made("two"); err != nil {
		return 0, 0, err
	}
	if err := c.store.beforeStart(t.Context(), c.path); err != nil {
		return 0, 0, fmt.Errorf("the app can't start: %w", err)
	}
	if len(wrong) > 0 {
		return 0, 0, errors.New(strings.Join(wrong, "; "))
	}
	check := func(when string) error {
		all, err := c.everywhere()
		if err != nil {
			return err
		}
		for _, want := range kept {
			if !holds(all, want) {
				return fmt.Errorf("%s %v is nowhere: %v", when, want, all)
			}
		}
		live := maps.Clone(all[0])
		maps.DeleteFunc(live, func(name, _ string) bool { return name == "data/one" || name == "data/two" })
		if !slices.ContainsFunc(one.after, func(want version) bool { return maps.Equal(live, want) }) {
			return fmt.Errorf("%s the app has %v", when, live)
		}
		if tr.at == 0 && one.done != nil && !maps.Equal(live, one.done) {
			return fmt.Errorf("%s the app has %v, want %v", when, live, one.done)
		}
		return nil
	}
	if err := check("at the start"); err != nil {
		return 0, 0, err
	}
	// What the installer does next, as harsh as it can be.
	if err := locked(c.store, t, func() error { return tidies(c.store, gives(c.store, t, WhyCutOff)) }); err != nil {
		return 0, 0, err
	}
	if err := check("after tidying"); err != nil {
		return 0, 0, err
	}
	if err := c.leftovers(); err != nil {
		return 0, 0, err
	}
	for name, content := range one.left {
		if got, err := os.ReadFile(c.before(name)); err != nil || string(got) != content {
			return 0, 0, fmt.Errorf("the earlier release has %q in %s, %v", got, name, err)
		}
	}
	return d.steps, e.steps, c.store.beforeStart(t.Context(), c.path)
}

func (c small) leftovers() error {
	var left []string
	records, err := c.store.records()
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for _, kept := range records {
		for _, dir := range kept.Elsewhere {
			named[filepath.Base(dir)] = true
		}
	}
	for _, dir := range []string{c.store.dir, c.far, filepath.Dir(c.live("data")), filepath.Dir(c.live("config")), filepath.Dir(c.live("state"))} {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			known := name == app || name == "moved" || named[name] || strings.HasPrefix(name, copyPrefix)
			if !known {
				left = append(left, filepath.Join(dir, name))
			}
		}
	}
	unfinished, _ := filepath.Glob(filepath.Join(c.live("data/"), IncomingPrefix+"*"))
	if left = append(left, unfinished...); len(left) > 0 {
		return fmt.Errorf("left behind: %v", left)
	}
	return nil
}

// wanted chooses the same small part of all pairs of faults every time. With
// APPDATA_EVERY_FAULT=1 it is all of them, which takes many minutes.
func (tr trouble) wanted() bool {
	sum := fnv.New32a()
	fmt.Fprint(sum, tr)
	return os.Getenv("APPDATA_EVERY_FAULT") != "" || sum.Sum32()%64 == 0
}

// TestNoFaultLosesAnything breaks every single step of every change in every
// way, and then every step of the start that follows. Whatever happens, all that
// a person made is still there, and the app starts with one whole version of it.
func TestNoFaultLosesAnything(t *testing.T) {
	root := memory(t)
	t.Setenv("TMPDIR", root)
	var cases atomic.Int64
	for _, one := range changes(t) {
		for _, linked := range []bool{false, true} {
			name := one.name
			if linked {
				name += ", on two disks"
			}
			t.Run(name, func(t *testing.T) {
				work := make(chan trouble)
				var seen sync.WaitGroup
				var failures atomic.Int64
				run := func(tr trouble) (int, int) {
					cases.Add(1)
					steps, more, err := one.suffer(t, root, linked, tr)
					if err != nil && failures.Add(1) <= 5 {
						t.Errorf("%s: %v", tr, err)
					}
					return steps, more
				}
				steps, _ := run(trouble{})
				if steps < 10 {
					t.Fatalf("only %d steps", steps)
				}
				for range runtime.GOMAXPROCS(0) {
					seen.Go(func() {
						for tr := range work {
							all, more := run(tr)
							if !tr.work || tr.fault == noRoom {
								continue
							}
							deeper := tr
							for _, deeper.thenFault = range []fault{fails, failsLate, killed} {
								for deeper.then = 1; deeper.then <= more; deeper.then++ {
									if deeper.inside = false; deeper.wanted() {
										run(deeper)
									}
								}
								for deeper.then = 1; tr.fault != killed && deeper.then <= all-tr.at; deeper.then++ {
									if deeper.inside = true; deeper.wanted() {
										run(deeper)
									}
								}
							}
						}
					})
				}
				for at := 1; at <= steps+1; at++ {
					for _, what := range []fault{fails, noRoom, failsLate, killed} {
						work <- trouble{at: at, fault: what, work: true}
						if what != noRoom {
							work <- trouble{at: at, fault: what}
						}
					}
				}
				close(work)
				seen.Wait()
				t.Logf("%d steps", steps)
			})
		}
	}
	t.Logf("%d cases", cases.Load())

}

// TestADiskThatIsTakenOutHalfwayIsWaitedFor: a folder that cannot be seen is not
// one that has moved.
func TestADiskThatIsTakenOutHalfwayIsWaitedFor(t *testing.T) {
	root := memory(t)
	refused := 0
	for _, one := range changes(t) {
		if one.name != "an update that never answers" && one.left == nil {
			continue
		}
		for at := 1; ; at++ {
			c, err := one.home(root, true)
			if err != nil {
				t.Fatal(err)
			}
			s, d := c.on(at, killed)
			_ = one.do(s, c)
			if !d.dead {
				break
			}
			// An empty folder is what is left where a disk was.
			if err := errors.Join(os.Rename(c.far, c.far+"-out"), os.Mkdir(c.far, 0o700)); err != nil {
				t.Fatal(err)
			}
			if err := c.store.beforeStart(t.Context(), c.path); err != nil {
				refused++
				if !strings.Contains(err.Error(), "Connect it first") {
					t.Errorf("step %d: %v", at, err)
				}
			}
			if err := errors.Join(os.Remove(c.far), os.Rename(c.far+"-out", c.far)); err != nil {
				t.Fatal(err)
			}
			if err := c.store.beforeStart(t.Context(), c.path); err != nil {
				t.Errorf("step %d: the disk is back: %v", at, err)
			}
			all, err := c.everywhere()
			if err != nil || !maps.Equal(all[0], one.done) {
				t.Errorf("%s, step %d: the app has %v, %v", one.name, at, all, err)
			}
		}
	}
	if refused == 0 {
		t.Error("the disk was never missed")
	}
}

// TestWhileASwapIsCutOff stops at every step and looks at what is there before
// anything finishes it.
func TestWhileASwapIsCutOff(t *testing.T) {
	root := memory(t)
	seen := 0
	for _, one := range changes(t) {
		if one.name != "an older copy that never answers" {
			continue
		}
		for at := 1; ; at++ {
			c, err := one.home(root, false)
			if err != nil {
				t.Fatal(err)
			}
			s, d := c.on(at, killed)
			_ = one.do(s, c)
			if !d.dead {
				break
			}
			if !exists(c.store.path(SwapFile)) {
				continue
			}
			seen++
			// A person is only offered copies that are whole.
			all, err := c.everywhere()
			if err != nil {
				t.Fatal(err)
			}
			for _, kept := range all[1:] {
				if !slices.ContainsFunc([]version{first, second, third}, func(want version) bool { return maps.Equal(kept, want) }) {
					t.Errorf("step %d: a copy with %v is offered", at, kept)
				}
			}
			// Nothing is tidied away yet.
			before := c.tree(t)
			if err := c.store.Prune(func(Copy) bool { return false }); err != nil {
				t.Error(err)
			}
			if after := c.tree(t); !slices.Equal(before, after) {
				t.Errorf("step %d: %v became %v", at, before, after)
			}
			// A full disk is explained in plain words, at whatever step it is met.
			for then := 1; ; then++ {
				s, full := c.on(then, noRoom)
				err := s.beforeStart(t.Context(), c.path)
				if full.steps < then {
					break
				}
				if err != nil && !strings.Contains(err.Error(), string(refuseFull)) {
					t.Errorf("step %d: %v", at, err)
				}
			}
		}
	}
	if seen == 0 {
		t.Error("no swap was cut off")
	}
}

func (c small) tree(t *testing.T) (found []string) {
	err := filepath.WalkDir(c.home, func(path string, _ fs.DirEntry, err error) error {
		found = append(found, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}
