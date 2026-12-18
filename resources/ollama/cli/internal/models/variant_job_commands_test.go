package models

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/variantjobs"
)

func TestReadVariantPlanAcceptsFullyPinnedPlan(t *testing.T) {
	const (
		base = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		alt  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		cfg  = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		rev  = "8d4744f9e13072f4920c326350fa81eedb74eae9"
	)
	stage := t.TempDir()
	plan := variantjobs.Plan{
		Schema: variantjobs.ManifestSchema, JobID: "parser-fixture", Role: "code.local", ExperimentID: "export-check", ArmID: "q4", BaseModelID: "owner/model",
		Base:              variantjobs.ArtifactPin{Source: "owner/model", Revision: rev, Format: "safetensors", Architecture: "SmallTextForCausalLM", Files: []variantjobs.FilePin{{Path: "model.safetensors", SHA256: base, Bytes: 100}}},
		BaseRuntimeDigest: base, BaseRuntimeBuildInputSHA: base, BaseRuntimeArtifactSHA: alt, BaseRuntimeArtifactBytes: 100, BaseRuntimeModelID: "base-model", VariantModelID: "candidate-model", ArtifactPath: filepath.Join(stage, "output.gguf"),
		BaseRuntimeBuildReceiptRef: "/evidence/base-build.json", BaseRuntimeBuildReceiptSHA: cfg, BaseRuntimeImportReceiptRef: "/evidence/base-import.json", BaseRuntimeImportReceiptSHA: alt, BaseRuntimeIdentityRef: "/evidence/base-identity.json", BaseRuntimeIdentitySHA: cfg,
		Tokenizer:     variantjobs.BundlePin{Source: "owner/model", Revision: rev, Files: []variantjobs.FilePin{{Path: "tokenizer.json", SHA256: alt, Bytes: 10}}},
		ChatTemplate:  variantjobs.BundlePin{Source: "owner/model", Revision: rev, Files: []variantjobs.FilePin{{Path: "chat-template.jinja", SHA256: cfg, Bytes: 20}}},
		Dataset:       variantjobs.DatasetPin{ID: "frozen-suite", Revision: rev, ManifestSHA256: alt, Split: "train", RightsRef: "/evidence/dataset-rights.json", RightsSHA256: cfg},
		Engine:        variantjobs.ToolPin{Name: "transform-engine", Revision: rev, BinarySHA256: base},
		Runtimes:      []variantjobs.RuntimePin{{Name: "llama-cpp-server", Revision: rev, BinarySHA256: cfg, Format: "gguf", ModelDigestKind: "artifact_sha256"}},
		Steps:         []variantjobs.Step{{ID: "export", Operation: "export", Tool: variantjobs.ToolPin{Name: "converter", Revision: rev, BinarySHA256: alt}, InputSHA256: []string{base}, ConfigSHA256: cfg, OutputFormat: "gguf"}},
		Evaluation:    variantjobs.EvaluationPin{SuiteID: "coding-suite", SuiteRevision: rev, CaseManifestSHA: alt, Split: "heldout", GraderRevision: rev},
		BaseRightsRef: "/evidence/base-rights.json", BaseRightsSHA: alt, RightsRef: "/evidence/rights.json", RightsRefSHA: cfg, DiskPaths: []variantjobs.DiskPath{{Path: stage, Role: "staging", PeakBytes: 1024}}, RAMPeakBytes: 2048,
	}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readVariantPlan(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.JobID != plan.JobID {
		t.Fatalf("got job %q, want %q", got.JobID, plan.JobID)
	}
}

func TestVariantJobRunFailsClosedBeforeOpeningStoreWithoutLM7Authority(t *testing.T) {
	h := &Handlers{Stdout: io.Discard, Stderr: io.Discard}
	err := h.VariantJobs([]string{"run", "fixture-job"})
	if !errors.Is(err, variantjobs.ErrLM7StageAuthorityUnavailable) {
		t.Fatalf("run error = %v, want unavailable supported LM7 receipt/API", err)
	}
}

func TestDefaultVariantJobRunChecksLM7BeforeOpeningStoreOrCapacity(t *testing.T) {
	err := Default().VariantJobs([]string{"run", "fixture-job"})
	if !errors.Is(err, variantjobs.ErrLM7StageAuthorityUnavailable) {
		t.Fatalf("default run error = %v, want unavailable LM7 authority", err)
	}
}

func TestVariantJobCreateFailsClosedWithoutManagedQuantizerReceipt(t *testing.T) {
	const (
		base = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		alt  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		cfg  = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		rev  = "8d4744f9e13072f4920c326350fa81eedb74eae9"
	)
	stage := t.TempDir()
	plan := variantjobs.Plan{
		Schema: variantjobs.ManifestSchema, JobID: "quantize-no-owner-fixture", Role: "code.local", ExperimentID: "q4-q5", ArmID: "q4", BaseModelID: "Qwen/Qwen3-1.7B",
		Base:              variantjobs.ArtifactPin{Source: "Qwen/Qwen3-1.7B", Revision: rev, Format: "gguf", Files: []variantjobs.FilePin{{Path: "base.gguf", SHA256: base, Bytes: 100}}},
		BaseRuntimeDigest: base, BaseRuntimeBuildInputSHA: base, BaseRuntimeArtifactSHA: alt, BaseRuntimeArtifactBytes: 100, BaseRuntimeModelID: "base", VariantModelID: "candidate", ArtifactPath: filepath.Join(stage, "q4.gguf"),
		BaseRuntimeBuildReceiptRef: "/base/build.json", BaseRuntimeBuildReceiptSHA: cfg, BaseRuntimeImportReceiptRef: "/base/import.json", BaseRuntimeImportReceiptSHA: alt, BaseRuntimeIdentityRef: "/base/identity.json", BaseRuntimeIdentitySHA: cfg,
		Tokenizer:    variantjobs.BundlePin{Source: "Qwen/Qwen3-1.7B", Revision: rev, Files: []variantjobs.FilePin{{Path: "tokenizer.json", SHA256: alt, Bytes: 10}}},
		ChatTemplate: variantjobs.BundlePin{Source: "Qwen/Qwen3-1.7B", Revision: rev, Files: []variantjobs.FilePin{{Path: "template.jinja", SHA256: cfg, Bytes: 10}}},
		Dataset:      variantjobs.DatasetPin{ID: "training", Revision: rev, ManifestSHA256: alt, Split: "train", RightsRef: "/rights/train.json", RightsSHA256: cfg},
		Engine:       variantjobs.ToolPin{Name: "llama-quantize", Revision: rev, BinarySHA256: base},
		Runtimes:     []variantjobs.RuntimePin{{Name: "llama-cpp-server", Revision: rev, BinarySHA256: cfg, Format: "gguf", ModelDigestKind: "artifact_sha256"}},
		Steps: []variantjobs.Step{{ID: "q4", Operation: "quantize", Tool: variantjobs.ToolPin{
			Name: "llama-quantize", Revision: rev, BinarySHA256: base, BinaryBytes: 100,
			BinaryPath: "/resource/runtime/builds/build/llama-quantize", SourceRepo: "https://github.com/ggml-org/llama.cpp",
			BuildOptions:    "GGML_CUDA=OFF;GGML_HIP=OFF;GGML_VULKAN=OFF;GGML_SYCL=OFF;LLAMA_BUILD_SERVER=ON;LLAMA_BUILD_TESTS=ON;CMAKE_BUILD_TYPE=Release",
			BuildReceiptRef: "/resource/runtime/active-build.json", BuildReceiptSHA: cfg,
		}, InputSHA256: []string{base}, ConfigSHA256: cfg, OutputFormat: "gguf"}},
		Evaluation:    variantjobs.EvaluationPin{SuiteID: "heldout", SuiteRevision: rev, CaseManifestSHA: alt, Split: "heldout", GraderRevision: rev},
		BaseRightsRef: "/rights/base.json", BaseRightsSHA: alt, RightsRef: "/rights/candidate.json", RightsRefSHA: cfg,
		DiskPaths: []variantjobs.DiskPath{{Path: stage, Role: "staging", PeakBytes: 1024}}, RAMPeakBytes: 2048,
	}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(planPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	h := &Handlers{Stdout: io.Discard, Stderr: io.Discard, GetEnv: func(string) string { return "" }}
	err = h.VariantJobs([]string{"create", "--plan-file", planPath})
	if err == nil || !strings.Contains(err.Error(), "managed tool preflight") || !strings.Contains(err.Error(), "resource data directory is required") {
		t.Fatalf("create error = %v, want fail-closed managed quantizer receipt error", err)
	}
}

func TestReadVariantPlanRejectsUnknownFieldsAndTrailingObjects(t *testing.T) {
	for name, content := range map[string]string{
		"unknown-field":   `{"schema":"local-model-variant-lineage/v1","unexpected":true}`,
		"trailing-object": `{} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "plan.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := readVariantPlan(path); err == nil {
				t.Fatal("invalid plan accepted")
			}
		})
	}
}

func TestReadVariantPlanRejectsSymlinkAndOversizedFiles(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := readVariantPlan(link); err == nil {
		t.Fatal("symlink plan accepted")
	}
	large := filepath.Join(dir, "large.json")
	if err := os.WriteFile(large, make([]byte, (4<<20)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readVariantPlan(large); err == nil {
		t.Fatal("oversized plan accepted")
	}
}
