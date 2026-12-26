package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerifyReadinessBindsPinnedArtifactBuildLeaseAndServedModel(t *testing.T) {
	f := newFixture(t, "sensenova-loop-9b-q4_k_m")
	server := modelServer("SenseNova-Loop-9B-Q4_K_M", http.StatusOK)
	defer server.Close()
	f.observed.Endpoint = server.URL

	got, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err != nil {
		t.Fatalf("VerifyReadiness: %v", err)
	}
	if got.ModelSHA256 != f.model.SHA256 || got.RuntimeCommit != f.pin.SourceCommit || got.CapacityClaimID != f.lease.ClaimID || got.Incarnation != f.observed.Process.Incarnation {
		t.Fatalf("readiness receipt lost lineage: %+v", got)
	}
}

func TestVerifyReadinessRejectsHealthyEndpointServingWrongModel(t *testing.T) {
	f := newFixture(t, "model")
	server := modelServer("different-model", http.StatusOK)
	defer server.Close()
	f.observed.Endpoint = server.URL

	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "served model identity mismatch") {
		t.Fatalf("VerifyReadiness error = %v, want wrong served-model rejection", err)
	}
}

func TestVerifyReadinessRejectsNonLoopbackEndpoint(t *testing.T) {
	f := newFixture(t, "model")
	f.observed.Endpoint = "http://192.0.2.10:8080"
	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "numeric loopback") {
		t.Fatalf("VerifyReadiness error = %v, want non-loopback rejection", err)
	}
}

func TestVerifyReadinessRejectsModelDigestMismatch(t *testing.T) {
	f := newFixture(t, "model")
	server := modelServer(f.model.ServedID, http.StatusOK)
	defer server.Close()
	f.observed.Endpoint = server.URL
	f.model.SHA256 = strings.Repeat("0", 64)

	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "model artifact SHA-256 mismatch") {
		t.Fatalf("VerifyReadiness error = %v, want artifact digest rejection", err)
	}
}

func TestVerifyReadinessRejectsExpiredLease(t *testing.T) {
	f := newFixture(t, "model")
	f.lease.ExpiresAt = f.now
	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("VerifyReadiness error = %v, want expired lease rejection", err)
	}
}

func TestVerifyReadinessRejectsLeaseExpiringDuringProbe(t *testing.T) {
	f := newFixture(t, "model")
	f.lease.ExpiresAt = time.Now().Add(40 * time.Millisecond)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			time.Sleep(80 * time.Millisecond)
			_, _ = fmt.Fprintf(w, `{"data":[{"id":%q}]}`, f.model.ServedID)
			return
		}
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	f.observed.Endpoint = server.URL
	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, time.Now())
	if err == nil || !strings.Contains(err.Error(), "expired during readiness") {
		t.Fatalf("VerifyReadiness error = %v, want lease-expiry-during-probe rejection", err)
	}
}

func TestVerifyReadinessRejectsMissingProcessIdentity(t *testing.T) {
	f := newFixture(t, "model")
	f.observed.Process.Incarnation = ""
	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "process identity is missing") {
		t.Fatalf("VerifyReadiness error = %v, want missing process identity rejection", err)
	}
}

func TestVerifyReadinessRejectsHealthyEndpointWithFailedHealth(t *testing.T) {
	f := newFixture(t, "model")
	server := modelServer(f.model.ServedID, http.StatusServiceUnavailable)
	defer server.Close()
	f.observed.Endpoint = server.URL
	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "HTTP status 503") {
		t.Fatalf("VerifyReadiness error = %v, want health rejection", err)
	}
}

func TestModelRecordRejectsUnsafeNameAndNonExactPath(t *testing.T) {
	f := newFixture(t, "model")
	f.model.Name = "../model"
	if err := f.model.Validate(); err == nil {
		t.Fatal("unsafe model name was accepted")
	}
	f.model.Name = "model"
	f.model.Path = filepath.Dir(f.model.Path) + "/../" + filepath.Base(filepath.Dir(f.model.Path)) + "/" + filepath.Base(f.model.Path)
	if err := f.model.Validate(); err == nil {
		t.Fatal("non-canonical model path was accepted")
	}
}

func TestValidateModelIDAllowsHierarchicalIDsWithoutPathTraversal(t *testing.T) {
	if err := ValidateModelID("sensenova/loop-9b:q4_k_m"); err != nil {
		t.Fatalf("valid hierarchical model ID rejected: %v", err)
	}
	for _, bad := range []string{"../x", "a/../../x", "a//b", "/absolute", `a\\b`, "a/./b", strings.Repeat("a", 129)} {
		if err := ValidateModelID(bad); err == nil {
			t.Errorf("unsafe model ID %q was accepted", bad)
		}
	}
}

func TestCommitPreparedSelectionPreservesPreviousSelectionOnReadinessFailure(t *testing.T) {
	f := newFixture(t, "model")
	server := modelServer("wrong-model", http.StatusOK)
	defer server.Close()
	f.observed.Endpoint = server.URL
	store := &fakeSelectionStore{selected: "ollama/incumbent"}

	_, err := CommitPreparedSelection(context.Background(), store, f.model, f.pin, f.lease, f.observed, nil, f.now)
	if err == nil {
		t.Fatal("wrong-model readiness unexpectedly committed")
	}
	if store.selected != "ollama/incumbent" || store.commits != 0 {
		t.Fatalf("selection changed after readiness failure: selected=%q commits=%d", store.selected, store.commits)
	}
}

func TestCommitPreparedSelectionPreservesPreviousSelectionOnAtomicWriteFailure(t *testing.T) {
	f := newFixture(t, "model")
	server := modelServer(f.model.ServedID, http.StatusOK)
	defer server.Close()
	f.observed.Endpoint = server.URL
	store := &fakeSelectionStore{selected: "ollama/incumbent", commitErr: errors.New("injected atomic write failure")}

	_, err := CommitPreparedSelection(context.Background(), store, f.model, f.pin, f.lease, f.observed, nil, f.now)
	if err == nil || !strings.Contains(err.Error(), "atomic write failure") {
		t.Fatalf("CommitPreparedSelection error = %v, want write failure", err)
	}
	if store.selected != "ollama/incumbent" {
		t.Fatalf("selection changed after atomic write failure: %q", store.selected)
	}
}

func TestVerifyReadinessRejectsRuntimeExecutableDigestDrift(t *testing.T) {
	f := newFixture(t, "model")
	server := modelServer(f.model.ServedID, http.StatusOK)
	defer server.Close()
	f.observed.Endpoint = server.URL
	if err := os.WriteFile(f.pin.ExecutablePath, []byte("changed executable"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := VerifyReadiness(context.Background(), nil, f.model, f.pin, f.lease, f.observed, f.now)
	if err == nil || !strings.Contains(err.Error(), "runtime executable SHA-256 mismatch") {
		t.Fatalf("VerifyReadiness error = %v, want runtime digest rejection", err)
	}
}

type fixture struct {
	model    ModelRecord
	pin      RuntimePin
	lease    Lease
	observed Observation
	now      time.Time
}

func newFixture(t *testing.T, name string) fixture {
	t.Helper()
	root := t.TempDir()
	modelPath := filepath.Join(root, "model.gguf")
	modelBytes := []byte("fixture gguf bytes; never a real model")
	if err := os.WriteFile(modelPath, modelBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	runtimePath := filepath.Join(root, "llama-server")
	runtimeBytes := []byte("fixture executable; never executed")
	if err := os.WriteFile(runtimePath, runtimeBytes, 0o700); err != nil {
		t.Fatal(err)
	}
	modelSHA := sha256.Sum256(modelBytes)
	runtimeSHA := sha256.Sum256(runtimeBytes)
	now := time.Now().UTC()
	return fixture{
		model: ModelRecord{
			Name: name, ServedID: "SenseNova-Loop-9B-Q4_K_M", Path: modelPath,
			SHA256: hex.EncodeToString(modelSHA[:]), SizeBytes: int64(len(modelBytes)),
			Rights: RightsMetadata{License: "unknown", EvidenceURL: "https://example.invalid/model-card"},
		},
		pin:   RuntimePin{SourceCommit: "0123456789abcdef0123456789abcdef01234567", Version: "fixture-version", ExecutablePath: runtimePath, ExecutableSHA256: hex.EncodeToString(runtimeSHA[:])},
		lease: Lease{ReservationID: "reservation-1", ClaimID: "claim-1", RequestedBytes: 1024, AdmittedBytes: 2048, ExpiresAt: now.Add(time.Minute)},
		observed: Observation{
			Process:  ProcessIdentity{PID: 12345, Incarnation: "boot:pid:start", ExecutablePath: runtimePath, ExecutableSHA256: hex.EncodeToString(runtimeSHA[:]), Running: true},
			Endpoint: "http://127.0.0.1:8080", Version: "fixture-version", SourceCommit: "0123456789abcdef0123456789abcdef01234567", Placement: "cpu",
		},
		now: now,
	}
}

func modelServer(modelID string, healthStatus int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(healthStatus)
			_, _ = fmt.Fprint(w, `{}`)
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"data":[{"id":%q}]}`, modelID)
		default:
			http.NotFound(w, r)
		}
	}))
}

type fakeSelectionStore struct {
	selected  string
	commits   int
	commitErr error
}

func (s *fakeSelectionStore) Current() (string, error) { return s.selected, nil }

func (s *fakeSelectionStore) CommitAtomically(modelID string) error {
	s.commits++
	if s.commitErr != nil {
		return s.commitErr
	}
	s.selected = modelID
	return nil
}
