//go:build audio_lab

package modelpromotion

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apiDatabase "github.com/vrooli/api-core/database"
	apiTestDB "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"

	"audio-tools/internal/ai/sttchain"
	intcorpus "audio-tools/internal/corpus"
	"audio-tools/internal/corpus/corpustest"
	"audio-tools/internal/database"
	inteval "audio-tools/internal/eval"
	"audio-tools/internal/experiment"
	expreport "audio-tools/internal/experiment/report"
	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"
)

func TestExperimentResolverAcceptsOnlyOwnerProducedPassingQualityReceipt(t *testing.T) {
	ctx := context.Background()
	repo := testRepo(t)
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("whisper-small")
	require.True(t, ok)

	passed := persistQualityReceipt(t, ctx, repo, model, intcorpus.RequiredQualityClips)
	resolver := ExperimentResolver{Store: repo, Catalog: catalog}
	receipt, err := resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, passed.ID, model)
	require.NoError(t, err)
	require.Equal(t, Receipt{
		Reference: passed.ID, Owner: "audio-tools.experiment.qualification_evidence",
		Facet: FacetCorpusQuality, ModelID: "whisper-small", Capability: modelcatalog.CapabilitySTT, Passed: true,
	}, receipt)
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"legacy schema", func(m map[string]any) { m["schema_version"] = "corpus-quality-subgroups-v1" }},
		{"previous schema without subgroup floors", func(m map[string]any) { m["schema_version"] = "corpus-quality-subgroups-v2" }},
		{"missing subgroup", func(m map[string]any) { m["metrics"] = m["metrics"].([]any)[:11] }},
		{"unmeasured WER", func(m map[string]any) { delete(m["metrics"].([]any)[0].(map[string]any), "wer") }},
		{"underrepresented accent", func(m map[string]any) {
			for _, raw := range m["metrics"].([]any) {
				metric := raw.(map[string]any)
				if metric["name"] == "accent_noise:uk:clean" {
					metric["ref_words"] = trustfloor.CorpusQualityMinAccentRefWords - 1
					return
				}
			}
		}},
		{"over limit", func(m map[string]any) { m["metrics"].([]any)[0].(map[string]any)["wer"] = 0.8 }},
		{"wrong policy", func(m map[string]any) { m["provider_cell"].(map[string]any)["policy_profile"] = "other" }},
		{"wrong cohort", func(m map[string]any) { m["corpus"].(map[string]any)["revision"] = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := passed
			row.ID = ""
			var body map[string]any
			require.NoError(t, json.Unmarshal(row.MachineJSON, &body))
			tc.change(body[trustfloor.CorpusQualityMeasurementField].(map[string]any))
			row.MachineJSON, err = json.Marshal(body)
			require.NoError(t, err)
			stored, err := repo.CreateQualificationEvidence(ctx, row)
			require.NoError(t, err)
			_, err = resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, stored.ID, model)
			require.ErrorContains(t, err, "lacks a passing measured quality outcome")
		})
	}

	failed := persistQualityReceipt(t, ctx, repo, model, 1)
	_, err = resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, failed.ID, model)
	require.ErrorContains(t, err, "outcome is failed")
	_, err = resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, "fabricated-ref", model)
	require.ErrorContains(t, err, "not found")

	wrongCapability := model
	wrongCapability.Capability = modelcatalog.CapabilityTTS
	_, err = resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, passed.ID, wrongCapability)
	require.ErrorContains(t, err, "capability")
}

func TestReviewedCorpusReportSurvivesLabNamespaceSeparation(t *testing.T) {
	ctx := context.Background()
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("sherpa-zipformer-en-2023-06-26-int8")
	require.True(t, ok)
	lab := testRepo(t)
	row := persistQualityReceipt(t, ctx, lab, model, intcorpus.RequiredQualityClips)
	review := reviewedExperiment{
		reviewedMeasurement: reviewedMeasurement{
			ReleaseRef: "sherpa-int8/release-corpus-linux", ReceiptID: row.ID, MachineJSON: string(row.MachineJSON), ObservedAt: row.ObservedAt,
			ArtifactRef: row.ArtifactRef, MachineSHA256: fmt.Sprintf("%x", sha256.Sum256(row.MachineJSON)), ReviewRef: "test-reviewed-report",
		},
		Facet: FacetCorpusQuality, EngineID: row.EngineID, ModelID: row.ModelID, Strategy: row.Strategy, PolicyProfile: row.PolicyProfile,
		Composition: model.RuntimeCompositionSHA256, ArtifactSHA256: strings.Repeat("4", 64), DeviceProfile: "UNQUALIFIED", OS: "linux", Arch: "amd64",
	}
	resolver := ReviewedExperimentResolver{
		Register: experimentReviewFS(t, review), Store: testRepo(t), Catalog: catalog,
		Platform: modelcatalog.Platform{OS: "linux", Arch: "amd64"}, ProductBuild: experimentFixtureBuild,
	}
	got, err := resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, review.ReleaseRef, model)
	require.NoError(t, err)
	require.True(t, got.Passed)
	resolver.Store = lab
	_, err = resolver.ResolvePromotionReceipt(ctx, FacetCorpusQuality, review.ReleaseRef, model)
	require.NoError(t, err)
}

func TestExperimentResolverAcceptsOnlyMeasuredRealtimeLatencyReceipt(t *testing.T) {
	ctx := context.Background()
	repo := testRepo(t)
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("whisper-small")
	require.True(t, ok)
	resolver := ExperimentResolver{Store: repo, Catalog: catalog}

	good := persistLatencyReceipt(t, ctx, repo, model, 30, true)
	receipt, err := resolver.ResolvePromotionReceipt(ctx, FacetLatency, good.ID, model)
	require.NoError(t, err)
	require.Equal(t, Receipt{
		Reference: good.ID, Owner: "audio-tools.experiment.qualification_evidence", Facet: FacetLatency,
		ModelID: model.ID, Capability: model.Capability, Passed: true,
	}, receipt)

	tooFew := persistLatencyReceipt(t, ctx, repo, model, 29, true)
	_, err = resolver.ResolvePromotionReceipt(ctx, FacetLatency, tooFew.ID, model)
	require.ErrorContains(t, err, "identity-matched realtime interactive-latency")

	failed := persistLatencyReceipt(t, ctx, repo, model, 30, false)
	_, err = resolver.ResolvePromotionReceipt(ctx, FacetLatency, failed.ID, model)
	require.ErrorContains(t, err, "outcome is failed")
}

func TestMemoryResolverAcceptsReviewedCanonicalObservation(t *testing.T) {
	ctx := context.Background()
	repo := testRepo(t)
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("sherpa-zipformer-en-2023-06-26")
	require.True(t, ok)
	receiptRow := persistMemoryReceipt(t, ctx, repo, model, nil)
	observations := ExperimentResolver{Store: repo, Catalog: catalog}
	_, err := observations.ResolvePromotionReceipt(ctx, FacetMemory, receiptRow.ID, model)
	require.ErrorContains(t, err, "does not own")
	resolver := MemoryResolver{Catalog: catalog, Register: memoryReviewFixture(t, receiptRow), Platform: memoryLinuxCPU}
	got, err := resolver.ResolvePromotionReceipt(ctx, FacetMemory, receiptRow.ID, model)
	require.NoError(t, err)
	require.Equal(t, Receipt{
		Reference: receiptRow.ID, Owner: modelMemoryReviewOwner, Facet: FacetMemory,
		ModelID: model.ID, Capability: model.Capability, Passed: true,
	}, got)
}

func TestMemoryResolverUsesCanonicalIDWhenRuntimeModelIDIsOmitted(t *testing.T) {
	ctx := context.Background()
	repo := testRepo(t)
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("whisper-small")
	require.True(t, ok)
	require.Empty(t, model.RuntimeModelID, "fixture exercises the registry's direct model-ID fallback")
	row := persistMemoryReceipt(t, ctx, repo, model, nil)
	resolver := MemoryResolver{Catalog: catalog, Register: memoryReviewFixture(t, row), Platform: memoryLinuxCPU}
	got, err := resolver.ResolvePromotionReceipt(ctx, FacetMemory, row.ID, model)
	require.NoError(t, err)
	require.Equal(t, model.ID, got.ModelID)
	require.Equal(t, modelcatalog.CapabilitySTT, got.Capability)
}

func TestMemoryResolverRejectsInvalidModelMemoryEvidence(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*modelcatalog.Model, map[string]any, *experiment.QualificationEvidence)
		want   string
	}{
		{name: "missing peak", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			delete(machine["execution"].(map[string]any), "peak_memory_bytes")
		}, want: "positive budget and measured peak"},
		{name: "zero peak", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["execution"].(map[string]any)["peak_memory_bytes"] = 0
		}, want: "positive budget and measured peak"},
		{name: "budget exceeded", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["execution"].(map[string]any)["peak_memory_bytes"] = int64(3 * 1024 * 1024 * 1024)
		}, want: "in-budget measured peak"},
		{name: "wrong model", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["provider_cell"].(map[string]any)["model_id"] = "other-model"
		}, want: "provider_cell identity"},
		{name: "wrong engine", mutate: func(_ *modelcatalog.Model, machine map[string]any, row *experiment.QualificationEvidence) {
			machine["provider_cell"].(map[string]any)["engine_id"] = "unknown-engine"
			row.EngineID = "unknown-engine"
		}, want: "not declared"},
		{name: "wrong runtime", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["model"].(map[string]any)["runtime"] = "other-runtime"
		}, want: "runtime, composition, or artifact identity"},
		{name: "wrong runtime model id", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["model"].(map[string]any)["runtime_model_id"] = "other-runtime-model"
		}, want: "runtime, composition, or artifact identity"},
		{name: "missing runtime model id", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			delete(machine["model"].(map[string]any), "runtime_model_id")
		}, want: "requires runtime, runtime_model_id"},
		{name: "wrong artifact", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["model"].(map[string]any)["artifact_name"] = "other-artifact"
		}, want: "runtime, composition, or artifact identity"},
		{name: "wrong canonical ram budget", mutate: func(m *modelcatalog.Model, _ map[string]any, _ *experiment.QualificationEvidence) {
			m.Hardware.MinRAMGB++
		}, want: "requested model declaration does not match the canonical model catalog"},
		{name: "missing measurement integrity verdict", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			delete(machine["acceptance"].(map[string]any)["memory-budget"].(map[string]any), "measurement_integrity_passed")
		}, want: "passing integrity acceptance"},
		{name: "failed native inference", mutate: func(_ *modelcatalog.Model, machine map[string]any, _ *experiment.QualificationEvidence) {
			machine["execution"].(map[string]any)["inference_passed"] = false
		}, want: "requires completed inference"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := testRepo(t)
			catalog := modelcatalog.Default()
			model, ok := catalog.ByID("sherpa-zipformer-en-2023-06-26")
			require.True(t, ok)
			var machine map[string]any
			require.NoError(t, json.Unmarshal([]byte(memoryMachineJSON(model)), &machine))
			row := experiment.QualificationEvidence{ID: "memory-test", EngineID: model.EngineIDs[0], ModelID: model.ID, Strategy: "streaming", Kind: "model_memory", Passed: true, ArtifactRef: "audio-tools:model-memory:test"}
			tc.mutate(&model, machine, &row)
			encoded, err := json.Marshal(machine)
			require.NoError(t, err)
			row.MachineJSON = encoded
			row, err = repo.CreateQualificationEvidence(ctx, row)
			require.NoError(t, err)
			resolver := MemoryResolver{Catalog: catalog, Register: memoryReviewFixture(t, row), Platform: memoryLinuxCPU}
			_, err = resolver.ResolvePromotionReceipt(ctx, FacetMemory, row.ID, model)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func persistMemoryReceipt(t *testing.T, ctx context.Context, repo experiment.Repository, model modelcatalog.Model, mutate func(map[string]any)) experiment.QualificationEvidence {
	t.Helper()
	var machine map[string]any
	require.NoError(t, json.Unmarshal([]byte(memoryMachineJSON(model)), &machine))
	if mutate != nil {
		mutate(machine)
	}
	encoded, err := json.Marshal(machine)
	require.NoError(t, err)
	row, err := repo.CreateQualificationEvidence(ctx, experiment.QualificationEvidence{
		EngineID: model.EngineIDs[0], ModelID: model.ID, Strategy: "streaming", PolicyProfile: "model-memory-v1", Kind: "model_memory",
		Passed: true, ArtifactRef: "audio-tools:model-memory:run-1", MachineJSON: encoded,
	})
	require.NoError(t, err)
	return row
}

func memoryMachineJSON(model modelcatalog.Model) string {
	runtimeModelID := model.RuntimeModelID
	if runtimeModelID == "" {
		runtimeModelID = model.ID
	}
	return fmt.Sprintf(`{"schema_version":1,"provider_cell":{"engine_id":%q,"model_id":%q,"capability":%q,"strategy":"streaming"},"model":{"runtime":%q,"runtime_model_id":%q,"artifact_resource":%q,"artifact_name":%q,"artifact_sha256":"%s","runtime_sha256":"%s"},"execution":{"lane":"cpu","os":"linux","arch":"amd64","accelerator":"none","memory_budget_bytes":%d,"peak_memory_bytes":123456789,"peak_memory_source":"cgroup-v2-memory.peak","inference_passed":true},"acceptance":{"memory-budget":{"in_band":true,"measured":true,"measurement_integrity_passed":true}}}`,
		model.EngineIDs[0], model.ID, model.Capability, model.Runtime, runtimeModelID, model.Artifact.Resource, model.Artifact.Name,
		strings.Repeat("a", 64), strings.Repeat("b", 64), int64(model.Hardware.MinRAMGB)*1024*1024*1024)
}

func persistLatencyReceipt(t *testing.T, ctx context.Context, repo experiment.Repository, model modelcatalog.Model, attempts int, claimPass bool) experiment.QualificationEvidence {
	t.Helper()
	machine := latencyMachineJSON(t, model, attempts, claimPass)
	evidence, err := repo.CreateQualificationEvidence(ctx, experiment.QualificationEvidence{
		EngineID: model.EngineIDs[0], ModelID: model.ID, Strategy: "passthrough", PolicyProfile: "dictation",
		Kind: "browser_product_path", Passed: claimPass, ArtifactRef: "device-control:run-123", MachineJSON: machine,
	})
	require.NoError(t, err)
	return evidence
}

func TestPromotionVerificationReportsUnownedDimensionsAsBlockers(t *testing.T) {
	ctx := context.Background()
	repo := testRepo(t)
	catalog := modelcatalog.Default()
	model, ok := catalog.ByID("whisper-small")
	require.True(t, ok)
	receipt := persistQualityReceipt(t, ctx, repo, model, intcorpus.RequiredQualityClips)
	model.Promotion = modelcatalog.PromotionEvidence{
		CorpusQuality: modelcatalog.EvidenceFacet{Status: "qualified", Ref: receipt.ID},
		Latency:       modelcatalog.EvidenceFacet{Status: "qualified", Ref: "latency-not-real"},
		Memory:        modelcatalog.EvidenceFacet{Status: "qualified", Ref: "memory-not-real"},
		Platform:      modelcatalog.EvidenceFacet{Status: "qualified", Ref: "platform-not-real"},
		License:       modelcatalog.EvidenceFacet{Status: "qualified", Ref: "license-not-real"},
	}

	result := Verify(ctx, model, map[string]Resolver{
		FacetCorpusQuality: ExperimentResolver{Store: repo, Catalog: catalog},
	})
	require.False(t, result.Qualified)
	require.False(t, model.DefaultEligible(), "unowned facets keep a declaration ineligible for default selection")
	require.Equal(t, []string{FacetCorpusQuality}, result.VerifiedFacets)
	require.Len(t, result.Blockers, 4)
	require.False(t, result.VerifiedFor(model))
	require.Contains(t, result.Blockers[0], "latency has no integrated receipt owner")
	require.Contains(t, result.Blockers[1], "memory has no integrated receipt owner")
	require.Contains(t, result.Blockers[2], "platform has no integrated receipt owner")
	require.Contains(t, result.Blockers[3], "license has no integrated receipt owner")
}

func TestProductionReceiptOwnersMatchExistingDurableSources(t *testing.T) {
	for _, facet := range []string{FacetCorpusQuality, FacetLatency} {
		owner, ok := ownerForFacet(facet)
		require.True(t, ok, "expected the persisted experiment owner for %s", facet)
		require.Equal(t, "audio-tools.experiment.qualification_evidence", owner)
	}
	owner, ok := ownerForFacet(FacetMemory)
	require.True(t, ok)
	require.Equal(t, modelMemoryReviewOwner, owner)
	owner, ok = ownerForFacet(FacetPlatform)
	require.True(t, ok)
	require.Equal(t, platformReceiptOwner, owner)
	owner, ok = ownerForFacet(FacetLicense)
	require.False(t, ok, "license has no model-promotion receipt owner")
	require.Empty(t, owner)
}

type passingResolver struct{}

func (passingResolver) ResolvePromotionReceipt(_ context.Context, facet, reference string, model modelcatalog.Model) (Receipt, error) {
	owner := "fixture." + facet
	return Receipt{Reference: reference, Owner: owner, Facet: facet, ModelID: model.ID, Capability: model.Capability, Passed: true}, nil
}

func TestVerifiedPromotionResultBridgesIntoCatalogSelection(t *testing.T) {
	// This declaration is intentionally independent of production model IDs,
	// providers, engines, and adapters. A newly declared model should qualify
	// through the same catalog and promotion joins without a model-specific
	// branch or a production catalog edit.
	model := modelcatalog.Model{
		ID: "fixture-new-stt-model", Name: "Synthetic streaming candidate",
		ProviderIDs: []string{"fixture-provider"}, EngineIDs: []string{"fixture-stream-engine"},
		Capability: modelcatalog.CapabilitySTT, Runtime: "fixture-runtime", RuntimeModelID: "fixture-runtime-model",
		Languages: []string{"en"}, Params: "1.7B", License: "fixture-license",
		Commercial: modelcatalog.CommercialYes, Readiness: modelcatalog.ReadinessCandidate,
		AllowDefault: true, Roles: []string{"default"}, Hardware: modelcatalog.Hardware{CPUCapable: true},
	}
	model.Promotion.CorpusQuality = modelcatalog.EvidenceFacet{Status: "qualified", Ref: "corpus-owner-ref"}
	model.Promotion.Latency = modelcatalog.EvidenceFacet{Status: "qualified", Ref: "latency-owner-ref"}
	model.Promotion.Memory = modelcatalog.EvidenceFacet{Status: "qualified", Ref: "memory-owner-ref"}
	model.Promotion.Platform = modelcatalog.EvidenceFacet{Status: "qualified", Ref: "platform-owner-ref"}
	model.Promotion.License = modelcatalog.EvidenceFacet{Status: "qualified", Ref: "license-owner-ref"}
	catalog := modelcatalog.New(modelcatalog.Seed{KnownProviderIDs: []string{"fixture-provider"}, Models: []modelcatalog.Model{model}})
	resolved, ok := catalog.ByID("fixture-new-stt-model")
	require.True(t, ok)
	require.Equal(t, "fixture-runtime-model", resolved.RuntimeModelID)
	require.Equal(t, "fixture-new-stt-model", catalog.ByProvider("fixture-provider")[0].ID)
	require.Equal(t, "fixture-new-stt-model", catalog.ByEngine("fixture-stream-engine")[0].ID)
	owners := map[string]string{
		FacetCorpusQuality: "fixture." + FacetCorpusQuality, FacetLatency: "fixture." + FacetLatency, FacetMemory: "fixture." + FacetMemory,
		FacetPlatform: "fixture.platform", FacetLicense: "fixture.license",
	}
	resolvers := map[string]Resolver{}
	for facet := range owners {
		resolvers[facet] = passingResolver{}
	}
	result := verifyWithOwners(context.Background(), resolved, resolvers, owners)
	require.True(t, result.Qualified)
	require.True(t, result.VerifiedFor(resolved))
	changedReceipt := resolved
	changedReceipt.Promotion.Latency.Ref = "different-receipt"
	require.False(t, result.VerifiedFor(changedReceipt))
	changedAdapter := resolved
	changedAdapter.EngineIDs = append([]string(nil), resolved.EngineIDs...)
	changedAdapter.EngineIDs[0] = "different-engine"
	require.False(t, result.VerifiedFor(changedAdapter))
	selected, err := catalog.DefaultForVerified(resolved.Capability, "en", modelcatalog.Platform{}, result.VerifiedFor)
	require.NoError(t, err)
	require.Equal(t, resolved.ID, selected.ID)

	fabricated := Result{
		ModelID: resolved.ID, Capability: resolved.Capability, Qualified: true,
		VerifiedFacets: append([]string(nil), requiredFacets...),
	}
	selected, err = catalog.DefaultForVerified(model.Capability, "en", modelcatalog.Platform{}, fabricated.VerifiedFor)
	require.ErrorIs(t, err, modelcatalog.ErrNoEligibleModel)
	require.Empty(t, selected.ID)
}

func testRepo(t *testing.T) experiment.Repository {
	t.Helper()
	db := apiTestDB.NewSQLite(t)
	require.NoError(t, apiDatabase.EnsureSchemas(context.Background(), db,
		apiDatabase.SchemaProviderFunc(database.SystemSchema),
		apiDatabase.SchemaProviderFunc(experiment.Schema),
		apiDatabase.SchemaProviderFunc(trustfloor.Schema),
	))
	return experiment.NewSQLiteRepository(db, scheduletest.New(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)))
}

func persistQualityReceipt(t *testing.T, ctx context.Context, repo experiment.Repository, model modelcatalog.Model, clipCount int) experiment.QualificationEvidence {
	t.Helper()
	clips := make([]intcorpus.Clip, 0, clipCount*3)
	results := make([]inteval.ClipResult, 0, clipCount*3)
	accents := []string{"uk", "us", "south_african"}
	for i := 0; i < clipCount; i++ {
		sourceID := fmt.Sprintf("source-%d", i)
		accent := accents[i%len(accents)]
		speaker := fmt.Sprintf("speaker-%s-%d", accent, (i/len(accents))%intcorpus.RequiredAccentSpeakers)
		text := strings.Repeat("one two three four five six seven eight nine ten ", 5)
		for _, condition := range []struct {
			name string
			snr  float64
		}{{"clean", 0}, {"noisy-20", 20}, {"noisy-10", 10}} {
			noise := intcorpus.NoiseClean
			if condition.snr > 0 {
				noise = intcorpus.NoiseNoisy
			}
			clipID := fmt.Sprintf("%s-%s", sourceID, condition.name)
			clips = append(clips, intcorpus.Clip{
				ID: clipID, SourceID: sourceID, AccentGroup: accent, ReferenceText: text, CorpusRevision: "voice-pilot-en-v1",
				LicenseReference: "license-ref", SpeakerPseudonym: speaker,
				Split: intcorpus.SplitHeldOut, NoiseCondition: noise, SNRDB: condition.snr,
				Tags:    []string{"accent_" + accent},
				BlobKey: "fixture/" + clipID, ContentSHA256: intcorpus.ReferenceDigest("synthetic audio " + clipID),
				ReferenceReview: &intcorpus.ReferenceReview{
					Reviewer: "fixture-auditor", Protocol: "listen-and-correct-v1",
					ReviewedAt: "2026-06-29T12:00:00Z", ReferenceSHA256: intcorpus.ReferenceDigest(text),
				},
			})
			results = append(results, inteval.ClipResult{ClipID: clipID, Reference: text, Hypothesis: text, WER: inteval.WERResult{RefWords: len(strings.Fields(text))}})
		}
	}
	report := inteval.EvalReport{QualityMeasured: true, PerStrategy: []inteval.StrategyReport{{
		Strategy: sttchain.StrategyVADSegment, EngineID: model.EngineIDs[0], ModelID: model.ID,
		PolicyProfile: "default", ReplayLane: "batch", PerClip: results,
		Safety: inteval.SafetyGateReport{
			Passed: true, RetractionFree: true, DroppedSpanFree: true,
			DroppedSpanThresholdWords: inteval.DefaultDroppedSpanThresholdWords,
		},
	}}}
	expectedClipIDs := make([]string, 0, len(clips))
	for _, clip := range clips {
		expectedClipIDs = append(expectedClipIDs, clip.ID)
	}
	evidence := expreport.QualityEvidenceForReport(corpustest.ReviewedClips(t, clips), report, experimentFixtureBuild, expectedClipIDs)
	require.Len(t, evidence, 1)
	if clipCount >= intcorpus.RequiredQualityClips {
		require.True(t, evidence[0].Passed, string(evidence[0].MachineJSON))
	} else {
		require.False(t, evidence[0].Passed)
	}
	var machine map[string]any
	require.NoError(t, json.Unmarshal(evidence[0].MachineJSON, &machine))
	evidence[0].ArtifactRef = "experiment:fixture-report"
	returned, err := repo.CreateQualificationEvidence(ctx, evidence[0])
	require.NoError(t, err)
	require.NotEmpty(t, returned.ID)
	return returned
}
