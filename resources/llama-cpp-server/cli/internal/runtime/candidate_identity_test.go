package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildCandidateIdentityEnvelopeAcceptsInactiveCandidateWithoutTouchingActiveState(t *testing.T) {
	f := newCandidateIdentityFixture(t)
	defaultBefore, err := os.ReadFile(f.defaultPath)
	if err != nil {
		t.Fatal(err)
	}
	activeBefore, err := os.ReadFile(f.activePath)
	if err != nil {
		t.Fatal(err)
	}

	envelope, err := BuildCandidateIdentityEnvelope(f.request, f.now)
	if err != nil {
		t.Fatalf("BuildCandidateIdentityEnvelope: %v", err)
	}
	id := envelope.RuntimeIdentity
	if !id.Ready || id.Model != "sensenova/loop-9b:q4_k_m" || id.ArtifactSHA256 != f.modelSHA || id.RuntimeID != "llama-cpp-server" || id.RuntimeCommit != f.request.RuntimePin.SourceCommit || id.RuntimeSHA256 != f.request.RuntimePin.ExecutableSHA256 {
		t.Fatalf("candidate runtime identity missing exact bindings: %+v", id)
	}
	if id.ModelReceiptRef != f.request.ModelImportReceiptRef || id.ModelImportReceiptRef != f.request.ModelImportReceiptRef || id.ModelReceiptSHA256 != id.ModelImportReceiptSHA256 {
		t.Fatalf("candidate model receipt refs are not the same immutable import: %+v", id)
	}
	if id.BuildReceiptRef != f.request.BuildReceiptRef || id.ProcessReceiptRef != f.request.ProcessReceiptRef || id.ProcessIncarnation != "fixture-process-incarnation" || id.Endpoint != "http://127.0.0.1:11435" || id.Placement != "cpu" || id.Slots != 1 || id.ContextTokens != 4096 {
		t.Fatalf("candidate runtime contract fields do not match fixtures: %+v", id)
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &shape); err != nil {
		t.Fatal(err)
	}
	if len(shape) != 1 || shape["runtime_identity"] == nil {
		t.Fatalf("reply envelope shape = %s, want only runtime_identity", encoded)
	}
	defaultAfter, err := os.ReadFile(f.defaultPath)
	if err != nil {
		t.Fatal(err)
	}
	activeAfter, err := os.ReadFile(f.activePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(defaultAfter) != string(defaultBefore) || string(activeAfter) != string(activeBefore) {
		t.Fatal("candidate identity operation changed default or active pointer bytes")
	}
}

func TestBuildCandidateIdentityEnvelopeRejectsReceiptAndIdentityMismatches(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*candidateIdentityFixture)
	}{{
		name: "model and model-import references differ",
		mutate: func(f *candidateIdentityFixture) {
			f.request.ModelReceiptRef = filepath.Join(filepath.Dir(f.request.ModelReceiptRef), "other-import.json")
		},
	}, {
		name:   "expired lease",
		mutate: func(f *candidateIdentityFixture) { f.request.Lease.ExpiresAt = f.now },
	}, {
		name: "non-loopback endpoint",
		mutate: func(f *candidateIdentityFixture) {
			f.request.Endpoint = "http://192.0.2.10:11435"
			f.rewriteProcess(t, func(raw map[string]any) { raw["endpoint"] = f.request.Endpoint })
		},
	}, {
		name: "wrong candidate process model digest",
		mutate: func(f *candidateIdentityFixture) {
			f.rewriteProcess(t, func(raw map[string]any) { raw["model_sha256"] = strings.Repeat("0", 64) })
		},
	}, {
		name: "wrong served model identity",
		mutate: func(f *candidateIdentityFixture) {
			f.rewriteProcess(t, func(raw map[string]any) { raw["served_id"] = "different/model" })
		},
	}, {
		name: "runtime build pin mismatch",
		mutate: func(f *candidateIdentityFixture) {
			f.rewriteBuild(t, func(raw map[string]any) { raw["binary_sha256"] = strings.Repeat("0", 64) })
		},
	}, {
		name: "active model import receipt",
		mutate: func(f *candidateIdentityFixture) {
			f.rewriteImport(t, func(raw map[string]any) { raw["active_for_runtime"] = true })
		},
	}, {
		name: "import model name differs from served ID",
		mutate: func(f *candidateIdentityFixture) {
			f.rewriteImport(t, func(raw map[string]any) {
				model := raw["model"].(map[string]any)
				model["served_id"] = "different-candidate"
			})
		},
	}}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newCandidateIdentityFixture(t)
			tc.mutate(&f)
			if _, err := BuildCandidateIdentityEnvelope(f.request, f.now); err == nil {
				t.Fatal("mismatched candidate identity was accepted")
			}
		})
	}
}

func TestBuildCandidateIdentityEnvelopeRejectsNonCanonicalOrSymlinkReceipt(t *testing.T) {
	f := newCandidateIdentityFixture(t)
	f.request.BuildReceiptRef = filepath.Dir(f.request.BuildReceiptRef) + "/../" + filepath.Base(filepath.Dir(f.request.BuildReceiptRef)) + "/" + filepath.Base(f.request.BuildReceiptRef)
	if _, err := BuildCandidateIdentityEnvelope(f.request, f.now); err == nil || !strings.Contains(err.Error(), "canonical absolute") {
		t.Fatalf("non-canonical build receipt error = %v", err)
	}

	f = newCandidateIdentityFixture(t)
	symlinkPath := filepath.Join(filepath.Dir(f.request.ProcessReceiptRef), "process-link.json")
	if err := os.Symlink(f.request.ProcessReceiptRef, symlinkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	f.request.ProcessReceiptRef = symlinkPath
	if _, err := BuildCandidateIdentityEnvelope(f.request, f.now); err == nil || !strings.Contains(err.Error(), "non-symlink") {
		t.Fatalf("symlink process receipt error = %v", err)
	}
}

type candidateIdentityFixture struct {
	request     CandidateIdentityRequest
	modelSHA    string
	defaultPath string
	activePath  string
	now         time.Time
}

func newCandidateIdentityFixture(t *testing.T) candidateIdentityFixture {
	t.Helper()
	root := t.TempDir()
	modelPath := filepath.Join(root, "candidate.gguf")
	modelBytes := []byte("candidate fixture bytes; never a real model")
	writeFixture(t, modelPath, modelBytes, 0o600)
	modelHash := sha256.Sum256(modelBytes)
	modelSHA := hex.EncodeToString(modelHash[:])
	model := ModelRecord{
		Name: "sensenova/loop-9b:q4_k_m", ServedID: "sensenova/loop-9b:q4_k_m",
		Path: modelPath, SHA256: modelSHA, SizeBytes: int64(len(modelBytes)),
		Rights: RightsMetadata{License: "unknown", EvidenceURL: "https://example.invalid/model-card", EvidenceRev: "fixture-revision"},
	}
	importPath := filepath.Join(root, "candidate-import.json")
	writeJSONFixture(t, importPath, map[string]any{
		"status": "ready", "artifact_sha256": modelSHA, "artifact_bytes": len(modelBytes),
		"model_path": modelPath, "model": model, "active_for_runtime": false,
	})

	executablePath := filepath.Join(root, "llama-server")
	executableBytes := []byte("fixture server; never executed")
	writeFixture(t, executablePath, executableBytes, 0o700)
	executableHash := sha256.Sum256(executableBytes)
	executableSHA := hex.EncodeToString(executableHash[:])
	commit := "0123456789abcdef0123456789abcdef01234567"
	pin := RuntimePin{SourceCommit: commit, Version: "fixture-v1", ExecutablePath: executablePath, ExecutableSHA256: executableSHA}
	buildPath := filepath.Join(root, "build.json")
	writeJSONFixture(t, buildPath, map[string]any{"status": "ready", "source_commit": commit, "runtime_version": pin.Version, "binary_sha256": executableSHA})
	processPath := filepath.Join(root, "process.json")
	writeJSONFixture(t, processPath, map[string]any{
		"child_pid": 12345, "child_incarnation": "fixture-process-incarnation", "executable_sha256": executableSHA,
		"model_sha256": modelSHA, "served_id": model.ServedID, "endpoint": "http://127.0.0.1:11435",
	})
	defaultPath := filepath.Join(root, "opencode-default.json")
	activePath := filepath.Join(root, "active-model.json")
	writeFixture(t, defaultPath, []byte(`{"model":"ollama/incumbent"}`), 0o600)
	writeFixture(t, activePath, []byte(`{"model":"ollama/incumbent","active_for_runtime":true}`), 0o600)
	now := time.Now().UTC()
	return candidateIdentityFixture{
		modelSHA: modelSHA, defaultPath: defaultPath, activePath: activePath, now: now,
		request: CandidateIdentityRequest{
			RuntimeID: "llama-cpp-server", RuntimePin: pin,
			ModelImportReceiptRef: importPath, ModelReceiptRef: importPath,
			BuildReceiptRef: buildPath, ProcessReceiptRef: processPath,
			Endpoint: "http://127.0.0.1:11435", Placement: "cpu", Slots: 1, ContextTokens: 4096,
			Lease: Lease{ReservationID: "candidate-reservation", ClaimID: "candidate-claim", RequestedBytes: 4 << 30, AdmittedBytes: 5 << 30, ExpiresAt: now.Add(time.Minute)},
		},
	}
}

func (f *candidateIdentityFixture) rewriteJSON(t *testing.T, path string, mutate func(map[string]any)) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	mutate(raw)
	writeJSONFixture(t, path, raw)
}

func (f *candidateIdentityFixture) rewriteProcess(t *testing.T, mutate func(map[string]any)) {
	f.rewriteJSON(t, f.request.ProcessReceiptRef, mutate)
}

func (f *candidateIdentityFixture) rewriteBuild(t *testing.T, mutate func(map[string]any)) {
	f.rewriteJSON(t, f.request.BuildReceiptRef, mutate)
}

func (f *candidateIdentityFixture) rewriteImport(t *testing.T, mutate func(map[string]any)) {
	f.rewriteJSON(t, f.request.ModelImportReceiptRef, mutate)
}

func writeJSONFixture(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, path, data, 0o600)
}

func writeFixture(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(fmt.Errorf("write fixture %s: %w", path, err))
	}
}
