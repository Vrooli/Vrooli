package variantjobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPublicationFromOwnerReceiptsBindsTransformImportAndServedIdentity(t *testing.T) {
	record, importPath, identityPath, candidateSHA := ownerReceiptFixture(t)
	published, err := PublicationFromOwnerReceipts(record, importPath, identityPath, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if published.Publication == nil || published.Publication.ArtifactSHA256 != candidateSHA || published.Publication.ImportReceiptRef != importPath || published.Publication.RuntimeIdentityRef != identityPath || published.Publication.RuntimeModelImportReceiptRef != importPath {
		t.Fatalf("publication did not retain exact owner receipt identities: %+v", published.Publication)
	}
	identityBody, _, err := ReadPinnedReceipt(identityPath)
	if err != nil {
		t.Fatal(err)
	}
	var candidateScoped map[string]any
	if err := json.Unmarshal(identityBody, &candidateScoped); err != nil {
		t.Fatal(err)
	}
	runtime := candidateScoped["runtime_identity"].(map[string]any)
	_, importSHA, err := ReadPinnedReceipt(importPath)
	if err != nil {
		t.Fatal(err)
	}
	runtime["model_receipt_ref"] = importPath
	runtime["model_receipt_sha256"] = importSHA
	writeReceiptJSON(t, identityPath, candidateScoped)
	candidatePublished, err := PublicationFromOwnerReceipts(record, importPath, identityPath, time.Now().UTC())
	if err != nil {
		t.Fatalf("candidate-scoped identity bound to immutable inactive import was rejected: %v", err)
	}
	if candidatePublished.Publication == nil || candidatePublished.Publication.RuntimeModelReceiptRef != importPath {
		t.Fatal("candidate-scoped publication did not preserve its immutable model receipt")
	}
}

func TestPublicationFromOwnerReceiptsRejectsIdentityAndStagedArtifactDrift(t *testing.T) {
	record, importPath, identityPath, _ := ownerReceiptFixture(t)
	identity, _, err := ReadPinnedReceipt(identityPath)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(identity, &body); err != nil {
		t.Fatal(err)
	}
	runtime := body["runtime_identity"].(map[string]any)
	runtime["model"] = "another-model"
	writeReceiptJSON(t, identityPath, body)
	if _, err := PublicationFromOwnerReceipts(record, importPath, identityPath, time.Now()); err == nil {
		t.Fatal("runtime identity for a different model was accepted")
	}

	record, importPath, identityPath, _ = ownerReceiptFixture(t)
	if err := os.WriteFile(record.Plan.ArtifactPath, []byte("changed candidate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PublicationFromOwnerReceipts(record, importPath, identityPath, time.Now()); err == nil {
		t.Fatal("staged artifact drift from its transform/import receipts was accepted")
	}
}

func TestLoopbackHTTPRequiresLoopbackHostAndValidExplicitPort(t *testing.T) {
	for _, endpoint := range []string{"http://127.0.0.1:11435", "http://[::1]:11435", "http://localhost:11435"} {
		if !loopbackHTTP(endpoint) {
			t.Errorf("valid loopback endpoint %q rejected", endpoint)
		}
	}
	for _, endpoint := range []string{"http://192.0.2.1:11435", "https://127.0.0.1:11435", "http://127.0.0.1", "http://127.0.0.1:abc", "http://127.0.0.1:99999", "http://127.0.0.1:11435/v1", "http://user@127.0.0.1:11435"} {
		if loopbackHTTP(endpoint) {
			t.Errorf("unsafe or malformed endpoint %q accepted", endpoint)
		}
	}
}

func TestOwnerPublicationAndPublishedStateSurviveStoreRestart(t *testing.T) {
	verified, importPath, identityPath, _ := ownerReceiptFixture(t)
	root := filepath.Join(t.TempDir(), "variant-state")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := NewFileStore(root)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := NewRecord(verified.Plan, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(t.Context(), initial); err != nil {
		t.Fatal(err)
	}
	admitted := initial
	admitted.LeaseID = "capacity-lease"
	admitted, err = admitted.Advance(StateAdmitted, "disk-and-host-admitted", "/evidence/admission.json", digestBase, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(t.Context(), initial.Version, admitted); err != nil {
		t.Fatal(err)
	}
	running := admitted
	running.ProcessID, running.ProcessStart = 9876, "pid-start-9876"
	running, err = running.Advance(StateRunning, "producer-started", "/evidence/producer.json", digestOther, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(t.Context(), admitted.Version, running); err != nil {
		t.Fatal(err)
	}
	completed, err := running.CompleteStep("export", verified.Completed[0].Output, verified.Completed[0].ReceiptRef, verified.Completed[0].ReceiptSHA256, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(t.Context(), running.Version, completed); err != nil {
		t.Fatal(err)
	}
	ready, err := completed.Advance(StateVerified, "all-outputs-committed", "/evidence/verified.json", digestConfig, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompareAndSwap(t.Context(), completed.Version, ready); err != nil {
		t.Fatal(err)
	}
	publication, err := PublicationFromOwnerReceipts(ready, importPath, identityPath, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	forgedPlanned := initial
	forgedPlanned.Publication = publication.Publication
	if err := store.validateRecord(forgedPlanned); err == nil {
		t.Fatal("publication attached to an unverified planned record was accepted")
	}
	if err := store.CompareAndSwap(t.Context(), ready.Version, publication); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewFileStore(root)
	if err != nil {
		t.Fatal(err)
	}
	published, err := PublishOwnerReceipts(t.Context(), restarted, ready.Plan.JobID, importPath, identityPath, time.Now().UTC())
	if err != nil || published.State != StatePublished || published.Publication == nil {
		t.Fatalf("pending publication did not complete after store restart: state=%s err=%v", published.State, err)
	}
	repeated, err := PublishOwnerReceipts(t.Context(), restarted, ready.Plan.JobID, importPath, identityPath, time.Now().UTC())
	if err != nil || repeated.Version != published.Version || repeated.State != StatePublished {
		t.Fatalf("idempotent publish retry changed the terminal record: version=%d/%d err=%v", repeated.Version, published.Version, err)
	}
	loaded, err := restarted.Load(t.Context(), ready.Plan.JobID)
	if err != nil || loaded.State != StatePublished || loaded.Publication == nil {
		t.Fatalf("published owner lineage did not survive store reload: state=%s err=%v", loaded.State, err)
	}
}

func ownerReceiptFixture(t *testing.T) (Record, string, string, string) {
	t.Helper()
	root := t.TempDir()
	candidate := []byte("candidate-gguf-fixture")
	candidateHash := sha256.Sum256(candidate)
	candidateSHA := hex.EncodeToString(candidateHash[:])
	staged := filepath.Join(root, "output.gguf")
	if err := os.WriteFile(staged, candidate, 0o600); err != nil {
		t.Fatal(err)
	}
	rightsPath := filepath.Join(root, "candidate-rights.json")
	rights := map[string]any{"license": "Apache-2.0", "evidence_url": "https://example.invalid/model", "evidence_revision": commitBase, "observed_at": "2026-11-24", "notes": "fixture mechanics only"}
	rightsBytes := writeReceiptJSON(t, rightsPath, rights)
	rightsHash := sha256.Sum256(rightsBytes)
	baseRightsPath := filepath.Join(root, "base-rights.json")
	baseRightsBytes := writeReceiptJSON(t, baseRightsPath, map[string]any{"license": "Apache-2.0", "source": "fixture-base"})
	baseRightsHash := sha256.Sum256(baseRightsBytes)
	datasetRightsPath := filepath.Join(root, "dataset-rights.json")
	datasetRightsBytes := writeReceiptJSON(t, datasetRightsPath, map[string]any{"license": "CC-BY-4.0", "source": "fixture-train-data"})
	datasetRightsHash := sha256.Sum256(datasetRightsBytes)

	plan := fixturePlan()
	plan.Steps = []Step{{ID: "export", Operation: "export", Tool: plan.Engine, InputSHA256: []string{digestBase}, ConfigSHA256: digestConfig, OutputFormat: "gguf"}}
	plan.Runtimes = []RuntimePin{{Name: "llama-cpp-server", Revision: commitBase, BinarySHA256: digestOther, Format: "gguf", ModelDigestKind: "artifact_sha256", RequiredRuntimeReceipts: []string{"build", "process"}}}
	plan.VariantModelID = "local/fixture-candidate"
	plan.ArtifactPath = staged
	plan.DiskPaths = []DiskPath{{Path: root, Role: "final-staging", PeakBytes: 1024}}
	plan.BaseRightsRef, plan.BaseRightsSHA = baseRightsPath, hex.EncodeToString(baseRightsHash[:])
	plan.Dataset.RightsRef, plan.Dataset.RightsSHA256 = datasetRightsPath, hex.EncodeToString(datasetRightsHash[:])
	plan.RightsRef = rightsPath
	plan.RightsRefSHA = hex.EncodeToString(rightsHash[:])
	if err := plan.Validate(); err != nil {
		t.Fatal(err)
	}
	stepReceiptPath := filepath.Join(root, "step-receipt.json")
	stepReceiptBody := map[string]any{"output": map[string]any{"source": plan.Base.Source, "revision": plan.Base.Revision, "format": "gguf", "files": []any{map[string]any{"path": "output.gguf", "sha256": candidateSHA, "bytes": int64(len(candidate))}}}}
	stepBytes := writeReceiptJSON(t, stepReceiptPath, stepReceiptBody)
	stepHash := sha256.Sum256(stepBytes)

	importPath := filepath.Join(root, "imports", "candidate.json")
	modelPath := filepath.Join(root, "models", "candidate.gguf")
	importBody := map[string]any{
		"status": "ready", "artifact_sha256": candidateSHA, "artifact_bytes": len(candidate), "model_path": modelPath,
		"model":              map[string]any{"name": plan.VariantModelID, "served_id": plan.VariantModelID, "path": modelPath, "sha256": candidateSHA, "size_bytes": len(candidate), "rights": map[string]any{"license": rights["license"], "evidence_url": rights["evidence_url"], "evidence_revision": rights["evidence_revision"], "observed_at": rights["observed_at"], "notes": rights["notes"]}},
		"disk_job":           map[string]any{"id": "disk-job-123", "status": "completed"},
		"variant_lineage":    map[string]any{"source_model_id": plan.BaseModelID, "source_artifact_sha256": digestBase, "rights_receipt_ref": rightsPath, "rights_receipt_sha256": plan.RightsRefSHA, "artifact_receipt_ref": stepReceiptPath, "artifact_receipt_sha256": hex.EncodeToString(stepHash[:])},
		"active_for_runtime": false,
	}
	importBytes := writeReceiptJSON(t, importPath, importBody)
	importHash := sha256.Sum256(importBytes)

	buildPath, processPath, modelReceiptPath := filepath.Join(root, "build.json"), filepath.Join(root, "process.json"), filepath.Join(root, "active-model.json")
	buildBytes := writeReceiptJSON(t, buildPath, map[string]any{"status": "ready", "source_commit": commitBase, "runtime_version": "fixture-version", "binary_sha256": digestOther})
	processBytes := writeReceiptJSON(t, processPath, map[string]any{"child_pid": 123, "child_incarnation": "pid-start-123", "executable_sha256": digestOther, "model_sha256": candidateSHA, "served_id": plan.VariantModelID, "endpoint": "http://127.0.0.1:11435"})
	activeModelBody := make(map[string]any, len(importBody)+2)
	for key, value := range importBody {
		activeModelBody[key] = value
	}
	activeModelBody["active_for_runtime"] = true
	activeModelBody["import_receipt_ref"] = importPath
	activeModelBody["import_receipt_sha256"] = hex.EncodeToString(importHash[:])
	modelReceiptBytes := writeReceiptJSON(t, modelReceiptPath, activeModelBody)
	buildHash, processHash, modelReceiptHash := sha256.Sum256(buildBytes), sha256.Sum256(processBytes), sha256.Sum256(modelReceiptBytes)
	identityPath := filepath.Join(root, "runtime-identity.json")
	identityBody := map[string]any{"runtime_identity": map[string]any{
		"runtime_id": "llama-cpp-server", "runtime_commit": commitBase, "runtime_sha256": digestOther,
		"model": plan.VariantModelID, "artifact_sha256": candidateSHA, "ready": true, "process_incarnation": "pid-start-123", "endpoint": "http://127.0.0.1:11435", "placement": "cpu", "slots": 1, "context_tokens": 4096, "reservation_id": "reservation-1", "capacity_claim_id": "claim-1", "capacity_requested_bytes": int64(1024), "capacity_admitted_bytes": int64(2048), "lease_expires_at": time.Now().UTC().Add(time.Hour),
		"build_receipt_ref": buildPath, "build_receipt_sha256": hex.EncodeToString(buildHash[:]),
		"process_receipt_ref": processPath, "process_receipt_sha256": hex.EncodeToString(processHash[:]),
		"model_receipt_ref": modelReceiptPath, "model_receipt_sha256": hex.EncodeToString(modelReceiptHash[:]),
		"model_import_receipt_ref": importPath, "model_import_receipt_sha256": hex.EncodeToString(importHash[:]),
	}}
	writeReceiptJSON(t, identityPath, identityBody)

	record, err := NewRecord(plan, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	record.State = StateVerified
	record.Completed = []StepResult{{StepID: "export", Output: ArtifactPin{Source: plan.Base.Source, Revision: plan.Base.Revision, Format: "gguf", Files: []FilePin{{Path: "output.gguf", SHA256: candidateSHA, Bytes: int64(len(candidate))}}}, CompletedAt: time.Now().UTC(), ReceiptRef: stepReceiptPath, ReceiptSHA256: hex.EncodeToString(stepHash[:])}}
	return record, importPath, identityPath, candidateSHA
}

func writeReceiptJSON(t *testing.T, path string, body any) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}
