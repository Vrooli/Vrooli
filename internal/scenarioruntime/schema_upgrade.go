package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/api-core/retention"
	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/installed"
)

// mayUpgradeRegistry decides whether this process may move an older registry to
// this version: only the control plane that is installed in the Vrooli home the
// registry belongs to. It is replaced only by this package's own tests.
var mayUpgradeRegistry = installedWithRegistry

func installedWithRegistry(dbPath string) (bool, error) {
	return installed.OwnsEntry(repocontract.HomeKeyRuntimeDB, dbPath)
}

// AwaitsInstall reports whether the registry at dbPath was written by an older
// control plane and this program may not upgrade it. Until the newer control
// plane is installed, only the older one can work with that registry. Any other
// trouble with the registry is left to the command that opens it.
func AwaitsInstall(ctx context.Context, dbPath string) bool {
	store, err := NewSQLiteStore(ctx, Config{DBPath: dbPath, ReadOnly: true})
	if err == nil {
		_ = store.Close()
		return false
	}
	if !errors.Is(err, ErrRegistryOutdated) {
		return false
	}
	allowed, err := mayUpgradeRegistry(dbPath)
	return err == nil && !allowed
}

// statements is what an upgrade step may do. A step gets the transaction that
// also stamps its version, so a registry is never between two versions.
type statements interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

const (
	// keptCopies is how many copies from before an upgrade stay on the disk.
	keptCopies = 2
	// roomBesideCopy is what must stay free on the disk next to the copy.
	roomBesideCopy int64 = 512 << 20
	// copyMark is in the name of every copy that an upgrade made.
	copyMark = ".before-upgrade-"
	copyTime = "20060102T150405.000000000Z"
)

// freeSpace is replaced only by this package's own tests.
var freeSpace retention.FreeSpaceFunc = retention.FreeSpace

// upgrade brings an older registry to this version. Programs that start at the
// same time wait for each other, so one makes the copy and climbs. Each step
// and its version are written together: a registry that is two versions behind
// climbs both, and a crash leaves it at a version some program can read.
func (s *SQLiteStore) upgrade(ctx context.Context) error {
	release, err := platform.AcquireFileLockContext(ctx, s.path+".upgrade.lock")
	if err != nil {
		return fmt.Errorf("wait for another upgrade of the runtime registry: %w", err)
	}
	defer release()
	current, err := readSchemaVersion(ctx, s.db)
	if err != nil {
		return fmt.Errorf("read runtime registry schema version: %w", err)
	}
	if current > SchemaVersion {
		return &SchemaCompatibilityError{DatabaseVersion: current, BinaryVersion: SchemaVersion}
	}
	if current == SchemaVersion {
		return nil // the program before us did it
	}
	for version := current; version < SchemaVersion; version++ {
		if schemaMigrations[version] == nil {
			return fmt.Errorf("runtime registry schema_version %d -> %d requires greenfield rebuild or an operator-run temporary conversion script", current, SchemaVersion)
		}
	}
	kept, err := s.keepCopy(ctx, current)
	if err != nil {
		return fmt.Errorf("keep a copy of the runtime registry before its upgrade: %w; nothing was changed", err)
	}
	for ; current < SchemaVersion; current++ {
		if err := s.withTx(ctx, func(tx *sql.Tx) error {
			if err := schemaMigrations[current](ctx, tx); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, current+1))
			return err
		}); err != nil {
			return fmt.Errorf("upgrade the runtime registry from version %d to %d: %w; it stays at version %d, and a copy from before is at %s", current, current+1, err, current, kept)
		}
	}
	return nil
}

// keepCopy writes a checked copy of the registry beside it and retires the
// oldest ones. A copy has its final name only when it is whole.
func (s *SQLiteStore) keepCopy(ctx context.Context, version int) (string, error) {
	var pages, pageSize int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
		return "", err
	}
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		return "", err
	}
	need := pages*pageSize + roomBesideCopy
	free, err := freeSpace(s.path)
	if err != nil {
		return "", fmt.Errorf("measure the free space: %w", err)
	}
	if free < need {
		return "", fmt.Errorf("the disk has %d MB free and this needs %d MB: make room and try again", free>>20, need>>20)
	}

	kept := fmt.Sprintf("%s%s%s-v%d", s.path, copyMark, s.now().UTC().Format(copyTime), version)
	part := s.path + ".upgrade.part"
	if err := os.Remove(part); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := SnapshotDatabase(ctx, s.path, part); err != nil {
		return "", err
	}
	if err := errors.Join(os.Chmod(part, 0o600), checkCopy(ctx, part, version)); err != nil {
		return "", errors.Join(err, os.Remove(part))
	}
	if err := os.Rename(part, kept); err != nil {
		return "", err
	}
	return kept, s.retireCopies()
}

func checkCopy(ctx context.Context, path string, version int) error {
	db, err := sql.Open("sqlite", buildReadOnlyDSN(path))
	if err != nil {
		return err
	}
	defer db.Close()
	var verdict string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&verdict); err != nil {
		return fmt.Errorf("check the copy: %w", err)
	}
	if verdict != "ok" {
		return fmt.Errorf("the copy is damaged: %s", verdict)
	}
	if got, err := readSchemaVersion(ctx, db); err != nil || got != version {
		return errors.Join(fmt.Errorf("the copy is at version %d, not %d", got, version), err)
	}
	return nil
}

func (s *SQLiteStore) retireCopies() error {
	folder, prefix := filepath.Dir(s.path), filepath.Base(s.path)+copyMark
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	var copies []string // the time is in the name, so the oldest come first
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) && entry.Type().IsRegular() {
			copies = append(copies, entry.Name())
		}
	}
	slices.Sort(copies)
	for len(copies) > keptCopies {
		if err := os.Remove(filepath.Join(folder, copies[0])); err != nil {
			return err
		}
		copies = copies[1:]
	}
	return nil
}
