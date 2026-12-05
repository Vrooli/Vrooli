package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
)

type importLease struct {
	receipt    capacity.DiskJobReceipt
	samples    []int64
	complete   bool
	heartbeats int
}

func (l *importLease) Heartbeat(context.Context) error { l.heartbeats++; return nil }
func (l *importLease) Observe(context.Context) (capacity.DiskJobHeadroom, error) {
	return capacity.DiskJobHeadroom{}, nil
}
func (l *importLease) Extend(context.Context, []capacity.DiskJobPath) (capacity.DiskJobReceipt, error) {
	return l.receipt, nil
}
func (l *importLease) SamplePath(_ context.Context, _ string, b, _ int64) (capacity.DiskJobReceipt, error) {
	l.samples = append(l.samples, b)
	return l.receipt, nil
}
func (l *importLease) Complete(context.Context) (capacity.DiskJobReceipt, error) {
	l.complete = true
	l.receipt.Status = "completed"
	return l.receipt, nil
}
func (l *importLease) Release(context.Context) error        { l.receipt.Status = "released"; return nil }
func (l *importLease) Reservation() capacity.DiskJobReceipt { return l.receipt }

type importAdmitter struct {
	lease   *importLease
	request capacity.DiskJobRequest
	err     error
}

func (a *importAdmitter) ReserveDiskJob(_ context.Context, r capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	a.request = r
	if a.err != nil {
		return nil, a.err
	}
	a.lease.receipt = capacity.DiskJobReceipt{ID: "job-1", OwnerID: r.OwnerID, JobID: r.JobID, Status: "active", Paths: []capacity.DiskJobPathReceipt{{Path: r.Paths[0].Path}}}
	return a.lease, nil
}

func TestImportGGUFUsesAdmittedDigestBoundManagedOwnerAndPreservesSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "candidate.gguf")
	raw := []byte("GGUF-fixture-payload")
	if err := os.WriteFile(source, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	digestText := hex.EncodeToString(digest[:])
	manifestPath := filepath.Join(root, "manifests", ensure.RegistryHost, "library", "candidate", "q4")
	var created bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/blobs/sha256:" + digestText:
			if r.Method != http.MethodPost {
				t.Errorf("blob method=%s", r.Method)
			}
			got, _ := io.ReadAll(r.Body)
			if string(got) != string(raw) {
				t.Errorf("blob=%q", got)
			}
			w.WriteHeader(http.StatusCreated)
		case "/api/create":
			var body struct {
				Model  string            `json:"model"`
				Files  map[string]string `json:"files"`
				Stream *bool             `json:"stream"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("create decode: %v", err)
			}
			if body.Model != "candidate:q4" || body.Files["candidate.gguf"] != "sha256:"+digestText || body.Stream == nil || *body.Stream {
				t.Errorf("create body=%+v", body)
			}
			if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
				t.Fatal(err)
			}
			manifest := map[string]any{"config": map[string]any{"digest": "sha256:config", "size": 1}, "layers": []any{map[string]any{"digest": "sha256:" + digestText, "size": len(raw)}}}
			data, _ := json.Marshal(manifest)
			if err := os.WriteFile(manifestPath, data, 0o600); err != nil {
				t.Fatal(err)
			}
			created = true
			_, _ = io.WriteString(w, `{"status":"success"}`)
		case "/api/tags":
			if created {
				manifestBytes, _ := os.ReadFile(manifestPath)
				manifestHash := sha256.Sum256(manifestBytes)
				payload, _ := json.Marshal(map[string]any{"models": []map[string]any{{"name": "candidate:q4", "size": len(raw), "digest": "sha256:" + hex.EncodeToString(manifestHash[:])}}})
				_, _ = w.Write(payload)
			} else {
				_, _ = io.WriteString(w, `{"models":[]}`)
			}
		case "/api/delete":
			created = false
			_ = os.Remove(manifestPath)
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	lease := &importLease{receipt: capacity.DiskJobReceipt{ID: "job-1", OwnerID: ollamaImportDiskOwner, Status: "active"}}
	admitter := &importAdmitter{lease: lease}
	mutation := ensure.ManagedModelMutation{Client: &ensure.Client{BaseURL: server.URL, HTTP: server.Client()}, ModelRoot: root, Verify: func(context.Context) error { return nil }}
	reads := 0
	deps := GGUFImportDeps{PrepareMutation: func(context.Context) (ensure.ManagedModelMutation, error) { return mutation, nil }, ReserveDiskJob: admitter.ReserveDiskJob, StoreBytes: func(string) (int64, error) {
		reads++
		if reads == 1 {
			return 0, nil
		}
		return int64(len(raw)), nil
	}}
	receipt, err := ImportGGUF(context.Background(), source, "candidate:q4", digestText, "Apache-2.0", "https://huggingface.co/example", deps)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, _ := os.ReadFile(manifestPath)
	manifestHash := sha256.Sum256(manifestBytes)
	if receipt.Status != "ready" || receipt.ArtifactSHA256 != digestText || receipt.ArtifactBytes != int64(len(raw)) || receipt.ManifestDigest != "sha256:"+hex.EncodeToString(manifestHash[:]) || receipt.DiskJob.Status != "completed" {
		t.Fatalf("receipt=%+v", receipt)
	}
	if !lease.complete || len(lease.samples) != 2 || !created {
		t.Fatalf("lease=%+v created=%t", lease, created)
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != string(raw) {
		t.Fatalf("source changed: %q err=%v", got, err)
	}
	if admitter.request.OwnerID != ollamaImportDiskOwner || admitter.request.Paths[0].PeakBytes < 2*int64(len(raw)) {
		t.Fatalf("disk admission=%+v", admitter.request)
	}
}

func TestImportGGUFRejectsDigestCollisionAndInvalidNameBeforeAdmission(t *testing.T) {
	for _, tc := range []struct {
		name, model, digest string
		want                string
	}{
		{"invalid-name", "../../bad:q4", strings.Repeat("a", 64), "simple lowercase"},
		{"invalid-digest", "candidate:q4", "bad", "64-character"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ImportGGUF(context.Background(), "", tc.model, tc.digest, "", "", GGUFImportDeps{})
			if err == nil || !strings.Contains(err.Error(), tc.want) || got.Status != "failed" {
				t.Fatalf("receipt=%+v err=%v", got, err)
			}
		})
	}
}

func TestImportGGUFAdmissionFailureDoesNotUploadOrAlterSource(t *testing.T) {
	raw := []byte("GGUF-fixture")
	source := filepath.Join(t.TempDir(), "x.gguf")
	_ = os.WriteFile(source, raw, 0o600)
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			_, _ = io.WriteString(w, `{"models":[]}`)
			return
		}
		t.Errorf("unexpected request before admission: %s", r.URL.Path)
	}))
	defer server.Close()
	admitter := &importAdmitter{lease: &importLease{}, err: errors.New("disk floor")}
	mutation := ensure.ManagedModelMutation{Client: &ensure.Client{BaseURL: server.URL, HTTP: server.Client()}, ModelRoot: t.TempDir(), Verify: func(context.Context) error { return nil }}
	deps := GGUFImportDeps{PrepareMutation: func(context.Context) (ensure.ManagedModelMutation, error) { return mutation, nil }, ReserveDiskJob: admitter.ReserveDiskJob, StoreBytes: func(string) (int64, error) { return 0, nil }}
	receipt, err := ImportGGUF(context.Background(), source, "candidate:q4", digest, "", "", deps)
	if err == nil || !strings.Contains(err.Error(), "reserve shared model-store capacity") || receipt.Stage != "disk-admission" {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
}

func TestImportGGUFRollsBackOnlyExactNewTagAfterOwnerRecheckFailure(t *testing.T) {
	raw := []byte("GGUF-rollback-payload")
	source := filepath.Join(t.TempDir(), "candidate.gguf")
	if err := os.WriteFile(source, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	root := t.TempDir()
	manifestPath := filepath.Join(root, "manifests", ensure.RegistryHost, "library", "candidate", "q4")
	created, deleted := false, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/blobs/sha256:" + digest:
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusCreated)
		case "/api/create":
			if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(map[string]any{"layers": []any{map[string]any{"digest": "sha256:" + digest, "size": len(raw)}}})
			if err := os.WriteFile(manifestPath, body, 0o600); err != nil {
				t.Fatal(err)
			}
			created = true
			_, _ = io.WriteString(w, `{"status":"success"}`)
		case "/api/tags":
			if !created || deleted {
				_, _ = io.WriteString(w, `{"models":[]}`)
				return
			}
			manifest, _ := os.ReadFile(manifestPath)
			mh := sha256.Sum256(manifest)
			payload, _ := json.Marshal(map[string]any{"models": []any{map[string]any{"name": "candidate:q4", "size": len(raw), "digest": "sha256:" + hex.EncodeToString(mh[:])}}})
			_, _ = w.Write(payload)
		case "/api/delete":
			deleted = true
			_ = os.Remove(manifestPath)
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	lease := &importLease{receipt: capacity.DiskJobReceipt{ID: "job-rollback", OwnerID: ollamaImportDiskOwner, Status: "active"}}
	admitter := &importAdmitter{lease: lease}
	verifyCount := 0
	mutation := ensure.ManagedModelMutation{Client: &ensure.Client{BaseURL: server.URL, HTTP: server.Client()}, ModelRoot: root, Verify: func(context.Context) error {
		verifyCount++
		if verifyCount == 4 {
			return errors.New("managed process changed after creation")
		}
		return nil
	}}
	reads := 0
	deps := GGUFImportDeps{PrepareMutation: func(context.Context) (ensure.ManagedModelMutation, error) { return mutation, nil }, ReserveDiskJob: admitter.ReserveDiskJob, StoreBytes: func(string) (int64, error) {
		reads++
		if reads == 1 {
			return 0, nil
		}
		return int64(len(raw)), nil
	}}
	receipt, err := ImportGGUF(context.Background(), source, "candidate:q4", digest, "", "", deps)
	if err == nil || receipt.Stage != "managed-owner" {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	if !deleted || created && len(lease.samples) == 0 || !strings.Contains(receipt.Rollback, "deleted tag proven") || !lease.complete {
		t.Fatalf("receipt=%+v deleted=%t lease=%+v", receipt, deleted, lease)
	}
	if !receipt.UnreferencedBlobPossible {
		t.Fatal("expected receipt to retain the possibility of an unreferenced content-addressed blob")
	}
}

func TestVerifyImportedGGUFBindsRewrittenLayerAndSourceBlob(t *testing.T) {
	root := t.TempDir()
	source := []byte("GGUF-source-payload")
	rewritten := []byte("GGUF-rewrit-payload")
	if len(source) != len(rewritten) {
		t.Fatalf("fixture sizes differ: %d != %d", len(source), len(rewritten))
	}
	sourceDigest := sha256.Sum256(source)
	layerDigest := sha256.Sum256(rewritten)
	sourceHex := hex.EncodeToString(sourceDigest[:])
	layerHex := hex.EncodeToString(layerDigest[:])
	manifestPath := filepath.Join(root, "manifests", ensure.RegistryHost, "library", "candidate", "q4")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"config": map[string]any{"digest": "sha256:config", "size": 1},
		"layers": []any{map[string]any{
			"mediaType": "application/vnd.ollama.image.model",
			"digest":    "sha256:" + layerHex,
			"size":      len(source),
		}},
	}
	manifestBytes, _ := json.Marshal(manifest)
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	blobs := filepath.Join(root, "blobs")
	if err := os.MkdirAll(blobs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobs, "sha256-"+sourceHex), source, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobs, "sha256-"+layerHex), rewritten, 0o600); err != nil {
		t.Fatal(err)
	}
	manifestHash := sha256.Sum256(manifestBytes)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		payload, _ := json.Marshal(map[string]any{"models": []map[string]any{{
			"name": "candidate:q4", "size": len(source), "digest": "sha256:" + hex.EncodeToString(manifestHash[:]),
		}}})
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	client := &ensure.Client{BaseURL: server.URL, HTTP: server.Client()}
	digest, layer, wasRewritten, err := verifyImportedGGUF(root, client, context.Background(), "candidate:q4", sourceHex, int64(len(source)))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if digest != "sha256:"+hex.EncodeToString(manifestHash[:]) || layer != "sha256:"+layerHex || !wasRewritten {
		t.Fatalf("digest=%s layer=%s rewritten=%t", digest, layer, wasRewritten)
	}
	if err := os.Remove(filepath.Join(blobs, "sha256-"+sourceHex)); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := verifyImportedGGUF(root, client, context.Background(), "candidate:q4", sourceHex, int64(len(source))); err == nil {
		t.Fatal("verification accepted a rewritten layer without the source blob")
	}
}
