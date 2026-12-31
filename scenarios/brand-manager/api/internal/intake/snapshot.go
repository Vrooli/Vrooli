package intake

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"brand-manager/internal/assets"
	"brand-manager/internal/modules/schema"
	"brand-manager/internal/workspace"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

func extract(file, dir string) (err error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	if err = validateEntries(z.File); err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	// Clean only a directory this extraction created. An earlier attempt
	// may have left staging data that the operator needs for recovery.
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	out, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer out.Close()
	if err = out.Mkdir("brands", 0700); err != nil {
		return err
	}
	for _, e := range z.File {
		if e.Mode().IsDir() {
			err = out.MkdirAll(strings.TrimSuffix(e.Name, "/"), 0700)
		} else {
			err = extractFile(out, e.Name, e)
		}
		if err != nil {
			return err
		}
	}
	return validateExtracted(dir)
}

func openSnapshot(dsn string) (*database.RoutedDB, error) {
	return database.Open(context.Background(), database.Config{
		Driver: database.DriverSQLite, Scenario: "brand-manager",
		DSN: dsn + "&_pragma=trusted_schema(OFF)", MaxOpenConns: 1, MaxIdleConns: 1,
	})
}

func checkIndex(file string) error {
	dsn, err := storage.SQLiteReadOnlyDSNAt(file)
	if err != nil {
		return err
	}
	db, err := openSnapshot(dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err = db.Primary().QueryRow("PRAGMA quick_check").Scan(&result); err != nil || result != "ok" {
		return errors.New("missing or damaged index snapshot")
	}
	var tables, unsafe int
	err = db.Primary().QueryRow(`SELECT count(*) FILTER (WHERE type='table' AND name IN ('brands','assets','logo_candidates','assignments','brand_versions')),count(*) FILTER (WHERE type IN ('view','trigger') OR upper(sql) LIKE '%VIRTUAL TABLE%') FROM sqlite_schema`).Scan(&tables, &unsafe)
	if err != nil || tables != 5 || unsafe > 0 {
		return errors.New("unexpected library index schema")
	}
	return nil
}

func validateExtracted(dir string) error {
	if err := workspace.ValidateSnapshot(dir); err != nil {
		return fmt.Errorf("incomplete brand records: %w", err)
	}
	if err := verifyStudies(dir); err != nil {
		return err
	}
	if err := checkIndex(filepath.Join(dir, "index.db")); err != nil {
		return err
	}
	// Work on the extracted database only. Resolve paths here, before
	// scheduling a restart or touching a requested move destination.
	return rebaseIndex(dir)
}

func extractFile(out *os.Root, path string, e *zip.File) error {
	if path == "snapshot.db" {
		path = "index.db"
	}
	if err := out.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	target, err := out.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	src, err := e.Open()
	if err == nil {
		_, err = io.Copy(target, src)
		src.Close()
	}
	if closeErr := target.Close(); err == nil {
		err = closeErr
	}
	return err
}

func validArchiveEntry(path string, mode fs.FileMode) bool {
	return fs.ValidPath(path) &&
		(mode.IsRegular() || mode.IsDir()) &&
		!strings.ContainsAny(path, "\\:") &&
		!strings.Contains("/"+path, "/.") &&
		(path == "snapshot.db" || libraryPath(path))
}

func validateEntries(entries []*zip.File) error {
	if len(entries) > 100000 {
		return errors.New("too many library files")
	}
	seen := make(map[string]bool, len(entries))
	var total uint64
	for _, e := range entries {
		path := strings.TrimSuffix(e.Name, "/")
		if !validArchiveEntry(path, e.Mode()) {
			return fmt.Errorf("invalid library path %q", path)
		}
		if seen[path] {
			return errors.New("duplicate library entry")
		}
		seen[path] = true
		switch path {
		case "snapshot.db", "studies.json", "settings.json":
			if !e.Mode().IsRegular() {
				return fmt.Errorf("expected a file at %s", path)
			}
		case "brands", "assets", "studies":
			if !e.Mode().IsDir() {
				return fmt.Errorf("expected a directory at %s", path)
			}
		}
		if e.Mode().IsDir() && e.UncompressedSize64 != 0 {
			return errors.New("unexpected directory contents")
		}
		if e.UncompressedSize64 > 1<<30 {
			return errors.New("a file exceeds 1 GB")
		}
		total += e.UncompressedSize64
		if total > 8<<30 {
			return errors.New("library exceeds 8 GB")
		}
	}
	if !seen["snapshot.db"] || !seen["studies.json"] {
		return errors.New("missing index or study records")
	}
	return nil
}

func rebaseIndex(destination string) error {
	dsn, err := storage.SQLiteSnapshotDSNAt(filepath.Join(destination, "index.db"))
	if err != nil {
		return err
	}
	db, err := openSnapshot(dsn)
	if err != nil {
		return err
	}
	// A valid SQLite file can still fail boot on a missing column. Run
	// startup's additive migrations against this private copy first.
	if err = database.EnsureSchemas(context.Background(), db.Primary(), schema.Library()...); err == nil {
		err = assets.RebasePaths(db.Primary(), filepath.Join(destination, "assets"))
	}
	if closeErr := db.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return nil
}
