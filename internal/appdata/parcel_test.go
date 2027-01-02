package appdata

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func stands() error { return nil }

var errRuns = errors.New("it runs")

func (c computer) arrivals() []string { return []string{ArrivedDir(c.appsRoot())} }

func (c computer) handOver(key string) Parcel {
	c.Helper()
	parcel, err := c.store().HandOver(c.Context(), key, false, stands)
	c.must(err)
	return parcel
}

// receive names where the parcel arrives on this computer.
func (c computer) receive(parcel Parcel, name string) Parcel {
	parcel.Folder = filepath.Join(ArrivedDir(c.appsRoot()), name)
	return parcel
}

// carry does what Vrooli Bridge does: it puts the folder on this computer.
func (c computer) carry(parcel Parcel, name string) Parcel {
	c.Helper()
	arrived := c.receive(parcel, name)
	c.must(os.MkdirAll(filepath.Dir(arrived.Folder), 0o700))
	c.must(copyTree(c.Context(), realDisk{}, parcel.Folder, arrived.Folder))
	return arrived
}

func (c computer) takeIn(parcel Parcel, key string) error {
	return c.store().TakeIn(c.Context(), parcel, key, c.arrivals(), stands)
}

func (c computer) settings() string {
	return filepath.Join(c.home, ".vrooli", "config", "vrooli", app, "look.json")
}

func TestWhatAnAppKeepsArrivesWhole(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("notes/one.txt"), "first")
	here.write(here.settings(), "dark")
	parcel := here.handOver("move-1")
	if again := here.handOver("move-1"); again != parcel {
		t.Fatalf("the same key gave another parcel: %+v, want %+v", again, parcel)
	}
	arrived := there.carry(parcel, "a")
	there.must(there.takeIn(arrived, "move-1"))
	there.gone(arrived.Folder)
	// The answer was lost on the way, so it is asked again.
	there.must(there.takeIn(arrived, "move-1"))
	there.want(there.data("notes/one.txt"), "first")
	there.want(there.settings(), "dark")
	here.want(here.data("notes/one.txt"), "first")
	for _, c := range []computer{here, there} {
		c.must(c.start())
		c.gone(c.store().path(TryFile))
	}
	if copies, err := there.store().Copies(); err != nil || len(copies) != 0 {
		t.Errorf("a copy of nothing was kept: %+v, %v", copies, err)
	}
}

func TestTheParcelGoesWhenTheMoveIsOver(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("a.txt"), "one")
	parcel := c.handOver("move-1")
	if other, err := c.store().HandOver(t.Context(), "somebody else", true, stands); err != nil || other.Digest != parcel.Digest || !isFolder(parcel.Folder) {
		t.Fatalf("another move deleted it: %+v, %v", other, err)
	}
	now, err := c.store().HandOver(t.Context(), "move-1", true, stands)
	if err != nil || now.Digest != parcel.Digest || now.Folder != "" {
		t.Fatalf("now = %+v, %v", now, err)
	}
	c.gone(parcel.Folder)
	c.want(c.data("a.txt"), "one")
}

func TestThingsSavedSinceAreSeen(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("a.txt"), "one")
	parcel := c.handOver("move-1")
	c.write(c.data("a.txt"), "two")
	now := c.handOver("move-1")
	if now.Folder != "" || now.Digest == parcel.Digest {
		t.Fatalf("now = %+v, the parcel was %+v", now, parcel)
	}
}

func TestAnAppGoesThereAndBack(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	there.must(there.takeIn(there.carry(here.handOver("out"), "a"), "out"))
	there.write(there.data("a.txt"), "two")
	// The old copy here is the one that left, so what comes back may replace it.
	here.must(here.takeIn(here.carry(there.handOver("back"), "b"), "back"))
	here.want(here.data("a.txt"), "two")
	if copies, err := here.store().Copies(); err != nil || len(copies) != 1 {
		t.Errorf("what was there before is not kept: %+v, %v", copies, err)
	}
}

func TestThingsMadeThereAreNeverReplaced(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	there.write(there.data("own.txt"), "mine")
	if err := there.takeIn(there.carry(here.handOver("out"), "a"), "out"); !errors.Is(err, refuseOwnThings) {
		t.Fatalf("TakeIn = %v", err)
	}
	there.want(there.data("own.txt"), "mine")
	there.gone(there.data("a.txt"))
	there.must(there.start())
}

func TestTheOldKeyDoesNotReplaceWhatWasMadeSince(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	parcel := here.handOver("out")
	there.must(there.takeIn(there.carry(parcel, "a"), "out"))
	there.write(there.data("a.txt"), "two")
	if err := there.takeIn(there.carry(parcel, "b"), "out"); !errors.Is(err, refuseOwnThings) {
		t.Fatalf("TakeIn = %v", err)
	}
	there.want(there.data("a.txt"), "two")
	there.must(there.start())
}

func TestOnlyWhatAnotherComputerSentIsTakenIn(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	parcel := here.handOver("out")
	arrived := there.carry(parcel, "whole")
	link := there.receive(parcel, "link")
	there.must(os.Symlink(parcel.Folder, link.Folder))
	leads := there.carry(parcel, "leads-out")
	there.must(os.Symlink("/etc", filepath.Join(leads.Folder, "data", "system")))
	short := there.carry(parcel, "short")
	there.must(os.Remove(filepath.Join(short.Folder, "data", "a.txt")))
	place := parcel
	place.Folder = ArrivedDir(there.appsRoot())
	around := arrived
	around.Folder = filepath.Join(ArrivedDir(there.appsRoot()), "..", "..", app)
	there.must(os.MkdirAll(around.Folder, 0o700))
	for name, one := range map[string]struct {
		parcel Parcel
		want   error
	}{
		"any other folder":       {parcel, refuseOutside},
		"a link to one":          {link, refuseOutside},
		"the place itself":       {place, refuseOutside},
		"a way around":           {around, refuseOutside},
		"no full path":           {Parcel{Folder: "whole", Digest: parcel.Digest}, refuseOutside},
		"a link that leads out":  {leads, refuseLinks},
		"not whole":              {short, refuseNotWhole},
		"another digest":         {Parcel{Folder: arrived.Folder, Digest: "other"}, refuseNotWhole},
		"one that never arrived": {there.receive(parcel, "never"), refuseNotHere},
	} {
		if err := there.takeIn(one.parcel, "out"); !errors.Is(err, one.want) {
			t.Errorf("%s: TakeIn = %v, want %v", name, err, one.want)
		}
		there.gone(there.data("a.txt"))
	}
	there.must(there.takeIn(arrived, "out"))
}

// What a link leads to would not travel. Better to say so than to arrive
// without it.
func TestThingsBehindALinkAreNotLeftBehindSilently(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("a.txt"), "one")
	c.must(os.Symlink(t.TempDir(), c.data("photos")))
	if _, err := c.store().HandOver(t.Context(), "out", false, stands); !errors.Is(err, refuseLinks) {
		t.Errorf("HandOver = %v", err)
	}
	c.must(c.start())
}

func TestAFolderThatWasMovedToAnotherDiskTravels(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	here.elsewhere(t.TempDir())
	there.must(there.takeIn(there.carry(here.handOver("out"), "a"), "out"))
	there.want(there.data("a.txt"), "one")
}

func TestARunningAppIsLeftAlone(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	arrived := there.carry(here.handOver("out"), "a")
	// It runs from the start, or it slipped in at any later look.
	for after := range 3 {
		looks := 0
		look := func() error {
			if looks++; looks > after {
				return errRuns
			}
			return nil
		}
		if _, err := here.store().HandOver(t.Context(), "again"+strconv.Itoa(after), false, look); after < 2 && !errors.Is(err, errRuns) {
			t.Errorf("after %d looks: HandOver = %v", after, err)
		}
		looks = 0
		if err := there.store().TakeIn(t.Context(), arrived, "out", there.arrivals(), look); !errors.Is(err, errRuns) {
			t.Errorf("after %d looks: TakeIn = %v", after, err)
		}
		there.gone(there.data("a.txt"))
		there.gone(there.store().path(TryFile))
		here.gone(here.store().path(TryFile))
	}
}

func TestNoStartBeginsWhileACopyIsMadeOrPutInPlace(t *testing.T) {
	here, there := newComputer(t), newComputer(t)
	here.write(here.data("a.txt"), "one")
	looks := 0
	refuses := func(c computer) func() error {
		looks = 0
		return func() error {
			// The first look is before the change is on record, the others after.
			if looks++; looks > 1 {
				if err := c.start(); !errors.Is(err, ErrBusy) {
					t.Errorf("look %d: a start in the middle = %v, want ErrBusy", looks, err)
				}
			}
			return nil
		}
	}
	parcel, err := here.store().HandOver(t.Context(), "out", false, refuses(here))
	here.must(err)
	if looks != 3 {
		t.Errorf("HandOver looked %d times", looks)
	}
	there.must(there.store().TakeIn(t.Context(), there.carry(parcel, "a"), "out", there.arrivals(), refuses(there)))
	if looks != 3 {
		t.Errorf("TakeIn looked %d times", looks)
	}
	here.must(here.start())
	there.must(there.start())
}

func TestAnUpdateThatWasCutOffIsNotOurs(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("a.txt"), "one")
	c.must(c.store().WriteTry(Try{Release: "2", WasRunning: true, Settled: true}))
	if _, err := c.store().HandOver(t.Context(), "out", false, stands); !errors.Is(err, ErrBusy) {
		t.Fatalf("HandOver = %v", err)
	}
	if try, found, err := c.store().ReadTry(); err != nil || !found || try.Release != "2" {
		t.Fatalf("the record of the update is gone: %+v, %v, %v", try, found, err)
	}
}

// killer ends the whole program at the nth moment: a look at the context, which
// every loop over files takes, or a rename.
type killer struct {
	context.Context
	looks, last int
}

func (k *killer) Err() error {
	if k.looks++; k.looks > k.last {
		os.Exit(exitKilled)
	}
	return nil
}

// killing looks before and after every rename.
type killing struct {
	realDisk
	*killer
}

func (k killing) Rename(from, to string) error {
	_ = k.Err()
	defer func() { _ = k.Err() }()
	return realDisk{}.Rename(from, to)
}

const (
	exitKilled = 9
	childHome  = "APPDATA_TEST_HOME"
	looksFile  = "looks"
)

// TestTakeInUntilKilled is the program that the next test kills.
func TestTakeInUntilKilled(t *testing.T) {
	home := os.Getenv(childHome)
	if home == "" {
		t.Skip("only the next test starts this")
	}
	last, err := strconv.Atoi(os.Getenv("APPDATA_TEST_LOOKS"))
	c := computer{T: t, home: home, root: repocontract.SourceRootInCache(home, "new")}
	c.must(err)
	parcel := c.receive(Parcel{Digest: os.Getenv("APPDATA_TEST_DIGEST")}, "a")
	ctx := &killer{Context: t.Context(), last: last}
	store := c.store()
	store.disk = killing{killer: ctx}
	c.must(store.TakeIn(ctx, parcel, "back", c.arrivals(), stands))
	c.write(filepath.Join(home, looksFile), strconv.Itoa(ctx.looks))
}

func TestAKillAtAnyMomentLosesNothing(t *testing.T) {
	names := []string{"a.txt", "b/c.txt"}
	there := newComputer(t)
	for _, name := range names {
		there.write(there.data(name), "from there")
	}
	coming := there.handOver("back")
	for title, had := range map[string]bool{"it had old things": true, "it had nothing": false} {
		// takeIn puts the parcel in place in a program of its own. It answers
		// whether that program was killed.
		takeIn := func(t *testing.T, looks int) (computer, bool) {
			c := newComputer(t)
			if had {
				for _, name := range names {
					c.write(c.data(name), "from here")
				}
				c.handOver("out")
			}
			c.carry(coming, "a")
			child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTakeInUntilKilled$")
			child.Env = append(os.Environ(), childHome+"="+c.home, "APPDATA_TEST_LOOKS="+strconv.Itoa(looks), "APPDATA_TEST_DIGEST="+coming.Digest)
			said, err := child.CombinedOutput()
			if code := child.ProcessState.ExitCode(); code != exitKilled && err != nil {
				t.Fatalf("%v\n%s", err, said)
			}
			return c, err != nil
		}
		t.Run(title, func(t *testing.T) {
			whole, cut := takeIn(t, 1<<30)
			if cut {
				t.Fatal("nobody killed it")
			}
			count, err := os.ReadFile(filepath.Join(whole.home, looksFile))
			whole.must(err)
			moments, err := strconv.Atoi(string(count))
			whole.must(err)
			if moments < 10 {
				t.Fatalf("only %d moments: the copy no longer looks at its context", moments)
			}
			for looks := range moments {
				t.Run(strconv.Itoa(looks), func(t *testing.T) {
					t.Parallel()
					// One of the last moments may come after the end: how many there are
					// depends on which folder is looked at first.
					c, _ := takeIn(t, looks)
					// Whoever starts the app now has all of what was there or all of
					// what came. Then the old things are in a copy that only a person
					// deletes.
					c.must(c.start())
					arrived := exists(c.data(names[0]))
					if had {
						mine := c.mine()
						if arrived = len(mine) == 1; arrived {
							for _, name := range names {
								c.want(c.inCopy(mine[0], name), "from here")
							}
						}
					}
					for _, name := range names {
						switch {
						case arrived:
							c.want(c.data(name), "from there")
						case had:
							c.want(c.data(name), "from here")
						default:
							c.gone(c.data(name))
						}
					}
					c.must(c.takeIn(c.receive(coming, "a"), "back"))
					for _, name := range names {
						c.want(c.data(name), "from there")
					}
					c.must(c.start())
					c.gone(c.store().path(TryFile))
				})
			}
		})
	}
}
