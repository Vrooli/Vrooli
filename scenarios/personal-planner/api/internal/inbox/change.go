package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
)

// Portfolio change kinds an item reports.
const (
	changeChanged   = "changed"
	changeWithdrawn = "withdrawn"
	changeOmitted   = "omitted"
)

// portfolioChanges composes one item per Portfolio ref whose newer facts
// disagree with what the owner's plan follows: an accepted baseline whose
// schedule facts changed (or that Portfolio withdrew or stopped listing), and
// promises that follow the ref and have not answered the change.
func (s *Service) portfolioChanges(ctx context.Context, today string) ([]Item, error) {
	snapshot, err := s.baselines.Current(ctx)
	if err != nil {
		return nil, fmt.Errorf("read Portfolio baselines: %w", err)
	}
	byRef := map[string]*Item{}
	var order []string
	item := func(ref, title string) *Item {
		if existing, ok := byRef[ref]; ok {
			return existing
		}
		line, milestone := splitRef(ref)
		created := &Item{Ref: Ref{KindPortfolioChange, ref}, Title: title, SourceID: SourcePortfolio, SourceLabel: "Portfolio",
			CalendarSourceID: calendar.AppSourceID(calendar.PortfolioApp),
			Line:             line, PortfolioLine: line, PortfolioMilestone: milestone, Change: &PortfolioChange{}}
		byRef[ref] = created
		order = append(order, ref)
		return created
	}
	for _, change := range portfolioread.CurrentChanges(snapshot) {
		if change.ScheduleImpact != "review_required" {
			continue
		}
		facts := change.After
		if facts == nil {
			facts = change.Before
		}
		entry := item(change.Ref, facts.Title)
		entry.Change.BaselineAccepted = true
		entry.Change.Kind = changeKind(change.Kind)
		if change.Before != nil {
			entry.Change.BeforeTargetDate = change.Before.TargetDate
		}
		if change.After != nil && entry.Change.Kind == changeChanged {
			entry.Change.AfterTargetDate = change.After.TargetDate
			if history := change.After.TargetHistory; history != nil {
				entry.Change.Reason = history.Reason
			}
		}
	}
	promises, err := s.promises.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("read promises: %w", err)
	}
	for _, promise := range promises {
		upstream := promise.Upstream
		if upstream == nil {
			continue
		}
		entry := item(upstream.PortfolioRef, upstream.Title)
		if entry.Change.Kind == "" {
			entry.Change.Kind = upstream.Kind
		}
		if entry.Change.AfterTargetDate == "" && upstream.Kind == commitments.UpstreamChanged {
			entry.Change.AfterTargetDate = upstream.Boundary
		}
		promised := civilDate(promise.PromisedBoundary)
		if entry.Change.BeforeTargetDate == "" {
			entry.Change.BeforeTargetDate = promised
		}
		entry.Change.Promises = append(entry.Change.Promises, FollowingPromise{ID: promise.ID, Result: promise.Result,
			PromisedDate: promised, Revision: promise.Revision})
	}
	out := make([]Item, 0, len(order))
	for _, ref := range order {
		entry := byRef[ref]
		if entry.Title == "" {
			entry.Title = ref
		}
		affected, err := s.affectedBlocks(ctx, entry.Change, today)
		if err != nil {
			return nil, err
		}
		entry.Change.Affected = affected
		entry.Date = entry.Change.AfterTargetDate
		entry.Allowed = changeActions(*entry.Change)
		out = append(out, *entry)
	}
	return out, nil
}

func changeKind(kind string) string {
	switch kind {
	case changeWithdrawn, changeOmitted:
		return kind
	}
	return changeChanged
}

// changeActions are the answers a Portfolio change accepts. A moved target
// can be adopted, or kept when promises follow it; withdrawn or unlisted work
// is released (the plan stops following it). Affected blocks can be moved.
func changeActions(change PortfolioChange) []Action {
	var out []Action
	if change.Kind == changeChanged && change.AfterTargetDate != "" {
		out = append(out, ActionAccept)
		if len(change.Promises) > 0 {
			out = append(out, ActionKeep)
		}
	} else {
		out = append(out, ActionRelease)
	}
	if len(change.Affected) > 0 {
		out = append(out, ActionMove)
	}
	return out
}

// affectedBlocks are the booked blocks of work linked to the promises that
// follow the ref and that the change leaves stranded: after Portfolio's new
// target, or anywhere from today when the work was withdrawn.
func (s *Service) affectedBlocks(ctx context.Context, change *PortfolioChange, today string) ([]AffectedBlock, error) {
	var workIDs []any
	for _, promise := range change.Promises {
		links, err := s.promises.GetWorkLinks(ctx, promise.ID)
		if err != nil {
			return nil, fmt.Errorf("read promise work: %w", err)
		}
		for _, id := range links.WorkItemIDs {
			workIDs = append(workIDs, id)
		}
	}
	if len(workIDs) == 0 {
		return nil, nil
	}
	after, inclusive := today, true
	if change.Kind == changeChanged {
		if change.AfterTargetDate == "" {
			return nil, nil
		}
		after, inclusive = change.AfterTargetDate, false
		if after < today {
			after, inclusive = today, true
		}
	}
	comparison := ">"
	if inclusive {
		comparison = ">="
	}
	args := append([]any{after}, workIDs...)
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.work_item_id,w.title,a.local_date,a.start_minutes,a.duration_minutes,COALESCE(d.revision,1)
		FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
		LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id
		WHERE a.state='accepted' AND a.local_date`+comparison+`? AND a.work_item_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(workIDs)), ",")+`)
		ORDER BY a.local_date,a.start_minutes,a.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("read affected blocks: %w", err)
	}
	defer rows.Close()
	var out []AffectedBlock
	for rows.Next() {
		var block AffectedBlock
		if err := rows.Scan(&block.AllocationID, &block.WorkItemID, &block.Title, &block.LocalDate, &block.StartMinutes,
			&block.Minutes, &block.Revision); err != nil {
			return nil, err
		}
		out = append(out, block)
	}
	return out, rows.Err()
}

// splitRef reads the line and milestone of a typed Portfolio ref
// ("step:O10:M2" or "line:O10").
func splitRef(ref string) (line, milestone string) {
	parts := strings.Split(ref, ":")
	switch {
	case len(parts) == 3 && parts[0] == "step":
		return parts[1], parts[2]
	case len(parts) == 2 && parts[0] == "line":
		return parts[1], ""
	}
	return "", ""
}

// civilDate is the date a promised boundary names, or "".
func civilDate(boundary string) string {
	if len(boundary) >= len(time.DateOnly) {
		if _, err := time.Parse(time.DateOnly, boundary[:len(time.DateOnly)]); err == nil {
			return boundary[:len(time.DateOnly)]
		}
	}
	return ""
}

func (s *Service) changeItem(ctx context.Context, ref, today string) (Item, error) {
	items, err := s.portfolioChanges(ctx, today)
	if err != nil {
		return Item{}, err
	}
	index := slices.IndexFunc(items, func(item Item) bool { return item.Ref.ID == ref })
	if index < 0 {
		return Item{}, ErrNotFound
	}
	return items[index], nil
}

// triageChange answers a Portfolio change. Accept and keep answer every
// following promise through the promise's own Portfolio resolution (accept
// revises it to Portfolio's date); accept, keep and release settle the
// baseline. Promise revisions keep their own history, so a decision that
// answered a promise cannot be undone here; a baseline-only decision can.
func (s *Service) triageChange(ctx context.Context, in TriageInput, now time.Time, rec *record) error {
	item, err := s.changeItem(ctx, in.Ref.ID, now.Format(time.DateOnly))
	if err != nil {
		return err
	}
	if !slices.Contains(item.Allowed, in.Action) {
		return ErrNotAllowed
	}
	if in.Action == ActionMove {
		return s.applyMove(ctx, in, item, rec)
	}
	snapshot, err := s.baselines.Current(ctx)
	if err != nil {
		return err
	}
	var previous *portfolioread.Item
	for _, row := range snapshot.Items {
		if row.Item.Ref == in.Ref.ID && row.Accepted {
			accepted := row.Item
			if row.AcceptedItem != nil {
				accepted = *row.AcceptedItem
			}
			previous = &accepted
		}
	}
	choice := commitments.ChoiceKeep
	if in.Action == ActionAccept {
		choice = commitments.ChoiceAccept
	}
	for _, promise := range item.Change.Promises {
		if _, _, err := s.promises.ResolveUpstream(ctx, promise.ID, choice, promise.Revision); err != nil {
			return fmt.Errorf("answer promise %s: %w", promise.ID, err)
		}
	}
	if item.Change.BaselineAccepted {
		if err := s.baselines.SetAccepted(ctx, in.Ref.ID, in.Action != ActionRelease); err != nil {
			return fmt.Errorf("settle Portfolio baseline: %w", err)
		}
	}
	if len(item.Change.Promises) > 0 {
		rec.Final = true
	} else {
		rec.Inverse.Baseline = &baselineRestore{Ref: in.Ref.ID, Previous: previous}
	}
	return s.work.InTx(ctx, func(tx *sql.Tx) error { return s.save(ctx, tx, rec) })
}

// baselineRestore is the accepted Portfolio facts an undo puts back (nil:
// no acceptance).
type baselineRestore struct {
	Ref      string              `json:"ref"`
	Previous *portfolioread.Item `json:"previous,omitempty"`
}

// PreviewMove checks moving one block a Portfolio change affects. Nothing
// changes until the owner applies the returned proposal with MOVE.
func (s *Service) PreviewMove(ctx context.Context, in MovePreviewInput) (MovePreview, error) {
	if in.Ref.Kind != KindPortfolioChange || in.Ref.ID == "" || in.AllocationID == "" {
		return MovePreview{}, ErrInvalid{"ref", "choose a block of a Portfolio change"}
	}
	if _, err := time.Parse(time.DateOnly, in.LocalDate); err != nil {
		return MovePreview{}, ErrInvalid{"local_date", "must be YYYY-MM-DD"}
	}
	now, err := s.work.LocalNow(ctx)
	if err != nil {
		return MovePreview{}, err
	}
	item, err := s.changeItem(ctx, in.Ref.ID, now.Format(time.DateOnly))
	if err != nil {
		return MovePreview{}, err
	}
	index := slices.IndexFunc(item.Change.Affected, func(block AffectedBlock) bool { return block.AllocationID == in.AllocationID })
	if index < 0 {
		return MovePreview{}, ErrNotFound
	}
	block := item.Change.Affected[index]
	proposal, err := s.moves.PreviewMove(ctx, calendar.PreviewMoveInput{AllocationID: block.AllocationID,
		ExpectedRevision: block.Revision, LocalDate: in.LocalDate, StartMinutes: in.StartMinutes})
	if err != nil {
		return MovePreview{}, err
	}
	return MovePreview{ProposalID: proposal.ID, BaseRevision: proposal.BaseRevision, Feasible: proposal.State == "feasible",
		Reason: proposal.Reason, Before: block, LocalDate: proposal.After.LocalDate, StartMinutes: proposal.After.StartMinutes,
		Minutes: proposal.After.DurationMinutes}, nil
}

func (s *Service) applyMove(ctx context.Context, in TriageInput, item Item, rec *record) error {
	if in.ProposalID == "" || in.ExpectedScheduleRevision < 1 {
		return ErrInvalid{"proposal_id", "preview the move first and apply its proposal"}
	}
	// Only a proposal for one of this change's affected blocks applies here.
	var allocationID string
	err := s.db.QueryRowContext(ctx, `SELECT allocation_id FROM calendar_allocation_move_proposals WHERE id=?`, in.ProposalID).Scan(&allocationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(item.Change.Affected, func(block AffectedBlock) bool { return block.AllocationID == allocationID }) {
		return ErrNotAllowed
	}
	moved, err := s.moves.ApplyMove(ctx, calendar.ApplyMoveInput{ProposalID: in.ProposalID,
		IdempotencyKey: derivedKey("inbox", in.IdempotencyKey), ExpectedScheduleRevision: in.ExpectedScheduleRevision})
	if err != nil {
		return err
	}
	start := moved.StartMinutes
	rec.WorkItemID, rec.Inverse.Move = moved.WorkItemID, in.ProposalID
	rec.Result.Reservation = &work.Reservation{AllocationID: moved.ID, LocalDate: moved.LocalDate, StartMinutes: &start,
		DurationMinutes: moved.DurationMinutes}
	return s.work.InTx(ctx, func(tx *sql.Tx) error { return s.save(ctx, tx, rec) })
}

// undoMove restores the block's earlier placement while it is still free.
func (s *Service) undoMove(ctx context.Context, token, proposalID string) error {
	result, err := s.moves.UndoMove(ctx, calendar.UndoMoveInput{ProposalID: proposalID, IdempotencyKey: derivedKey("inbox-undo", token)})
	if err != nil {
		return err
	}
	if !result.Restored {
		if result.Reason != "" {
			return fmt.Errorf("%w: %s", ErrUndoUnavailable, result.Reason)
		}
		return ErrUndoUnavailable
	}
	return nil
}

// undoBaseline puts back the accepted Portfolio facts.
func (s *Service) undoBaseline(ctx context.Context, restore baselineRestore) error {
	err := s.baselines.RestoreAcceptance(ctx, restore.Ref, restore.Previous)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUndoUnavailable
	}
	return err
}
