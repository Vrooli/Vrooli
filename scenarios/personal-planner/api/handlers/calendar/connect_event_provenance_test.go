package calendar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	vc "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"

	d "personal-planner/internal/calendar"
)

func TestEventProvenanceTypedWireRoundTrip(t *testing.T) {
	t.Parallel()
	created := time.Unix(100, 123).UTC()
	event := d.Event{
		ID: "event-provenance", Title: "Dinner", Subject: "subject", Notes: "notes", Location: "Kitchen",
		EventKind: "prep",
		MealOrigin: &d.MealOrigin{
			WorkspaceID: "ws-1", PlannedDate: "2026-10-04", Slot: "dinner", Purpose: "prep",
			PlanRevision: "7", RecipeID: "recipe-1", RecipeRevision: "3", MethodID: "method-1", Timezone: "America/New_York",
		},
		NutritionOrigin: &d.NutritionOrigin{
			ContractVersion: 1, WorkspaceID: "ws-2", SourceEventID: "source-1", EventKind: "prep",
			PlanRevision: "12", RecipeID: "recipe-2", RecipeRevision: "4",
		},
		Availability: "busy", Timezone: "America/New_York", AllDay: true,
		StartDate: "2026-10-04", EndDateExclusive: "2026-10-07",
		Provider: "native", ProviderCalendarID: "cal-1", ProviderEventID: "remote-1", OccurrenceID: "occ-1",
		Revision: 5, Canceled: true, CreatedAt: created, UpdatedAt: created.Add(time.Minute),
	}
	wire := eventToProto(event)
	if wire.GetEventKind() != event.EventKind || wire.GetMealOrigin() == nil || wire.GetNutritionOrigin() == nil {
		t.Fatalf("typed provenance missing: %#v", wire)
	}
	if got := wire.GetMealOrigin(); got.WorkspaceId != "ws-1" || got.PlannedDate != "2026-10-04" || got.Slot != "dinner" || got.Purpose != "prep" || got.PlanRevision != "7" || got.RecipeId != "recipe-1" || got.RecipeRevision != "3" || got.MethodId != "method-1" || got.Timezone != "America/New_York" {
		t.Fatalf("meal origin mismatch: %#v", got)
	}
	if got := wire.GetNutritionOrigin(); got.ContractVersion != 1 || got.WorkspaceId != "ws-2" || got.SourceEventId != "source-1" || got.EventKind != "prep" || got.PlanRevision != "12" || got.RecipeId != "recipe-2" || got.RecipeRevision != "4" {
		t.Fatalf("nutrition origin mismatch: %#v", got)
	}
	roundTrip := eventFromProto(wire)
	if roundTrip.EventKind != event.EventKind || roundTrip.MealOrigin == nil || *roundTrip.MealOrigin != *event.MealOrigin || roundTrip.NutritionOrigin == nil || *roundTrip.NutritionOrigin != *event.NutritionOrigin {
		t.Fatalf("roundtrip provenance mismatch: %#v", roundTrip)
	}
	if roundTrip.ID != event.ID || roundTrip.StartDate != event.StartDate || roundTrip.EndDateExclusive != event.EndDateExclusive || roundTrip.Location != event.Location || roundTrip.ProviderEventID != event.ProviderEventID || roundTrip.OccurrenceID != event.OccurrenceID {
		t.Fatalf("roundtrip fields mismatch: %#v", roundTrip)
	}

	absent := eventFromProto(eventToProto(d.Event{ID: "plain", EventKind: "personal"}))
	if absent.MealOrigin != nil || absent.NutritionOrigin != nil || absent.EventKind != "personal" {
		t.Fatalf("absence not preserved: %#v", absent)
	}
	unknown := eventFromProto(&v.CalendarEvent{Id: "unknown", EventKind: "mystery"})
	if unknown.EventKind != "mystery" {
		t.Fatalf("unknown kind was not preserved by mapping: %#v", unknown)
	}
	if got := eventFromProto(nil); got != (d.Event{}) {
		t.Fatalf("nil event mapping = %#v", got)
	}
}

func TestCalendarEventConnectProvenanceSemantics(t *testing.T) {
	repository := &httpEventRepository{events: map[string]d.Event{}, eventKeys: map[string]string{}}
	router := mux.NewRouter()
	path, handler := vc.NewCalendarServiceHandler(NewConnectHandler(Deps{Events: d.NewEventService(repository)}))
	router.PathPrefix(path).Handler(handler)
	server := httptest.NewServer(router)
	defer server.Close()
	client := vc.NewCalendarServiceClient(http.DefaultClient, server.URL)
	ctx := context.Background()

	origin := &v.NutritionOrigin{
		ContractVersion: 1, WorkspaceId: "ws-1", SourceEventId: "source-1", EventKind: "meal",
		PlanRevision: "9", RecipeId: "recipe-1", RecipeRevision: "2",
	}
	createdResp, err := client.CreateEvent(ctx, connect.NewRequest(&v.CreateEventRequest{
		IdempotencyKey: "synthetic-provenance-key",
		Event: &v.CalendarEvent{
			Title: "Synthetic meal", Subject: "owner", Availability: "busy", Timezone: "America/New_York",
			AllDay: true, StartDate: "2026-10-04", EndDateExclusive: "2026-10-07",
			EventKind: "meal", NutritionOrigin: origin,
		},
	}))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	created := createdResp.Msg.Event
	if created.GetNutritionOrigin() == nil || created.GetNutritionOrigin().GetSourceEventId() != "source-1" || created.GetEventKind() != "meal" || created.GetMealOrigin() != nil {
		t.Fatalf("create did not preserve provenance: %#v", created)
	}
	gotResp, err := client.GetEvent(ctx, connect.NewRequest(&v.GetEventRequest{EventId: created.Id}))
	if err != nil || gotResp.Msg.Event.GetNutritionOrigin() == nil || gotResp.Msg.Event.GetNutritionOrigin().GetPlanRevision() != "9" {
		t.Fatalf("get provenance err=%v event=%#v", err, gotResp)
	}
	statusResp, err := client.GetEventCommandStatus(ctx, connect.NewRequest(&v.GetEventCommandStatusRequest{IdempotencyKey: "synthetic-provenance-key"}))
	if err != nil || statusResp.Msg.Event.Id != created.Id || statusResp.Msg.Event.GetNutritionOrigin() == nil {
		t.Fatalf("idempotency status err=%v event=%#v", err, statusResp)
	}
	listed, err := client.ListEvents(ctx, connect.NewRequest(&v.ListEventsRequest{StartLocalDate: "2026-10-05", EndLocalDate: "2026-10-05"}))
	if err != nil || len(listed.Msg.Events) != 1 || listed.Msg.Events[0].GetNutritionOrigin() == nil {
		t.Fatalf("date-span list err=%v events=%#v", err, listed)
	}

	canceledResp, err := client.SetEventCanceled(ctx, connect.NewRequest(&v.SetEventCanceledRequest{EventId: created.Id, ExpectedRevision: 1, Canceled: true}))
	if err != nil || !canceledResp.Msg.Event.Canceled || canceledResp.Msg.Event.GetNutritionOrigin() == nil {
		t.Fatalf("cancel err=%v event=%#v", err, canceledResp)
	}

	_, err = client.UpdateEvent(ctx, connect.NewRequest(&v.UpdateEventRequest{
		ExpectedRevision: 2,
		Event: &v.CalendarEvent{
			Id: created.Id, Title: "rewrite", Availability: "busy", Timezone: "America/New_York",
			AllDay: true, StartDate: "2026-10-04", EndDateExclusive: "2026-10-07",
			EventKind: "meal", NutritionOrigin: origin,
		},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("immutable nutrition origin update code=%s err=%v", connect.CodeOf(err), err)
	}
	_, err = client.CreateEvent(ctx, connect.NewRequest(&v.CreateEventRequest{
		IdempotencyKey: "synthetic-unknown-kind",
		Event: &v.CalendarEvent{
			Title: "Unknown", Availability: "busy", Timezone: "America/New_York", AllDay: true,
			StartDate: "2026-10-04", EndDateExclusive: "2026-10-07", EventKind: "mystery",
		},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown kind code=%s err=%v", connect.CodeOf(err), err)
	}

	_, err = client.UpdateEvent(ctx, connect.NewRequest(&v.UpdateEventRequest{
		ExpectedRevision: 1,
		Event: &v.CalendarEvent{
			Id: created.Id, Title: "stale", Availability: "busy", Timezone: "America/New_York",
			AllDay: true, StartDate: "2026-10-04", EndDateExclusive: "2026-10-07",
		},
	}))
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale revision code=%s err=%v", connect.CodeOf(err), err)
	}
	_, err = client.GetEvent(ctx, connect.NewRequest(&v.GetEventRequest{EventId: "missing"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("not found code=%s err=%v", connect.CodeOf(err), err)
	}
	repository.createErr = d.ErrEventOwnerRequired{}
	_, err = client.CreateEvent(ctx, connect.NewRequest(&v.CreateEventRequest{
		IdempotencyKey: "synthetic-owner",
		Event: &v.CalendarEvent{
			Title: "Owner", Availability: "busy", Timezone: "America/New_York", AllDay: true,
			StartDate: "2026-10-04", EndDateExclusive: "2026-10-07",
		},
	}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("owner required code=%s err=%v", connect.CodeOf(err), err)
	}
}
