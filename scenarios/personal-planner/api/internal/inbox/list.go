package inbox

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/apps"
	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/requests"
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
	Requests *requests.Store
	Promises Promises
	Moves    Moves
	// Portfolio is refreshed before the Inbox reads it, when due.
	Portfolio Portfolio
}

type Service struct {
	db        work.SQLExecutor
	clock     schedule.Clock
	work      *work.Store
	requests  *requests.Store
	promises  Promises
	moves     Moves
	portfolio *portfolioread.ScheduleStore
	sync      Portfolio
	baselines *portfolioread.Store
	newID     func() string
}

func NewService(db work.SQLExecutor, clock schedule.Clock, deps Deps) *Service {
	return &Service{db: db, clock: clock, work: deps.Work, requests: deps.Requests, promises: deps.Promises, moves: deps.Moves,
		portfolio: portfolioread.NewScheduleStore(db), sync: deps.Portfolio, baselines: portfolioread.NewStore(db), newID: uuid.NewString}
}

// snapshot is everything one Inbox composition reads.
type snapshot struct {
	today   string
	waiting []requests.View
	status  portfolioread.SyncStatus
}

func (s *Service) read(ctx context.Context) (snapshot, error) {
	local, err := s.work.LocalNow(ctx)
	if err != nil {
		return snapshot{}, err
	}
	waiting, err := s.requests.Waiting(ctx)
	if err != nil {
		return snapshot{}, fmt.Errorf("list waiting time requests: %w", err)
	}
	// Portfolio's rows reach the Inbox as requests and changes; the Inbox
	// keeps reporting how current they are so the UI can say so.
	if s.sync != nil {
		if err := s.sync.RefreshIfDue(ctx); err != nil {
			return snapshot{}, fmt.Errorf("refresh Portfolio schedule: %w", err)
		}
	}
	view, err := s.portfolio.CurrentAt(ctx, s.clock.Now())
	if err != nil {
		return snapshot{}, fmt.Errorf("read Portfolio schedule: %w", err)
	}
	status := view.Status(s.clock.Now(), true)
	if s.sync != nil {
		status = s.sync.Status(ctx, view)
	}
	return snapshot{today: local.Format(time.DateOnly), waiting: waiting, status: status}, nil
}

func (s *Service) List(ctx context.Context, view View) (List, error) {
	if view != ViewInbox && view != ViewSomeday {
		return List{}, ErrInvalid{"view", "choose the inbox or someday"}
	}
	snap, err := s.read(ctx)
	if err != nil {
		return List{}, err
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
		out.Items = append(out.Items, workItem(item, view, snap.today))
	}
	if view == ViewInbox {
		for _, request := range snap.waiting {
			out.Items = append(out.Items, requestItem(request, snap.today))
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

func workItem(item work.WorkItem, view View, today string) Item {
	out := Item{
		Ref: Ref{KindWork, item.ID}, Title: item.Title, SourceID: SourcePlanner, SourceLabel: item.SourceLabel, CalendarSourceID: item.CalendarSourceID,
		Note: item.Description, ReceivedAt: item.CreatedAt, WorkKind: item.Kind, GoalID: item.GoalID, DueDate: item.DueDate,
		Late: item.DueDate != "" && item.DueDate < today, Allowed: PlaceActions,
	}
	if view == ViewSomeday {
		out.Allowed = SomedayActions
	}
	if item.RemainingMinutes > 0 {
		minutes := item.RemainingMinutes
		out.EstimateMinutes = &minutes
	}
	return out
}

// requestItem is an app's request waiting for the owner's yes or no.
func requestItem(request requests.View, today string) Item {
	app, _ := apps.Get(request.AppID)
	line := request.Kind
	if kind, ok := app.Kind(request.Kind); ok {
		line = kind.Label
	}
	minutes := request.Minutes
	return Item{
		Ref: Ref{KindSourceRequest, request.ID}, Title: request.Title, SourceID: request.AppID, SourceLabel: app.DisplayName,
		CalendarSourceID: calendar.AppSourceID(request.AppID), Line: line, Note: request.Note, EstimateMinutes: &minutes,
		Date: request.DueDate, DueDate: request.DueDate, Late: request.DueDate != "" && request.DueDate < today,
		OwnerRoute: request.OpenRoute, OwnerApp: request.AppID, SourceState: request.State, ReceivedAt: request.UpdatedAt,
		Allowed: RequestActions,
	}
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
