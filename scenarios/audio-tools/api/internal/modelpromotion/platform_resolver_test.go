package modelpromotion

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"audio-tools/internal/modelcatalog"
)

func TestCompiledQualificationRegisterDoesNotUseRuntimeDirectories(t *testing.T) {
	root := t.TempDir()
	coverage := filepath.Join(root, "coverage")
	if err := os.Mkdir(coverage, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"device-qualification-matrix.json", "device-qualification-receipts.json", modelMemoryReviewFile, experimentReviewFile} {
		if err := os.WriteFile(filepath.Join(coverage, name), []byte(`{"external_fixture":true}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"VROOLI_SCENARIO_DIR", "BUNDLE_ROOT", "APP_DATA_DIR"} {
		t.Setenv(key, root)
	}
	for _, name := range []string{"device-qualification-matrix.json", "device-qualification-receipts.json", modelMemoryReviewFile, experimentReviewFile} {
		var record struct {
			SchemaVersion int `json:"schema_version"`
		}
		if err := readRegisterFile(ScenarioQualificationRegisterFS(), name, &record); err != nil || record.SchemaVersion != 1 {
			t.Fatalf("compiled register %s version=%d, err=%v", name, record.SchemaVersion, err)
		}
	}
}

func TestPlatformPromotionUsesReviewedDeviceMatrix(t *testing.T) {
	const profile = "D2-linux-chromium-constrained"
	const cell = profile + "/whisper-small-batch-stt"
	const matrixFile = "device-qualification-matrix.json"
	const registerFile = "device-qualification-receipts.json"
	declaration, err := fs.ReadFile(ScenarioQualificationRegisterFS(), matrixFile)
	if err != nil {
		t.Fatal(err)
	}

	model, ok := modelcatalog.Default().ByID("whisper-small")
	if !ok {
		t.Fatal("canonical Whisper Small model is missing")
	}
	model.Promotion.Platform = modelcatalog.EvidenceFacet{Status: "qualified", Ref: cell}
	const gib = 1 << 30
	platform := modelcatalog.Platform{OS: "linux", Arch: "amd64", RAMGB: 4, CPULimit: 2}
	// Hypothetical operator-reviewed provenance. The test exercises the issuer
	// and join in a temporary register without modifying the physical matrix.
	row := matrixReceipt{
		CellID: cell, ExecutionMode: "physical_device", Outcome: "passed", ProductState: "passed",
		ObservedAt: "2026-11-24T11:12:13Z", ProductPath: "audio-tools/browser/dictation",
		Device: "Qualification laptop #42", OSVersion: "Linux 6.14.0", Architecture: "amd64",
		CPUCount: 8, MemoryTotal: 16 * gib, Browser: "Chromium", BrowserVersion: "142.0.7444.175",
		Accelerator: "none", ResourceCPUs: 2, ResourceMemory: 4 * gib,
		Provider: "whisper-stt", EngineID: "whisper-local", EngineVersion: "1.9.2",
		ModelID: "whisper-small", ModelRevision: "commit-003174", Runtime: "whisper.cpp",
		RuntimeModelID: "whisper-small", RuntimeSHA256: strings.Repeat("11", 32),
		ModelArtifact: modelcatalog.Artifact{Resource: "whisper", Name: "small-model"},
		ModelSHA256:   strings.Repeat("22", 32), ArtifactRef: "reviewed:device/laptop42/audio-tools/run005",
		ArtifactSHA256: strings.Repeat("33", 32),
	}
	tests := []struct {
		name string
		edit func(*matrixReceipt, *modelcatalog.Platform, *modelcatalog.Model, *PlatformResolver)
		want string
	}{
		{name: "reviewed matching receipt"},
		{name: "different platform", edit: func(_ *matrixReceipt, p *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			p.OS, p.Arch = "darwin", "arm64"
		}, want: "OS, architecture, and browser"},
		{name: "different browser", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.Browser = "Firefox"
		}, want: "OS, architecture, and browser"},
		{name: "different resource envelope", edit: func(_ *matrixReceipt, p *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			p.RAMGB = 3
		}, want: "accelerator or resource limits"},
		{name: "wrong model reuses claim", edit: func(_ *matrixReceipt, _ *modelcatalog.Platform, m *modelcatalog.Model, _ *PlatformResolver) {
			m.ID = "whisper-small-q5-1"
		}, want: "provider, engine, model, runtime, and artifact"},
		{name: "wrong runtime for same model", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.Runtime = "hosted-whisper"
		}, want: "provider, engine, model, runtime, and artifact"},
		{name: "wrong requested engine", edit: func(_ *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, resolver *PlatformResolver) {
			resolver.EngineID = "sherpa-local"
		}, want: "provider, engine, model, runtime, and artifact"},
		{name: "browser fixture claims passed", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.ExecutionMode = "virtual_fixture"
		}, want: "passing physical-device product path"},
		{name: "missing execution mode", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.ExecutionMode = ""
		}, want: "passing physical-device product path"},
		{name: "placeholder identity", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.Device = "tbd"
		}, want: "concrete product-path and runtime provenance"},
		{name: "unversioned runtime", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.RuntimeSHA256 = "unknown"
		}, want: "pinned artifact digests"},
		{name: "non-product outcome", edit: func(r *matrixReceipt, _ *modelcatalog.Platform, _ *modelcatalog.Model, _ *PlatformResolver) {
			r.ProductState = "failed"
		}, want: "passing physical-device product path"},
	}
	assertResult := func(t *testing.T, model modelcatalog.Model, resolver PlatformResolver, want string) {
		t.Helper()
		result := Verify(context.Background(), model, map[string]Resolver{FacetPlatform: resolver})
		verified := slices.Contains(result.VerifiedFacets, FacetPlatform)
		if result.Qualified || verified != (want == "") || (want != "" && !strings.Contains(strings.Join(result.Blockers, "\n"), want)) {
			t.Fatalf("Verify() = %+v, want expected platform result %q", result, want)
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row, platform, model := row, platform, model
			resolver := PlatformResolver{EngineID: "whisper-local"}
			if tt.edit != nil {
				tt.edit(&row, &platform, &model, &resolver)
			}
			resolver.Platform = platform
			data, err := json.Marshal(map[string]any{"schema_version": 1, "receipts": []matrixReceipt{row}})
			if err != nil {
				t.Fatal(err)
			}
			resolver.Register = fstest.MapFS{matrixFile: {Data: declaration}, registerFile: {Data: data}}
			assertResult(t, model, resolver, tt.want)
		})
	}
	t.Run("current reviewed register denies the same reference", func(t *testing.T) {
		t.Setenv("VROOLI_SCENARIO_DIR", "")
		assertResult(t, model, PlatformResolver{Register: ScenarioQualificationRegisterFS(), Platform: platform, EngineID: "whisper-local"}, "entry is missing")
	})
}
