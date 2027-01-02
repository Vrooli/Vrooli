package flows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type fakeGateway struct {
	response *inferencev1.RunResponse
	queue    []*inferencev1.RunResponse
	err      error
	request  *inferencev1.RunRequest
	requests []*inferencev1.RunRequest
	deadline time.Time
	calls    int
}

type residencyConnectFixture struct {
	acquired, renewed, released bool
}

type inferenceRoutingConnectFixture struct {
	request                        *inferencev1.RunRequest
	source, authorization, consent string
}

func (f *inferenceRoutingConnectFixture) Run(_ context.Context, req *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	f.request = req.Msg
	f.source = req.Header().Get("X-Vrooli-AI-Source")
	f.authorization = req.Header().Get("Authorization")
	f.consent = req.Header().Get("X-Vrooli-AI-Consent-Grant")
	return connect.NewResponse(&inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}), nil
}
func (*inferenceRoutingConnectFixture) RunBatch(context.Context, *connect.Request[inferencev1.RunBatchRequest]) (*connect.Response[inferencev1.RunBatchResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}
func (*inferenceRoutingConnectFixture) Embed(context.Context, *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}
func (*inferenceRoutingConnectFixture) Decide(context.Context, *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}
func (*inferenceRoutingConnectFixture) DecideBatch(context.Context, *connect.Request[inferencev1.DecideBatchRequest]) (*connect.Response[inferencev1.DecideBatchResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}

func TestGatewayForwardsExplicitRemoteSourceAndKeepsLocalDefault(t *testing.T) {
	fixture := &inferenceRoutingConnectFixture{}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	gateway := NewGateway(server.Client(), func(context.Context, string) (string, error) { return server.URL, nil })

	remoteCtx, err := WithInferenceRouting(context.Background(), InferenceRouting{
		Source: InferenceSourceOwnKey, Authorization: "Bearer caller-token", ConsentGrant: "opaque-consent",
	})
	require.NoError(t, err)
	_, err = gateway.Run(remoteCtx, connect.NewRequest(&inferencev1.RunRequest{Role: AgentPlanRole}))
	require.NoError(t, err)
	require.Equal(t, InferenceSourceOwnKey, fixture.source)
	require.Equal(t, "Bearer caller-token", fixture.authorization)
	require.Equal(t, "opaque-consent", fixture.consent)
	require.Equal(t, sharedv1.Profile_PROFILE_REMOTE_ONLY, fixture.request.GetProfile())

	localCtx, err := WithInferenceRouting(context.Background(), InferenceRouting{Source: InferenceSourceLocal})
	require.NoError(t, err)
	_, err = gateway.Run(localCtx, connect.NewRequest(&inferencev1.RunRequest{Role: AgentPlanRole}))
	require.NoError(t, err)
	require.Equal(t, InferenceSourceLocal, fixture.source)
	require.Empty(t, fixture.authorization)
	require.Empty(t, fixture.consent)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fixture.request.GetProfile())
}

func TestAgentPolicyRunBoundsAreConfigurableWithinServiceCeiling(t *testing.T) {
	policy, err := AgentPolicyWithRunBounds(3, 12000)
	require.NoError(t, err)
	require.Equal(t, 3, policy.MaxIterations)
	require.Equal(t, 12000, policy.MaxDurationMS)

	defaults, err := AgentPolicyWithRunBounds(0, 0)
	require.NoError(t, err)
	require.Equal(t, DefaultAgentPolicy(), defaults)

	_, err = AgentPolicyWithRunBounds(9, 0)
	require.Error(t, err)
	_, err = AgentPolicyWithRunBounds(0, 90001)
	require.Error(t, err)
	_, err = AgentPolicyWithRunBounds(-1, 1000)
	require.Error(t, err)
}

func TestNormalizeObservationPreferenceIsExplicitAndDefaultsToSemanticFirst(t *testing.T) {
	got, err := NormalizeObservationPreference("")
	require.NoError(t, err)
	require.Equal(t, ObservationSemanticFirst, got)

	// The listed policy options and the normalizer read one source, so a new
	// option is validated and discoverable together.
	options := ObservationPreferences()
	require.Len(t, options, 4)
	require.Equal(t, ObservationSemanticFirst, options[0].Value)
	for _, option := range options {
		require.NotEmpty(t, option.Description)
		got, err := NormalizeObservationPreference(option.Value)
		require.NoError(t, err)
		require.Equal(t, option.Value, got)
	}
	_, err = NormalizeObservationPreference("unrestricted")
	require.Error(t, err)
}

func (f *residencyConnectFixture) AcquireLease(_ context.Context, req *connect.Request[inferencev1.AcquireLeaseRequest]) (*connect.Response[inferencev1.AcquireLeaseResponse], error) {
	f.acquired = req.Msg.GetResourceRole() == "decide.local.accurate" && req.Msg.GetMaxDwellMs() == 120000 && req.Msg.GetQueueTimeoutMs() == 20000
	return connect.NewResponse(&inferencev1.AcquireLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, LeaseId: "opaque-test", ResourceRole: "decide.local.accurate", Model: "model", Digest: "sha256:test", ExpiresAtUnixMs: time.Now().Add(time.Minute).UnixMilli(), DeclaredVramBytes: 1024}), nil
}
func (f *residencyConnectFixture) RenewLease(_ context.Context, req *connect.Request[inferencev1.RenewLeaseRequest]) (*connect.Response[inferencev1.RenewLeaseResponse], error) {
	f.renewed = req.Msg.GetLeaseId() == "opaque-test" && req.Msg.GetMaxDwellMs() == 120000
	return connect.NewResponse(&inferencev1.RenewLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, LeaseId: "opaque-test", ResourceRole: "decide.local.accurate", ExpiresAtUnixMs: time.Now().Add(time.Minute).UnixMilli()}), nil
}
func (f *residencyConnectFixture) ReleaseLease(_ context.Context, req *connect.Request[inferencev1.ReleaseLeaseRequest]) (*connect.Response[inferencev1.ReleaseLeaseResponse], error) {
	f.released = req.Msg.GetLeaseId() == "opaque-test"
	return connect.NewResponse(&inferencev1.ReleaseLeaseResponse{Released: f.released}), nil
}

func TestGatewayResidencyClientUsesGeneratedConnectRoutes(t *testing.T) {
	fixture := &residencyConnectFixture{}
	path, handler := inferenceconnect.NewResidencyServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	gateway := NewGateway(server.Client(), func(context.Context, string) (string, error) { return server.URL, nil })
	acquired, err := gateway.AcquireLease(context.Background(), connect.NewRequest(&inferencev1.AcquireLeaseRequest{ResourceRole: "decide.local.accurate", MaxDwellMs: 120000, QueueTimeoutMs: 20000}))
	require.NoError(t, err)
	require.Equal(t, "opaque-test", acquired.Msg.GetLeaseId())
	renewed, err := gateway.RenewLease(context.Background(), connect.NewRequest(&inferencev1.RenewLeaseRequest{LeaseId: "opaque-test", MaxDwellMs: 120000}))
	require.NoError(t, err)
	require.Equal(t, inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, renewed.Msg.GetStatus())
	released, err := gateway.ReleaseLease(context.Background(), connect.NewRequest(&inferencev1.ReleaseLeaseRequest{LeaseId: "opaque-test"}))
	require.NoError(t, err)
	require.True(t, released.Msg.GetReleased())
	require.True(t, fixture.acquired && fixture.renewed && fixture.released, "gateway did not forward the generated lease request fields")
}

func (f *fakeGateway) Run(ctx context.Context, req *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	f.calls++
	f.request = req.Msg
	f.requests = append(f.requests, req.Msg)
	f.deadline, _ = ctx.Deadline()
	if f.err != nil {
		return nil, f.err
	}
	if len(f.queue) > 0 {
		response := f.queue[0]
		f.queue = f.queue[1:]
		return connect.NewResponse(response), nil
	}
	return connect.NewResponse(f.response), nil
}

func testFrame() Frame {
	var encoded bytes.Buffer
	_ = png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 960, 540)))
	return Frame{Bytes: encoded.Bytes(), MediaType: "image/png", Width: 960, Height: 540, OriginalWidth: 1920, OriginalHeight: 1080}
}

func TestResolverDownscalesSubmittedFrameAndKeepsOriginalDeviceCoordinates(t *testing.T) {
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2000, 1000))))
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"found":true,"bounds":[0.1,0.2,0.4,0.6],"confidence":0.95}`}}
	result, err := NewResolver(fake).Resolve(context.Background(), Request{
		Target: "Settings",
		Frame:  Frame{Bytes: encoded.Bytes(), MediaType: "image/png", Width: 2000, Height: 1000, OriginalWidth: 2000, OriginalHeight: 1000},
	})
	require.NoError(t, err)
	require.Equal(t, 1024, result.SubmittedWidth)
	require.Equal(t, 512, result.SubmittedHeight)
	require.Equal(t, 2000, result.OriginalWidth)
	require.Equal(t, 1000, result.OriginalHeight)
	require.Equal(t, []int{200, 200, 800, 600}, result.DeviceBounds)
	require.EqualValues(t, 1024, fake.request.GetAttachments()[0].GetWidth())
	require.EqualValues(t, 512, fake.request.GetAttachments()[0].GetHeight())
}

func TestResolverNormalizesVisionResultAndConvertsToOriginalDeviceCoordinates(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{
		ValueJson: `{"found":true,"bounds":[0.1,0.2,0.5,0.6],"confidence":0.82}`,
		Provider:  "local",
		Model:     "policy-selected",
		Usage: &inferencev1.Usage{
			InputTokens: 1300, OutputTokens: 42, CostMicros: 17,
			InputTokensProvenance:  inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED,
			OutputTokensProvenance: inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED,
			CostProvenance:         inferencev1.UsageProvenance_USAGE_PROVENANCE_GATEWAY_ESTIMATE,
		},
	}}
	result, err := NewResolver(fake).Resolve(context.Background(), Request{Target: "settings", Frame: testFrame(), ConfidenceThreshold: 0.7})
	require.NoError(t, err)
	require.Equal(t, "resolved", result.Status)
	require.Equal(t, VisionRung, result.Rung)
	require.Equal(t, []float64{0.1, 0.2, 0.5, 0.6}, result.Bounds)
	require.Equal(t, []int{192, 216, 960, 648}, result.DeviceBounds)
	require.Equal(t, uint32(960), fake.request.GetAttachments()[0].GetWidth())
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fake.request.GetProfile())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, fake.request.GetPrivacyClass())
	require.Equal(t, visionPrivacyProvenance, fake.request.GetPrivacyProvenance())
	require.Empty(t, fake.request.GetSource())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL.String(), result.Evidence[2].PrivacyClass)
	require.Equal(t, visionPrivacyProvenance, result.Evidence[2].PrivacySource)
	require.Equal(t, []string{"skip", "skip", "attempt_vision", "resolved"}, evidenceNames(result.Evidence))
	require.NotNil(t, result.Inference)
	require.Equal(t, LocateVisualRole, result.Inference.Role)
	require.Equal(t, "local", result.Inference.Provider)
	require.Equal(t, "policy-selected", result.Inference.Model)
	require.Equal(t, "selected", result.Inference.Outcome)
	require.True(t, result.Inference.GatewayCallAttempted)
	require.NotNil(t, result.Inference.InputTokens)
	require.Equal(t, int64(1300), *result.Inference.InputTokens)
	require.NotNil(t, result.Inference.OutputTokens)
	require.Equal(t, int64(42), *result.Inference.OutputTokens)
	require.NotNil(t, result.Inference.CostMicros)
	require.Equal(t, int64(17), *result.Inference.CostMicros)
	require.Equal(t, visionPrivacyProvenance, result.Inference.PrivacyProvenance)
}

func TestResolverLeavesInferenceAttributionNilForSemanticAndAnchorPaths(t *testing.T) {
	semantic, err := NewResolver(&fakeGateway{}).Resolve(context.Background(), Request{Target: "x", Frame: testFrame(), Semantic: func(context.Context, string) (SemanticMatch, error) {
		return SemanticMatch{Bounds: []float64{.1, .2, .3, .4}, Confidence: 1}, nil
	}})
	require.NoError(t, err)
	require.Nil(t, semantic.Inference)

	anchors := NewAnchorStoreAt("")
	_, err = anchors.Create("x", "x", []float64{.1, .2, .3, .4}, .95)
	require.NoError(t, err)
	anchor, err := NewResolverWithAnchors(&fakeGateway{}, anchors).Resolve(context.Background(), Request{Target: "x", Frame: testFrame()})
	require.NoError(t, err)
	require.Nil(t, anchor.Inference)
}

func TestResolverFallsBackToVisualAnchorBelowCallerThreshold(t *testing.T) { // [REQ:DVC-P0-006]
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"found":true,"bounds":[0.1,0.1,0.9,0.9],"confidence":0.31}`}}
	result, err := NewResolver(fake).Resolve(context.Background(), Request{
		Target:              "submit",
		Frame:               testFrame(),
		ConfidenceThreshold: 0.8,
		FallbackBounds:      []float64{0.2, 0.25, 0.4, 0.5},
		FallbackConfidence:  0.99,
	})
	require.NoError(t, err)
	require.True(t, result.FallbackUsed)
	require.Equal(t, VisualAnchorRung, result.Rung)
	require.Equal(t, []int{384, 270, 768, 540}, result.DeviceBounds)
	require.Equal(t, []string{"skip", "skip", "attempt_vision", "fallback", "resolved"}, evidenceNames(result.Evidence))
	require.Equal(t, "anchor_not_found", result.Evidence[1].Reason)
}

func TestResolverReportsTypedUnavailableWithoutProviderFallback(t *testing.T) { // [REQ:DVC-P0-007]
	fake := &fakeGateway{err: &UnavailableError{Reason: "gateway_route_unavailable"}}
	result, err := NewResolver(fake).Resolve(context.Background(), Request{Target: "submit", Frame: testFrame()})
	var unavailable *UnavailableError
	require.ErrorAs(t, err, &unavailable)
	require.Equal(t, "gateway_route_unavailable", unavailable.Reason)
	require.Equal(t, "unavailable", result.Status)
	require.Equal(t, []string{"skip", "skip", "attempt_vision", "unresolved"}, evidenceNames(result.Evidence))
}

func TestResolverSemanticHitSkipsInference(t *testing.T) {
	fake := &fakeGateway{}
	result, err := NewResolver(fake).Resolve(context.Background(), Request{Target: "hello-mobile-input", Frame: testFrame(), Semantic: func(context.Context, string) (SemanticMatch, error) {
		return SemanticMatch{Bounds: []float64{.1, .2, .3, .4}, Confidence: 1}, nil
	}})
	require.NoError(t, err)
	require.Equal(t, "semantic", result.Rung)
	require.Nil(t, fake.request)
}

func TestResolverAnchorAnswersBeforeVision(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"found":true,"bounds":[.8,.8,.9,.9],"confidence":1}`}}
	anchors := NewAnchorStoreAt("")
	_, err := anchors.Create("submit", "hello-mobile-input", []float64{.1, .2, .3, .4}, .95)
	require.NoError(t, err)
	result, err := NewResolver(fake).Resolve(context.Background(), Request{Target: "hello-mobile-input", Frame: testFrame(), Anchors: anchors})
	require.NoError(t, err)
	require.Equal(t, VisualAnchorRung, result.Rung)
	require.Nil(t, fake.request)
	require.Equal(t, []string{"skip", "resolved"}, evidenceNames(result.Evidence))
}

func TestVisionPromotionReplaysThroughAnchorWithoutGateway(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"found":true,"bounds":[0.1,0.2,0.3,0.4],"confidence":0.95}`}}
	anchors := NewAnchorStoreAt("")
	first, err := NewResolver(fake).Resolve(context.Background(), Request{Target: "hello-mobile-input", Frame: testFrame(), Anchors: anchors})
	require.NoError(t, err)
	require.Equal(t, VisionRung, first.Rung)
	fake.request = nil
	second, err := NewResolver(fake).Resolve(context.Background(), Request{Target: "hello-mobile-input", Frame: testFrame(), Anchors: anchors})
	require.NoError(t, err)
	require.Equal(t, VisualAnchorRung, second.Rung)
	require.Nil(t, fake.request)
}

func TestResolverUsesItsSharedAnchorStoreWithoutRequestOverride(t *testing.T) {
	fake := &fakeGateway{}
	anchors := NewAnchorStoreAt("")
	_, err := anchors.Create("submit", "hello-mobile-input", []float64{0.1, 0.2, 0.3, 0.4}, 0.95)
	require.NoError(t, err)
	resolver := NewResolverWithAnchors(fake, anchors)

	result, err := resolver.Resolve(context.Background(), Request{Target: "hello-mobile-input", Frame: testFrame()})
	require.NoError(t, err)
	require.Equal(t, VisualAnchorRung, result.Rung)
	require.Nil(t, fake.request, "resolver should use its shared anchor store before calling the gateway")
}

func TestPrepareFrameDownscalesBeforeGatewayAndKeepsOriginalDimensions(t *testing.T) {
	input := image.NewRGBA(image.Rect(0, 0, 2048, 1024))
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, input))

	frame, err := PrepareFrame(encoded.Bytes(), "image/png", 1024)
	require.NoError(t, err)
	require.Equal(t, 2048, frame.OriginalWidth)
	require.Equal(t, 1024, frame.OriginalHeight)
	require.Equal(t, 1024, frame.Width)
	require.Equal(t, 512, frame.Height)
	require.NotEmpty(t, frame.Bytes)
}

func evidenceNames(events []EvidenceEvent) []string {
	names := make([]string, 0, len(events))
	for _, event := range events {
		names = append(names, event.Name)
	}
	return names
}

func TestEvidenceIsJSONSafe(t *testing.T) {
	value := Result{Status: "resolved", Rung: VisionRung, Evidence: []EvidenceEvent{{Name: "resolved", Rung: VisionRung, Confidence: ptr(0.9)}}}
	_, err := json.Marshal(value)
	require.NoError(t, err)
}

func TestValidateAgentPlanRejectsUntrustedOrMalformedShapes(t *testing.T) {
	declared := []string{"media-pause", "key", "property-set", "launch", "settings-open", "scroll-to"}
	tests := []struct {
		name string
		plan AgentPlan
		want string
	}{
		{name: "goal and step", plan: AgentPlan{GoalMet: true, StepKind: "key"}, want: "goal_met cannot include"},
		{name: "undeclared", plan: AgentPlan{StepKind: "host-shell"}, want: "undeclared"},
		{name: "media action required", plan: AgentPlan{StepKind: "media-pause"}, want: "requires an action"},
		{name: "key value required", plan: AgentPlan{StepKind: "key"}, want: "requires a value"},
		{name: "application identity required", plan: AgentPlan{StepKind: "launch"}, want: "requires an application identity"},
		{name: "oversized value", plan: AgentPlan{StepKind: "key", Value: strings.Repeat("x", maxAgentValueBytes)}, want: "exceeds"},
		{name: "invalid scroll direction", plan: AgentPlan{StepKind: "scroll-to", Value: "left"}, want: "direction must be up or down"},
		{name: "scroll action label rejected", plan: AgentPlan{StepKind: "scroll-to", Action: "Gmail"}, want: "cannot include an action label"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorContains(t, ValidateAgentPlan(tt.plan, declared), tt.want)
		})
	}
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "media-pause", Action: "pause"}, declared))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "launch", Action: "com.example.app"}, declared))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "settings-open", Action: "wifi"}, declared))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "settings-open", Action: "network"}, declared))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "settings-open", Action: "display"}, declared))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "settings-open", Action: "accessibility"}, declared))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "scroll-to", Value: "up"}, declared))
	require.ErrorContains(t, ValidateAgentPlan(AgentPlan{StepKind: "settings-open", Action: "accounts"}, declared), "supported settings route")
	require.NoError(t, ValidateAgentPlan(AgentPlan{GoalMet: true}, declared))
}

func TestGatewayPlannerUsesBoundedTypedContract(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":false,"step_kind":"media-pause","action":"pause"}`}}
	planner := NewGatewayPlanner(fake)
	plan, err := planner.Plan(context.Background(), AgentWorld{Goal: "pause playback", StepKinds: []string{"media-pause"}})
	require.NoError(t, err)
	require.Equal(t, "media-pause", plan.StepKind)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fake.request.GetProfile())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, fake.request.GetPrivacyClass())
	require.Equal(t, agentPlanPrivacyProvenance, fake.request.GetPrivacyProvenance())
	require.Equal(t, AgentPlanRole, fake.request.GetRole())
	require.EqualValues(t, defaultPlanTokenCap, fake.request.GetMaxOutputTokens())
	schemaJSON := fake.request.GetSchemaJson()
	require.Contains(t, schemaJSON, `"enum":["media-pause"]`)
	require.Contains(t, schemaJSON, `"description"`)
	require.NotContains(t, schemaJSON, "additionalProperties")
	require.NotContains(t, schemaJSON, "maxLength")
	properties := schemaJSON[strings.Index(schemaJSON, `"properties"`):]
	goalIndex := strings.Index(properties, `"goal_met"`)
	stepIndex := strings.Index(properties, `"step_kind"`)
	actionIndex := strings.Index(properties, `"action"`)
	valueIndex := strings.Index(properties, `"value"`)
	require.True(t, goalIndex >= 0 && goalIndex < stepIndex && stepIndex < actionIndex && actionIndex < valueIndex,
		"schema properties must preserve decision order goal_met, step_kind, action, value: %s", schemaJSON)
}

func TestGatewayPlannerDerivesSchemaAndExamplesFromDeclaredStepKinds(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":false,"step_kind":"wait"}`}}
	_, err := NewGatewayPlanner(fake).Plan(context.Background(), AgentWorld{
		Goal: "wait briefly", StepKinds: []string{"wait", "key"},
	})
	require.NoError(t, err)
	schemaJSON := fake.request.GetSchemaJson()
	require.Contains(t, schemaJSON, `"enum":["wait","key"]`)
	require.Contains(t, schemaJSON, "integer settle milliseconds for wait")
	instruction := fake.request.GetInstruction()
	require.Contains(t, instruction, `"step_kind":"wait","value":250`)
	require.Contains(t, instruction, `"step_kind":"key","value":"Enter"`)
	require.Contains(t, instruction, "For a timed wait put the requested integer milliseconds in value and omit action")
	require.NotContains(t, instruction, `"step_kind":"semantic-target"`)

	narrow := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":false,"step_kind":"key","value":"Tab"}`}}
	_, err = NewGatewayPlanner(narrow).Plan(context.Background(), AgentWorld{
		Goal: "press tab", StepKinds: []string{"key"},
	})
	require.NoError(t, err)
	require.Contains(t, narrow.request.GetSchemaJson(), `"enum":["key"]`)
	require.NotContains(t, narrow.request.GetSchemaJson(), `"wait"`)
	require.NotContains(t, narrow.request.GetInstruction(), `"step_kind":"wait"`)

	empty := agentPlanSchema([]string{" ", "key", "key"})
	require.Contains(t, empty, `"enum":["key"]`)
}

func TestGatewayPlannerProjectsCompactAvailableControls(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":false,"step_kind":"semantic-target","action":"Save changes"}`}}
	world := AgentWorld{
		Goal:      "Activate Save changes",
		StepKinds: []string{"wait", "semantic-target", "key", "text"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
			{Class: "heading", Text: "Profile editor", Enabled: true},
			{Class: "button", Text: "Save changes", Clickable: true, Enabled: true},
			{Class: "textbox", Text: "Search notes", Editable: true, Focused: true, Enabled: true},
			{Class: "button", Text: "Disabled action", Clickable: true, Enabled: false},
			{Class: "link", Description: "Account", Clickable: true, Enabled: true},
			{Class: "statictext", Text: "Status: saved", Enabled: true},
			{Class: "statictext", Text: "Status: saved", Enabled: true},
			{Class: "statictext", Text: "private value", TextRedacted: true, Enabled: true},
		}},
	}
	plan, err := NewGatewayPlanner(fake).Plan(context.Background(), world)
	require.NoError(t, err)
	require.Equal(t, "Save changes", plan.Action)
	var prompt struct {
		AvailableControls []AgentAvailableControl `json:"available_controls"`
		VisibleText       []string                `json:"visible_text"`
		Semantics         map[string]any          `json:"semantics"`
	}
	require.NoError(t, json.Unmarshal([]byte(fake.request.GetTurns()[0].GetText()), &prompt))
	require.Equal(t, []AgentAvailableControl{
		{Class: "button", Text: "Save changes", Clickable: true},
		{Class: "textbox", Text: "Search notes", Editable: true, Focused: true},
		{Class: "link", Text: "Account", Clickable: true},
	}, prompt.AvailableControls)
	require.Equal(t, []string{"Profile editor", "Status: saved"}, prompt.VisibleText, "readable non-actionable text is projected once without redacted content")
	require.NotContains(t, prompt.Semantics, "elements", "raw semantic elements must not be sent alongside compact controls")
	require.NotContains(t, prompt.Semantics, "observed_at", "prompt summary must be deterministic across observations")
	require.EqualValues(t, 8, prompt.Semantics["element_count"])
	require.EqualValues(t, 3, prompt.Semantics["actionable_count"])
	require.Contains(t, fake.request.GetInstruction(), "semantic-target")
	require.Contains(t, fake.request.GetInstruction(), "visible_text")
	require.Contains(t, fake.request.GetInstruction(), "instead of tap")
	require.Nil(t, agentVisibleText(nil))

	many := make([]strategy.SemanticElement, 0, 70)
	for index := 0; index < 70; index++ {
		many = append(many, strategy.SemanticElement{Class: "button", Text: strings.Repeat("x", index+1), Clickable: true, Enabled: true})
	}
	bounded := agentAvailableControls(&strategy.SemanticSnapshot{Elements: many})
	require.Len(t, bounded, 64)
	require.Nil(t, agentAvailableControls(nil))
}

func TestSemanticSnapshotFingerprintIgnoresEphemeralTransportFields(t *testing.T) {
	selected := true
	base := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Class: "button", Text: "Save changes", Ref: "e1", Bounds: [4]int{0, 0, 10, 10}, Clickable: true, Enabled: true, Focused: true},
		{Class: "statictext", Text: "saved", Enabled: true, Selected: &selected},
	}}
	refreshed := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Class: "statictext", Text: "saved", Enabled: true, Selected: &selected},
		{Class: "button", Text: "Save changes", Ref: "e99", Bounds: [4]int{50, 50, 200, 80}, Clickable: true, Enabled: true},
	}}
	changed := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Class: "statictext", Text: "Status: idle", Enabled: true},
		{Class: "button", Text: "Save changes", Ref: "e1", Clickable: true, Enabled: true},
	}}
	require.Equal(t, SemanticSnapshotFingerprint(&base), SemanticSnapshotFingerprint(&refreshed))
	require.NotEqual(t, SemanticSnapshotFingerprint(&base), SemanticSnapshotFingerprint(&changed))
	require.Empty(t, SemanticSnapshotFingerprint(nil))
}

func TestAgentPlanExamplesAreValidDeclaredPlans(t *testing.T) {
	checked := 0
	for _, op := range strategy.NativeOperations() {
		if op.Agent == strategy.AgentNone {
			continue
		}
		_, example, ok := agentPlanExample(op.Kind)
		if !ok {
			continue
		}
		plan, err := decodeAndValidateAgentPlan(example, []string{op.Kind})
		require.NoError(t, err, op.Kind)
		require.Equal(t, op.Kind, plan.StepKind)
		checked++
	}
	require.GreaterOrEqual(t, checked, 5)
	require.Equal(t, []string{
		`{"goal_met":false,"step_kind":"wait","value":250}`,
		`{"goal_met":false,"step_kind":"key","value":"Enter"}`,
	}, agentPlanExamples([]string{"wait", "key", "key", "unknown"}))
}

func TestGatewayPlannerRetriesContractViolationAndAggregatesEvidence(t *testing.T) {
	inputOne, outputOne := int64(100), int64(5)
	inputTwo, outputTwo := int64(120), int64(4)
	fake := &fakeGateway{queue: []*inferencev1.RunResponse{
		{
			ValueJson: `{"goal_met":false,"step_kind":"key","action":"Enter","value":"Enter"}`,
			Provider:  "ollama", Model: "qwen3.5:4b", ProviderCallsMade: 1,
			Usage: &inferencev1.Usage{InputTokens: inputOne, OutputTokens: outputOne},
		},
		{
			ValueJson: `{"goal_met":false,"step_kind":"key","value":"Enter"}`,
			Provider:  "ollama", Model: "qwen3.5:4b", ProviderCallsMade: 1,
			Usage: &inferencev1.Usage{InputTokens: inputTwo, OutputTokens: outputTwo},
		},
	}}
	plan, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: "press Enter", StepKinds: []string{"key"},
	})
	require.NoError(t, err)
	require.Equal(t, "key", plan.StepKind)
	require.Equal(t, "Enter", plan.Value)
	require.Equal(t, 2, fake.calls)
	require.Len(t, fake.requests, 2)
	require.Len(t, fake.requests[0].GetTurns(), 1)
	require.Len(t, fake.requests[1].GetTurns(), 2)
	correction := fake.requests[1].GetTurns()[1].GetText()
	require.Contains(t, correction, "agent key requires a value and no action")
	require.Contains(t, correction, "Declared step_kinds: key")
	require.Contains(t, correction, "For wait omit action")
	require.Contains(t, correction, "Rejected JSON:")
	require.Contains(t, correction, `"action":"Enter"`)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fake.requests[1].GetProfile())
	require.Equal(t, AgentPlanRole, fake.requests[1].GetRole())
	require.Equal(t, 2, evidence.PlannerAttempts)
	require.EqualValues(t, 2, evidence.ProviderCallsMade)
	require.Equal(t, int64(220), *evidence.InputTokens)
	require.Equal(t, int64(9), *evidence.OutputTokens)
	require.Len(t, evidence.ValidationErrors, 1)
	require.Contains(t, evidence.ValidationErrors[0], "agent key requires a value and no action")
}

func TestGatewayPlannerRejectsPrematureGoalCompletionForActionGoals(t *testing.T) {
	fake := &fakeGateway{queue: []*inferencev1.RunResponse{
		{ValueJson: `{"goal_met":true}`},
		{ValueJson: `{"goal_met":false,"step_kind":"semantic-target","action":"Save changes"}`},
	}}
	plan, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{
		Goal:      "Activate the Save changes button.",
		StepKinds: []string{"semantic-target"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Class: "statictext", Text: "saved", Enabled: true}, {Class: "button", Text: "Save changes", Clickable: true, Enabled: true}}},
	})
	require.NoError(t, err)
	require.False(t, plan.GoalMet)
	require.Equal(t, "Save changes", plan.Action)
	require.Equal(t, 2, fake.calls)
	require.Contains(t, fake.requests[1].GetTurns()[1].GetText(), "before any action has been performed")
	require.Len(t, evidence.ValidationErrors, 1)
	require.Contains(t, evidence.ValidationErrors[0], "before any action has been performed")

	completion := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	done, _, err := NewGatewayPlanner(completion).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: "The dialog is already closed and the requested task is complete; do not act.", StepKinds: []string{"wait"},
	})
	require.NoError(t, err)
	require.True(t, done.GoalMet)
	require.Equal(t, 1, completion.calls, "explicit completion requests may complete without acting")

	afterAction := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	done, _, err = NewGatewayPlanner(afterAction).PlanWithEvidence(context.Background(), AgentWorld{
		Goal:      "Submit the form using the Save changes button.",
		StepKinds: []string{"semantic-target"},
		History:   []AgentHistory{{StepKind: "semantic-target", Target: "Save changes", Outcome: "completed"}},
	})
	require.NoError(t, err)
	require.True(t, done.GoalMet)
	require.Equal(t, 1, afterAction.calls, "a performed action allows the next turn to recognize completion")
}

func TestGatewayPlannerRequiresFocusAndRejectsRepeatedTextActions(t *testing.T) {
	editable := []strategy.SemanticElement{{Class: "textbox", Text: "Search notes", Editable: true, Focusable: true, Enabled: true}}
	goal := "Type hello into Search notes."
	fake := &fakeGateway{queue: []*inferencev1.RunResponse{
		{ValueJson: `{"goal_met":false,"step_kind":"text","value":"hello"}`},
		{ValueJson: `{"goal_met":false,"step_kind":"semantic-target","action":"Search notes"}`},
	}}
	plan, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: goal, StepKinds: []string{"semantic-target", "text"},
		Semantics: &strategy.SemanticSnapshot{Elements: editable},
	})
	require.NoError(t, err)
	require.Equal(t, "semantic-target", plan.StepKind)
	require.Equal(t, "Search notes", plan.Action)
	require.Len(t, evidence.ValidationErrors, 1)
	require.Contains(t, evidence.ValidationErrors[0], "focused editable control")
	require.Contains(t, fake.requests[1].GetTurns()[1].GetText(), "focused editable control")

	focused := []strategy.SemanticElement{{Class: "textbox", Text: "Search notes", Editable: true, Focusable: true, Focused: true, Enabled: true}}
	allow := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":false,"step_kind":"text","value":"hello"}`}}
	plan, _, err = NewGatewayPlanner(allow).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: goal, StepKinds: []string{"semantic-target", "text"},
		Semantics: &strategy.SemanticSnapshot{Elements: focused},
	})
	require.NoError(t, err)
	require.Equal(t, "text", plan.StepKind)
	require.Equal(t, 1, allow.calls)

	repeated := &fakeGateway{queue: []*inferencev1.RunResponse{
		{ValueJson: `{"goal_met":false,"step_kind":"text","value":"hello"}`},
		{ValueJson: `{"goal_met":false,"step_kind":"semantic-target","action":"Save changes"}`},
	}}
	unchanged := false
	plan, evidence, err = NewGatewayPlanner(repeated).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: "Type hello into Search notes and activate Save changes.", StepKinds: []string{"semantic-target", "text"},
		Semantics: &strategy.SemanticSnapshot{Elements: append(focused, strategy.SemanticElement{Class: "button", Text: "Save changes", Clickable: true, Enabled: true})},
		History:   []AgentHistory{{StepKind: "text", Target: "hello", Outcome: "completed", SnapshotChanged: &unchanged}},
	})
	require.NoError(t, err)
	require.Equal(t, "semantic-target", plan.StepKind)
	require.Equal(t, "Save changes", plan.Action)
	require.Len(t, evidence.ValidationErrors, 1)
	require.Contains(t, evidence.ValidationErrors[0], "already performed")
}

func TestDecodeAndValidateAgentPlanNormalizesEmptyWaitPlaceholders(t *testing.T) {
	for _, raw := range []string{
		`{"goal_met":false,"step_kind":"wait","action":"","value":{}}`,
		`{"goal_met":false,"step_kind":"wait","value":{"type":"integer"}}`,
		`{"goal_met":false,"step_kind":"wait","value":[]}`,
		`{"goal_met":false,"step_kind":"wait","value":""}`,
	} {
		plan, err := decodeAndValidateAgentPlan(raw, []string{"wait", "key"})
		require.NoError(t, err, raw)
		require.Equal(t, "wait", plan.StepKind)
		require.Nil(t, plan.Value, raw)
	}
	_, err := decodeAndValidateAgentPlan(`{"goal_met":false,"step_kind":"wait","value":"later"}`, []string{"wait"})
	require.ErrorContains(t, err, "agent wait value")
	_, err = decodeAndValidateAgentPlan(`{"goal_met":false,"step_kind":"key","value":{}}`, []string{"key"})
	require.ErrorContains(t, err, "agent key requires a value")
}

func TestGatewayPlannerReturnsFinalFailureEvidenceAfterRetry(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":false,"step_kind":"host-shell"}`}}
	_, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: "bounded task", StepKinds: []string{"key"},
	})
	require.ErrorContains(t, err, "undeclared")
	require.Equal(t, 2, fake.calls)
	require.Equal(t, 2, evidence.PlannerAttempts)
	require.Len(t, evidence.ValidationErrors, 2)
	require.Contains(t, evidence.ValidationErrors[0], "undeclared")
	require.Contains(t, evidence.ValidationErrors[1], "undeclared")
}

func TestGatewayPlannerDoesNotRetryGatewayErrors(t *testing.T) {
	fake := &fakeGateway{err: &UnavailableError{Reason: "gateway_route_unavailable"}}
	_, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: "inspect", StepKinds: []string{"wait"},
	})
	var unavailable *UnavailableError
	require.ErrorAs(t, err, &unavailable)
	require.Equal(t, "gateway_route_unavailable", unavailable.Reason)
	require.Equal(t, 1, fake.calls)
	require.Equal(t, 1, evidence.PlannerAttempts)
	require.Empty(t, evidence.ValidationErrors)
	require.Equal(t, "gateway_error", evidence.Outcome)
}

func TestGatewayPlannerAttachesBoundedFrameWithoutSerializingPixels(t *testing.T) {
	frame := []byte("small-test-image")
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	world := AgentWorld{Goal: "inspect", FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 12, FrameHeight: 8, FrameBytes: frame,
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Power", Clickable: true, Enabled: true}}}}
	_, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), world)
	require.NoError(t, err)
	require.Equal(t, AgentVisualPlanRole, fake.request.GetRole())
	require.Equal(t, []string{"text", "accessibility", "image"}, evidence.InputModalities)
	require.NotEmpty(t, evidence.FrameDigest)
	require.Len(t, fake.request.GetAttachments(), 1)
	attachment := fake.request.GetAttachments()[0]
	require.Equal(t, sharedv1.Modality_MODALITY_IMAGE, attachment.GetModality())
	require.Equal(t, "image/png", attachment.GetMediaType())
	require.EqualValues(t, 12, attachment.GetWidth())
	require.EqualValues(t, 8, attachment.GetHeight())
	require.Equal(t, frame, attachment.GetInlineBytes())
	require.NotContains(t, fake.request.GetTurns()[0].GetText(), string(frame))
	require.Contains(t, fake.request.GetTurns()[0].GetText(), "frame_digest")
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fake.request.GetProfile())
}

func TestGatewayPlannerRejectsInvalidOrUnboundFrame(t *testing.T) {
	for _, world := range []AgentWorld{
		{Goal: "inspect", FrameAvailable: true},
		{Goal: "inspect", FrameBytes: []byte("orphan")},
		{Goal: "inspect", FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 1, FrameHeight: 1, FrameBytes: []byte("x"), FrameDigest: "wrong"},
		{Goal: "inspect", FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: maxAgentFrameDimension + 1, FrameHeight: 1, FrameBytes: []byte("x")},
		{Goal: "inspect", FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 1, FrameHeight: maxAgentFrameDimension + 1, FrameBytes: []byte("x")},
	} {
		_, err := NewGatewayPlanner(&fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}).Plan(context.Background(), world)
		require.Error(t, err)
	}
}

func TestGatewayPlannerReturnsGatewayUsageWithoutInventingMissingMetrics(t *testing.T) {
	input, output, cost := int64(41), int64(7), int64(23)
	fake := &fakeGateway{response: &inferencev1.RunResponse{
		ValueJson:         `{"goal_met":true}`,
		Provider:          "local-provider",
		Model:             "small-model",
		ProviderCallsMade: 2,
		Usage: &inferencev1.Usage{
			InputTokens: input, OutputTokens: output, CostMicros: cost,
			InputTokensProvenance:  inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED,
			OutputTokensProvenance: inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED,
			CostProvenance:         inferencev1.UsageProvenance_USAGE_PROVENANCE_GATEWAY_ESTIMATE,
		},
	}}
	_, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{Goal: "inspect"})
	require.NoError(t, err)
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL.String(), evidence.PrivacyClass)
	require.Equal(t, agentPlanPrivacyProvenance, evidence.PrivacyProvenance)
	require.Equal(t, "local-provider", evidence.Provider)
	require.Equal(t, "small-model", evidence.Model)
	require.EqualValues(t, 2, evidence.ProviderCallsMade)
	require.Equal(t, input, *evidence.InputTokens)
	require.Equal(t, output, *evidence.OutputTokens)
	require.Equal(t, cost, *evidence.CostMicros)
	require.Equal(t, "USAGE_PROVENANCE_GATEWAY_ESTIMATE", evidence.CostProvenance)

	fake.response.Usage = nil
	_, evidence, err = NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{Goal: "inspect"})
	require.NoError(t, err)
	require.Nil(t, evidence.InputTokens)
	require.Nil(t, evidence.OutputTokens)
	require.Nil(t, evidence.CostMicros)
}

func TestGatewayPlannerHonorsEarlierCallerDeadline(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	_, err := NewGatewayPlanner(fake).Plan(ctx, AgentWorld{Goal: "inspect"})
	require.NoError(t, err)
	require.Equal(t, deadline, fake.deadline)
}

func TestGatewayPlannerKeepsSemanticScreenContentLocal(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	_, err := NewGatewayPlanner(fake).Plan(context.Background(), AgentWorld{Goal: "inspect screen", Semantics: &strategy.SemanticSnapshot{}})
	require.NoError(t, err)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fake.request.GetProfile())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, fake.request.GetPrivacyClass())
	require.Equal(t, agentPlanPrivacyProvenance, fake.request.GetPrivacyProvenance())
}

func TestGatewayPlannerRejectsUnknownAndContradictoryModelFields(t *testing.T) {
	for _, response := range []string{
		`{"goal_met":true,"step_kind":"media-pause"}`,
		`{"goal_met":true,"unexpected":"instruction"}`,
		`{"goal_met":false,"step_kind":"host-shell"}`,
	} {
		fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: response}}
		_, err := NewGatewayPlanner(fake).Plan(context.Background(), AgentWorld{Goal: "bounded task", StepKinds: []string{"media-pause"}})
		require.Error(t, err, response)
	}
}

func TestGatewayPlannerRejectsOversizedModelOutput(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: strings.Repeat("x", maxAgentValueBytes+1)}}
	_, err := NewGatewayPlanner(fake).Plan(context.Background(), AgentWorld{Goal: "bounded task", StepKinds: []string{"media-pause"}})
	require.ErrorContains(t, err, "agent plan exceeds")
}

func TestAgentPolicyRequiresExternalConfirmationAndDoesNotTrustRiskLabels(t *testing.T) {
	for _, test := range []struct {
		stepKind string
		risk     string
	}{
		{stepKind: "credential", risk: "credential"},
		{stepKind: "clipboard-read", risk: "credential"},
		{stepKind: "grant-permission", risk: "permission"},
		{stepKind: "share", risk: "external"},
	} {
		require.Equal(t, test.risk, AgentStepRisk(test.stepKind, ""))
	}

	require.Equal(t, "destructive", AgentStepRisk("semantic-target", "Uninstall app"))
	require.Equal(t, "credential", AgentStepRisk("semantic-target", "Enter password"))
	require.Equal(t, "", AgentStepRisk("semantic-target", "TV apps"))
	for _, label := range []string{"Allow while using app", "Accept", "Agree and continue", "Don't allow", "Enable accessibility service"} {
		require.Equal(t, "permission", AgentStepRisk("semantic-target", label), label)
	}
	require.Equal(t, "external", AgentStepRisk("semantic-target", "Pair new device"))
	require.Equal(t, "", AgentStepRisk("semantic-target", "acceptable route"))
	require.Equal(t, "", AgentStepRisk("semantic-target", "Galloway"))
	policy := DefaultAgentPolicy()
	require.ErrorContains(t, AgentPolicyViolation(policy, AgentPlan{StepKind: "share", Action: "safe"}, false), "confirmation required")
	require.NoError(t, AgentPolicyViolation(policy, AgentPlan{StepKind: "share", Action: "safe"}, true))
	require.ErrorContains(t, AgentPolicyViolation(policy, AgentPlan{StepKind: "semantic-target", Action: "Allow"}, false), "confirmation required")
	require.NoError(t, AgentPolicyViolation(policy, AgentPlan{StepKind: "semantic-target", Action: "Allow"}, true))
	policy.AllowPermissionChanges = false
	require.ErrorContains(t, AgentPolicyViolation(policy, AgentPlan{StepKind: "grant-permission", Action: "not-a-risk"}, true), "permission")
}

func TestValidateAgentPlanRejectsForgedOffersAndInconsistentCommands(t *testing.T) {
	for _, plan := range []AgentPlan{
		{StepKind: "pinch"}, {StepKind: "host-shell"}, {StepKind: "text", Value: " "},
		{StepKind: "tap"}, {StepKind: "tap", Point: &AgentPoint{X: 1.5, Y: 0.5}}, {StepKind: "tap", Point: &AgentPoint{X: 0.5, Y: 0.5}, Value: "extra"},
		{StepKind: "share", Action: "send"}, {StepKind: "install-artifact", Action: "com.example.fixture"},
		{StepKind: "key", Action: "play", Value: "HOME"},
		{StepKind: "key", Value: map[string]any{"key": "HOME"}},
		{StepKind: "media-pause", Action: "play"},
		{StepKind: "media-volume", Action: "volume", Value: 1.25},
		{StepKind: "media-pause", Action: "pause", Value: "volume-up"},
		{StepKind: "property-set", Action: "volume"},
		{StepKind: "property-get", Action: "volume", Value: 0.5},
		{StepKind: "restore", Action: "com.example.app", Value: "unexpected"},
	} {
		require.Error(t, ValidateAgentPlan(plan, []string{plan.StepKind}), plan.StepKind)
	}
	for _, direction := range []string{"up", "down", "mute"} {
		require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "media-volume", Action: "volume", Value: direction}, []string{"media-volume"}))
	}
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "text", Value: "private"}, []string{"text"}))
	require.NoError(t, ValidateAgentPlan(AgentPlan{StepKind: "tap", Point: &AgentPoint{X: 0.5, Y: 0.25}}, []string{"tap"}))
}
