package stt

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"audio-tools/cmd/evidence/ops"
	"audio-tools/internal/evidence"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"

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
	res, err := ops.IngestProducerRecord(context.Background(), store, evidence.DefaultSensors(), ops.ProducerRecord{
		Producer: "stt.transcribe", RecordID: routeID + "-take", Job: evidence.JobDictate,
		CaseKey: "dictation-fox", RouteID: routeID,
		Platform: evidenceHostPlatform(), Condition: evidence.DetectDeviceClass(""),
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
			ProviderID: "fixture-local", ModelID: req.Model, Latency: 1,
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
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	// whisper-small has a substitution (worse WER, zero-edit 0); whisper-medium is exact.
	ingestEvidenceTestTake(t, store, "whisper-small", "the quick brown fox jumps over a lazy dog", 100, audio)
	ingestEvidenceTestTake(t, store, "whisper-medium", "the quick brown fox jumps over the lazy dog", 200, audio)

	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got := <-fx.requests
	require.Equal(t, "whisper-medium", got.Model, "request must pin the evidence-selected route")
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "whisper-medium", details["evidence_choice_route"])
	require.Equal(t, "true", details["evidence_applied"])
	require.Equal(t, "false", details["evidence_degraded"])
	require.Equal(t, "audio-evidence-lexicographic-v1", details["evidence_rule_id"])
	require.Equal(t, evidence.RuleSHA256(), details["evidence_rule_sha256"])
	require.Contains(t, res.Header().Get("x-audio-tools-evidence-route"), "choice=whisper-medium")

	// Operator pick outranks machine readings in the live choice formula.
	takes, err := store.ListTakes(ctx, evidence.JobDictate, evidenceHostPlatform(), evidence.DetectDeviceClass(""))
	require.NoError(t, err)
	var smallTake, mediumTake string
	for _, take := range takes {
		if take.RouteID == "whisper-small" {
			smallTake = take.ID
		}
		if take.RouteID == "whisper-medium" {
			mediumTake = take.ID
		}
	}
	require.NotEmpty(t, smallTake)
	require.NotEmpty(t, mediumTake)
	_, err = store.RecordPick(ctx, evidence.OperatorPick{
		Job: evidence.JobDictate, WinnerTakeID: smallTake, LoserTakeID: mediumTake,
		Operator: "operator", Note: "blind pair prefers the faster small model",
	})
	require.NoError(t, err)

	res, err = client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got = <-fx.requests
	require.Equal(t, "whisper-small", got.Model, "operator pick must outrank stored readings")
	require.Equal(t, "whisper-small", res.Msg.GetPolicyDetails()["evidence_choice_route"])
}

func TestTranscribeAutomaticDictationDegradesAndRecordsFallbackWhenUnmeasured(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.Equal(t, "local text", res.Msg.GetText(), "the declared fallback route still serves the request")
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

func TestTranscribeAutomaticDictationRecordsUnservableRouteFallback(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v2", "the quick brown fox jumps over the lazy dog", 50, audio)
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.Equal(t, "local text", res.Msg.GetText(), "unservable measured winner falls back to the declared route")
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "dictation-dictionary-v2", details["evidence_choice_route"])
	require.Equal(t, "whisper-small", details["evidence_served_route"])
	require.Equal(t, "true", details["evidence_degraded"])
	require.Equal(t, "false", details["evidence_applied"])
	require.Contains(t, details["evidence_reason"], "cannot be served by this request path")
	fallbacks, err := store.ListFallbacks(ctx, evidence.JobDictate)
	require.NoError(t, err)
	require.Len(t, fallbacks, 1)
	require.Equal(t, "selection_route_unservable", fallbacks[0].Source)
	require.Equal(t, "dictation-dictionary-v2", fallbacks[0].RequestedRouteID)
}

func TestTranscribeAutomaticDictationServesKeptPostProcessor(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5",
		"the quick brown fox jumps over the lazy dog", 50, audio)

	fx := newEvidenceChainFixtureWithText(" Priya Patel sent the grant invoice to Acne Corporation.\n", nil)
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got := <-fx.requests
	require.Equal(t, "whisper-small", got.Model, "post-processor route must pin its declared base model")
	require.Equal(t, "Priya Patel sent the Qdrant invoice to Acme Corporation.", res.Msg.GetText(),
		"live response must apply the kept dictionary and cleanup transforms")
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "dictation-dictionary-v5", details["evidence_choice_route"])
	require.Equal(t, "dictation-dictionary-v5", details["evidence_served_route"])
	require.Equal(t, "whisper-small", details["evidence_base_model"])
	require.Equal(t, "dictation-dictionary@v5", details["evidence_post_processor"])
	require.Equal(t, "cleanup,dictionary", details["evidence_post_processor_transforms"])
	require.Equal(t, "true", details["evidence_post_processor_applied"])
	require.Equal(t, "true", details["evidence_applied"])
	require.Equal(t, "false", details["evidence_degraded"])
	require.Contains(t, res.Header().Get("x-audio-tools-evidence-route"),
		"served=dictation-dictionary-v5;degraded=false;applied=true;base=whisper-small;post=dictation-dictionary@v5")
	fallbacks, err := store.ListFallbacks(ctx, evidence.JobDictate)
	require.NoError(t, err)
	require.Empty(t, fallbacks, "a served post-processor route must not record an unservable fallback")
}

func TestTranscribePostProcessorBaseModelUnavailableDegradesAndRecordsFallback(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5",
		"the quick brown fox jumps over the lazy dog", 50, audio)

	// No explicit batch models: the contract's base model is absent on this path.
	fx := newEvidenceChainFixtureWithText("local text", map[string]sttchain.Provider{})
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.Equal(t, "local text", res.Msg.GetText(), "degraded fallback serves the declared fallback route")
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "dictation-dictionary-v5", details["evidence_choice_route"])
	require.Equal(t, "whisper-small", details["evidence_served_route"])
	require.Equal(t, "true", details["evidence_degraded"])
	require.Equal(t, "false", details["evidence_applied"])
	require.Contains(t, details["evidence_reason"], "requires base model whisper-small which is not configured")
	require.Contains(t, details["evidence_reason"], "not promoted by evidence")
	fallbacks, err := store.ListFallbacks(ctx, evidence.JobDictate)
	require.NoError(t, err)
	require.Len(t, fallbacks, 1)
	require.Equal(t, "selection_route_unservable", fallbacks[0].Source)
	require.Equal(t, "dictation-dictionary-v5", fallbacks[0].RequestedRouteID)
}

func TestTranscribePostProcessorDoesNotModifyFilteredTranscript(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5",
		"the quick brown fox jumps over the lazy dog", 50, audio)

	fx := newEvidenceChainFixtureWithText("Thanks for watching!", nil)
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	require.True(t, res.Msg.GetFiltered(), "hallucination filter must still drop the transcript")
	require.Equal(t, "", res.Msg.GetText())
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "dictation-dictionary-v5", details["evidence_served_route"])
	require.NotContains(t, details, "evidence_post_processor_applied")
}

func TestTranscribeOperatorPickOverridesKeptPostProcessor(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	audio := evidenceTestAudio(t)
	ingestEvidenceTestTake(t, store, "dictation-dictionary-v5",
		"the quick brown fox jumps over the lazy dog", 50, audio)
	ingestEvidenceTestTake(t, store, "whisper-small",
		"the quick brown fox jumps over a lazy dog", 100, audio)

	fx := newEvidenceChainFixtureWithText("node text", nil)
	client := newSTTRuntimeClient(t, Deps{
		Chain:          fx.chain,
		EvidenceRouter: evidence.NewRouter(store, evidence.DefaultRule()),
	})
	res, err := client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got := <-fx.requests
	require.Equal(t, "whisper-small", got.Model)
	require.Equal(t, "dictation-dictionary-v5", res.Msg.GetPolicyDetails()["evidence_served_route"],
		"machine readings select the post-processor route before any operator pick")

	takes, err := store.ListTakes(ctx, evidence.JobDictate, evidenceHostPlatform(), evidence.DetectDeviceClass(""))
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
		Job: evidence.JobDictate, WinnerTakeID: smallTake, LoserTakeID: dictionaryTake,
		Operator: "operator", Note: "operator prefers the raw base model",
	})
	require.NoError(t, err)

	res, err = client.Transcribe(ctx, connect.NewRequest(&sttv1.TranscribeRequest{Audio: []byte("x")}))
	require.NoError(t, err)
	got = <-fx.requests
	require.Equal(t, "whisper-small", got.Model)
	details := res.Msg.GetPolicyDetails()
	require.Equal(t, "whisper-small", details["evidence_served_route"])
	require.Equal(t, "true", details["evidence_applied"])
	require.NotContains(t, details, "evidence_post_processor_applied",
		"operator pick outranks the post-processor route and serves the base model directly")
}

func TestTranscribeExplicitModelSkipsEvidenceRouter(t *testing.T) {
	ctx := context.Background()
	store := newEvidenceTestStore(t)
	fx := newEvidenceChainFixture()
	client := newSTTRuntimeClient(t, Deps{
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
