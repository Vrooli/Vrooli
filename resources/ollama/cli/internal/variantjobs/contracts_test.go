package variantjobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	digestBase   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestOther  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	digestConfig = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	commitBase   = "8d4744f9e13072f4920c326350fa81eedb74eae9"
)

func fixturePlan() Plan {
	return Plan{
		Schema: ManifestSchema, JobID: "qwen3-q4-q5-fixture", Role: "code.local", ExperimentID: "qwen3-review-pair", ArmID: "Q5_K_M", BaseModelID: "Qwen/Qwen3-1.7B", BaseRuntimeDigest: digestBase,
		BaseRuntimeBuildInputSHA: digestBase, BaseRuntimeArtifactSHA: digestOther, BaseRuntimeArtifactBytes: 128, BaseRuntimeBuildReceiptRef: "/evidence/base-export.json", BaseRuntimeBuildReceiptSHA: digestConfig, BaseRuntimeImportReceiptRef: "/evidence/base-import.json", BaseRuntimeImportReceiptSHA: digestOther, BaseRuntimeIdentityRef: "/evidence/base-identity.json", BaseRuntimeIdentitySHA: digestConfig,
		BaseRuntimeModelID: "qwen3:1.7b", VariantModelID: "local/qwen3-q5", ArtifactPath: "/models/staging/output.gguf",
		Base:         ArtifactPin{Source: "Qwen/Qwen3-1.7B", Revision: commitBase, Format: "safetensors", Architecture: "Qwen3ForCausalLM", Files: []FilePin{{Path: "model.safetensors", SHA256: digestBase, Bytes: 100}}},
		Tokenizer:    BundlePin{Source: "Qwen/Qwen3-1.7B", Revision: commitBase, Files: []FilePin{{Path: "tokenizer.json", SHA256: digestOther, Bytes: 10}}},
		ChatTemplate: BundlePin{Source: "Qwen/Qwen3-1.7B", Revision: commitBase, Files: []FilePin{{Path: "tokenizer_config.json", SHA256: digestConfig, Bytes: 20}}},
		Dataset:      DatasetPin{ID: "sealed-coding-corpus", Revision: commitBase, ManifestSHA256: digestOther, Split: "train", RightsRef: "/evidence/dataset-rights.json", RightsSHA256: digestConfig},
		Engine:       ToolPin{Name: "transformers-peft", Revision: commitBase, BinarySHA256: digestBase},
		Runtimes:     []RuntimePin{{Name: "ollama", Revision: commitBase, BinarySHA256: digestOther, Format: "gguf", ModelDigestKind: "runtime_manifest_sha256"}},
		Steps: []Step{
			{ID: "adapter", Operation: "adapter_train", Tool: ToolPin{Name: "peft", Revision: commitBase, BinarySHA256: digestBase}, InputSHA256: []string{digestBase}, ConfigSHA256: digestConfig, Seed: 42, DataRevision: commitBase, DataManifestSHA256: digestOther, DataSplit: "train", OutputFormat: "peft-adapter"},
			{ID: "merge", Operation: "adapter_merge", Tool: ToolPin{Name: "peft", Revision: commitBase, BinarySHA256: digestBase}, InputSHA256: []string{"step:adapter", digestBase}, ConfigSHA256: digestConfig, Seed: 42, OutputFormat: "safetensors"},
			{ID: "q5", Operation: "quantize", Tool: ToolPin{Name: "llama-quantize", Revision: commitBase, BinarySHA256: digestBase, BinaryBytes: 100, BinaryPath: "/resource/runtime/builds/fixture/llama-quantize", SourceRepo: llamaCPPSourceRepo, BuildOptions: llamaCPPBuildOptions, BuildReceiptRef: "/resource/runtime/active-build.json", BuildReceiptSHA: digestConfig}, InputSHA256: []string{"step:merge"}, ConfigSHA256: digestConfig, Seed: 42, OutputFormat: "gguf", VariantLabel: "Q5_K_M"},
		},
		AdapterTargetModules: []string{"q_proj", "v_proj"}, AdapterRank: 8, BaseTargetShapesSHA: digestConfig,
		Evaluation:    EvaluationPin{SuiteID: "coding-review", SuiteRevision: commitBase, CaseManifestSHA: digestOther, Split: "heldout", GraderRevision: commitBase},
		BaseRightsRef: "/evidence/base-rights.json", BaseRightsSHA: digestConfig, RightsRef: "/evidence/rights.json", RightsRefSHA: digestOther, DiskPaths: []DiskPath{{Path: "/models/staging", Role: "staging-and-final", PeakBytes: 1024}},
		RAMPeakBytes: 2048, VRAMPeakBytes: 1024,
	}
}

func TestPlanBindsExactInputsAndRejectsDriftAndUngatedDistillation(t *testing.T) {
	plan := fixturePlan()
	first, err := plan.Digest()
	if err != nil {
		t.Fatal(err)
	}
	second, err := plan.Digest()
	if err != nil || first != second {
		t.Fatalf("plan digest changed: %s %s %v", first, second, err)
	}
	plan.Base.Files = append(plan.Base.Files, FilePin{Path: "config.json", SHA256: digestConfig, Bytes: 10})
	plan.Base.Files[0], plan.Base.Files[1] = plan.Base.Files[1], plan.Base.Files[0]
	plan.BaseRuntimeBuildInputSHA, err = ArtifactDigest(plan.Base)
	if err != nil {
		t.Fatal(err)
	}
	reorderedDigest, err := plan.Digest()
	if err != nil || reorderedDigest == "" {
		t.Fatalf("canonical plan failed after adding file pins: %v", err)
	}
	plan.Base.Files[0], plan.Base.Files[1] = plan.Base.Files[1], plan.Base.Files[0]
	canonicalDigest, err := plan.Digest()
	if err != nil || canonicalDigest != reorderedDigest {
		t.Fatalf("source file enumeration order changed plan identity: %s vs %s", canonicalDigest, reorderedDigest)
	}

	plan.Engine.Revision = "main"
	if err := plan.Validate(); err == nil {
		t.Fatal("mutable engine revision accepted")
	}
	plan = fixturePlan()
	plan.Steps[0].Tool.BinarySHA256 = ""
	if err := plan.Validate(); err == nil {
		t.Fatal("transform tool without executable digest accepted")
	}
	plan = fixturePlan()
	plan.Runtimes[0].BinarySHA256 = ""
	if err := plan.Validate(); err == nil {
		t.Fatal("runtime target without executable digest accepted")
	}
	plan = fixturePlan()
	plan.Runtimes[0].ModelDigestKind = "unknown"
	if err := plan.Validate(); err == nil {
		t.Fatal("runtime target without declared model-digest semantics accepted")
	}
	plan = fixturePlan()
	plan.Runtimes = append(plan.Runtimes, plan.Runtimes[0])
	plan.Runtimes[1].ModelDigestKind = "artifact_sha256"
	if err := plan.Validate(); err == nil {
		t.Fatal("ambiguous duplicate runtime identity accepted")
	}

	plan = fixturePlan()
	plan.Steps = append(plan.Steps, Step{ID: "distill", Operation: "distill", Tool: ToolPin{Name: "teacher", Revision: commitBase, BinarySHA256: digestBase}, InputSHA256: []string{"step:q5"}, ConfigSHA256: digestConfig, OutputFormat: "unsupported-format"})
	if err := plan.Validate(); err == nil || !strings.Contains(err.Error(), "distillation requires evidenced") {
		t.Fatalf("ungated distillation error = %v", err)
	}
}

func TestPlanRejectsCandidateAliasAndSourceIDDrift(t *testing.T) {
	plan := fixturePlan()
	plan.BaseModelID = "different/source"
	if err := plan.Validate(); err == nil {
		t.Fatal("source model ID drifted from the pinned base artifact")
	}
	plan = fixturePlan()
	plan.VariantModelID = plan.BaseModelID
	if err := plan.Validate(); err == nil {
		t.Fatal("candidate model ID aliases its immutable source")
	}
	plan = fixturePlan()
	plan.VariantModelID = plan.BaseRuntimeModelID
	if err := plan.Validate(); err == nil {
		t.Fatal("candidate model ID aliases the baseline runtime model")
	}
}

func TestPlanRejectsModelIDsThatCanEscapeOwnerPaths(t *testing.T) {
	for _, id := range []string{"../escape", "team/../../escape", "team//variant", "team\\variant", "./variant"} {
		plan := fixturePlan()
		plan.VariantModelID = id
		if err := plan.Validate(); err == nil {
			t.Errorf("unsafe candidate model ID %q accepted", id)
		}
	}
}

func TestPlanRequiresSeparateModelAndTrainingDataRights(t *testing.T) {
	for _, mutate := range []func(*Plan){
		func(p *Plan) { p.BaseRightsSHA = "" },
		func(p *Plan) { p.RightsRef = "" },
		func(p *Plan) { p.Dataset.RightsSHA256 = "" },
	} {
		plan := fixturePlan()
		mutate(&plan)
		if err := plan.Validate(); err == nil {
			t.Fatal("variant plan without separately pinned model and dataset rights was accepted")
		}
	}
}

func TestRuntimePinDeclaresAndEnforcesModelDigestSemantics(t *testing.T) {
	pin := RuntimePin{Name: "llama-cpp-server", Revision: commitBase, BinarySHA256: digestOther, Format: "gguf", ModelDigestKind: "artifact_sha256"}
	publication := PublicationReceipt{RuntimeName: pin.Name, RuntimeRevision: pin.Revision, RuntimeBinarySHA256: pin.BinarySHA256, RuntimeFormat: pin.Format, ArtifactSHA256: digestBase, RuntimeModelDigest: digestOther}
	if matchesRuntimePin([]RuntimePin{pin}, publication) {
		t.Fatal("runtime claiming an artifact digest accepted a different served digest")
	}
	publication.RuntimeModelDigest = publication.ArtifactSHA256
	if !matchesRuntimePin([]RuntimePin{pin}, publication) {
		t.Fatal("runtime with exact artifact digest rejected")
	}
	pin.ModelDigestKind = "runtime_manifest_sha256"
	publication.RuntimeModelDigest = digestOther
	if !matchesRuntimePin([]RuntimePin{pin}, publication) {
		t.Fatal("runtime manifest digest semantics rejected a distinct model manifest identity")
	}
}

func TestRuntimePinRequiresOwnerBuildAndProcessReceipts(t *testing.T) {
	pin := RuntimePin{Name: "llama-cpp-server", Revision: commitBase, BinarySHA256: digestOther, Format: "gguf", ModelDigestKind: "artifact_sha256", RequiredRuntimeReceipts: []string{"build", "process"}}
	publication := PublicationReceipt{ArtifactSHA256: digestBase, ArtifactBytes: 100, ImportStatus: "ready", RuntimeName: pin.Name, RuntimeRevision: pin.Revision, RuntimeBinarySHA256: pin.BinarySHA256, RuntimeFormat: pin.Format, RuntimeModelID: "fixture-model", RuntimeModelDigest: digestBase, RuntimeIdentityRef: "/evidence/runtime.json", RuntimeIdentitySHA: digestConfig, RuntimeModelImportReceiptRef: "/evidence/import.json", RuntimeModelImportReceiptSHA: digestOther, RuntimeModelReceiptRef: "/evidence/model.json", RuntimeModelReceiptSHA: digestConfig, DiskJobReceiptID: "disk-lease", DiskJobStatus: "completed", ImportReceiptRef: "/evidence/model.json", ImportReceiptSHA256: digestOther}
	if matchesRuntimePin([]RuntimePin{pin}, publication) {
		t.Fatal("runtime published without required build/process receipts")
	}
	publication.RuntimeBuildReceiptRef = "/evidence/build.json"
	publication.RuntimeBuildReceiptSHA = digestBase
	publication.RuntimeProcessReceiptRef = "/evidence/process.json"
	publication.RuntimeProcessReceiptSHA = digestOther
	if !matchesRuntimePin([]RuntimePin{pin}, publication) {
		t.Fatal("runtime with exact build/process receipt hashes rejected")
	}
}

func TestAdapterTrainingStepMustMatchPlanDatasetIdentity(t *testing.T) {
	plan := fixturePlan()
	plan.Steps[0].DataManifestSHA256 = digestConfig
	if err := plan.Validate(); err == nil || !strings.Contains(err.Error(), "dataset identity does not match") {
		t.Fatalf("adapter training data drift error = %v", err)
	}
}

func TestPlanSeparatesHeldOutEvaluationAndRequiresAdmittedAbsolutePaths(t *testing.T) {
	plan := fixturePlan()
	plan.Evaluation.Split = "train"
	if err := plan.Validate(); err == nil {
		t.Fatal("evaluation on the training split accepted")
	}
	plan = fixturePlan()
	plan.DiskPaths[0].Path = "relative/staging"
	if err := plan.Validate(); err == nil {
		t.Fatal("relative disk admission path accepted")
	}
	plan = fixturePlan()
	plan.Base.Files[0].Path = "../outside/model.safetensors"
	if err := plan.Validate(); err == nil {
		t.Fatal("artifact path traversal accepted")
	}
	plan = fixturePlan()
	plan.BaseRuntimeBuildInputSHA = digestConfig
	if err := plan.Validate(); err == nil {
		t.Fatal("baseline conversion receipt detached from pinned base accepted")
	}
}

func TestPlanRejectsUnpinnedRootArtifactInput(t *testing.T) {
	plan := fixturePlan()
	plan.Steps[0].InputSHA256 = []string{"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}
	if err := plan.Validate(); err == nil || !strings.Contains(err.Error(), "not bound to a pinned") {
		t.Fatalf("unbound source artifact input error = %v", err)
	}
}

func TestDistillationRequiresPinnedTeacherAndAllEvidenceGates(t *testing.T) {
	plan := fixturePlan()
	teacher := ArtifactPin{Source: "teacher/repo", Revision: commitBase, Format: "safetensors", Files: []FilePin{{Path: "teacher.safetensors", SHA256: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", Bytes: 100}}}
	plan.Steps = append(plan.Steps, Step{ID: "distill", Operation: "distill", Tool: ToolPin{Name: "teacher-runner", Revision: commitBase, BinarySHA256: digestBase}, InputSHA256: []string{"step:q5", teacher.Files[0].SHA256}, ConfigSHA256: digestConfig, Seed: 42, OutputFormat: "gguf"})
	plan.Distillation = &DistillationGate{TeacherAdvantageSHA: digestConfig, TeacherArtifact: &teacher, TeacherRightsRef: "/evidence/teacher-rights.json", TeacherRightsSHA: digestBase, DatasetRightsRef: plan.Dataset.RightsRef, HeldOutSuiteSHA: plan.Evaluation.CaseManifestSHA}
	if err := plan.Validate(); err != nil {
		t.Fatalf("fully pinned, gated distillation plan rejected: %v", err)
	}
	wrongDatasetRights := plan
	wrongGate := *plan.Distillation
	wrongGate.DatasetRightsRef = "/evidence/other-dataset-rights.json"
	wrongDatasetRights.Distillation = &wrongGate
	if err := wrongDatasetRights.Validate(); err == nil {
		t.Fatal("distillation with rights facts detached from the pinned training dataset accepted")
	}
	wrongTeacherRights := plan
	wrongGate = *plan.Distillation
	wrongGate.TeacherRightsSHA = ""
	wrongTeacherRights.Distillation = &wrongGate
	if err := wrongTeacherRights.Validate(); err == nil {
		t.Fatal("distillation without source-pinned teacher rights accepted")
	}
}

func TestPairedPlansRequireSameFrozenBaseAndEvaluation(t *testing.T) {
	q5 := fixturePlan()
	q4 := fixturePlan()
	q4.JobID = "qwen3-q4-fixture"
	q4.VariantModelID = "local/qwen3-q4"
	q4.ArtifactPath = "/models/staging/q4/output.gguf"
	q4.ArmID = "Q4_K_M"
	q4.Steps = append([]Step(nil), q4.Steps...)
	q4.Steps[len(q4.Steps)-1].ID = "q4"
	q4.Steps[len(q4.Steps)-1].VariantLabel = "Q4_K_M"
	q4.Steps[len(q4.Steps)-1].ConfigSHA256 = digestBase
	if err := ValidatePairedPlans([]Plan{q4, q5}); err != nil {
		t.Fatalf("identical frozen arms rejected: %v", err)
	}
	changedTrainer := q4
	changedTrainer.Steps = append([]Step(nil), q4.Steps...)
	changedTrainer.Steps[1].ConfigSHA256 = digestOther
	if err := ValidatePairedPlans([]Plan{changedTrainer, q5}); err == nil {
		t.Fatal("paired quantization arms with different upstream merge recipes accepted")
	}
	changedBaseline := q4
	changedBaseline.BaseRuntimeImportReceiptSHA = digestConfig
	if err := ValidatePairedPlans([]Plan{changedBaseline, q5}); err == nil {
		t.Fatal("paired quantization arms with different baseline import receipts accepted")
	}
	q4.Evaluation.CaseManifestSHA = digestConfig
	if err := ValidatePairedPlans([]Plan{q4, q5}); err == nil {
		t.Fatal("paired plans with different held-out case manifests accepted")
	}
}

func TestAdapterBindingMustMatchBaseTokenizerTemplateAndTrainingRecipe(t *testing.T) {
	plan := fixturePlan()
	binding := fixtureAdapterBinding(plan, digestConfig)
	if err := ValidateAdapterBinding(plan, binding); err != nil {
		t.Fatal(err)
	}
	binding.BaseArtifactSHA = digestOther
	if err := ValidateAdapterBinding(plan, binding); err == nil {
		t.Fatal("adapter trained against a different base accepted")
	}
	binding = fixtureAdapterBinding(plan, digestConfig)
	binding.TargetModules = []string{"q_proj", "k_proj"}
	if err := ValidateAdapterBinding(plan, binding); err == nil {
		t.Fatal("adapter with different target modules accepted")
	}
	binding = fixtureAdapterBinding(plan, digestConfig)
	binding.Rank++
	if err := ValidateAdapterBinding(plan, binding); err == nil {
		t.Fatal("adapter with different rank accepted")
	}
	binding = fixtureAdapterBinding(plan, digestConfig)
	binding.TargetTensorShapesSHA = digestOther
	if err := ValidateAdapterBinding(plan, binding); err == nil {
		t.Fatal("adapter against different target tensor shapes accepted")
	}
}

func TestStepOrderAndQualificationRequireExactEvidence(t *testing.T) {
	plan := fixturePlan()
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	record, err := NewRecord(plan, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := record.Advance(StateAdmitted, "disk-lease", "lease-1", "", now); err == nil {
		t.Fatal("job admission receipt without its digest accepted")
	}
	record, err = record.Advance(StateAdmitted, "disk-lease", "lease-1", digestConfig, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := record.Advance(StateRunning, "transform", "", "", now); err == nil {
		t.Fatal("variant job ran without an attached capacity lease or process identity")
	}
	record.LeaseID = "lease-1"
	if _, err := record.Advance(StateRunning, "transform", "", "", now); err == nil {
		t.Fatal("variant job ran without a process incarnation")
	}
	record, err = record.Advance(StateAdmitted, "producer-started", "evidence/producer-start.json", digestOther, now)
	if err != nil {
		t.Fatal(err)
	}
	record.ProcessID = 101
	record.ProcessStart = "proc-start-101"
	record, err = record.Advance(StateRunning, "transform", "", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := record.CompleteStep("merge", fixtureArtifact("safetensors", digestBase), "", "", now); err == nil {
		t.Fatal("out-of-order step completion accepted")
	}
	digests := []string{
		"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
		"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
		"0000000000000000000000000000000000000000000000000000000000000000",
	}
	for i, step := range plan.Steps {
		format := step.OutputFormat
		out := fixtureArtifact(format, digests[i])
		if step.Operation == "adapter_train" {
			configDigest := digestConfig
			out.Files = []FilePin{{Path: "adapter_config.json", SHA256: configDigest, Bytes: 100}, {Path: "adapter_model.safetensors", SHA256: digests[i], Bytes: 128}}
			binding := fixtureAdapterBinding(plan, configDigest)
			record, err = record.CompleteAdapterStep(step.ID, out, binding, "/evidence/step-receipt.json", digestConfig, now)
		} else {
			record, err = record.CompleteStep(step.ID, out, "/evidence/step-receipt.json", digestConfig, now)
		}
		if err != nil {
			t.Fatalf("commit %s: %v", step.ID, err)
		}
	}
	record, err = record.Advance(StateVerified, "all-outputs-hashed", "manifest", digestBase, now)
	if err != nil {
		t.Fatal(err)
	}
	badPublication := PublicationReceipt{SourceModelID: plan.BaseModelID, SourceArtifactSHA256: digestBase, VariantModelID: plan.VariantModelID, ArtifactSHA256: digests[2], ArtifactBytes: 127, ArtifactPath: plan.ArtifactPath, ArtifactReceiptRef: "/evidence/step-receipt.json", ArtifactReceiptSHA: digestConfig, ImportStatus: "ready", RuntimeName: "ollama", RuntimeRevision: commitBase, RuntimeBinarySHA256: digestOther, RuntimeFormat: "gguf", RuntimeModelID: plan.VariantModelID, RuntimeModelDigest: "sha256:" + digestConfig, RuntimeIdentityRef: "/evidence/identity.json", RuntimeIdentitySHA: digestConfig, RuntimeModelImportReceiptRef: "/evidence/import.json", RuntimeModelImportReceiptSHA: digestOther, RuntimeModelReceiptRef: "/evidence/model.json", RuntimeModelReceiptSHA: digestConfig, RuntimeReservationID: "reservation-1", RuntimeCapacityClaimID: "claim-1", RuntimeCapacityRequested: 1024, RuntimeCapacityAdmitted: 2048, RuntimeCapacityLeaseExpires: now.Add(time.Hour), DiskJobReceiptID: "import-lease-1", DiskJobStatus: "completed", ImportReceiptRef: "/evidence/import.json", ImportReceiptSHA256: digestOther, RightsRef: plan.RightsRef, RightsRefSHA: plan.RightsRefSHA}
	if _, err := record.setPublished(badPublication, now); err == nil {
		t.Fatal("publication receipt with incorrect artifact byte count accepted")
	}
	wrongImportIdentity := badPublication
	wrongImportIdentity.ArtifactBytes = 128
	wrongImportIdentity.RuntimeModelImportReceiptSHA = digestConfig
	if _, err := record.setPublished(wrongImportIdentity, now); err == nil {
		t.Fatal("runtime identity pointing at another model import receipt accepted")
	}
	wrongRuntime := badPublication
	wrongRuntime.ArtifactBytes = 128
	wrongRuntime.RuntimeBinarySHA256 = digestBase
	if _, err := record.setPublished(wrongRuntime, now); err == nil {
		t.Fatal("publication from a runtime binary outside the pinned target accepted")
	}
	record, err = record.setPublished(PublicationReceipt{SourceModelID: plan.BaseModelID, SourceArtifactSHA256: digestBase, VariantModelID: plan.VariantModelID, ArtifactSHA256: digests[2], ArtifactBytes: 128, ArtifactPath: plan.ArtifactPath, ArtifactReceiptRef: "/evidence/step-receipt.json", ArtifactReceiptSHA: digestConfig, ImportStatus: "ready", RuntimeName: "ollama", RuntimeRevision: commitBase, RuntimeBinarySHA256: digestOther, RuntimeFormat: "gguf", RuntimeModelID: plan.VariantModelID, RuntimeModelDigest: "sha256:" + digestConfig, RuntimeIdentityRef: "/evidence/identity.json", RuntimeIdentitySHA: digestConfig, RuntimeModelImportReceiptRef: "/evidence/import.json", RuntimeModelImportReceiptSHA: digestOther, RuntimeModelReceiptRef: "/evidence/model.json", RuntimeModelReceiptSHA: digestConfig, RuntimeReservationID: "reservation-1", RuntimeCapacityClaimID: "claim-1", RuntimeCapacityRequested: 1024, RuntimeCapacityAdmitted: 2048, RuntimeCapacityLeaseExpires: now.Add(time.Hour), DiskJobReceiptID: "import-lease-1", DiskJobStatus: "completed", ImportReceiptRef: "/evidence/import.json", ImportReceiptSHA256: digestOther, RightsRef: plan.RightsRef, RightsRefSHA: plan.RightsRefSHA}, now)
	if err != nil {
		t.Fatal(err)
	}
	record, err = record.Advance(StatePublished, "runtime-published", "manifest", digestConfig, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := record.Advance(StateEvaluated, "eval", "", "", now); err == nil {
		t.Fatal("evaluation advanced without result receipt")
	}
	wrong := EvaluationResult{Role: plan.Role, SuiteID: plan.Evaluation.SuiteID, SuiteRevision: plan.Evaluation.SuiteRevision, CaseManifestSHA: digestBase, Split: "heldout", GraderRevision: plan.Evaluation.GraderRevision, BaseDigest: digestBase, BaseArtifactSHA: plan.BaseRuntimeArtifactSHA, BaseRuntimeReceiptRef: plan.BaseRuntimeIdentityRef, BaseRuntimeReceiptSHA: plan.BaseRuntimeIdentitySHA, CandidateDigest: "sha256:" + digestConfig, CandidateArtifactSHA: digests[2], CandidateRuntimeReceiptRef: "/evidence/identity.json", CandidateRuntimeReceiptSHA: digestConfig, Decision: "pass", ReceiptRef: "result", ReceiptSHA256: digestOther}
	if _, err := record.SetEvaluation(wrong, now); err == nil {
		t.Fatal("evaluation from different corpus accepted")
	}
	good := wrong
	good.CaseManifestSHA = plan.Evaluation.CaseManifestSHA
	good.Metrics = map[string]float64{"pass_rate": 0.75}
	good.ReceiptSHA256 = digestConfig
	badIdentity := good
	badIdentity.CandidateRuntimeReceiptRef = "/evidence/other-candidate.json"
	if _, err := record.SetEvaluation(badIdentity, now); err == nil {
		t.Fatal("evaluation from another candidate runtime process accepted")
	}
	badBaseIdentity := good
	badBaseIdentity.BaseRuntimeReceiptSHA = digestOther
	if _, err := record.SetEvaluation(badBaseIdentity, now); err == nil {
		t.Fatal("evaluation from another baseline runtime process accepted")
	}
	record, err = record.SetEvaluation(good, now)
	if err != nil {
		t.Fatal(err)
	}
	record, err = record.Advance(StateEvaluated, "same-frozen-suite", good.ReceiptRef, good.ReceiptSHA256, now)
	if err != nil {
		t.Fatal(err)
	}
	record.Evaluation.Decision = "fail"
	if _, err := record.Advance(StateQualified, "promote", "", "", now); err == nil {
		t.Fatal("losing variant qualified")
	}
	record.Evaluation.Decision = "pass"
	if _, err := record.Advance(StateQualified, "heldout-pass", good.ReceiptRef, good.ReceiptSHA256, now); err != nil {
		t.Fatalf("passing held-out variant did not qualify: %v", err)
	}
}

func TestRecoveryRefusesChangedPlanAndReattachesExactLease(t *testing.T) {
	plan := fixturePlan()
	record, err := NewRecord(plan, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	record, _ = record.Advance(StateAdmitted, "disk-lease", "admission-receipt", digestConfig, time.Now())
	record.LeaseID = "capacity-lease"
	record, _ = record.Advance(StateAdmitted, "producer-started", "evidence/producer-start.json", digestOther, time.Now())
	record.ProcessID = 102
	record.ProcessStart = "proc-start-102"
	record, _ = record.Advance(StateRunning, "adapter_train", "", "", time.Now())
	if got := DecideRecovery(record, plan, false); got != RecoveryReattachLease {
		t.Fatalf("recovery = %s", got)
	}
	if got := DecideRecovery(record, plan, true); got != RecoveryLeaveRunning {
		t.Fatalf("live producer recovery = %s", got)
	}
	changed := plan
	changed.Steps = append([]Step(nil), plan.Steps...)
	changed.Steps[0].Seed++
	if got := DecideRecovery(record, changed, false); got != RecoveryRefusePlanDrift {
		t.Fatalf("plan drift recovery = %s", got)
	}
	interrupted, err := record.Advance(StateInterrupted, "producer-stop", "stop-receipt", digestBase, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := DecideRecovery(interrupted, plan, true); got != RecoveryLeaveRunning {
		t.Fatalf("contradictory live-process recovery = %s", got)
	}
	if got := DecideRecovery(interrupted, plan, false); got != RecoveryReattachLease {
		t.Fatalf("stopped producer recovery = %s", got)
	}
}

func TestSourceAndReferencedArtifactsAreProtected(t *testing.T) {
	now := time.Now().UTC()
	if MayDeleteArtifact(ArtifactRetention{SourceArtifact: true}, now) {
		t.Fatal("source artifact became reclaimable")
	}
	if MayDeleteArtifact(ArtifactRetention{References: []Reference{{Owner: "role", Kind: "role", ID: "code.local"}}}, now) {
		t.Fatal("role-referenced artifact became reclaimable")
	}
	if MayDeleteArtifact(ArtifactRetention{RollbackUntil: now.Add(time.Hour)}, now) {
		t.Fatal("artifact in rollback window became reclaimable")
	}
	if MayDeleteArtifact(ArtifactRetention{}, now) {
		t.Fatal("artifact without a complete reference snapshot became reclaimable")
	}
	if MayDeleteArtifact(ArtifactRetention{ReferenceSnapshotSHA256: digestConfig}, now) {
		t.Fatal("artifact without an explicit rollback-window boundary became reclaimable")
	}
	if !MayDeleteArtifact(ArtifactRetention{ReferenceSnapshotSHA256: digestConfig, RollbackUntil: now.Add(-time.Second)}, now) {
		t.Fatal("unreferenced expired derivative was not eligible for owner cleanup")
	}
}

func TestFileStoreRecoversAfterRestartAndUsesCompareAndSwap(t *testing.T) {
	root := filepath.Join(t.TempDir(), "variant-jobs")
	store, err := NewFileStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 24, 18, 1, 0, 0, time.UTC)
	plan := fixturePlan()
	record, err := NewRecord(plan, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	admitted, err := record.Advance(StateAdmitted, "disk-lease", "lease-receipt", digestConfig, now)
	if err != nil {
		t.Fatal(err)
	}
	admitted.LeaseID = "lease-1"
	if err := store.CompareAndSwap(context.Background(), record.Version, admitted); err != nil {
		t.Fatal(err)
	}
	unboundProducer, err := admitted.Advance(StateAdmitted, "producer-started", "evidence/producer-start.json", digestOther, now)
	if err != nil {
		t.Fatal(err)
	}
	unboundProducer.ProcessID = 104
	unboundProducer.ProcessStart = "proc-start-104"
	unboundProducer.Events[len(unboundProducer.Events)-1].Receipt = ""
	unboundProducer.Events[len(unboundProducer.Events)-1].ReceiptSHA256 = ""
	if err := store.CompareAndSwap(context.Background(), admitted.Version, unboundProducer); err == nil {
		t.Fatal("producer identity update without receipt digest accepted")
	}
	producerReady, err := admitted.Advance(StateAdmitted, "producer-started", "evidence/producer-start.json", digestOther, now)
	if err != nil {
		t.Fatal(err)
	}
	producerReady.ProcessID = 103
	producerReady.ProcessStart = "proc-start-103"
	if err := store.CompareAndSwap(context.Background(), admitted.Version, producerReady); err != nil {
		t.Fatal(err)
	}
	running, err := producerReady.Advance(StateRunning, "adapter-train", "", "", now)
	if err != nil {
		t.Fatal(err)
	}
	tamperedAdmission := running
	tamperedAdmission.Events = append([]Event(nil), running.Events...)
	tamperedAdmission.Events[1].Receipt = ""
	tamperedAdmission.Events[1].ReceiptSHA256 = ""
	if err := store.validateRecord(tamperedAdmission); err == nil {
		t.Fatal("persisted admitted state without its lease receipt accepted")
	}
	if err := store.CompareAndSwap(context.Background(), producerReady.Version, running); err != nil {
		t.Fatal(err)
	}
	adapterOutput := fixtureArtifact("peft-adapter", digestOther)
	adapterOutput.Files = []FilePin{{Path: "adapter_config.json", SHA256: digestConfig, Bytes: 100}, {Path: "adapter_model.safetensors", SHA256: digestOther, Bytes: 128}}
	completed, err := running.CompleteAdapterStep("adapter", adapterOutput, fixtureAdapterBinding(plan, digestConfig), "/evidence/adapter-checkpoint.json", digestConfig, now)
	if err != nil {
		t.Fatal(err)
	}
	forgedOutputReceipt := completed
	forgedOutputReceipt.Completed = append([]StepResult(nil), completed.Completed...)
	forgedOutputReceipt.Completed[0].ReceiptRef = "relative/receipt.json"
	if err := store.validateRecord(forgedOutputReceipt); err == nil {
		t.Fatal("persisted output with a non-canonical receipt ref accepted")
	}
	if err := store.CompareAndSwap(context.Background(), running.Version, completed); err != nil {
		t.Fatal(err)
	}
	interrupted, err := completed.Advance(StateInterrupted, "producer-exit", "stop-receipt", digestBase, now)
	if err != nil {
		t.Fatal(err)
	}
	tampered := completed
	tampered.Completed = append([]StepResult(nil), completed.Completed...)
	tampered.Completed[0].Output.Files = append([]FilePin(nil), completed.Completed[0].Output.Files...)
	tampered.Completed[0].Output.Files[0].Bytes++
	tampered, err = tampered.Advance(StateInterrupted, "producer-exit", "stop-receipt", digestBase, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(context.Background(), completed.Version, tampered); err == nil || !strings.Contains(err.Error(), "cannot remove or rewrite completed") {
		t.Fatalf("mutated completed receipt CAS error = %v", err)
	}
	if err := store.CompareAndSwap(context.Background(), completed.Version, interrupted); err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(context.Background(), running.Version, completed); !errors.Is(err, ErrConflict) {
		t.Fatal("stale record update overwrote the committed step")
	}

	restarted, err := NewFileStore(root)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := restarted.Load(context.Background(), plan.JobID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.State != StateInterrupted || loaded.PlanSHA256 != interrupted.PlanSHA256 || loaded.LeaseID != "lease-1" || len(loaded.Completed) != 1 {
		t.Fatalf("recovered record lost state or identity: %+v", loaded)
	}
	listed, err := restarted.List(context.Background())
	if err != nil || len(listed) != 1 || listed[0].Plan.JobID != plan.JobID {
		t.Fatalf("list persisted jobs = %d, %v", len(listed), err)
	}
	info, err := os.Stat(filepath.Join(root, plan.JobID+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("job manifest mode = %v, %v", info, err)
	}
	if got := DecideRecovery(loaded, plan, false); got != RecoveryReattachLease {
		t.Fatalf("restart recovery = %s", got)
	}
	if err := restarted.CompareAndSwap(context.Background(), running.Version, interrupted); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write = %v", err)
	}
}

func TestFileStoreRejectsSharedStateDirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileStore(root); err == nil || !strings.Contains(err.Error(), "private owner-only") {
		t.Fatalf("shared variant state directory error = %v", err)
	}
}

func fixtureArtifact(format, digest string) ArtifactPin {
	return ArtifactPin{Source: "derived:fixture", Revision: digest, Format: format, Files: []FilePin{{Path: "output." + format, SHA256: digest, Bytes: 128}}}
}

func fixtureAdapterBinding(plan Plan, configDigest string) AdapterBinding {
	base, _ := ArtifactDigest(plan.Base)
	tokenizer, _ := BundleDigest(plan.Tokenizer)
	template, _ := BundleDigest(plan.ChatTemplate)
	return AdapterBinding{BaseArtifactSHA: base, Architecture: plan.Base.Architecture, TokenizerSHA: tokenizer, ChatTemplateSHA: template, TargetModules: append([]string(nil), plan.AdapterTargetModules...), Rank: plan.AdapterRank, TargetTensorShapesSHA: plan.BaseTargetShapesSHA, AdapterConfigSHA: configDigest}
}
