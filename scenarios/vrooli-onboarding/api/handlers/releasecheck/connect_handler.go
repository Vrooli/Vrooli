package releasecheckhandler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	managedv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/releasecheck"
)

type connectHandler struct {
	managedv1connect.UnimplementedReleaseServiceHandler
	service *releasecheck.Service
}

func NewConnectHandler(service *releasecheck.Service) managedv1connect.ReleaseServiceHandler {
	return &connectHandler{service: service}
}

func localOnly(target string) error {
	if target != "" && target != "local" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the signed release check is only for the computer that runs Cepheus"))
	}
	return nil
}

func asConnect(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, errors.New("the release check was canceled"))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("the release check took too long"))
	}
	var invalidErr *releasecheck.InvalidError
	if errors.As(err, &invalidErr) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New(invalidErr.Message))
	}
	var unavailableErr *releasecheck.UnavailableError
	if errors.As(err, &unavailableErr) {
		return connect.NewError(connect.CodeUnavailable, errors.New(unavailableErr.Message))
	}
	return connect.NewError(connect.CodeFailedPrecondition, errors.New("the release check could not be completed"))
}

func (h *connectHandler) CheckRelease(ctx context.Context, req *connect.Request[managedv1.CheckReleaseRequest]) (*connect.Response[managedv1.CheckReleaseResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	result, err := h.service.Check(ctx, releasecheck.Request{
		SourceID: req.Msg.GetSourceId(), Profile: req.Msg.GetProfile(), Version: req.Msg.GetVersion(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	response := &managedv1.CheckReleaseResponse{
		Computer:   h.computer(),
		Outcome:    outcomeToProto(result.Outcome),
		AdviceOnly: result.AdviceOnly && result.Outcome == releasecheck.OutcomeFound,
		Detail:     result.Detail,
	}
	if result.Release != nil && result.Outcome == releasecheck.OutcomeFound {
		response.Release = &managedv1.CheckedRelease{
			SourceId: result.Release.SourceID, Version: result.Release.Version,
			Revision: result.Release.Revision, Channel: result.Release.Channel,
			BuiltAt: result.Release.BuiltAt, SourceDigest: result.Release.SourceDigest,
			Publisher: result.Release.Publisher, ManifestSha256: result.Release.ManifestSHA256,
			TargetOs: result.Release.TargetOS, TargetArch: result.Release.TargetArch,
			Profile: result.Release.Profile, Targets: append([]string(nil), result.Release.Targets...),
		}
	}
	return connect.NewResponse(response), nil
}

func outcomeToProto(outcome releasecheck.Outcome) managedv1.ReleaseCheckOutcome {
	switch outcome {
	case releasecheck.OutcomeFound:
		return managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_FOUND
	case releasecheck.OutcomeNoStableRelease:
		return managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_NO_STABLE_RELEASE
	case releasecheck.OutcomeUnsupported:
		return managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_UNSUPPORTED
	case releasecheck.OutcomeOffline:
		return managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_OFFLINE
	case releasecheck.OutcomeStale:
		return managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_STALE
	default:
		return managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_REFUSED
	}
}

func (h *connectHandler) computer() *libraryv1.Computer {
	if h.service == nil || h.service.ThisComputer == nil {
		return nil
	}
	return h.service.ThisComputer()
}
