package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"audio-tools/internal/modelcatalog"
	"github.com/vrooli/binaryfetch"
)

func TestWhisperArtifactIdentityUsesOwnerManifest(t *testing.T) {
	catalog := modelcatalog.Default()
	platform := modelcatalog.Platform{OS: "linux", Arch: "amd64"}
	small, ok := catalog.ByID("whisper-small")
	if !ok || small.Artifact == nil {
		t.Fatal("Whisper Small lost its resource artifact reference")
	}
	base, ok := catalog.ByID("whisper-base")
	if !ok || base.Artifact == nil {
		t.Fatal("Whisper Base lost its resource artifact reference")
	}
	smallDigest, err := artifactFacts("../../../../..", small, platform)
	if err != nil {
		t.Fatal(err)
	}
	baseDigest, err := artifactFacts("../../../../..", base, platform)
	if err != nil {
		t.Fatal(err)
	}
	if smallDigest.NativeStreaming || baseDigest.NativeStreaming {
		t.Fatal("batch Whisper artifacts were classified as native streaming")
	}
	if len(smallDigest.SHA256) != 64 || len(baseDigest.SHA256) != 64 || smallDigest.SHA256 == baseDigest.SHA256 {
		t.Fatalf("expected distinct SHA-256 values for Small and Base, got %q and %q", smallDigest.SHA256, baseDigest.SHA256)
	}
}

func TestKokoroRuntimeIdentityDependsOnRequestedDeviceTier(t *testing.T) {
	model, ok := modelcatalog.Default().ByID("kokoro-82m-v1.0")
	if !ok || model.Artifact == nil {
		t.Fatal("Kokoro lost its resource artifact reference")
	}
	platform := modelcatalog.Platform{OS: "linux", Arch: "amd64"}
	cpu, err := artifactFacts("../../../../..", model, platform)
	if err != nil {
		t.Fatal(err)
	}
	if cpu.RuntimeSHA256 == "" {
		t.Fatal("CPU tier should resolve a pinned runtime")
	}
	platform.Accelerated = true
	accelerated, err := artifactFacts("../../../../..", model, platform)
	if err != nil {
		t.Fatal(err)
	}
	if accelerated.RuntimeSHA256 != "" {
		t.Fatalf("accelerated tier asserted a runtime without device facts: %s", accelerated.RuntimeSHA256)
	}
}

func TestRequiredDataReservationIncludesSupportFiles(t *testing.T) {
	model, ok := modelcatalog.Default().ByID("kale-tts-1-nano")
	if !ok || model.Artifact == nil {
		t.Fatal("Kale lost its resource artifact reference")
	}
	facts, err := artifactFacts("../../../../..", model, modelcatalog.Platform{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	if facts.MinimumPeakDiskBytes == 0 || facts.RequiredDataPeakDiskBytes <= facts.MinimumPeakDiskBytes {
		t.Fatalf("reservation did not add required support files: %+v", facts)
	}
}

func TestFreshInstallReservationRequiresRuntimeDownloadIdentity(t *testing.T) {
	digest := strings.Repeat("a", 64)
	target := binaryfetch.AcquisitionTarget{
		URL: "https://example.test/runtime.tar.gz", ArtifactSHA256: digest,
		Archive: "tar.gz", Layout: "dir", BinPath: "server",
		DownloadBytes: 200, MaxExpandedBytes: 500, MaxEntries: 10,
	}
	acquisition := binaryfetch.Acquisition{Kind: "url"}
	if peak, issue := freshInstallReservation(acquisition, target, digest, 4096); peak != 0 || issue != "runtime download has no pinned checksum" {
		t.Fatalf("unpinned runtime download returned peak %d and issue %q", peak, issue)
	}
	target.SHA256 = strings.Repeat("b", 64)
	if peak, issue := freshInstallReservation(acquisition, target, digest, 4096); peak <= 4096 || issue != "" {
		t.Fatalf("pinned runtime download returned peak %d and issue %q", peak, issue)
	}
}

func TestRuntimeResolutionPreservesUnsupportedOwnerReason(t *testing.T) {
	const reason = "signed runtime publication pending"
	acquisition := binaryfetch.Acquisition{Targets: []binaryfetch.AcquisitionTarget{
		{When: map[string]string{"os": "linux", "arch": "amd64"}, Unsupported: reason},
		{ArtifactSHA256: strings.Repeat("a", 64)},
	}}
	target, err := resolveRuntimeTarget(acquisition, modelcatalog.Platform{OS: "linux", Arch: "amd64"})
	if err == nil || !strings.Contains(err.Error(), reason) || target.ArtifactSHA256 != "" {
		t.Fatalf("unsupported runtime returned %+v and %v", target, err)
	}
}

func TestRuntimeResolutionUsesFirstPossibleOwnerTarget(t *testing.T) {
	host := modelcatalog.Platform{OS: "linux", Arch: "amd64"}
	cpu := binaryfetch.AcquisitionTarget{URL: "https://example.test/cpu", When: map[string]string{
		binaryfetch.FactOperatorAccelPreference: "force_cpu",
	}}
	device := binaryfetch.AcquisitionTarget{URL: "https://example.test/device", When: map[string]string{
		"os": "linux", "accelerator": "cuda",
	}}
	for _, tc := range []struct {
		name    string
		targets []binaryfetch.AcquisitionTarget
		wantURL string
	}{
		{"known first", []binaryfetch.AcquisitionTarget{cpu, device}, cpu.URL},
		{"unknown first", []binaryfetch.AcquisitionTarget{device, cpu}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, err := resolveRuntimeTarget(binaryfetch.Acquisition{Targets: tc.targets}, host)
			if target.URL != tc.wantURL || (err == nil) != (tc.wantURL != "") {
				t.Fatalf("resolved %q with error %v, want URL %q", target.URL, err, tc.wantURL)
			}
		})
	}
}

func TestDataResolutionIgnoresIncompatibleDeviceTarget(t *testing.T) {
	platform := modelcatalog.Platform{OS: "linux", Arch: "amd64"}
	mac := binaryfetch.AcquisitionTarget{When: map[string]string{"os": "macos", "accelerator": "metal"}}
	fallback := binaryfetch.AcquisitionTarget{URL: "https://example.test/model"}
	acquisition := binaryfetch.Acquisition{Targets: []binaryfetch.AcquisitionTarget{mac, fallback}}
	got, err := resolveDataTarget(acquisition, platform)
	if err != nil || got.URL != fallback.URL {
		t.Fatalf("Linux model target = %+v, %v", got, err)
	}
	platform.OS = "macos"
	if _, err := resolveDataTarget(acquisition, platform); err == nil {
		t.Fatal("macOS resolved a fallback with unresolved accelerator facts")
	}
}

func TestFreshInstallReservationRequiresBoundedRuntimeAndData(t *testing.T) {
	catalog := modelcatalog.Default()
	for _, tc := range []struct {
		id          string
		accelerated bool
		want        uint64
	}{
		// The eager diarization GGUF is part of the resource's bounded fresh
		// install reservation alongside the streaming ASR model and runtime.
		{"nemotron-3.5-asr-streaming-0.6b", true, 1_079_393_521},
		{"kale-tts-1-nano", false, 0},
	} {
		model, ok := catalog.ByID(tc.id)
		if !ok || model.Artifact == nil {
			t.Fatalf("%s lost its resource artifact reference", tc.id)
		}
		host := modelcatalog.Platform{OS: "linux", Arch: "amd64", Accelerated: tc.accelerated}
		facts, err := artifactFacts("../../../../..", model, host)
		if err != nil || facts.RequiredDataPeakDiskBytes == 0 || facts.FreshInstallPeakDiskBytes != tc.want {
			t.Errorf("%s has unexpected staging scope: %+v, %v", tc.id, facts, err)
		}
	}
}

func TestWhisperTurboFreshCPUReservationIncludesEagerSmallModel(t *testing.T) {
	model, ok := modelcatalog.Default().ByID("whisper-large-v3-turbo")
	if !ok {
		t.Fatal("Whisper Turbo missing from catalog")
	}
	for _, tc := range []struct {
		arch, runtimeSHA string
		peak             uint64
	}{
		{"amd64", "b4e642e9672dc58d3cfcd28acdd0997c8f57bdb61b459308a1a6b88510b65a30", 2_215_387_185},
		{"arm64", "8a970c63a3b630fdb642cec7364517f42fc07aa0cd50c30e5f4aa519caae3811", 2_158_828_818},
	} {
		t.Run(tc.arch, func(t *testing.T) {
			facts, err := artifactFacts("../../../../..", model, modelcatalog.Platform{OS: "linux", Arch: tc.arch})
			if err != nil || facts.FreshInstallIssue != "" || facts.RequiredDataPeakDiskBytes != 2_112_288_314 ||
				facts.RuntimeSHA256 != tc.runtimeSHA || facts.FreshInstallPeakDiskBytes != tc.peak {
				t.Fatalf("Whisper Turbo CPU acquisition facts: %+v, %v", facts, err)
			}
		})
	}
}

func TestRequiredDataReservationIncludesBoundedOnDemandArchive(t *testing.T) {
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	target := binaryfetch.AcquisitionTarget{
		URL: "https://example.test/model.tar.bz2", SHA256: digest, ArtifactSHA256: digest,
		Archive: "tar.bz2", Layout: "dir", BinPath: "model.onnx",
		DownloadBytes: 200, MaxExpandedBytes: 500, MaxEntries: 10,
	}
	declaration := dataArtifactTarget{Group: "chosen", AcquisitionMode: "on-demand", Acquisition: binaryfetch.Acquisition{
		Kind: "url", Targets: []binaryfetch.AcquisitionTarget{target},
	}}
	host := modelcatalog.Platform{OS: "linux", Arch: "amd64"}
	const want = 200 + 500 + 10*(8<<10) + binaryfetch.ManagedDataFileOverhead
	if got := requiredDataReservation([]dataArtifactTarget{declaration}, "chosen", host); got != want {
		t.Fatalf("archived data reservation = %d, want %d", got, want)
	}
	declaration.Acquisition.Targets[0].ArtifactSHA256 = ""
	if got := requiredDataReservation([]dataArtifactTarget{declaration}, "chosen", host); got != 0 {
		t.Fatalf("archive without a tree digest had reservation %d", got)
	}
}

func TestArchivedModelShortlistBindsExtractedIdentity(t *testing.T) {
	const id = "kokoro-82m-v1.0-sherpa-int8"
	archiveDigest := strings.Repeat("a", 64)
	treeDigest := strings.Repeat("b", 64)
	runtimeDigest := strings.Repeat("c", 64)
	root := t.TempDir()
	owner := filepath.Join(root, "resources", "sherpa-onnx")
	if err := os.MkdirAll(owner, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"name": "sherpa-onnx",
		"managed_service": map[string]any{
			"acquisition": binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
				URL: "https://example.test/runtime.tar.gz", SHA256: runtimeDigest, ArtifactSHA256: runtimeDigest,
				Archive: "tar.gz", Layout: "dir", BinPath: "server", DownloadBytes: 200, MaxExpandedBytes: 500, MaxEntries: 10,
			}}},
			"data_artifacts": []dataArtifactTarget{{
				Name: "kokoro-multi-lang-v1-0", Group: "chosen", AcquisitionMode: "on-demand",
				Acquisition: binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
					URL: "https://example.test/model.tar.bz2", SHA256: archiveDigest, ArtifactSHA256: treeDigest,
					Archive: "tar.bz2", Layout: "dir", BinPath: "model.int8.onnx", DownloadBytes: 200, MaxExpandedBytes: 500, MaxEntries: 10,
				}}},
			}},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(owner, "resource.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	group := modelcatalog.Comparison{Suite: "fixture", Track: "English", DatasetVersion: "fixed", ScorerVersion: "fixed", MetricUnit: "WER basis points"}
	quality := uint64(500)
	req := modelcatalog.ShortlistRequest{
		Capability: modelcatalog.CapabilityTTS, Language: "en",
		Platform:   modelcatalog.Platform{OS: "linux", Arch: "amd64", RAMGB: 32},
		Comparison: group, MaxQualityCost: &quality, DiskBudgetBytes: 2 << 20,
		DiskScope: modelcatalog.DiskScopeFreshInstall, RequireRuntimeIdentity: true,
		Evidence: []modelcatalog.ShortlistEvidence{{
			ModelID: id, Comparison: group, ResultsURL: "https://example.test/results", ResultsRevision: "rev",
			EvaluatedVariant: id, ArtifactDigest: treeDigest, RuntimeDigest: runtimeDigest, UpperQualityCost: &quality,
		}},
	}
	check := func(want string) {
		t.Helper()
		entries, err := modelcatalog.Default().Shortlist(req, func(model modelcatalog.Model, host modelcatalog.Platform) (modelcatalog.ArtifactFacts, error) {
			return artifactFacts(root, model, host)
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.ModelID == id {
				if entry.Reason != want || (want == "" && entry.Rank != 1) {
					t.Fatalf("unexpected entry: %+v", entry)
				}
				return
			}
		}
		t.Fatal("missing archive-backed candidate")
	}
	check("")
	req.Evidence[0].ArtifactDigest = archiveDigest
	check("evidence artifact differs from the owner acquisition target")
}

func TestSelectedDataGroupReservationIncludesTokenizer(t *testing.T) {
	const group = "offline-ctc"
	fixture := func(name string, wire, expanded int64) dataArtifactTarget {
		return dataArtifactTarget{
			Name: name, Group: group, AcquisitionMode: "on-demand",
			Acquisition: binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
				URL: "https://example.com/" + name, SHA256: strings.Repeat("a", 64),
				ArtifactSHA256: strings.Repeat("b", 64), Layout: "file", Archive: binaryfetch.SingleZstdFile,
				DownloadBytes: wire, MaxExpandedBytes: expanded, MaxEntries: 1,
			}}},
		}
	}
	artifacts := []dataArtifactTarget{fixture("graph", 100496549, 132265632), fixture("tokens", 5043, 9953)}
	platform := modelcatalog.Platform{OS: "linux", Arch: "amd64"}
	bytes, err := selectedDataGroupReservation(artifacts, group, platform)
	if err != nil || bytes != 232924633 {
		t.Fatalf("multi-file bound = %d, %v; want 232924633 bytes", bytes, err)
	}
	artifacts[1].Acquisition.Targets[0].DownloadBytes = 0
	if bytes, err := selectedDataGroupReservation(artifacts, group, platform); err == nil || bytes != 0 {
		t.Fatalf("unbounded tokenizer was accepted: %d, %v", bytes, err)
	}
}
