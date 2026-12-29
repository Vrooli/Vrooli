package appdata

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
)

const asideSuffix = ".older"

// Carried says that an app's data left the release folder it was in.
type Carried struct {
	SchemaVersion int       `json:"schema_version"`
	From          string    `json:"from"`
	At            time.Time `json:"at"`
}

func (s Store) carriedFile() string {
	return filepath.Join(s.appsRoot, CarriedDir, s.app+".json")
}

// leftIn is where an earlier Vrooli release left the data of the app at path,
// or empty when there is nothing to do. Those releases let apps write inside
// the release folder, which the next release does not look into.
func (s Store) leftIn(path string) (string, error) {
	if !repocontract.InReleaseSource(s.home, path) {
		return "", nil
	}
	receipt, found, err := releaseinstall.ReadReceipt(s.home)
	if err != nil || !found || receipt.DataLeftIn == "" {
		return "", err
	}
	if done, err := isThere(s.carriedFile()); err != nil || done {
		return "", err
	}
	return storage.ReleaseFolderDataDir(receipt.DataLeftIn, s.app), nil
}

// CarryOut brings what the app at path left in an earlier release folder to
// where it is kept now, once. The earlier folder keeps it too. The caller holds
// the lock and the app is stopped.
//
// What is in the way under the same name is an older copy, because the app
// wrote to the release folder. It is moved aside, not deleted.
func (s Store) CarryOut(ctx context.Context, path string) error {
	from, err := s.leftIn(path)
	if err != nil || from == "" {
		return err
	}
	if err := s.carry(ctx, from); err != nil {
		return fmt.Errorf("what you made with %s is still in %s and could not be copied: %w", s.app, from, err)
	}
	if err := s.disk.Mkdir(filepath.Dir(s.carriedFile()), 0o755); err != nil {
		return err
	}
	return writeRecord(s.disk, s.carriedFile(), Carried{SchemaVersion: RecordVersion, From: from, At: time.Now().UTC().Truncate(time.Second)})
}

func (s Store) carry(ctx context.Context, from string) (err error) {
	items, err := os.ReadDir(from)
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(items) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	places, err := s.places()
	if err != nil {
		return err
	}
	to := places["data"]
	if err := s.disk.Mkdir(to, 0o700); err != nil {
		return err
	}
	incoming := filepath.Join(to, IncomingPrefix+"carried")
	if err := s.disk.RemoveAll(incoming); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.disk.RemoveAll(incoming)) }()
	if err := copyTree(ctx, s.disk, from, incoming); err != nil {
		return err
	}
	if err := s.disk.SyncTree(incoming); err != nil {
		return err
	}
	coming := map[string]bool{}
	for _, item := range items {
		coming[item.Name()] = true
	}
	for _, item := range items {
		if copied, err := isThere(filepath.Join(incoming, item.Name())); err != nil {
			return err
		} else if !copied {
			continue // A socket or a pipe.
		}
		if err := s.makeRoom(ctx, incoming, to, item.Name(), coming); err != nil {
			return err
		}
		if same, err := isThere(filepath.Join(to, item.Name())); err != nil {
			return err
		} else if same {
			continue
		}
		if err := s.disk.Rename(filepath.Join(incoming, item.Name()), filepath.Join(to, item.Name())); err != nil {
			return err
		}
	}
	return s.disk.SyncDir(to)
}

// makeRoom moves an older file of the same name aside, with the files that
// belong to it: a database would read another one's leftover journal as its own.
func (s Store) makeRoom(ctx context.Context, incoming, to, name string, coming map[string]bool) error {
	entries, err := os.ReadDir(to)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		here := entry.Name()
		if here == name {
			same, err := sameContent(ctx, filepath.Join(incoming, name), filepath.Join(to, name))
			if err != nil {
				return err
			}
			if same {
				continue
			}
		} else if !isJournalOf(here, name) || coming[here] {
			continue
		}
		if err := s.moveAside(filepath.Join(to, here)); err != nil {
			return err
		}
	}
	return nil
}

func isJournalOf(name, database string) bool {
	ending, found := strings.CutPrefix(name, database)
	return found && (ending == "-wal" || ending == "-shm" || ending == "-journal")
}

func (s Store) moveAside(path string) error {
	aside := path + asideSuffix
	for n := 2; ; n++ {
		if taken, err := isThere(aside); err != nil {
			return err
		} else if !taken {
			return s.disk.Rename(path, aside)
		}
		aside = fmt.Sprintf("%s%s-%d", path, asideSuffix, n)
	}
}

func sameContent(ctx context.Context, a, b string) (bool, error) {
	left, err := os.Lstat(a)
	if err != nil {
		return false, err
	}
	right, err := os.Lstat(b)
	if err != nil {
		return false, err
	}
	if left.Mode().Type() != right.Mode().Type() || !left.IsDir() && left.Size() != right.Size() {
		return false, nil
	}
	// Use the recovery comparison here too. A digest of the regular files
	// alone would silently skip an empty subfolder from the earlier release.
	switch {
	case left.IsDir():
		return sameTree(ctx, a, b)
	case left.Mode()&fs.ModeSymlink != 0:
		return sameLink(a, b)
	case left.Mode().IsRegular():
		return sameFile(ctx, a, b)
	default:
		return false, nil
	}
}
