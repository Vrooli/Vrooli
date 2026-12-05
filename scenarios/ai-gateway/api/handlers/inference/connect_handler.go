package inference

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	apiidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"google.golang.org/protobuf/proto"

	"ai-gateway/internal/caller"
	gatewayidentity "ai-gateway/internal/identity"
	internalinference "ai-gateway/internal/inference"
	"ai-gateway/internal/providers"
)

type connectHandler struct {
	service                 *internalinference.Service
	runCallerVerifier       RunCallerVerifier
	runPolicyResolver       RunInferencePolicyResolver
	runBudgetLedger         internalinference.RunBudgetLedger
	providerAccountResolver ProviderAccountResolver
}

type RunCallerVerifier interface {
	VerifyRunCallerAssertion(*http.Request, string, string, string) (gatewayidentity.RunCaller, error)
}

const PrivacyConsentReferenceHeader = "X-Vrooli-AI-Consent-Ref"

const (
	programRuntimeSessionHeader = "X-Vrooli-Program-Runtime-Session-ID"
	programRuntimeProgramHeader = "X-Vrooli-Program-Runtime-Program-ID"
)

func bindPrivacyConsent(ctx context.Context, headers http.Header) (context.Context, error) {
	receipt := strings.TrimSpace(headers.Get("X-Vrooli-AI-Consent-Grant"))
	reference := strings.TrimSpace(headers.Get(PrivacyConsentReferenceHeader))
	if receipt != "" && reference != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provide either a consent receipt or a consent reference"))
	}
	if reference != "" {
		return providers.WithPrivacyConsent(ctx, reference), nil
	}
	return providers.WithPrivacyConsent(ctx, receipt), nil
}

func NewConnectHandler(service *internalinference.Service, verifiers ...RunCallerVerifier) *connectHandler {
	handler := &connectHandler{service: service}
	if len(verifiers) > 0 {
		handler.runCallerVerifier = verifiers[0]
	}
	return handler
}

func (h *connectHandler) SetRunInferencePolicyResolver(resolver RunInferencePolicyResolver) {
	if h != nil {
		h.runPolicyResolver = resolver
	}
}

func (h *connectHandler) SetProviderAccountResolver(resolver ProviderAccountResolver) {
	if h != nil {
		h.providerAccountResolver = resolver
	}
}

func (h *connectHandler) SetRunBudgetLedger(ledger internalinference.RunBudgetLedger) {
	if h != nil {
		h.runBudgetLedger = ledger
	}
}

func (h *connectHandler) bindRunCaller(ctx context.Context, headers http.Header, role, rootOperationID string) (context.Context, error) {
	assertion := headers.Get(gatewayidentity.RunCallerAssertionHeader)
	if assertion == "" {
		return ctx, nil
	}
	if h.runCallerVerifier == nil {
		return nil, connect.NewError(connect.CodeUnavailable, gatewayidentity.ErrRunCallerVerifierUnavailable)
	}
	authRequest := &http.Request{Method: http.MethodPost, URL: &url.URL{Path: gatewayidentity.RunCallerAssertionRPCPath}, Header: headers}
	verified, err := h.runCallerVerifier.VerifyRunCallerAssertion(authRequest, assertion, role, rootOperationID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	ctx = gatewayidentity.WithRunCaller(ctx, verified)
	ctx = apiidentity.WithPrincipal(ctx, apiidentity.Principal{Kind: apiidentity.ActorHuman, Subject: verified.ActorID, Owner: verified.BusinessAccountID, Verified: true, Source: apiidentity.SourceConsumerAccessToken})
	return ctx, nil
}

func (h *connectHandler) Run(ctx context.Context, req *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	ctx = providers.WithAccessToken(ctx, req.Header().Get("Authorization"))
	ctx = providers.WithCreditCallerAuthorization(ctx, req.Header().Get(providers.CreditCallerAuthorizationHeader))
	ctx = providers.WithSource(ctx, req.Header().Get("X-Vrooli-AI-Source"))
	ctx, err := bindPrivacyConsent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	ctx = providers.WithGatewayHop(ctx, req.Header().Get("X-Vrooli-Gateway-Hop"))
	ctx, err = h.bindRunCaller(ctx, req.Header(), req.Msg.GetRole(), req.Msg.GetRootOperationId())
	if err != nil {
		return nil, err
	}
	forceLocalProfile := false
	programRuntimeSessionID, programRuntimeProgramID := "", ""
	budgetRunID, budgetRootOperationID := "", ""
	budgetLimitMicros, budgetReserveMicros := int64(0), int64(0)
	if runToken := strings.TrimSpace(req.Header().Get(cliutil.HeaderAgentIdentityToken)); runToken != "" {
		programRuntimeSessionID = strings.TrimSpace(req.Header().Get(programRuntimeSessionHeader))
		programRuntimeProgramID = strings.TrimSpace(req.Header().Get(programRuntimeProgramHeader))
		if !validProgramRuntimeInvocationID(programRuntimeSessionID) || !validProgramRuntimeInvocationID(programRuntimeProgramID) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Program Runtime invocation metadata is required for Agent Manager run inference"))
		}
		requestedSource := strings.ToLower(strings.TrimSpace(req.Header().Get("X-Vrooli-AI-Source")))
		remoteRequested := req.Msg.GetProfile() == sharedv1.Profile_PROFILE_REMOTE_ONLY
		if requestedSource == "local" && remoteRequested {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("local source conflicts with remote-only profile"))
		}
		if (requestedSource == "" || requestedSource == "local") && !remoteRequested {
			if h.runPolicyResolver == nil {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
			}
			resolved, resolveErr := h.runPolicyResolver.Resolve(ctx, runToken, strings.TrimSpace(req.Header().Get(cliutil.HeaderAgentOperationToken)), req.Msg.GetRole(), "local", false)
			if resolveErr != nil || resolved.Authority != "local-only" || resolved.Role != req.Msg.GetRole() || strings.TrimSpace(resolved.RunID) == "" {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager did not confirm an active local-only inference run"))
			}
			forceLocalProfile = true
			ctx = providers.WithSource(ctx, "local")
		} else {
			if h.runPolicyResolver == nil {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
			}
			operationToken := strings.TrimSpace(req.Header().Get(cliutil.HeaderAgentOperationToken))
			resolved, resolveErr := h.runPolicyResolver.Resolve(ctx, runToken, operationToken, req.Msg.GetRole(), requestedSource, remoteRequested)
			if resolveErr != nil {
				return nil, connect.NewError(connect.CodePermissionDenied, resolveErr)
			}
			if err := validateRunInferencePolicy(resolved, req.Msg, req.Header()); err != nil {
				return nil, connect.NewError(connect.CodePermissionDenied, err)
			}
			if resolved.Policy.Source == "own-key" {
				connectionID := strings.TrimPrefix(resolved.Policy.ProviderAccountRef, "provider-account:")
				if h.providerAccountResolver == nil {
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("Integration Hub provider account resolver is unavailable"))
				}
				account, accountErr := h.providerAccountResolver.Resolve(ctx, resolved.Owner, connectionID)
				if accountErr != nil || account.OwnerSubject != resolved.Owner || account.ConnectionID != connectionID || account.ConnectorID != "openrouter" || strings.TrimSpace(account.CredentialAuthorityRef) == "" {
					return nil, connect.NewError(connect.CodePermissionDenied, errors.New("run owner has no eligible connected provider account"))
				}
				resolved.Policy.ProviderAccountRef = "provider-account:" + account.ConnectorID + ":" + account.CredentialAuthorityRef
			}
			if h.runBudgetLedger == nil {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager cumulative inference budget ledger is unavailable"))
			}
			budgetRootOperationID = strings.TrimSpace(req.Msg.GetRootOperationId())
			if !validRunBudgetOperationID(budgetRootOperationID) {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Agent Manager remote inference requires a stable root_operation_id"))
			}
			budgetRunID = resolved.RunID
			budgetLimitMicros = resolved.Policy.MaxSpendMicros
			budgetReserveMicros = req.Msg.GetSpendLimit().GetMaxCostMicros()
			ctx = apiidentity.WithPrincipal(ctx, apiidentity.Principal{Kind: apiidentity.ActorHuman, Subject: resolved.Owner, Verified: true, Source: "agent-manager-run-policy"})
			ctx = providers.WithSource(ctx, resolved.Policy.Source)
			ctx = providers.WithPrivacyConsent(ctx, resolved.Policy.ConsentRef)
			ctx = providers.WithProviderAccountRef(ctx, resolved.Policy.ProviderAccountRef)
		}
	}
	request := internalinference.ProviderRequest{
		Source: req.Msg.GetSource(), SchemaJSON: req.Msg.GetSchemaJson(), Instruction: req.Msg.GetInstruction(), Role: req.Msg.GetRole(),
		Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
		PrivacyProvenance: req.Msg.GetPrivacyProvenance(), AllowSemanticEscalation: req.Msg.GetAllowSemanticEscalation(),
		Turns: req.Msg.GetTurns(), Attachments: req.Msg.GetAttachments(),
		MaxOutputTokens:  req.Msg.GetMaxOutputTokens(),
		MaxProviderCalls: req.Msg.GetMaxProviderCalls(),
		SpendLimit:       req.Msg.GetSpendLimit(),
		RootOperationID:  req.Msg.GetRootOperationId(),
		BrowserSession:   req.Msg.GetBrowserSession(),
		CPUOnly:          req.Msg.GetCpuOnly(),
	}
	if forceLocalProfile {
		request.Profile = sharedv1.Profile_PROFILE_LOCAL_ONLY
	}
	digestRequest := proto.Clone(req.Msg).(*inferencev1.RunRequest)
	digestRequest.RootOperationId = ""
	if encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(digestRequest); err == nil {
		// A verified LPBS caller is part of the recovery identity. Without this
		// binding, another account that learns a root operation id and submits
		// identical content could read its accounting-only recovery receipt.
		// Keep generic internal Run calls compatible when no consumer principal
		// was supplied; the LPBS door assertion is the authority for this scope.
		if runCaller, ok := gatewayidentity.RunCallerFromContext(ctx); ok {
			encoded = append(encoded, []byte("\x00lpbs-run-caller\x00"+runCaller.BusinessAccountID+"\x00"+runCaller.ActorID+"\x00"+runCaller.AppKey)...)
		}
		if budgetRunID != "" {
			encoded = append(encoded, []byte("\x00agent-manager-run\x00"+budgetRunID+"\x00program-runtime-session\x00"+programRuntimeSessionID+"\x00program-runtime-program\x00"+programRuntimeProgramID)...)
		}
		digest := sha256.Sum256(encoded)
		request.RequestDigest = hex.EncodeToString(digest[:])
	}
	// A present SamplingControls with no temperature is not the same as an
	// explicit 0, so read presence through the optional accessor rather than the
	// zero value.
	if sampling := req.Msg.GetSampling(); sampling != nil && sampling.Temperature != nil {
		request.Temperature = proto.Float64(sampling.GetTemperature())
	}
	if budgetRootOperationID != "" {
		if request.RequestDigest == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Agent Manager remote inference request digest is unavailable"))
		}
		_, err := h.runBudgetLedger.Reserve(ctx, budgetRunID, budgetRootOperationID, request.RequestDigest, budgetLimitMicros, budgetReserveMicros)
		if err != nil {
			if errors.Is(err, internalinference.ErrRunBudgetExceeded) {
				return nil, connect.NewError(connect.CodeResourceExhausted, err)
			}
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
	}
	response := h.service.Run(ctx, request)
	if budgetRootOperationID != "" {
		if err := settleOrReleaseRunBudget(ctx, h.runBudgetLedger, budgetRootOperationID, response); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("Agent Manager inference accounting is unresolved; retry with the same root_operation_id: %w", err))
		}
	}
	if response != nil {
		response.ProgramRuntimeSessionId = programRuntimeSessionID
		response.ProgramRuntimeProgramId = programRuntimeProgramID
	}
	return connect.NewResponse(response), nil
}

func validRunBudgetOperationID(value string) bool {
	return len(value) >= 32 && len(value) <= 128 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, " \t\r\n")
}

func settleOrReleaseRunBudget(ctx context.Context, ledger internalinference.RunBudgetLedger, rootOperationID string, response *inferencev1.RunResponse) error {
	if ledger == nil || response == nil {
		return errors.New("Agent Manager inference accounting result is unavailable")
	}
	if response.GetProviderCallsMade() == 0 && response.GetRecovery() == nil {
		return ledger.Release(ctx, rootOperationID)
	}
	usage := response.GetUsage()
	if usage == nil || usage.GetCostProvenance() != inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED {
		return nil // Retain the full reservation until an authoritative cost receipt exists.
	}
	return ledger.Settle(ctx, rootOperationID, usage.GetCostMicros())
}

func validProgramRuntimeInvocationID(value string) bool {
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, "\r\n")
}

func validateRunInferencePolicy(resolved ResolvedRunInferencePolicy, request *inferencev1.RunRequest, headers http.Header) error {
	if request == nil || resolved.Authority != "human-reviewed-operation-grant" || strings.TrimSpace(resolved.RunID) == "" ||
		strings.TrimSpace(resolved.Owner) == "" || strings.TrimSpace(resolved.GrantID) == "" || strings.TrimSpace(resolved.Approver) != strings.TrimSpace(resolved.Owner) ||
		resolved.Role != request.GetRole() || resolved.Policy.MaxSpendMicros <= 0 {
		return errors.New("Agent Manager inference policy does not match the request")
	}
	roleAllowed := false
	for _, role := range resolved.Policy.Roles {
		if role == request.GetRole() {
			roleAllowed = true
			break
		}
	}
	if !roleAllowed {
		return errors.New("inference role is outside the run policy")
	}
	privacy := strings.ToLower(strings.TrimPrefix(request.GetPrivacyClass().String(), "PRIVACY_CLASS_"))
	privacyAllowed := false
	for _, class := range resolved.Policy.PrivacyClasses {
		if class == privacy {
			privacyAllowed = true
			break
		}
	}
	if !privacyAllowed {
		return errors.New("inference privacy class is outside the run policy")
	}
	if source := strings.ToLower(strings.TrimSpace(headers.Get("X-Vrooli-AI-Source"))); source != "" && source != resolved.Policy.Source {
		return errors.New("inference source does not match the run policy")
	}
	if receipt := strings.TrimSpace(headers.Get("X-Vrooli-AI-Consent-Grant")); receipt != "" {
		return errors.New("run policy calls must use the admitted consent reference")
	}
	if reference := strings.TrimSpace(headers.Get(PrivacyConsentReferenceHeader)); reference != "" && reference != resolved.Policy.ConsentRef {
		return errors.New("consent reference does not match the run policy")
	}
	if request.GetSpendLimit() == nil || request.GetSpendLimit().GetMaxCostMicros() <= 0 || request.GetSpendLimit().GetMaxCostMicros() > resolved.Policy.MaxSpendMicros {
		return errors.New("inference spend limit is missing or exceeds the run policy")
	}
	if resolved.Policy.Source == "own-key" {
		connectionID := strings.TrimPrefix(resolved.Policy.ProviderAccountRef, "provider-account:")
		if connectionID == resolved.Policy.ProviderAccountRef || len(connectionID) > 128 || strings.ContainsAny(connectionID, "/\\\r\n") {
			return errors.New("own-key policy must identify a Hub connection ID")
		}
		if request.GetSpendLimit().GetFundingRoute() != "byok" {
			return errors.New("own-key spend limit must use the BYOK funding route")
		}
		request.SpendLimit.InputFingerprint = runInputFingerprint(request)
		return nil
	}
	if resolved.Policy.Source == "vrooli-credits" {
		return errors.New("Vrooli credit admission is unavailable for Agent Manager run policy dispatch")
	}
	return errors.New("run policy source is unsupported")
}

// runInputFingerprint binds provider spend authorization to the exact typed
// request while excluding spend metadata and the idempotency name. Gateway
// computes it after admission so a caller cannot choose or replay a fingerprint
// for different inference inputs.
func runInputFingerprint(request *inferencev1.RunRequest) string {
	if request == nil {
		return ""
	}
	canonical := proto.Clone(request).(*inferencev1.RunRequest)
	canonical.SpendLimit = nil
	canonical.RootOperationId = ""
	encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(canonical)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func (h *connectHandler) RunBatch(ctx context.Context, req *connect.Request[inferencev1.RunBatchRequest]) (*connect.Response[inferencev1.RunBatchResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	ctx = providers.WithAccessToken(ctx, req.Header().Get("Authorization"))
	ctx = providers.WithCreditCallerAuthorization(ctx, req.Header().Get(providers.CreditCallerAuthorizationHeader))
	ctx = providers.WithSource(ctx, req.Header().Get("X-Vrooli-AI-Source"))
	var err error
	ctx, err = bindPrivacyConsent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	ctx = providers.WithGatewayHop(ctx, req.Header().Get("X-Vrooli-Gateway-Hop"))
	programRuntimeSessionID, programRuntimeProgramID := "", ""
	if runToken := strings.TrimSpace(req.Header().Get(cliutil.HeaderAgentIdentityToken)); runToken != "" {
		programRuntimeSessionID = strings.TrimSpace(req.Header().Get(programRuntimeSessionHeader))
		programRuntimeProgramID = strings.TrimSpace(req.Header().Get(programRuntimeProgramHeader))
		if !validProgramRuntimeInvocationID(programRuntimeSessionID) || !validProgramRuntimeInvocationID(programRuntimeProgramID) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Program Runtime invocation metadata is required for Agent Manager batch inference"))
		}
		requestedSource := strings.ToLower(strings.TrimSpace(req.Header().Get("X-Vrooli-AI-Source")))
		remoteRequested := req.Msg.GetProfile() == sharedv1.Profile_PROFILE_REMOTE_ONLY
		if requestedSource != "" && requestedSource != "local" {
			remoteRequested = true
		}
		if requestedSource == "local" && remoteRequested {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("local source conflicts with remote-only profile"))
		}
		if remoteRequested {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager remote batch inference requires operation-scoped spend admission, which is unavailable"))
		}
		if h.runPolicyResolver == nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
		}
		resolved, resolveErr := h.runPolicyResolver.Resolve(ctx, runToken, strings.TrimSpace(req.Header().Get(cliutil.HeaderAgentOperationToken)), req.Msg.GetRole(), "local", false)
		if resolveErr != nil || resolved.Authority != "local-only" || resolved.Role != req.Msg.GetRole() || strings.TrimSpace(resolved.RunID) == "" {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager did not confirm an active local-only inference run"))
		}
		req.Msg.Profile = sharedv1.Profile_PROFILE_LOCAL_ONLY
		ctx = providers.WithSource(ctx, "local")
	}
	requests := make([]internalinference.ProviderRequest, 0, len(req.Msg.GetItems()))
	for _, item := range req.Msg.GetItems() {
		requests = append(requests, internalinference.ProviderRequest{
			Source: item.GetSource(), SchemaJSON: req.Msg.GetSchemaJson(), Instruction: req.Msg.GetInstruction(), Role: req.Msg.GetRole(),
			Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
			PrivacyProvenance: req.Msg.GetPrivacyProvenance(),
		})
	}
	response := h.service.RunBatch(ctx, requests)
	if response != nil {
		for _, result := range response.GetResults() {
			if result == nil {
				continue
			}
			result.ProgramRuntimeSessionId = programRuntimeSessionID
			result.ProgramRuntimeProgramId = programRuntimeProgramID
		}
	}
	return connect.NewResponse(response), nil
}

func (h *connectHandler) Embed(ctx context.Context, req *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	if err := rejectAgentRunIdentity(req.Header()); err != nil {
		return nil, err
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	ctx = providers.WithAccessToken(ctx, req.Header().Get("Authorization"))
	ctx = providers.WithCreditCallerAuthorization(ctx, req.Header().Get(providers.CreditCallerAuthorizationHeader))
	response := h.service.Embed(ctx, internalinference.EmbeddingRequest{
		Role: req.Msg.GetRole(), Texts: req.Msg.GetTexts(), Sampling: req.Msg.GetSampling() != nil,
		Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
		PrivacyProvenance: req.Msg.GetPrivacyProvenance(),
	})
	return connect.NewResponse(response), nil
}

func (h *connectHandler) Decide(ctx context.Context, req *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	if err := rejectAgentRunIdentity(req.Header()); err != nil {
		return nil, err
	}
	// The enum fallback runs the typed path, which may reach the metered
	// provider on the caller's behalf.
	ctx = caller.Observe(ctx, req.Peer().Addr)
	ctx = internalinference.WithResidencyOwner(ctx, h.service.ResidencyOwner(ctx))
	ctx = providers.WithAccessToken(ctx, req.Header().Get("Authorization"))
	ctx = providers.WithCreditCallerAuthorization(ctx, req.Header().Get(providers.CreditCallerAuthorizationHeader))
	ctx = providers.WithSource(ctx, req.Header().Get("X-Vrooli-AI-Source"))
	var err error
	ctx, err = bindPrivacyConsent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	ctx = providers.WithGatewayHop(ctx, req.Header().Get("X-Vrooli-Gateway-Hop"))
	return connect.NewResponse(h.service.Decide(ctx, internalinference.DecisionRequest{
		Role: req.Msg.GetRole(), State: req.Msg.GetState(), StateJSON: req.Msg.GetStateJson(),
		Questions: req.Msg.GetQuestions(), Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
		PrivacyProvenance: req.Msg.GetPrivacyProvenance(), PinResourceRole: req.Msg.GetPinResourceRole(), ResidencyLeaseID: req.Msg.GetResidencyLeaseId(),
		RootOperationID: req.Msg.GetRootOperationId(),
	})), nil
}

func (h *connectHandler) AcquireLease(ctx context.Context, req *connect.Request[inferencev1.AcquireLeaseRequest]) (*connect.Response[inferencev1.AcquireLeaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	response := h.service.AcquireResidencyLease(ctx, req.Msg.GetResourceRole(), time.Duration(req.Msg.GetMaxDwellMs())*time.Millisecond, time.Duration(req.Msg.GetQueueTimeoutMs())*time.Millisecond)
	return connect.NewResponse(response), nil
}

func (h *connectHandler) RenewLease(ctx context.Context, req *connect.Request[inferencev1.RenewLeaseRequest]) (*connect.Response[inferencev1.RenewLeaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	response := h.service.RenewResidencyLease(ctx, req.Msg.GetLeaseId(), time.Duration(req.Msg.GetMaxDwellMs())*time.Millisecond)
	return connect.NewResponse(response), nil
}

func (h *connectHandler) ReleaseLease(ctx context.Context, req *connect.Request[inferencev1.ReleaseLeaseRequest]) (*connect.Response[inferencev1.ReleaseLeaseResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	response := h.service.ReleaseResidencyLease(ctx, req.Msg.GetLeaseId())
	return connect.NewResponse(response), nil
}

func (h *connectHandler) DecideBatch(ctx context.Context, req *connect.Request[inferencev1.DecideBatchRequest]) (*connect.Response[inferencev1.DecideBatchResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
	}
	if err := rejectAgentRunIdentity(req.Header()); err != nil {
		return nil, err
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	ctx = providers.WithAccessToken(ctx, req.Header().Get("Authorization"))
	ctx = providers.WithCreditCallerAuthorization(ctx, req.Header().Get(providers.CreditCallerAuthorizationHeader))
	ctx = providers.WithSource(ctx, req.Header().Get("X-Vrooli-AI-Source"))
	var err error
	ctx, err = bindPrivacyConsent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	ctx = providers.WithGatewayHop(ctx, req.Header().Get("X-Vrooli-Gateway-Hop"))
	items := make([]internalinference.DecisionRequest, 0, len(req.Msg.GetItems()))
	for _, item := range req.Msg.GetItems() {
		items = append(items, internalinference.DecisionRequest{State: item.GetState(), StateJSON: item.GetStateJson()})
	}
	return connect.NewResponse(h.service.DecideBatch(ctx, internalinference.DecisionRequest{
		Role: req.Msg.GetRole(), Questions: req.Msg.GetQuestions(), Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
		PrivacyProvenance: req.Msg.GetPrivacyProvenance(), PinResourceRole: req.Msg.GetPinResourceRole(),
	}, items)), nil
}

// rejectAgentRunIdentity prevents the run identity accepted by typed Run from
// being silently ignored by adjacent inference methods. Each method needs its
// own operation-bound admission contract before it can accept that identity.
func rejectAgentRunIdentity(header http.Header) error {
	for _, token := range header.Values(cliutil.HeaderAgentIdentityToken) {
		if strings.TrimSpace(token) != "" {
			return connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager run identity is not admitted for this inference method"))
		}
	}
	return nil
}
