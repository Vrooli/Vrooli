package calendar

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type Service interface {
	ListToday(context.Context, string) (Today, error)
	ListRange(context.Context, string, string) (DateRange, error)
	Create(context.Context, CreateInput) (Allocation, error)
	Preview(context.Context, PreviewInput) (PlacementProposal, error)
	ApplyProposal(context.Context, ApplyProposalInput) (Allocation, error)
	PreviewSchedule(context.Context, SchedulePreviewInput) (ScheduleProposal, error)
	ApplyScheduleProposal(context.Context, ApplyScheduleProposalInput) ([]Allocation, error)
	CarryForward(context.Context, CarryForwardInput) (Allocation, error)
	ChangeAllocation(context.Context, ChangeAllocationInput) ([]Allocation, error)
	PreviewMove(context.Context, PreviewMoveInput) (AllocationMoveProposal, error)
	ApplyMove(context.Context, ApplyMoveInput) (Allocation, error)
	UndoMove(context.Context, UndoMoveInput) (UndoMoveResult, error)
	UndoProposal(context.Context, UndoProposalInput) (UndoProposalResult, error)
	ListRoutines(context.Context) ([]Routine, error)
	CreateRoutine(context.Context, CreateRoutineInput) (Routine, error)
	ListRoutineOccurrences(context.Context, string, string) ([]RoutineOccurrence, error)
	SkipRoutineOccurrence(context.Context, string, string, int64) error
	RescheduleRoutineOccurrence(context.Context, string, string, int64, int64) error
	UpdateRoutine(context.Context, UpdateRoutineInput) (Routine, error)
	EndRoutine(ctx context.Context, routineID string, expectedRevision int64, lastDate string) (Routine, error)
	// DeleteRoutine returns a single-use undo token.
	DeleteRoutine(ctx context.Context, routineID string, expectedRevision int64) (string, error)
	UndoDeleteRoutine(ctx context.Context, undoToken string) (Routine, error)
	ListSources(context.Context) ([]CalendarSource, error)
	UpdateSource(context.Context, UpdateSourceInput) (CalendarSource, error)
	ListFeed(ctx context.Context, start, end string) (Feed, error)
	ListDayCapacity(ctx context.Context, start, end string) (DayCapacityRange, error)
	SuggestSlots(context.Context, SuggestSlotsInput) (SlotSuggestionSet, error)
}

func (s *service) ListRoutines(ctx context.Context) ([]Routine, error) {
	return s.repo.ListRoutines(ctx)
}

func (s *service) CreateRoutine(ctx context.Context, in CreateRoutineInput) (Routine, error) {
	in, err := validateRoutineDefinition(in)
	if err != nil {
		return Routine{}, err
	}
	return s.repo.CreateRoutine(ctx, in)
}

func (s *service) UpdateRoutine(ctx context.Context, in UpdateRoutineInput) (Routine, error) {
	if err := validateRoutineTarget(in.RoutineID, in.ExpectedRevision); err != nil {
		return Routine{}, err
	}
	definition, err := validateRoutineDefinition(in.CreateRoutineInput)
	if err != nil {
		return Routine{}, err
	}
	in.CreateRoutineInput = definition
	return s.repo.UpdateRoutine(ctx, in)
}

func (s *service) EndRoutine(ctx context.Context, routineID string, expectedRevision int64, lastDate string) (Routine, error) {
	if err := validateRoutineTarget(routineID, expectedRevision); err != nil {
		return Routine{}, err
	}
	if !validCivilDate(lastDate) {
		return Routine{}, ErrInvalidAllocation{"last_date", "must be YYYY-MM-DD"}
	}
	return s.repo.EndRoutine(ctx, routineID, expectedRevision, lastDate)
}

func (s *service) DeleteRoutine(ctx context.Context, routineID string, expectedRevision int64) (string, error) {
	if err := validateRoutineTarget(routineID, expectedRevision); err != nil {
		return "", err
	}
	return s.repo.DeleteRoutine(ctx, routineID, expectedRevision)
}

func (s *service) UndoDeleteRoutine(ctx context.Context, undoToken string) (Routine, error) {
	if strings.TrimSpace(undoToken) == "" {
		return Routine{}, ErrInvalidAllocation{"undo_token", "is required"}
	}
	return s.repo.UndoDeleteRoutine(ctx, undoToken)
}

func validateRoutineTarget(routineID string, expectedRevision int64) error {
	if strings.TrimSpace(routineID) == "" {
		return ErrInvalidAllocation{"routine_id", "required"}
	}
	if expectedRevision <= 0 {
		return ErrInvalidAllocation{"expected_revision", "must be positive"}
	}
	return nil
}

// validateRoutineDefinition checks a full routine definition and returns it
// normalized (a fixed routine runs on every chosen weekday).
func validateRoutineDefinition(in CreateRoutineInput) (CreateRoutineInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return in, ErrInvalidAllocation{"title", "required"}
	}
	if in.Kind != "fixed" && in.Kind != "flexible" {
		return in, ErrInvalidAllocation{"kind", "must be fixed or flexible"}
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return in, ErrInvalidAllocation{"timezone", "must be an IANA timezone"}
	}
	if !validCivilDate(in.StartDate) {
		return in, ErrInvalidAllocation{"start_date", "must be YYYY-MM-DD"}
	}
	if in.EndDate != "" && (!validCivilDate(in.EndDate) || in.EndDate < in.StartDate) {
		return in, ErrInvalidAllocation{"end_date", "must be an ordered YYYY-MM-DD date"}
	}
	if len(in.Weekdays) == 0 {
		return in, ErrInvalidAllocation{"weekdays", "choose at least one weekday"}
	}
	seen := map[int]bool{}
	for _, day := range in.Weekdays {
		if day < 1 || day > 7 || seen[day] {
			return in, ErrInvalidAllocation{"weekdays", "must contain unique ISO weekdays from 1 (Monday) through 7 (Sunday)"}
		}
		seen[day] = true
	}
	if !validRoutineStartMinute(int64(in.StartMinute)) {
		return in, ErrInvalidAllocation{"start_minute", "must be within the day"}
	}
	if in.DurationMinutes <= 0 || in.DurationMinutes > 1440-in.StartMinute {
		return in, ErrInvalidAllocation{"duration_minutes", "must fit within the day"}
	}
	if in.Kind == "flexible" && (in.FrequencyPerWeek < 1 || in.FrequencyPerWeek > len(in.Weekdays)) {
		return in, ErrInvalidAllocation{"frequency_per_week", "must fit the eligible weekday count"}
	}
	if in.Kind == "fixed" {
		in.FrequencyPerWeek = len(in.Weekdays)
	}
	return in, nil
}

func (s *service) ListRoutineOccurrences(ctx context.Context, start, end string) ([]RoutineOccurrence, error) {
	if len(start) != 10 || len(end) != 10 || start > end {
		return nil, ErrInvalidAllocation{"date_range", "must be an ordered YYYY-MM-DD range"}
	}
	if _, err := time.Parse("2006-01-02", start); err != nil {
		return nil, ErrInvalidAllocation{"date_range", "must be YYYY-MM-DD"}
	}
	if _, err := time.Parse("2006-01-02", end); err != nil {
		return nil, ErrInvalidAllocation{"date_range", "must be YYYY-MM-DD"}
	}
	return s.repo.ListRoutineOccurrences(ctx, start, end)
}

func (s *service) SkipRoutineOccurrence(ctx context.Context, routineID, localDate string, expectedRevision int64) error {
	if strings.TrimSpace(routineID) == "" {
		return ErrInvalidAllocation{"routine_id", "required"}
	}
	if _, err := time.Parse("2006-01-02", localDate); err != nil {
		return ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	if expectedRevision <= 0 {
		return ErrInvalidAllocation{"expected_revision", "must be positive"}
	}
	return s.repo.SkipRoutineOccurrence(ctx, routineID, localDate, expectedRevision)
}

func (s *service) RescheduleRoutineOccurrence(ctx context.Context, routineID, localDate string, startMinute, expectedRevision int64) error {
	if strings.TrimSpace(routineID) == "" {
		return ErrInvalidAllocation{"routine_id", "required"}
	}
	if _, err := time.Parse("2006-01-02", localDate); err != nil {
		return ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	if !validRoutineStartMinute(startMinute) {
		return ErrInvalidAllocation{"start_minute", "must be within the day"}
	}
	if expectedRevision <= 0 {
		return ErrInvalidAllocation{"expected_revision", "must be positive"}
	}
	return s.repo.RescheduleRoutineOccurrence(ctx, routineID, localDate, int(startMinute), expectedRevision)
}

func validRoutineStartMinute(minute int64) bool {
	return minute >= 0 && minute < 1440
}

type service struct {
	repo         Repository
	apps         AppRegistry
	contributors []FeedContributor
}

// ServiceOption wires a boundary the calendar reads without importing it.
type ServiceOption func(*service)

// WithAppRegistry lists the registered apps that are calendar sources.
func WithAppRegistry(apps AppRegistry) ServiceOption {
	return func(s *service) { s.apps = apps }
}

// WithFeedContributors adds feed items owned by other boundaries.
func WithFeedContributors(contributors ...FeedContributor) ServiceOption {
	return func(s *service) { s.contributors = append(s.contributors, contributors...) }
}

func NewService(repo Repository, options ...ServiceOption) Service {
	s := &service{repo: repo}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *service) appSources(ctx context.Context) ([]AppSource, error) {
	if s.apps == nil {
		return nil, nil
	}
	return s.apps(ctx)
}

func (s *service) ListSources(ctx context.Context) ([]CalendarSource, error) {
	apps, err := s.appSources(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListSources(ctx, apps)
}

func (s *service) UpdateSource(ctx context.Context, in UpdateSourceInput) (CalendarSource, error) {
	if err := validateSourceUpdate(in); err != nil {
		return CalendarSource{}, err
	}
	apps, err := s.appSources(ctx)
	if err != nil {
		return CalendarSource{}, err
	}
	return s.repo.UpdateSource(ctx, in, apps)
}

func (s *service) ListFeed(ctx context.Context, start, end string) (Feed, error) {
	feed, err := s.repo.ListFeed(ctx, start, end)
	if err != nil {
		return Feed{}, err
	}
	location, err := time.LoadLocation(feed.Timezone)
	if err != nil {
		return Feed{}, err
	}
	for _, contribute := range s.contributors {
		items, err := contribute(ctx, start, end, location)
		if err != nil {
			return Feed{}, err
		}
		for _, item := range items {
			item.Counts = false
			feed.Items = append(feed.Items, item)
		}
	}
	sortFeed(feed.Items)
	return feed, nil
}

func (s *service) ListDayCapacity(ctx context.Context, start, end string) (DayCapacityRange, error) {
	return s.repo.ListDayCapacity(ctx, start, end)
}

func (s *service) SuggestSlots(ctx context.Context, in SuggestSlotsInput) (SlotSuggestionSet, error) {
	in, err := validateSuggestSlots(in)
	if err != nil {
		return SlotSuggestionSet{}, err
	}
	return s.repo.SuggestSlots(ctx, in)
}
func (s *service) ListToday(ctx context.Context, date string) (Today, error) {
	return s.repo.ListToday(ctx, date)
}

func (s *service) ListRange(ctx context.Context, start, end string) (DateRange, error) {
	if len(start) != 10 || len(end) != 10 || start > end {
		return DateRange{}, ErrInvalidAllocation{"date_range", "must be an ordered YYYY-MM-DD range"}
	}
	return s.repo.ListRange(ctx, start, end)
}

func (s *service) Create(ctx context.Context, in CreateInput) (Allocation, error) {
	if strings.TrimSpace(in.WorkItemID) == "" {
		return Allocation{}, ErrInvalidAllocation{"work_item_id", "required"}
	}
	if _, err := time.Parse("2006-01-02", in.LocalDate); err != nil {
		return Allocation{}, ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	if in.StartMinutes < 0 || in.StartMinutes >= 1440 || in.Dated && in.StartMinutes != 0 {
		return Allocation{}, ErrInvalidAllocation{"start_minutes", "timed work must begin within the day; dated work has no start time"}
	}
	if in.DurationMinutes <= 0 || in.DurationMinutes > 480 {
		return Allocation{}, ErrInvalidAllocation{"duration_minutes", "must be between 1 and 480"}
	}
	if in.StartMinutes+in.DurationMinutes > 1440 {
		return Allocation{}, ErrInvalidAllocation{"duration_minutes", "must fit within the day"}
	}
	return s.repo.Create(ctx, in)
}

func (s *service) Preview(ctx context.Context, in PreviewInput) (PlacementProposal, error) {
	if strings.TrimSpace(in.WorkItemID) == "" {
		return PlacementProposal{}, ErrInvalidAllocation{"work_item_id", "required"}
	}
	if _, err := time.Parse("2006-01-02", in.LocalDate); err != nil {
		return PlacementProposal{}, ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	if in.StartMinutes < 0 || in.StartMinutes >= 1440 {
		return PlacementProposal{}, ErrInvalidAllocation{"start_minutes", "must be within the day"}
	}
	if in.DurationMinutes <= 0 || in.DurationMinutes > 480 || in.StartMinutes+in.DurationMinutes > 1440 {
		return PlacementProposal{}, ErrInvalidAllocation{"duration_minutes", "must be between 1 and 480 and fit within the day"}
	}
	if _, err := s.repo.WorkItem(ctx, in.WorkItemID); err != nil {
		return PlacementProposal{}, err
	}
	return s.repo.Preview(ctx, in)
}

func (s *service) ApplyProposal(ctx context.Context, in ApplyProposalInput) (Allocation, error) {
	if strings.TrimSpace(in.ProposalID) == "" {
		return Allocation{}, ErrInvalidAllocation{"proposal_id", "required"}
	}
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return Allocation{}, ErrInvalidAllocation{"idempotency_key", "required"}
	}
	if in.ExpectedRevision <= 0 {
		return Allocation{}, ErrInvalidAllocation{"expected_revision", "must be positive"}
	}
	return s.repo.ApplyProposal(ctx, in)
}

func (s *service) PreviewSchedule(ctx context.Context, in SchedulePreviewInput) (ScheduleProposal, error) {
	if err := validateSchedulePreview(in, 200, 28); err != nil {
		return ScheduleProposal{}, err
	}
	return s.repo.PreviewSchedule(ctx, in)
}

func validateSchedulePreview(in SchedulePreviewInput, itemLimit, dayLimit int) error {
	if _, err := time.Parse("2006-01-02", in.LocalDate); err != nil {
		return ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	if in.StartMinutes < 0 || in.StartMinutes >= 1440 {
		return ErrInvalidAllocation{"start_minutes", "must be within the day"}
	}
	if in.HorizonDays < 0 || in.HorizonDays > dayLimit {
		return ErrInvalidAllocation{"horizon_days", fmt.Sprintf("must be between 1 and %d days", dayLimit)}
	}
	if len(in.WorkItemIDs) == 0 || len(in.WorkItemIDs) > itemLimit {
		return ErrInvalidAllocation{"work_item_ids", fmt.Sprintf("must contain between 1 and %d items", itemLimit)}
	}
	seen := make(map[string]bool, len(in.WorkItemIDs))
	for _, id := range in.WorkItemIDs {
		if strings.TrimSpace(id) == "" || seen[id] {
			return ErrInvalidAllocation{"work_item_ids", "must contain unique non-empty ids"}
		}
		seen[id] = true
	}
	for _, policy := range in.WorkPolicies {
		if !seen[policy.WorkItemID] || policy.MinimumChunkMinutes < 0 || policy.MinimumChunkMinutes > 480 || policy.SetupMinutes < 0 || policy.SetupMinutes > 120 {
			return ErrInvalidAllocation{"work_policies", "each policy must name a distinct requested item, with minimum chunk 0–480 and setup 0–120 minutes"}
		}
		delete(seen, policy.WorkItemID)
	}
	return nil
}

func (s *service) ApplyScheduleProposal(ctx context.Context, in ApplyScheduleProposalInput) ([]Allocation, error) {
	if strings.TrimSpace(in.ProposalID) == "" {
		return nil, ErrInvalidAllocation{"proposal_id", "required"}
	}
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return nil, ErrInvalidAllocation{"idempotency_key", "required"}
	}
	if in.ExpectedRevision <= 0 {
		return nil, ErrInvalidAllocation{"expected_revision", "must be positive"}
	}
	return s.repo.ApplyScheduleProposal(ctx, in)
}

func (s *service) CarryForward(ctx context.Context, in CarryForwardInput) (Allocation, error) {
	if strings.TrimSpace(in.AllocationID) == "" {
		return Allocation{}, ErrInvalidAllocation{"allocation_id", "required"}
	}
	if _, err := time.Parse("2006-01-02", in.TargetLocalDate); err != nil {
		return Allocation{}, ErrInvalidAllocation{"target_local_date", "must be YYYY-MM-DD"}
	}
	if in.StartMinutes != nil && (*in.StartMinutes < 0 || *in.StartMinutes >= 1440) {
		return Allocation{}, ErrInvalidAllocation{"start_minutes", "must be within the day"}
	}
	if in.ReasonCode == "" {
		in.ReasonCode = RescheduleDeprioritized
	}
	switch in.ReasonCode {
	case RescheduleInterrupted, RescheduleUnderestimated, RescheduleBlocked, RescheduleDeprioritized, RescheduleExternal:
	default:
		return Allocation{}, ErrInvalidAllocation{"reason_code", "must be interrupted, underestimated, blocked, deprioritized, or external"}
	}
	return s.repo.CarryForward(ctx, in)
}
