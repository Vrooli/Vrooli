package timerequests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
	requestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	requestsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
)

// Request is one ask for the owner's time. Only ExternalID, SourceRevision,
// Title and Kind are required.
type Request struct {
	// ExternalID is the app's stable id for what needs the time.
	ExternalID string
	// SourceRevision changes whenever the app's facts change; repeating a
	// revision changes nothing, so retries are always safe.
	SourceRevision string
	Title, Note    string
	// OpenURL is where the owner continues in the app: a path inside the
	// app ("/plan/2026-W52") or an absolute http(s) address.
	OpenURL string
	// Kind is one of the app's registered kinds ("meal_prep").
	Kind string
	// Minutes 0 uses the kind's registered default.
	Minutes int
	// EarliestDate and DueDate are YYYY-MM-DD in the owner's timezone.
	EarliestDate, DueDate string
	// Preferred windows are soft: Planner favours them, never at the cost of
	// the due date.
	Preferred []Window
	// NeedsMe overrides the app's registered default. A request that does
	// not need the owner is placed without taking their time.
	NeedsMe *bool
	// AskFirst asks the owner before placing; the owner's own setting for
	// the app wins either way.
	AskFirst bool
	// NotBeforeMinute and NotAfterMinute are hard time-of-day bounds
	// (minutes after midnight); both 0 means none.
	NotBeforeMinute, NotAfterMinute int
}

// Window is a soft time-of-day preference.
type Window struct {
	// Weekdays are ISO weekdays (1 Monday .. 7 Sunday); empty means every day.
	Weekdays               []int
	StartMinute, EndMinute int
	// Strength is 0..1: how much this window matters.
	Strength float64
}

// States a request can be in.
const (
	StatePlaced      = "placed"
	StateWaiting     = "waiting_for_owner"
	StateUnplaceable = "unplaceable"
	StateDeclined    = "declined"
	StateDone        = "done"
	StateWithdrawn   = "withdrawn"
)

// View is where one request stands.
type View struct {
	ID, ExternalID, SourceRevision string
	State                          string
	Placements                     []Placement
	// PlannerReminds is true when Planner reminds the owner at the placed
	// time. When it is false, the app sends its own reminder if it wants one.
	PlannerReminds bool
	Minutes        int
	DueDate        string
	// UnfitReason explains a late or unplaceable request in the owner's words.
	UnfitReason string
	Revision    int64
}

// Placement is one placed stretch of a request.
type Placement struct {
	LocalDate            string
	StartMinute, Minutes int
	// Pinned is true when the owner placed or moved it by hand.
	Pinned bool
}

// ErrPlannerUnavailable means Planner could not be reached, is not running,
// or the app holds no credential yet. The app falls back to doing the work
// itself (for example sending its own reminder).
var ErrPlannerUnavailable = errors.New("personal planner is unavailable")

// ErrRefused means Planner answered and refused the request (an invalid
// field, an unregistered app or kind). Retrying the same request will not
// help.
var ErrRefused = errors.New("personal planner refused the time request")

// PlannerReminds reports whether the app can leave reminding to Planner.
func PlannerReminds(view View, err error) bool { return err == nil && view.PlannerReminds }

// BaseURL resolves where Planner's API is.
type BaseURL func(context.Context) (string, error)

// Client files and reads one app's time requests.
type Client struct {
	tokens  *servicetoken.Tokens
	baseURL BaseURL
	http    *http.Client
}

// ClientOption customizes a Client.
type ClientOption func(*clientSettings)

type clientSettings struct {
	baseURL      BaseURL
	http         *http.Client
	tokenOptions []servicetoken.Option
}

// WithBaseURL replaces discovery of Planner, for a fixed address.
func WithBaseURL(base BaseURL) ClientOption { return func(s *clientSettings) { s.baseURL = base } }

// WithHTTPClient replaces the HTTP client.
func WithHTTPClient(client *http.Client) ClientOption {
	return func(s *clientSettings) { s.http = client }
}

// WithTokenOptions customizes the token client.
func WithTokenOptions(options ...servicetoken.Option) ClientOption {
	return func(s *clientSettings) { s.tokenOptions = append(s.tokenOptions, options...) }
}

// NewClient builds the client for app with the credential the operator
// issues for its "<app>-time-requests" principal. The credential is read on
// each call and a missing one is not remembered, so an app that started
// before the credential was issued needs no restart.
func NewClient(app string, credential servicetoken.CredentialSource, options ...ClientOption) *Client {
	settings := clientSettings{
		baseURL: func(ctx context.Context) (string, error) { return discovery.ResolveScenarioURLDefault(ctx, Scenario) },
		http:    &http.Client{Timeout: 10 * time.Second},
	}
	for _, option := range options {
		option(&settings)
	}
	return &Client{tokens: NewTokens(app, credential, settings.tokenOptions...), baseURL: settings.baseURL, http: settings.http}
}

// Upsert files or updates a request and returns where it stands.
func (c *Client) Upsert(ctx context.Context, r Request) (View, error) {
	msg := &requestsv1.UpsertTimeRequestRequest{
		ExternalId: r.ExternalID, SourceRevision: r.SourceRevision, Title: r.Title, Note: r.Note, OpenUrl: r.OpenURL, Kind: r.Kind,
		Minutes: int32(r.Minutes), EarliestLocalDate: r.EarliestDate, DueLocalDate: r.DueDate, NeedsMe: r.NeedsMe,
		NotBeforeMinute: int32(r.NotBeforeMinute), NotAfterMinute: int32(r.NotAfterMinute),
	}
	if r.AskFirst {
		msg.PlacementHint = requestsv1.PlacementHint_PLACEMENT_HINT_ASK
	}
	for _, w := range r.Preferred {
		days := make([]int32, len(w.Weekdays))
		for i, day := range w.Weekdays {
			days[i] = int32(day)
		}
		msg.Preferred = append(msg.Preferred, &requestsv1.PreferredWindow{Weekdays: days, StartMinute: int32(w.StartMinute), EndMinute: int32(w.EndMinute), Strength: w.Strength})
	}
	return call(ctx, c, func(ctx context.Context, client requestsconnect.TimeRequestServiceClient, req *connect.Request[requestsv1.UpsertTimeRequestRequest]) (*requestsv1.TimeRequestView, error) {
		res, err := client.UpsertTimeRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		return res.Msg.GetRequest(), nil
	}, msg)
}

// Withdraw says the app no longer needs the time; a placed block is freed.
func (c *Client) Withdraw(ctx context.Context, externalID string) (View, error) {
	return call(ctx, c, func(ctx context.Context, client requestsconnect.TimeRequestServiceClient, req *connect.Request[requestsv1.WithdrawTimeRequestRequest]) (*requestsv1.TimeRequestView, error) {
		res, err := client.WithdrawTimeRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		return res.Msg.GetRequest(), nil
	}, &requestsv1.WithdrawTimeRequestRequest{ExternalId: externalID})
}

// Get reads one of the app's requests.
func (c *Client) Get(ctx context.Context, externalID string) (View, error) {
	return call(ctx, c, func(ctx context.Context, client requestsconnect.TimeRequestServiceClient, req *connect.Request[requestsv1.GetTimeRequestRequest]) (*requestsv1.TimeRequestView, error) {
		res, err := client.GetTimeRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		return res.Msg.GetRequest(), nil
	}, &requestsv1.GetTimeRequestRequest{ExternalId: externalID})
}

// List is the app's sync pull: its requests whose state changed after
// since, and the revision to pass next time.
func (c *Client) List(ctx context.Context, since int64) ([]View, int64, error) {
	client, authorization, err := c.connect(ctx)
	if err != nil {
		return nil, since, err
	}
	req := connect.NewRequest(&requestsv1.ListTimeRequestsRequest{SinceRevision: since})
	req.Header().Set("Authorization", authorization)
	res, err := client.ListTimeRequests(ctx, req)
	if err != nil {
		return nil, since, classify(err)
	}
	views := make([]View, 0, len(res.Msg.GetRequests()))
	for _, view := range res.Msg.GetRequests() {
		views = append(views, fromProto(view))
	}
	return views, res.Msg.GetRevision(), nil
}

func call[M any](ctx context.Context, c *Client, do func(context.Context, requestsconnect.TimeRequestServiceClient, *connect.Request[M]) (*requestsv1.TimeRequestView, error), msg *M) (View, error) {
	client, authorization, err := c.connect(ctx)
	if err != nil {
		return View{}, err
	}
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", authorization)
	view, err := do(ctx, client, req)
	if err != nil {
		return View{}, classify(err)
	}
	return fromProto(view), nil
}

// connect resolves Planner and the app's authorization.
func (c *Client) connect(ctx context.Context) (requestsconnect.TimeRequestServiceClient, string, error) {
	if c == nil || c.tokens == nil {
		return nil, "", fmt.Errorf("%w: no client configured", ErrPlannerUnavailable)
	}
	// The request is the app's own, under its own token; an agent run's
	// identity must not be forwarded with it.
	ctx = provenance.WithoutCallerIdentity(ctx)
	authorization, err := c.tokens.Authorization(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrPlannerUnavailable, err)
	}
	base, err := c.baseURL(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return nil, "", fmt.Errorf("%w: find %s: %v", ErrPlannerUnavailable, Scenario, err)
	}
	return requestsconnect.NewTimeRequestServiceClient(c.http, strings.TrimRight(base, "/")), authorization, nil
}

// classify sorts a call failure: Planner's refusals are final, everything
// else means Planner was not there to take the request.
func classify(err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeInvalidArgument, connect.CodePermissionDenied, connect.CodeNotFound, connect.CodeFailedPrecondition, connect.CodeAlreadyExists:
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return fmt.Errorf("%w: %w", ErrPlannerUnavailable, err)
}

func fromProto(v *requestsv1.TimeRequestView) View {
	out := View{ID: v.GetId(), ExternalID: v.GetExternalId(), SourceRevision: v.GetSourceRevision(), State: stateName(v.GetState()),
		PlannerReminds: v.GetPlannerReminds(), Minutes: int(v.GetMinutes()), DueDate: v.GetDueLocalDate(), UnfitReason: v.GetUnfitReason(),
		Revision: v.GetRevision()}
	for _, p := range v.GetPlacements() {
		out.Placements = append(out.Placements, Placement{LocalDate: p.GetLocalDate(), StartMinute: int(p.GetStartMinute()), Minutes: int(p.GetMinutes()), Pinned: p.GetPinned()})
	}
	return out
}

var stateNames = map[requestsv1.TimeRequestState]string{
	requestsv1.TimeRequestState_TIME_REQUEST_STATE_PLACED:            StatePlaced,
	requestsv1.TimeRequestState_TIME_REQUEST_STATE_WAITING_FOR_OWNER: StateWaiting,
	requestsv1.TimeRequestState_TIME_REQUEST_STATE_UNPLACEABLE:       StateUnplaceable,
	requestsv1.TimeRequestState_TIME_REQUEST_STATE_DECLINED:          StateDeclined,
	requestsv1.TimeRequestState_TIME_REQUEST_STATE_DONE:              StateDone,
	requestsv1.TimeRequestState_TIME_REQUEST_STATE_WITHDRAWN:         StateWithdrawn,
}

func stateName(state requestsv1.TimeRequestState) string { return stateNames[state] }

// StateToProto is the wire state of a state name (Planner's server uses it).
func StateToProto(state string) requestsv1.TimeRequestState {
	for wire, name := range stateNames {
		if name == state {
			return wire
		}
	}
	return requestsv1.TimeRequestState_TIME_REQUEST_STATE_UNSPECIFIED
}
