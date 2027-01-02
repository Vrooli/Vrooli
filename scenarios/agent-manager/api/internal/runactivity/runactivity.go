// Package runactivity mirrors scheduled agent batches as machine activity
// (api-core machineactivity), so a person's planner can show when the machine
// is running unattended agent work.
//
// It reads the durable runs table on an interval instead of hooking every
// run write: run status changes through many repository operations (create,
// task attempts, continuation, cancellation, reconciliation, imports), and a
// read of the stored record sees all of them without touching the run
// lifecycle. Publishing is best effort and never affects a run.
package runactivity

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/api-core/machineactivity"

	"agent-manager/internal/domain"
)

const (
	// Source is the publishing scenario.
	Source = "agent-manager"
	// ObjectType names an Agent Manager run in the activity contract.
	ObjectType = "agent_run"
	// DefaultInterval bounds how stale the planner view of a batch can be.
	DefaultInterval = 30 * time.Second
	// DefaultLookback re-reads recently created batches so a finish is seen
	// even across an Agent Manager restart.
	DefaultLookback = 48 * time.Hour
)

// Reader is the read surface over the Agent Manager database.
type Reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Publisher is the machineactivity publisher surface.
type Publisher interface {
	Publish(machineactivity.Activity)
}

// Reporter publishes scheduled runs whose visible facts changed.
type Reporter struct {
	DB        Reader
	Publisher Publisher
	Interval  time.Duration
	Lookback  time.Duration
	Now       func() time.Time
	Logf      func(string, ...any)

	mu   sync.Mutex
	seen map[string]published
}

type published struct {
	facts    string
	sequence int64
}

// NewReporter reads db and publishes through publisher with the defaults.
func NewReporter(db Reader, publisher Publisher) *Reporter {
	return &Reporter{DB: db, Publisher: publisher, Interval: DefaultInterval, Lookback: DefaultLookback, Now: time.Now, Logf: log.Printf}
}

// Start syncs now and then on every interval until ctx ends.
func (r *Reporter) Start(ctx context.Context) {
	if r == nil || r.DB == nil || r.Publisher == nil {
		return
	}
	interval := r.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := r.Sync(ctx); err != nil && ctx.Err() == nil && r.Logf != nil {
			r.Logf("agent batch activity sync deferred: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// scheduledRuns selects scheduled runs created inside the lookback window and
// every scheduled run still in flight. Both terms are indexed (created_at,
// status); created_at is compared by civil date because stored instants mix
// RFC 3339 and SQLite datetime text.
const scheduledRuns = `SELECT id,COALESCE(label,''),COALESCE(workload_key,''),COALESCE(status,''),
	COALESCE(created_at,''),COALESCE(started_at,''),COALESCE(ended_at,''),COALESCE(updated_at,'')
	FROM runs WHERE workload_kind=? AND (created_at>=? OR status IN (?,?,?,?,?))`

// Run is the stored record the reporter reads.
type Run struct {
	ID, Label, WorkloadKey, Status           string
	CreatedAt, StartedAt, EndedAt, UpdatedAt string
}

// Sync publishes every scheduled run whose visible facts changed since the
// last publish by this process.
func (r *Reporter) Sync(ctx context.Context) error {
	now := r.now()
	since := now.Add(-r.lookback()).Format("2006-01-02")
	rows, err := r.DB.QueryContext(ctx, scheduledRuns, string(domain.WorkloadKindScheduled), since,
		string(domain.RunStatusPending), string(domain.RunStatusStarting), string(domain.RunStatusRunning),
		string(domain.RunStatusNeedsReview), string(domain.RunStatusParked))
	if err != nil {
		return err
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		var run Run
		if err := rows.Scan(&run.ID, &run.Label, &run.WorkloadKey, &run.Status, &run.CreatedAt, &run.StartedAt, &run.EndedAt, &run.UpdatedAt); err != nil {
			return err
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, run := range runs {
		r.observe(run, now)
	}
	return nil
}

func (r *Reporter) observe(run Run, now time.Time) {
	updated, ok := parseInstant(run.UpdatedAt)
	if !ok {
		updated = now
	}
	activity, ok := Activity(run, 0, updated)
	if !ok {
		return
	}
	facts := factsKey(activity)
	r.mu.Lock()
	if r.seen == nil {
		r.seen = map[string]published{}
	}
	last, known := r.seen[run.ID]
	if known && last.facts == facts {
		r.mu.Unlock()
		return
	}
	activity.Sequence = max(machineactivity.SequenceAt(updated), last.sequence+1)
	r.seen[run.ID] = published{facts: facts, sequence: activity.Sequence}
	r.prune(now)
	r.mu.Unlock()
	r.Publisher.Publish(activity)
}

// prune forgets finished runs older than the lookback; mu is held.
func (r *Reporter) prune(now time.Time) {
	cutoff := machineactivity.SequenceAt(now.Add(-2 * r.lookback()))
	for id, entry := range r.seen {
		if entry.sequence < cutoff {
			delete(r.seen, id)
		}
	}
}

func (r *Reporter) lookback() time.Duration {
	if r.Lookback > 0 {
		return r.Lookback
	}
	return DefaultLookback
}

func (r *Reporter) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// Activity maps a stored run. It reports false for a run it cannot place in
// time. The caller sets Sequence.
func Activity(run Run, sequence int64, observed time.Time) (machineactivity.Activity, bool) {
	state, detail := stateOf(domain.RunStatus(run.Status))
	created, hasCreated := parseInstant(run.CreatedAt)
	started, hasStarted := parseInstant(run.StartedAt)
	ended, hasEnded := parseInstant(run.EndedAt)
	planned := created
	if hasStarted && (!hasCreated || started.Before(created)) {
		// Imported batches are recorded after they start.
		planned = started
	}
	if !hasCreated && !hasStarted {
		return machineactivity.Activity{}, false
	}
	facts := machineactivity.Facts{Category: machineactivity.CategoryAgentBatch, State: state, Detail: detail, PlannedStart: &planned}
	if state != machineactivity.StateQueued {
		begin := planned
		if hasStarted {
			begin = started
		}
		facts.ActualStart = &begin
	}
	if state.Finished() {
		end := observed.UTC()
		if hasEnded {
			end = ended
		}
		if facts.ActualStart != nil && end.Before(*facts.ActualStart) {
			end = *facts.ActualStart
		}
		facts.ActualEnd = &end
	}
	return machineactivity.Activity{SchemaVersion: machineactivity.SchemaVersion, JobID: run.ID, ObjectType: ObjectType,
		Title: title(run), Facts: facts, OwnerRoute: "/runs/" + run.ID, Sequence: sequence, ObservedAt: observed.UTC()}, true
}

func stateOf(status domain.RunStatus) (machineactivity.State, string) {
	switch status {
	case domain.RunStatusPending, domain.RunStatusStarting:
		return machineactivity.StateQueued, ""
	case domain.RunStatusRunning:
		return machineactivity.StateRunning, ""
	case domain.RunStatusParked:
		return machineactivity.StateRunning, "Paused"
	case domain.RunStatusNeedsReview:
		return machineactivity.StateDone, "Needs review"
	case domain.RunStatusComplete:
		return machineactivity.StateDone, ""
	case domain.RunStatusCancelled:
		return machineactivity.StateCanceled, ""
	case domain.RunStatusUnknown:
		return machineactivity.StateFailed, "Outcome unknown"
	default:
		return machineactivity.StateFailed, ""
	}
}

func factsKey(a machineactivity.Activity) string {
	stamp := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.UTC().Format(time.RFC3339Nano)
	}
	return strings.Join([]string{a.Title, string(a.State), a.Detail, stamp(a.PlannedStart), stamp(a.ActualStart), stamp(a.ActualEnd)}, "\x00")
}

func title(run Run) string {
	value := strings.Join(strings.Fields(run.Label), " ")
	if value == "" {
		value = "Agent batch " + strings.Join(strings.Fields(run.WorkloadKey), " ")
	}
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 140 {
		value = strings.TrimRightFunc(string([]rune(value)[:139]), unicode.IsSpace) + "…"
	}
	return value
}

// parseInstant reads the instant formats the runs table holds.
func parseInstant(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
