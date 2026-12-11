package forecasts

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts"
	f "personal-planner/internal/forecasts"
)

type (
	Deps struct {
		Service f.Service
		Logger  *log.Logger
	}
	connectHandler struct{ deps Deps }
)

func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) PreviewWhatIf(ctx context.Context, req *connect.Request[v.PreviewWhatIfRequest]) (*connect.Response[v.PreviewWhatIfResponse], error) {
	in := req.Msg
	change := f.WhatIf{}
	switch {
	case in.GetAddWork() != nil:
		minutes := int64(in.GetAddWork().EffortMinutes)
		change.AddWorkMinutes = &minutes
	case in.GetRemainingEffort() != nil:
		draft := in.GetRemainingEffort()
		change.RemainingEffort = &f.EffortDraft{WorkItemID: draft.WorkItemId, RemainingMinutes: int64(draft.RemainingMinutes)}
	case in.GetMoveTarget() != nil:
		draft := in.GetMoveTarget()
		change.Target = &f.TargetDraft{CommitmentID: draft.CommitmentId, Boundary: draft.Boundary}
	case in.GetProtectDay() != nil:
		change.Availability = &f.AvailabilityDraft{Date: in.GetProtectDay().LocalDate, Protected: true}
	case in.GetPrioritizeInitiative() != nil:
		change.PrioritizeInitiative = &in.GetPrioritizeInitiative().InitiativeId
	case in.GetAvailableHours() != nil:
		draft := in.GetAvailableHours()
		change.Availability = &f.AvailabilityDraft{Date: draft.LocalDate, StartMinute: int(draft.StartMinute), EndMinute: int(draft.EndMinute)}
	}
	result, err := h.deps.Service.Preview(ctx, in.LocalDate, in.Timezone, int(in.HorizonDays), change)
	if err != nil {
		return nil, h.forecastError(err)
	}
	out := &v.PreviewWhatIfResponse{Baseline: toProto(result.Baseline), Scenario: toProto(result.Scenario)}
	for _, impact := range result.WorkImpacts {
		baseline, scenario := impact.Baseline, impact.Scenario
		out.WorkImpacts = append(out.WorkImpacts, &v.ForecastWorkImpact{
			WorkItemId: scenario.WorkItemID, Title: scenario.Title, BaselineFinish: baseline.Finish, ScenarioFinish: scenario.Finish,
			BaselineRemainingMinutes: baseline.RemainingMinutes, ScenarioRemainingMinutes: scenario.RemainingMinutes,
			BaselineUnplacedMinutes: baseline.UnplacedMinutes, ScenarioUnplacedMinutes: scenario.UnplacedMinutes,
			BaselineEffortKnown: baseline.Known, ScenarioEffortKnown: scenario.Known,
		})
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) forecastError(err error) error {
	var invalid f.ErrInvalidInput
	if errors.As(err, &invalid) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	h.deps.Logger.Printf("read planner forecast: %v", err)
	return connect.NewError(connect.CodeInternal, errors.New("forecast temporarily unavailable"))
}

func (h *connectHandler) GetForecast(ctx context.Context, req *connect.Request[v.GetForecastRequest]) (*connect.Response[v.GetForecastResponse], error) {
	x, err := h.deps.Service.Get(ctx, req.Msg.LocalDate, req.Msg.Timezone, int(req.Msg.HorizonDays))
	if err != nil {
		return nil, h.forecastError(err)
	}
	return connect.NewResponse(&v.GetForecastResponse{Forecast: toProto(x)}), nil
}

func (h *connectHandler) ListForecastSnapshots(ctx context.Context, req *connect.Request[v.ListForecastSnapshotsRequest]) (*connect.Response[v.ListForecastSnapshotsResponse], error) {
	items, err := h.deps.Service.List(ctx, int(req.Msg.Limit))
	if err != nil {
		return nil, h.forecastError(err)
	}
	snapshots := make([]*v.ForecastSnapshotSummary, 0, len(items))
	for _, x := range items {
		snapshots = append(snapshots, &v.ForecastSnapshotSummary{Id: x.ID, GeneratedAt: x.GeneratedAt, InputFingerprint: x.InputFingerprint, HorizonStart: x.HorizonStart, HorizonEnd: x.HorizonEnd, CentralFinish: x.CentralFinish, CautiousFinish: x.CautiousFinish, ResultState: x.ResultState, RiskState: x.RiskState, Explanation: x.Explanation, PreviousSnapshotId: x.PreviousSnapshotID, ChangeExplanation: x.ChangeExplanation})
	}
	return connect.NewResponse(&v.ListForecastSnapshotsResponse{Snapshots: snapshots}), nil
}

func toProto(x f.Forecast) *v.Forecast {
	commitments := make([]*v.CommitmentOutlook, 0, len(x.CommitmentOutlooks))
	for _, c := range x.CommitmentOutlooks {
		commitments = append(commitments, &v.CommitmentOutlook{Id: c.ID, Result: c.Result, PromisedBoundary: c.PromisedBoundary, ScenarioBoundary: c.ScenarioBoundary, ForecastFinish: c.ForecastFinish, RiskState: c.RiskState, Explanation: c.Explanation})
	}
	initiatives := make([]*v.InitiativeOutlook, 0, len(x.InitiativeOutlooks))
	for _, initiative := range x.InitiativeOutlooks {
		initiatives = append(initiatives, &v.InitiativeOutlook{Id: initiative.ID, Title: initiative.Title, ThroughDate: initiative.ThroughDate,
			KnownMinutes: initiative.KnownMinutes, CoveredMinutes: initiative.CoveredMinutes, ShortfallMinutes: initiative.ShortfallMinutes, UnknownWorkCount: initiative.UnknownWorkCount})
	}
	return &v.Forecast{GeneratedAt: x.GeneratedAt, Freshness: x.Freshness, InputFingerprint: x.InputFingerprint, HorizonStart: x.HorizonStart, HorizonEnd: x.HorizonEnd, AlgorithmVersion: x.AlgorithmVersion, CentralFinish: x.CentralFinish, CautiousFinish: x.CautiousFinish, ResultState: x.ResultState, RiskState: x.RiskState, Explanation: x.Explanation, KnownWorkMinutes: x.KnownWorkMinutes, CoveredWorkMinutes: x.CoveredWorkMinutes, UnassignedWorkMinutes: x.UnassignedWorkMinutes, AvailableMinutes: x.AvailableMinutes, ReserveMinutes: x.ReserveMinutes, UnresolvedWorkCount: x.UnresolvedWorkCount, BlockedWorkCount: x.BlockedWorkCount, CommitmentOutlooks: commitments, InitiativeOutlooks: initiatives, UnplacedWorkMinutes: x.UnplacedWorkMinutes, SnapshotId: x.SnapshotID, PreviousSnapshotId: x.PreviousSnapshotID, ChangeExplanation: x.ChangeExplanation}
}
