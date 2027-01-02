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
	runCreditIssuer         RunCreditAssertionIssuer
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

func (h *connectHandler) SetRunCreditAssertionIssuer(issuer RunCreditAssertionIssuer) {
	if h != nil {
		h.runCreditIssuer = issuer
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
	source, sourceOK := optionalSingleHeader(req.Header(), "X-Vrooli-AI-Source")
	if !sourceOK {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("inference source header is ambiguous"))
	}
	if strings.EqualFold(strings.TrimSpace(source), "vrooli-credits") &&
		(internalinference.IsCreditFeatureRole(req.Msg.GetRole()) || len(req.Header().Values(cliutil.HeaderAgentIdentityToken)) > 0) {
		callerAuthorization, callerOK := optionalSingleHeader(req.Header(), providers.CreditCallerAuthorizationHeader)
		userAuthorization, userOK := optionalSingleHeader(req.Header(), "Authorization")
		runBound := len(req.Header().Values(cliutil.HeaderAgentIdentityToken)) > 0
		if !callerOK || strings.TrimSpace(callerAuthorization) == "" || (!runBound && (!userOK || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(userAuthorization)), "bearer "))) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Vrooli-credit inference requires a caller identity and, outside an admitted run, an LPBS user assertion"))
		}
		if err := bindVrooliCreditSpendLimit(req.Msg); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	forceLocalProfile := false
	programRuntimeSessionID, programRuntimeProgramID := "", ""
	budgetRunID, budgetRootOperationID := "", ""
	budgetLimitMicros, budgetReserveMicros := int64(0), int64(0)
	runTokenValues := req.Header().Values(cliutil.HeaderAgentIdentityToken)
	if len(runTokenValues) > 0 {
		if len(runTokenValues) != 1 || runTokenValues[0] == "" || runTokenValues[0] != strings.TrimSpace(runTokenValues[0]) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager run identity header is ambiguous"))
		}
		runToken := runTokenValues[0]
		operationToken, operationOK := optionalSingleHeader(req.Header(), cliutil.HeaderAgentOperationToken)
		requestedSourceValue, sourceOK := optionalSingleHeader(req.Header(), "X-Vrooli-AI-Source")
		if !operationOK || !sourceOK {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager run inference headers are ambiguous"))
		}
		var ok bool
		programRuntimeSessionID, programRuntimeProgramID, ok = programRuntimeInvocation(req.Header())
		if !ok {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Program Runtime invocation metadata is required for Agent Manager run inference"))
		}
		requestedSource := strings.ToLower(requestedSourceValue)
		remoteRequested := req.Msg.GetProfile() == sharedv1.Profile_PROFILE_REMOTE_ONLY
		if requestedSource == "local" && remoteRequested {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("local source conflicts with remote-only profile"))
		}
		if (requestedSource == "" || requestedSource == "local") && !remoteRequested {
			if h.runPolicyResolver == nil {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
			}
			resolved, resolveErr := h.runPolicyResolver.Resolve(ctx, runToken, operationToken, req.Msg.GetRole(), "local", false)
			if resolveErr != nil || resolved.Authority != "local-only" || resolved.Role != req.Msg.GetRole() || strings.TrimSpace(resolved.RunID) == "" {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager did not confirm an active local-only inference run"))
			}
			forceLocalProfile = true
			ctx = providers.WithSource(ctx, "local")
		} else {
			if h.runPolicyResolver == nil {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
			}
			resolved, resolveErr := h.runPolicyResolver.Resolve(ctx, runToken, operationToken, req.Msg.GetRole(), requestedSource, remoteRequested)
			if resolveErr != nil {
				return nil, connect.NewError(connect.CodePermissionDenied, resolveErr)
			}
			runCaller, hasRunCaller := gatewayidentity.RunCallerFromContext(ctx)
			if resolved.Policy.Source == "vrooli-credits" {
				if h.runCreditIssuer == nil || h.runCallerVerifier == nil {
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("LPBS run credit assertion issuer is unavailable"))
				}
				fingerprint := runInputFingerprint(req.Msg)
				assertion, issueErr := h.runCreditIssuer.Issue(ctx, resolved, req.Msg.GetRole(), req.Msg.GetRootOperationId(), fingerprint, req.Msg.GetSpendLimit().GetMaxCostMicros())
				if issueErr != nil {
					return nil, connect.NewError(connect.CodePermissionDenied, issueErr)
				}
				authRequest := &http.Request{Method: http.MethodPost, URL: &url.URL{Path: gatewayidentity.RunCallerAssertionRPCPath}, Header: req.Header()}
				verified, verifyErr := h.runCallerVerifier.VerifyRunCallerAssertion(authRequest, assertion, req.Msg.GetRole(), req.Msg.GetRootOperationId())
				if verifyErr != nil {
					return nil, connect.NewError(connect.CodePermissionDenied, errors.New("LPBS run credit assertion did not verify against the admitted operation"))
				}
				ctx = providers.WithAccessToken(ctx, "Bearer "+assertion)
				ctx = gatewayidentity.WithRunCaller(ctx, verified)
				runCaller, hasRunCaller = verified, true
			}
			var verifiedRunCaller *gatewayidentity.RunCaller
			if hasRunCaller {
				verifiedRunCaller = &runCaller
			}
			if err := validateRunInferencePolicyForCaller(resolved, req.Msg, req.Header(), verifiedRunCaller); err != nil {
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

func bindVrooliCreditSpendLimit(request *inferencev1.RunRequest) error {
	if request == nil || request.GetProfile() != sharedv1.Profile_PROFILE_REMOTE_ONLY || request.GetSpendLimit() == nil || request.GetMaxOutputTokens() <= 0 || !validVrooliCreditOperationID(request.GetRootOperationId()) {
		return errors.New("Vrooli-credit inference requires a positive spend ceiling, output bound, and UUID root operation ID")
	}
	limit := request.GetSpendLimit()
	if limit.GetMaxCostMicros() <= 0 || limit.GetFundingRoute() != "vrooli_credits" || limit.GetImageCount() < 0 || limit.GetImageCount() > 4 || len(limit.GetReferenceSha256()) != int(limit.GetImageCount()) {
		return errors.New("Vrooli-credit spend ceiling has invalid route or image bindings")
	}
	images := make([]*sharedv1.Attachment, 0, len(request.GetAttachments()))
	for _, attachment := range request.GetAttachments() {
		if attachment == nil || attachment.GetModality() != sharedv1.Modality_MODALITY_IMAGE || attachment.GetInlineBytes() == nil {
			return errors.New("Vrooli-credit images must be bounded inline image references")
		}
		images = append(images, attachment)
	}
	if int32(len(images)) != limit.GetImageCount() {
		return errors.New("Vrooli-credit image references do not match the request")
	}
	for index, image := range images {
		digest := sha256.Sum256(image.GetInlineBytes())
		if hex.EncodeToString(digest[:]) != limit.GetReferenceSha256()[index] {
			return errors.New("Vrooli-credit image digest does not match the request")
		}
	}
	limit.OperationId = request.GetRootOperationId()
	limit.InputFingerprint = runInputFingerprint(request)
	if len(limit.GetInputFingerprint()) != 64 || limit.GetInputFingerprint() != strings.ToLower(limit.GetInputFingerprint()) {
		return errors.New("Vrooli-credit input fingerprint could not be computed")
	}
	if _, err := hex.DecodeString(limit.GetInputFingerprint()); err != nil {
		return errors.New("Vrooli-credit input fingerprint could not be computed")
	}
	return nil
}

func validVrooliCreditOperationID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(decoded) == 16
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
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, " \t\r\n")
}

func programRuntimeInvocation(headers http.Header) (string, string, bool) {
	sessionValues := headers.Values(programRuntimeSessionHeader)
	programValues := headers.Values(programRuntimeProgramHeader)
	if len(sessionValues) != 1 || len(programValues) != 1 ||
		sessionValues[0] != strings.TrimSpace(sessionValues[0]) || programValues[0] != strings.TrimSpace(programValues[0]) ||
		!validProgramRuntimeInvocationID(sessionValues[0]) || !validProgramRuntimeInvocationID(programValues[0]) {
		return "", "", false
	}
	return sessionValues[0], programValues[0], true
}

func optionalSingleHeader(headers http.Header, name string) (string, bool) {
	values := headers.Values(name)
	if len(values) == 0 {
		return "", true
	}
	if len(values) != 1 || values[0] == "" || values[0] != strings.TrimSpace(values[0]) {
		return "", false
	}
	return values[0], true
}

func validateRunInferencePolicy(resolved ResolvedRunInferencePolicy, request *inferencev1.RunRequest, headers http.Header) error {
	return validateRunInferencePolicyForCaller(resolved, request, headers, nil)
}

func validateRunInferencePolicyForCaller(resolved ResolvedRunInferencePolicy, request *inferencev1.RunRequest, headers http.Header, runCaller *gatewayidentity.RunCaller) error {
	if request == nil {
		return errors.New("Agent Manager inference request is missing")
	}
	if err := validateRunInferenceSpendPolicy(resolved, request.GetRole(), request.GetProfile(), request.GetPrivacyClass(), request.GetSpendLimit(), request.GetRootOperationId(), headers); err != nil {
		return err
	}
	request.SpendLimit.OperationId = request.GetRootOperationId()
	if !validRunBudgetOperationID(request.SpendLimit.GetOperationId()) {
		return errors.New("run inference spend limit must bind to the stable root operation ID")
	}
	request.SpendLimit.InputFingerprint = runInputFingerprint(request)
	if resolved.Policy.Source == "vrooli-credits" {
		if runCaller == nil {
			return errors.New("Agent Manager Vrooli-credit inference requires an LPBS run assertion")
		}
		caller := *runCaller
		binding := caller.AgentManagerRun
		if binding == nil || caller.Source != "lpbs-agent-manager-run" ||
			caller.ActorID != resolved.OwnerProviderSubject || caller.OperationID != request.GetRootOperationId() ||
			caller.MaxCostMicros != request.GetSpendLimit().GetMaxCostMicros() ||
			binding.RunID != resolved.RunID || binding.AuthorizationID != resolved.GrantID ||
			binding.RequestFingerprint != request.SpendLimit.GetInputFingerprint() {
			return errors.New("LPBS run assertion does not match the active Agent Manager grant and exact inference request")
		}
	}
	return nil
}

// validateRunInferenceSpendPolicy is the common run-bound authority check for
// typed Run and Decide. Each method derives a different canonical fingerprint
// only after this shared source, role, privacy, consent, account, and budget
// policy has passed.
func validateRunInferenceSpendPolicy(resolved ResolvedRunInferencePolicy, role string, profile sharedv1.Profile, privacyClass sharedv1.PrivacyClass, spendLimit *inferencev1.SpendLimit, rootOperationID string, headers http.Header) error {
	if resolved.Authority != "human-reviewed-operation-grant" || strings.TrimSpace(resolved.RunID) == "" ||
		strings.TrimSpace(resolved.Owner) == "" || strings.TrimSpace(resolved.GrantID) == "" || strings.TrimSpace(resolved.Approver) != strings.TrimSpace(resolved.Owner) ||
		resolved.Role != role || resolved.Policy.MaxSpendMicros <= 0 {
		return errors.New("Agent Manager inference policy does not match the request")
	}
	if profile != sharedv1.Profile_PROFILE_REMOTE_ONLY {
		return errors.New("remote Agent Manager inference requires the remote-only Gateway profile")
	}
	if source := strings.ToLower(strings.TrimSpace(headers.Get("X-Vrooli-AI-Source"))); source != "" && source != resolved.Policy.Source {
		return errors.New("inference source does not match the run policy")
	}
	if strings.TrimSpace(headers.Get("X-Vrooli-AI-Consent-Grant")) != "" {
		return errors.New("run policy calls must use the admitted consent reference")
	}
	if reference := strings.TrimSpace(headers.Get(PrivacyConsentReferenceHeader)); reference != "" && reference != resolved.Policy.ConsentRef {
		return errors.New("consent reference does not match the run policy")
	}
	if resolved.Policy.Source == "vrooli-credits" {
		if !containsString(resolved.Policy.Roles, role) {
			return errors.New("inference role is outside the run policy")
		}
		if spendLimit == nil || spendLimit.GetMaxCostMicros() <= 0 || spendLimit.GetMaxCostMicros() > resolved.Policy.MaxSpendMicros ||
			spendLimit.GetFundingRoute() != "vrooli_credits" || !validVrooliCreditOperationID(rootOperationID) ||
			int(spendLimit.GetImageCount()) != len(spendLimit.GetReferenceSha256()) {
			return errors.New("Vrooli-credit spend limit must bind a bounded call to the approved run budget")
		}
		privacy := strings.ToLower(strings.TrimPrefix(privacyClass.String(), "PRIVACY_CLASS_"))
		if !containsString(resolved.Policy.PrivacyClasses, privacy) {
			return errors.New("inference privacy class is outside the run policy")
		}
		return nil
	}
	if resolved.Policy.Source != "own-key" {
		return errors.New("run policy source is unsupported")
	}
	if !containsString(resolved.Policy.Roles, role) {
		return errors.New("inference role is outside the run policy")
	}
	privacy := strings.ToLower(strings.TrimPrefix(privacyClass.String(), "PRIVACY_CLASS_"))
	if !containsString(resolved.Policy.PrivacyClasses, privacy) {
		return errors.New("inference privacy class is outside the run policy")
	}
	if spendLimit == nil || spendLimit.GetMaxCostMicros() <= 0 || spendLimit.GetMaxCostMicros() > resolved.Policy.MaxSpendMicros {
		return errors.New("inference spend limit is missing or exceeds the run policy")
	}
	connectionID := strings.TrimPrefix(resolved.Policy.ProviderAccountRef, "provider-account:")
	if connectionID == resolved.Policy.ProviderAccountRef || len(connectionID) > 128 || strings.ContainsAny(connectionID, "/\\\r\n") {
		return errors.New("own-key policy must identify a Hub connection ID")
	}
	if spendLimit.GetFundingRoute() != "byok" || !validRunBudgetOperationID(rootOperationID) {
		return errors.New("own-key spend limit must use BYOK funding and a stable root operation ID")
	}
	return nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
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
	runTokenValues := req.Header().Values(cliutil.HeaderAgentIdentityToken)
	if len(runTokenValues) > 0 {
		if len(runTokenValues) != 1 || runTokenValues[0] == "" || runTokenValues[0] != strings.TrimSpace(runTokenValues[0]) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager run identity header is ambiguous"))
		}
		runToken := runTokenValues[0]
		operationToken, operationOK := optionalSingleHeader(req.Header(), cliutil.HeaderAgentOperationToken)
		requestedSourceValue, sourceOK := optionalSingleHeader(req.Header(), "X-Vrooli-AI-Source")
		if !operationOK || !sourceOK {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager batch inference headers are ambiguous"))
		}
		var ok bool
		programRuntimeSessionID, programRuntimeProgramID, ok = programRuntimeInvocation(req.Header())
		if !ok {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Program Runtime invocation metadata is required for Agent Manager batch inference"))
		}
		requestedSource := strings.ToLower(requestedSourceValue)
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
		resolved, resolveErr := h.runPolicyResolver.Resolve(ctx, runToken, operationToken, req.Msg.GetRole(), "local", false)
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
	if err := h.admitEmbeddingRun(ctx, req.Header(), req.Msg.GetRole(), req.Msg.GetProfile()); err != nil {
		return nil, err
	}
	ctx = caller.Observe(ctx, req.Peer().Addr)
	ctx = providers.WithAccessToken(ctx, req.Header().Get("Authorization"))
	ctx = providers.WithCreditCallerAuthorization(ctx, req.Header().Get(providers.CreditCallerAuthorizationHeader))
	response := h.service.EmbedWithRequestID(ctx, internalinference.EmbeddingRequest{
		Role: req.Msg.GetRole(), Texts: req.Msg.GetTexts(), Sampling: req.Msg.GetSampling() != nil,
		Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
		PrivacyProvenance: req.Msg.GetPrivacyProvenance(),
	}, req.Header().Get("X-Vrooli-Request-ID"))
	return connect.NewResponse(response), nil
}

func (h *connectHandler) Decide(ctx context.Context, req *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalinference.ErrUnavailable)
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
	ctx, budget, err := h.admitRunBoundDecision(ctx, req)
	if err != nil {
		return nil, err
	}
	response := h.service.Decide(ctx, internalinference.DecisionRequest{
		Role: req.Msg.GetRole(), State: req.Msg.GetState(), StateJSON: req.Msg.GetStateJson(),
		Questions: req.Msg.GetQuestions(), Profile: req.Msg.GetProfile(), PrivacyClass: req.Msg.GetPrivacyClass(),
		PrivacyProvenance: req.Msg.GetPrivacyProvenance(), PinResourceRole: req.Msg.GetPinResourceRole(), ResidencyLeaseID: req.Msg.GetResidencyLeaseId(),
		RootOperationID: req.Msg.GetRootOperationId(), SpendLimit: req.Msg.GetSpendLimit(),
	})
	if budget != nil {
		if err := settleOrReleaseDecisionBudget(ctx, h.runBudgetLedger, budget.rootOperationID, response); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("Agent Manager decision accounting is unresolved; retry with the same root_operation_id: %w", err))
		}
	}
	return connect.NewResponse(response), nil
}

type decisionBudgetAdmission struct {
	rootOperationID string
}

// admitRunBoundDecision admits only local decisions or bounded own-key choice
// decisions whose sole candidate is the typed classify fallback. Direct
// hosted decision models and Vrooli-credit Decide remain on their separately
// governed routes.
func (h *connectHandler) admitRunBoundDecision(ctx context.Context, req *connect.Request[inferencev1.DecideRequest]) (context.Context, *decisionBudgetAdmission, error) {
	runTokens := req.Header().Values(cliutil.HeaderAgentIdentityToken)
	if len(runTokens) == 0 {
		return ctx, nil, nil
	}
	if len(runTokens) != 1 || runTokens[0] == "" || runTokens[0] != strings.TrimSpace(runTokens[0]) {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager run identity header is ambiguous"))
	}
	runToken := runTokens[0]
	request := req.Msg
	operationValues := req.Header().Values(cliutil.HeaderAgentOperationToken)
	if len(operationValues) != 1 || operationValues[0] == "" || operationValues[0] != strings.TrimSpace(operationValues[0]) {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager decisions require one Program Runtime binding and one operation proof"))
	}
	sessionID, programID, ok := programRuntimeInvocation(req.Header())
	if !ok {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("Program Runtime invocation metadata is required for Agent Manager run decisions"))
	}
	if h.runPolicyResolver == nil {
		return ctx, nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
	}
	sourceValues := req.Header().Values("X-Vrooli-AI-Source")
	if len(sourceValues) != 1 {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager decision requires exactly one inference source"))
	}
	requestedSource := strings.ToLower(strings.TrimSpace(sourceValues[0]))
	remoteRequested := request.GetProfile() == sharedv1.Profile_PROFILE_REMOTE_ONLY
	operationToken := strings.TrimSpace(operationValues[0])
	if (requestedSource == "" || requestedSource == "local") && !remoteRequested {
		resolved, err := h.runPolicyResolver.Resolve(ctx, runToken, operationToken, request.GetRole(), "local", false)
		if err != nil || resolved.Authority != "local-only" || resolved.Role != request.GetRole() || strings.TrimSpace(resolved.RunID) == "" {
			return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager did not confirm an active local-only decision run"))
		}
		request.Profile = sharedv1.Profile_PROFILE_LOCAL_ONLY
		ctx = providers.WithSource(ctx, "local")
		return ctx, nil, nil
	}
	if requestedSource != "own-key" || !remoteRequested {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager run Decide currently admits only local or own-key enum decisions"))
	}
	resolved, err := h.runPolicyResolver.Resolve(ctx, runToken, operationToken, request.GetRole(), requestedSource, true)
	if err != nil {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if err := validateRunInferenceDecisionPolicy(resolved, request, req.Header()); err != nil {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if request.GetPinResourceRole() != "classify.fast" || !decisionHasOnlyChoices(request.GetQuestions()) {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("run-bound own-key decisions require choice questions pinned to classify.fast"))
	}
	if h.providerAccountResolver == nil {
		return ctx, nil, connect.NewError(connect.CodeUnavailable, errors.New("Integration Hub provider account resolver is unavailable"))
	}
	connectionID := strings.TrimPrefix(resolved.Policy.ProviderAccountRef, "provider-account:")
	account, accountErr := h.providerAccountResolver.Resolve(ctx, resolved.Owner, connectionID)
	if accountErr != nil || account.OwnerSubject != resolved.Owner || account.ConnectionID != connectionID || account.ConnectorID != "openrouter" || strings.TrimSpace(account.CredentialAuthorityRef) == "" {
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, errors.New("run owner has no eligible connected provider account"))
	}
	if h.runBudgetLedger == nil {
		return ctx, nil, connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager cumulative inference budget ledger is unavailable"))
	}
	request.SpendLimit.OperationId = request.GetRootOperationId()
	request.SpendLimit.InputFingerprint = decisionInputFingerprint(request)
	if request.SpendLimit.GetInputFingerprint() == "" {
		return ctx, nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Agent Manager decision input fingerprint is unavailable"))
	}
	digest := decisionBudgetRequestDigest(request, resolved.RunID, sessionID, programID)
	rootOperationID := strings.TrimSpace(request.GetRootOperationId())
	if digest == "" || !validRunBudgetOperationID(rootOperationID) {
		return ctx, nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Agent Manager remote decision requires a stable root_operation_id"))
	}
	if _, err := h.runBudgetLedger.Reserve(ctx, resolved.RunID, rootOperationID, digest, resolved.Policy.MaxSpendMicros, request.GetSpendLimit().GetMaxCostMicros()); err != nil {
		if errors.Is(err, internalinference.ErrRunBudgetExceeded) {
			return ctx, nil, connect.NewError(connect.CodeResourceExhausted, err)
		}
		return ctx, nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	ctx = apiidentity.WithPrincipal(ctx, apiidentity.Principal{Kind: apiidentity.ActorHuman, Subject: resolved.Owner, Verified: true, Source: "agent-manager-run-policy"})
	ctx = providers.WithSource(ctx, resolved.Policy.Source)
	ctx = providers.WithPrivacyConsent(ctx, resolved.Policy.ConsentRef)
	ctx = providers.WithProviderAccountRef(ctx, "provider-account:"+account.ConnectorID+":"+account.CredentialAuthorityRef)
	return ctx, &decisionBudgetAdmission{rootOperationID: rootOperationID}, nil
}

func validateRunInferenceDecisionPolicy(resolved ResolvedRunInferencePolicy, request *inferencev1.DecideRequest, headers http.Header) error {
	if request == nil {
		return errors.New("Agent Manager decision request is missing")
	}
	if err := validateRunInferenceSpendPolicy(resolved, request.GetRole(), request.GetProfile(), request.GetPrivacyClass(), request.GetSpendLimit(), request.GetRootOperationId(), headers); err != nil {
		return err
	}
	if source := strings.ToLower(strings.TrimSpace(headers.Get("X-Vrooli-AI-Source"))); source != "own-key" {
		return errors.New("decision source does not match the own-key run policy")
	}
	request.SpendLimit.OperationId = request.GetRootOperationId()
	request.SpendLimit.InputFingerprint = decisionInputFingerprint(request)
	if request.SpendLimit.GetInputFingerprint() == "" {
		return errors.New("decision input fingerprint is unavailable")
	}
	return nil
}

func decisionHasOnlyChoices(questions []*inferencev1.DecisionQuestion) bool {
	if len(questions) == 0 {
		return false
	}
	for _, question := range questions {
		if question == nil || question.GetType() != inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE {
			return false
		}
	}
	return true
}

func decisionInputFingerprint(request *inferencev1.DecideRequest) string {
	if request == nil {
		return ""
	}
	canonical := proto.Clone(request).(*inferencev1.DecideRequest)
	canonical.SpendLimit = nil
	canonical.RootOperationId = ""
	encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(canonical)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func decisionBudgetRequestDigest(request *inferencev1.DecideRequest, runID, sessionID, programID string) string {
	if request == nil {
		return ""
	}
	canonical := proto.Clone(request).(*inferencev1.DecideRequest)
	canonical.SpendLimit = nil
	canonical.RootOperationId = ""
	encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(canonical)
	if err != nil {
		return ""
	}
	encoded = append(encoded, []byte("\x00agent-manager-run\x00"+runID+"\x00program-runtime-session\x00"+sessionID+"\x00program-runtime-program\x00"+programID)...)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func settleOrReleaseDecisionBudget(ctx context.Context, ledger internalinference.RunBudgetLedger, rootOperationID string, response *inferencev1.DecideResponse) error {
	if ledger == nil || response == nil {
		return errors.New("Agent Manager decision accounting result is unavailable")
	}
	usage := response.GetUsage()
	if usage != nil && usage.GetCostProvenance() == inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED {
		return ledger.Settle(ctx, rootOperationID, usage.GetCostMicros())
	}
	for _, candidate := range response.GetCandidates() {
		if candidate.GetStatus() == inferencev1.DecisionCandidateStatus_DECISION_CANDIDATE_STATUS_ANSWERED || candidate.GetStatus() == inferencev1.DecisionCandidateStatus_DECISION_CANDIDATE_STATUS_FAILED {
			return nil // Retain the full reservation until the provider's charge is known.
		}
	}
	return ledger.Release(ctx, rootOperationID)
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
