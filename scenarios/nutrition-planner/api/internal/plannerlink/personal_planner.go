package plannerlink

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/timerequests"
)

// plannerKinds maps this app's block kinds to the kinds Nooch registered in
// Personal Planner's app registry (personal-planner api/internal/apps/apps.json).
var plannerKinds = map[string]string{KindPrep: "meal_prep", KindCook: "cooking"}

// ErrRefused means the planner answered and refused one request (an invalid
// field or an unregistered kind). Retrying the same request will not help;
// other requests still go through and the app reminds about this one itself.
var ErrRefused = errors.New("personal planner refused the time request")

// TimeRequests is the production Client: Personal Planner's Time Requests
// contract through the shared api-core client, which presents this app's
// "nutrition-planner-time-requests" service principal.
type TimeRequests struct{ Planner *timerequests.Client }

// NewTimeRequests builds the client for app with its principal's credential.
func NewTimeRequests(app string, credential func(context.Context) (string, error), options ...timerequests.ClientOption) TimeRequests {
	return TimeRequests{Planner: timerequests.NewClient(app, credential, options...)}
}

func (c TimeRequests) Upsert(ctx context.Context, request Request) (View, error) {
	kind, ok := plannerKinds[request.Kind]
	if !ok {
		return View{}, fmt.Errorf("%w: no planner kind for %q", ErrRefused, request.Kind)
	}
	needsMe := request.NeedsMe
	ask := timerequests.Request{
		ExternalID: request.ExternalID, SourceRevision: request.SourceRevision, Title: request.Title, Note: request.Note,
		OpenURL: request.OpenURL, Kind: kind, Minutes: request.Minutes, EarliestDate: request.EarliestDate, DueDate: request.DueDate,
		NeedsMe: &needsMe, AskFirst: request.Hint == HintAsk,
	}
	for _, window := range request.Preferred {
		ask.Preferred = append(ask.Preferred, timerequests.Window{
			Weekdays: window.Weekdays, StartMinute: window.StartMinute, EndMinute: window.EndMinute, Strength: window.Strength,
		})
	}
	view, err := c.Planner.Upsert(ctx, ask)
	return fromPlanner(view), translate(err)
}

func (c TimeRequests) Withdraw(ctx context.Context, externalID string) (View, error) {
	view, err := c.Planner.Withdraw(ctx, externalID)
	if connect.CodeOf(err) == connect.CodeNotFound {
		return View{ExternalID: externalID, State: StateWithdrawn}, nil
	}
	return fromPlanner(view), translate(err)
}

func (c TimeRequests) List(ctx context.Context, sinceRevision int64) ([]View, error) {
	views, _, err := c.Planner.List(ctx, sinceRevision)
	if err != nil {
		return nil, translate(err)
	}
	result := make([]View, 0, len(views))
	for _, view := range views {
		result = append(result, fromPlanner(view))
	}
	return result, nil
}

// fromPlanner keeps one placement: the first block, stretched to the total
// minutes when the planner split a long request.
func fromPlanner(view timerequests.View) View {
	result := View{ExternalID: view.ExternalID, State: State(view.State), PlannerReminds: view.PlannerReminds, Revision: view.Revision}
	if result.State == "" {
		result.State = StateRequested
	}
	if len(view.Placements) > 0 {
		first := view.Placements[0]
		placement := Placement{Date: first.LocalDate, StartMinute: first.StartMinute}
		for _, part := range view.Placements {
			placement.Minutes += part.Minutes
		}
		result.Placement = &placement
	}
	return result
}

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case connect.CodeOf(err) == connect.CodePermissionDenied:
		return fmt.Errorf("%w: %w", ErrPlannerUnavailable, err)
	case errors.Is(err, timerequests.ErrRefused):
		return fmt.Errorf("%w: %w", ErrRefused, err)
	default:
		return fmt.Errorf("%w: %w", ErrPlannerUnavailable, err)
	}
}
