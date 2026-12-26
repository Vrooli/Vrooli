package shortlist

import (
	. "audio-tools/internal/catalog"
	"slices"
	"strings"
	"testing"
)

func TestShortlistGatesAndOrdersCatalogModels(t *testing.T) {
	group := Comparison{Suite: "fixture", Track: "English short-form", DatasetVersion: "split-v1", ScorerVersion: "scorer-v1", MetricUnit: "WER basis points"}
	quality, worse, ceiling := uint64(700), uint64(850), uint64(800)
	receipt := func(id string, bound *uint64, disk uint64) ShortlistEvidence {
		return ShortlistEvidence{ModelID: id, Comparison: group, ResultsURL: "https://example.com/results", ResultsRevision: "rev", EvaluatedVariant: id, ArtifactDigest: strings.Repeat("a", 64), UpperQualityCost: bound, PeakDiskBytes: disk}
	}
	request := ShortlistRequest{
		Capability: CapabilitySTT, Language: "en",
		Platform:   Platform{OS: "linux", Arch: "amd64", RAMGB: 32},
		Comparison: group, MaxQualityCost: &ceiling, DiskBudgetBytes: 200,
		Evidence: []ShortlistEvidence{
			receipt("whisper-small", &quality, 90),
			receipt("whisper-base", &quality, 90),
			receipt("whisper-medium", &worse, 100),
			receipt("whisper-large-v3-turbo", &quality, 80),
		},
	}
	request.Evidence[3].Comparison.Track = "multilingual"
	check := func() {
		t.Helper()
		entries, err := Rank(DefaultModels(), request, func(Model, Platform) (ArtifactFacts, error) {
			return ArtifactFacts{SHA256: strings.Repeat("a", 64)}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) < 2 || entries[0].ModelID != "whisper-base" || entries[0].Rank != 1 ||
			entries[1].ModelID != "whisper-small" || entries[1].Rank != 2 {
			t.Fatalf("unexpected ranked entries: %+v", entries)
		}
		for _, e := range entries[2:] {
			if e.Rank != 0 || e.Reason == "" {
				t.Errorf("missing exclusion: %+v", e)
			}
			if e.ModelID == "whisper-medium" && e.Reason != "quality ceiling exceeded" {
				t.Errorf("medium exclusion: %s", e.Reason)
			}
			if e.ModelID == "whisper-large-v3-turbo" && e.Reason != "benchmark group differs from the requested comparison" {
				t.Errorf("turbo exclusion: %s", e.Reason)
			}
		}
	}
	check()
	slices.Reverse(request.Evidence)
	check()
}

func TestShortlistDoesNotTransferQualityAcrossRuntimeCompositions(t *testing.T) {
	mc := DefaultModels()
	model, _ := mc.ByID("nemotron-3.5-asr-streaming-0.6b")
	if model.RuntimeCompositionSHA256 == "" {
		t.Fatal("catalog lost the registered runtime composition")
	}
	group := Comparison{Workload: WorkloadNativeStreaming, Suite: "fixture", Track: "English streaming", DatasetVersion: "split-v1", ScorerVersion: "scorer-v1", MetricUnit: "WER basis points"}
	bound := uint64(500)
	req := ShortlistRequest{
		Capability: CapabilitySTT, Language: "en",
		Platform:   Platform{OS: "linux", Arch: "amd64", RAMGB: 32},
		Comparison: group, MaxQualityCost: &bound, DiskBudgetBytes: 1_000_000_000,
		Evidence: []ShortlistEvidence{{
			ModelID: model.ID, Comparison: group, ResultsURL: "https://example.com/results",
			ResultsRevision: "rev", EvaluatedVariant: "Q8_0", UpperQualityCost: &bound,
			ArtifactDigest: strings.Repeat("a", 64), PeakDiskBytes: 741_548_352,
		}},
	}
	check := func(rank int, reason string) {
		t.Helper()
		entries, err := Rank(mc, req, func(Model, Platform) (ArtifactFacts, error) {
			return ArtifactFacts{SHA256: model.RuntimeCompositionSHA256, MinimumPeakDiskBytes: 741_613_888, NativeStreaming: true}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.ModelID == model.ID {
				if e.Rank != rank || e.Reason != reason {
					t.Fatalf("got rank %d and reason %q, want rank %d and reason %q", e.Rank, e.Reason, rank, reason)
				}
				return
			}
		}
		t.Fatal("model missing from shortlist")
	}
	check(0, "evidence artifact differs from the catalog runtime composition")
	req.Evidence[0].ArtifactDigest = model.RuntimeCompositionSHA256
	req.Evidence[0].PeakDiskBytes = 0
	check(1, "")
	req.Evidence[0].PeakDiskBytes = 1
	req.DiskBudgetBytes = 741_613_887
	check(0, "disk budget exceeded")
	req.Platform.OS = "darwin"
	req.Platform.Arch = "arm64"
	check(0, "target platform compatibility unresolved or unsupported")
}

func TestShortlistSecondaryQualityGuardRequiresEvidence(t *testing.T) {
	quality := uint64(1)
	const naturalness = "UTMOS deficit"
	entry := ShortlistEntry{Evidence: &ShortlistEvidence{UpperQualityCost: &quality}}
	request := ShortlistRequest{
		MaxQualityCost: &quality, DiskBudgetBytes: 20,
		QualityGuardCeilings: map[string]uint64{naturalness: 0},
	}
	if reason := entry.checkNumeric(10, 0, request); !strings.Contains(reason, "has no evidence") {
		t.Fatalf("missing guard was accepted: %q", reason)
	}
	entry.Evidence.GuardCosts = map[string]uint64{naturalness: 1}
	if reason := entry.checkNumeric(10, 0, request); !strings.Contains(reason, "ceiling exceeded") {
		t.Fatalf("exceeded guard was accepted: %q", reason)
	}
	entry.Evidence.GuardCosts[naturalness] = 0
	if reason := entry.checkNumeric(10, 0, request); reason != "" {
		t.Fatalf("known zero guard was not accepted: %q", reason)
	}
}

func TestShortlistOfflineBatchSeparatesTreeAndDecoderIdentity(t *testing.T) {
	model := validModel("offline-fixture", CapabilitySTT)
	model.Artifact = &Artifact{Resource: "sherpa-onnx", Name: "fixture"}
	model.BatchAdapterID = "sherpa-offline-pcm"
	model.RuntimeCompositionSHA256 = strings.Repeat("b", 64)
	mc := NewModelCatalog(fixture(model))
	tree := strings.Repeat("a", 64)
	bound := uint64(100)
	group := Comparison{Workload: WorkloadOfflineBatch, Suite: "paired", Track: "English", DatasetVersion: "fixture", ScorerVersion: "fixture", MetricUnit: "WER basis points"}
	request := ShortlistRequest{
		Capability: CapabilitySTT, Language: "en", Comparison: group,
		Platform:       Platform{OS: "linux", Arch: "amd64", RAMGB: 2},
		MaxQualityCost: &bound, DiskBudgetBytes: 200,
		Evidence: []ShortlistEvidence{{
			ModelID: model.ID, Comparison: group, ResultsURL: "https://example.com/result",
			ResultsRevision: "fixture", EvaluatedVariant: model.ID, UpperQualityCost: &bound,
			ArtifactDigest: tree, CompositionDigest: model.RuntimeCompositionSHA256, PeakDiskBytes: 100,
		}},
	}
	check := func(facts ArtifactFacts, wantRank int, wantReason string) {
		t.Helper()
		entries, err := Rank(mc, request, func(Model, Platform) (ArtifactFacts, error) { return facts, nil })
		if err != nil || len(entries) != 1 || entries[0].Rank != wantRank || entries[0].Reason != wantReason {
			t.Fatalf("got %+v, %v; want rank %d, reason %q", entries, err, wantRank, wantReason)
		}
	}
	check(ArtifactFacts{SHA256: tree, OfflineBatch: true}, 1, "")
	check(ArtifactFacts{SHA256: tree, NativeStreaming: true}, 0, "catalog artifact has no offline batch route")
	check(ArtifactFacts{SHA256: strings.Repeat("c", 64), OfflineBatch: true}, 0, "evidence artifact differs from the owner acquisition target")
	request.Evidence[0].CompositionDigest = tree
	check(ArtifactFacts{SHA256: tree, OfflineBatch: true}, 0, "evidence composition differs from the catalog offline decoder profile")
}

func fixture(models ...Model) Seed {
	return Seed{
		SchemaVersion: SupportedSchemaVersion, Generated: "fixture", Source: "fixture",
		SelectionPolicy: ModelSelectionPolicy{ReadinessRank: []string{"available"}, RoleOrder: []string{"default"}, LanguageFallback: "none"},
		Models:          models,
	}
}

func validModel(id string, capability Capability) Model {
	return Model{
		ID: id, Name: id, Capability: capability, Runtime: "whisper.cpp", Languages: []string{"en"},
		SizeMBApprox: 10, License: "MIT", Commercial: CommercialYes, LicenseNotes: "fixture licence",
		Source:    Source{URL: "https://example.test/" + id, Repo: "https://github.com/example/" + id},
		Readiness: ReadinessAvailable, Roles: []string{"quality"},
		Hardware: Hardware{CPUCapable: true, MinRAMGB: 1, OSArch: []string{"linux/amd64"}},
		Notes:    "fixture model",
	}
}
