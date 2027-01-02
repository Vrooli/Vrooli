// Command archive-exposures prepares an offline Prompt Manager database
// candidate. It never installs the candidate or writes to the source database.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

func main() {
	source := flag.String("db", "", "closed Prompt Manager database")
	out := flag.String("out", "", "new private directory for the backup and candidate")
	flag.Parse()
	if *source == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := prepare(*source, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func offline(path string) (os.FileInfo, error) {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
			return nil, fmt.Errorf("cannot confirm closed database, check %s%s", path, suffix)
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("expected a nonempty regular database")
	}
	return info, nil
}

func prepare(source, out string) error {
	before, err := offline(source)
	if err != nil {
		return err
	}
	if err := os.Mkdir(out, 0700); err != nil {
		return err
	}
	archive := filepath.Join(out, "original.db.gz")
	work := filepath.Join(out, "unverified.db")
	digest, err := backup(source, archive)
	if err != nil {
		return err
	}
	if err := restore(archive, work, digest); err != nil {
		return err
	}
	removed, err := compact(work)
	if err != nil {
		return err
	}
	if _, err := offline(work); err != nil {
		return err
	}
	after, err := offline(source)
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("source changed during preparation")
	}
	if err := os.Rename(work, filepath.Join(out, "candidate.db")); err != nil {
		return err
	}
	fmt.Printf("source_sha256=%x archived_exposures=%d\n", digest, removed)
	return nil
}

func backup(source, archive string) ([]byte, error) {
	src, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	dst, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer dst.Close()
	z, err := gzip.NewWriterLevel(dst, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(hash, z), src); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return hash.Sum(nil), dst.Sync()
}

func restore(archive, work string, expected []byte) error {
	src, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer src.Close()
	z, err := gzip.NewReader(src)
	if err != nil {
		return err
	}
	defer z.Close()
	dst, err := os.OpenFile(work, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer dst.Close()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(hash, dst), z); err != nil {
		return err
	}
	if !bytes.Equal(expected, hash.Sum(nil)) {
		return fmt.Errorf("backup restore digest mismatch")
	}
	return dst.Sync()
}

// Only ordinary, unattributed skill reads with no workflow or experiment
// identity qualify. Retain even partially attributed receipts.
const orphan = "experiment_id='' AND variant_id='' AND run_id='' AND execution_id='' AND node_id='' AND attempt_id='' AND provenance='unattributed'"

func compact(work string) (int64, error) {
	dsn, err := storage.SQLiteDSNAt(work, storage.SQLiteTuning{})
	if err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var unsafe int
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='trigger' AND tbl_name='experiment_exposures' COLLATE NOCASE)
		OR EXISTS(SELECT 1 FROM sqlite_schema s, pragma_foreign_key_list(s.name) f
			WHERE s.type='table' AND f."table"='experiment_exposures' COLLATE NOCASE)`).Scan(&unsafe); err != nil {
		return 0, err
	}
	if unsafe != 0 {
		return 0, fmt.Errorf("unexpected trigger or foreign key on exposure receipts")
	}
	// Rebuild only the private restore. A row-by-row delete would perform
	// millions of random updates to the unique idempotency index.
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE TEMP TABLE retained AS SELECT * FROM experiment_exposures WHERE (" + orphan + ") IS NOT TRUE"); err != nil {
		return 0, err
	}
	all, err := tx.Exec("DELETE FROM experiment_exposures")
	if err != nil {
		return 0, err
	}
	kept, err := tx.Exec("INSERT INTO experiment_exposures SELECT * FROM retained")
	if err != nil {
		return 0, err
	}
	total, err := all.RowsAffected()
	if err != nil {
		return 0, err
	}
	left, err := kept.RowsAffected()
	if err != nil {
		return 0, err
	}
	if total <= left {
		return 0, fmt.Errorf("no eligible exposures")
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if _, err := db.Exec("VACUUM"); err != nil {
		return 0, err
	}
	var status string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&status); err != nil {
		return 0, err
	}
	if status != "ok" {
		return 0, fmt.Errorf("candidate failed integrity check: %s", status)
	}
	return total - left, db.Close()
}
