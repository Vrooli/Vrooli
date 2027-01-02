package timerequests

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/servicetoken"
	requestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	requestsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
)

type plannerStub struct {
	requestsconnect.UnimplementedTimeRequestServiceHandler
	auth string
	got  *requestsv1.UpsertTimeRequestRequest
	err  error
}

func (s *plannerStub) UpsertTimeRequest(_ context.Context, req *connect.Request[requestsv1.UpsertTimeRequestRequest]) (*connect.Response[requestsv1.UpsertTimeRequestResponse], error) {
	s.auth, s.got = req.Header().Get("Authorization"), req.Msg
	if s.err != nil {
		return nil, s.err
	}
	return connect.NewResponse(&requestsv1.UpsertTimeRequestResponse{Request: &requestsv1.TimeRequestView{
		Id: "r1", ExternalId: req.Msg.ExternalId, State: requestsv1.TimeRequestState_TIME_REQUEST_STATE_PLACED, PlannerReminds: true, Minutes: 45,
		Placements: []*requestsv1.TimeRequestPlacement{{LocalDate: "2026-12-21", StartMinute: 1080, Minutes: 45}}, Revision: 7,
	}}), nil
}

func (s *plannerStub) ListTimeRequests(context.Context, *connect.Request[requestsv1.ListTimeRequestsRequest]) (*connect.Response[requestsv1.ListTimeRequestsResponse], error) {
	return connect.NewResponse(&requestsv1.ListTimeRequestsResponse{Revision: 9, Requests: []*requestsv1.TimeRequestView{
		{ExternalId: "a", State: requestsv1.TimeRequestState_TIME_REQUEST_STATE_WAITING_FOR_OWNER},
	}}), nil
}

func fixture(t *testing.T, stub *plannerStub, credential func() (string, error)) *Client {
	t.Helper()
	_, handler := requestsconnect.NewTimeRequestServiceHandler(stub)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient("nutrition-planner", func(context.Context) (string, error) { return credential() },
		WithBaseURL(func(context.Context) (string, error) { return server.URL, nil }),
		WithTokenOptions(servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{AccessToken: "app-token", ExpiresAt: time.Now().Add(10 * time.Minute),
				Subject: Principal("nutrition-planner"), Audience: Audience, Scopes: []string{Scope}}, nil
		})))
}

func TestUpsertSendsTheRequestUnderTheAppTokenAndReadsWhereItWent(t *testing.T) {
	stub := &plannerStub{}
	client := fixture(t, stub, func() (string, error) { return "cred", nil })
	needsMe := true
	view, err := client.Upsert(context.Background(), Request{ExternalID: "prep-1", SourceRevision: "r3", Title: "Meal prep", Kind: "meal_prep",
		DueDate: "2026-12-21", NeedsMe: &needsMe, AskFirst: true,
		Preferred: []Window{{Weekdays: []int{6, 7}, StartMinute: 1020, EndMinute: 1200, Strength: 0.6}}})
	if err != nil {
		t.Fatal(err)
	}
	got := stub.got
	if stub.auth != "Bearer app-token" || got.GetExternalId() != "prep-1" || got.GetKind() != "meal_prep" || got.GetDueLocalDate() != "2026-12-21" ||
		!got.GetNeedsMe() || got.GetPlacementHint() != requestsv1.PlacementHint_PLACEMENT_HINT_ASK || len(got.GetPreferred()) != 1 ||
		got.GetPreferred()[0].GetStrength() != 0.6 || len(got.GetPreferred()[0].GetWeekdays()) != 2 {
		t.Fatalf("auth=%q request=%+v", stub.auth, got)
	}
	if view.State != StatePlaced || !PlannerReminds(view, err) || len(view.Placements) != 1 || view.Placements[0].StartMinute != 1080 || view.Revision != 7 {
		t.Fatalf("view = %+v", view)
	}
}

func TestListReturnsChangesAndTheNextRevision(t *testing.T) {
	client := fixture(t, &plannerStub{}, func() (string, error) { return "cred", nil })
	views, next, err := client.List(context.Background(), 4)
	if err != nil || next != 9 || len(views) != 1 || views[0].State != StateWaiting {
		t.Fatalf("views=%+v next=%d err=%v", views, next, err)
	}
}

// An app falls back to its own reminders whenever Planner cannot take the
// request, and stops retrying when Planner refused it.
func TestFailuresSayWhetherPlannerWasThere(t *testing.T) {
	missing := fixture(t, &plannerStub{}, func() (string, error) { return "", errors.New("no such entry") })
	view, err := missing.Upsert(context.Background(), Request{ExternalID: "x", SourceRevision: "1", Title: "t", Kind: "meal_prep"})
	if !errors.Is(err, ErrPlannerUnavailable) || !errors.Is(err, servicetoken.ErrNotIssued) || PlannerReminds(view, err) {
		t.Fatalf("no credential: %v", err)
	}
	down := fixture(t, &plannerStub{err: connect.NewError(connect.CodeUnavailable, errors.New("starting"))}, func() (string, error) { return "cred", nil })
	if _, err := down.Upsert(context.Background(), Request{ExternalID: "x"}); !errors.Is(err, ErrPlannerUnavailable) {
		t.Fatalf("unavailable: %v", err)
	}
	refused := fixture(t, &plannerStub{err: connect.NewError(connect.CodeInvalidArgument, errors.New("kind"))}, func() (string, error) { return "cred", nil })
	if _, err := refused.Upsert(context.Background(), Request{ExternalID: "x"}); !errors.Is(err, ErrRefused) || errors.Is(err, ErrPlannerUnavailable) {
		t.Fatalf("refused: %v", err)
	}
	unreachable := fixture(t, &plannerStub{}, func() (string, error) { return "cred", nil })
	unreachable.baseURL = func(context.Context) (string, error) { return "", errors.New("not running") }
	if _, err := unreachable.Get(context.Background(), "x"); !errors.Is(err, ErrPlannerUnavailable) {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestPrincipalNamesRoundTrip(t *testing.T) {
	if Principal("nutrition-planner") != "nutrition-planner-time-requests" {
		t.Fatal(Principal("nutrition-planner"))
	}
	if app, ok := SourceOf("content-desk-time-requests"); !ok || app != "content-desk" {
		t.Fatalf("SourceOf = %q %v", app, ok)
	}
	if CredentialIdentity("nutrition-planner") != "scenario-authenticator/service-principal/nutrition-planner-time-requests/personal-planner-time-requests" {
		t.Fatal(CredentialIdentity("nutrition-planner"))
	}
}
