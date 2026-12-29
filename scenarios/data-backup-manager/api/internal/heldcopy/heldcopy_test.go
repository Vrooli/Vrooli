package heldcopy

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
)

type repository struct {
	held  []engine.Snapshot
	err   error
	asked string
}

func (r *repository) RepoInventoryAt(_ context.Context, repo, path string) ([]engine.Snapshot, error) {
	r.asked = repo + " " + path
	return r.held, r.err
}

// backup writes a folder as the program itself does, with a made-up repository.
func backup(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "drive", "backups")
	writer := &destinations.FSBundleWriter{}
	path := destinations.RepositoryPathFor(root, "usb")
	if err := writer.PrepareRepository(t.Context(), root, path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "kopia.repository.f"), []byte(`{"uniqueID":"made-up"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteMetadata(t.Context(), destinations.BundleMetadata{
		DestinationID: "dest-1", Name: "usb", Backend: "filesystem", BundleRoot: root, RelativePath: "backups",
		RepositoryPath: path, RepositoryUniqueID: "made-up", EncryptionAlgorithm: "AES256",
		SecretRef: "vrooli/kopia:usb", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Host: "attic\x1b[2J" + strings.Repeat("x", 200),
	}); err != nil {
		t.Fatal(err)
	}
	return root
}

func everything(t *testing.T, root string) string {
	t.Helper()
	sum := sha256.New()
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, _ := os.ReadFile(path)
		fmt.Fprintln(sum, path, info.Mode(), info.ModTime().UnixNano(), data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sum.Sum(nil))
}

func state(id, owner, name, at string, more ...string) engine.Snapshot {
	return engine.Snapshot{ID: id, StartTime: at, SizeBytes: 7, Tags: append([]string{"dbm:true", "dbm.destination_id:dest-1", "dbm.kind:sqlite", "dbm.owner:" + owner, "dbm.name:" + name}, more...)}
}

func TestLookingChangesNothingAndShowsTheNewestOfEachApp(t *testing.T) {
	root := backup(t)
	repo := &repository{held: []engine.Snapshot{
		state("new", "notes", "db", "2026-02-02T00:00:00Z"),
		state("old", "notes", "db", "2026-01-01T00:00:00Z"),
		state("pics", "notes", "pictures", "2026-01-01T00:00:00Z"),
		state("mail", "mail", "db", "2026-01-01T00:00:00Z"),
		{ID: "kept", StartTime: "2026-01-01T00:00:00Z", Tags: []string{"dbm.kind:kept", "dbm.owner:notes", "dbm.name:old"}},
		// Labels nobody here wrote.
		state("a", "../../etc", "db", "2026-01-01T00:00:00Z"),
		state("b", "notes", "x/../y", "2026-01-01T00:00:00Z"),
		state("c", "notes", strings.Repeat("n", 500), "2026-01-01T00:00:00Z"),
		state("d", "notes", "db2", "yesterday"),
		state("--all", "notes", "db3", "2026-01-01T00:00:00Z"),
		state("ambiguous", "notes", "db", "2026-02-08T00:00:00Z"),
		state("ambiguous", "mail", "db", "2026-02-08T00:00:00Z"),
	}}
	partial := state("partial", "notes", "db", "2026-02-10T00:00:00Z")
	partial.Incomplete = true
	repo.held = append(repo.held, partial)
	s := &Service{Bundle: &destinations.FSBundleWriter{}, Engine: repo}
	before := everything(t, root)
	held, err := s.List(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, owner := range held.Owners {
		for _, item := range owner.Items {
			got = append(got, owner.Name+"/"+item.Name+"="+item.SnapshotID)
		}
	}
	if want := "mail/db=mail notes/db=new notes/pictures=pics"; strings.Join(got, " ") != want || held.Unread != 8 {
		t.Errorf("%v, %d unread", got, held.Unread)
	}
	if repo.asked != "usb "+destinations.RepositoryPathFor(root, "usb") {
		t.Errorf("asked %q", repo.asked)
	}
	if held.Copy.Computer != "attic[2J"+strings.Repeat("x", 72) || held.Copy.Name != "usb" {
		t.Errorf("copy %+v", held.Copy)
	}
	if after := everything(t, root); after != before {
		t.Error("looking changed the backup")
	}
}

func TestOnlyABackupOfThisProgramIsRead(t *testing.T) {
	s := &Service{Bundle: &destinations.FSBundleWriter{}, Engine: &repository{}}
	other := backup(t)
	if err := os.WriteFile(filepath.Join(destinations.RepositoryPathFor(other, "usb"), "kopia.repository.f"), []byte(`{"uniqueID":"another"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// A backup is named by its full path, whatever folder the server stands in.
	t.Chdir(filepath.Dir(backup(t)))
	for _, folder := range []string{t.TempDir(), "backups", other} {
		var no ErrNotACopy
		if _, err := s.Describe(t.Context(), folder); !errors.As(err, &no) {
			t.Errorf("%s: %v", folder, err)
		}
		if _, err := s.List(t.Context(), folder); !errors.As(err, &no) {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

func TestAMissingPasswordIsSaid(t *testing.T) {
	root := backup(t)
	repo := &repository{err: errors.New(`repository passphrase for "usb" is not configured`)}
	s := &Service{Bundle: &destinations.FSBundleWriter{}, Engine: repo}
	if _, err := s.List(t.Context(), root); !errors.Is(err, ErrNoPassword) {
		t.Errorf("%v", err)
	}
	repo.err = errors.New("the drive went away")
	if _, err := s.List(t.Context(), root); err == nil || errors.Is(err, ErrNoPassword) {
		t.Errorf("%v", err)
	}
}
