package appdata

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxWriteStatementLength = 4096
	maxWriteStatements      = 64
	maxWriteTotalBytes      = 64 << 10
	writeTimeout            = 10 * time.Second
	appDataBackupMarker     = ".dc-backup-"
	appDataWriteSuffixBytes = 6
)

var (
	// ErrInvalidWriteStatement is returned when a write request is not a
	// bounded DML statement or bounded DML/DDL migration list.
	ErrInvalidWriteStatement = errors.New("invalid app-data SQL write statement")
	// ErrUnexpectedChanges is returned when the statement succeeds but changes a
	// different number of rows than the caller asserted; the transaction rolls back.
	ErrUnexpectedChanges = errors.New("app-data SQL write changed an unexpected number of rows")
	// ErrWriteSnapshotTooLarge is returned when an application's SQLite database
	// plus companions or its pre-write backup exceed the bounded limit. It wraps
	// ErrSnapshotTooLarge so callers can classify both query and write snapshot
	// refusals identically.
	ErrWriteSnapshotTooLarge = fmt.Errorf("bounded write snapshot: %w", ErrSnapshotTooLarge)
	// ErrIntegrityCheckFailed is returned when SQLite's pre-commit
	// integrity_check rejects the changed database; the transaction is rolled
	// back and the live database is unchanged.
	ErrIntegrityCheckFailed = errors.New("app-data SQLite integrity check failed")
)

// WriteSpec is one bounded SQLite write request. Exactly one of Statement (one
// INSERT/UPDATE/DELETE/REPLACE statement) or Statements (a bounded atomic
// migration of DML/DDL statements) must be supplied. ExpectedChanges applies
// only to a single statement.
type WriteSpec struct {
	Statement       string
	Statements      []string
	ExpectedChanges *int64
	// MaxSnapshotBytes optionally raises the snapshot/backup bound from the
	// default 32 MiB to at most MaxSQLiteSnapshotBytes. Zero uses the default.
	MaxSnapshotBytes int64
}

// Validate reports whether the write request is well-formed and within bounded
// statement count, size and keyword limits.
func (s WriteSpec) Validate() error {
	if strings.TrimSpace(s.Statement) != "" && len(s.Statements) > 0 {
		return ErrInvalidWriteStatement
	}
	var err error
	if len(s.Statements) > 0 {
		if s.ExpectedChanges != nil {
			return ErrInvalidWriteStatement
		}
		err = ValidateSQLiteMigrationStatements(s.Statements)
	} else {
		err = ValidateSQLiteWriteStatement(s.Statement)
	}
	if err != nil {
		return err
	}
	_, err = NormalizeSnapshotLimit(s.MaxSnapshotBytes)
	return err
}

// WriteResult reports the outcome of one bounded SQLite write transaction,
// whether executed against a caller-owned snapshot or the live database.
type WriteResult struct {
	RowsAffected int64
	Verified     bool
}

// WriteOutcome reports one completed write against a database below an
// application's declared storage roots, including the retained pre-write
// backup. SnapshotBytes/SnapshotSHA256 describe that standalone pre-write
// backup image; WrittenSHA256 is the digest of the post-write main database
// file after the best-effort WAL checkpoint. WriteAuthority names where the
// transaction executed ("on-device" for the desktop helper's own SQLite engine).
type WriteOutcome struct {
	Path               string
	BackupPath         string
	RowsAffected       int64
	BytesWritten       uint64
	SnapshotBytes      uint64
	BackupBytes        uint64
	SnapshotSHA256     string
	BackupSHA256       string
	WrittenSHA256      string
	SnapshotChunks     int
	SnapshotLimitBytes uint64
	WriteAuthority     string
	Verified           bool
}

// ValidateSQLiteWriteStatement accepts exactly one mutating DML statement:
// INSERT, UPDATE, DELETE or REPLACE. Schema changes, PRAGMA/ATTACH directives,
// transaction control and multiple statements are refused.
func ValidateSQLiteWriteStatement(statement string) error {
	return validateWriteStatement(statement, false)
}

// ValidateSQLiteMigrationStatements accepts a bounded non-empty list of single
// DML or schema (CREATE/ALTER/DROP) statements intended to run in one SQLite
// transaction. SELECT/WITH, PRAGMA/ATTACH/VACUUM/REINDEX/ANALYZE, transaction
// control and multiple statements inside one entry are refused.
func ValidateSQLiteMigrationStatements(statements []string) error {
	if len(statements) == 0 || len(statements) > maxWriteStatements {
		return ErrInvalidWriteStatement
	}
	total := 0
	for _, statement := range statements {
		trimmed := strings.TrimSpace(statement)
		total += len(trimmed)
		if total > maxWriteTotalBytes {
			return ErrInvalidWriteStatement
		}
		if err := validateWriteStatement(statement, true); err != nil {
			return err
		}
	}
	return nil
}

func validateWriteStatement(statement string, allowSchema bool) error {
	trimmed := strings.TrimSpace(statement)
	if trimmed == "" || len(trimmed) > maxWriteStatementLength || !utf8.ValidString(trimmed) || strings.ContainsRune(trimmed, 0) {
		return ErrInvalidWriteStatement
	}
	tokens, err := scanQueryTokens(trimmed)
	if err != nil || len(tokens) == 0 {
		return ErrInvalidWriteStatement
	}
	first := strings.ToUpper(tokens[0])
	switch first {
	case "INSERT", "UPDATE", "DELETE", "REPLACE":
	case "CREATE", "ALTER", "DROP":
		if !allowSchema {
			return ErrInvalidWriteStatement
		}
	default:
		return ErrInvalidWriteStatement
	}
	denied := map[string]bool{
		"SELECT": true, "WITH": true,
		"ATTACH": true, "DETACH": true, "PRAGMA": true, "VACUUM": true,
		"REINDEX": true, "ANALYZE": true, "BEGIN": true, "COMMIT": true,
		"ROLLBACK": true, "SAVEPOINT": true, "RELEASE": true, "LOAD_EXTENSION": true,
		"EXPLAIN": true,
	}
	if !allowSchema {
		denied["CREATE"] = true
		denied["DROP"] = true
		denied["ALTER"] = true
	}
	for _, token := range tokens {
		if denied[strings.ToUpper(token)] {
			return ErrInvalidWriteStatement
		}
	}
	return nil
}

func snapshotDSN(path string, readOnly bool) string {
	u := url.URL{Scheme: "file", Path: path}
	values := url.Values{}
	if readOnly {
		values.Set("mode", "ro")
	} else {
		values.Set("mode", "rw")
	}
	values.Add("_pragma", "busy_timeout(2000)")
	values.Add("_pragma", "trusted_schema(OFF)")
	u.RawQuery = values.Encode()
	return u.String()
}

func checkpointSnapshotDB(ctx context.Context, db *sql.DB) error {
	var busy, logFrames, checkpointed int
	err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed)
	if err != nil {
		if strings.Contains(err.Error(), "database is not in WAL mode") || strings.Contains(err.Error(), "no such table") {
			return nil
		}
		// A non-WAL database may return no rows from a checkpoint pragma; treat
		// sql.ErrNoRows as a successful no-op.
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if busy != 0 {
		return fmt.Errorf("SQLite checkpoint is busy")
	}
	return nil
}

// CheckpointSQLiteSnapshot consolidates a copied WAL/rollback journal into the
// caller-owned snapshot file so its main bytes are a complete pre-write image.
func CheckpointSQLiteSnapshot(ctx context.Context, path string) error {
	if err := validateSnapshotFile(path); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", snapshotDSN(path, false))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return checkpointSnapshotDB(ctx, db)
}

// ExecuteSQLiteWriteSnapshot applies one validated write statement inside a
// transaction on a caller-owned SQLite snapshot, verifies integrity and
// checkpoints the result into the snapshot's main file. When expectedChanges is
// non-nil and differs from the affected row count the transaction is rolled
// back and ErrUnexpectedChanges is returned. Callers must only pass a private
// temporary copy, never a live application database.
func ExecuteSQLiteWriteSnapshot(ctx context.Context, path, statement string, expectedChanges *int64) (WriteResult, error) {
	if err := ValidateSQLiteWriteStatement(statement); err != nil {
		return WriteResult{}, err
	}
	return executeSQLiteWriteStatementsSnapshot(ctx, path, []string{statement}, expectedChanges)
}

// ExecuteSQLiteWriteStatementsSnapshot applies a validated bounded migration
// (one or more DML/DDL statements) atomically inside one transaction on a
// caller-owned SQLite snapshot. It verifies integrity, checkpoints the result
// and reports the total affected rows.
func ExecuteSQLiteWriteStatementsSnapshot(ctx context.Context, path string, statements []string) (WriteResult, error) {
	if err := ValidateSQLiteMigrationStatements(statements); err != nil {
		return WriteResult{}, err
	}
	return executeSQLiteWriteStatementsSnapshot(ctx, path, statements, nil)
}

func executeSQLiteWriteStatementsSnapshot(ctx context.Context, path string, statements []string, expectedChanges *int64) (WriteResult, error) {
	if err := validateSnapshotFile(path); err != nil {
		return WriteResult{}, err
	}
	db, err := sql.Open("sqlite", snapshotDSN(path, false))
	if err != nil {
		return WriteResult{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return WriteResult{}, err
	}
	totalChanges := int64(0)
	for _, statement := range statements {
		execResult, err := tx.ExecContext(ctx, statement)
		if err != nil {
			_ = tx.Rollback()
			return WriteResult{}, err
		}
		changes, err := execResult.RowsAffected()
		if err != nil {
			_ = tx.Rollback()
			return WriteResult{}, err
		}
		totalChanges += changes
	}
	if expectedChanges != nil && totalChanges != *expectedChanges {
		_ = tx.Rollback()
		return WriteResult{RowsAffected: totalChanges}, fmt.Errorf("%w: got %d, expected %d", ErrUnexpectedChanges, totalChanges, *expectedChanges)
	}
	if err := tx.Commit(); err != nil {
		return WriteResult{}, err
	}
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return WriteResult{RowsAffected: totalChanges}, err
	}
	if !strings.EqualFold(strings.TrimSpace(integrity), "ok") {
		return WriteResult{RowsAffected: totalChanges}, fmt.Errorf("SQLite integrity check failed: %s", integrity)
	}
	if err := checkpointSnapshotDB(ctx, db); err != nil {
		return WriteResult{RowsAffected: totalChanges}, err
	}
	if err := db.Close(); err != nil {
		return WriteResult{RowsAffected: totalChanges}, err
	}
	return WriteResult{RowsAffected: totalChanges, Verified: true}, nil
}

// WriteSQLite applies one bounded write (single DML statement or atomic
// DDL/DML migration) to a SQLite file below the application's declared storage
// roots through the target's own SQLite engine. A consistent pre-write backup
// is created beside the database using SQLite's online VACUUM INTO, then the
// statements execute in one immediate live transaction. The transaction
// verifies PRAGMA integrity_check before commit; an expectation mismatch, a
// failed statement or a failed integrity check rolls back without changing the
// live database. No host snapshot copy or replacement rename is performed.
// Callers should still prefer a stopped or quiescent application because
// SQLite serializes the write and a running application can hold cached state.
func WriteSQLite(ctx context.Context, roots []string, relative string, spec WriteSpec) (WriteOutcome, error) {
	relative, err := ValidateRelative(strings.TrimSpace(relative))
	if err != nil {
		return WriteOutcome{}, err
	}
	if relative == "" {
		return WriteOutcome{}, ErrInvalidPath
	}
	if err := spec.Validate(); err != nil {
		return WriteOutcome{}, err
	}
	resolved, err := resolveRegular(roots, relative)
	if err != nil {
		return WriteOutcome{}, err
	}
	if !isSQLite(resolved) {
		return WriteOutcome{}, ErrNotSQLite
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return WriteOutcome{}, err
	}
	if !info.Mode().IsRegular() {
		return WriteOutcome{}, ErrNotRegular
	}
	limit, err := NormalizeSnapshotLimit(spec.MaxSnapshotBytes)
	if err != nil {
		return WriteOutcome{}, err
	}
	totalPlan, err := precheckWriteImage(resolved, limit)
	if err != nil {
		return WriteOutcome{}, err
	}
	perm := info.Mode().Perm()
	reportStageProgress(ctx, WriteProgress{Stage: "starting"})

	suffixBytes := make([]byte, appDataWriteSuffixBytes)
	if _, err := rand.Read(suffixBytes); err != nil {
		return WriteOutcome{}, err
	}
	backupPath := resolved + appDataBackupMarker + hex.EncodeToString(suffixBytes)
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(backupPath)
		}
	}()

	reportStageProgress(ctx, WriteProgress{Stage: "backup", BytesTotal: uint64(totalPlan)})
	backupDigest, err := backupSQLiteLive(ctx, resolved, backupPath, perm, limit)
	if err != nil {
		return WriteOutcome{}, err
	}
	reportStageProgress(ctx, WriteProgress{
		Stage: "backup", BytesDone: backupDigest.SizeBytes, BytesTotal: backupDigest.SizeBytes, ChunksDone: backupDigest.Chunks,
	})

	statements := spec.Statements
	if len(statements) == 0 {
		statements = []string{spec.Statement}
	}
	reportStageProgress(ctx, WriteProgress{Stage: "write", BytesTotal: backupDigest.SizeBytes})
	writeResult, err := executeSQLiteWriteStatementsLive(ctx, resolved, statements, spec.ExpectedChanges)
	if err != nil {
		return WriteOutcome{}, err
	}
	committed = true

	outcome := WriteOutcome{
		Path: resolved, BackupPath: backupPath,
		RowsAffected:  writeResult.RowsAffected,
		SnapshotBytes: backupDigest.SizeBytes, BackupBytes: backupDigest.SizeBytes,
		SnapshotSHA256: backupDigest.SHA256, BackupSHA256: backupDigest.SHA256,
		SnapshotChunks: backupDigest.Chunks, SnapshotLimitBytes: uint64(limit),
		WriteAuthority: WriteAuthorityOnDevice, Verified: writeResult.Verified,
	}
	written, err := digestWrittenImage(resolved, limit)
	if err != nil {
		outcome.Verified = false
		return outcome, fmt.Errorf("desktop app-data write completed but the written database could not be verified; backup is %s; inspect before retrying: %w", backupPath, err)
	}
	reportStageProgress(ctx, WriteProgress{
		Stage: "verify", BytesDone: written.SizeBytes, BytesTotal: written.SizeBytes, ChunksDone: written.Chunks,
	})
	outcome.BytesWritten = written.SizeBytes
	outcome.WrittenSHA256 = written.SHA256
	final, statErr := os.Stat(resolved)
	if statErr != nil || !final.Mode().IsRegular() || final.Size() != int64(written.SizeBytes) {
		outcome.Verified = false
		return outcome, fmt.Errorf("desktop app-data write completed but the written size could not be verified; backup is %s; inspect before retrying", backupPath)
	}
	return outcome, nil
}

// precheckWriteImage refuses a missing, non-regular, empty or oversized live
// image before any backup or write work starts. It counts the database plus
// its existing WAL/journal companions against the requested bound.
func precheckWriteImage(resolved string, limit int64) (int64, error) {
	mainInfo, err := os.Stat(resolved)
	if err != nil {
		return 0, err
	}
	if !mainInfo.Mode().IsRegular() {
		return 0, ErrNotRegular
	}
	total := mainInfo.Size()
	if total <= 0 || total > limit {
		return 0, fmt.Errorf("%w: database is %d bytes (limit %d)", ErrWriteSnapshotTooLarge, total, limit)
	}
	for _, suffix := range []string{"-wal", "-journal"} {
		companion := resolved + suffix
		stat, statErr := os.Lstat(companion)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			return 0, statErr
		}
		if !stat.Mode().IsRegular() {
			return 0, ErrNotRegular
		}
		if stat.Size() <= 0 {
			continue
		}
		if stat.Size() > limit-total {
			return 0, fmt.Errorf("%w: database plus %s is at least %d bytes (limit %d)", ErrWriteSnapshotTooLarge, suffix, total+stat.Size(), limit)
		}
		total += stat.Size()
	}
	return total, nil
}

// backupSQLiteLive asks SQLite to write a consistent standalone pre-write image
// beside the live database. VACUUM INTO reads committed state through SQLite's
// own locking, including WAL-resident rows, without copying raw companion files
// or touching the live database.
func backupSQLiteLive(ctx context.Context, resolved, backupPath string, perm os.FileMode, limit int64) (FileDigest, error) {
	backupCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	db, err := sql.Open("sqlite", snapshotDSN(resolved, true))
	if err != nil {
		return FileDigest{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(backupCtx, "VACUUM INTO ?", backupPath); err != nil {
		_ = os.Remove(backupPath)
		return FileDigest{}, err
	}
	if err := os.Chmod(backupPath, perm); err != nil {
		return FileDigest{}, err
	}
	return DigestFile(backupPath, limit)
}

func liveWriteDSN(path string) string {
	u := url.URL{Scheme: "file", Path: path}
	values := url.Values{}
	values.Set("mode", "rw")
	values.Set("_txlock", "immediate")
	values.Add("_pragma", "busy_timeout(5000)")
	values.Add("_pragma", "trusted_schema(OFF)")
	u.RawQuery = values.Encode()
	return u.String()
}

// executeSQLiteWriteStatementsLive runs validated statements in one immediate
// transaction against the live SQLite database, checks expectation and
// integrity before commit and rolls back on any failure. After a successful
// commit it asks SQLite to checkpoint WAL best-effort; a busy checkpoint does
// not turn a committed transaction into a failure.
func executeSQLiteWriteStatementsLive(ctx context.Context, path string, statements []string, expectedChanges *int64) (WriteResult, error) {
	writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	db, err := sql.Open("sqlite", liveWriteDSN(path))
	if err != nil {
		return WriteResult{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(writeCtx, nil)
	if err != nil {
		return WriteResult{}, err
	}
	totalChanges := int64(0)
	for _, statement := range statements {
		execResult, err := tx.ExecContext(writeCtx, statement)
		if err != nil {
			_ = tx.Rollback()
			return WriteResult{}, err
		}
		changes, err := execResult.RowsAffected()
		if err != nil {
			_ = tx.Rollback()
			return WriteResult{}, err
		}
		totalChanges += changes
	}
	if expectedChanges != nil && totalChanges != *expectedChanges {
		_ = tx.Rollback()
		return WriteResult{RowsAffected: totalChanges}, fmt.Errorf("%w: got %d, expected %d", ErrUnexpectedChanges, totalChanges, *expectedChanges)
	}
	integrity, err := sqliteIntegrityCheck(writeCtx, tx)
	if err != nil {
		_ = tx.Rollback()
		return WriteResult{RowsAffected: totalChanges}, err
	}
	if !strings.EqualFold(strings.TrimSpace(integrity), "ok") {
		_ = tx.Rollback()
		return WriteResult{RowsAffected: totalChanges}, fmt.Errorf("%w: %s", ErrIntegrityCheckFailed, integrity)
	}
	if err := tx.Commit(); err != nil {
		return WriteResult{RowsAffected: totalChanges}, err
	}
	checkpointLiveDB(writeCtx, db)
	return WriteResult{RowsAffected: totalChanges, Verified: true}, nil
}

func sqliteIntegrityCheck(ctx context.Context, tx *sql.Tx) (string, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	result := ""
	seen := false
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return "", err
		}
		seen = true
		if !strings.EqualFold(strings.TrimSpace(value), "ok") {
			result = strings.TrimSpace(value)
			break
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if !seen {
		return "", fmt.Errorf("%w: no integrity_check result", ErrIntegrityCheckFailed)
	}
	if result == "" {
		return "ok", nil
	}
	return result, nil
}

// checkpointLiveDB drains a WAL after commit when no other connection holds a
// snapshot. It is best-effort because the transaction is already durable and
// failing the caller after commit would misreport an applied write.
func checkpointLiveDB(ctx context.Context, db *sql.DB) {
	var busy, logFrames, checkpointed int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return
	}
}

// digestWrittenImage hashes the post-write main database file. The digest is
// bounded by the requested snapshot limit unless the committed database grew
// beyond it during the write, in which case its actual size is the bound.
func digestWrittenImage(path string, limit int64) (FileDigest, error) {
	info, err := os.Stat(path)
	if err != nil {
		return FileDigest{}, err
	}
	if !info.Mode().IsRegular() {
		return FileDigest{}, ErrNotRegular
	}
	bound := limit
	if info.Size() > bound {
		bound = info.Size()
	}
	return DigestFile(path, bound)
}
