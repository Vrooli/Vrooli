package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	emdb "experience-manager/internal/database"

	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	"github.com/vrooli/api-core/storage"
)

// The evidence database predates incremental auto-vacuum, so pages freed by
// evidence retention stay in the file until one full VACUUM rewrites it into
// auto_vacuum=INCREMENTAL mode. After that, retention returns pages online in
// bounded batches and this rewrite is never needed again. The owner performs
// it itself once the retention backlog has drained, inside a quiet window,
// with enough disk for the rewrite, while health keeps answering.

// evidenceCompactionPolicy gates the one-time conversion.
type evidenceCompactionPolicy struct {
	WindowStartHour  int
	WindowEndHour    int
	MinFreeBytes     int64
	MinFreeFraction  float64
	SpaceMarginBytes int64
	// MaxBacklog is the most superseded candidates the last retention cycle
	// may have reported; rewriting before the backlog drains would copy rows
	// that are about to be deleted.
	MaxBacklog int
}

func defaultEvidenceCompactionPolicy() evidenceCompactionPolicy {
	return evidenceCompactionPolicy{WindowStartHour: 2, WindowEndHour: 5, MinFreeBytes: 1 << 30, MinFreeFraction: 0.20, SpaceMarginBytes: 4 << 30, MaxBacklog: 1000}
}

type dbFootprint struct {
	PageSize      int64 `json:"page_size"`
	PageCount     int64 `json:"page_count"`
	FreelistCount int64 `json:"freelist_count"`
	AutoVacuum    int64 `json:"auto_vacuum"`
	FileBytes     int64 `json:"file_bytes"`
	WALBytes      int64 `json:"wal_bytes"`
}

func (f dbFootprint) freeBytes() int64 { return f.FreelistCount * f.PageSize }
func (f dbFootprint) liveBytes() int64 { return (f.PageCount - f.FreelistCount) * f.PageSize }

type evidenceCompactionReceipt struct {
	DecidedAt      time.Time    `json:"decided_at"`
	Decision       string       `json:"decision"`
	Reason         string       `json:"reason"`
	Before         dbFootprint  `json:"before"`
	After          *dbFootprint `json:"after,omitempty"`
	ReclaimedBytes int64        `json:"reclaimed_bytes,omitempty"`
	FreeDiskBytes  uint64       `json:"free_disk_bytes,omitempty"`
	NeedDiskBytes  int64        `json:"need_disk_bytes,omitempty"`
	DurationMillis int64        `json:"duration_millis,omitempty"`
	Error          string       `json:"error,omitempty"`
}

const (
	compactionNotNeeded = "not_needed"
	compactionDeferred  = "deferred"
	compactionPerformed = "performed"
	compactionFailed    = "failed"
)

// evidenceCompactor owns the conversion. Its mutex is shared with the
// retention cycle so the two never run together.
type evidenceCompactor struct {
	db          func() *sql.DB
	path        string
	policy      evidenceCompactionPolicy
	now         func() time.Time
	freeSpace   func(dir string) (uint64, error)
	receiptPath string

	run    *sync.Mutex
	active atomic.Bool

	mu          sync.Mutex
	lastBacklog int
	backlogSeen bool
}

// recordRetention feeds the drained-backlog gate from each retention cycle.
func (c *evidenceCompactor) recordRetention(candidates int, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.backlogSeen = false
		return
	}
	c.lastBacklog, c.backlogSeen = candidates, true
}

// Active reports whether the conversion VACUUM is running.
func (c *evidenceCompactor) Active() bool { return c != nil && c.active.Load() }

func compactionFootprint(stats sqlitemaintenance.Stats) dbFootprint {
	var mode int64
	switch stats.AutoVacuum {
	case "incremental":
		mode = 2
	case "full":
		mode = 1
	}
	return dbFootprint{
		PageSize: stats.PageSize, PageCount: stats.PageCount, FreelistCount: stats.FreePages,
		AutoVacuum: mode, FileBytes: stats.DatabaseBytes, WALBytes: stats.WALBytes,
	}
}

// MaybeCompact evaluates every gate and performs the conversion when all hold.
// Outcomes of attempted maintenance are persisted, including blocked checkpoints.
func (c *evidenceCompactor) MaybeCompact(ctx context.Context) (evidenceCompactionReceipt, error) {
	now := c.now()
	receipt := evidenceCompactionReceipt{DecidedAt: now.UTC()}
	db := c.db()
	if db == nil {
		return receipt, errors.New("database pool is closed")
	}
	stats, err := sqlitemaintenance.Measure(ctx, db)
	if err != nil {
		return receipt, err
	}
	before := compactionFootprint(stats)
	receipt.Before = before

	c.mu.Lock()
	backlog, seen := c.lastBacklog, c.backlogSeen
	c.mu.Unlock()
	free := before.freeBytes()
	switch {
	case before.AutoVacuum == 2:
		receipt.Decision, receipt.Reason = compactionNotNeeded, "already incremental; retention returns free pages online"
		return receipt, nil
	case !seen:
		receipt.Decision, receipt.Reason = compactionDeferred, "no successful retention cycle yet; backlog unknown"
		return receipt, nil
	case backlog > c.policy.MaxBacklog:
		receipt.Decision, receipt.Reason = compactionDeferred, fmt.Sprintf("retention backlog %d candidates exceeds %d; wait for it to drain", backlog, c.policy.MaxBacklog)
		return receipt, nil
	case free < c.policy.MinFreeBytes || float64(free) < c.policy.MinFreeFraction*float64(before.PageCount*before.PageSize):
		receipt.Decision, receipt.Reason = compactionDeferred, fmt.Sprintf("only %d free bytes; below the rewrite threshold", free)
		return receipt, nil
	case !hourInWindow(now.Hour(), c.policy.WindowStartHour, c.policy.WindowEndHour):
		receipt.Decision, receipt.Reason = compactionDeferred, fmt.Sprintf("outside the quiet window %02d:00-%02d:00", c.policy.WindowStartHour, c.policy.WindowEndHour)
		return receipt, nil
	}
	// VACUUM writes a temp copy of the live pages (temp_store=FILE) and
	// passes the rewritten database through the WAL.
	need := 2*before.liveBytes() + before.WALBytes + c.policy.SpaceMarginBytes
	receipt.NeedDiskBytes = need
	diskFree, err := c.freeSpace(filepath.Dir(c.path))
	if err != nil {
		receipt.Decision, receipt.Reason = compactionDeferred, "cannot measure free disk: "+err.Error()
		return receipt, nil
	}
	receipt.FreeDiskBytes = diskFree
	if int64(diskFree) < need {
		receipt.Decision, receipt.Reason = compactionDeferred, fmt.Sprintf("insufficient disk: %d free, need %d", diskFree, need)
		return receipt, nil
	}

	if !c.run.TryLock() {
		receipt.Decision, receipt.Reason = compactionDeferred, "evidence retention is running"
		return receipt, nil
	}
	defer c.run.Unlock()

	start := c.now()
	policy := sqlitemaintenance.DefaultPolicy()
	policy.SpaceMarginBytes = c.policy.SpaceMarginBytes
	opts := sqlitemaintenance.Options{
		Policy: policy, AllowConversion: true, ForceConversion: true,
		FreeSpace: func(dir string) (int64, error) {
			free, err := c.freeSpace(dir)
			return int64(min(free, math.MaxInt64)), err
		},
	}
	c.active.Store(true)
	defer c.active.Store(false)
	result, err := sqlitemaintenance.Maintain(ctx, db, opts)
	receipt.DurationMillis = c.now().Sub(start).Milliseconds()
	if result.After.Path != "" {
		after := compactionFootprint(result.After)
		receipt.After = &after
	}
	receipt.ReclaimedBytes = result.ReclaimedBytes
	switch {
	case errors.Is(err, sqlitemaintenance.ErrInsufficientSpace):
		receipt.Decision, receipt.Reason = compactionDeferred, err.Error()
		err = nil
	case err != nil:
		receipt.Decision, receipt.Error = compactionFailed, err.Error()
	case result.Deferred != "":
		receipt.Decision, receipt.Reason = compactionDeferred, result.Deferred
	case result.Converted:
		receipt.Decision, receipt.Reason = compactionPerformed, "converted to auto_vacuum=INCREMENTAL"
	default:
		receipt.Decision, receipt.Reason = compactionNotNeeded, "database mode changed before conversion"
	}
	c.persist(receipt)
	return receipt, err
}

func (c *evidenceCompactor) persist(receipt evidenceCompactionReceipt) {
	if c.receiptPath == "" {
		return
	}
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return
	}
	_ = storage.WriteFileAtomic(c.receiptPath, append(data, '\n'), 0o644)
}

func hourInWindow(hour, start, end int) bool {
	if start == end {
		return true
	}
	if start < end {
		return hour >= start && hour < end
	}
	return hour >= start || hour < end
}

func parseCompactionWindow(raw string, p evidenceCompactionPolicy) evidenceCompactionPolicy {
	var start, end int
	if _, err := fmt.Sscanf(raw, "%d-%d", &start, &end); err != nil || start < 0 || start > 23 || end < 0 || end > 23 {
		return p
	}
	p.WindowStartHour, p.WindowEndHour = start, end
	return p
}

// maintenancePinger keeps the health check answering while the owner's
// conversion VACUUM holds the single database connection. Outside that
// window it pings the database as before.
type maintenancePinger struct {
	inner     emdb.Pinger
	compactor *evidenceCompactor
}

func (p maintenancePinger) PingContext(ctx context.Context) error {
	if p.compactor.Active() {
		return nil
	}
	return p.inner.PingContext(ctx)
}
