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
	"github.com/vrooli/vrooli/internal/config"
)

func (c computer) desktop() Store {
	return OpenDesktop(c.home, c.appsRoot(), app, []byte("fixture public anchor"))
}

func TestDesktopOwnershipAndRemovalInventorySurviveRestart(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("Publisher"))
	c.write(c.data("record"), "A")
	empty := c.data("a place/空")
	c.must(os.MkdirAll(empty, 0o700))
	id := "1.0.0-abc"
	try := Try{Release: id, Removing: true, DeleteData: true}
	if err := s.WriteTry(try); err == nil {
		t.Fatal("a desktop reset without a review was recorded")
	}
	review, err := s.ReviewRemoval(t.Context(), true, "")
	c.must(err)
	review.Releases = map[string]string{id: strings.Repeat("a", 64)}
	try.Removal = review
	c.must(s.WriteTry(try))
	c.must(os.Remove(empty))
	if err := c.desktop().Settle(t.Context(), WhyCutOff); !errors.Is(err, ErrRemovalChanged) {
		t.Fatalf("lost empty directory was not reported on recovery: %v", err)
	}
	c.must(os.Mkdir(empty, 0o700))
	c.must(c.desktop().Settle(t.Context(), WhyCutOff))
	c.want(c.data("record"), "A")
	c.must(s.EndTry())
	c.must(s.WriteTry(try))
	c.write(c.data("record"), "B")
	if err := c.desktop().Settle(t.Context(), WhyCutOff); !errors.Is(err, ErrRemovalChanged) {
		t.Fatalf("same-size change was not reported on recovery: %v", err)
	}
	c.want(c.data("record"), "B")
}

func TestDesktopOwnershipSeparatesPublisherAccountAndTerminal(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	owner, found, err := s.Ownership()
	c.must(err)
	if found || owner.Binding == "" || exists(c.appsRoot()) {
		t.Fatal("read-only review created state")
	}
	c.must(s.ClaimDesktop("First"))
	record, found, err := s.Ownership()
	c.must(err)
	if !found || record.Binding != owner.Binding || record.Publisher != "First" {
		t.Fatal(record)
	}
	for _, dir := range []string{c.appsRoot(), s.dir, c.data("")} {
		info, err := os.Lstat(dir)
		c.must(err)
		c.must(config.VerifyPrivatePath(dir, info, config.PrivatePathPolicy{}))
	}
	c.write(c.data("item"), "original")
	c.must(s.ClaimDesktop("First"))
	if !errors.Is(s.ClaimDesktop("Different"), wrongOwner) {
		t.Fatal("different publisher inherited work")
	}
	if unlock, err := c.store().Lock(t.Context()); err == nil {
		unlock()
		t.Fatal("managed installer adopted desktop app")
	}
	other := OpenDesktop(c.home, c.appsRoot(), app, []byte("another public anchor"))
	if _, _, err := other.Ownership(); !errors.Is(err, wrongOwner) {
		t.Fatal(err)
	}
	// A copied receipt is not authority over another profile.
	b := newComputer(t)
	c.must(config.EnsurePrivateDirectory(b.desktop().dir, config.PrivatePathPolicy{}))
	raw, err := os.ReadFile(s.path(DesktopOwnerFile))
	c.must(err)
	c.must(os.WriteFile(b.desktop().path(DesktopOwnerFile), raw, 0o600))
	if _, _, err := b.desktop().Ownership(); !errors.Is(err, wrongOwner) {
		t.Fatal(err)
	}
	c.want(c.data("item"), "original")
}

func TestDesktopOwnershipRefusalsCarryBoundedClasses(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("First"))
	c.write(c.data("item"), "original")
	if err := s.ClaimDesktop("Different"); !errors.Is(err, wrongOwner) {
		t.Fatal(err)
	} else if class, ok := OwnerClassOf(err); !ok || class != OwnerDifferentPublisher {
		t.Fatalf("publisher mismatch class = %q, %v", class, ok)
	}
	other := OpenDesktop(c.home, c.appsRoot(), app, []byte("another public anchor"))
	if _, _, err := other.Ownership(); !errors.Is(err, wrongOwner) {
		t.Fatal(err)
	} else if class, ok := OwnerClassOf(err); !ok || class != OwnerOtherInstallation {
		t.Fatalf("authority mismatch class = %q, %v", class, ok)
	}
	b := newComputer(t)
	plain := OpenDesktop(b.home, b.appsRoot(), app, []byte("fixture public anchor"))
	if err := os.MkdirAll(plain.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.path(DesktopOwnerFile))
	c.must(err)
	c.must(os.WriteFile(plain.path(DesktopOwnerFile), raw, 0o600))
	if _, _, err := plain.Ownership(); !errors.Is(err, wrongOwner) {
		t.Fatal(err)
	} else if class, ok := OwnerClassOf(err); !ok || class != OwnerOtherInstallation {
		t.Fatalf("copied owner class = %q, %v", class, ok)
	}
	unknown := newComputer(t)
	u := OpenDesktop(unknown.home, unknown.appsRoot(), "fresh", []byte("fixture public anchor"))
	if err := os.MkdirAll(filepath.Join(unknown.appsRoot(), "fresh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unknown.appsRoot(), "fresh", "saved"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := u.Ownership(); !errors.Is(err, wrongOwner) || found {
		t.Fatalf("unknown owner = %v %v", found, err)
	} else if class, ok := OwnerClassOf(err); !ok || class != OwnerUnknown {
		t.Fatalf("unknown owner class = %q, %v", class, ok)
	}
	c.want(c.data("item"), "original")
}

func TestDesktopRefusesExistingDataOrAliasAndIgnoresStorageOverrides(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	other := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", other)
	t.Setenv("VROOLI_STORAGE_DATA_ROOT", other)
	dir, err := s.DesktopDataDir()
	c.must(err)
	if dir != c.data("") {
		t.Fatalf("incorrect data root %s", dir)
	}
	c.write(c.data("personal"), "keep")
	if err := s.ClaimDesktop("First"); err == nil {
		t.Fatal("personal files were adopted")
	}
	c.want(c.data("personal"), "keep")
	if runtime.GOOS == "windows" {
		return
	}
	b := newComputer(t)
	c.must(os.Symlink(other, b.appsRoot()))
	if _, _, err := b.desktop().Ownership(); !errors.Is(err, unsafeFolder) {
		t.Fatal(err)
	}
	before, err := os.Stat(other)
	c.must(err)
	if err := b.desktop().ClaimDesktop("First"); err == nil {
		t.Fatal("alias was followed")
	}
	after, err := os.Stat(other)
	c.must(err)
	if before.Mode() != after.Mode() || exists(filepath.Join(other, app)) {
		t.Fatal("unrelated target changed")
	}
}

func TestDesktopAdmissionLockCoversDifferentApps(t *testing.T) {
	c := newComputer(t)
	one := c.desktop()
	two := OpenDesktop(c.home, c.appsRoot(), "beta", []byte("fixture public anchor"))
	release, err := one.AdmitDesktop(t.Context())
	c.must(err)
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if extra, err := two.AdmitDesktop(ctx); err == nil {
		extra()
		t.Fatal("shared free space was admitted twice")
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	release()
	done, err := two.AdmitDesktop(t.Context())
	c.must(err)
	done()
}

func TestDesktopStartNeedsCurrentOrExactActiveTrial(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("First"))
	ptr := repocontract.NewAppPointer(app, "1.0.0-first", "")
	c.must(s.write(repocontract.AppPointerFile, ptr))
	a, b := s.path(ptr.Current), s.path("2.0.0-second")
	c.must(s.MayStartDesktop(a, "First", false))
	if s.MayStartDesktop(b, "First", true) == nil || s.MayStartDesktop(a, "Second", false) == nil {
		t.Fatal("unapproved launch")
	}
	try := Try{Release: filepath.Base(b)}
	c.must(s.WriteTry(try))
	if s.MayStartDesktop(a, "First", false) == nil || s.MayStartDesktop(b, "First", true) == nil {
		t.Fatal("started during preparation")
	}
	try.Started = true
	c.must(s.WriteTry(try))
	c.must(s.MayStartDesktop(b, "First", true))
	if s.MayStartDesktop(b, "First", false) == nil || s.MayStartDesktop(a, "First", true) == nil {
		t.Fatal("wrong launch capability")
	}
	try.Settled = true
	c.must(s.WriteTry(try))
	c.must(s.MayStartDesktop(a, "First", false))
	if s.MayStartDesktop(b, "First", true) == nil {
		t.Fatal("settled trial still startable")
	}
}

func TestRecoveryRefusesUnsupportedOrRedirectedTransaction(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("First"))
	c.write(c.data("saved"), "keep")
	for _, v := range []Try{
		{SchemaVersion: 2, Release: "r", Removing: true, DeleteData: true},
		{SchemaVersion: 1, Release: "../outside", Removing: true, DeleteData: true},
		{SchemaVersion: 1, Release: "r", Before: "../outside"},
		{SchemaVersion: 1, Release: "r", DeleteData: true},
	} {
		c.must(s.write(TryFile, v))
		if err := s.Settle(t.Context(), WhyCutOff); err == nil {
			t.Fatal("accepted invalid record", v)
		}
		c.want(c.data("saved"), "keep")
	}
	raw, err := json.Marshal(Try{SchemaVersion: 1, Release: "r", Removing: true, DeleteData: true})
	c.must(err)
	c.write(s.path(TryFile), string(raw)+strings.Repeat(" ", MaxRecordBytes)+"trailing")
	if err := s.Settle(t.Context(), WhyCutOff); err == nil {
		t.Fatal("accepted oversized record")
	}
	c.must(s.EndTry())
	other := t.TempDir()
	sentinel := filepath.Join(other, "preserved")
	c.write(sentinel, "keep")
	if err := s.Drop("../outside"); err == nil {
		t.Fatal("accepted foreign copy")
	}
	kept := Copy{SchemaVersion: RecordVersion, KeptAt: time.Now().UTC(), Why: WhyCutOff, Elsewhere: map[string]string{"data": other}}
	c.must(s.record(kept))
	if err := s.Drop(kept.ID()); err == nil {
		t.Fatal("accepted redirected copy")
	}
	kept.Elsewhere = nil
	places, err := s.places()
	c.must(err)
	next := Swap{SchemaVersion: RecordVersion, Kept: kept, Places: map[string]Place{}}
	for name, dir := range places {
		next.Places[name] = Place{Live: dir, Waiting: waitingFor(dir)}
	}
	next.Places["data"] = Place{Live: other, Waiting: waitingFor(other)}
	c.must(s.write(SwapFile, next))
	if unlock, err := s.Lock(t.Context()); err == nil {
		unlock()
		t.Fatal("accepted redirected swap")
	}
	c.want(sentinel, "keep")
	c.want(c.data("saved"), "keep")
}

func wantPrivateDesktopDirs(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
			t.Errorf("desktop folder %s is not private: %v", path, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDesktopCopiesAndRestoresKeepEveryFolderPrivate(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("Publisher"))
	c.write(c.data("app.db"), "work")
	kept, err := s.Keep(t.Context(), Left{Release: "1.0.0-abc"})
	c.must(err)
	wantPrivateDesktopDirs(t, s.path(kept.ID()))
	_, err = s.TakeBack(t.Context(), kept.ID(), Left{Release: "2.0.0-def", Why: WhyTried})
	c.must(err)
	wantPrivateDesktopDirs(t, c.data(""))
	c.want(c.data("app.db"), "work")
	if _, _, err := s.Ownership(); err != nil {
		t.Fatalf("desktop ownership failed after restore: %v", err)
	}
}

func TestDesktopRestoreRebuildsNonPrivateCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("changing POSIX modes cannot synthesize a foreign Windows owner")
	}
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("Publisher"))
	c.write(c.data("app.db"), "work")
	kept, err := s.Keep(t.Context(), Left{Release: "1.0.0-abc"})
	c.must(err)
	c.must(os.Chmod(s.in(kept, "data"), 0o755))
	_, err = s.TakeBack(t.Context(), kept.ID(), Left{Release: "2.0.0-def", Why: WhyTried})
	c.must(err)
	wantPrivateDesktopDirs(t, c.data(""))
	c.want(c.data("app.db"), "work")
	if _, _, err := s.Ownership(); err != nil {
		t.Fatalf("desktop ownership failed after rebuilding copy: %v", err)
	}
}
