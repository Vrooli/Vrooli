package runtimecmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
	llamabuild "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/build"
	"github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/models"
	modelruntime "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtime"
)

func TestInactiveCandidateImportIsExactAndDoesNotTouchActivePointers(t *testing.T) {
	root := t.TempDir()
	artifactPath := filepath.Join(root, "models", "candidate.gguf")
	artifact := []byte("GGUF candidate bytes")
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifactPath, artifact, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(artifact)
	model := modelruntime.ModelRecord{Name: "candidate-q5", ServedID: "candidate-q5", Path: artifactPath, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(artifact))}
	importPath := filepath.Join(root, "runtime", "imports", "candidate-q5.json")
	if err := os.MkdirAll(filepath.Dir(importPath), 0o700); err != nil {
		t.Fatal(err)
	}
	activePath := filepath.Join(root, "runtime", "active-model.json")
	activeBody := []byte(`{"status":"ready","model":{"name":"incumbent"}}`)
	if err := os.WriteFile(activePath, activeBody, 0o600); err != nil {
		t.Fatal(err)
	}
	projectionPath := filepath.Join(root, "active-model.env")
	projection := []byte("LLAMA_CPP_MODEL_ID=incumbent\n")
	if err := os.WriteFile(projectionPath, projection, 0o600); err != nil {
		t.Fatal(err)
	}
	receipt := models.ImportReceipt{Status: "ready", ModelPath: artifactPath, Model: model, ArtifactSHA256: model.SHA256, ArtifactBytes: model.SizeBytes,
		DiskJob: capacity.DiskJobReceipt{ID: "completed-import", Status: "completed"}, ActiveForRuntime: false, ImportedAt: time.Now().UTC()}
	body, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(importPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	got, digest, err := readInactiveCandidateImport(root, importPath)
	if err != nil || got.SHA256 != model.SHA256 || len(digest) != 64 {
		t.Fatalf("read inactive import = %+v digest=%q err=%v", got, digest, err)
	}
	for path, want := range map[string][]byte{activePath: activeBody, projectionPath: projection} {
		actual, err := os.ReadFile(path)
		if err != nil || string(actual) != string(want) {
			t.Fatalf("active pointer %s changed: %q err=%v", path, actual, err)
		}
	}

	receipt.ActiveForRuntime = true
	body, _ = json.Marshal(receipt)
	if err := os.WriteFile(importPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readInactiveCandidateImport(root, importPath); err == nil || !strings.Contains(err.Error(), "inactive") {
		t.Fatalf("active receipt error=%v, want fail-closed inactive check", err)
	}

	outsideDir := filepath.Join(root, "outside")
	if err := os.MkdirAll(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}
	outsideArtifact := filepath.Join(outsideDir, "candidate.gguf")
	if err := os.WriteFile(outsideArtifact, artifact, 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "models", "nested")
	if err := os.Symlink(outsideDir, linkDir); err != nil {
		t.Skipf("symlink unavailable on this platform: %v", err)
	}
	model.Path = filepath.Join(linkDir, "candidate.gguf")
	receipt = models.ImportReceipt{Status: "ready", ModelPath: model.Path, Model: model, ArtifactSHA256: model.SHA256, ArtifactBytes: model.SizeBytes,
		DiskJob: capacity.DiskJobReceipt{ID: "completed-import", Status: "completed"}, ActiveForRuntime: false, ImportedAt: time.Now().UTC()}
	body, err = json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(importPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readInactiveCandidateImport(root, importPath); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked model ancestor error=%v, want fail-closed path rejection", err)
	}
}

func TestReadCandidateBuildRequiresCompletedOwnerBuildAndHashesReceipt(t *testing.T) {
	root := t.TempDir()
	runtimeDir := filepath.Join(root, "runtime")
	buildsRoot := filepath.Join(runtimeDir, "builds")
	buildDir := filepath.Join(buildsRoot, "fixture")
	if err := os.MkdirAll(filepath.Join(buildDir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(buildDir, "bin", "llama-server")
	binaryBody := []byte("#!/bin/sh\nprintf 'version: fixture\\n'\n")
	if err := os.WriteFile(binary, binaryBody, 0o700); err != nil {
		t.Fatal(err)
	}
	binarySHA := sha256.Sum256(binaryBody)
	receipt := llamabuild.Receipt{Schema: "llama-cpp-server.runtime-build/v1", Status: "ready", SourceRepo: llamabuild.SourceRepo, SourceCommit: llamabuild.SourceCommit,
		SourceTree: strings.Repeat("a", 40), SourceClean: true, RuntimeVersion: "version: fixture", BinaryPath: binary,
		BinarySHA256: hex.EncodeToString(binarySHA[:]), BinaryBytes: int64(len(binaryBody)), DiskJob: capacity.DiskJobReceipt{ID: "build-job-1", Status: "completed"}}
	buildReceiptPath := filepath.Join(runtimeDir, "active-build.json")
	body, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(buildReceiptPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	_, ref, pin, gotSHA, err := readCandidateBuild(root)
	if err != nil || ref != buildReceiptPath || gotSHA != digestBytes(body) || pin.ExecutableSHA256 != receipt.BinarySHA256 {
		t.Fatalf("readCandidateBuild() ref=%q pin=%+v sha=%q err=%v", ref, pin, gotSHA, err)
	}
	receipt.DiskJob.Status = "active"
	body, _ = json.Marshal(receipt)
	if err := os.WriteFile(buildReceiptPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := readCandidateBuild(root); err == nil || !strings.Contains(err.Error(), "completed owner DiskJob") {
		t.Fatalf("incomplete runtime build error=%v, want fail-closed owner receipt", err)
	}
}

func TestCandidateProcessObservationRejectsMissingOrChangedIncarnation(t *testing.T) {
	pin := modelruntime.RuntimePin{SourceCommit: "0123456789abcdef0123456789abcdef01234567", Version: "fixture", ExecutablePath: "/tmp/fixture-server", ExecutableSHA256: strings.Repeat("a", 64)}
	model := modelruntime.ModelRecord{Name: "candidate", ServedID: "candidate", Path: "/tmp/candidate.gguf", SHA256: strings.Repeat("b", 64), SizeBytes: 4}
	base := candidateProcessReceipt{serverProcessReceipt: serverProcessReceipt{Schema: "llama-cpp-server.candidate-process/v1", ParentPID: os.Getpid(), ParentIncarnation: "wrong", ChildPID: 99999999, ChildIncarnation: "missing", ExecutablePath: pin.ExecutablePath, ExecutableSHA256: pin.ExecutableSHA256, ModelPath: model.Path, ModelSHA256: model.SHA256, ServedID: model.ServedID, Endpoint: "http://127.0.0.1:11436"}}
	if _, err := observeCandidateProcess(base, pin, model, 4096); err == nil || !strings.Contains(err.Error(), "absent or has changed") {
		t.Fatalf("missing child error=%v", err)
	}
	base.ChildPID = os.Getpid()
	base.ChildIncarnation = "definitely-wrong-incarnation"
	if _, err := observeCandidateProcess(base, pin, model, 4096); err == nil || !strings.Contains(err.Error(), "changed incarnation") {
		t.Fatalf("changed child incarnation error=%v", err)
	}
}

func TestCandidateIdentityRejectsStoppedStateBeforeAnyCapacityMutation(t *testing.T) {
	root := t.TempDir()
	statePath := filepath.Join(root, "runtime", "candidates", strings.Repeat("a", 24), "candidate.json")
	state := candidateState{Schema: "llama-cpp-server.candidate/v1", CandidateID: strings.Repeat("a", 24), Status: "stopped", ImportReceiptRef: "/inactive/import.json", ProcessReceiptRef: "/candidate/process.json", BuildReceiptRef: "/runtime/active-build.json", Endpoint: "http://127.0.0.1:11436"}
	body, _ := json.Marshal(state)
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(key string) string {
		if key == "RESOURCE_DATA_DIR" {
			return root
		}
		return ""
	}
	if err := runCandidateIdentity([]string{"--candidate-id", state.CandidateID, "--json"}, env, nil, nil); err == nil || !strings.Contains(err.Error(), "not in ready state") {
		t.Fatalf("stopped candidate identity error=%v", err)
	}
}

func TestCandidateCapacityRefreshRejectsForeignClaimBeforeHeartbeat(t *testing.T) {
	candidateID := strings.Repeat("b", 24)
	owner := resourceName + ":candidate-" + candidateID
	state := candidateState{
		CandidateID:   candidateID,
		ContextTokens: 4096,
		HostCapacity: llamabuild.HostCapacityReceipt{
			RAM: llamabuild.HostClaim{ClaimID: "ram-claim", Generation: 1, OwnerID: owner + ":wrong", ResourceKind: "ram", Amount: 8 << 30, Status: "granted"},
			CPU: llamabuild.HostClaim{ClaimID: "cpu-claim", Generation: 1, OwnerID: owner + ":cpu", ResourceKind: "cpu", Amount: 4000, Status: "granted"},
		},
		Lease: modelruntime.Lease{ReservationID: candidateID, ClaimID: "ram-claim", RequestedBytes: 8 << 30, AdmittedBytes: 8 << 30, ExpiresAt: time.Now().Add(time.Minute)},
	}
	if err := refreshCandidateCapacity(&state); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("foreign candidate claim error=%v, want refusal before capacity heartbeat", err)
	}
}

func TestCandidateSupervisorStopsOnlyItsChildOnShutdown(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skipf("sleep helper unavailable: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if err := stopCandidateAndWait(cmd, done); err != nil {
		t.Fatalf("stop candidate child: %v", err)
	}
	if _, err := os.Stat("/proc/" + strconv.Itoa(cmd.Process.Pid)); err == nil {
		t.Fatal("candidate helper process remains after supervisor stop")
	}
}
