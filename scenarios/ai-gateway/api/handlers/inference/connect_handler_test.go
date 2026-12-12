package inference_test

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai-gateway/internal/caller"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"

	handler "ai-gateway/handlers/inference"
	"ai-gateway/internal/inference"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/server"

	httpx "github.com/vrooli/api-core/servertest"

	"github.com/vrooli/api-core/schedule"
)

func TestRunIsReachableThroughGeneratedConnectClient(t *testing.T) {
	var logs bytes.Buffer
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.New(&logs, "", 0)},
		handler.Module(handler.Deps{Service: inference.NewService(nil)}),
	)
	live := httpx.NewLiveServer(t, srv)
	client := inferenceconnect.NewInferenceServiceClient(live.Client, live.URL)
	const prompt = "SYNTHETIC_GATEWAY_PROMPT_SENTINEL"
	response, err := client.Run(t.Context(), connect.NewRequest(&inferencev1.RunRequest{
		Source:            prompt,
		SchemaJson:        `{"type":"object"}`,
		Instruction:       "Return the empty object.",
		Role:              "extract.structured",
		PrivacyProvenance: "connect_test.explicit_public_source",
	}))
	require.NoError(t, err)
	require.True(t, response.Msg.GetValidated())
	require.Equal(t, `{}`, response.Msg.GetValueJson())
	require.NotNil(t, response.Msg.GetUsage())
	require.NotContains(t, logs.String(), prompt, "production server logging must omit request bodies")
	require.NotContains(t, response.Msg.GetValueJson(), prompt, "the static gateway fixture must not echo source text")
}

func TestResidencyRPCIsMountedAndRefusesWithoutAnAuthenticatedScenarioOwner(t *testing.T) {
	srv := server.New(server.Deps{Clock: schedule.System(), Logger: log.Default()},
		handler.Module(handler.Deps{Service: inference.NewService(nil)}))
	live := httpx.NewLiveServer(t, srv)
	client := inferenceconnect.NewResidencyServiceClient(live.Client, live.URL)
	response, err := client.AcquireLease(t.Context(), connect.NewRequest(&inferencev1.AcquireLeaseRequest{
		ResourceRole: "decide.local.accurate", MaxDwellMs: 60_000, QueueTimeoutMs: 2_000,
	}))
	require.NoError(t, err)
	require.Equal(t, inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED, response.Msg.GetStatus())
	require.Equal(t, "authenticated_scenario_owner_unavailable", response.Msg.GetReason())
}

func TestRunCPUOnlyCrossesConnectAndRejectsUnattestedOutput(t *testing.T) {
	repo := &digestCaptureRepository{}
	srv := server.New(server.Deps{Clock: schedule.System(), Logger: log.Default()},
		handler.Module(handler.Deps{Service: inference.NewService(repo)}))
	live := httpx.NewLiveServer(t, srv)
	client := inferenceconnect.NewInferenceServiceClient(live.Client, live.URL)
	request := &inferencev1.RunRequest{
		Role: "chat.quality", Source: "synthetic book trial", SchemaJson: `{"type":"object"}`,
		PrivacyProvenance: "connect_test.explicit_local_source", CpuOnly: true,
	}

	response, err := client.Run(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, response.Msg.GetError().GetCode())
	require.Empty(t, repo.requests)

	request.Profile = sharedv1.Profile_PROFILE_LOCAL_ONLY
	response, err = client.Run(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Len(t, repo.requests, 1)
	require.True(t, repo.requests[0].CPUOnly)
	require.False(t, response.Msg.GetValidated())
	require.Empty(t, response.Msg.GetValueJson())
	require.Nil(t, response.Msg.GetCpuWorker())
	require.Equal(t, "cpu_only", response.Msg.GetError().GetConstruct())
}

func TestBrowserDecisionConnectRouteFailsClosedWithoutVerifiedOwnerBinding(t *testing.T) {
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.Default()},
		handler.Module(handler.Deps{Service: inference.NewService(nil)}),
	)
	live := httpx.NewLiveServer(t, srv)
	client := inferenceconnect.NewInferenceServiceClient(live.Client, live.URL)
	response, err := client.Decide(t.Context(), connect.NewRequest(&inferencev1.DecideRequest{
		Role: "browser.decide", State: "choose the next action",
		Questions: []*inferencev1.DecisionQuestion{{
			Id: "action", Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE,
			Options: []*inferencev1.DecisionOption{{Label: "observe"}, {Label: "click"}},
		}},
		PrivacyProvenance: "connect_test.synthetic_browser_fixture",
	}))
	require.NoError(t, err, "the role denial is a typed inference response")
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, response.Msg.GetError().GetCode())
	require.Equal(t, "browser_session", response.Msg.GetError().GetConstruct())
	require.Contains(t, response.Msg.GetError().GetMessage(), "no inference was dispatched")
}

type digestCaptureRepository struct{ requests []inference.ProviderRequest }

func (r *digestCaptureRepository) Run(_ context.Context, request inference.ProviderRequest) (inference.ProviderResult, error) {
	r.requests = append(r.requests, request)
	return inference.ProviderResult{ValueJSON: `{}`}, nil
}

type localOnlyRunPolicyResolver struct{ sources []string }

func (r *localOnlyRunPolicyResolver) Resolve(_ context.Context, _, _, _, source string, _ bool) (handler.ResolvedRunInferencePolicy, error) {
	r.sources = append(r.sources, source)
	return handler.ResolvedRunInferencePolicy{RunID: "run-1", Role: "classify.fast", Owner: "human-1", Authority: "local-only"}, nil
}

type remoteRunPolicyResolver struct {
	requestedSource string
	remoteRequested bool
}

func (r *remoteRunPolicyResolver) Resolve(_ context.Context, _, _, _, source string, remoteRequested bool) (handler.ResolvedRunInferencePolicy, error) {
	r.requestedSource, r.remoteRequested = source, remoteRequested
	return handler.ResolvedRunInferencePolicy{
		RunID: "run-remote", Role: "classify.fast", Owner: "human-1", Authority: "human-reviewed-operation-grant", GrantID: "grant-1", Approver: "human-1",
		Policy: handler.RunInferencePolicy{
			Source: "own-key", ProviderAccountRef: "provider-account:openrouter-main",
			Roles: []string{"classify.fast"}, PrivacyClasses: []string{"public"},
			ConsentRef: "privacy-consent:grant-1", MaxSpendMicros: 100_000,
		},
	}, nil
}

type staticProviderAccountResolver struct{}

type captureRunBudgetLedger struct{ operations []string }

func (l *captureRunBudgetLedger) Reserve(_ context.Context, _, operation, _ string, _, _ int64) (bool, error) {
	l.operations = append(l.operations, operation)
	return true, nil
}
func (*captureRunBudgetLedger) Settle(context.Context, string, int64) error { return nil }
func (*captureRunBudgetLedger) Release(context.Context, string) error       { return nil }

func (staticProviderAccountResolver) Resolve(_ context.Context, owner, connectionID string) (handler.ProviderAccount, error) {
	return handler.ProviderAccount{
		OwnerSubject: owner, ConnectionID: connectionID, ConnectorID: "openrouter",
		CredentialAuthorityRef: "vrooli/integration-hub/owners/0123456789abcdef0123456789abcdef/connections/0123456789abcdef0123456789abcdef",
	}, nil
}

func TestRemoteOnlyRunResolvesFrozenSourceAndBindsPolicyBeforeDispatch(t *testing.T) {
	repository := &sourceCaptureRepository{}
	resolver := &remoteRunPolicyResolver{}
	connectHandler := handler.NewConnectHandler(inference.NewService(repository))
	connectHandler.SetRunInferencePolicyResolver(resolver)
	connectHandler.SetProviderAccountResolver(staticProviderAccountResolver{})
	ledger := &captureRunBudgetLedger{}
	connectHandler.SetRunBudgetLedger(ledger)
	request := connect.NewRequest(&inferencev1.RunRequest{
		Source: "synthetic source", SchemaJson: `{"type":"object"}`, Role: "classify.fast",
		RootOperationId: "12345678-1234-4234-9234-123456789abc",
		Profile:         sharedv1.Profile_PROFILE_REMOTE_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC,
		PrivacyProvenance: "connect_test.explicit_public_source",
		SpendLimit: &inferencev1.SpendLimit{
			MaxCostMicros: 50_000, OperationId: "12345678-1234-4234-9234-123456789abc",
			InputFingerprint: strings.Repeat("a", 64), FundingRoute: "byok",
		},
	})
	request.Header().Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
	request.Header().Set(cliutil.HeaderAgentOperationToken, "signed-operation-token")
	request.Header().Set("X-Vrooli-Program-Runtime-Session-ID", "session-1")
	request.Header().Set("X-Vrooli-Program-Runtime-Program-ID", "program-1")
	request.Header().Set(handler.PrivacyConsentReferenceHeader, "privacy-consent:grant-1")
	response, err := connectHandler.Run(t.Context(), request)
	require.NoError(t, err)
	require.NotNil(t, response)
	require.True(t, resolver.remoteRequested)
	require.Empty(t, resolver.requestedSource, "remote-only profile lets Agent Manager choose the frozen source")
	require.Len(t, repository.sources, 1)
	require.Equal(t, "own-key", repository.sources[0])
	require.Len(t, repository.spendFingerprints, 1)
	require.Len(t, repository.spendFingerprints[0], 64)
	require.NotEqual(t, strings.Repeat("a", 64), repository.spendFingerprints[0], "Gateway must replace the caller's fingerprint")

	request.Msg.Source = "different synthetic source"
	request.Msg.RootOperationId = "12345678-1234-4234-9234-123456789abd"
	_, err = connectHandler.Run(t.Context(), request)
	require.NoError(t, err)
	require.Len(t, repository.spendFingerprints, 2)
	require.Len(t, ledger.operations, 2)
	require.NotEqual(t, repository.spendFingerprints[0], repository.spendFingerprints[1], "different inference inputs must have different spend fingerprints")
}

func TestAgentManagerRunWithoutRemotePolicyStaysLocalOnly(t *testing.T) {
	repository := &digestCaptureRepository{}
	resolver := &localOnlyRunPolicyResolver{}
	connectHandler := handler.NewConnectHandler(inference.NewService(repository))
	connectHandler.SetRunInferencePolicyResolver(resolver)
	request := connect.NewRequest(&inferencev1.RunRequest{
		Source: "synthetic source", SchemaJson: `{"type":"object"}`, Role: "classify.fast",
		Profile: sharedv1.Profile_PROFILE_LOCAL_FIRST, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC,
		PrivacyProvenance: "connect_test.explicit_public_source",
	})
	request.Header().Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
	request.Header().Set("X-Vrooli-Program-Runtime-Session-ID", "session-1")
	request.Header().Set("X-Vrooli-Program-Runtime-Program-ID", "program-1")
	response, err := connectHandler.Run(t.Context(), request)
	require.NoError(t, err)
	require.Nil(t, response.Msg.GetError())
	require.Equal(t, []string{"local"}, resolver.sources, "Agent Manager must confirm the active local run")
	require.Len(t, repository.requests, 1)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, repository.requests[0].Profile)

	request = connect.NewRequest(&inferencev1.RunRequest{
		Source: "synthetic source", SchemaJson: `{"type":"object"}`, Role: "classify.fast",
		Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC,
		PrivacyProvenance: "connect_test.explicit_public_source",
	})
	request.Header().Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
	request.Header().Set("X-Vrooli-Program-Runtime-Session-ID", "session-1")
	request.Header().Set("X-Vrooli-Program-Runtime-Program-ID", "program-1")
	_, err = connectHandler.Run(t.Context(), request)
	require.Error(t, err, "local-only run identity must reject remote-only profile")
	require.Len(t, repository.requests, 1, "remote request must be rejected before repository dispatch")
}

func TestRunBindsCanonicalRequestDigestAndTreatsRootAsIdempotencyOnly(t *testing.T) {
	repository := &digestCaptureRepository{}
	connectHandler := handler.NewConnectHandler(inference.NewService(repository))
	message := &inferencev1.RunRequest{
		RootOperationId: "aabbccddeeff00112233445566778899",
		Source:          "source", SchemaJson: `{"type":"object"}`, Role: "classify.fast",
		PrivacyProvenance:       "caller.owned.public_sample",
		AllowSemanticEscalation: true,
	}
	_, err := connectHandler.Run(t.Context(), connect.NewRequest(message))
	require.NoError(t, err)
	first := repository.requests[0]
	require.Equal(t, message.GetRootOperationId(), first.RootOperationID)
	require.Equal(t, "caller.owned.public_sample", first.PrivacyProvenance)
	require.True(t, first.AllowSemanticEscalation)
	require.NotEmpty(t, first.RequestDigest)

	message.RootOperationId = "99887766554433221100ffeeddccbbaa"
	_, err = connectHandler.Run(t.Context(), connect.NewRequest(message))
	require.NoError(t, err)
	require.Equal(t, first.RequestDigest, repository.requests[1].RequestDigest, "root is an idempotency name, not canonical request content")

	message.Source = "changed source"
	_, err = connectHandler.Run(t.Context(), connect.NewRequest(message))
	require.NoError(t, err)
	require.NotEqual(t, first.RequestDigest, repository.requests[2].RequestDigest)

	message.Source = "source"
	message.PrivacyProvenance = "different.caller_basis"
	_, err = connectHandler.Run(t.Context(), connect.NewRequest(message))
	require.NoError(t, err)
	require.NotEqual(t, first.RequestDigest, repository.requests[3].RequestDigest, "privacy provenance is part of the request contract")

	message.PrivacyProvenance = "caller.owned.public_sample"
	message.AllowSemanticEscalation = false
	_, err = connectHandler.Run(t.Context(), connect.NewRequest(message))
	require.NoError(t, err)
	require.NotEqual(t, first.RequestDigest, repository.requests[4].RequestDigest, "caller consent is part of the request contract")
}

type sourceCaptureRepository struct {
	sources            []string
	privacyProvenances []string
	pins               []string
	spendFingerprints  []string
}

func (r *sourceCaptureRepository) Run(ctx context.Context, request inference.ProviderRequest) (inference.ProviderResult, error) {
	r.sources = append(r.sources, providers.Source(ctx))
	r.privacyProvenances = append(r.privacyProvenances, request.PrivacyProvenance)
	if request.SpendLimit != nil {
		r.spendFingerprints = append(r.spendFingerprints, request.SpendLimit.GetInputFingerprint())
	}
	return inference.ProviderResult{ValueJSON: `{}`}, nil
}

func (r *sourceCaptureRepository) DecideBatch(ctx context.Context, items []inference.DecisionItem, _ inference.TypedRunner) []*inferencev1.DecideResponse {
	responses := make([]*inferencev1.DecideResponse, len(items))
	for index, item := range items {
		r.sources = append(r.sources, providers.Source(ctx))
		r.privacyProvenances = append(r.privacyProvenances, item.Request.PrivacyProvenance)
		r.pins = append(r.pins, item.Request.PinResourceRole)
		responses[index] = &inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}
	}
	return responses
}

type embeddingCaptureRepository struct{ requests []inference.EmbeddingRequest }

type testRouteEvidenceRecorder chan *routingv1.RouteEvidence

func (r testRouteEvidenceRecorder) Create(_ context.Context, event *routingv1.RouteEvidence) error {
	r <- event
	return nil
}

func (r *embeddingCaptureRepository) Run(context.Context, inference.ProviderRequest) (inference.ProviderResult, error) {
	return inference.ProviderResult{}, nil
}

func (r *embeddingCaptureRepository) Embed(_ context.Context, request inference.EmbeddingRequest) (inference.EmbeddingResult, error) {
	r.requests = append(r.requests, request)
	return inference.EmbeddingResult{Vectors: [][]float64{{1, 0}}, Provider: "ollama", Model: "nomic", Dimension: 2}, nil
}

func TestEmbedPreservesSourcedPrivacyAndLocalOnlyContract(t *testing.T) {
	repository := &embeddingCaptureRepository{}
	connectHandler := handler.NewConnectHandler(inference.NewService(repository))
	_, err := connectHandler.Embed(t.Context(), connect.NewRequest(&inferencev1.EmbedRequest{
		Role: "embedding.default", Texts: []string{"private draft"},
		Profile:           sharedv1.Profile_PROFILE_LOCAL_ONLY,
		PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL,
		PrivacyProvenance: "prose_studio.private_editorial_content",
	}))
	require.NoError(t, err)
	require.Len(t, repository.requests, 1)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, repository.requests[0].Profile)
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, repository.requests[0].PrivacyClass)
	require.Equal(t, "prose_studio.private_editorial_content", repository.requests[0].PrivacyProvenance)
}

func TestEmbedConnectHandlerCarriesRequestIDIntoRouteEvidence(t *testing.T) {
	recorder := testRouteEvidenceRecorder(make(chan *routingv1.RouteEvidence, 1))
	service := inference.NewService(&embeddingCaptureRepository{}, inference.WithRouteRecorder(recorder, caller.NewScenarios([]string{"source-ledger"})))
	connectHandler := handler.NewConnectHandler(service)
	request := connect.NewRequest(&inferencev1.EmbedRequest{
		Role: "embedding.default", Texts: []string{"synthetic"},
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
		PrivacyProvenance: "source_ledger.internal_journal",
	})
	request.Header().Set("X-Vrooli-Request-ID", "req-0123456789abcdef")
	response, err := connectHandler.Embed(t.Context(), request)
	require.NoError(t, err)
	require.Nil(t, response.Msg.GetError())
	select {
	case event := <-recorder:
		require.Equal(t, "req-0123456789abcdef", event.GetRequestId())
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the correlated route evidence")
	}
}

type embeddingRunPolicyResolver struct {
	calls int
	deny  bool
}

func (r *embeddingRunPolicyResolver) Resolve(_ context.Context, _, _, role, source string, remote bool) (handler.ResolvedRunInferencePolicy, error) {
	r.calls++
	if r.deny || source != "local" || remote {
		return handler.ResolvedRunInferencePolicy{}, nil
	}
	return handler.ResolvedRunInferencePolicy{RunID: "run-1", Role: role, Owner: "owner", Authority: "local-only"}, nil
}

func TestEmbedAdmitsActiveLocalAgentRun(t *testing.T) {
	repository := &embeddingCaptureRepository{}
	resolver := &embeddingRunPolicyResolver{}
	h := handler.NewConnectHandler(inference.NewService(repository))
	h.SetRunInferencePolicyResolver(resolver)
	newRequest := func() *connect.Request[inferencev1.EmbedRequest] {
		req := connect.NewRequest(&inferencev1.EmbedRequest{Role: "embedding.default", Texts: []string{"synthetic"}, Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacyProvenance: "test.synthetic"})
		req.Header().Set(cliutil.HeaderAgentIdentityToken, "run-token")
		return req
	}
	response, err := h.Embed(t.Context(), newRequest())
	require.NoError(t, err)
	require.Nil(t, response.Msg.GetError())
	require.Equal(t, 1, resolver.calls)
	require.Len(t, repository.requests, 1)
	for _, alter := range []func(*connect.Request[inferencev1.EmbedRequest]){
		func(r *connect.Request[inferencev1.EmbedRequest]) {
			r.Msg.Profile = sharedv1.Profile_PROFILE_REMOTE_ONLY
		},
		func(r *connect.Request[inferencev1.EmbedRequest]) { r.Header().Set("X-Vrooli-AI-Source", "openrouter") },
		func(r *connect.Request[inferencev1.EmbedRequest]) {
			r.Header().Add(cliutil.HeaderAgentIdentityToken, "other")
		},
	} {
		req := newRequest()
		alter(req)
		_, err := h.Embed(t.Context(), req)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	resolver.deny = true
	_, err = h.Embed(t.Context(), newRequest())
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Len(t, repository.requests, 1, "denied requests must never reach the provider")
}

func TestEmbedConnectHandlerRejectsMismatchedContractBeforeRepository(t *testing.T) {
	repository := &embeddingCaptureRepository{}
	connectHandler := handler.NewConnectHandler(inference.NewService(repository))
	response, err := connectHandler.Embed(t.Context(), connect.NewRequest(&inferencev1.EmbedRequest{
		Role: "embedding.default", Texts: []string{"private draft"},
		Profile:           sharedv1.Profile_PROFILE_LOCAL_ONLY,
		PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL,
		PrivacyProvenance: "malformed private source !",
	}))
	require.NoError(t, err)
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, response.Msg.GetError().GetCode())
	require.Empty(t, repository.requests, "invalid provenance must be refused before embedding dispatch")
}

func TestEmbedGeneratedConnectRouteRejectsInvalidProvenanceBeforeRepository(t *testing.T) {
	repository := &embeddingCaptureRepository{}
	path, route := inferenceconnect.NewInferenceServiceHandler(handler.NewConnectHandler(inference.NewService(repository)))
	mux := http.NewServeMux()
	mux.Handle(path, route)
	server := httptest.NewServer(mux)
	defer server.Close()

	client := inferenceconnect.NewInferenceServiceClient(server.Client(), server.URL)
	response, err := client.Embed(t.Context(), connect.NewRequest(&inferencev1.EmbedRequest{
		Role: "embedding.default", Texts: []string{"private draft"},
		Profile:           sharedv1.Profile_PROFILE_LOCAL_ONLY,
		PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL,
		PrivacyProvenance: "malformed private source !",
	}))
	require.NoError(t, err)
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, response.Msg.GetError().GetCode())
	require.Empty(t, repository.requests, "the generated HTTP route must refuse invalid provenance before embedding dispatch")
}

func TestEveryTypedRoutePreservesCallerSourceAndSharedProfile(t *testing.T) {
	repository := &sourceCaptureRepository{}
	connectHandler := handler.NewConnectHandler(inference.NewService(repository))
	run := connect.NewRequest(&inferencev1.RunRequest{
		Source: "source", SchemaJson: `{"type":"object"}`, Role: "extract.structured",
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
		PrivacyProvenance: "run-source-basis",
	})
	run.Header().Set("X-Vrooli-AI-Source", "own-key")
	_, err := connectHandler.Run(t.Context(), run)
	require.NoError(t, err)
	require.Equal(t, []string{"own-key"}, repository.sources)
	require.Equal(t, []string{"run-source-basis"}, repository.privacyProvenances)

	runBatch := connect.NewRequest(&inferencev1.RunBatchRequest{
		Items: []*inferencev1.RunBatchItem{{Source: "source"}}, SchemaJson: `{"type":"object"}`, Role: "extract.structured",
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
		PrivacyProvenance: "batch-source-basis",
	})
	runBatch.Header().Set("X-Vrooli-AI-Source", "own-key")
	_, err = connectHandler.RunBatch(t.Context(), runBatch)
	require.NoError(t, err)
	require.Equal(t, []string{"own-key", "own-key"}, repository.sources)
	require.Equal(t, []string{"run-source-basis", "batch-source-basis"}, repository.privacyProvenances)

	question := &inferencev1.DecisionQuestion{
		Id: "kind", Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE,
		Instructions: "Choose one", Options: []*inferencev1.DecisionOption{{Label: "yes", Description: "yes"}, {Label: "no", Description: "no"}},
	}
	decide := connect.NewRequest(&inferencev1.DecideRequest{
		Role: "decide.fast", State: "state", Questions: []*inferencev1.DecisionQuestion{question},
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
		PrivacyProvenance: "decision-source-basis", PinResourceRole: "decide.local.kev",
	})
	decide.Header().Set("X-Vrooli-AI-Source", "own-key")
	_, err = connectHandler.Decide(t.Context(), decide)
	require.NoError(t, err)
	require.Equal(t, []string{"own-key", "own-key", "own-key"}, repository.sources)
	require.Equal(t, []string{"run-source-basis", "batch-source-basis", "decision-source-basis"}, repository.privacyProvenances)

	decideBatch := connect.NewRequest(&inferencev1.DecideBatchRequest{
		Role: "decide.fast", Questions: []*inferencev1.DecisionQuestion{question},
		Items: []*inferencev1.DecideBatchItem{{State: "state"}}, Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY,
		PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL, PrivacyProvenance: "decision-batch-source-basis",
		PinResourceRole: "decide.local.pplx",
	})
	decideBatch.Header().Set("X-Vrooli-AI-Source", "own-key")
	_, err = connectHandler.DecideBatch(t.Context(), decideBatch)
	require.NoError(t, err)
	require.Equal(t, []string{"own-key", "own-key", "own-key", "own-key"}, repository.sources)
	require.Equal(t, []string{"run-source-basis", "batch-source-basis", "decision-source-basis", "decision-batch-source-basis"}, repository.privacyProvenances)
	require.Equal(t, []string{"decide.local.kev", "decide.local.pplx"}, repository.pins, "the pin reaches every decision walk, single and batched")
}
