package workdeps

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

const (
	Pending = "pending"
	Unknown = "unknown"
	Known   = "known"
)

type Edge struct {
	PredecessorID    string
	WaitLabel        string
	Earliest, Latest string
	LagMinutes       int32
}

type Dependency struct {
	Edge
	State      string
	ReleasedAt time.Time
}

type Set struct {
	WorkItemID   string
	Revision     int64
	Dependencies []Dependency
}

type Edit struct {
	WorkItemID, IdempotencyKey string
	ExpectedRevision           int64
	Edges                      []Edge
}

type ErrInvalidGraph struct{ Reason string }

func (e ErrInvalidGraph) Error() string { return e.Reason }

type ErrGraphRevision struct{}

func (ErrGraphRevision) Error() string { return "prerequisites changed; reload before editing" }

type ErrGraphCommandConflict struct{}

func (ErrGraphCommandConflict) Error() string {
	return "the prerequisite command key already has a different request"
}

type Graph map[string][]Dependency

type Readiness struct {
	Blocked    bool
	ReadyAfter time.Time
}

// Release applies an elapsed lag to an exact release instant.
func Release(at time.Time, minutes int32) time.Time {
	return at.UTC().AddDate(0, 0, int(minutes/1440)).Add(time.Duration(minutes%1440) * time.Minute)
}

func (d Dependency) AuthoritativeRelease() (time.Time, string) {
	switch d.State {
	case Known:
		return Release(d.ReleasedAt, d.LagMinutes), ""
	case Pending:
		return time.Time{}, "Finish the prerequisite work before scheduling this task."
	default:
		if d.WaitLabel != "" {
			return time.Time{}, "The expected release for " + d.WaitLabel + " is unknown."
		}
		return time.Time{}, "A prerequisite is unavailable. Review its status before scheduling this task."
	}
}

func AuthoritativeReadiness(dependencies []Dependency) (time.Time, string) {
	var first time.Time
	for _, d := range dependencies {
		at, reason := d.AuthoritativeRelease()
		if reason != "" {
			return time.Time{}, reason
		}
		if at.After(first) {
			first = at
		}
	}
	return first, ""
}

func Read(ctx context.Context, db database.SQLExecutor, id string) ([]Dependency, error) {
	items, err := read(ctx, db, dependenciesFirst, ` WHERE d.work_item_id=?`, id)
	return items[id].dependencies, err
}

func ReadAll(ctx context.Context, db database.SQLExecutor) (Graph, error) {
	items, err := read(ctx, db, dependenciesFirst, "")
	if err != nil {
		return nil, err
	}
	graph := make(Graph, len(items))
	for id, item := range items {
		graph[id] = item.dependencies
	}
	return graph, nil
}

// ReadReadiness returns the restrictions for just the requested work items.
// A missing entry means the task has no start restriction in this projection.
func ReadReadiness(ctx context.Context, db database.SQLExecutor, ids []string) (map[string]Readiness, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	items, err := read(ctx, db, workItemsFirst, ` WHERE w.id IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return nil, err
	}
	result := make(map[string]Readiness)
	for _, id := range ids {
		item, exists := items[id]
		if !exists {
			result[id] = Readiness{Blocked: true}
			continue
		}
		switch item.status {
		case "blocked", "complete", "cancelled", "archived", "source_released":
			result[id] = Readiness{Blocked: true}
			continue
		}
		after, reason := AuthoritativeReadiness(item.dependencies)
		if reason != "" || !after.IsZero() {
			result[id] = Readiness{Blocked: reason != "", ReadyAfter: after}
		}
	}
	return result, nil
}

const dependenciesFirst = ` FROM work_dependencies d LEFT JOIN work_items w ON w.id=d.work_item_id`
const workItemsFirst = ` FROM work_items w LEFT JOIN work_dependencies d ON d.work_item_id=w.id`

type itemPrerequisites struct {
	status       string
	dependencies []Dependency
}

func read(ctx context.Context, db database.SQLExecutor, from, filter string, args ...any) (map[string]itemPrerequisites, error) {
	rows, err := db.QueryContext(ctx, `SELECT COALESCE(w.id,d.work_item_id),COALESCE(w.status,''),d.work_item_id IS NOT NULL,
		COALESCE(d.predecessor_id,''),COALESCE(d.wait_label,''),COALESCE(d.release_earliest,''),COALESCE(d.release_latest,''),
		COALESCE(d.lag_minutes,0),COALESCE(p.status,''),COALESCE(p.completed_at,'')`+from+
		` LEFT JOIN work_items p ON p.id=d.predecessor_id`+filter+` ORDER BY d.work_item_id,d.position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]itemPrerequisites)
	for rows.Next() {
		var id, status, predecessorStatus, predecessorCompleted string
		var hasDependency bool
		var d Dependency
		if err := rows.Scan(&id, &status, &hasDependency, &d.PredecessorID, &d.WaitLabel, &d.Earliest, &d.Latest,
			&d.LagMinutes, &predecessorStatus, &predecessorCompleted); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		item := items[id]
		item.status = status
		if hasDependency {
			d.resolve(predecessorStatus, predecessorCompleted)
			item.dependencies = append(item.dependencies, d)
		}
		items[id] = item
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return items, nil
}

func (d *Dependency) resolve(predecessorStatus, predecessorCompleted string) {
	d.State = Unknown
	if d.PredecessorID != "" {
		switch predecessorStatus {
		case "complete":
			d.ReleasedAt, _ = time.Parse(time.RFC3339Nano, predecessorCompleted)
		case "open", "in_progress":
			d.State = Pending
		}
	} else {
		boundary := d.Latest
		if boundary == "" {
			boundary = d.Earliest
		}
		d.ReleasedAt, _ = time.Parse(time.RFC3339Nano, boundary)
	}
	if !d.ReleasedAt.IsZero() {
		d.State = Known
	}
}

// ValidateEdges normalizes and validates a proposed successor's list before
// issuing a storage command. A blank wait has an unknown release.
func ValidateEdges(id string, edges []Edge) ([]Edge, error) {
	out := make([]Edge, len(edges))
	seen := map[string]bool{}
	for i, e := range edges {
		if e.LagMinutes < 0 {
			return nil, ErrInvalidGraph{"lag must be nonnegative"}
		}
		if e.PredecessorID != "" {
			if e.WaitLabel != "" || e.Earliest != "" || e.Latest != "" || e.PredecessorID == id || seen[e.PredecessorID] {
				return nil, ErrInvalidGraph{"prerequisites must have distinct predecessor identities and cannot depend on themselves"}
			}
			seen[e.PredecessorID] = true
		} else {
			if e.WaitLabel == "" {
				return nil, ErrInvalidGraph{"a passive wait needs a label"}
			}
			if e.Latest != "" && e.Earliest == "" {
				return nil, ErrInvalidGraph{"a release range needs both boundaries"}
			}
			var dates [2]time.Time
			for j, value := range []string{e.Earliest, e.Latest} {
				if value == "" {
					continue
				}
				at, err := time.Parse(time.RFC3339Nano, value)
				if err != nil {
					return nil, ErrInvalidGraph{fmt.Sprintf("invalid release instant for %q", e.WaitLabel)}
				}
				dates[j] = at
			}
			if !dates[1].IsZero() && dates[1].Before(dates[0]) {
				return nil, ErrInvalidGraph{"release range must be ordered"}
			}
			if !dates[0].IsZero() {
				e.Earliest = dates[0].UTC().Format(time.RFC3339Nano)
			}
			if !dates[1].IsZero() {
				e.Latest = dates[1].UTC().Format(time.RFC3339Nano)
			}
		}
		out[i] = e
	}
	return out, nil
}
