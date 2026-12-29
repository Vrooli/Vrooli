package heldcopy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/testutil/realkopia"
	"data-backup-manager/internal/workgate"
	"github.com/vrooli/api-core/folders"
)

type places struct {
	entry     destinations.Destination
	connected bool
	attachErr error
}

func (p *places) GetDestination(_ context.Context, id string) (destinations.Destination, error) {
	if !p.connected || id != p.entry.ID {
		return destinations.Destination{}, destinations.ErrDestinationNotFound{ID: id}
	}
	return p.entry, nil
}
func (p *places) ImportExistingDestination(_ context.Context, in destinations.ImportExistingInput) (destinations.Destination, error) {
	d := p.entry
	if d.Location != in.Location || d.Name != in.Name || d.ID != in.ID || !d.CreatedAt.Equal(in.CreatedAt) || len(in.ExpectedSnapshotIDs) == 0 || in.ExpectedRepositoryID == "" {
		return destinations.Destination{}, errors.New("wrong backup")
	}
	if p.attachErr != nil {
		return destinations.Destination{}, p.attachErr
	}
	p.connected = true
	return d, nil
}
func (p *places) WithResolvedDestinationForRead(ctx context.Context, id string, use func(destinations.Destination) error) error {
	d, err := p.GetDestination(ctx, id)
	if err != nil {
		return err
	}
	return use(d)
}

type restoreFunc func(snapshot, folder string) error

func (f restoreFunc) SnapshotRestore(_ context.Context, _, snapshot, folder string) error {
	return f(snapshot, folder)
}

func world(t *testing.T, folder string, eng Engine, restore Restorer) (*RecoveryService, *places, Selection) {
	t.Helper()
	w := &destinations.FSBundleWriter{}
	metadata, err := w.ReadExisting(t.Context(), folder)
	if err != nil {
		t.Fatal(err)
	}
	b := metadata.Metadata
	p := &places{entry: destinations.Destination{
		ID: b.DestinationID, Name: b.Name, Location: b.BundleRoot, CreatedAt: b.CreatedAt, BackendKind: destinations.BackendFilesystem, RepositoryLocation: b.RepositoryPath,
	}}
	s := &RecoveryService{Service: Service{Bundle: w, Engine: eng}, Catalog: p, Restorer: restore, Root: filepath.Join(t.TempDir(), "recovered"), Rooms: &folders.Rooms{}, Work: &workgate.Gate{}, Base: t.Context()}
	t.Cleanup(func() { s.workers.Wait() })
	plan, err := s.Plan(t.Context(), folder)
	if err != nil || !plan.NeedsAttachment || len(plan.Owners) == 0 {
		t.Fatalf("preview=%+v err=%v", plan, err)
	}
	if p.connected {
		t.Fatal("preview attached the backup")
	}
	pick := Selection{Folder: folder, Digest: plan.Digest, Key: "press-1"}
	for _, o := range plan.Owners {
		for _, i := range o.Items {
			pick.IDs = append(pick.IDs, i.SnapshotID)
		}
	}
	return s, p, pick
}

func complete(t *testing.T, s *RecoveryService, pick Selection) Recovery {
	t.Helper()
	started, err := s.Start(t.Context(), pick)
	if err != nil {
		t.Fatal(err)
	}
	s.workers.Wait()
	final, err := s.Get("")
	if err != nil || !final.Finished || started.ID != final.ID {
		t.Fatalf("final=%+v err=%v", final, err)
	}
	return final
}

func TestKopiaRecoversAnotherComputersFilesIntoAPrivateFolder(t *testing.T) {
	cmd := realkopia.NewAt(t, destinations.RepositoryPathFor("disk", "usb"))
	root := filepath.Dir(filepath.Dir(cmd.Repository))
	c := t.Context()
	e := &engine.KopiaCLI{Runner: cmd}
	w := &destinations.FSBundleWriter{}
	if err := w.WriteMetadata(c, destinations.BundleMetadata{DestinationID: "dest-1", Name: "usb", Backend: "filesystem", BundleRoot: root, RelativePath: "disk",
		RepositoryPath: cmd.Repository, EncryptionAlgorithm: "AES256", SecretRef: "vrooli/kopia/usb:repository-passphrase", CreatedAt: time.Now().UTC(), Host: "old-computer",
	}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "books"), 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join("books", "winter.txt")
	const original = "blue\x00berries"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	snap, err := e.SnapshotCreate(c, "usb", dir, engine.SnapshotMetadata{OverrideSource: "author@old-computer:/notebooks", Tags: []string{"dbm:true", "dbm.destination_id:dest-1", "dbm.kind:filesystem", "dbm.owner:notes", "dbm.name:books", "dbm.run_id:sample", "dbm.target_id:t1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("changed since the backup"), 0600); err != nil {
		t.Fatal(err)
	}
	before := everything(t, root)
	s, p, pick := world(t, root, e, e)
	if before != everything(t, root) {
		t.Fatal("preview changed the backup")
	}
	if len(pick.IDs) != 1 || pick.IDs[0] != snap.ID {
		t.Fatalf("wrong snapshot selection %v", pick.IDs)
	}
	final := complete(t, s, pick)
	if !p.connected || !final.Attached || len(final.Items) != 1 || final.Items[0].State != Recovered {
		t.Fatalf("%+v", final)
	}
	check := func(folder, want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil || string(data) != want {
			t.Fatalf("wrong file in %q: %v", folder, err)
		}
	}
	check(dir, "changed since the backup")
	check(final.Items[0].Folder, original)
	rebooted := &RecoveryService{Root: s.Root}
	after, err := rebooted.Get(final.ID)
	if err != nil || after.Items[0].State != Recovered || after.Items[0].Folder != final.Items[0].Folder {
		t.Fatalf("receipt did not survive a restart: %+v %v", after, err)
	}
	t.Logf("Kopia snapshot from a second host identity. Verified %d bytes at books/winter.txt, changed source preserved. Service restart preserved the receipt.", final.Items[0].Item.Bytes)
}

func fakeSource() *repository {
	one := state("one", "notes", "a", "2026-01-01T00:00:00Z")
	one.FileCount = 1
	return &repository{held: []engine.Snapshot{one}}
}
func file(dir, stringValue string) error {
	return os.WriteFile(filepath.Join(dir, "a"), []byte(stringValue), 0600)
}

func TestRecoveryDoesNotPublishAPartialOrUnsafeItem(t *testing.T) {
	for name, restore := range map[string]restoreFunc{
		"disconnected": func(_, dir string) error { return errors.Join(file(dir, "before"), errors.New("drive unplugged")) },
		"short":        func(_, dir string) error { return file(dir, "six") },
		"unsafe": func(_, dir string) error {
			if err := file(dir, "seven!!"); err != nil {
				return err
			}
			return os.Symlink("../other", filepath.Join(dir, "b"))
		},
		"wrong bytes of same length": func(_, dir string) error {
			if filepath.Base(dir) == "files" {
				return file(dir, "altered")
			}
			return file(dir, "seven!!")
		},
		"wrong name": func(_, dir string) error {
			if filepath.Base(dir) == "files" {
				return os.WriteFile(filepath.Join(dir, "b"), []byte("seven!!"), 0600)
			}
			return file(dir, "seven!!")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, pick := world(t, backup(t), fakeSource(), restore)
			r := complete(t, s, pick)
			entries, err := os.ReadDir(r.Folder)
			if err != nil || len(entries) != 0 || r.Items[0].State != Failed || r.Items[0].Reason == "" || r.Items[0].Folder != "" {
				t.Fatalf("%+v entries=%v err=%v", r, entries, err)
			}
			outside, err := os.ReadDir(filepath.Dir(r.Folder))
			if err != nil || len(outside) != 2 {
				t.Fatalf("staging leaked: %v %v", outside, err)
			}
		})
	}
}

func TestSuccessfulItemsSurviveFailureAndAreNotRepeated(t *testing.T) {
	repo := fakeSource()
	b := repo.held[0]
	b.ID = "two"
	b.Tags = []string{"dbm:true", "dbm.destination_id:dest-1", "dbm.kind:sqlite", "dbm.owner:notes", "dbm.name:b"}
	repo.held = append(repo.held, b)
	calls := 0
	s, _, pick := world(t, backup(t), repo, restoreFunc(func(id, dir string) error {
		calls++
		if id == "two" {
			return errors.New("unsafe detail never shown")
		}
		return file(dir, "seven!!")
	}))
	r := complete(t, s, pick)
	if r.Items[0].State != Recovered || r.Items[1].State != Failed || strings.Contains(r.Items[1].Reason, "unsafe detail") {
		t.Fatalf("%+v", r)
	}
	if again, err := s.Start(t.Context(), pick); err != nil || again.ID != r.ID || calls != 3 {
		t.Fatalf("replay %v %v, calls=%d", again, err, calls)
	}
	pick.IDs = []string{"one"}
	if _, err := s.Start(t.Context(), pick); !errors.Is(err, ErrChanged) {
		t.Fatalf("reused key accepted for different selection: %v", err)
	}
}

func TestRegisteredBackupComparesTimesAtManifestPrecision(t *testing.T) {
	root := backup(t)
	s, p, pick := world(t, root, fakeSource(), restoreFunc(func(_, dir string) error {
		return file(dir, "seven!!")
	}))
	p.connected = true
	p.entry.CreatedAt = p.entry.CreatedAt.Add(17 * time.Millisecond)
	plan, err := s.Plan(t.Context(), root)
	if err != nil || plan.NeedsAttachment {
		t.Fatalf("existing backup was not recognised: %v", err)
	}
	pick.Digest = plan.Digest
	if r := complete(t, s, pick); r.Attached || r.Items[0].State != Recovered {
		t.Fatalf("expected recovery without another attachment: %+v", r)
	}
	p.entry.CreatedAt = p.entry.CreatedAt.Add(time.Second)
	if _, err := s.Plan(t.Context(), root); !errors.Is(err, ErrConflict) {
		t.Fatalf("a different creation time should be refused: %v", err)
	}
}

func TestRecoveryChecksTheExactPreviewBeforeAttaching(t *testing.T) {
	eng := fakeSource()
	s, p, pick := world(t, backup(t), eng, nil)
	eng.held[0].ID = "newer"
	if _, err := s.Start(t.Context(), pick); !errors.Is(err, ErrChanged) || p.connected {
		t.Fatalf("stale preview: %v", err)
	}
	eng.held[0].ID = "one"
	pick.IDs = []string{"not-on-this-drive"}
	if _, err := s.Start(t.Context(), pick); !errors.Is(err, ErrChanged) || p.connected {
		t.Fatalf("wrong snapshot: %v", err)
	}
	pick.IDs = []string{"one"}
	p.attachErr = errors.New("drive changed")
	r := complete(t, s, pick)
	if r.Attached || r.Items[0].State != Failed || r.Items[0].Reason == "" {
		t.Fatalf("%+v", r)
	}
	if _, err := s.Get("../elsewhere"); !errors.Is(err, ErrUnknown) {
		t.Fatal("traversal was accepted")
	}
}

func TestConcurrentAdmissionAndInterruptedReceipt(t *testing.T) {
	busy, release := make(chan struct{}), make(chan struct{})
	s, _, pick := world(t, backup(t), fakeSource(), restoreFunc(func(_, dir string) error {
		if filepath.Base(dir) == "original" {
			close(busy)
			<-release
		}
		return file(dir, "seven!!")
	}))
	defer close(release)
	r, err := s.Start(t.Context(), pick)
	if err != nil {
		t.Fatal(err)
	}
	<-busy
	if again, err := s.Start(t.Context(), pick); err != nil || again.ID != r.ID || again.Items[0].State != Restoring {
		t.Fatalf("repeated request: %+v %v", again, err)
	}
	pick.Key = "another"
	if _, err := s.Start(t.Context(), pick); !errors.Is(err, ErrBusy) {
		t.Fatalf("overlap: %v", err)
	}
	rebooted := &RecoveryService{Root: s.Root}
	after, err := rebooted.Get("")
	if err != nil || !after.Finished || after.Items[0].State != Failed || !strings.Contains(after.Items[0].Reason, "interrupted") {
		t.Fatalf("interrupted: %+v %v", after, err)
	}
}
