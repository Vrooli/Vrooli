package scenarioruntime

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/sqliteutil"
	"github.com/vrooli/vrooli/internal/storagetime"
	"github.com/vrooli/vrooli/internal/tuning"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
)

const defaultBindHost = "127.0.0.1"

const runtimeRegistryTxRetryAttempts = 5

var (
	runtimeRegistryTxRetryBase = tuning.FastPersistenceRetryInterval()
	runtimeRegistryTxRetryMax  = tuning.FastHealthPollInterval()
)

type Config struct {
	HomeDir  string
	DBPath   string
	Clock    clock.Clock
	ReadOnly bool
}

type SQLiteStore struct {
	path  string
	db    *sql.DB
	clock clock.Clock
}

// DefaultDBPath resolves the runtime registry SQLite path from the runtime_home
// authority. When homeDir is empty it falls back to the sudo-aware resolver in
// internal/config (never bare os.UserHomeDir, which would point a sudo'd process
// at /root).
func DefaultDBPath(homeDir string) (string, error) {
	if strings.TrimSpace(homeDir) == "" {
		dir, err := config.HomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		homeDir = dir
	}
	return repocontract.RuntimeHomeEntryPath(homeDir, repocontract.HomeKeyRuntimeDB)
}

func NewSQLiteStore(ctx context.Context, cfg Config) (*SQLiteStore, error) {
	clk := cfg.Clock
	if clk == nil {
		clk = clock.Real{}
	}

	dbPath := cfg.DBPath
	if strings.TrimSpace(dbPath) == "" {
		resolved, err := DefaultDBPath(cfg.HomeDir)
		if err != nil {
			return nil, err
		}
		dbPath = resolved
	}
	// Preserve the authority selected at open time even if the caller later
	// changes its working directory before taking a teardown lock.
	dbPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("resolve runtime registry path: %w", err)
	}
	readOnly := cfg.ReadOnly || strings.TrimSpace(os.Getenv("VROOLI_SANDBOX_MERGED")) != ""
	if !readOnly {
		if testing.Testing() && isPersonsRegistry(dbPath) {
			return nil, errors.New("a test may not write to the registry of the person at this computer: give it a home of its own")
		}
		if _, err := config.EnsureOwnedDir(filepath.Dir(dbPath)); err != nil {
			return nil, fmt.Errorf("prepare runtime registry directory: %w", err)
		}
	}

	dsn := buildDSN(dbPath)
	if readOnly {
		dsn = buildReadOnlyDSN(dbPath)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open runtime registry sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	store := &SQLiteStore{db: db, clock: clk, path: dbPath}
	prepare := store.ensureSchema
	if readOnly {
		prepare = store.requireCurrentSchema
	}
	if err := prepare(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if !readOnly {
		if err := store.ensureDemandAuditIndex(ctx); err != nil {
			db.Close()
			return nil, err
		}
	}
	return store, nil
}

// isPersonsRegistry reports whether path is the registry in the home that this
// computer's accounts name, whatever HOME and VROOLI_HOME say.
func isPersonsRegistry(path string) bool {
	account, err := user.Current()
	if err != nil {
		return false
	}
	theirs, err := repocontract.RuntimeHomeEntryPath(account.HomeDir, repocontract.HomeKeyRuntimeDB)
	if err != nil {
		return false
	}
	a, errA := os.Stat(theirs)
	b, errB := os.Stat(path)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func (s *SQLiteStore) Close() error {
	if s == nil {
		return nil
	}
	return sqliteutil.Close(s.db)
}

func (s *SQLiteStore) now() time.Time {
	return s.clock.Now().UTC()
}

func (s *SQLiteStore) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin runtime registry transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit runtime registry transaction: %w", err)
	}
	return nil
}

func (s *SQLiteStore) withRetryableTx(ctx context.Context, fn func(*sql.Tx) error) error {
	var err error
	delay := runtimeRegistryTxRetryBase
	for attempt := 1; attempt <= runtimeRegistryTxRetryAttempts; attempt++ {
		err = s.withTx(ctx, fn)
		if err == nil || !sqliteutil.IsLockContention(err) || attempt == runtimeRegistryTxRetryAttempts {
			return err
		}
		// Jitter the wait. Without it every loser of one collision sleeps the
		// same amount and they collide again on the next attempt, so a burst of
		// N writers can exhaust the whole budget re-colliding in lockstep.
		timer := time.NewTimer(delay + time.Duration(mathrand.Int64N(int64(delay)+1)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay *= 2
		if delay > runtimeRegistryTxRetryMax {
			delay = runtimeRegistryTxRetryMax
		}
	}
	return err
}

// buildDSN opens the registry for writing.
//
// _txlock=immediate is load-bearing. Every transaction in this store reads
// before it writes, and a deferred transaction upgrades that read snapshot to a
// write mid-flight. In WAL mode a concurrent commit turns that upgrade into
// SQLITE_BUSY_SNAPSHOT (extended code 517), and SQLite deliberately does not
// run the busy handler for it, so busy_timeout below never applied and the
// loser failed outright. Taking the reserved lock at BEGIN puts the wait back
// under busy_timeout. This costs nothing inside a process, because
// SetMaxOpenConns(1) already serializes transactions on one connection; it only
// changes how separate processes queue, which is where the contention was.
func buildDSN(path string) string {
	return "file:" + url.PathEscape(path) + "?_txlock=immediate&_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)"
}

func buildReadOnlyDSN(path string) string {
	if _, err := os.Stat(path + "-wal"); err != nil {
		return "file:" + url.PathEscape(path) + "?mode=ro&immutable=1&_pragma=foreign_keys(ON)&_pragma=query_only(ON)&_pragma=busy_timeout(10000)&_pragma=temp_store(MEMORY)"
	}
	// A WAL-backed registry still needs SQLite's shared-memory locking. The
	// nolock URI flag makes modernc unable to open a live WAL database and
	// produces SQLITE_CANTOPEN, so keep the connection read-only while allowing
	// SQLite to coordinate with the writer.
	return "file:" + url.PathEscape(path) + "?mode=ro&_pragma=foreign_keys(ON)&_pragma=query_only(ON)&_pragma=busy_timeout(10000)&_pragma=temp_store(MEMORY)"
}

func newID(prefix string) string {
	var b [16]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

func isUniqueConstraint(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "constraint failed") || strings.Contains(msg, "UNIQUE constraint failed")
}

func optionalInt64Value(v *int64) any { return sqliteutil.OptionalValue(v) }

func optionalBoolValue(v *bool) any { return sqliteutil.OptionalValue(v) }

func nullableString(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

var (
	formatTime         = storagetime.FormatUTC
	formatOptionalTime = storagetime.FormatOptionalUTC
)

func ptrInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func ptrInt64(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	i := v.Int64
	return &i
}

func ptrBool(v sql.NullBool) *bool {
	if !v.Valid {
		return nil
	}
	b := v.Bool
	return &b
}

func mapRowErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
