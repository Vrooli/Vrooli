// Package legacyadoption installs a privately staged copy of the stopped Planner's old SQLite database.
package legacyadoption

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	"personal-planner/internal/livechanges"
	"personal-planner/internal/modules"
	"personal-planner/internal/workspaceaccess"
)

type Owner struct {
	Source, Issuer, Subject string
}

func (o Owner) partitionKey() (string, error) {
	if strings.TrimSpace(o.Subject) == "" || strings.ContainsAny(o.Subject+o.Issuer, "\x00\r\n") {
		return "", errors.New("provide an exact owner subject and issuer without control delimiters")
	}
	switch o.Source {
	case "bound":
		if o.Issuer != "" {
			return "", errors.New("a bound owner uses its canonical subject and no issuer")
		}
	case string(identity.SourcePersonalLocal):
		if o.Issuer != "" || o.Subject != workspaceaccess.LocalOwnerSubject {
			return "", errors.New("a local owner uses the Planner OS-owner subject and no issuer")
		}
	case string(identity.SourceScenarioAuthenticator), string(identity.SourceCloudflareAccess):
		if strings.TrimSpace(o.Issuer) == "" {
			return "", errors.New("provide the exact verified issuer for an unbound owner")
		}
	default:
		return "", errors.New("owner source must be bound, personal_local, scenario_authenticator, or cloudflare_access")
	}
	return workspaceaccess.PartitionKey(o.Source, o.Issuer, o.Subject), nil
}

type Receipt struct {
	WorkspaceKey string           `json:"workspace_key"`
	AssignedRows map[string]int64 `json:"assigned_rows"`
}

// Adopt requires exclusive offline operator access to the legacy installation.
// The target is derived from its real runtime path and is published once.
func Adopt(ctx context.Context, legacyPath string, owner Owner) (Receipt, error) {
	key, err := owner.partitionKey()
	if err != nil {
		return Receipt{}, err
	}
	if !filepath.IsAbs(legacyPath) {
		return Receipt{}, errors.New("legacy database path must be absolute")
	}
	sourceDir, sourceName := filepath.Split(legacyPath)
	sourceRoot, err := os.OpenRoot(sourceDir)
	if err != nil {
		return Receipt{}, fmt.Errorf("open legacy database directory: %w", err)
	}
	defer sourceRoot.Close()
	root := workspaceaccess.WorkspaceDirectory(legacyPath)
	targetName := key + ".db"
	source, err := inspectSnapshot(sourceRoot, sourceName)
	if err != nil {
		return Receipt{}, err
	}
	if err := workspaceaccess.PrepareRoot(root); err != nil {
		return Receipt{}, err
	}
	workspaceRoot, err := sourceRoot.OpenRoot(filepath.Base(root))
	if err != nil {
		return Receipt{}, err
	}
	defer workspaceRoot.Close()
	if err := requireVacantTarget(workspaceRoot, targetName); err != nil {
		return Receipt{}, err
	}
	stageName := ".adoption-" + rand.Text()
	if err := workspaceRoot.Mkdir(stageName, 0700); err != nil {
		return Receipt{}, err
	}
	defer workspaceRoot.RemoveAll(stageName)
	stageRoot, err := workspaceRoot.OpenRoot(stageName)
	if err != nil {
		return Receipt{}, err
	}
	defer stageRoot.Close()

	const snapshotName = "snapshot.db"
	stage := filepath.Join(root, stageName)
	snapshot := filepath.Join(stage, snapshotName)
	if err := copySnapshot(ctx, sourceRoot, sourceName, stageRoot, snapshotName, source); err != nil {
		return Receipt{}, err
	}
	if err := checkStagePath(stageRoot, stage); err != nil {
		return Receipt{}, err
	}
	assigned, err := assignSnapshot(ctx, snapshot, owner.Subject)
	if err != nil {
		return Receipt{}, err
	}
	if err := syncPath(stageRoot, snapshotName); err != nil {
		return Receipt{}, fmt.Errorf("sync staged workspace: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if err := checkStagePath(stageRoot, stage); err != nil {
		return Receipt{}, err
	}
	if err := requireVacantTarget(workspaceRoot, targetName); err != nil {
		return Receipt{}, err
	}
	// Link publishes the finished file atomically and cannot replace a
	// workspace created by another adopter between the check and publication.
	if err := workspaceRoot.Link(filepath.Join(stageName, snapshotName), targetName); err != nil {
		return Receipt{}, fmt.Errorf("publish new workspace: %w", err)
	}
	receipt := Receipt{WorkspaceKey: key, AssignedRows: assigned}
	if err := syncPath(workspaceRoot, "."); err != nil {
		return receipt, fmt.Errorf("workspace was published but directory sync failed: %w", err)
	}
	return receipt, nil
}

func checkStagePath(root *os.Root, path string) error {
	pinned, err := root.Stat(".")
	if err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(pinned, current) {
		return errors.New("staging directory changed during legacy adoption")
	}
	return nil
}

func requireVacantTarget(root *os.Root, name string) error {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_, err := root.Lstat(name + suffix)
		if err == nil {
			return errors.New("target workspace or a SQLite sidecar already exists")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

var snapshotSuffixes = []string{"", "-wal", "-journal"}

func inspectSnapshot(root *os.Root, name string) (map[string]os.FileInfo, error) {
	files := make(map[string]os.FileInfo)
	for _, suffix := range snapshotSuffixes {
		info, err := root.Lstat(name + suffix)
		if suffix != "" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect legacy SQLite file: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("legacy SQLite database and journals must be regular files")
		}
		files[suffix] = info
	}
	return files, nil
}

func copySnapshot(ctx context.Context, sourceRoot *os.Root, sourceName string, targetRoot *os.Root, targetName string, before map[string]os.FileInfo) error {
	for _, suffix := range snapshotSuffixes {
		info, ok := before[suffix]
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := copySnapshotFile(sourceRoot, sourceName+suffix, targetRoot, targetName+suffix, info); err != nil {
			return err
		}
	}
	after, err := inspectSnapshot(sourceRoot, sourceName)
	if err != nil {
		return err
	}
	if len(before) != len(after) {
		return errors.New("legacy SQLite journal files changed during the copy")
	}
	for suffix, info := range before {
		current := after[suffix]
		if current == nil || !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
			return errors.New("legacy SQLite data changed during the copy")
		}
	}
	return nil
}

func copySnapshotFile(sourceRoot *os.Root, sourceName string, targetRoot *os.Root, targetName string, expected os.FileInfo) error {
	input, err := sourceRoot.Open(sourceName)
	if err != nil {
		return err
	}
	defer input.Close()
	opened, err := input.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(expected, opened) {
		return errors.New("legacy SQLite data was replaced during the copy")
	}
	output, err := targetRoot.OpenFile(targetName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, storage.SecretFilePerm)
	if err != nil {
		return err
	}
	count, err := io.Copy(output, io.LimitReader(input, expected.Size()+1))
	if err := errors.Join(err, output.Close()); err != nil {
		return fmt.Errorf("copy legacy SQLite data: %w", err)
	}
	if count != expected.Size() {
		return errors.New("legacy SQLite data changed during the copy")
	}
	return nil
}

func assignSnapshot(ctx context.Context, snapshot, subject string) (_ map[string]int64, finalErr error) {
	dsn, err := storage.SQLiteDSNAt(snapshot, storage.SQLiteTuning{})
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	defer func() { finalErr = errors.Join(finalErr, db.Close()) }()

	var table, mode string
	err = db.QueryRowContext(ctx, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name = 'work_items'`).Scan(&table)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("legacy SQLite database is missing the Planner work_items table")
	}
	if err != nil {
		return nil, fmt.Errorf("verify legacy Planner schema: %w", err)
	}
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode=DELETE`).Scan(&mode); err != nil {
		return nil, fmt.Errorf("checkpoint staged SQLite data: %w", err)
	}
	if mode != "delete" {
		return nil, fmt.Errorf("unexpected staged SQLite journal mode %q", mode)
	}
	if err := database.EnsureSchemas(ctx, db, modules.AllSchemas()...); err != nil {
		return nil, fmt.Errorf("initialize staged Planner schemas: %w", err)
	}
	if err := livechanges.Install(ctx, db); err != nil {
		return nil, fmt.Errorf("initialize staged Planner live changes: %w", err)
	}
	assigned, err := assignOwners(ctx, db, subject)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `VACUUM`); err != nil {
		return nil, fmt.Errorf("compact staged SQLite data: %w", err)
	}
	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return nil, fmt.Errorf("check staged SQLite integrity: %w", err)
	}
	if integrity != "ok" {
		return nil, errors.New("staged workspace failed SQLite integrity check")
	}
	var row int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM pragma_foreign_key_check LIMIT 1`).Scan(&row); !errors.Is(err, sql.ErrNoRows) {
		if err != nil {
			return nil, fmt.Errorf("check staged SQLite references: %w", err)
		}
		return nil, errors.New("staged workspace contains broken SQLite references")
	}
	return assigned, nil
}

func syncPath(root *os.Root, name string) error {
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
