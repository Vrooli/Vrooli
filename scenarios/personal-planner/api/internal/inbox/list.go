package inbox

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/work"
)

// Promises is the promise boundary the Inbox reads and answers Portfolio
// changes through.
type Promises interface {
	List(context.Context) ([]commitments.Commitment, error)
	GetWorkLinks(context.Context, string) (commitments.WorkLinks, error)
	ResolveUpstream(ctx context.Context, id, choice string, expectedRevision int64) (commitments.Commitment, *commitments.Revision, error)
}

// Moves is the calendar's previewed, reversible allocation move.
type Moves interface {
	PreviewMove(context.Context, calendar.PreviewMoveInput) (calendar.AllocationMoveProposal, error)
	ApplyMove(context.Context, calendar.ApplyMoveInput) (calendar.Allocation, error)
	UndoMove(context.Context, calendar.UndoMoveInput) (calendar.UndoMoveResult, error)
}

// Portfolio keeps the workspace's copy of Portfolio's schedule current
// (portfoliosync.Workspace).
type Portfolio interface {
	RefreshIfDue(context.Context) error
	Status(context.Context, portfolioread.ScheduleView) portfolioread.SyncStatus
}

// Deps are the stores the Inbox composes and decides through.
type Deps struct {
	Work     *work.Store
	Sources  *sourceintake.Store
	Promises Promises
	Moves    Moves
	// Portfolio is refreshed before the Inbox reads it, when due.
	Portfolio Portfolio
}

type Service struct {
	db        work.SQLExecutor
	clock     schedule.Clock
	work      *work.Store
	sources   *sourceintake.Store
	promises  Promises
	moves     Moves
	portfolio *portfolioread.ScheduleStore
	sync      Portfolio
	baselines *portfolioread.Store
	newID     func() string
}

func NewService(db work.SQLExecutor, clock schedule.Clock, deps Deps) *Service {
	return &Service{db: db, clock: clock, work: deps.Work, sources: deps.Sources, promises: deps.Promises, moves: deps.Moves,
		portfolio: portfolioread.NewScheduleStore(db), sync: deps.Portfolio, baselines: portfolioread.NewStore(db), newID: uuid.NewString}
}

type storedDecision struct{ decision, basis string }

// decisions maps "kind\x00id" to the stored decision for items Planner does not own.
func (s *Service) decisions(ctx context.Context) (map[string]storedDecision, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_kind,item_id,decision,basis FROM inbox_decisions`)
	if err != nil {
		return nil, fmt.Errorf("read inbox decisions: %w", err)
	}
	defer rows.Close()
	out := map[string]storedDecision{}
	for rows.Next() {
		var kind, id string
		var decided storedDecision
		if err := rows.Scan(&kind, &id, &decided.decision, &decided.basis); err != nil {
			return nil, err
		}
		out[kind+"\x00"+id] = decided
	}
	return out, rows.Err()
}

// snapshot is everything one Inbox composition reads.
type snapshot struct {
	today     string
	local     time.Time
	requests  []sourceintake.Entry
	ownerWork []portfolioread.ContentDeskWork
	events    []portfolioread.ActionableEvent
	status    portfolioread.SyncStatus
}

func (s *Service) read(ctx context.Context) (snapshot, error) {
	local, err := s.work.LocalNow(ctx)
	if err != nil {
		return snapshot{}, err
	}
	requests, err := s.sources.ListAll(ctx)
	if err != nil {
		return snapshot{}, fmt.Errorf("list source requests: %w", err)
	}
	// The Inbox keeps showing the last Portfolio rows while Portfolio is
	// stale or unreachable and reports how current they are so the UI can
	// say so.
	if s.sync != nil {
		if err := s.sync.RefreshIfDue(ctx); err != nil {
			return snapshot{}, fmt.Errorf("refresh Portfolio schedule: %w", err)
		}
	}
	view, err := s.portfolio.CurrentAt(ctx, s.clock.Now())
	if err != nil {
		return snapshot{}, fmt.Errorf("read Portfolio schedule: %w", err)
	}
	feed := view.Shown()
	status := view.Status(s.clock.Now(), true)
	if s.sync != nil {
		status = s.sync.Status(ctx, view)
	}
	return snapshot{local: local, today: local.Format(time.DateOnly), requests: requests,
		ownerWork: portfolioread.ContentDeskOwnerWork(feed), events: portfolioread.ActionableEvents(feed),
		status: status}, nil
}

// delivered indexes the Content Desk work Planner already took in.
func (snap snapshot) delivered() map[string]sourceintake.Entry {
	out := map[string]sourceintake.Entry{}
	for _, entry := range snap.requests {
		if entry.Intent.Source.AppID == sourceintake.ContentDeskSource {
			out[entry.Intent.Source.ObjectID] = entry
		}
	}
	return out
}

// pendingOwnerWork is Content Desk owner work Planner has not taken in yet.
func (snap snapshot) pendingOwnerWork() []portfolioread.ContentDeskWork {
	delivered := snap.delivered()
	var out []portfolioread.ContentDeskWork
	for _, item := range snap.ownerWork {
		if _, taken := delivered[item.SourceItemID]; !taken {
			out = append(out, item)
		}
	}
	return out
}

// portfolioActions are the actionable Portfolio rows that are not Content
// Desk owner work: that work enters as owner work or as its source request.
func (snap snapshot) portfolioActions() []portfolioread.ActionableEvent {
	contentDesk := map[string]bool{}
	for _, item := range snap.ownerWork {
		if item.Line != "" {
			contentDesk[item.Line+"\x00"+item.Milestone] = true
		}
	}
	var out []portfolioread.ActionableEvent
	for _, event := range snap.events {
		if !contentDesk[event.Line+"\x00"+event.Milestone] {
			out = append(out, event)
		}
	}
	return out
}

func (s *Service) List(ctx context.Context, view View) (List, error) {
	if view != ViewInbox && view != ViewSomeday {
		return List{}, ErrInvalid{"view", "choose the inbox or someday"}
	}
	snap, err := s.read(ctx)
	if err != nil {
		return List{}, err
	}
	decided, err := s.decisions(ctx)
	if err != nil {
		return List{}, err
	}
	// An undecided item belongs to the Inbox view; Someday shows items with
	// that decision. Dropped, converted and kept items appear in neither. A
	// decision on an older version of an item (another basis) no longer counts.
	include := func(kind ItemKind, id, basis string) bool {
		decision, ok := decided[string(kind)+"\x00"+id]
		ok = ok && decision.basis == basis
		if view == ViewInbox {
			return !ok
		}
		return ok && decision.decision == string(ActionSomeday)
	}
	triage := work.TriageInbox
	if view == ViewSomeday {
		triage = work.TriageSomeday
	}
	items, err := s.work.ListInbox(ctx, triage)
	if err != nil {
		return List{}, err
	}
	out := List{Items: make([]Item, 0, len(items)), Portfolio: snap.status}
	for _, item := range items {
		out.Items = append(out.Items, workItem(item, snap.today))
	}
	for _, entry := range snap.requests {
		if waiting(entry) && include(KindSourceRequest, entry.ID, "") {
			out.Items = append(out.Items, sourceItem(entry, snap.today))
		}
	}
	for _, owner := range snap.pendingOwnerWork() {
		if include(KindOwnerWork, owner.SourceItemID, "") {
			out.Items = append(out.Items, ownerWorkItem(owner, snap))
		}
	}
	for _, event := range snap.portfolioActions() {
		if include(KindPortfolioAction, event.ID, "") {
			out.Items = append(out.Items, portfolioItem(event, snap.local))
		}
	}
	if view == ViewInbox {
		for _, entry := range snap.requests {
			review, ok, err := s.reviewItem(ctx, entry, snap.today)
			if err != nil {
				return List{}, err
			}
			if ok && include(KindReservationReview, entry.ID, reviewBasis(entry)) {
				out.Items = append(out.Items, review)
			}
		}
		changes, err := s.portfolioChanges(ctx, snap.today)
		if err != nil {
			return List{}, err
		}
		out.Items = append(out.Items, changes...)
	}
	sortItems(out.Items)
	return out, nil
}

func (s *Service) Count(ctx context.Context) (int, error) {
	list, err := s.List(ctx, ViewInbox)
	return len(list.Items), err
}

// waiting reports a source request still waiting for an owner decision.
func waiting(entry sourceintake.Entry) bool {
	switch entry.State {
	case "pending", "ready", "stale":
		return entry.Intent.Kind == "human_work"
	}
	return false
}

func workItem(item work.WorkItem, today string) Item {
	out := Item{
		Ref: Ref{KindWork, item.ID}, Title: item.Title, SourceID: SourcePlanner, SourceLabel: item.SourceLabel, CalendarSourceID: item.CalendarSourceID,
		Note: item.Description, ReceivedAt: item.CreatedAt, WorkKind: item.Kind, GoalID: item.GoalID, DueDate: item.DueDate,
		Late: item.DueDate != "" && item.DueDate < today, Allowed: PlaceActions,
	}
	if item.RemainingMinutes > 0 {
		minutes := item.RemainingMinutes
		out.EstimateMinutes = &minutes
	}
	return out
}

// sourceFields are the fields every item about a source request shares.
func sourceFields(kind ItemKind, entry sourceintake.Entry) Item {
	intent := entry.Intent
	out := Item{
		Ref: Ref{kind, entry.ID}, Title: intent.Title, SourceID: intent.Source.AppID, CalendarSourceID: calendar.AppSourceID(intent.Source.AppID),
		SourceLabel: sourceintake.DisplayName(intent.Source.AppID),
		Line:        sourceintake.ObjectTypeLabel(intent.Source.AppID, intent.Source.ObjectType),
		Note:        intent.CompletionMeaning, OwnerRoute: intent.OwnerRoute, OwnerApp: intent.Source.AppID, SourceState: entry.State,
	}
	if intent.ObservedAt != nil {
		out.ReceivedAt = *intent.ObservedAt
	}
	return out
}

func sourceItem(entry sourceintake.Entry, today string) Item {
	intent := entry.Intent
	out := sourceFields(KindSourceRequest, entry)
	switch {
	case intent.PlannerEstimateMinutes != nil:
		out.EstimateMinutes = intent.PlannerEstimateMinutes
	case intent.Effort != nil && intent.Effort.Remaining.Central != nil:
		out.EstimateMinutes = intent.Effort.Remaining.Central
	}
	if timing := intent.Timing; timing != nil {
		out.Date = timing.PreferredDate
		if out.Date == "" {
			out.Date = timing.WantedByDate
		}
	}
	out.Late = out.Date != "" && out.Date < today
	// Source work is placed at a time the source accepts; it has no goal link
	// until it is Planner work, and unknown or expired effort cannot be placed.
	// The owner may say how long a request of unknown length takes.
	if entry.State != "stale" && out.EstimateMinutes != nil {
		out.Allowed = append(out.Allowed, ActionToday, ActionSchedule)
	}
	if entry.State != "stale" && entry.AcceptsPlannerEstimate() {
		out.Allowed = append(out.Allowed, ActionEstimate)
	}
	out.Allowed = append(out.Allowed, ActionSomeday, ActionDrop)
	return out
}

func ownerWorkItem(owner portfolioread.ContentDeskWork, snap snapshot) Item {
	out := Item{
		Ref: Ref{KindOwnerWork, owner.SourceItemID}, Title: sourceintake.ContentDeskTitle(owner.SemanticType),
		SourceID: sourceintake.ContentDeskSource, SourceLabel: sourceintake.DisplayName(sourceintake.ContentDeskSource),
		CalendarSourceID: calendar.AppSourceID(sourceintake.ContentDeskSource),
		Line:             sourceintake.ObjectTypeLabel(sourceintake.ContentDeskSource, sourceintake.ContentDeskObjectType),
		Note:             owner.CompletionMeaning, EstimateMinutes: owner.EffortMinutes, Date: owner.WantedByDate,
		Late: owner.WantedByDate != "" && owner.WantedByDate < snap.today, OwnerRoute: owner.OwnerRoute,
		OwnerApp: sourceintake.ContentDeskSource, PortfolioLine: owner.Line, PortfolioMilestone: owner.Milestone,
		ReceivedAt: owner.ObservedAt,
	}
	// Portfolio's schedule names the work better than its kind does.
	for _, event := range snap.events {
		if owner.Line != "" && event.Line == owner.Line && event.Milestone == owner.Milestone && event.Title != "" {
			out.Title = event.Title
			break
		}
	}
	if owner.EffortMinutes != nil {
		out.Allowed = []Action{ActionToday, ActionSchedule, ActionSomeday, ActionDrop}
	} else {
		out.Allowed = []Action{ActionEstimate, ActionSomeday, ActionDrop}
	}
	return out
}

func portfolioItem(event portfolioread.ActionableEvent, now time.Time) Item {
	at := event.At.In(now.Location())
	out := Item{
		Ref: Ref{KindPortfolioAction, event.ID}, Title: event.Title, SourceID: SourcePortfolio, SourceLabel: "Portfolio",
		CalendarSourceID: calendar.AppSourceID(calendar.PortfolioApp),
		Line:             event.Line, Note: event.Action, EstimateMinutes: event.EffortMinutes, Date: at.Format(time.DateOnly),
		OwnerRoute: event.OwnerRoute, OwnerApp: event.OwnerApp, PortfolioLine: event.Line, PortfolioMilestone: event.Milestone, ReceivedAt: event.At,
		Allowed: PlaceActions,
	}
	out.Late = out.Date < now.Format(time.DateOnly)
	if !event.DateOnly {
		start := at.Hour()*60 + at.Minute()
		out.StartMinutes = &start
	}
	return out
}

// sortItems groups by source (Planner first, then by source id) and lists
// each group oldest first, so one-at-a-time triage works down a stable queue.
func sortItems(items []Item) {
	rank := func(item Item) string {
		if item.SourceID == SourcePlanner {
			return ""
		}
		return item.SourceID
	}
	sort.SliceStable(items, func(i, j int) bool {
		if a, b := rank(items[i]), rank(items[j]); a != b {
			return a < b
		}
		if !items[i].ReceivedAt.Equal(items[j].ReceivedAt) {
			return items[i].ReceivedAt.Before(items[j].ReceivedAt)
		}
		if items[i].Ref.Kind != items[j].Ref.Kind {
			return items[i].Ref.Kind < items[j].Ref.Kind
		}
		return items[i].Ref.ID < items[j].Ref.ID
	})
}
