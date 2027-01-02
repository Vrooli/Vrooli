package audits

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/workgate"

	"github.com/vrooli/api-core/schedule"
)

// Service is the application surface the audits handler depends on.
//
// RunSnapshotAudit is ASYNCHRONOUS (mirroring restores): it validates
// synchronously (so a bad request still gets an immediate error), persists a
// non-terminal record, schedules the heavy restore+capture+walk on a background
// worker bound to the server-lifetime context, and returns the record in its
// current state. The request RPC therefore returns in milliseconds — a client
// disconnect cannot sever an in-flight audit. Callers poll GetAudit for the
// terminal status.
type Service interface {
	// RunSnapshotAudit schedules a generic audit of a snapshot: restore to
	// scratch, capture live to scratch (read-only on live), walk both, and
	// compare by generic signals only. Returns the record (non-terminal in
	// production). Never modifies live data.
	RunSnapshotAudit(ctx context.Context, targetID, destinationID, snapshotID string, includeContentHash, includeSQLiteCheck bool) (Audit, error)
	// GetAudit returns a single audit record by id.
	GetAudit(ctx context.Context, id string) (Audit, error)
	// ListAudits returns records newest-first, optionally filtered by target.
	ListAudits(ctx context.Context, targetID string, limit int) ([]Audit, error)
	// Reconcile closes any audit left non-terminal by a crash/restart as failed
	// (fail-not-resume, mirroring restores). Called once at startup.
	Reconcile(ctx context.Context) error
	// Shutdown drains the background executor, bounded by ctx.
	Shutdown(ctx context.Context) error
}

// Deps bundles the seams the audit service orchestrates.
type Deps struct {
	Work         *workgate.Gate
	Repo         Repository
	Targets      TargetLookup
	Destinations DestinationLookup
	Engine       engine.KopiaEngine
	Sources      *sources.Registry
	SQLite       SQLiteChecker
	Clock        schedule.Clock
	// ScratchRoot is the base directory scratch restore/capture dirs are created
	// under. Empty uses the OS temp dir.
	ScratchRoot string
	// OpenScratch pins the required volume for both audit materializations.
	OpenScratch func(context.Context, string, bool) (string, func(), error)
	// BaseContext is the server-lifetime context the background workers bind to.
	// Nil uses context.Background(). It must outlive requests.
	BaseContext context.Context
	// Workers is the number of background audit workers. < 1 clamps to 1.
	Workers int
	// Executor overrides the background executor. Nil wires the production
	// AsyncExecutor. Tests inject SyncExecutor for deterministic completion.
	Executor Executor
	// Logger receives background-worker diagnostics. Optional.
	Logger *log.Logger
	// RemoveAll is the cleanup seam for audit scratch directories. It is
	// injectable so cleanup failures remain testable evidence rather than an
	// ignored filesystem side effect.
	RemoveAll func(string) error
	// Disks lets backups go first: an audit starts when no backup uses the disk
	// of its snapshot, and ends without a result when one begins.
	Disks *makeway.Disks
}

const defaultAuditListLimit = 100

var (
	errGaveWay  = errors.New("stopped because a backup needed the drive; that says nothing about the backup, so run the audit again when the drive is free")
	errStopping = errors.New("stopped because Data Backup Manager was restarted; that says nothing about the backup, so run the audit again")
)

type service struct {
	deps     Deps
	executor Executor
}

// NewService constructs the production audit service and starts its background
// executor, bound to s.executeJob so scheduled jobs run the full
// restore+capture+walk+persist lifecycle off the request path.
func NewService(d Deps) Service {
	if d.SQLite == nil {
		d.SQLite = NewSQLiteChecker()
	}
	if d.RemoveAll == nil {
		d.RemoveAll = os.RemoveAll
	}
	s := &service{deps: d}
	exec := d.Executor
	if exec == nil {
		exec = NewAsyncExecutor(d.Workers)
	}
	s.executor = exec
	s.executor.Bind(d.BaseContext, s.executeJob)
	return s
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) logf(format string, args ...any) {
	if s.deps.Logger != nil {
		s.deps.Logger.Printf("audits: "+format, args...)
	}
}

func (s *service) RunSnapshotAudit(ctx context.Context, targetID, destinationID, snapshotID string, includeContentHash, includeSQLiteCheck bool) (Audit, error) {
	work, err := s.deps.Work.Admit(ctx, "snapshot_audit")
	if err != nil {
		return Audit{}, err
	}
	defer work.Abort()
	targetID = strings.TrimSpace(targetID)
	destinationID = strings.TrimSpace(destinationID)
	snapshotID = strings.TrimSpace(snapshotID)
	if targetID == "" {
		return Audit{}, ErrInvalidAudit{Field: "target_id", Reason: "required"}
	}
	if destinationID == "" {
		return Audit{}, ErrInvalidAudit{Field: "destination_id", Reason: "required"}
	}
	if snapshotID == "" {
		return Audit{}, ErrInvalidAudit{Field: "snapshot_id", Reason: "required"}
	}

	now := s.deps.Clock.Now().UTC()
	rec := Audit{
		TargetID:           targetID,
		DestinationID:      destinationID,
		SnapshotID:         snapshotID,
		Status:             AuditRequested,
		IncludeContentHash: includeContentHash,
		IncludeSQLiteCheck: includeSQLiteCheck,
		RequestedAt:        now,
		UpdatedAt:          now,
	}

	// Resolve synchronously so a bad target/destination is reported immediately
	// (recorded as a failed record) rather than failing in the background.
	target, err := s.deps.Targets.TargetForAudit(ctx, targetID)
	if err != nil {
		return s.failSync(ctx, rec, fmt.Sprintf("resolve target: %v", err))
	}
	dest, err := s.deps.Destinations.DestinationForAudit(ctx, destinationID)
	if err != nil {
		return s.failSync(ctx, rec, fmt.Sprintf("resolve destination: %v", err))
	}

	created, err := s.deps.Repo.CreateAudit(ctx, rec)
	if err != nil {
		return Audit{}, fmt.Errorf("create audit: %w", err)
	}
	work.Queue(created.ID)
	s.executor.Submit(AuditJob{work: work, Audit: created, Target: target, DestName: dest.Name, disk: dest.Disk})
	return s.deps.Repo.GetAudit(ctx, created.ID)
}

// executeJob is the background worker body: it drives one requested audit to its
// terminal state. It runs under the executor's server-lifetime context, never
// returns an error (failures are persisted onto the record), and ALWAYS cleans
// up its scratch directories.
func (s *service) executeJob(ctx context.Context, job AuditJob) {
	defer job.work.Done()
	ctx = job.work.Start(ctx)
	if err := s.deps.Disks.Wait(ctx, job.disk); err != nil {
		return // The server stops, and its next start closes the audit.
	}
	id := job.Audit.ID
	rec := job.Audit
	if err := s.deps.Repo.UpdateAuditStatus(ctx, id, AuditStart); err != nil {
		s.logf("audit %s -> running: %v", id, err)
		s.finishFailed(ctx, rec, fmt.Sprintf("could not persist running transition: %v", err))
		return
	}
	if err := rec.TransitionStatus(AuditStart); err != nil {
		s.finishFailed(ctx, rec, err.Error())
		return
	}
	dest, err := s.deps.Destinations.DestinationForAudit(ctx, rec.DestinationID)
	if err != nil || dest.ID != rec.DestinationID || dest.Name != job.DestName {
		if err == nil {
			err = fmt.Errorf("destination identity changed while audit was queued")
		}
		s.finishFailed(ctx, rec, fmt.Sprintf("re-resolve destination before repository use: %v", err))
		return
	}

	scratchBase, release, err := s.scratchBase(ctx)
	if err != nil {
		s.finishFailed(ctx, rec, fmt.Sprintf("scratch root: %v", err))
		return
	}
	defer release()
	if s.deps.OpenScratch == nil {
		if err := os.MkdirAll(scratchBase, 0o755); err != nil {
			s.finishFailed(ctx, rec, fmt.Sprintf("scratch root: %v", err))
			return
		}
	}
	restoreDir, err := os.MkdirTemp(scratchBase, "dbm-audit-restore-"+sanitize(job.Audit.SnapshotID)+"-")
	if err != nil {
		s.finishFailed(ctx, rec, fmt.Sprintf("scratch restore dir: %v", err))
		return
	}
	captureDir, err := os.MkdirTemp(scratchBase, "dbm-audit-live-"+sanitize(job.Audit.TargetID)+"-")
	if err != nil {
		cleanupErr := s.deps.RemoveAll(restoreDir)
		s.finishFailed(ctx, rec, withCleanupError(fmt.Sprintf("scratch capture dir: %v", err), cleanupErr))
		return
	}

	reading, end := s.deps.Disks.Background(ctx, job.disk)
	workErr := func(ctx context.Context) error {
		// 1. Restore the snapshot to scratch — this proves recoverability.
		err := s.withResolvedDestination(ctx, job, func(name string) error {
			if err := s.deps.Engine.SnapshotRestore(ctx, name, job.Audit.SnapshotID, restoreDir); err != nil {
				return err
			}
			rec.Restorable = true
			snaps, err := s.deps.Engine.SnapshotList(ctx, name, "")
			if err == nil {
				rec.SnapshotTime = snapshotTime(snaps, job.Audit.SnapshotID)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("snapshot restore: %w", err)
		}

		opts := walkOptions{includeContentHash: rec.IncludeContentHash, detectSQLite: rec.IncludeSQLiteCheck}
		now := s.deps.Clock.Now().UTC()

		// 2. Walk the restored snapshot artifact.
		snapWalk, err := walkTree(ctx, restoreDir, opts, now)
		if err != nil {
			return fmt.Errorf("walk snapshot: %w", err)
		}
		snapInv := snapWalk.summary
		if rec.IncludeSQLiteCheck {
			snapInv.SQLite = s.checkSQLite(ctx, snapWalk.sqlite)
		}
		rec.Snapshot = &snapInv

		// 3. Capture the live target to scratch (read-only on live).
		capturer, err := s.deps.Sources.Capturer(job.Target.Kind)
		if err != nil {
			return fmt.Errorf("source capturer: %w", err)
		}
		artifact, err := capturer.Capture(ctx, sources.CaptureSpec{Locator: job.Target.Locator, StageDir: captureDir, LeavesOut: job.Target.LeavesOut})
		if err != nil {
			return fmt.Errorf("capture live: %w", err)
		}

		// 4. Walk the freshly captured live artifact.
		liveWalk, err := walkTree(ctx, artifact.Path, opts, s.deps.Clock.Now().UTC())
		if err != nil {
			return fmt.Errorf("walk live: %w", err)
		}
		liveInv := liveWalk.summary
		if rec.IncludeSQLiteCheck {
			liveInv.SQLite = s.checkSQLite(ctx, liveWalk.sqlite)
		}
		rec.Live = &liveInv

		// 5. Compare by generic signals only. Publication waits until scratch
		// cleanup also succeeds so a cleanup failure cannot be hidden by a pass.
		comparison := compareInventories(liveInv, snapInv, rec.SnapshotTime)
		// The checks of the databases end early with ctx, and an answer they
		// could not give is no difference.
		if err := ctx.Err(); err != nil {
			return err
		}
		rec.Comparison = &comparison
		return nil
	}(reading)
	if workErr != nil && makeway.GaveWay(reading) {
		workErr = errGaveWay
		if errors.Is(context.Cause(reading), makeway.ErrStopping) {
			workErr = errStopping
		}
	}
	end()

	cleanupErr := joinCleanupErrors(s.deps.RemoveAll(restoreDir), s.deps.RemoveAll(captureDir))
	if workErr != nil {
		if cleanupErr != nil {
			workErr = fmt.Errorf("%w; scratch cleanup: %v", workErr, cleanupErr)
		}
		s.finishFailed(ctx, rec, workErr.Error())
		return
	}
	if cleanupErr != nil {
		s.finishFailed(ctx, rec, fmt.Sprintf("scratch cleanup: %v", cleanupErr))
		return
	}

	if err := rec.TransitionStatus(AuditComplete); err != nil {
		s.finishFailed(ctx, rec, err.Error())
		return
	}
	rec.FinishedAt = s.deps.Clock.Now().UTC()
	if err := s.deps.Repo.FinishAudit(ctx, rec, AuditComplete); err != nil {
		s.logf("finish audit %s: %v", id, err)
	}
}

// checkSQLite runs the read-only SQLite checker over each discovered candidate.
func (s *service) checkSQLite(ctx context.Context, candidates []sqliteCandidate) []SqliteInventory {
	if len(candidates) == 0 {
		return nil
	}
	out := make([]SqliteInventory, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, s.deps.SQLite.Check(ctx, c.Abs, c.Rel))
	}
	return out
}

// snapshotTime resolves a snapshot's start time from the engine's snapshot list
// (best-effort; zero when unknown). It powers the drift interpretation.
func snapshotTime(snaps []engine.Snapshot, snapshotID string) time.Time {
	for _, sn := range snaps {
		if sn.ID == snapshotID {
			if t, err := time.Parse(time.RFC3339, sn.StartTime); err == nil {
				return t.UTC()
			}
			if t, err := time.Parse(time.RFC3339Nano, sn.StartTime); err == nil {
				return t.UTC()
			}
			return time.Time{}
		}
	}
	return time.Time{}
}

func (s *service) withResolvedDestination(ctx context.Context, job AuditJob, use func(string) error) error {
	return s.deps.Destinations.WithResolvedDestinationForRead(ctx, job.Audit.DestinationID, func(current DestinationForAudit) error {
		if current.ID != job.Audit.DestinationID || current.Name != job.DestName {
			return fmt.Errorf("destination identity changed before repository use")
		}
		return use(current.Name)
	})
}

// finishFailed persists a terminal failed audit, keeping whatever partial
// evidence (restorable, snapshot inventory) was already gathered.
func (s *service) finishFailed(ctx context.Context, rec Audit, errMsg string) {
	if err := rec.TransitionStatus(AuditFail); err != nil {
		s.logf("audit %s failed transition: %v", rec.ID, err)
		return
	}
	rec.Error = errMsg
	rec.FinishedAt = s.deps.Clock.Now().UTC()
	if err := s.deps.Repo.FinishAudit(ctx, rec, AuditFail); err != nil {
		s.logf("finish failed audit %s: %v", rec.ID, err)
	}
}

// failSync records a synchronously-failed audit (bad target/destination) and
// persists it. If persistence fails, returns the persistence error.
func (s *service) failSync(ctx context.Context, rec Audit, errMsg string) (Audit, error) {
	if err := rec.TransitionStatus(AuditFail); err != nil {
		return Audit{}, fmt.Errorf("transition synchronous audit failure: %w", err)
	}
	rec.Error = errMsg
	rec.FinishedAt = s.deps.Clock.Now().UTC()
	saved, persistErr := s.deps.Repo.CreateAudit(ctx, rec)
	if persistErr != nil {
		return Audit{}, fmt.Errorf("persist failed audit: %w (original: %s)", persistErr, errMsg)
	}
	return saved, nil
}

func (s *service) scratchBase(ctx context.Context) (string, func(), error) {
	if s.deps.OpenScratch != nil {
		return s.deps.OpenScratch(ctx, "audit", true)
	}
	if s.deps.ScratchRoot != "" {
		return s.deps.ScratchRoot, func() {}, nil
	}
	return os.TempDir(), func() {}, nil
}

func withCleanupError(operation string, cleanupErr error) string {
	if cleanupErr == nil {
		return operation
	}
	return fmt.Sprintf("%s; scratch cleanup: %v", operation, cleanupErr)
}

func joinCleanupErrors(errs ...error) error {
	var messages []string
	for _, err := range errs {
		if err != nil {
			messages = append(messages, err.Error())
		}
	}
	if len(messages) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(messages, "; "))
}

// Reconcile closes any audit left non-terminal by a crash/restart, fail-not-
// resume (matching restores): each orphan is marked failed with a
// reconciliation reason — never silently resumed.
func (s *service) Reconcile(ctx context.Context) error {
	orphans, err := s.deps.Repo.ListNonTerminalAudits(ctx)
	if err != nil {
		return fmt.Errorf("reconcile: list non-terminal audits: %w", err)
	}
	const reason = "reconciled: process restarted while audit was in-flight"
	for _, a := range orphans {
		if err := a.TransitionStatus(AuditFail); err != nil {
			s.logf("reconcile audit %s transition: %v", a.ID, err)
			continue
		}
		a.Error = reason
		a.FinishedAt = s.deps.Clock.Now().UTC()
		if err := s.deps.Repo.FinishAudit(ctx, a, AuditFail); err != nil {
			s.logf("reconcile audit %s: %v", a.ID, err)
		}
	}
	if len(orphans) > 0 {
		s.logf("reconciled %d orphaned non-terminal audit(s) to failed", len(orphans))
	}
	return nil
}

// Shutdown drains the background executor, bounded by ctx.
func (s *service) Shutdown(ctx context.Context) error {
	return s.executor.Shutdown(ctx)
}

func (s *service) GetAudit(ctx context.Context, id string) (Audit, error) {
	return s.deps.Repo.GetAudit(ctx, id)
}

func (s *service) ListAudits(ctx context.Context, targetID string, limit int) ([]Audit, error) {
	if limit <= 0 {
		limit = defaultAuditListLimit
	}
	return s.deps.Repo.ListAudits(ctx, strings.TrimSpace(targetID), limit)
}

// sanitize keeps path fragments filesystem-safe.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, s)
}
