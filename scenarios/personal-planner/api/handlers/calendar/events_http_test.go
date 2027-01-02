package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	d "personal-planner/internal/calendar"

	"github.com/gorilla/mux"
)

func TestCalendarEventErrorBoundaryReturnsSafeCategorizedResponses(t *testing.T) {
	// Given domain failures with private identifiers or repository details,
	// when the calendar REST boundary writes the response,
	// then it returns the expected safe category without those details.
	cases := []struct {
		name       string
		err        error
		status     int
		code       string
		privateBit string
	}{
		{name: "invalid input", err: d.ErrInvalidAllocation{Field: "secret-field", Reason: "secret-reason"}, status: http.StatusBadRequest, code: "invalid_request", privateBit: "secret-"},
		{name: "missing event", err: d.ErrEventNotFound{ID: "secret-event-id"}, status: http.StatusNotFound, code: "not_found", privateBit: "secret-event-id"},
		{name: "revision conflict", err: d.ErrEventRevisionConflict{Expected: 7, Current: 99}, status: http.StatusConflict, code: "aborted", privateBit: "99"},
		{name: "idempotency conflict", err: d.ErrEventIdempotencyConflict{Key: "secret-request-key"}, status: http.StatusConflict, code: "already_exists", privateBit: "secret-request-key"},
		{name: "provider identity conflict", err: d.ErrEventIdentityConflict{Provider: "secret-provider", CalendarID: "secret-calendar", EventID: "secret-event", OccurrenceID: "secret-occurrence"}, status: http.StatusConflict, code: "already_exists", privateBit: "secret-"},
		{name: "unknown repository failure", err: errors.New("secret database detail"), status: http.StatusInternalServerError, code: "internal", privateBit: "secret database detail"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			writeEventError(response, tc.err)

			var envelope struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("expected the shared error envelope: %v body=%s", err, response.Body.String())
			}
			if response.Code != tc.status || envelope.Code != tc.code {
				t.Fatalf("status/code=%d/%q, want %d/%q", response.Code, envelope.Code, tc.status, tc.code)
			}
			if strings.Contains(response.Body.String(), tc.privateBit) {
				t.Fatalf("response leaked private error detail %q: %s", tc.privateBit, response.Body.String())
			}
		})
	}
}

type httpEventRepository struct {
	events      map[string]d.Event
	eventKeys   map[string]string
	createErr   error
	createCalls int
}

func (r *httpEventRepository) ListEvents(_ context.Context, start, end string) ([]d.Event, error) {
	var out []d.Event
	for _, event := range r.events {
		if event.AllDay && event.StartDate <= end && event.EndDateExclusive > start {
			out = append(out, event)
		}
	}
	return out, nil
}
func (r *httpEventRepository) GetEvent(_ context.Context, id string) (d.Event, error) {
	event, ok := r.events[id]
	if !ok {
		return d.Event{}, d.ErrEventNotFound{ID: id}
	}
	return event, nil
}
func (r *httpEventRepository) GetEventByIdempotencyKey(_ context.Context, key string) (d.Event, error) {
	return r.GetEvent(context.Background(), r.eventKeys[key])
}
func (r *httpEventRepository) CreateEvent(_ context.Context, input d.CreateEventInput) (d.Event, error) {
	r.createCalls++
	if r.createErr != nil {
		return d.Event{}, r.createErr
	}
	event := input.Event
	event.ID, event.Revision = "event-http-1", 1
	event.CreatedAt, event.UpdatedAt = time.Unix(1, 0), time.Unix(1, 0)
	r.events[event.ID] = event
	if r.eventKeys == nil {
		r.eventKeys = map[string]string{}
	}
	r.eventKeys[input.IdempotencyKey] = event.ID
	return event, nil
}

func (r *httpEventRepository) SetEventCanceled(_ context.Context, id string, revision int64, canceled bool) (d.Event, error) {
	event, ok := r.events[id]
	if !ok {
		return d.Event{}, d.ErrEventNotFound{ID: id}
	}
	event.Revision, event.Canceled = revision+1, canceled
	r.events[id] = event
	return event, nil
}

func TestCalendarEventHTTPOwnerRequiredIsUnauthenticatedAndDoesNotInsert(t *testing.T) {
	repository := &httpEventRepository{events: map[string]d.Event{}, eventKeys: map[string]string{}, createErr: d.ErrEventOwnerRequired{}}
	router := mux.NewRouter()
	mountEventRoutes(router, d.NewEventService(repository))
	body := `{"title":"Synthetic trip","subject":"owner","availability":"busy","timezone":"America/New_York","all_day":true,"start_date":"2026-10-04","end_date_exclusive":"2026-10-07","idempotency_key":"synthetic-owner-required"}`
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/calendar/events", strings.NewReader(body)))
	var envelope struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("owner rejection should use the typed error envelope: %v body=%s", err, response.Body.String())
	}
	if response.Code != http.StatusUnauthorized || envelope.Code != "unauthenticated" || envelope.Message != "verified calendar event owner required" {
		t.Fatalf("owner rejection status=%d envelope=%#v", response.Code, envelope)
	}
	if repository.createCalls != 1 || len(repository.events) != 0 || len(repository.eventKeys) != 0 {
		t.Fatalf("owner rejection must not insert an event: calls=%d events=%d keys=%d", repository.createCalls, len(repository.events), len(repository.eventKeys))
	}
}
func (r *httpEventRepository) UpdateEvent(_ context.Context, input d.UpdateEventInput) (d.Event, error) {
	current, ok := r.events[input.ID]
	if !ok {
		return d.Event{}, d.ErrEventNotFound{ID: input.ID}
	}
	if current.Revision != input.ExpectedRevision {
		return d.Event{}, d.ErrEventRevisionConflict{Expected: input.ExpectedRevision, Current: current.Revision}
	}
	event := input.Event
	event.ID, event.Revision, event.CreatedAt, event.UpdatedAt = current.ID, current.Revision+1, current.CreatedAt, current.UpdatedAt.Add(time.Minute)
	r.events[event.ID] = event
	return event, nil
}

func TestCalendarEventHTTPCreateEditReopenAndList(t *testing.T) {
	repository := &httpEventRepository{events: map[string]d.Event{}}
	router := mux.NewRouter()
	mountEventRoutes(router, d.NewEventService(repository))
	createBody := `{"title":"Synthetic trip","subject":"owner","availability":"busy","timezone":"America/New_York","all_day":true,"start_date":"2026-10-04","end_date_exclusive":"2026-10-07","idempotency_key":"synthetic-http-1"}`
	createdResponse := httptest.NewRecorder()
	router.ServeHTTP(createdResponse, httptest.NewRequest(http.MethodPost, "/api/v1/calendar/events", strings.NewReader(createBody)))
	if createdResponse.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", createdResponse.Code, createdResponse.Body.String())
	}
	var created d.Event
	if err := json.Unmarshal(createdResponse.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	statusResponse := httptest.NewRecorder()
	router.ServeHTTP(statusResponse, httptest.NewRequest(http.MethodGet, "/api/v1/calendar/event-commands/synthetic-http-1", nil))
	var statusEvent d.Event
	if statusResponse.Code != http.StatusOK || json.Unmarshal(statusResponse.Body.Bytes(), &statusEvent) != nil || statusEvent.ID != created.ID {
		t.Fatalf("idempotency readback status=%d event=%#v body=%s", statusResponse.Code, statusEvent, statusResponse.Body.String())
	}
	editBody := `{"title":"Synthetic trip edited","subject":"owner","availability":"busy","timezone":"America/New_York","all_day":true,"start_date":"2026-10-04","end_date_exclusive":"2026-10-07","expected_revision":1}`
	editResponse := httptest.NewRecorder()
	router.ServeHTTP(editResponse, httptest.NewRequest(http.MethodPut, "/api/v1/calendar/events/"+created.ID, strings.NewReader(editBody)))
	if editResponse.Code != http.StatusOK {
		t.Fatalf("edit status=%d body=%s", editResponse.Code, editResponse.Body.String())
	}
	readResponse := httptest.NewRecorder()
	router.ServeHTTP(readResponse, httptest.NewRequest(http.MethodGet, "/api/v1/calendar/events/"+created.ID, nil))
	var reopened d.Event
	if readResponse.Code != http.StatusOK || json.Unmarshal(readResponse.Body.Bytes(), &reopened) != nil || reopened.ID != created.ID || reopened.Revision != 2 || reopened.Title != "Synthetic trip edited" {
		t.Fatalf("reopen status=%d event=%#v body=%s", readResponse.Code, reopened, readResponse.Body.String())
	}
	listResponse := httptest.NewRecorder()
	router.ServeHTTP(listResponse, httptest.NewRequest(http.MethodGet, "/api/v1/calendar/events?start_local_date=2026-10-05&end_local_date=2026-10-05", nil))
	var listed eventListResponse
	if listResponse.Code != http.StatusOK || json.Unmarshal(listResponse.Body.Bytes(), &listed) != nil || len(listed.Events) != 1 || listed.Events[0].ID != created.ID {
		t.Fatalf("list status=%d events=%#v body=%s", listResponse.Code, listed.Events, listResponse.Body.String())
	}
}

func TestCalendarEventHTTPRejectsStaleRevision(t *testing.T) {
	repository := &httpEventRepository{events: map[string]d.Event{"event-1": {
		ID: "event-1", Title: "Original", Subject: "owner", Availability: "busy", Timezone: "America/New_York",
		AllDay: true, StartDate: "2026-10-04", EndDateExclusive: "2026-10-05", Revision: 3,
	}}}
	router := mux.NewRouter()
	mountEventRoutes(router, d.NewEventService(repository))
	body := `{"title":"stale edit","subject":"owner","availability":"busy","timezone":"America/New_York","all_day":true,"start_date":"2026-10-04","end_date_exclusive":"2026-10-05","expected_revision":2}`
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/v1/calendar/events/event-1", strings.NewReader(body)))
	if response.Code != http.StatusConflict {
		t.Fatalf("stale edit status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestCalendarInvalidCommandsReturnOnlyTheDeclaredEnvelope(t *testing.T) {
	repository := &httpEventRepository{events: map[string]d.Event{}, eventKeys: map[string]string{}}
	router := mux.NewRouter()
	mountEventRoutes(router, d.NewEventService(repository))
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/calendar/events"},
		{http.MethodPut, "/api/v1/calendar/events/synthetic"},
		{http.MethodPost, "/api/v1/calendar/events/synthetic/cancel"},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			for _, body := range []string{"null", "{", `{"unexpected":"private-detail"}`, "{} {}", "{}" + strings.Repeat(" ", 1<<20) + "{}"} {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(route.method, route.path, strings.NewReader(body)))
				var envelope struct{ Code, Message string }
				if w.Code != http.StatusBadRequest || w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Code != "invalid_request" || envelope.Message == "" || strings.Contains(w.Body.String(), "private-detail") {
					t.Fatalf("invalid command produced %d %q", w.Code, w.Body.String())
				}
			}
		})
	}
	if len(repository.events) != 0 {
		t.Fatal("an invalid command persisted an event")
	}
}
