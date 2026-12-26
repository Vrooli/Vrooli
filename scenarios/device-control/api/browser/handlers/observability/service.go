package observability

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/sirupsen/logrus"

	observabilityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/observability"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

type service struct {
	client *driver.Client
	log    *logrus.Logger
}

func (s *service) GetObservability(ctx context.Context, req *connect.Request[observabilityv1.GetObservabilityRequest]) (*connect.Response[observabilityv1.GetObservabilityResponse], error) {
	pb, err := s.client.Diagnostics(ctx, driver.Snapshot, strings.TrimSpace(req.Msg.GetDepth()), req.Msg.GetNoCache())
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	return connect.NewResponse(&observabilityv1.GetObservabilityResponse{Snapshot: pb}), nil
}
func (s *service) RefreshObservability(ctx context.Context, req *connect.Request[observabilityv1.RefreshObservabilityRequest]) (*connect.Response[observabilityv1.RefreshObservabilityResponse], error) {
	pb, err := s.client.Diagnostics(ctx, driver.RefreshSnapshot, "", false)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	return connect.NewResponse(&observabilityv1.RefreshObservabilityResponse{Result: pb}), nil
}
func (s *service) GetSessionList(ctx context.Context, req *connect.Request[observabilityv1.GetSessionListRequest]) (*connect.Response[observabilityv1.GetSessionListResponse], error) {
	pb, err := s.client.Diagnostics(ctx, driver.Occupancy, "", false)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	return connect.NewResponse(&observabilityv1.GetSessionListResponse{Result: pb}), nil
}
func (s *service) GetMetrics(ctx context.Context, req *connect.Request[observabilityv1.GetMetricsRequest]) (*connect.Response[observabilityv1.GetMetricsResponse], error) {
	pb, err := s.client.Diagnostics(ctx, driver.MetricFamilies, "", false)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	return connect.NewResponse(&observabilityv1.GetMetricsResponse{Result: pb}), nil
}

func (s *service) failure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	code := connect.CodeUnavailable
	var failure *driver.Error
	if errors.As(err, &failure) {
		switch failure.Status {
		case http.StatusBadRequest:
			return connect.NewError(connect.CodeInvalidArgument, errors.New("Choose quick, standard or deep diagnostics."))
		case http.StatusNotFound:
			code = connect.CodeNotFound
		case http.StatusConflict:
			code = connect.CodeFailedPrecondition
		case http.StatusBadGateway:
			code = connect.CodeDataLoss
		}
		if s.log != nil {
			s.log.WithField("status", failure.Status).Warn("Browser diagnostics unavailable")
		}
	}
	return connect.NewError(code, errors.New("Browser diagnostics unavailable. Check the local driver and its release."))
}
