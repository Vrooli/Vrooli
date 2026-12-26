package plannerlink

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/api-core/timerequests"
	requestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	requestsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
)

// timeRequestService is Personal Planner's contract served in-process: it
// places every request at its first preferred window, split into two blocks.
type timeRequestService struct {
	requestsconnect.UnimplementedTimeRequestServiceHandler
	got   []*requestsv1.UpsertTimeRequestRequest
	since []int64
}

func (s *timeRequestService) UpsertTimeRequest(_ context.Context, req *connect.Request[requestsv1.UpsertTimeRequestRequest]) (*connect.Response[requestsv1.UpsertTimeRequestResponse], error) {
	msg := req.Msg
	s.got = append(s.got, msg)
	if msg.GetKind() != "meal_prep" && msg.GetKind() != "cooking" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown kind"))
	}
	start, half := msg.GetPreferred()[0].GetStartMinute(), msg.GetMinutes()/2
	return connect.NewResponse(&requestsv1.UpsertTimeRequestResponse{Request: &requestsv1.TimeRequestView{
		ExternalId: msg.GetExternalId(), State: requestsv1.TimeRequestState_TIME_REQUEST_STATE_PLACED, PlannerReminds: true, Revision: 4,
		Placements: []*requestsv1.TimeRequestPlacement{
			{LocalDate: msg.GetDueLocalDate(), StartMinute: start, Minutes: half},
			{LocalDate: msg.GetDueLocalDate(), StartMinute: start + half + 30, Minutes: msg.GetMinutes() - half},
		},
	}}), nil
}

func (s *timeRequestService) ListTimeRequests(_ context.Context, req *connect.Request[requestsv1.ListTimeRequestsRequest]) (*connect.Response[requestsv1.ListTimeRequestsResponse], error) {
	s.since = append(s.since, req.Msg.GetSinceRevision())
	return connect.NewResponse(&requestsv1.ListTimeRequestsResponse{Revision: 9, Requests: []*requestsv1.TimeRequestView{
		{ExternalId: "meal-a", State: requestsv1.TimeRequestState_TIME_REQUEST_STATE_WAITING_FOR_OWNER, Revision: 9},
	}}), nil
}

func personalPlanner(t *testing.T, service *timeRequestService, credential func(context.Context) (string, error)) TimeRequests {
	t.Helper()
	_, handler := requestsconnect.NewTimeRequestServiceHandler(service)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewTimeRequests("nutrition-planner", credential,
		timerequests.WithBaseURL(func(context.Context) (string, error) { return server.URL, nil }),
		timerequests.WithTokenOptions(servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{AccessToken: "app-token", ExpiresAt: time.Now().Add(10 * time.Minute),
				Subject: timerequests.Principal("nutrition-planner"), Audience: timerequests.Audience, Scopes: []string{timerequests.Scope}}, nil
		})))
}

func issued(context.Context) (string, error) { return "credential", nil }

func TestTimeRequestsSpeaksPersonalPlannersContract(t *testing.T) {
	ctx := context.Background()
	service := &timeRequestService{}
	client := personalPlanner(t, service, issued)
	view, err := client.Upsert(ctx, Request{ExternalID: "meal-a", SourceRevision: "s1", Title: "Prep: Chili", Kind: KindPrep, Minutes: 40,
		DueDate: "2026-12-22", NeedsMe: true, Hint: HintAuto,
		Preferred: []Preferred{{Weekdays: []int{1, 2, 3, 4, 5}, StartMinute: 17 * 60, EndMinute: 18 * 60, Strength: 0.7}}})
	if err != nil {
		t.Fatal(err)
	}
	sent := service.got[0]
	if sent.GetKind() != "meal_prep" || !sent.GetNeedsMe() || sent.GetPlacementHint() != requestsv1.PlacementHint_PLACEMENT_HINT_UNSPECIFIED ||
		len(sent.GetPreferred()[0].GetWeekdays()) != 5 || sent.GetPreferred()[0].GetStrength() != 0.7 {
		t.Fatalf("sent = %+v", sent)
	}
	if view.State != StatePlaced || !view.PlannerReminds || view.Placement == nil || view.Placement.StartMinute != 17*60 || view.Placement.Minutes != 40 {
		t.Fatalf("a split placement starts at its first block and keeps the whole length: %+v %+v", view, view.Placement)
	}

	views, err := client.List(ctx, 4)
	if err != nil || len(views) != 1 || views[0].State != StateWaitingForOwner || views[0].Revision != 9 || service.since[0] != 4 {
		t.Fatalf("views = %+v since = %v err = %v", views, service.since, err)
	}

	service.got = nil
	if _, err := client.Upsert(ctx, Request{ExternalID: "meal-b", Kind: "shopping"}); !errors.Is(err, ErrRefused) || len(service.got) != 0 {
		t.Fatalf("an unmapped kind is refused locally: %v", err)
	}
}

func TestTimeRequestsWithoutACredentialIsUnavailable(t *testing.T) {
	client := personalPlanner(t, &timeRequestService{}, func(context.Context) (string, error) {
		return "", errors.New("credential nutrition-planner-time-requests is not issued")
	})
	if _, err := client.List(context.Background(), 0); !errors.Is(err, ErrPlannerUnavailable) {
		t.Fatalf("a missing grant must read as unavailable so the app reminds itself: %v", err)
	}
}

func TestTheCredentialIsTheOneTheDeclaredPrincipalIssues(t *testing.T) {
	// .vrooli/service-principals.json declares nutrition-planner-time-requests;
	// scenario-authenticator issues its credential at this identity.
	if got := timerequests.CredentialIdentity("nutrition-planner"); got != "scenario-authenticator/service-principal/nutrition-planner-time-requests/personal-planner-time-requests" {
		t.Fatalf("identity = %s", got)
	}
}

func TestPermissionLossIsRetryable(t *testing.T) {
	err := translate(errors.Join(timerequests.ErrRefused, connect.NewError(connect.CodePermissionDenied, errors.New("access denied"))))
	if !errors.Is(err, ErrPlannerUnavailable) || errors.Is(err, ErrRefused) {
		t.Fatalf("permission loss must not permanently acknowledge the revision: %v", err)
	}
}
