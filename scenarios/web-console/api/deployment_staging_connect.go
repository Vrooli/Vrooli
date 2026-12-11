package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"web-console/internal/errorcontract"

	"connectrpc.com/connect"
	stagingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/staging"
	"github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/staging/staging_v1connect"
)

type deploymentStagingRPC struct {
	staging_v1connect.UnimplementedStagingServiceHandler
	facade *deploymentStagingFacade
}

func mountStagingConnect(facade *deploymentStagingFacade) (string, http.Handler) {
	path, upstream := staging_v1connect.NewStagingServiceHandler(deploymentStagingRPC{facade: facade}, connect.WithInterceptors(errorcontract.ConnectFailureInterceptor(log.Default())))
	return path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case staging_v1connect.StagingServiceCheckStartProcedure, staging_v1connect.StagingServiceResumeOperationProcedure,
			staging_v1connect.StagingServicePreviewRecoveryProcedure, staging_v1connect.StagingServiceConfirmRecoveryProcedure:
			if !isWebConsoleSameOrigin(r) {
				errorcontract.WriteConnectFailure(w, r, errorcontract.ConnectFailure{
					Operation: "deployment_staging.origin", Code: "permission_denied",
					ConnectCode: connect.CodePermissionDenied, Cause: errors.New("same-origin staging request required"),
				})
				return
			}
		}
		upstream.ServeHTTP(w, r)
	})
}

func (h deploymentStagingRPC) CheckStart(context.Context, *connect.Request[stagingv1.CheckStartRequest]) (*connect.Response[stagingv1.CheckStartResponse], error) {
	standing := stagingStartPrerequisites()
	return connect.NewResponse(&stagingv1.CheckStartResponse{
		State: standing.State, ProfileId: standing.ProfileID, Reasons: standing.Reasons,
		DeploymentManagerCalled: standing.DeploymentManagerCalled,
	}), nil
}

func (h deploymentStagingRPC) ResumeOperation(ctx context.Context, req *connect.Request[stagingv1.ResumeOperationRequest]) (*connect.Response[stagingv1.ResumeOperationResponse], error) {
	operation, blocked, err := h.facade.resumeOperation(ctx, req.Header(), req.Msg.GetOperationId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&stagingv1.ResumeOperationResponse{
		Operation: stagingOperationRPCView(operation), BlockedReason: blocked,
	}), nil
}

func (h deploymentStagingRPC) GetProfile(context.Context, *connect.Request[stagingv1.GetProfileRequest]) (*connect.Response[stagingv1.GetProfileResponse], error) {
	standing, err := readStagingProfile()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("staging profile is invalid"))
	}
	p := standing.Profile
	return connect.NewResponse(&stagingv1.GetProfileResponse{
		Profile: &stagingv1.StagingProfile{
			Id: p.ID, Scenario: p.Scenario, Environment: p.Environment, Domain: p.Domain,
			Provider: p.Provider, Offer: p.Offer, Regions: p.Regions, CapCurrency: p.CapCurrency,
			CapMinorUnits: p.CapMinorUnits, Approval: p.Approval, HealthPath: p.HealthPath,
		},
		Readiness:                  &stagingv1.StagingReadiness{State: standing.Readiness.State, Reasons: standing.Readiness.Reasons},
		DeploymentManagerProfileId: standing.DeploymentManagerProfileID,
	}), nil
}

func (h deploymentStagingRPC) ListOperations(ctx context.Context, req *connect.Request[stagingv1.ListOperationsRequest]) (*connect.Response[stagingv1.ListOperationsResponse], error) {
	operations, err := h.facade.listOperations(ctx, req.Header())
	if err != nil {
		return nil, stagingReadError(err)
	}
	out := make([]*stagingv1.StagingOperation, 0, len(operations))
	for _, operation := range operations {
		out = append(out, stagingOperationRPCView(operation))
	}
	return connect.NewResponse(&stagingv1.ListOperationsResponse{Operations: out}), nil
}

func (h deploymentStagingRPC) GetOperation(ctx context.Context, req *connect.Request[stagingv1.GetOperationRequest]) (*connect.Response[stagingv1.GetOperationResponse], error) {
	operation, err := h.facade.getOperation(ctx, req.Header(), req.Msg.GetOperationId())
	if err != nil {
		return nil, stagingReadError(err)
	}
	return connect.NewResponse(&stagingv1.GetOperationResponse{Operation: stagingOperationRPCView(operation)}), nil
}

func stagingReadError(err error) error {
	code := connect.CodeOf(err)
	var message string
	switch code {
	case connect.CodeInvalidArgument:
		message = "invalid staging operation request"
	case connect.CodeNotFound:
		message = "deployment operation or profile was not found"
	case connect.CodeUnauthenticated, connect.CodePermissionDenied:
		message = "not authorized to read deployment status"
	case connect.CodeUnavailable:
		message = "Deployment Manager is unavailable"
	case connect.CodeCanceled, connect.CodeDeadlineExceeded:
		message = "deployment status request did not complete"
	default:
		code, message = connect.CodeUnavailable, "could not read Deployment Manager status"
	}
	return connect.NewError(code, errors.New(message))
}

func stagingOperationRPCView(operation stagingOperationView) *stagingv1.StagingOperation {
	view := &stagingv1.StagingOperation{
		OperationId: operation.OperationID, ReleaseId: operation.ReleaseID, ProfileId: operation.ProfileID,
		Status: operation.Status, ActiveStage: operation.ActiveStage, Error: operation.Error, UpdatedAt: operation.UpdatedAt,
		CloudSpendQuoteIdempotencyKey: operation.CloudSpendQuoteIdempotencyKey, CloudComputeManagerInstanceId: operation.CloudComputeManagerInstanceID,
		ResumeAvailable: operation.ResumeAvailable, ResumeReason: operation.ResumeReason,
		Tls: &stagingv1.StagingTLS{State: operation.TLS.State, Reason: operation.TLS.Reason, SampledAt: operation.TLS.SampledAt},
		Certificate: &stagingv1.StagingCertificate{
			State: operation.Certificate.State, NotAfter: operation.Certificate.NotAfter, SampledAt: operation.Certificate.SampledAt,
			Renewal: operation.Certificate.Renewal, RenewalReason: operation.Certificate.RenewalReason, Reason: operation.Certificate.Reason,
		},
	}
	if step := operation.CloudStep; step != nil {
		view.CloudStep = &stagingv1.StagingCloudStep{
			State: step.State, Reason: step.Reason, DeploymentId: step.DeploymentID, OwnerOperationId: step.OwnerOperationID,
			RequestKey: step.RequestKey, RequestDigest: step.RequestDigest, ReceiptJson: step.ReceiptJSON,
			VerificationReceiptJson: step.VerificationReceiptJSON, UpdatedAt: step.UpdatedAt,
		}
	}
	return view
}

func (h deploymentStagingRPC) GetRecovery(ctx context.Context, req *connect.Request[stagingv1.GetRecoveryRequest]) (*connect.Response[stagingv1.StagingRecovery], error) {
	id, err := stagingRecoveryRPCOperation(ctx, req.Msg.GetOperationId())
	if err != nil {
		return nil, err
	}
	return stagingRecoveryRPCResult(h.facade.recoveryStatus(ctx, req.Header(), id))
}

func (h deploymentStagingRPC) PreviewRecovery(ctx context.Context, req *connect.Request[stagingv1.PreviewRecoveryRequest]) (*connect.Response[stagingv1.StagingRecovery], error) {
	id, err := stagingRecoveryRPCOperation(ctx, req.Msg.GetOperationId())
	if err != nil {
		return nil, err
	}
	return stagingRecoveryRPCResult(h.facade.previewRecovery(ctx, req.Header(), id, req.Msg.GetCompatibilityConfirmed()))
}

func (h deploymentStagingRPC) ConfirmRecovery(ctx context.Context, req *connect.Request[stagingv1.ConfirmRecoveryRequest]) (*connect.Response[stagingv1.StagingRecovery], error) {
	id, err := stagingRecoveryRPCOperation(ctx, req.Msg.GetOperationId())
	if err != nil {
		return nil, err
	}
	return stagingRecoveryRPCResult(h.facade.confirmRecovery(ctx, req.Header(), id, stagingRecoveryConfirmation{
		Confirmed: req.Msg.GetConfirmed(), ConfirmedPreviewRef: req.Msg.GetConfirmedPreviewRef(),
	}))
}

func stagingRecoveryRPCOperation(ctx context.Context, operationID string) (string, error) {
	if !hasStagingHuman(ctx) {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New(stagingRecoveryHumanRequired))
	}
	id := strings.TrimSpace(operationID)
	if id == "" {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("operation_id is required"))
	}
	return id, nil
}

func stagingRecoveryRPCResult(view stagingRecoveryView, err error) (*connect.Response[stagingv1.StagingRecovery], error) {
	if fault, ok := err.(*stagingRecoveryFault); ok {
		code := connect.CodeInternal
		switch catalogError(fault.code).Status {
		case http.StatusForbidden:
			code = connect.CodePermissionDenied
		case http.StatusConflict, http.StatusPreconditionRequired:
			code = connect.CodeFailedPrecondition
		case http.StatusNotFound:
			code = connect.CodeNotFound
		case http.StatusServiceUnavailable:
			code = connect.CodeUnavailable
		}
		return nil, connect.NewError(code, errors.New(fault.message))
	}
	if err != nil {
		return nil, stagingReadError(err)
	}
	return connect.NewResponse(&stagingv1.StagingRecovery{
		State: view.State, Reason: view.Reason, OperationId: view.OperationID, DeploymentId: view.DeploymentID,
		CurrentReleaseDigest: view.CurrentReleaseDigest, CurrentBundleSha256: view.CurrentBundleSHA256,
		LastGoodReleaseDigest: view.LastGoodReleaseDigest, LastGoodBundleSha256: view.LastGoodBundleSHA256,
		ReviewRef: view.ReviewRef, DataCompatibility: view.DataCompatibility, PreviewRef: view.PreviewRef,
		RouteKind: view.RouteKind, ImpactSummary: view.ImpactSummary,
		RecoveryOperationId: view.RecoveryOperationID, RecoveryStatus: view.RecoveryStatus,
		RecoveryError: view.RecoveryError, RecoveryReceiptJson: view.RecoveryReceiptJSON,
	}), nil
}
