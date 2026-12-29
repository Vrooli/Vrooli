package stt

import (
	"audio-tools/internal/catalog"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"audio-tools/cmd/evidence/ops"
	"audio-tools/internal/evidence"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/whisperinfo"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	whisperinfomocks "audio-tools/testsupport/stt/whisperinfo/mocks"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func evidenceTestAudio(t *testing.T) string {
	t.Helper()
	const sr = 16000
	const n = sr * 900 / 1000
	samples := make([]float64, n)
	for i := range samples {
		tt := float64(i) / float64(sr)
		samples[i] = 0.22*math.Sin(2*math.Pi*440*tt) + 0.10*math.Sin(2*math.Pi*880*tt)
	}
	path := filepath.Join(t.TempDir(), "take.wav")
	require.NoError(t, os.WriteFile(path, evidence.WAVFromSamples(samples, sr), 0o600))
	return path
}

func newEvidenceTestStore(t *testing.T) *evidence.Store {
	t.Helper()
	store, err := evidence.Open(filepath.Join(t.TempDir(), "evidence.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func ingestEvidenceTestTake(t *testing.T, store *evidence.Store, routeID, hypothesis string, latency float64, audioPath string) ops.IngestResult {
	t.Helper()
	var metadata map[string]any
	if plan, ok := evidence.DefaultServingRoutes().Resolve(routeID); ok {
		metadata = map[string]any{"serving_contract_sha256": plan.SHA256()}
	}
	res, err := ops.IngestProducerRecord(context.Background(), store, evidence.DefaultSensors(), ops.ProducerRecord{
		Producer: "stt.transcribe", RecordID: routeID + "-take", Job: evidence.JobDictate,
		CaseKey: "dictation-fox", RouteID: routeID, Metadata: metadata,
		Platform: evidenceHostPlatform(), Condition: "cpu",
		LatencyMs: latency, AudioPath: audioPath,
		ReferenceText:  "the quick brown fox jumps over the lazy dog",
		HypothesisText: hypothesis,
	})
	require.NoError(t, err)
	return res
}

type evidenceChainFixture struct {
	chain    *sttchain.Chain
	requests chan sttchain.Request
}

func newEvidenceChainFixture() evidenceChainFixture {
	return newEvidenceChainFixtureWithText("The quick brown fox jumps over the lazy dog.", nil)
}

// newEvidenceChainFixtureWithText configures the fake local batch provider
// response and an optional explicit batch model set. Passing an empty non-nil
// models map leaves only the default local provider configured.
func newEvidenceChainFixtureWithText(text string, models map[string]sttchain.Provider) evidenceChainFixture {
	requests := make(chan sttchain.Request, 8)
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	provider.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		requests <- req
		return &sttchain.Result{
			Text: text, Tier: sttchain.TierLocal,
			ProviderID: "whisper-local", ModelID: req.Model, Latency: 1, ManagedWhisper: fixtureWorker(req.Model),
		}, nil
	}
	if models == nil {
		models = map[string]sttchain.Provider{
			"whisper-small":  provider,
			"whisper-medium": provider,
		}
	}
	chain := sttchain.NewChain(sttchain.Options{
		EnableLocal: true, LocalFirst: true,
		Local:       &sttchain.LocalProvider{BatchProvider: *sttchain.NewBatchProvider("fixture-local", fixtureLocalBatch{}, nil)},
		BatchModels: models,
	})
	return evidenceChainFixture{chain: chain, requests: requests}
}

func TestTranscribeAutomaticDictationUsesEvidenceSelection(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "serving.db")
	baseline := newControl(t, dir, "whisper-small", 200)
	challenger := newControl(t, dir, "dictation-cleanup-v1", 50)
	baseline.importInto(t, path)
	store := openQualifiedStore(t, path)
	read := func() func(string, string) map[string]string {
		fx := newEvidenceChainFixtureWithText("Ship version 2. 4. 1. He hurt his wrist.", nil)
		client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t), Chain: fx.chain, EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule())})
		return func(wantRoute, wantText string) map[string]string {
			t.Helper()
			res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
			require.NoError(t, err)
			require.Equal(t, "whisper-small", (<-fx.requests).Model)
			details := res.Msg.GetPolicyDetails()
			require.Equal(t, wantRoute, details["evidence_served_route"], details["evidence_reason"])
			require.Equal(t, "true", details["evidence_applied"])
			require.Equal(t, "false", details["evidence_degraded"])
			require.Equal(t, evidence.DefaultRule().ID, details["evidence_rule_id"])
			require.Equal(t, evidence.RuleSHA256(), details["evidence_rule_sha256"])
			require.Equal(t, "fixed_reference", details["evidence_scope"])
			require.Equal(t, wantText, res.Msg.GetText())
			require.Contains(t, res.Header().Get("x-audio-tools-evidence-route"), "choice="+wantRoute)
			return details
		}
	}
	const original = "Ship version 2. 4. 1. He hurt his wrist."
	const cleaned = "Ship version 2.4.1. He hurt his wrist."
	transcribe := read()
	transcribe("whisper-small", original)
	receipt := challenger.importInto(t, path)
	details := transcribe(receipt.RouteID, cleaned)
	require.Equal(t, receipt.ResultSHA256, details["evidence_result_sha256"])
	require.Equal(t, "true", details["evidence_post_processor_applied"])
	require.NoError(t, store.Close())
	store = openQualifiedStore(t, path)
	transcribe = read()
	transcribe(receipt.RouteID, cleaned)
	rows, err := store.RouteEvidence(ctx, evidence.JobDictate, evidenceHostPlatform(), "cpu")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	_, err = store.RecordPick(ctx, evidence.OperatorPick{Job: evidence.JobDictate, WinnerTakeID: rows[1].Takes[0].Take.ID, LoserTakeID: rows[0].Takes[0].Take.ID, Operator: "operator"})
	require.NoError(t, err)
	transcribe("whisper-small", original)
	// Balance the preference with a matched vote on a different case.
	// Roll back the actual selected version while the client stays open.
	_, err = store.RecordPick(ctx, evidence.OperatorPick{Job: evidence.JobDictate, WinnerTakeID: rows[0].Takes[1].Take.ID, LoserTakeID: rows[1].Takes[1].Take.ID, Operator: "operator"})
	require.NoError(t, err)
	transcribe(receipt.RouteID, cleaned)
	require.NoError(t, store.RevokeQualification(ctx, receipt.ResultSHA256, "rollback"))
	transcribe("whisper-small", original)
	_, err = ops.ImportQualification(ctx, path, challenger.lock, challenger.result)
	require.ErrorContains(t, err, "revoked")
	require.NoError(t, store.Close())
	store = openQualifiedStore(t, path)
	read()("whisper-small", original)
	evidenceRows, err := store.ListQualifications(ctx, "", "")
	require.NoError(t, err)
	require.Equal(t, "rollback", evidenceRows[1].Revoked)
}

func TestTranscribeAutomaticDictationDegradesAndRecordsFallbackWhenUnmeasured(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t),
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.Equal(t, "whisper-small", (<-fx.requests).Model)
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "true", details["evidence_degraded"])
	require.Equal(t, "false", details["evidence_applied"])
	require.Equal(t, "whisper-small", details["evidence_choice_route"])
	require.Contains(t, details["evidence_reason"], "no measured route satisfied")
	require.Contains(t, details["evidence_reason"], "not promoted by evidence")

	fallbacks, err := store.ListFallbacks(ctx, evidence.JobDictate)
	require.NoError(t, err)
	require.Len(t, fallbacks, 1)
	require.Equal(t, "selection", fallbacks[0].Source)
	require.Equal(t, "whisper-small", fallbacks[0].FallbackRouteID)
	require.Contains(t, fallbacks[0].Cause, "no measured route satisfied")
}

func TestTranscribeIdentityDriftAutomaticallyRollsBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target.db")
	newControl(t, dir, "whisper-small", 100).importInto(t, path)
	changed := newControl(t, dir, "whisper-medium", 10).importInto(t, path)
	store := openQualifiedStore(t, path)
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t), Chain: fx.chain, EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule())})
	// The observed worker still has the Small artifact. The Medium result
	// cannot inherit its placement, even though it calls itself local.
	res, err := client.Transcribe(t.Context(), connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, changed.RouteID, details["evidence_choice_route"])
	require.Equal(t, "whisper-small", details["evidence_served_route"])
	require.Contains(t, details["evidence_reason"], "identity changed")
	require.Equal(t, "whisper-medium", (<-fx.requests).Model)
	require.Equal(t, "whisper-small", (<-fx.requests).Model)
	events, err := store.ListFallbacks(t.Context(), evidence.JobDictate)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "whisper-small", events[0].FallbackRouteID)
	require.Equal(t, "whisper-medium", events[0].RequestedRouteID)
	require.NoError(t, store.Close())
	store = openQualifiedStore(t, path)
	chosen, err := evidence.Select(t.Context(), store, evidence.DefaultRule(), evidence.ChoiceRequest{Job: evidence.JobDictate, Platform: evidenceHostPlatform(), Condition: "cpu"})
	require.NoError(t, err)
	require.Equal(t, "whisper-small", chosen.RouteID)
	require.False(t, chosen.Degraded)
	require.Contains(t, chosen.Candidates[0].RejectionReasons[0], "qualification_revoked")
}

func TestRejectedDictionaryCannotRewriteAutomaticTranscription(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	store, err := evidence.Open(path)
	require.NoError(t, err)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5", "the quick brown fox jumps over the lazy dog", 50, audio)
	// Simulate an existing installation before the rejection migration.
	_, err = store.DB().Exec("DROP TABLE evidence_route_rejections")
	require.NoError(t, err)
	require.NoError(t, store.Close())
	store, err = evidence.Open(path)
	require.NoError(t, err)
	require.NoError(t, store.Close())
	store, err = evidence.Open(path)
	require.NoError(t, err)
	defer store.Close()
	const text = "He hurt his wrist. The Docker container. Grant the release. Do you know where it is?"
	fx := newEvidenceChainFixtureWithText(text, nil)
	router := evidence.NewRouter(store, evidence.DefaultRule())
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t), Chain: fx.chain, EvidenceRouter: router})
	res, err := client.Transcribe(context.Background(), connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.Equal(t, text, res.Msg.GetText())
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "true", details["evidence_degraded"])
	require.Contains(t, details["evidence_reason"], "8 critical defects")
	require.NotContains(t, details, "evidence_post_processor_applied")
}

func TestRevokedFallbackCannotServeAsDraft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target.db")
	q := newControl(t, dir, "whisper-small", 40).importInto(t, path)
	store := openQualifiedStore(t, path)
	require.NoError(t, store.RevokeQualification(t.Context(), q.ResultSHA256, "wrong speaker"))
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t), Chain: fx.chain, EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule())})
	_, err := client.Transcribe(t.Context(), connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.Empty(t, fx.requests)
}

func TestTranscribePostProcessorDoesNotModifyFilteredTranscript(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "target.db")
	newControl(t, dir, "dictation-cleanup-v1", 50).importInto(t, path)
	store := openQualifiedStore(t, path)

	fx := newEvidenceChainFixtureWithText("Thanks for watching!", nil)
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t),
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.True(t, res.Msg.GetFiltered(), "hallucination filter must still drop the transcript")
	require.Equal(t, "", res.Msg.GetText())
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "dictation-cleanup-v1", details["evidence_served_route"])
	require.NotContains(t, details, "evidence_post_processor_applied")
}

func TestTranscribeOperatorPickCannotReviveRejectedPostProcessor(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5",
		"the quick brown fox jumps over the lazy dog", 50, audio)
	ingestEvidenceTestTake(t, store, "whisper-small",
		"the quick brown fox jumps over a lazy dog", 100, audio)

	fx := newEvidenceChainFixtureWithText("node text", nil)
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t),
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got := <-fx.requests
	require.Equal(t, "whisper-small", got.Model)
	require.Equal(t, "whisper-small", res.Msg.GetPolicyDetails()["evidence_served_route"],
		"a rejection vetoes a higher-scoring route")

	takes, err := store.ListTakes(ctx, evidence.JobDictate, evidenceHostPlatform(), "cpu")
	require.NoError(t, err)
	var smallTake, dictionaryTake string
	for _, take := range takes {
		if take.RouteID == "whisper-small" {
			smallTake = take.ID
		}
		if take.RouteID == "dictation-dictionary-v5" {
			dictionaryTake = take.ID
		}
	}
	require.NotEmpty(t, smallTake)
	require.NotEmpty(t, dictionaryTake)
	_, err = store.RecordPick(ctx, evidence.OperatorPick{
		Job: evidence.JobDictate, WinnerTakeID: dictionaryTake, LoserTakeID: smallTake,
		Operator: "operator", Note: "operator preferred the dictionary",
	})
	require.NoError(t, err)

	res, err = client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got = <-fx.requests
	require.Equal(t, "whisper-small", got.Model)
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "whisper-small", details["evidence_served_route"])
	require.Equal(t, "true", details["evidence_degraded"])
	require.NotContains(t, details, "evidence_post_processor_applied",
		"operator pick cannot revive rejected dictionary")
}

func TestTranscribeExplicitModelSkipsEvidenceRouter(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{EngineResolver: testCPUPlacement(t),
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")})
	req.Header().Set("X-Audio-Model-ID", "whisper-small")
	res, err := client.Transcribe(ctx, req)
	require.NoError(t, err)
	got := <-fx.requests
	require.Equal(t, "whisper-small", got.Model)
	require.NotContains(t, res.Msg.GetPolicyDetails(), "evidence_degraded")
	fallbacks, err := store.ListFallbacks(ctx, evidence.JobDictate)
	require.NoError(t, err)
	require.Empty(t, fallbacks)
}

func TestStaleDictionaryMeasurementCannotAuthorizeChangedContract(t *testing.T) {
	store := newEvidenceTestStore(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5", "the quick brown fox jumps over the lazy dog", 50, evidenceTestAudio(t))
	_, err := store.DB().Exec(`UPDATE evidence_takes SET metadata_json='{"serving_contract_sha256":"stale"}'`)
	require.NoError(t, err)
	choice, err := evidence.Select(context.Background(), store, evidence.DefaultRule(), evidence.ChoiceRequest{
		Job: evidence.JobDictate, Platform: evidenceHostPlatform(), Condition: "cpu",
	})
	require.NoError(t, err)
	require.True(t, choice.Degraded)
	require.Contains(t, choice.Reason, "unverified_serving_contract")
}

func testCPUPlacement(t *testing.T) *catalog.LiveResolver {
	t.Helper()
	r := catalog.NewLiveResolver(func(context.Context, ...string) ([]byte, error) {
		id := fixtureWorker("whisper-small")
		return []byte(fmt.Sprintf(`{"installed":true,"running":true,"healthy":true,"status_code":"ok","resource":{"observed_mode":"cpu","serving":true,"raw":{"pid":42,"artifact_sha256":%q,"selected_data":{"name":"small-model","sha256":%q}}}}`, id.RuntimeSHA256, id.SelectedModelSHA256)), nil
	}, time.Minute)
	_, err := r.Resolve(t.Context(), catalog.DefaultEngines())
	require.NoError(t, err)
	return r
}

func TestEvidenceFallbackPinsReplacementWorker(t *testing.T) {
	info := &whisperinfomocks.FakeClient{Info: whisperinfo.Info{ModelID: "whisper-medium"}}
	h := connectHandler{deps: Deps{
		Chain:          sttchain.NewChain(sttchain.Options{EnableLocal: true, Local: sttchain.NewLocalProviderWith(nil, nil, info)}),
		EngineResolver: testCPUPlacement(t),
		EvidenceRouter: evidence.NewRouter(newEvidenceTestStore(t), evidence.DefaultRule()),
	}}
	var req sttchain.Request
	decision, err := h.resolveEvidenceRoute(t.Context(), &req)
	require.NoError(t, err)
	require.True(t, decision.Degraded)
	require.Equal(t, "whisper-medium", decision.ServedRoute)
	require.Equal(t, decision.ServedRoute, req.Model)
	info.Info.ModelID = "whisper-small"
	_, err = h.deps.Chain.Execute(t.Context(), req)
	require.ErrorIs(t, err, sttchain.ErrUnaryModelUnconfigured)
}
