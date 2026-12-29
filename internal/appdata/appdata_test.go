package appdata

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/releaseinstall"
)

const app = "alpha"

// computer is one home with a Vrooli release in it.
type computer struct {
	*testing.T
	home, root string
}

func newComputer(t *testing.T) computer {
	t.Helper()
	home := t.TempDir()
	c := computer{T: t, home: home, root: repocontract.SourceRootInCache(home, "new")}
	repocontracttest.WriteRepoContract(t, c.root, "scenarios")
	return c
}

func (c computer) appsRoot() string { return filepath.Join(c.home, ".vrooli", "apps") }
func (c computer) store() Store     { return Open(c.home, c.appsRoot(), app) }
func (c computer) data(name string) string {
	return filepath.Join(c.home, ".vrooli", "data", "vrooli", app, name)
}
func (c computer) path() string { return filepath.Join(c.root, "scenarios", app) }

func (c computer) write(path, content string) {
	c.Helper()
	c.must(os.MkdirAll(filepath.Dir(path), 0o755))
	c.must(os.WriteFile(path, []byte(content), 0o600))
}

func (c computer) must(err error) {
	c.Helper()
	if err != nil {
		c.Fatal(err)
	}
}

func (c computer) want(path, content string) {
	c.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != content {
		c.Errorf("%s = %q, want %q (%v)", path, got, content, err)
	}
}

func (c computer) gone(path string) {
	c.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		c.Errorf("%s is still there", path)
	}
}

// updated makes this a home whose release before kept data in its own folder.
func (c computer) updated() string {
	c.Helper()
	before := repocontract.SourceRootInCache(c.home, "old")
	receipt, err := json.Marshal(releaseinstall.Receipt{SchemaVersion: releaseinstall.ReceiptSchemaVersion, Version: "2.0.0", SourceRoot: c.root, DataOutside: true, DataLeftIn: before})
	c.must(err)
	c.write(releaseinstall.ReceiptPath(c.home), string(receipt))
	return filepath.Join(before, "scenarios", app, "data")
}

func (c computer) start() error {
	c.Helper()
	return BeforeStart(c.Context(), c.root, c.home, app, c.path())
}

func TestDataLeavesAnEarlierReleaseFolderOnce(t *testing.T) {
	c := newComputer(t)
	before := c.updated()
	c.write(filepath.Join(before, "app.db"), "years of work")
	c.write(filepath.Join(before, "files", "one"), "1")
	// What is there already is older: the app wrote to the release folder.
	c.write(c.data("app.db"), "an older one")
	c.write(c.data("app.db-wal"), "its journal")
	c.write(c.data("other.db-wal"), "not its journal")
	c.must(c.start())
	c.want(c.data("app.db"), "years of work")
	c.want(c.data("files/one"), "1")
	c.gone(c.data("app.db-wal"))
	c.want(c.data("app.db"+asideSuffix), "an older one")
	c.want(c.data("app.db-wal"+asideSuffix), "its journal")
	c.want(c.data("other.db-wal"), "not its journal")
	c.want(filepath.Join(before, "app.db"), "years of work")

	c.write(c.data("app.db"), "and one more day")
	c.must(c.start())
	c.want(c.data("app.db"), "and one more day")
}

func TestDataIsCarriedAgainAfterAStopHalfway(t *testing.T) {
	c := newComputer(t)
	before := c.updated()
	c.write(filepath.Join(before, "a"), "a")
	c.write(filepath.Join(before, "b"), "b")
	c.write(c.data("a"), "a")
	c.write(c.data(IncomingPrefix+"carried/b"), "half")
	c.must(c.start())
	c.want(c.data("a"), "a")
	c.want(c.data("b"), "b")
	c.gone(c.data("a" + asideSuffix))
	c.gone(c.data(IncomingPrefix + "carried"))
}

// A disk that gives no answer is not a no: what was carried once and used since
// would be replaced by the old files.
func TestDataIsNotCarriedAgainWhenTheRecordCannotBeSeen(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no folder can be closed to this user")
	}
	c := newComputer(t)
	c.write(filepath.Join(c.updated(), "app.db"), "years of work")
	c.must(c.start())
	c.write(c.data("app.db"), "and one more day")
	records := filepath.Join(c.appsRoot(), CarriedDir)
	c.must(os.Chmod(records, 0))
	t.Cleanup(func() { _ = os.Chmod(records, 0o700) })
	if err := c.start(); err == nil {
		t.Error("the app starts, and nobody knows with what")
	}
	c.want(c.data("app.db"), "and one more day")
	c.must(os.Chmod(records, 0o700))
	c.must(c.start())
	c.want(c.data("app.db"), "and one more day")
}

// A name can be too long to get an ending.
func TestAFileThatCannotBeMovedAsideStopsTheStart(t *testing.T) {
	c := newComputer(t)
	before, long := c.updated(), strings.Repeat("n", 253)
	c.write(filepath.Join(before, long), "new")
	c.write(c.data(long), "older")
	ended := make(chan error, 1)
	go func() { ended <- BeforeStart(t.Context(), c.root, c.home, app, c.path()) }()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("the app starts without what was made with it")
		}
	case <-time.After(time.Minute):
		t.Fatal("the start never ends")
	}
	c.want(c.data(long), "older")
	c.want(filepath.Join(before, long), "new")
}

func TestACheckoutKeepsItsDataWhereItIs(t *testing.T) {
	c := newComputer(t)
	before := c.updated()
	c.write(filepath.Join(before, "app.db"), "of a release")
	checkout := t.TempDir()
	repocontracttest.WriteRepoContract(t, checkout, "scenarios")
	c.must(BeforeStart(t.Context(), checkout, c.home, app, filepath.Join(checkout, "scenarios", app)))
	c.gone(c.data("app.db"))
}

func TestACopyIsWholeAndApartFromTheOriginal(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	c.must(os.Symlink("/nowhere/at/all", c.data("link")))
	kept, err := c.store().Keep(t.Context(), Left{Release: "1.0.0-abc"})
	c.must(err)
	// Databases are written in place.
	file, err := os.OpenFile(c.data("app.db"), os.O_WRONLY, 0)
	c.must(err)
	_, err = file.WriteString("LATER")
	c.must(errors.Join(err, file.Close()))
	c.write(c.data("new"), "new")

	_, err = c.store().PutBack(t.Context(), kept.ID(), Left{Release: "2.0.0-abc", Why: WhyReplaced})
	c.must(err)
	c.want(c.data("app.db"), "first")
	c.gone(c.data("new"))
	if link, err := os.Readlink(c.data("link")); err != nil || link != "/nowhere/at/all" {
		t.Errorf("link = %q, %v", link, err)
	}
	if _, err := c.store().PutBack(t.Context(), "data-1", Left{Why: WhyReplaced}); err == nil {
		t.Error("a copy that is not there was put back")
	}
	c.want(c.data("app.db"), "first")
}

// On a computer that is short of memory the wait can be over before the lock was
// tried at all. That is not somebody else changing the app.
func TestASlowComputerIsNotABusyApp(t *testing.T) {
	c := newComputer(t)
	slow := c.store()
	slow.lockWait = time.Nanosecond
	unlock, err := slow.Lock(t.Context())
	if err != nil {
		t.Fatalf("nobody has the lock: %v", err)
	}
	if _, err := slow.Lock(t.Context()); !errors.Is(err, ErrBusy) {
		t.Errorf("somebody has the lock: %v", err)
	}
	unlock()
	gaveUp, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := slow.Lock(gaveUp); !errors.Is(err, context.Canceled) {
		t.Errorf("whoever asked gave up: %v", err)
	}
}

func TestAnUnfinishedTryIsSettledBeforeTheNextStart(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	kept, err := c.store().Keep(t.Context(), Left{})
	c.must(err)
	c.write(c.data("app.db"), "changed by the one that was tried")
	c.must(c.store().WriteTry(Try{Release: "2.0.0-abc", Started: true, Before: kept.ID()}))

	unlock, err := c.store().Lock(t.Context())
	c.must(err)
	if err := c.start(); !errors.Is(err, ErrBusy) {
		t.Errorf("started while it was being changed: %v", err)
	}
	unlock()
	c.must(c.start())
	c.want(c.data("app.db"), "first")
	// Nobody knows whether somebody worked with the one that was tried.
	if mine := c.mine(); len(mine) != 1 || mine[0].Release != "2.0.0-abc" || mine[0].Why != WhyCutOff {
		t.Errorf("kept %+v", mine)
	} else {
		c.want(c.inCopy(mine[0], "app.db"), "changed by the one that was tried")
	}
	// What a person makes from here on is theirs.
	c.write(c.data("app.db"), "second")
	c.must(c.start())
	c.want(c.data("app.db"), "second")
}

// Only what a release left that took no request goes without asking.
func TestWhatWasMadeWithAReleaseThatFailedIsKept(t *testing.T) {
	for why, stays := range map[Why]bool{WhySilent: false, WhyTried: true, WhyCutOff: true} {
		t.Run(string(why), func(t *testing.T) {
			c := newComputer(t)
			c.write(c.data("app.db"), "first")
			before, err := c.store().Keep(t.Context(), Left{})
			c.must(err)
			c.write(c.data("app.db"), "typed into the new one")
			c.must(c.store().WriteTry(Try{Release: "2.0.0-abc", Started: true, Before: before.ID()}))
			c.must(c.store().Settle(t.Context(), why))
			c.must(c.store().EndTry())
			c.tidy()
			c.want(c.data("app.db"), "first")
			mine := c.mine()
			if !stays {
				if len(mine) != 0 {
					t.Errorf("kept %+v", mine)
				}
				return
			}
			if len(mine) != 1 || mine[0].Why != why || mine[0].Release != "2.0.0-abc" {
				t.Fatalf("kept %+v", mine)
			}
			c.want(filepath.Join(c.store().Folder(mine[0]), "data", "app.db"), "typed into the new one")
		})
	}
}

// Every app starts through here, so a damaged contract must not keep them all
// off, and must not leave an app with data from a release that was taken back.
func TestAnUnreadableContractStopsNoStartAndHidesNoCutOffChange(t *testing.T) {
	c := newComputer(t)
	c.write(filepath.Join(c.root, ".vrooli", "repo-contract.json"), `{"$schema":"another"}`)
	c.must(c.start())
	c.write(c.data("app.db"), "first")
	c.must(c.start())
	kept, err := c.store().Keep(t.Context(), Left{})
	c.must(err)
	c.write(c.data("app.db"), "changed by the one that was tried")
	c.must(c.store().WriteTry(Try{Release: "2.0.0-abc", Started: true, Before: kept.ID()}))
	c.must(c.start())
	c.want(c.data("app.db"), "first")
}

// Work goes on in the meantime, for instance with the app's own command.
func TestAReleaseThatWasNeverStartedTakesNothingBack(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	kept, err := c.store().Keep(t.Context(), Left{})
	c.must(err)
	c.must(c.store().WriteTry(Try{Release: "2.0.0-abc", Before: kept.ID()}))
	c.write(c.data("app.db"), "made since")
	c.must(c.start())
	c.want(c.data("app.db"), "made since")
}

func TestAnAcceptedReleaseKeepsItsData(t *testing.T) {
	c := newComputer(t)
	c.write(c.data("app.db"), "first")
	kept, err := c.store().Keep(t.Context(), Left{})
	c.must(err)
	c.write(c.data("app.db"), "second")
	c.must(c.store().WriteTry(Try{Release: "2.0.0-abc", Started: true, Before: kept.ID()}))
	pointer, err := json.Marshal(repocontract.NewAppPointer(app, "2.0.0-abc", ""))
	c.must(err)
	c.write(filepath.Join(c.appsRoot(), app, repocontract.AppPointerFile), string(pointer))
	c.must(c.start())
	c.want(c.data("app.db"), "second")
}

func TestDamagedRecordsStopAStart(t *testing.T) {
	c := newComputer(t)
	c.write(filepath.Join(c.appsRoot(), app, TryFile), "{")
	if err := c.start(); err == nil || !strings.Contains(err.Error(), "read what was being tried") {
		t.Errorf("err = %v", err)
	}
}
