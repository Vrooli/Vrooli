package calendar

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"personal-planner/internal/placement"
	"sort"
	"time"
)

func checkProposalRevision(ctx context.Context, tx *sql.Tx, expected, base int64) error {
	current, err := scheduleRevision(ctx, tx)
	if err != nil {
		return err
	}
	if expected != base || base != current {
		if base != current {
			return ErrScheduleRevisionConflict{Expected: base, Current: current}
		}
		return ErrScheduleRevisionConflict{Expected: expected, Current: current}
	}
	return nil
}

func (r *sqliteRepository) Preview(ctx context.Context, in PreviewInput) (PlacementProposal, error) {
	return runScheduleCommand(ctx, r.db, "preview placement", "", "", in, func(tx *sql.Tx) (PlacementProposal, error) {
		day, err := r.daySchedule(ctx, tx, in.LocalDate, "")
		if err != nil {
			return PlacementProposal{}, err
		}
		revision, err := scheduleRevision(ctx, tx)
		if err != nil {
			return PlacementProposal{}, err
		}
		p := PlacementProposal{ID: r.id(), WorkItemID: in.WorkItemID, LocalDate: in.LocalDate, StartMinutes: in.StartMinutes, DurationMinutes: in.DurationMinutes, BaseRevision: revision}
		remaining, known, err := r.remainingSchedulableMinutesOn(ctx, tx, in.WorkItemID)
		if err != nil {
			return PlacementProposal{}, err
		}
		policy, err := nativeSessionPolicy(ctx, tx, in.WorkItemID)
		if err != nil {
			return PlacementProposal{}, err
		}
		if policy.Policy != nil {
			p.SetupMinutes = policy.Policy.SetupMinutes
		}
		if err := checkNativeSession(policy.Policy, Allocation{DurationMinutes: in.DurationMinutes, SetupMinutes: p.SetupMinutes}, remaining, known); err != nil {
			p.State, p.Reason = "blocked", err.Error()
		} else {
			p.State, p.StartMinutes, p.Reason, err = previewReadyPlacement(ctx, tx, day, in.LocalDate, in.WorkItemID, in.StartMinutes, in.DurationMinutes+p.SetupMinutes, remaining+p.SetupMinutes, known)
			if err != nil {
				return PlacementProposal{}, err
			}
		}
		if err := recordProposalPolicy(ctx, tx, p.ID, in.WorkItemID, policy.Revision); err != nil {
			return PlacementProposal{}, err
		}
		if err := recordProposalDemand(ctx, tx, p.ID, in.WorkItemID, remaining, known); err != nil {
			return PlacementProposal{}, err
		}
		p.Reason = staleBusyReason(p.Reason, day)
		if err := recordProposalDay(ctx, tx, p.ID, day); err != nil {
			return PlacementProposal{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO placement_proposals(id,work_item_id,local_date,start_minutes,duration_minutes,state,reason,base_revision,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			p.ID, p.WorkItemID, p.LocalDate, p.StartMinutes, p.DurationMinutes, p.State, p.Reason, p.BaseRevision, r.clock.Now().UTC().Format(time.RFC3339Nano))
		return p, err
	})
}

func previewPlacement(day daySchedule, requested, duration, remaining int, known bool) (state string, start int, reason string) {
	switch {
	case known && duration > remaining:
		return "blocked", requested, fmt.Sprintf("The requested %d-minute session exceeds the %d minutes of remaining effort.", duration, remaining)
	case duration <= 0:
		return "blocked", requested, "There is no unassigned effort with a known estimate."
	case duration > day.breathingRoom():
		return "blocked", requested, fmt.Sprintf("The %d-minute session exceeds the remaining breathing room.", duration)
	}
	candidate, ok := placement.FirstFitStepping(day.freeIntervals(duration), requested, duration, 15)
	switch {
	case !ok:
		return "blocked", requested, "No contiguous open slot remains after the requested time."
	case candidate == requested:
		return "feasible", candidate, "Requested time is available."
	}
	return "feasible", candidate, fmt.Sprintf("Next feasible 15-minute slot after %s.", clockLabel(requested))
}

func recordProposalDemand(ctx context.Context, tx *sql.Tx, proposalID, workID string, remaining int, known bool) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO calendar_proposal_inputs(proposal_id,work_item_id,available_minutes,demand_known) VALUES(?,?,?,?)`, proposalID, workID, remaining, known)
	return err
}

func checkProposalDemand(ctx context.Context, tx *sql.Tx, proposalID, workID string, remaining int, known bool) error {
	var previewRemaining int
	var previewKnown bool
	err := tx.QueryRowContext(ctx, `SELECT available_minutes,demand_known FROM calendar_proposal_inputs WHERE proposal_id=? AND work_item_id=?`, proposalID, workID).Scan(&previewRemaining, &previewKnown)
	if errors.Is(err, sql.ErrNoRows) {
		// Older accepted proposals have no input receipt. They still undergo
		// the revision check and a full constraints and demand check.
		return nil
	}
	if err != nil {
		return err
	}
	if remaining != previewRemaining || known != previewKnown {
		return ErrStaleProposalDemand{workID}
	}
	return nil
}

func proposalDayDigest(day daySchedule) string {
	intervals := func(items []capacityInterval) [][2]int {
		union := placement.Merge(items)
		var out [][2]int
		for _, interval := range union {
			out = append(out, [2]int{interval.Start, interval.End})
		}
		return out
	}
	state := struct {
		Available, Dated        int
		Windows, Busy           [][2]int
		Zone, ProviderFreshness string
	}{day.available, day.dated, intervals(day.windows), intervals(day.occupied), day.location.String(), day.external.freshness}
	payload, _ := json.Marshal(state)
	return fmt.Sprintf("%x", sha256.Sum256(payload))
}

func recordProposalDay(ctx context.Context, tx *sql.Tx, proposalID string, day daySchedule) error {
	return insertProposalDayDigest(ctx, tx, proposalID, proposalDayDigest(day))
}

func insertProposalDayDigest(ctx context.Context, tx *sql.Tx, proposalID, digest string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO calendar_proposal_days(proposal_id,constraint_digest) VALUES(?,?)`, proposalID, digest)
	return err
}

func checkProposalDay(ctx context.Context, tx *sql.Tx, proposalID, date string, day daySchedule) error {
	var digest string
	err := tx.QueryRowContext(ctx, `SELECT constraint_digest FROM calendar_proposal_days WHERE proposal_id=?`, proposalID).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if digest != proposalDayDigest(day) {
		return ErrStaleProposalConstraints{date}
	}
	return nil
}

func (r *sqliteRepository) ApplyProposal(ctx context.Context, in ApplyProposalInput) (Allocation, error) {
	return runScheduleCommand(ctx, r.db, "apply placement", in.ProposalID, in.IdempotencyKey, in, func(tx *sql.Tx) (Allocation, error) {
		var a Allocation
		var proposalState, appliedID, appliedKey string
		var base int64
		err := tx.QueryRowContext(ctx, `SELECT work_item_id,local_date,start_minutes,duration_minutes,state,base_revision,applied_allocation_id,applied_idempotency_key FROM placement_proposals WHERE id=?`, in.ProposalID).
			Scan(&a.WorkItemID, &a.LocalDate, &a.StartMinutes, &a.DurationMinutes, &proposalState, &base, &appliedID, &appliedKey)
		if errors.Is(err, sql.ErrNoRows) {
			return Allocation{}, ErrProposalNotFound{in.ProposalID}
		}
		if err != nil {
			return Allocation{}, err
		}
		if appliedID != "" {
			if appliedKey != in.IdempotencyKey {
				return Allocation{}, ErrProposalAlreadyApplied{in.ProposalID}
			}
			return loadAllocation(ctx, tx, appliedID)
		}
		if err := checkProposalRevision(ctx, tx, in.ExpectedRevision, base); err != nil {
			return Allocation{}, err
		}
		if proposalState != "feasible" {
			return Allocation{}, ErrProposalNotFeasible{in.ProposalID}
		}
		if err := validateStoredProposalPlacement(a); err != nil {
			return Allocation{}, err
		}
		day, err := r.daySchedule(ctx, tx, a.LocalDate, "")
		if err != nil {
			return Allocation{}, err
		}
		if err := checkProposalDay(ctx, tx, in.ProposalID, a.LocalDate, day); err != nil {
			return Allocation{}, err
		}
		a, err = r.acceptPlacement(ctx, tx, &day, a, in.ProposalID)
		if err != nil {
			return Allocation{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE placement_proposals SET applied_allocation_id=?,applied_idempotency_key=? WHERE id=?`, a.ID, in.IdempotencyKey, in.ProposalID); err != nil {
			return Allocation{}, err
		}
		return a, bumpScheduleRevision(ctx, tx)
	})
}

func (r *sqliteRepository) acceptPlacement(ctx context.Context, tx *sql.Tx, day *daySchedule, a Allocation, proposalID string) (Allocation, error) {
	policy, err := nativeSessionPolicy(ctx, tx, a.WorkItemID)
	if err != nil {
		return Allocation{}, err
	}
	if proposalID != "" {
		if err := checkProposalPolicy(ctx, tx, proposalID, a.WorkItemID, policy.Revision); err != nil {
			return Allocation{}, err
		}
	}
	remaining, known, err := r.remainingSchedulableMinutesOn(ctx, tx, a.WorkItemID)
	if err != nil {
		return Allocation{}, err
	}
	if !a.Dated && policy.Policy != nil && a.SetupMinutes == 0 {
		a.SetupMinutes = policy.Policy.SetupMinutes
	}
	if err := checkNativeSession(policy.Policy, a, remaining, known); err != nil {
		return Allocation{}, err
	}
	if err := checkPlacementReadiness(ctx, tx, *day, a); err != nil {
		return Allocation{}, err
	}
	origin := ownerPlacement
	if proposalID != "" {
		origin = proposedPlacement
	}
	if err := day.validatePlacement(a, origin); err != nil {
		return Allocation{}, err
	}
	if proposalID != "" {
		if err := checkProposalDemand(ctx, tx, proposalID, a.WorkItemID, remaining, known); err != nil {
			return Allocation{}, err
		}
	}
	if known && a.DurationMinutes > remaining {
		return Allocation{}, ErrDemandExceeded{a.WorkItemID}
	}
	item, err := workItem(ctx, tx, a.WorkItemID)
	if err != nil {
		return Allocation{}, err
	}
	a.ID, a.State, a.CreatedAt, a.Revision = r.id(), "accepted", r.clock.Now().UTC(), 1
	a.Title, a.SourceLabel = item.Title, item.SourceLabel
	if err := insertAllocation(ctx, tx, a); err != nil {
		return Allocation{}, err
	}
	day.reserve(a)
	return a, nil
}

type schedulePreviewDemand struct {
	remaining      int
	known          bool
	policyRevision int64
}

type schedulePreviewSnapshot struct {
	proposal ScheduleProposal
	horizon  []proposalHorizonDay
	demand   map[string]schedulePreviewDemand
}

func (r *sqliteRepository) PreviewSchedule(ctx context.Context, in SchedulePreviewInput) (ScheduleProposal, error) {
	return runScheduleCommand(ctx, r.db, "preview schedule", "", "", in, func(tx *sql.Tx) (ScheduleProposal, error) {
		snapshot, err := r.solveSchedulePreview(ctx, tx, eventOwnerSubject(ctx), in, nil)
		if err != nil {
			return ScheduleProposal{}, err
		}
		return snapshot.proposal, r.storeSchedulePreview(ctx, tx, snapshot)
	})
}

func (r *sqliteRepository) solveSchedulePreview(ctx context.Context, tx *sql.Tx, owner string, in SchedulePreviewInput, report func(int) error) (schedulePreviewSnapshot, error) {
	horizon, err := r.proposalHorizon(ctx, tx, owner, in)
	if err != nil {
		return schedulePreviewSnapshot{}, err
	}
	revision, err := scheduleRevision(ctx, tx)
	if err != nil {
		return schedulePreviewSnapshot{}, err
	}
	p := ScheduleProposal{ID: r.id(), LocalDate: in.LocalDate, HorizonEnd: horizon[len(horizon)-1].date,
		StartMinutes: in.StartMinutes, BaseRevision: revision, Placements: make([]ProposedPlacement, 0, len(in.WorkItemIDs))}
	demand := make(map[string]schedulePreviewDemand, len(in.WorkItemIDs))
	policies := make(map[string]ScheduleWorkPolicy, len(in.WorkPolicies))
	for _, policy := range in.WorkPolicies {
		policies[policy.WorkItemID] = policy
	}
	feasible := 0
	for index, id := range in.WorkItemIDs {
		item, err := workItem(ctx, tx, id)
		if err != nil {
			return schedulePreviewSnapshot{}, err
		}
		remaining, known, err := r.remainingSchedulableMinutesOn(ctx, tx, id)
		if err != nil {
			return schedulePreviewSnapshot{}, err
		}
		policy, err := nativeSessionPolicy(ctx, tx, id)
		if err != nil {
			return schedulePreviewSnapshot{}, err
		}
		demand[id] = schedulePreviewDemand{remaining: remaining, known: known, policyRevision: policy.Revision}
		placement := ProposedPlacement{WorkItemID: id, Title: item.Title, LocalDate: in.LocalDate, State: "unresolved"}
		var placements []ProposedPlacement
		if !known {
			placement.Reason = "Remaining effort is unknown; no placement was invented."
		} else {
			release, reason, err := placementReadiness(ctx, tx, id)
			if err != nil {
				return schedulePreviewSnapshot{}, err
			}
			if draft, specified := policies[id]; reason == "" && (specified || policy.Policy != nil) {
				rules, err := nativeSessionRules(policy.Policy, draft, specified)
				if err != nil {
					return schedulePreviewSnapshot{}, err
				}
				placements = planWorkPolicy(horizon, placement, in.StartMinutes, remaining, release, rules)
			} else if reason == "" {
				placement = findHorizonPlacement(horizon, placement, in.StartMinutes, remaining, release)
			} else {
				placement.Reason = reason
			}
		}
		if len(placements) == 0 {
			placements = append(placements, placement)
		}
		for _, candidate := range placements {
			if candidate.State == "feasible" {
				feasible++
			}
		}
		p.Placements = append(p.Placements, placements...)
		if report != nil && (index+1)%25 == 0 {
			if err := report(index + 1); err != nil {
				return schedulePreviewSnapshot{}, err
			}
		}
	}
	switch {
	case feasible == 0:
		p.State, p.Reason = "blocked", "No requested work fits in the available schedule."
	case feasible < len(p.Placements):
		p.State, p.Reason = "partial", "Some work fits. Review unresolved work before accepting."
	default:
		p.State, p.Reason = "feasible", "All requested work has a proposed session."
	}
	for _, day := range horizon {
		p.Reason = staleBusyReason(p.Reason, *day.schedule)
	}
	return schedulePreviewSnapshot{proposal: p, horizon: horizon, demand: demand}, nil
}

func (r *sqliteRepository) storeSchedulePreview(ctx context.Context, tx *sql.Tx, snap schedulePreviewSnapshot) error {
	p := snap.proposal
	if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_proposals(id,local_date,start_minutes,state,reason,base_revision,created_at) VALUES(?,?,?,?,?,?,?)`, p.ID, p.LocalDate, p.StartMinutes, p.State, p.Reason, p.BaseRevision, r.clock.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := recordScheduleHorizon(ctx, tx, p.ID, snap.horizon); err != nil {
		return err
	}
	for id, demand := range snap.demand {
		if err := recordProposalDemand(ctx, tx, p.ID, id, demand.remaining, demand.known); err != nil {
			return err
		}
		if err := recordProposalPolicy(ctx, tx, p.ID, id, demand.policyRevision); err != nil {
			return err
		}
	}
	for _, a := range p.Placements {
		id := r.id()
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_proposal_placements(id,proposal_id,work_item_id,title,local_date,start_minutes,duration_minutes,state,reason) VALUES(?,?,?,?,?,?,?,?,?)`, id, p.ID, a.WorkItemID, a.Title, a.LocalDate, a.StartMinutes, a.DurationMinutes, a.State, a.Reason); err != nil {
			return err
		}
		if a.SetupMinutes > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO schedule_proposal_setup(placement_id,setup_minutes) VALUES(?,?)`, id, a.SetupMinutes); err != nil {
				return err
			}
		}
	}
	return nil
}

type storedPlacement struct {
	id         string
	allocation Allocation
}

func validateStoredProposalPlacement(a Allocation) error {
	if a.StartMinutes < 0 || a.StartMinutes >= 1440 ||
		a.DurationMinutes <= 0 || a.DurationMinutes > 1440-a.StartMinutes ||
		a.SetupMinutes < 0 || a.SetupMinutes > 1440-a.StartMinutes-a.DurationMinutes {
		return ErrInvalidCalendarData{Field: "proposal placement interval"}
	}
	return nil
}

func loadFeasiblePlacements(ctx context.Context, tx *sql.Tx, proposalID string) ([]storedPlacement, error) {
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.work_item_id,p.local_date,p.start_minutes,p.duration_minutes,COALESCE(s.setup_minutes,0)
		FROM schedule_proposal_placements p LEFT JOIN schedule_proposal_setup s ON s.placement_id=p.id
		WHERE p.proposal_id=? AND p.state='feasible' ORDER BY p.local_date,p.start_minutes,p.work_item_id`, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedPlacement
	for rows.Next() {
		var p storedPlacement
		a := &p.allocation
		if err := rows.Scan(&p.id, &a.WorkItemID, &a.LocalDate, &a.StartMinutes, &a.DurationMinutes, &a.SetupMinutes); err != nil {
			return nil, err
		}
		if err := validateStoredProposalPlacement(*a); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) ApplyScheduleProposal(ctx context.Context, in ApplyScheduleProposalInput) ([]Allocation, error) {
	in.SelectedWorkItemIDs = append([]string(nil), in.SelectedWorkItemIDs...)
	sort.Strings(in.SelectedWorkItemIDs)
	return runScheduleCommand(ctx, r.db, "apply schedule", in.ProposalID, in.IdempotencyKey, in, func(tx *sql.Tx) ([]Allocation, error) {
		var appliedKey, date string
		var base int64
		err := tx.QueryRowContext(ctx, `SELECT base_revision,applied_idempotency_key,local_date FROM schedule_proposals WHERE id=?`, in.ProposalID).Scan(&base, &appliedKey, &date)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProposalNotFound{in.ProposalID}
		}
		if err != nil {
			return nil, err
		}
		if appliedKey != "" {
			if appliedKey != in.IdempotencyKey || len(in.SelectedWorkItemIDs) > 0 {
				return nil, ErrProposalAlreadyApplied{in.ProposalID}
			}
			return acceptedProposalAllocations(ctx, tx, in.ProposalID)
		}
		if err := checkProposalRevision(ctx, tx, in.ExpectedRevision, base); err != nil {
			return nil, err
		}
		days, err := r.checkScheduleHorizon(ctx, tx, in.ProposalID, date)
		if err != nil {
			return nil, err
		}
		feasible, err := loadFeasiblePlacements(ctx, tx, in.ProposalID)
		if err != nil {
			return nil, err
		}
		selected := make(map[string]bool, len(in.SelectedWorkItemIDs))
		for _, id := range in.SelectedWorkItemIDs {
			if selected[id] || id == "" {
				return nil, ErrInvalidAllocation{"selected_work_item_ids", "must contain unique nonempty work item ids"}
			}
			selected[id] = true
		}
		var allocations []Allocation
		checked := make(map[string]bool)
		for _, placement := range feasible {
			workID := placement.allocation.WorkItemID
			if len(selected) > 0 && !selected[workID] {
				continue
			}
			day := days[placement.allocation.LocalDate]
			if day == nil {
				return nil, ErrStaleProposalConstraints{placement.allocation.LocalDate}
			}
			checkDemandFor := ""
			if !checked[workID] {
				checkDemandFor = in.ProposalID
			}
			a, err := r.acceptPlacement(ctx, tx, day, placement.allocation, checkDemandFor)
			if err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE schedule_proposal_placements SET applied_allocation_id=? WHERE id=?`, a.ID, placement.id); err != nil {
				return nil, err
			}
			allocations = append(allocations, a)
			checked[workID] = true
		}
		for id := range selected {
			if !checked[id] {
				return nil, ErrInvalidAllocation{"selected_work_item_ids", "must identify feasible changes in this proposal"}
			}
		}
		if len(allocations) == 0 {
			return nil, ErrProposalNotFeasible{in.ProposalID}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schedule_proposals SET applied_idempotency_key=? WHERE id=?`, in.IdempotencyKey, in.ProposalID); err != nil {
			return nil, err
		}
		return allocations, bumpScheduleRevision(ctx, tx)
	})
}

func acceptedProposalAllocations(ctx context.Context, tx *sql.Tx, id string) ([]Allocation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+allocationColumns+allocationJoins+`WHERE a.id IN (
		SELECT applied_allocation_id FROM placement_proposals WHERE id=?
		UNION SELECT applied_allocation_id FROM schedule_proposal_placements WHERE proposal_id=?) ORDER BY a.local_date,a.start_minutes,a.id`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Allocation
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Proposal apply creates new timed allocations. A direct compensation removes
// only the accepted versions from that apply. A newer version remains in
// place and is returned for an explicit review of the reverse change.
func (r *sqliteRepository) UndoProposal(ctx context.Context, in UndoProposalInput) (UndoProposalResult, error) {
	return runScheduleCommand(ctx, r.db, "undo proposal", in.ProposalID, in.IdempotencyKey, in, func(tx *sql.Tx) (UndoProposalResult, error) {
		var key string
		err := tx.QueryRowContext(ctx, `SELECT idempotency_key FROM calendar_proposal_undos WHERE proposal_id=?`, in.ProposalID).Scan(&key)
		if err == nil {
			return UndoProposalResult{}, ErrScheduleCommandConflict{"undo proposal"}
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return UndoProposalResult{}, err
		}
		allocations, err := acceptedProposalAllocations(ctx, tx, in.ProposalID)
		if err != nil {
			return UndoProposalResult{}, err
		}
		if len(allocations) == 0 {
			return UndoProposalResult{}, ErrProposalNotFeasible{in.ProposalID}
		}
		for _, a := range allocations {
			if a.State != "accepted" || a.Revision != 1 || a.Locked {
				// Follow pre-existing carry-forward chains to show the
				// currently accepted descendant, if it still exists.
				for i, row := range allocations {
					for row.State == "carried_forward" {
						var nextID string
						err := tx.QueryRowContext(ctx, `SELECT carried_allocation_id FROM allocation_carry_forwards WHERE source_allocation_id=?`, row.ID).Scan(&nextID)
						if errors.Is(err, sql.ErrNoRows) {
							break
						}
						if err != nil {
							return UndoProposalResult{}, err
						}
						row, err = loadAllocation(ctx, tx, nextID)
						if err != nil {
							return UndoProposalResult{}, err
						}
					}
					allocations[i] = row
				}
				return UndoProposalResult{ReversePreview: allocations}, nil
			}
		}
		for i := range allocations {
			allocations[i].State = "canceled"
			if err := updateAllocation(ctx, tx, &allocations[i]); err != nil {
				return UndoProposalResult{}, err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_proposal_undos(proposal_id,idempotency_key) VALUES(?,?)`, in.ProposalID, in.IdempotencyKey); err != nil {
			return UndoProposalResult{}, err
		}
		return UndoProposalResult{Allocations: allocations}, bumpScheduleRevision(ctx, tx)
	})
}
