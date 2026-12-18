// Package sqlitemaintenance returns reusable SQLite pages to the filesystem.
// Each database owner decides which rows to retain and whether a legacy
// database can safely undergo a full VACUUM.
package sqlitemaintenance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"time"

	"github.com/vrooli/api-core/retention/internal/sqlite"
)

// Handle pins a connection on the caller's normal routing path.
type Handle interface {
	Conn(context.Context) (*sql.Conn, error)
}

// Policy bounds an incremental maintenance pass. Zero FreeFloorBytes keeps no
// reusable pages. A zero Policy selects DefaultPolicy.
type Policy struct {
	FreeTriggerBytes int64
	FreeFloorBytes   int64
	BatchPages       int64
	TickBudget       time.Duration
	SpaceMarginBytes int64
}

func DefaultPolicy() Policy {
	return Policy{
		FreeTriggerBytes: 64 << 20,
		FreeFloorBytes:   16 << 20,
		BatchPages:       DefaultBatchPages,
		TickBudget:       5 * time.Second,
		SpaceMarginBytes: 1 << 30,
	}
}

type Options struct {
	Policy Policy
	// AllowConversion authorizes VACUUM of a legacy database. VACUUM may
	// renumber implicit rowids, so the owner must verify that a rewrite is safe.
	AllowConversion bool
	// ForceConversion overrides the free-page trigger for an explicit owner
	// transition. It also requires AllowConversion.
	ForceConversion bool
	// ConversionBudget bounds the explicitly authorized rewrite. It defaults to
	// two minutes and is always subject to the caller's context.
	ConversionBudget time.Duration
	FreeSpace        func(dir string) (int64, error)
	TempDir          func() string
	Logger           *slog.Logger
}

// DeferredLegacyConversion identifies a legacy file that needs an
// owner-authorized conversion before free pages can be reclaimed.
const DeferredLegacyConversion = "owner must authorize legacy auto-vacuum conversion"

// Stats separates logical SQLite page counts from on-disk file lengths.
type Stats struct {
	Path          string `json:"path"`
	AutoVacuum    string `json:"auto_vacuum"`
	PageSize      int64  `json:"page_size"`
	PageCount     int64  `json:"page_count"`
	FreePages     int64  `json:"free_pages"`
	FreeBytes     int64  `json:"free_bytes"`
	LiveBytes     int64  `json:"live_bytes"`
	DatabaseBytes int64  `json:"database_bytes"`
	WALBytes      int64  `json:"wal_bytes"`
}

type Result struct {
	Before    Stats `json:"before"`
	After     Stats `json:"after"`
	Converted bool  `json:"converted"`
	// ReturnedPages is the reduction in SQLite's logical page count.
	ReturnedPages int64 `json:"returned_pages"`
	// ReclaimedBytes is the observed decrease in combined database and WAL
	// lengths. Concurrent writes can reduce or eliminate the measured decrease.
	ReclaimedBytes int64  `json:"reclaimed_bytes"`
	Deferred       string `json:"deferred,omitempty"`
}

// Measure reads SQLite's page accounting and the main and WAL file lengths.
func Measure(ctx context.Context, db Handle) (Stats, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return Stats{}, fmt.Errorf("pin measurement connection: %w", err)
	}
	defer conn.Close()
	return measure(ctx, conn)
}

func measure(ctx context.Context, conn *sql.Conn) (Stats, error) {
	var st Stats
	var mode int64
	err := conn.QueryRowContext(ctx, `
		SELECT d.file, s.page_size, p.page_count, f.freelist_count, a.auto_vacuum
		FROM pragma_database_list() AS d
		CROSS JOIN pragma_page_size() AS s
		CROSS JOIN pragma_page_count() AS p
		CROSS JOIN pragma_freelist_count() AS f
		CROSS JOIN pragma_auto_vacuum() AS a
		WHERE d.name = 'main'`).Scan(&st.Path, &st.PageSize, &st.PageCount, &st.FreePages, &mode)
	if err != nil {
		return Stats{}, fmt.Errorf("read SQLite page accounting: %w", err)
	}
	switch mode {
	case 0:
		st.AutoVacuum = "none"
	case 1:
		st.AutoVacuum = "full"
	case 2:
		st.AutoVacuum = "incremental"
	default:
		return Stats{}, fmt.Errorf("unknown SQLite auto_vacuum mode %d", mode)
	}
	st.FreeBytes = st.FreePages * st.PageSize
	st.LiveBytes = max(st.PageCount-st.FreePages, 0) * st.PageSize
	if st.Path != "" {
		st.DatabaseBytes, err = fileBytes(st.Path)
		if err != nil {
			return Stats{}, err
		}
		st.WALBytes, err = fileBytes(st.Path + "-wal")
		if err != nil {
			return Stats{}, err
		}
	}
	return st, nil
}

func fileBytes(path string) (int64, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("stat SQLite file %s: %w", path, err)
	}
	return info.Size(), nil
}

// Maintain runs a bounded pass, deferring when SQLite readers or writers hold
// the required locks. The result distinguishes physical reclamation from
// logical changes awaiting a later WAL checkpoint.
func Maintain(ctx context.Context, db Handle, opts Options) (result Result, err error) {
	if opts.Policy == (Policy{}) {
		opts.Policy = DefaultPolicy()
	}
	p := opts.Policy
	if p.FreeFloorBytes < 0 || p.FreeTriggerBytes < p.FreeFloorBytes ||
		p.BatchPages <= 0 || p.BatchPages > math.MaxInt32 || p.TickBudget <= 0 ||
		p.SpaceMarginBytes < 0 || opts.ConversionBudget < 0 {
		return Result{}, fmt.Errorf("invalid SQLite maintenance policy: %+v", p)
	}
	if opts.ForceConversion && !opts.AllowConversion {
		return Result{}, errors.New("force SQLite conversion requires owner authorization")
	}
	if opts.ConversionBudget == 0 {
		opts.ConversionBudget = 2 * time.Minute
	}

	tick, cancel := context.WithTimeout(ctx, p.TickBudget)
	defer cancel()
	conn, err := db.Conn(tick)
	if err != nil {
		return finish(ctx, tick, result, fmt.Errorf("pin maintenance connection: %w", err))
	}
	defer conn.Close()

	// SQLite's configured busy handler can sleep past the Go deadline. Use
	// fail-fast locking on this pinned connection and restore the pool setting.
	var busyMS int
	if err := conn.QueryRowContext(tick, "PRAGMA busy_timeout").Scan(&busyMS); err != nil {
		return finish(ctx, tick, result, fmt.Errorf("read busy timeout: %w", err))
	}
	if busyMS != 0 {
		// Install restoration before changing the setting. A statement can
		// take effect even when cancellation masks its driver result.
		defer func() {
			err = errors.Join(err, restorePragma(ctx, conn, "busy_timeout", busyMS))
		}()
		if _, err := conn.ExecContext(tick, "PRAGMA busy_timeout = 0"); err != nil {
			return finish(ctx, tick, result, fmt.Errorf("disable lock waiting: %w", err))
		}
	}

	before, err := measure(tick, conn)
	if err != nil {
		return finish(ctx, tick, result, err)
	}
	result.Before, result.After = before, before
	if before.Path == "" {
		return result, nil
	}

	drain := before.FreeBytes > p.FreeTriggerBytes
	convert := (drain || opts.ForceConversion) && before.AutoVacuum == "none" && opts.AllowConversion
	if drain && before.AutoVacuum == "none" && !convert {
		result.Deferred = DeferredLegacyConversion
	}
	drain = drain && before.AutoVacuum == "incremental"

	// A previous pass can leave committed page moves behind an active WAL
	// reader. Retry the checkpoint even if the freelist is now below the trigger.
	pendingWAL := before.WALBytes > 0 &&
		(before.WALBytes > p.FreeTriggerBytes || before.DatabaseBytes > before.PageCount*before.PageSize)
	if !drain && !convert && !pendingWAL {
		return result, nil
	}

	pass := tick
	if convert {
		var cancelConversion context.CancelFunc
		pass, cancelConversion = context.WithTimeout(ctx, opts.ConversionBudget)
		defer cancelConversion()
	}

	// Clear old frames before writing more. This also catches pinned readers
	// and releases existing WAL space for a subsequent rewrite.
	discardConnection, err := maintain(pass, conn, before, drain, convert, opts, &result)
	if discardConnection {
		// A failed rewrite can leave a pending per-connection PRAGMA setting.
		// Measure any committed progress before returning the connection.
		defer discard(conn)
	}

	// Sample committed progress even when the work deadline expired. Returning
	// stale sizes here would report a successful VACUUM as a zero-byte no-op.
	// A cancelled caller can retry measurement with its next pass.
	if ctx.Err() == nil {
		sample, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		after, measureErr := measure(sample, conn)
		if measureErr == nil {
			result.After = after
			result.Converted = result.Converted || convert && after.AutoVacuum == "incremental"
			result.ReturnedPages = max(before.PageCount-after.PageCount, 0)
			result.ReclaimedBytes = max(before.DatabaseBytes+before.WALBytes-after.DatabaseBytes-after.WALBytes, 0)
		}
		if measureErr != nil {
			result, err = finish(ctx, pass, result, err)
			result, measureErr = finish(ctx, sample, result, measureErr)
			return result, errors.Join(err, measureErr)
		}
	}
	return finish(ctx, pass, result, err)
}

func maintain(ctx context.Context, conn *sql.Conn, before Stats, drain, convert bool, opts Options, result *Result) (discardConnection bool, err error) {
	if before.WALBytes > 0 {
		if err := sqlite.Checkpoint(ctx, conn); err != nil {
			return false, err
		}
	}
	if convert {
		discardConnection, err = rewrite(ctx, conn, opts, result)
		if err != nil || !result.Converted {
			return discardConnection, err
		}
	}
	if drain {
		if err := vacuumTo(ctx, conn, before, opts.Policy); err != nil {
			return false, err
		}
	}
	if convert || drain {
		return false, sqlite.Checkpoint(ctx, conn)
	}
	return false, nil
}

func vacuumTo(ctx context.Context, conn *sql.Conn, before Stats, p Policy) error {
	floor := p.FreeFloorBytes / before.PageSize
	if p.FreeFloorBytes%before.PageSize != 0 {
		floor++
	}
	free := before.FreePages
	for free > floor {
		remaining, changed, err := vacuumAboveFloor(ctx, conn, floor, p.BatchPages)
		if err != nil {
			return err
		}
		if !changed {
			break
		}
		free = remaining
	}
	return nil
}

func vacuumAboveFloor(ctx context.Context, conn *sql.Conn, floor, batch int64) (int64, bool, error) {
	// Read the freelist and vacuum against the same transaction snapshot.
	// An unrelated writer may otherwise consume the reserved pages between
	// the floor calculation and the vacuum statement.
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("begin incremental vacuum batch: %w", err)
	}
	defer tx.Rollback()
	var free int64
	if err := tx.QueryRowContext(ctx, "PRAGMA main.freelist_count").Scan(&free); err != nil {
		return 0, false, fmt.Errorf("read freelist before incremental vacuum: %w", err)
	}
	if free <= floor {
		return free, false, nil
	}
	after, err := vacuumBatch(ctx, tx, min(free-floor, batch))
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
			return 0, false, ctx.Err()
		}
		return 0, false, fmt.Errorf("commit incremental vacuum batch: %w", err)
	}
	return after, after < free, nil
}

func finish(caller, pass context.Context, result Result, err error) (Result, error) {
	switch {
	case err == nil:
	case caller.Err() != nil:
		return result, errors.Join(caller.Err(), err)
	case errors.Is(err, context.DeadlineExceeded) && errors.Is(pass.Err(), context.DeadlineExceeded):
		result.Deferred = "SQLite maintenance time budget exhausted"
	case sqlite.IsBusy(err):
		result.Deferred = err.Error()
	default:
		return result, err
	}
	return result, nil
}
