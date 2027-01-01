package deploymentsvc

import (
	"context"
	"time"

	"connectrpc.com/connect"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/performance"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
)

// The deployment performance RPCs are thin adapters over the one shared query
// path in the performance package — the same path the declared Measures use.
// They are read-only: nothing here mutates a deployment or admits an operation.

// SummarizeDeploymentDuration answers the declared deployment.duration measure.
func (s *Service) SummarizeDeploymentDuration(ctx context.Context, req *connect.Request[deploymentsv1.SummarizeDeploymentPerformanceRequest]) (*connect.Response[deploymentsv1.DeploymentPerformanceSummary], error) {
	return s.summarizePerformance(ctx, req.Msg)
}

// SummarizeDeploymentDowntime answers the declared deployment.downtime measure.
func (s *Service) SummarizeDeploymentDowntime(ctx context.Context, req *connect.Request[deploymentsv1.SummarizeDeploymentPerformanceRequest]) (*connect.Response[deploymentsv1.DeploymentPerformanceSummary], error) {
	return s.summarizePerformance(ctx, req.Msg)
}

// SummarizeDeploymentPerformance answers the declared deployment.summary table
// measure: count/avg/min/max for total deployment time and downtime.
func (s *Service) SummarizeDeploymentPerformance(ctx context.Context, req *connect.Request[deploymentsv1.SummarizeDeploymentPerformanceRequest]) (*connect.Response[deploymentsv1.DeploymentPerformanceSummary], error) {
	return s.summarizePerformance(ctx, req.Msg)
}

func (s *Service) summarizePerformance(ctx context.Context, msg *deploymentsv1.SummarizeDeploymentPerformanceRequest) (*connect.Response[deploymentsv1.DeploymentPerformanceSummary], error) {
	if s.performance == nil {
		return nil, ConnectError(apierrors.New(apierrors.CodeInternal, "Deployment performance source is not configured"))
	}
	if msg == nil {
		msg = &deploymentsv1.SummarizeDeploymentPerformanceRequest{}
	}
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	window, err := performance.WindowFromProto(msg.GetWindow(), msg.GetEnvironment(), msg.GetScenarioId(), now())
	if err != nil {
		return nil, ConnectError(apierrors.New(apierrors.CodeInvalidRequest, "Invalid deployment performance time window").WithDetail("cause", err.Error()))
	}
	summary, err := performance.Summarize(ctx, s.performance, window)
	if err != nil {
		return nil, ConnectError(apierrors.Internal("Failed to summarize deployment performance", err))
	}
	return connect.NewResponse(performance.ProtoSummary(summary)), nil
}
