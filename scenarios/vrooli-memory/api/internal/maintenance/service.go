// Package maintenance owns the in-process projection/import refresh loop.
// It deliberately calls the harness services directly: lifecycle commands are
// supervisor-facing and must never be used as an internal scheduler API.
package maintenance

import (
	"context"
	"errors"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"vrooli-memory/internal/harness"
	"vrooli-memory/internal/ledgerclient"

	"github.com/vrooli/api-core/schedule"

	"github.com/google/uuid"
)

const (
	IntervalEnv     = "VROOLI_MEMORY_MAINTENANCE_INTERVAL"
	DefaultInterval = 6 * time.Hour
	RuntimeTimeout  = 2 * time.Minute

	// CompactLimitEnv bounds how many clusters one scheduled pass compacts.
	// Compaction is the only maintenance step whose cost scales with the
	// backlog rather than with the number of runtimes, so it needs its own
	// bound and its own timeout. Zero disables scheduled compaction.
	CompactLimitEnv     = "VROOLI_MEMORY_MAINTENANCE_COMPACT_LIMIT"
	DefaultCompactLimit = 2
	// Keep admission and restart responsive even when a scheduled run has
	// a large catch-up budget. Source Ledger commits each cluster separately.
	compactRequestLimit = 2
	CompactTimeout      = 30 * time.Minute
)

type (
	Outcome struct {
		Runtime, ImportStatus, ImportError, ProjectionStatus, ProjectionError string
		ProjectionSizeBytes, ProjectionSizeLines                              int64
		ProjectionByteCap, ProjectionLineCap                                  int64
		StartedAt, CompletedAt                                                time.Time
	}
	// Compaction is run-level, not per-runtime: the canopy belongs to the
	// corpus, not to any coding harness that feeds it.
	Compaction struct {
		Status, Error                                    string
		Compacted, FrontierBefore, FrontierAfter, Target int
		Scopes                                           []CompactionScope
	}
	CompactionScope struct {
		Scope                                            string
		Status, Error                                    string
		Compacted, FrontierBefore, FrontierAfter, Target int
	}
	CompactionResult = ledgerclient.CompactionResult
	Run              struct {
		ID                     string
		StartedAt, CompletedAt time.Time
		Outcomes               []Outcome
		Compaction             Compaction
	}
	Store interface {
		Begin(context.Context, Run) error
		PutOutcome(context.Context, string, Outcome) error
		PutCompaction(context.Context, string, Compaction) error
		Complete(context.Context, string, time.Time) error
		Latest(context.Context) (Run, error)
	}
	// Compactor is the forest seam. The maintenance loop never reaches into
	// the forest repository directly.
	Compactor interface {
		ListScopes(context.Context) ([]string, error)
		RunBounded(context.Context, string, int) (CompactionResult, error)
	}
	Importer interface {
		Runtimes() []string
		Import(context.Context, string, bool) (harness.ImportResult, error)
	}
	Projector interface {
		Runtimes() []string
		Project(context.Context, string, bool) (harness.ProjectionResult, error)
	}
	Service struct {
		store                  Store
		importer               Importer
		projector              Projector
		compactor              Compactor
		computeMaintenanceFile string
		clock                  schedule.Clock
		logger                 *log.Logger
		interval               time.Duration
		compactLimit           int
		running                atomic.Bool
	}
)

func NewService(store Store, importer Importer, projector Projector, clk schedule.Clock, interval time.Duration) *Service {
	if clk == nil {
		clk = schedule.System()
	}
	return &Service{store: store, importer: importer, projector: projector, clock: clk, logger: log.Default(), interval: interval, compactLimit: DefaultCompactLimit}
}

// WithLogger routes scheduled maintenance diagnostics through the application logger.
// A nil logger keeps the standard process logger as the default.
func (s *Service) WithLogger(logger *log.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// WithCompaction adds the scheduled compaction step. It is separate from
// NewService so a caller that only refreshes harness stores stays unchanged.
func (s *Service) WithCompaction(compactor Compactor, limit int) *Service {
	s.compactor = compactor
	s.compactLimit = limit
	return s
}

// WithComputeMaintenanceFile binds provider work to the operator's live window.
func (s *Service) WithComputeMaintenanceFile(path string) *Service {
	s.computeMaintenanceFile = path
	return s
}

func (s *Service) computePause() string {
	return schedule.MaintenanceReason(s.computeMaintenanceFile, s.clock.Now())
}

type computePaused string

func (p computePaused) Error() string { return string(p) }

func CompactLimitFromEnv(getenv func(string) (string, bool)) (int, error) {
	raw, ok := getenv(CompactLimitEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return DefaultCompactLimit, nil
	}
	return strconv.Atoi(strings.TrimSpace(raw))
}

func CompactLimitFromOS() (int, error) { return CompactLimitFromEnv(os.LookupEnv) }

func IntervalFromEnv(getenv func(string) (string, bool)) (time.Duration, error) {
	raw, ok := getenv(IntervalEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return DefaultInterval, nil
	}
	if strings.TrimSpace(raw) == "0" {
		return 0, nil
	}
	return time.ParseDuration(raw)
}

func IntervalFromOS() (time.Duration, error) { return IntervalFromEnv(os.LookupEnv) }

func (s *Service) Start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	if s.interval <= 0 {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		run := func() {
			if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
				s.logger.Printf("memory maintenance: %v", err)
			}
		}
		run()
		timer := s.clock.NewTimer(s.interval)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C():
				run()
				timer.Reset(s.interval)
			}
		}
	}()
	return done
}

func (s *Service) RunOnce(ctx context.Context) (bool, error) {
	if !s.running.CompareAndSwap(false, true) {
		return false, nil
	}
	defer s.running.Store(false)

	started := s.clock.Now().UTC()
	run := Run{ID: uuid.NewString(), StartedAt: started}
	if err := s.store.Begin(ctx, run); err != nil {
		return true, err
	}
	runtimes := union(s.importer.Runtimes(), s.projector.Runtimes())
	outcomes := make(map[string]Outcome, len(runtimes))
	for _, runtime := range runtimes {
		outcomes[runtime] = Outcome{Runtime: runtime, ImportStatus: "not_configured", ProjectionStatus: "not_configured", StartedAt: started}
	}
	for _, runtime := range s.importer.Runtimes() {
		o := outcomes[runtime]
		runCtx, cancel := context.WithTimeout(ctx, RuntimeTimeout)
		_, err := s.importer.Import(runCtx, runtime, false)
		cancel()
		if err != nil {
			o.ImportStatus, o.ImportError = "failed", err.Error()
		} else {
			o.ImportStatus = "completed"
		}
		outcomes[runtime] = o
		if err := s.store.PutOutcome(ctx, run.ID, o); err != nil {
			return true, err
		}
	}
	for _, runtime := range s.projector.Runtimes() {
		o := outcomes[runtime]
		runCtx, cancel := context.WithTimeout(ctx, RuntimeTimeout)
		projection, err := s.projector.Project(runCtx, runtime, false)
		cancel()
		o.ProjectionSizeBytes = projection.SizeBytes
		o.ProjectionSizeLines = projection.SizeLines
		o.ProjectionByteCap = projection.ByteCap
		o.ProjectionLineCap = projection.LineCap
		if err != nil {
			o.ProjectionStatus, o.ProjectionError = "failed", err.Error()
		} else {
			o.ProjectionStatus = "completed"
		}
		o.CompletedAt = s.clock.Now().UTC()
		outcomes[runtime] = o
		if err := s.store.PutOutcome(ctx, run.ID, o); err != nil {
			return true, err
		}
	}
	// Compaction runs last. It is the only step whose duration scales with the
	// backlog, so putting it ahead of projection would hold every harness memory
	// file updates behind a long catch-up pass.
	compaction, err := s.compact(ctx, run.ID)
	if err != nil {
		return true, err
	}
	run.Compaction = compaction

	completed := s.clock.Now().UTC()
	for _, runtime := range runtimes {
		o := outcomes[runtime]
		if o.CompletedAt.IsZero() {
			o.CompletedAt = completed
		}
		if err := s.store.PutOutcome(ctx, run.ID, o); err != nil {
			return true, err
		}
	}
	return true, s.store.Complete(ctx, run.ID, completed)
}

// compact runs one bounded pass and records its outcome. A compaction failure
// never fails the maintenance run: import and projection are independent of the
// canopy, and a provider outage must not stop ambient memory from refreshing.
// The error is recorded so a stalled canopy is visible instead of silent.
func (s *Service) compact(ctx context.Context, runID string) (Compaction, error) {
	if s.compactor == nil || s.compactLimit == 0 {
		out := Compaction{Status: "not_configured"}
		return out, s.store.PutCompaction(ctx, runID, out)
	}
	scopes, err := s.compactor.ListScopes(ctx)
	if err != nil {
		out := Compaction{Status: "failed", Error: err.Error()}
		return out, s.store.PutCompaction(ctx, runID, out)
	}
	// Every registered scope, not a named subset: the registry is the list.
	// Restricting this to `team:` silently dropped `agent-memory`, the largest
	// corpus and the only scope with a canopy before team scopes gained one.
	// The pass stays cheap because compaction is a no-op at target — a scope
	// whose frontier is already at or below `frontier_target` performs zero
	// merges and calls no provider, so scopes that need nothing cost nothing.
	ordered := append([]string(nil), scopes...)
	sort.Strings(ordered)
	out := Compaction{Status: "completed", Scopes: make([]CompactionScope, 0, len(ordered))}
	for _, scope := range ordered {
		runCtx, cancel := context.WithTimeout(ctx, CompactTimeout)
		result, runErr := s.compactScope(runCtx, scope)
		cancel()
		item := CompactionScope{
			Scope:          scope,
			Status:         "completed",
			Compacted:      result.CompactedCount,
			FrontierBefore: result.EligibleFrontierBefore,
			FrontierAfter:  result.EligibleFrontierAfter,
			Target:         result.Target,
		}
		var paused computePaused
		if errors.As(runErr, &paused) {
			item.Status, item.Error = "paused", paused.Error()
			out.Status, out.Error = "paused", paused.Error()
		} else if runErr != nil {
			item.Status, item.Error = "failed", runErr.Error()
			out.Status = "failed"
			if out.Error != "" {
				out.Error += "; "
			}
			out.Error += scope + ": " + item.Error
		}
		out.Compacted += item.Compacted
		if item.FrontierBefore > out.FrontierBefore {
			out.FrontierBefore = item.FrontierBefore
		}
		if item.FrontierAfter > out.FrontierAfter {
			out.FrontierAfter = item.FrontierAfter
		}
		if item.Target > out.Target {
			out.Target = item.Target
		}
		out.Scopes = append(out.Scopes, item)
		if paused != "" {
			break
		}
	}
	return out, s.store.PutCompaction(ctx, runID, out)
}

func (s *Service) compactScope(ctx context.Context, scope string) (CompactionResult, error) {
	var result CompactionResult
	for remaining := s.compactLimit; remaining > 0; remaining = s.compactLimit - result.CompactedCount {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if reason := s.computePause(); reason != "" {
			return result, computePaused(reason)
		}
		next, err := s.compactor.RunBounded(ctx, scope, min(remaining, compactRequestLimit))
		if err != nil {
			return result, err
		}
		if result.CompactedCount == 0 {
			result.EligibleFrontierBefore = next.EligibleFrontierBefore
		}
		result.CompactedCount += next.CompactedCount
		result.EligibleFrontierAfter = next.EligibleFrontierAfter
		result.Target = next.Target
		if next.CompactedCount == 0 || next.EligibleFrontierAfter <= next.Target {
			break
		}
	}
	return result, nil
}

func (s *Service) Latest(ctx context.Context) (Run, error) { return s.store.Latest(ctx) }

func union(groups ...[]string) []string {
	seen := map[string]struct{}{}
	for _, group := range groups {
		for _, item := range group {
			seen[item] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for item := range seen {
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
