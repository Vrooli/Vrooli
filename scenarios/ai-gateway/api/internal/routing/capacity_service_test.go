package routing_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"

	"ai-gateway/internal/providers"
	"ai-gateway/internal/providers/mocks"
	"ai-gateway/internal/routing"
)

// fakeCapacity is a programmable CapacityAdapter for routing tests.
type fakeCapacity struct {
	eval  routing.CapacityEvaluation
	err   error
	plans []routing.CapacityRequest
}

func (f *fakeCapacity) Plan(_ context.Context, req routing.CapacityRequest) (routing.CapacityEvaluation, error) {
	f.plans = append(f.plans, req)
	if f.err != nil {
		return routing.CapacityEvaluation{Verdict: routing.CapacityUnknown, RequiredBytes: req.RequiredBytes}, f.err
	}
	e := f.eval
	e.RequiredBytes = req.RequiredBytes
	return e, nil
}

func capReq(profile sharedv1.Profile) *sharedv1.GatewayRequest {
	req := baseRequest(profile)
	required := int64(1000000)
	req.RequiredVramBytes = &required
	return req
}

func newCapService(t *testing.T, runner providers.CommandRunner, cap routing.CapacityAdapter) *routing.Service {
	t.Helper()
	db := newSchemaDB(t)
	return newService(testAdapters(runner), routing.NewSQLRepository(db), routing.WithCapacity(cap))
}

func requireNoGeneration(t *testing.T, runner *mocks.FakeRunner) {
	t.Helper()
	for _, command := range runner.Commands {
		require.NotEqual(t, ollamaGenerateCmd, command.String(), "provider generation must not run without verified capacity admission")
	}
}

func TestCapacitySufficientLocalRouteSelectedAndPlannedOnce(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityFit, GrantedBytes: 2000000, ClaimID: "claim-1"}}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_FIRST), "hello")
	require.NoError(t, err)
	require.Equal(t, "succeeded", resp.GetEvidence().GetStatus())
	require.Equal(t, "ollama", resp.GetEvidence().GetSelectedProvider())
	require.Equal(t, string(routing.CapacityFit), resp.GetEvidence().GetCapacityVerdict())
	require.Equal(t, "claim-1", resp.GetEvidence().GetCapacityClaimId())
	require.Equal(t, int64(1000000), resp.GetEvidence().GetCapacityRequiredBytes())
	require.Equal(t, "ollama", fake.plans[0].Resident, "the resident is the resource that serves the model, named by its command")
	require.Len(t, fake.plans, 1, "capacity is decided once, at planning; execution does not ask again")
}

func TestTypedFootprintOverridesLegacyMetadata(t *testing.T) {
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	req := capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY)
	req.RequiredVramBytes = int64Pointer(2000000)
	req.Metadata = map[string]string{"required_vram_bytes": "1000000"}
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityFit, GrantedBytes: 3000000, ClaimID: "claim-typed"}}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Execute(context.Background(), req, "hello")
	require.NoError(t, err)
	require.Equal(t, int64(2000000), resp.GetEvidence().GetCapacityRequiredBytes())
	require.Equal(t, int64(2000000), fake.plans[0].RequiredBytes)
}

func TestLegacyMetadataFootprintRemainsSupported(t *testing.T) {
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	req := baseRequest(sharedv1.Profile_PROFILE_LOCAL_ONLY)
	req.Metadata = map[string]string{"required_vram_bytes": "1000000"}
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityFit, GrantedBytes: 2000000, ClaimID: "claim-legacy"}}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Execute(context.Background(), req, "hello")
	require.NoError(t, err)
	require.Equal(t, int64(1000000), resp.GetEvidence().GetCapacityRequiredBytes())
	require.Equal(t, int64(1000000), fake.plans[0].RequiredBytes)
}

func int64Pointer(value int64) *int64 {
	return &value
}

func TestCapacityInsufficientLocalFirstFallsBackToRemote(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	runner.Results[openRouterGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityInsufficient}}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_FIRST), "hello")
	require.NoError(t, err)
	require.Equal(t, "succeeded", resp.GetEvidence().GetStatus())
	require.Equal(t, "openrouter", resp.GetEvidence().GetSelectedProvider(), "local-first falls back to remote when local capacity is insufficient")
	require.Contains(t, resp.GetEvidence().GetPolicyReasons(), "ollama not used: local capacity broker reports insufficient capacity for this route (insufficient_capacity)",
		"the evidence says why the local route was passed over")
}

func TestCapacityInsufficientLocalOnlyFailsClosed(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityInsufficient}}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
	require.NoError(t, err)
	require.Equal(t, "blocked", resp.GetEvidence().GetStatus())
	require.Equal(t, "insufficient_capacity", resp.GetEvidence().GetRejectionReason())
	require.Equal(t, string(routing.CapacityInsufficient), resp.GetEvidence().GetCapacityVerdict())
}

func TestCapacityInsufficientPrivacySensitiveFailsClosed(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityInsufficient}}
	svc := newCapService(t, runner, fake)

	req := capReq(sharedv1.Profile_PROFILE_PRIVACY_SENSITIVE)
	req.PrivacyClass = sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET
	resp, err := svc.Execute(context.Background(), req, "hello")
	require.NoError(t, err)
	require.Equal(t, "blocked", resp.GetEvidence().GetStatus(), "secret requests never route remote just because local is constrained")
	require.Equal(t, "insufficient_capacity", resp.GetEvidence().GetRejectionReason())
}

func TestCapacityAdvisoryReclaimUnavailableTreatedAsUnavailable(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityAdvisoryReclaimUnavailable}}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Preview(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_FIRST))
	require.NoError(t, err)
	require.Equal(t, "openrouter", resp.GetSelectedProvider())
	ollama := candidateByProvider(resp.GetCandidates(), "ollama")
	require.NotNil(t, ollama)
	require.Equal(t, string(routing.CapacityAdvisoryReclaimUnavailable), ollama.GetCapacityVerdict())
	require.Equal(t, "insufficient_capacity", ollama.GetRejectionReason())
}

func TestCapacityAdapterErrorFailsClosedForDeclaredLocalFootprint(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	fake := &fakeCapacity{err: errors.New("broker unavailable")}
	svc := newCapService(t, runner, fake)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
	require.NoError(t, err)
	require.Equal(t, "blocked", resp.GetEvidence().GetStatus(), "a declared footprint requires verified admission")
	require.Equal(t, string(routing.CapacityUnknown), resp.GetEvidence().GetCapacityVerdict())
	requireNoGeneration(t, runner)
}

// fakeBroker stands in for the shared capacity broker. It answers dry runs and
// reads of resident claims and records both; it has no way to admit work, so
// the gateway holding a claim would not compile.
type fakeBroker struct {
	resident map[string][]sharedcapacity.ClaimInfo
	verdict  sharedcapacity.Verdict
	probeErr error
	readErr  error
	probes   []sharedcapacity.Work
	reads    []string
}

var _ routing.CapacityBroker = (*fakeBroker)(nil)

func (b *fakeBroker) Probe(_ context.Context, work sharedcapacity.Work) (sharedcapacity.Verdict, error) {
	b.probes = append(b.probes, work)
	return b.verdict, b.probeErr
}

func (b *fakeBroker) ActiveClaims(_ context.Context, owner string) ([]sharedcapacity.ClaimInfo, error) {
	b.reads = append(b.reads, owner)
	return b.resident[owner], b.readErr
}

func residentVRAM(id string, bytes int64) []sharedcapacity.ClaimInfo {
	return []sharedcapacity.ClaimInfo{{ClaimID: id, OwnerKind: "resource", OwnerID: "ollama", ResourceKind: "vram", Status: "granted", AmountBytes: bytes}}
}

func brokerService(t *testing.T, runner providers.CommandRunner, broker *fakeBroker) *routing.Service {
	t.Helper()
	return newCapService(t, runner, routing.NewBrokerCapacityAdapter(broker))
}

func TestLoadedResidentCoveringTheFootprintFitsWithoutAskingTheBroker(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	broker := &fakeBroker{resident: map[string][]sharedcapacity.ClaimInfo{"ollama": residentVRAM("clm-resident", 4000000)}, verdict: sharedcapacity.Verdict{Kind: "deny"}}
	svc := brokerService(t, runner, broker)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
	require.NoError(t, err)
	ev := resp.GetEvidence()
	require.Equal(t, "succeeded", ev.GetStatus())
	require.Equal(t, string(routing.CapacityFit), ev.GetCapacityVerdict())
	require.Equal(t, "clm-resident", ev.GetCapacityClaimId(), "the evidence names the claim that already holds the model")
	require.EqualValues(t, 4000000, ev.GetCapacityGrantedBytes())
	require.Equal(t, []string{"ollama"}, broker.reads, "the resident is found by the resource's ledger name")
	require.Empty(t, broker.probes, "a loaded model is in the host's observed VRAM; asking again would count it twice")
}

func TestResidentSmallerThanTheFootprintIsAskedOfTheBroker(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	broker := &fakeBroker{resident: map[string][]sharedcapacity.ClaimInfo{"ollama": residentVRAM("clm-small", 10)}, verdict: sharedcapacity.Verdict{Kind: "grant"}}
	svc := brokerService(t, runner, broker)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
	require.NoError(t, err)
	require.Equal(t, "succeeded", resp.GetEvidence().GetStatus())
	require.Len(t, broker.probes, 1, "a claim that does not cover the footprint does not stand in for it")
	require.Empty(t, resp.GetEvidence().GetCapacityClaimId())
}

func TestUnloadedModelThatFitsIsPlannedAndExecutedWithoutAClaim(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	broker := &fakeBroker{verdict: sharedcapacity.Verdict{Kind: "grant"}}
	svc := brokerService(t, runner, broker)

	resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
	require.NoError(t, err)
	ev := resp.GetEvidence()
	require.Equal(t, "succeeded", ev.GetStatus())
	require.Equal(t, string(routing.CapacityFit), ev.GetCapacityVerdict())
	require.Empty(t, ev.GetCapacityClaimId(), "the gateway holds no claim for a model it does not load")
	require.EqualValues(t, 1000000, ev.GetCapacityRequiredBytes())
	require.Equal(t, []sharedcapacity.Work{{OwnerID: "ai-gateway:fixture-scenario:summarize", Tier: "batch", NoReclaim: true, Demand: sharedcapacity.Demand{VRAMBytes: 1000000}}}, broker.probes,
		"one dry run for the whole request, planning and execution together")
}

func TestFootprintNeedingAnIdleModelToStepDownIsReportedNotReclaimed(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	reclaim := sharedcapacity.Verdict{Kind: "grant", ReclaimBytes: 500000}
	for _, tc := range []struct {
		name        string
		enforce     string
		wantVerdict routing.CapacityVerdict
		wantLocal   bool
	}{
		{"enforcement on", "on", routing.CapacityReclaimRequired, true},
		{"advisory", "advisory", routing.CapacityAdvisoryReclaimUnavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := roleRunner()
			runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
			runner.Results[openRouterGenerateCmd] = providers.Result{Stdout: `{"response":"remote"}`}
			verdict := reclaim
			verdict.Enforce = tc.enforce
			broker := &fakeBroker{verdict: verdict}
			svc := brokerService(t, runner, broker)
			req := capReq(sharedv1.Profile_PROFILE_LOCAL_FIRST)
			req.Metadata = map[string]string{"capacity_allow_reclaim": "true"}

			resp, err := svc.Execute(context.Background(), req, "hello")
			require.NoError(t, err)
			ev := resp.GetEvidence()
			require.Equal(t, "succeeded", ev.GetStatus())
			require.Equal(t, tc.wantLocal, ev.GetSelectedProvider() == "ollama")
			require.Empty(t, ev.GetCapacityClaimId())
			require.Len(t, broker.probes, 1)
			require.Equal(t, "service", broker.probes[0].Tier, "a request that allows reclaim asks as a service")
			require.False(t, broker.probes[0].NoReclaim)
			if tc.wantLocal {
				require.Equal(t, string(tc.wantVerdict), ev.GetCapacityVerdict())
			}
			preview, err := svc.Preview(context.Background(), req)
			require.NoError(t, err)
			require.Equal(t, string(tc.wantVerdict), candidateByProvider(preview.GetCandidates(), "ollama").GetCapacityVerdict())
			require.Len(t, broker.probes, 2, "planning only asks; nothing steps down")
		})
	}
}

func TestRefusedOrUnsensedPoolIsInsufficientCapacity(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	for _, verdict := range []sharedcapacity.Verdict{
		{Kind: "deny", Refusal: "pressured", Reason: "host is under swap pressure"},
		{Kind: "deny", Refusal: "unsensed", Reason: "GPU memory could not be read"},
		{Kind: "deny", Refusal: "insufficient"},
		{Kind: "queue"},
	} {
		t.Run(verdict.Kind+" "+verdict.Refusal, func(t *testing.T) {
			runner := roleRunner()
			broker := &fakeBroker{verdict: verdict}
			svc := brokerService(t, runner, broker)

			resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
			require.NoError(t, err)
			require.Equal(t, "blocked", resp.GetEvidence().GetStatus())
			require.Equal(t, "insufficient_capacity", resp.GetEvidence().GetRejectionReason())
			require.Equal(t, string(routing.CapacityInsufficient), resp.GetEvidence().GetCapacityVerdict())
			requireNoGeneration(t, runner)
		})
	}
}

func TestBrokerFailureIsUnknownCapacityAndFailsClosed(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	for name, broker := range map[string]*fakeBroker{
		"probe":         {probeErr: errors.New("ledger unreachable")},
		"resident read": {readErr: errors.New("ledger unreachable"), verdict: sharedcapacity.Verdict{Kind: "grant"}},
	} {
		t.Run(name, func(t *testing.T) {
			runner := roleRunner()
			svc := brokerService(t, runner, broker)

			resp, err := svc.Execute(context.Background(), capReq(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
			require.NoError(t, err)
			require.Equal(t, "blocked", resp.GetEvidence().GetStatus())
			require.Equal(t, string(routing.CapacityUnknown), resp.GetEvidence().GetCapacityVerdict())
			requireNoGeneration(t, runner)
		})
	}
}

func TestAdapterWithoutAResidentOnlyProbes(t *testing.T) {
	broker := &fakeBroker{verdict: sharedcapacity.Verdict{Kind: "grant"}}
	adapter := routing.NewBrokerCapacityAdapter(broker)

	eval, err := adapter.Plan(context.Background(), routing.CapacityRequest{OwnerID: "test", RequiredBytes: 1000000, AllowReclaim: true})
	require.NoError(t, err)
	require.Equal(t, routing.CapacityFit, eval.Verdict)
	require.EqualValues(t, 1000000, eval.GrantedBytes)
	require.Empty(t, broker.reads, "a provider with no local resident has no claim to look for")
	require.Equal(t, []sharedcapacity.Work{{OwnerID: "test", Tier: "service", Demand: sharedcapacity.Demand{VRAMBytes: 1000000}}}, broker.probes)
}

func TestAdapterIgnoresClaimsThatAreNotAResidentsVRAM(t *testing.T) {
	broker := &fakeBroker{
		resident: map[string][]sharedcapacity.ClaimInfo{"ollama": {
			{ClaimID: "ram", OwnerKind: "resource", ResourceKind: "ram", AmountBytes: 9000000},
			{ClaimID: "op", OwnerKind: "op", ResourceKind: "vram", AmountBytes: 9000000},
		}},
		verdict: sharedcapacity.Verdict{Kind: "deny", Refusal: "insufficient"},
	}
	eval, err := routing.NewBrokerCapacityAdapter(broker).Plan(context.Background(), routing.CapacityRequest{OwnerID: "test", Resident: "ollama", RequiredBytes: 1000000})
	require.NoError(t, err)
	require.Equal(t, routing.CapacityInsufficient, eval.Verdict)
	require.Empty(t, eval.ClaimID)
}
func TestCapacityNotEvaluatedWithoutDeclaredFootprint(t *testing.T) { // [REQ:AIGW-CAPACITY-ROUTING]
	runner := roleRunner()
	runner.Results[ollamaGenerateCmd] = providers.Result{Stdout: `{"response":"ok"}`}
	fake := &fakeCapacity{eval: routing.CapacityEvaluation{Verdict: routing.CapacityInsufficient}}
	svc := newCapService(t, runner, fake)

	// No required_vram_bytes metadata → capacity is not consulted at all.
	resp, err := svc.Execute(context.Background(), baseRequest(sharedv1.Profile_PROFILE_LOCAL_ONLY), "hello")
	require.NoError(t, err)
	require.Equal(t, "succeeded", resp.GetEvidence().GetStatus())
	require.Empty(t, fake.plans, "the broker is never consulted without a declared footprint")
}
