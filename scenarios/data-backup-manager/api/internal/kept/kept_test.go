package kept_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/scheduletest"

	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/kept"
	"data-backup-manager/internal/testutil/realkopia"
)

// places is one filesystem destination that can be unplugged.
type places struct {
	mu   sync.Mutex
	dir  string
	gone bool
	full bool
}

func (p *places) ListDestinations(context.Context, int) ([]destinations.Destination, error) {
	return []destinations.Destination{{ID: "d1", Name: "shelf", BackendKind: destinations.BackendFilesystem, RepositoryLocation: p.dir}}, nil
}

func (p *places) use(use func(destinations.Destination) error) error {
	p.mu.Lock()
	gone := p.gone
	p.mu.Unlock()
	if gone {
		return errors.New("unplugged")
	}
	list, _ := p.ListDestinations(context.Background(), 1)
	return use(list[0])
}

func (p *places) unplug(gone bool) { p.mu.Lock(); p.gone = gone; p.mu.Unlock() }

func (p *places) WithResolvedDestinationForWrite(_ context.Context, _ string, use func(destinations.Destination) error) error {
	return p.use(use)
}

func (p *places) WithResolvedDestinationForRead(_ context.Context, _ string, use func(destinations.Destination) error) error {
	return p.use(use)
}

func (p *places) WouldBlock(context.Context, string, int64) (bool, string, error) {
	return p.full, "", nil
}

type world struct {
	t      *testing.T
	db     *sql.DB
	state  string
	engine kept.Engine
	places *places
	clock  *scheduletest.FakeClock
	rooms  *folders.Rooms
	svc    *kept.Service
}

func newWorld(t *testing.T) *world {
	t.Helper()
	k := realkopia.New(t)
	w := &world{t: t, db: databasetest.NewSQLite(t), state: t.TempDir(), engine: &engine.KopiaCLI{Runner: k},
		places: &places{dir: k.Repository}, clock: scheduletest.New(time.Now()), rooms: &folders.Rooms{}}
	if err := apidb.EnsureSchemas(t.Context(), w.db, apidb.SchemaProviderFunc(kept.Schema)); err != nil {
		t.Fatal(err)
	}
	w.start()
	return w
}

func (w *world) start() {
	w.t.Helper()
	w.svc = kept.NewService(kept.Deps{DB: w.db, Destinations: w.places, Engine: w.engine, Clock: w.clock, Logger: log.New(io.Discard, "", 0),
		IndexDir: filepath.Join(w.state, "kept"), Scratch: filepath.Join(w.state, "scratch"), Rooms: w.rooms})
	if err := w.svc.Resume(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	svc := w.svc
	w.t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
}

func (w *world) stop() {
	w.t.Helper()
	if err := w.svc.Shutdown(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) keep(key, folder string) kept.Copy {
	w.t.Helper()
	c, err := w.svc.Keep(w.t.Context(), key, folder, "", 0)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.until(c.ID, kept.Kept, kept.Failed)
}

func (w *world) until(id string, states ...kept.State) kept.Copy {
	w.t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		c, err := w.svc.Get(w.t.Context(), id)
		if err != nil {
			w.t.Fatal(err)
		}
		for _, state := range states {
			if c.State == state {
				return c
			}
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("still %s (%s %s), want %v", c.State, c.Reason, c.Detail, states)
		}
	}
}

func (w *world) restore(key, id, to string) kept.Restore {
	w.t.Helper()
	r, err := w.svc.Restore(w.t.Context(), key, id, to)
	if err != nil {
		w.t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); r.State == kept.Working; time.Sleep(20 * time.Millisecond) {
		if r, err = w.svc.GetRestore(w.t.Context(), r.ID); err != nil || time.Now().After(deadline) {
			w.t.Fatalf("%+v, %v", r, err)
		}
	}
	return r
}

func (w *world) snapshots() int {
	w.t.Helper()
	list, err := w.engine.SnapshotListByTags(w.t.Context(), "shelf", []string{"dbm.kind:kept"})
	if err != nil {
		w.t.Fatal(err)
	}
	return len(list)
}

// workFolder has what backup tools like to leave out: an ignore file, and a
// folder that calls itself a cache.
func workFolder(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "work")
	random := rand.New(rand.NewSource(1))
	write := func(name string, size int, mode os.FileMode) {
		name = filepath.Join(folder, name)
		data := make([]byte, size)
		random.Read(data)
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, data, mode), os.Chmod(name, mode)); err != nil {
			t.Fatal(err)
		}
	}
	for n := range 40 {
		write(fmt.Sprintf("runs/%d/result.bin", n), 1000+n, 0o640)
	}
	write("big.bin", 5<<20, 0o755)
	write("results.secret", 10, 0o600)
	write("target/debug/app", 100, 0o755)
	cache := "Signature: 8a477f597d28d172789f06886806bc55\n"
	if err := errors.Join(os.WriteFile(filepath.Join(folder, ".kopiaignore"), []byte("*.secret\n"), 0o644),
		os.WriteFile(filepath.Join(folder, "target", "CACHEDIR.TAG"), []byte(cache), 0o644),
		os.Mkdir(filepath.Join(folder, "empty"), 0o700),
		os.Symlink("big.bin", filepath.Join(folder, "latest")),
		os.Symlink("/etc/hosts", filepath.Join(folder, "way-out"))); err != nil {
		t.Fatal(err)
	}
	return folder
}

func digest(t *testing.T, folder string) string {
	t.Helper()
	d, _, err := folders.Scan(t.Context(), folder, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d.Digest()
}

func TestAFolderIsKeptForThirtyDaysAndComesBackWhole(t *testing.T) {
	w := newWorld(t)
	folder := workFolder(t)
	want := digest(t, folder)
	c := w.keep("rental-1", folder)
	if c.State != kept.Kept || c.Description.Digest() != want || c.LeftOut != 1 {
		t.Fatalf("%+v", c)
	}
	if !c.KeepUntil.Equal(c.VerifiedAt.AddDate(0, 0, 30)) {
		t.Fatalf("kept until %v, checked %v", c.KeepUntil, c.VerifiedAt)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if again := w.keep("rental-1", folder); again.ID != c.ID || w.snapshots() != 1 {
		t.Fatalf("the same request made another copy: %+v", again)
	}
	to := filepath.Join(t.TempDir(), "new", "back")
	if r := w.restore("r1", c.ID, to); r.State != kept.Restored {
		t.Fatalf("%+v", r)
	}
	if got := digest(t, to); got != want {
		t.Fatal("what came back is not what was kept")
	}
	if r := w.restore("r1", c.ID, to); r.State != kept.Restored {
		t.Fatalf("asking again: %+v", r)
	}

	w.clock.Advance(29 * 24 * time.Hour)
	if err := w.svc.LetGoExpired(t.Context()); err != nil || w.until(c.ID, kept.Kept).State != kept.Kept {
		t.Fatalf("let go too soon: %v", err)
	}
	other := w.keep("rental-2", to)
	w.clock.Advance(2 * 24 * time.Hour)
	if err := w.svc.LetGoExpired(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w.until(c.ID, kept.Gone); w.snapshots() != 1 {
		t.Fatal("the expired copy is still stored, or the other one went with it")
	}
	if r := w.restore("r2", other.ID, filepath.Join(t.TempDir(), "x")); r.State != kept.Restored {
		t.Fatalf("the copy that still has days: %+v", r)
	}
	var refused kept.ErrNotKept
	if _, err := w.svc.Restore(t.Context(), "r3", c.ID, filepath.Join(t.TempDir(), "y")); !errors.As(err, &refused) {
		t.Fatalf("restoring what is gone: %v", err)
	}
}

func TestNoRoomIsSaidBeforeAnythingIsCopied(t *testing.T) {
	w := newWorld(t)
	folder := workFolder(t)
	free := int64(folders.Spare + 6<<20) // Enough for the copy, not for reading it back.
	w.rooms.Free = func(string) (int64, string, error) { return free, "disk", nil }
	room, err := w.svc.CheckRoom(t.Context(), 5<<20)
	if err != nil || room.Usable || room.Reason != folders.ReasonNoRoom {
		t.Fatalf("%+v, %v", room, err)
	}
	c := w.keep("k", folder)
	if c.State != kept.Failed || c.Reason != folders.ReasonNoRoom || w.snapshots() != 0 {
		t.Fatalf("%+v", c)
	}
	w.rooms.Free = nil
	if again := w.keep("k", folder); again.State != kept.Kept || again.ID != c.ID {
		t.Fatalf("with room, the same request: %+v", again)
	}
	w.places.full = true
	if room, err := w.svc.CheckRoom(t.Context(), 1); err != nil || room.Usable {
		t.Fatalf("over its storage limit: %+v, %v", room, err)
	}
	w.places.unplug(true)
	if room, err := w.svc.CheckRoom(t.Context(), 1); err != nil || room.Reason != kept.ReasonNoDestination {
		t.Fatalf("unplugged: %+v, %v", room, err)
	}
}

// spoiler damages what comes back from the destination.
type spoiler struct {
	kept.Engine
	spoil func(dir string)
}

func (s spoiler) SnapshotRestore(ctx context.Context, repo, id, to string) error {
	err := s.Engine.SnapshotRestore(ctx, repo, id, to)
	s.spoil(to)
	return err
}

func TestACopyThatReadsBackWrongIsNeverKept(t *testing.T) {
	for name, spoil := range map[string]func(source, back string){
		"one file is different": func(_, back string) { _ = os.WriteFile(filepath.Join(back, "big.bin"), []byte("x"), 0o755) },
		"one file is missing":   func(_, back string) { _ = os.Remove(filepath.Join(back, "runs", "3", "result.bin")) },
		"the folder changed while it was copied": func(source, back string) {
			for _, dir := range []string{source, back} {
				_ = os.WriteFile(filepath.Join(dir, "late.txt"), []byte("x"), 0o644)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.stop()
			folder := workFolder(t)
			w.engine = spoiler{w.engine, func(back string) { spoil(folder, back) }}
			w.start()
			c := w.keep("k", folder)
			want := folders.ReasonCorrupt
			if strings.Contains(name, "changed") {
				want = folders.ReasonChanged
			}
			if c.State != kept.Failed || c.Reason != want {
				t.Fatalf("%+v", c)
			}
			for deadline := time.Now().Add(20 * time.Second); w.snapshots() != 0; time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the useless copy stays at the destination")
				}
			}
		})
	}
}

// slow holds a restore until the test lets it go or the server stops.
type slow struct {
	kept.Engine
	entered chan struct{}
	once    *sync.Once
}

func (s slow) SnapshotRestore(ctx context.Context, repo, id, to string) error {
	s.once.Do(func() { close(s.entered) })
	<-ctx.Done()
	return ctx.Err()
}

func TestAStoppedServerFinishesTheCopyWhenItIsBack(t *testing.T) {
	w := newWorld(t)
	folder := workFolder(t)
	real := w.engine
	w.stop()
	w.engine = slow{real, make(chan struct{}), &sync.Once{}}
	w.start()
	c, err := w.svc.Keep(t.Context(), "k", folder, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	<-w.engine.(slow).entered
	w.stop()
	w.engine = real
	w.start()
	if c = w.until(c.ID, kept.Kept, kept.Failed); c.State != kept.Kept || w.snapshots() != 1 {
		t.Fatalf("%+v, %d snapshots", c, w.snapshots())
	}
}

func TestAnUnpluggedDestinationIsClearedWhenItIsBack(t *testing.T) {
	w := newWorld(t)
	c := w.keep("k", workFolder(t))
	w.places.unplug(true)
	if _, err := w.svc.LetGo(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.LetGoExpired(t.Context()); err == nil {
		t.Fatal("nobody hears that a copy could not be deleted")
	}
	if got := w.until(c.ID, kept.Ending); got.State != kept.Ending {
		t.Fatalf("%+v", got)
	}
	w.places.unplug(false)
	if err := w.svc.LetGoExpired(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w.until(c.ID, kept.Gone); w.snapshots() != 0 {
		t.Fatal("it is still there")
	}
}

func TestARestoreNeverTouchesFilesThatAreThere(t *testing.T) {
	w := newWorld(t)
	c := w.keep("k", workFolder(t))
	to := t.TempDir()
	mine := filepath.Join(to, "mine.txt")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := w.restore("r", c.ID, to)
	if data, err := os.ReadFile(mine); r.State != kept.RestoreFailed || r.Reason != folders.ReasonAlreadyThere || err != nil || string(data) != "mine" {
		t.Fatalf("%+v, %v", r, err)
	}
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	if again := w.restore("r", c.ID, to); again.State != kept.Restored || again.ID != r.ID {
		t.Fatalf("once it is empty: %+v", again)
	}
}

// A rental may end with nothing in its folder. Its end must not wait for ever
// on a copy of nothing.
func TestAnEmptyFolderCanBeKept(t *testing.T) {
	w := newWorld(t)
	c := w.keep("rental-1", t.TempDir())
	if c.State != kept.Kept {
		t.Fatalf("%+v", c)
	}
	to := filepath.Join(t.TempDir(), "back")
	if r := w.restore("r1", c.ID, to); r.State != kept.Restored {
		t.Fatalf("%+v", r)
	}
	if left, err := os.ReadDir(to); err != nil || len(left) != 0 {
		t.Fatalf("%v (%v)", left, err)
	}
}
