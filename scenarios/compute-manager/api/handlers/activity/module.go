// Package activity serves what needs a person, what happened and the notice
// choices.
package activity

import (
	"context"

	"compute-manager/internal/activity"
	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type handler struct {
	store   *activity.Store
	sources []activity.Source
}

// Module mounts ActivityService. sources compute what needs a person.
func Module(store *activity.Store, sources ...activity.Source) module.Module {
	path, served := activityconnect.NewActivityServiceHandler(&handler{store: store, sources: sources})
	return module.Module{Name: "activity", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(served) }, Endpoints: Endpoints}
}

// reader checks the caller, and sends notices to the owner until they choose.
func (h *handler) reader(ctx context.Context) (activity.Settings, error) {
	owner, err := ownership.Reader(ctx)
	if err != nil {
		return activity.Settings{}, err
	}
	settings, err := h.store.Settings(ctx)
	if err == nil && settings.Recipient == "" && ownership.Owns(ctx) {
		settings.Recipient = owner
		err = h.store.SaveSettings(ctx, settings)
	}
	if err != nil {
		return settings, plain.Failed(err)
	}
	return settings, nil
}

func (h *handler) ListActivity(ctx context.Context, req *connect.Request[activityv1.ListActivityRequest]) (*connect.Response[activityv1.ListActivityResponse], error) {
	if _, err := h.reader(ctx); err != nil {
		return nil, err
	}
	happened, err := h.store.Happened(ctx, int(req.Msg.GetLimit()), req.Msg.GetBeforeId())
	if err != nil {
		return nil, plain.Failed(err)
	}
	needs, problems := activity.NeedsYou(ctx, h.sources)
	out := &activityv1.ListActivityResponse{NeedsYou: entries(needs), Happened: entries(happened)}
	for _, p := range problems {
		out.Problems = append(out.Problems, &computersv1.SourceProblem{Source: p.Source, Reason: p.Reason})
	}
	return connect.NewResponse(out), nil
}

func (h *handler) GetNotices(ctx context.Context, _ *connect.Request[activityv1.GetNoticesRequest]) (*connect.Response[activityv1.GetNoticesResponse], error) {
	settings, err := h.reader(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&activityv1.GetNoticesResponse{Notices: notices(settings)}), nil
}

func (h *handler) SetNotices(ctx context.Context, req *connect.Request[activityv1.SetNoticesRequest]) (*connect.Response[activityv1.SetNoticesResponse], error) {
	owner, err := ownership.Owner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	want := req.Msg.GetNotices()
	settings := activity.Settings{NeedsYou: want.GetNeedsYou(), RentalEnded: want.GetRentalEnded(), Savings: want.GetSavings(), Recipient: owner}
	if err := h.store.SaveSettings(ctx, settings); err != nil {
		return nil, plain.Failed(err)
	}
	return connect.NewResponse(&activityv1.SetNoticesResponse{Notices: notices(settings)}), nil
}

func notices(s activity.Settings) *activityv1.Notices {
	out := &activityv1.Notices{NeedsYou: s.NeedsYou, RentalEnded: s.RentalEnded, Savings: s.Savings}
	switch {
	case s.Recipient == "":
		out.UnavailableReason = "Nobody is set to receive notices."
	case s.Problem != "":
		out.UnavailableReason = s.Problem
	default:
		out.Destination = "Notification Hub"
	}
	return out
}

func entries(list []activity.Entry) []*activityv1.Entry {
	out := make([]*activityv1.Entry, 0, len(list))
	for _, e := range list {
		item := &activityv1.Entry{Id: e.ID, Kind: e.Kind, SubjectId: e.SubjectID, SubjectName: e.SubjectName, ProviderName: e.ProviderName, Amount: e.Amount, Detail: e.Detail, By: e.By, OperationId: e.OperationID}
		if !e.At.IsZero() {
			item.At = timestamppb.New(e.At)
		}
		// An open fact has no row, so it is named by what it is about.
		if item.Id == "" {
			item.Id = e.Kind + "|" + e.SubjectID
		}
		out = append(out, item)
	}
	return out
}
