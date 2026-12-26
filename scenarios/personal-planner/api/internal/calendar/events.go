package calendar

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
)

// MealOrigin pins the Nooch proposal selected when the calendar event was created.
type MealOrigin struct {
	WorkspaceID    string `json:"workspace_id"`
	PlannedDate    string `json:"planned_date"`
	Slot           string `json:"slot"`
	Purpose        string `json:"purpose"`
	PlanRevision   string `json:"plan_revision"`
	RecipeID       string `json:"recipe_id"`
	RecipeRevision string `json:"recipe_revision"`
	MethodID       string `json:"method_id,omitempty"`
	Timezone       string `json:"timezone"`
}

// NutritionOrigin is the versioned provenance supplied by Nutrition Planner.
// It remains immutable after event creation so edits cannot rewrite history.
type NutritionOrigin struct {
	ContractVersion int    `json:"contract_version"`
	WorkspaceID     string `json:"workspace_id"`
	SourceEventID   string `json:"source_event_id"`
	EventKind       string `json:"event_kind"`
	PlanRevision    string `json:"plan_revision"`
	RecipeID        string `json:"recipe_id,omitempty"`
	RecipeRevision  string `json:"recipe_revision,omitempty"`
}

// Event is a native calendar entry. All-day dates are civil dates with an
// exclusive end; timed values are RFC3339 instants interpreted in Timezone.
type Event struct {
	ID                 string           `json:"id"`
	Title              string           `json:"title"`
	Subject            string           `json:"subject"`
	Notes              string           `json:"notes"`
	Location           string           `json:"location,omitempty"`
	EventKind          string           `json:"event_kind,omitempty"`
	MealOrigin         *MealOrigin      `json:"meal_origin,omitempty"`
	NutritionOrigin    *NutritionOrigin `json:"nutrition_origin,omitempty"`
	Availability       string           `json:"availability"`
	Timezone           string           `json:"timezone"`
	AllDay             bool             `json:"all_day"`
	StartDate          string           `json:"start_date"`
	EndDateExclusive   string           `json:"end_date_exclusive"`
	StartAt            string           `json:"start_at"`
	EndAt              string           `json:"end_at"`
	Provider           string           `json:"provider"`
	ProviderCalendarID string           `json:"provider_calendar_id"`
	ProviderEventID    string           `json:"provider_event_id"`
	OccurrenceID       string           `json:"occurrence_id"`
	Canceled           bool             `json:"canceled,omitempty"`
	Revision           int64            `json:"revision"`
	CreatedAt          time.Time        `json:"created_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
}

type CreateEventInput struct {
	Event
	IdempotencyKey string `json:"idempotency_key"`
}

type UpdateEventInput struct {
	Event
	ExpectedRevision int64 `json:"expected_revision"`
}

type EventRepository interface {
	ListEvents(context.Context, string, string) ([]Event, error)
	GetEvent(context.Context, string) (Event, error)
	GetEventByIdempotencyKey(context.Context, string) (Event, error)
	CreateEvent(context.Context, CreateEventInput) (Event, error)
	UpdateEvent(context.Context, UpdateEventInput) (Event, error)
	SetEventCanceled(context.Context, string, int64, bool) (Event, error)
}

type EventService interface {
	List(context.Context, string, string) ([]Event, error)
	Get(context.Context, string) (Event, error)
	GetByIdempotencyKey(context.Context, string) (Event, error)
	Create(context.Context, CreateEventInput) (Event, error)
	Update(context.Context, UpdateEventInput) (Event, error)
	SetCanceled(context.Context, string, int64, bool) (Event, error)
}

type eventService struct{ repo EventRepository }

func NewEventService(repo EventRepository) EventService { return &eventService{repo: repo} }

func eventOwnerSubject(ctx context.Context) string {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok {
		return ""
	}
	return principal.OwnerSubject()
}

func (s *eventService) List(ctx context.Context, start, end string) ([]Event, error) {
	if !validCivilDate(start) || !validCivilDate(end) || end < start {
		return nil, ErrInvalidAllocation{"date_range", "must be an ordered YYYY-MM-DD range"}
	}
	return s.repo.ListEvents(ctx, start, end)
}

func (s *eventService) Get(ctx context.Context, id string) (Event, error) {
	if strings.TrimSpace(id) == "" {
		return Event{}, ErrInvalidAllocation{"event_id", "required"}
	}
	return s.repo.GetEvent(ctx, id)
}

func (s *eventService) GetByIdempotencyKey(ctx context.Context, key string) (Event, error) {
	if strings.TrimSpace(key) == "" {
		return Event{}, ErrInvalidAllocation{"idempotency_key", "required"}
	}
	return s.repo.GetEventByIdempotencyKey(ctx, key)
}

func (s *eventService) Create(ctx context.Context, in CreateEventInput) (Event, error) {
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return Event{}, ErrInvalidAllocation{"idempotency_key", "required"}
	}
	normalizeEventKind(&in.Event)
	if err := validateEvent(in.Event); err != nil {
		return Event{}, err
	}
	if err := validateNutritionOrigin(in.Event); err != nil {
		return Event{}, err
	}
	return s.repo.CreateEvent(ctx, in)
}

func normalizeEventKind(e *Event) {
	e.Location = strings.TrimSpace(e.Location)
	if e.EventKind != "" {
		return
	}
	switch {
	case e.NutritionOrigin != nil:
		e.EventKind = e.NutritionOrigin.EventKind
	case e.MealOrigin != nil && e.MealOrigin.Purpose != "":
		e.EventKind = e.MealOrigin.Purpose
	default:
		e.EventKind = "personal"
	}
}

func (s *eventService) Update(ctx context.Context, in UpdateEventInput) (Event, error) {
	if strings.TrimSpace(in.ID) == "" {
		return Event{}, ErrInvalidAllocation{"event_id", "required"}
	}
	if in.ExpectedRevision <= 0 {
		return Event{}, ErrInvalidAllocation{"expected_revision", "must be positive"}
	}
	if err := validateEvent(in.Event); err != nil {
		return Event{}, err
	}
	if in.NutritionOrigin != nil {
		return Event{}, ErrInvalidAllocation{"nutrition_origin", "is immutable after event creation"}
	}
	in.Location = strings.TrimSpace(in.Location)
	return s.repo.UpdateEvent(ctx, in)
}

func (s *eventService) SetCanceled(ctx context.Context, id string, expectedRevision int64, canceled bool) (Event, error) {
	if strings.TrimSpace(id) == "" || expectedRevision <= 0 {
		return Event{}, ErrInvalidAllocation{"event", "event ID and positive expected revision are required"}
	}
	return s.repo.SetEventCanceled(ctx, id, expectedRevision, canceled)
}

const maxEventLocationBytes = 500

func validateEvent(e Event) error {
	if e.EventKind != "" && e.EventKind != "personal" && e.EventKind != "meal" && e.EventKind != "prep" && e.EventKind != "cook" && e.EventKind != "shopping" && e.EventKind != "fast" {
		return ErrInvalidAllocation{"event_kind", "must be personal, meal, prep, cook, shopping, or fast"}
	}
	if strings.TrimSpace(e.Title) == "" {
		return ErrInvalidAllocation{"title", "required"}
	}
	if len(e.Location) > maxEventLocationBytes {
		return ErrInvalidAllocation{"location", fmt.Sprintf("must be at most %d bytes", maxEventLocationBytes)}
	}
	if e.Availability != "busy" && e.Availability != "free" {
		return ErrInvalidAllocation{"availability", "must be busy or free"}
	}
	if _, err := time.LoadLocation(e.Timezone); err != nil {
		return ErrInvalidAllocation{"timezone", "must be an IANA timezone"}
	}
	if e.AllDay {
		if !validCivilDate(e.StartDate) || !validCivilDate(e.EndDateExclusive) || e.EndDateExclusive <= e.StartDate {
			return ErrInvalidAllocation{"date_range", "all-day events require an ordered start date and exclusive end date"}
		}
		if e.StartAt != "" || e.EndAt != "" {
			return ErrInvalidAllocation{"time_range", "all-day events cannot include timed instants"}
		}
		return nil
	}
	start, startErr := time.Parse(time.RFC3339Nano, e.StartAt)
	end, endErr := time.Parse(time.RFC3339Nano, e.EndAt)
	if startErr != nil || endErr != nil || !end.After(start) {
		return ErrInvalidAllocation{"time_range", "timed events require an ordered RFC3339 instant interval"}
	}
	if e.StartDate != "" || e.EndDateExclusive != "" {
		return ErrInvalidAllocation{"date_range", "timed events use instants, not all-day dates"}
	}
	return nil
}

func validateNutritionOrigin(e Event) error {
	if e.NutritionOrigin == nil {
		if e.EventKind != "" && e.EventKind != "personal" && e.MealOrigin == nil {
			return ErrInvalidAllocation{"nutrition_origin", "required for typed Nutrition Planner events"}
		}
		if e.MealOrigin != nil && e.EventKind != "" && e.EventKind != e.MealOrigin.Purpose {
			return ErrInvalidAllocation{"event_kind", "must match legacy meal_origin.purpose"}
		}
		return nil
	}
	if e.MealOrigin != nil {
		return ErrInvalidAllocation{"nutrition_origin", "cannot be combined with legacy meal_origin"}
	}
	o := e.NutritionOrigin
	if o.ContractVersion != 1 || !mealWorkspacePattern.MatchString(o.WorkspaceID) || strings.TrimSpace(o.SourceEventID) == "" || len(o.SourceEventID) > 240 || !positiveMealRevision(o.PlanRevision) {
		return ErrInvalidAllocation{"nutrition_origin", "requires contract_version 1, workspace_id, source_event_id, and positive plan_revision"}
	}
	if o.EventKind != "meal" && o.EventKind != "prep" && o.EventKind != "cook" && o.EventKind != "shopping" && o.EventKind != "fast" {
		return ErrInvalidAllocation{"nutrition_origin.event_kind", "must be meal, prep, cook, shopping, or fast"}
	}
	if e.EventKind != "" && e.EventKind != o.EventKind {
		return ErrInvalidAllocation{"event_kind", "must match nutrition_origin.event_kind"}
	}
	if o.EventKind == "fast" {
		if o.RecipeID != "" || o.RecipeRevision != "" {
			return ErrInvalidAllocation{"nutrition_origin", "fast events cannot have recipe identity"}
		}
		if e.AllDay {
			return ErrInvalidAllocation{"fast", "must be a timed interval"}
		}
	} else if o.EventKind == "meal" || o.EventKind == "prep" || o.EventKind == "cook" {
		if (o.RecipeID == "") != (o.RecipeRevision == "") || len(o.RecipeID) > 240 || o.RecipeID != "" && (strings.TrimSpace(o.RecipeID) == "" || !positiveMealRevision(o.RecipeRevision)) {
			return ErrInvalidAllocation{"nutrition_origin", "optional recipe identity requires recipe_id and positive recipe_revision together"}
		}
	} else if o.RecipeID != "" || o.RecipeRevision != "" {
		return ErrInvalidAllocation{"nutrition_origin", "shopping events cannot have recipe identity"}
	}
	return nil
}

func validCivilDate(value string) bool {
	t, err := time.Parse("2006-01-02", value)
	return err == nil && t.Format("2006-01-02") == value
}

type ErrEventNotFound struct{ ID string }

func (e ErrEventNotFound) Error() string { return fmt.Sprintf("calendar event %q not found", e.ID) }

type ErrEventOwnerRequired struct{}

func (ErrEventOwnerRequired) Error() string { return "verified calendar event owner required" }

type ErrEventRevisionConflict struct{ Expected, Current int64 }

func (e ErrEventRevisionConflict) Error() string {
	return fmt.Sprintf("calendar event changed from revision %d to %d; reload before editing", e.Expected, e.Current)
}

type ErrEventIdempotencyConflict struct{ Key string }

func (e ErrEventIdempotencyConflict) Error() string {
	return fmt.Sprintf("idempotency key %q was already used for a different event", e.Key)
}

type ErrEventIdentityConflict struct{ Provider, CalendarID, EventID, OccurrenceID string }

func (e ErrEventIdentityConflict) Error() string {
	return fmt.Sprintf("provider event identity %s/%s/%s/%s already exists with different content", e.Provider, e.CalendarID, e.EventID, e.OccurrenceID)
}
