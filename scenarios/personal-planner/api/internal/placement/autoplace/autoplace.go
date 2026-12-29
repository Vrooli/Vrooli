// Package autoplace is the store adapter around the placement engine: one
// pass reads the owner's flexible work and free time from the workspace,
// places it with placement.Place and writes the result back, all inside one
// schedule write. Sources other than the owner (app time requests, Portfolio)
// join a pass as Contributors. The Runner decides when passes run.
package autoplace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/placement"
	"personal-planner/internal/workdeps"
	"personal-planner/internal/workspace"
)

// HorizonDays is how far ahead flexible work is placed.
const HorizonDays = 28

// Shape is what a contributor knows about one of its work items beyond the
// work item itself.
type Shape struct {
	MinMinutes int
	// Earliest is YYYY-MM-DD; the work is not placed before it.
	Earliest            string
	NotBefore, NotAfter int
	Preferred           []placement.Window
}

// Pass is what a contributor sees of the running pass.
type Pass struct {
	Tx      *sql.Tx
	Owner   string
	Now     time.Time
	Horizon calendar.Horizon
	// Results holds every item's result once placed (Settle only).
	Results map[string]placement.Result
}

// Contributor brings one source's flexible work into a pass. Every call runs
// inside the pass's transaction; use pass.Tx for every read and write.
type Contributor interface {
	// Sync brings the source's records up to date as work items before
	// anything is read. Horizon is not set yet.
	Sync(ctx context.Context, pass *Pass) error
	// Shapes adds constraints to the source's work items, by work item id.
	Shapes(ctx context.Context, pass *Pass) (map[string]Shape, error)
	// Items are the source's flexible items that are not work items (they do
	// not need the owner). Their ids must not collide with work item ids.
	Items(ctx context.Context, pass *Pass) ([]placement.Item, error)
	// Settle records the pass's outcome for the source.
	Settle(ctx context.Context, pass *Pass) error
}

// Placer runs passes.
type Placer struct {
	Clock        schedule.Clock
	Contributors []Contributor
}

// Report says what a pass did.
type Report struct {
	Items   int
	Changed bool
}

// Run places every flexible item in the workspace once.
func (p Placer) Run(ctx context.Context, db database.SQLExecutor) (report Report, err error) {
	tx, err := calendar.ScheduleWrite(ctx, db)
	if err != nil {
		return Report{}, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, rollback(tx))
		}
	}()
	pass := &Pass{Tx: tx, Now: p.Clock.Now()}
	state, err := calendar.ReadPlacementState(ctx, tx)
	if err != nil {
		return Report{}, err
	}
	if pass.Owner, err = ownerSubject(ctx, tx, state.OwnerSubject); err != nil {
		return Report{}, err
	}
	for _, c := range p.Contributors {
		if err := c.Sync(ctx, pass); err != nil {
			return Report{}, fmt.Errorf("sync flexible work: %w", err)
		}
	}
	if pass.Horizon, err = calendar.ReadHorizon(ctx, tx, pass.Owner, pass.Now, HorizonDays); err != nil {
		return Report{}, fmt.Errorf("read the planning horizon: %w", err)
	}
	items, err := p.items(ctx, pass)
	if err != nil {
		return Report{}, err
	}
	results := placement.Place(pass.Horizon.Days, items, placement.Settings{})
	pass.Results = make(map[string]placement.Result, len(results))
	plan := calendar.FlexiblePlan{Horizon: pass.Horizon}
	for i, result := range results {
		pass.Results[result.ID] = result
		if isContributed(items[i]) {
			continue
		}
		plan.Items = append(plan.Items, calendar.FlexiblePlacement{WorkItemID: result.ID, Outcome: outcomeName(result.Outcome),
			DueDate: items[i].Due, Blocks: result.Blocks})
	}
	if report.Changed, err = calendar.ApplyFlexiblePlan(ctx, tx, pass.Now, plan); err != nil {
		return Report{}, fmt.Errorf("apply the placement: %w", err)
	}
	for _, c := range p.Contributors {
		if err := c.Settle(ctx, pass); err != nil {
			return Report{}, fmt.Errorf("settle flexible work: %w", err)
		}
	}
	fingerprint, err := calendar.PlacementFingerprint(ctx, tx)
	if err != nil {
		return Report{}, err
	}
	state = calendar.PlacementState{OwnerSubject: pass.Owner, Fingerprint: fingerprint, PlacedDay: pass.Horizon.Today, PlacedAt: pass.Now}
	if err := calendar.SavePlacementState(ctx, tx, state); err != nil {
		return Report{}, err
	}
	report.Items = len(items)
	return report, tx.Commit()
}

// contributedPrefix marks items contributors add that are not work items.
const contributedPrefix = "~"

// ContributedID is the item id a contributor uses for a record that is not
// a work item.
func ContributedID(id string) string { return contributedPrefix + id }

func isContributed(item placement.Item) bool {
	return len(item.ID) > 0 && item.ID[:1] == contributedPrefix
}

func outcomeName(outcome placement.Outcome) string {
	switch outcome {
	case placement.Late:
		return calendar.FlexibleLate
	case placement.Unplaced:
		return calendar.FlexibleUnplaced
	}
	return calendar.FlexiblePlaced
}

func rollback(tx *sql.Tx) error {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return err
	}
	return nil
}

// flexibleWork is open work that is neither put off to Someday nor waiting
// on the owner's goal backlog decision: everything the owner has to do.
const flexibleWork = `SELECT w.id,w.remaining_minutes,w.due_date,w.snoozed_until,w.created_at FROM work_items w
	WHERE w.status IN ('open','in_progress') AND w.triage_decision<>'someday' ORDER BY w.created_at,w.id`

// items lists every flexible item of the pass: the owner's work (with what
// contributors know about it) and contributors' other items.
func (p Placer) items(ctx context.Context, pass *Pass) ([]placement.Item, error) {
	defaultMinutes, err := workspace.ReadDefaultFlexibleMinutes(ctx, pass.Tx, pass.Owner)
	if err != nil {
		return nil, err
	}
	shapes := map[string]Shape{}
	for _, c := range p.Contributors {
		more, err := c.Shapes(ctx, pass)
		if err != nil {
			return nil, err
		}
		for id, shape := range more {
			shapes[id] = shape
		}
	}
	rows, err := pass.Tx.QueryContext(ctx, flexibleWork)
	if err != nil {
		return nil, err
	}
	type row struct {
		id, due, snoozed, created string
		remaining                 int
	}
	var work []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.remaining, &r.due, &r.snoozed, &r.created); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		work = append(work, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	ids := make([]string, len(work))
	for i, r := range work {
		ids[i] = r.id
	}
	readiness, err := workdeps.ReadReadiness(ctx, pass.Tx, ids)
	if err != nil {
		return nil, err
	}
	location, err := workspace.ReadTimezone(ctx, pass.Tx, pass.Owner)
	if err != nil {
		return nil, err
	}
	var items []placement.Item
	for _, r := range work {
		ready := readiness[r.id]
		if ready.Blocked {
			continue
		}
		minutes := r.remaining
		if minutes <= 0 {
			minutes = defaultMinutes
		}
		minutes -= pass.Horizon.Committed[r.id]
		if minutes <= 0 {
			continue
		}
		shape := shapes[r.id]
		item := placement.Item{ID: r.id, Minutes: minutes, MinMinutes: shape.MinMinutes, Due: r.due, NeedsMe: true, Earliest: shape.Earliest,
			NotBefore: shape.NotBefore, NotAfter: shape.NotAfter, Preferred: shape.Preferred}
		if r.snoozed > item.Earliest {
			item.Earliest = r.snoozed
		}
		if !ready.ReadyAfter.IsZero() {
			if day := ready.ReadyAfter.In(location).Format(time.DateOnly); day > item.Earliest {
				item.Earliest = day
			}
		}
		if created, err := time.Parse(time.RFC3339Nano, r.created); err == nil {
			item.Order = created.UnixNano()
		}
		for _, block := range pass.Horizon.Blocks[r.id] {
			item.Current = append(item.Current, placement.Block{Date: block.LocalDate, Start: block.StartMinutes, Minutes: block.DurationMinutes})
		}
		items = append(items, item)
	}
	for _, c := range p.Contributors {
		more, err := c.Items(ctx, pass)
		if err != nil {
			return nil, err
		}
		for _, item := range more {
			if !isContributed(item) {
				return nil, fmt.Errorf("contributed item %q must use ContributedID", item.ID)
			}
			items = append(items, item)
		}
	}
	return items, nil
}

// ownerSubject is whose hours and events the pass reads: the verified owner
// making the request, else the owner the last pass recorded, else the owner
// the workspace's own records name.
func ownerSubject(ctx context.Context, tx *sql.Tx, saved string) (string, error) {
	if principal, ok := identity.PrincipalFromContext(ctx); ok && principal.Kind.IsHuman() && principal.OwnerSubject() != "" {
		return principal.OwnerSubject(), nil
	}
	if saved != "" {
		return saved, nil
	}
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT owner_subject FROM (
		SELECT owner_subject FROM actor_planning_profiles UNION ALL
		SELECT owner_subject FROM actor_weekly_hours_state UNION ALL
		SELECT owner_subject FROM calendar_event_owners) WHERE owner_subject<>'' LIMIT 1`).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return owner, err
}
