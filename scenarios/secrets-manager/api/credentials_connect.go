package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	credentials "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials/credentials_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// credentialBrokerConnectHandler adapts the typed runtime contract to the
// existing PasswordManager authority. It owns transport translation only;
// grant evaluation, session custody, origin pinning, and redaction remain in
// the password-manager domain.
type credentialBrokerConnectHandler struct {
	credentialsconnect.UnimplementedCredentialBrokerServiceHandler
	passwordManager *passwordManagerHandlers
}

func newCredentialBrokerConnectHandler(passwordManager *passwordManagerHandlers) *credentialBrokerConnectHandler {
	return &credentialBrokerConnectHandler{passwordManager: passwordManager}
}

func (h *credentialBrokerConnectHandler) authorize(ctx context.Context, headers http.Header) (context.Context, string, string, error) {
	request := (&http.Request{Header: headers}).WithContext(ctx)
	if err := h.passwordManager.authorize(request); err != nil {
		return nil, "", "", credentialBrokerConnectError(err)
	}
	workspace, actor := requestIdentity(request)
	return request.Context(), workspace, actor, nil
}

func (h *credentialBrokerConnectHandler) RequestAccess(ctx context.Context, req *connect.Request[credentials.RequestAccessRequest]) (*connect.Response[credentials.AccessRequest], error) {
	ctx, _, _, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	r := (&http.Request{Header: req.Header()}).WithContext(ctx)
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	input := createAccessRequestInput{
		Proposal: proposalInput(req.Msg.GetProposal()), SessionID: req.Msg.GetSessionId(),
		GrantID: req.Msg.GetGrantId(), ItemID: req.Msg.GetItemId(), Operation: req.Msg.GetOperation(),
		DurationSec: int(req.Msg.GetDurationSeconds()), Reason: req.Msg.GetReason(), Rolling: req.Msg.GetRolling(),
		Kind: req.Msg.GetKind(), Origin: req.Msg.GetOrigin(), Username: req.Msg.GetUsername(),
		SensitiveAction: req.Msg.GetSensitiveAction(), RefusedID: req.Msg.GetRefusedId(),
		ReplacesID: req.Msg.GetReplacesId(), IdempotencyKey: req.Msg.GetIdempotencyKey(),
	}
	for _, place := range req.Msg.GetPlaces() {
		input.Places = append(input.Places, accessRequestPlace{ItemID: place.GetItemId(), Operation: place.GetOperation()})
	}
	request, err := h.passwordManager.submitJob(r, input)
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(accessRequestMessage(request)), nil
}

func (h *credentialBrokerConnectHandler) GetAccessRequest(ctx context.Context, req *connect.Request[credentials.GetAccessRequestRequest]) (*connect.Response[credentials.AccessRequest], error) {
	ctx, workspace, _, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	request, err := h.passwordManager.manager.getAccessRequest(ctx, workspace, req.Msg.GetRequestId())
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(accessRequestMessage(request)), nil
}

func proposalInput(msg *credentials.MoneyProposal) *moneyProposal {
	if msg == nil {
		return nil
	}
	return &moneyProposal{Amount: msg.GetAmount(), Currency: msg.GetCurrency(), Counterparty: msg.GetCounterparty(), Purpose: msg.GetPurpose(), Reference: msg.GetReference()}
}

func (h *credentialBrokerConnectHandler) ConsumeAccessRequest(ctx context.Context, req *connect.Request[credentials.ConsumeAccessRequestRequest]) (*connect.Response[credentials.AccessRequest], error) {
	ctx, workspace, actor, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	job, err := h.passwordManager.manager.consumeReceipt(ctx, workspace, actor, req.Msg.GetRequestId(), req.Msg.GetRequestDigest(), proposalInput(req.Msg.GetProposal()), req.Msg.GetResult())
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(accessRequestMessage(job)), nil
}

func (h *credentialBrokerConnectHandler) FinishAccessRequest(ctx context.Context, req *connect.Request[credentials.FinishAccessRequestRequest]) (*connect.Response[credentials.AccessRequest], error) {
	ctx, workspace, actor, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	job, err := h.passwordManager.manager.finishJob(ctx, workspace, actor, req.Msg.GetRequestId(), req.Msg.GetReport())
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(accessRequestMessage(job)), nil
}

func (h *credentialBrokerConnectHandler) WaitAccessRequest(ctx context.Context, req *connect.Request[credentials.WaitAccessRequestRequest]) (*connect.Response[credentials.WaitAccessRequestResponse], error) {
	ctx, workspace, _, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(req.Msg.GetTimeoutSeconds()) * time.Second
	request, timedOut, err := h.passwordManager.manager.waitForAccessRequest(ctx, workspace, req.Msg.GetRequestId(), timeout)
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(&credentials.WaitAccessRequestResponse{Request: accessRequestMessage(request), TimedOut: timedOut}), nil
}

func (h *credentialBrokerConnectHandler) CreateBrokerSession(ctx context.Context, req *connect.Request[credentials.CreateBrokerSessionRequest]) (*connect.Response[credentials.BrokerSession], error) {
	ctx, workspace, actor, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	input := brokerSessionInput{
		GrantID: req.Msg.GetGrantId(), ItemID: req.Msg.GetItemId(), TargetOrigin: req.Msg.GetTargetOrigin(), AllowInternal: req.Msg.GetAllowInternal(), DurationSec: int(req.Msg.GetDurationSeconds()), OneUse: req.Msg.GetOneUse(),
	}
	if auth, ok := ctx.Value(ownerAuthContextKey{}).(ownerAuthContext); ok && auth.Role == "agent" {
		input.RunID = auth.RunID
	}
	session, token, err := h.passwordManager.manager.createBrokerSession(ctx, workspace, actor, input)
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(&credentials.BrokerSession{
		SessionId: session.ID, SessionToken: token, ExpiresAt: timestamppb.New(session.Expires), TargetOrigin: session.Origin, SecretExposure: "brokered",
	}), nil
}

func (h *credentialBrokerConnectHandler) ExecuteBrokerOperation(ctx context.Context, req *connect.Request[credentials.ExecuteBrokerOperationRequest]) (*connect.Response[credentials.BrokerOperationResult], error) {
	ctx, workspace, actor, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	result, err := h.passwordManager.manager.brokerOperation(ctx, workspace, actor, req.Msg.GetSessionId(), req.Msg.GetSessionToken(), brokerOperationInput{
		Method: req.Msg.GetMethod(), Path: req.Msg.GetPath(), Headers: req.Msg.GetHeaders(), Body: req.Msg.GetBody(),
	})
	if err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(&credentials.BrokerOperationResult{
		Status: int32(result.Status), Headers: result.Headers, Body: result.Body, BodyTruncated: result.BodyTruncated, Projection: result.Projection,
	}), nil
}

func (h *credentialBrokerConnectHandler) RevokeBrokerSession(ctx context.Context, req *connect.Request[credentials.RevokeBrokerSessionRequest]) (*connect.Response[credentials.RevokeBrokerSessionResponse], error) {
	ctx, workspace, actor, err := h.authorize(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if err := h.passwordManager.manager.revokeBrokerSession(ctx, workspace, actor, req.Msg.GetSessionId()); err != nil {
		return nil, credentialBrokerConnectError(err)
	}
	return connect.NewResponse(&credentials.RevokeBrokerSessionResponse{SessionId: req.Msg.GetSessionId(), Status: "revoked"}), nil
}

func accessRequestMessage(request accessRequest) *credentials.AccessRequest {
	message := &credentials.AccessRequest{
		Id: request.ID, WorkspaceId: request.WorkspaceID, GrantId: request.GrantID, ItemId: request.ItemID,
		Operation: request.Operation, RequestDigest: request.RequestDigest, Status: request.Status, RequestedBy: request.RequestedBy,
		ExpiresAt: timestamppb.New(request.ExpiresAt), CreatedAt: timestamppb.New(request.CreatedAt),
		Kind: request.Kind, Origin: request.Origin, Username: request.Username,
		SensitiveAction: request.SensitiveAction, RefusedId: request.RefusedID,
		Reason: request.Reason, ReplacesId: request.ReplacesID, Rolling: request.Rolling, GrantIds: request.GrantIDs,
		AlwaysAllowed: request.AlwaysAllowed, DecisionReason: request.DecisionReason,
	}
	message.SessionId = request.SessionID
	message.Result = request.Result
	if p := request.Proposal; p != nil {
		message.Proposal = &credentials.MoneyProposal{Amount: p.Amount, Currency: p.Currency, Counterparty: p.Counterparty, Purpose: p.Purpose, Reference: p.Reference}
	}
	if request.DecidedAt != nil {
		message.DecidedAt = timestamppb.New(*request.DecidedAt)
	}
	for _, place := range request.Places {
		message.Places = append(message.Places, &credentials.AccessPlace{
			ItemId: place.ItemID, Operation: place.Operation, GrantId: place.GrantID,
			Revision: int64(place.Revision), Sensitive: place.Sensitive,
		})
	}
	return message
}

func credentialBrokerConnectError(err error) error {
	switch {
	case errors.Is(err, errDailyLimit):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, errAccessDenied):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, errAssuranceRequired), errors.Is(err, errVaultLocked):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, sql.ErrNoRows):
		return connect.NewError(connect.CodeNotFound, err)
	default:
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
}
