package models

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/modelretention"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/policy"
)

const (
	fallbackDigest = "46e0c10c039e019119339687c3c1757cc81b9da49709a3b3924863ba87ca666e"
	fallbackSize   = 4920753328
)

// fakeStore is an Ollama daemon with tags, ps and DELETE /api/delete.
type fakeStore struct {
	mu      sync.Mutex
	tags    []storeTag
	loaded  []string
	deletes []string
	methods []string
}

func (f *fakeStore) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": f.tags})
		case "/api/ps":
			models := []map[string]string{}
			for _, name := range f.loaded {
				models = append(models, map[string]string{"name": name, "model": name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
		case "/api/generate":
			var body struct {
				Model     string `json:"model"`
				KeepAlive *int   `json:"keep_alive"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.KeepAlive == nil || *body.KeepAlive != 0 {
				http.Error(w, "explicit unload required", http.StatusBadRequest)
				return
			}
			f.loaded = slices.DeleteFunc(f.loaded, func(name string) bool { return name == body.Model })
		case "/api/delete":
			f.methods = append(f.methods, r.Method)
			if r.Method != http.MethodDelete {
				http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
				return
			}
			var body struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.deletes = append(f.deletes, body.Model)
			kept := f.tags[:0]
			for _, tag := range f.tags {
				if tag.Name != body.Model {
					kept = append(kept, tag)
				}
			}
			f.tags = kept
		default:
			http.NotFound(w, r)
		}
	})
}

func retentionPolicy() policy.Policy {
	return policy.Policy{Roles: map[string]policy.Role{
		"code.local": {Model: "gemma4:12b", Fallbacks: []string{"llama3.1:8b"}},
	}}
}

type retentionHarness struct {
	store  *fakeStore
	deps   RetentionDeps
	paths  modelretention.Paths
	server *httptest.Server
}

func newRetentionHarness(t *testing.T) *retentionHarness {
	t.Helper()
	store := &fakeStore{tags: []storeTag{
		{Name: "llama3.1:8b", Size: fallbackSize, Digest: fallbackDigest, ModifiedAt: time.Date(2025, 8, 18, 0, 0, 0, 0, time.UTC)},
		{Name: "gemma4:12b", Size: 7556508396, Digest: strings.Repeat("a", 64)},
	}}
	server := httptest.NewServer(store.handler())
	t.Cleanup(server.Close)
	home := t.TempDir()
	paths, err := modelretention.StorePathsAt(home, "ollama")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "models")
	manifest := filepath.Join(root, "manifests", "registry.ollama.ai", "library", "llama3.1", "8b")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"config":{"digest":"sha256:c","size":500},"layers":[{"digest":"sha256:w","size":4920752828}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := &retentionHarness{store: store, paths: paths, server: server}
	h.deps = RetentionDeps{
		PublicStore: func() (*StoreClient, error) { return &StoreClient{BaseURL: server.URL, HTTP: server.Client()}, nil },
		ModelRoot:   func() (string, error) { return root, nil },
		PrepareMutation: func(context.Context) (ensure.ManagedModelMutation, error) {
			return ensure.ManagedModelMutation{
				Client:    &ensure.Client{BaseURL: server.URL, HTTP: server.Client()},
				ModelRoot: root,
				Verify:    func(context.Context) error { return nil },
				Release:   func() {},
			}, nil
		},
		Paths:      func() (modelretention.Paths, error) { return paths, nil },
		LoadPolicy: func() (policy.Policy, error) { return retentionPolicy(), nil },
		Now:        func() time.Time { return time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC) },
	}
	return h
}

func (h *retentionHarness) evict(t *testing.T, name string) modelretention.EvictResult {
	t.Helper()
	result, err := evictModel(context.Background(), h.deps, evictRequest{Name: name, Digest: fallbackDigest, Size: fallbackSize, RequestedBy: "test"}, false)
	if err != nil {
		t.Fatalf("evict %s: %v", name, err)
	}
	return result
}

func (h *retentionHarness) assertNothingDeleted(t *testing.T) {
	t.Helper()
	if len(h.store.deletes) != 0 || len(h.store.methods) != 0 {
		t.Fatalf("delete reached the daemon: %v", h.store.deletes)
	}
	if _, err := os.Stat(h.paths.ReceiptsFile); err == nil {
		t.Fatal("a refused eviction must not write a receipt")
	}
}

func TestRequiredAtDemotesColdRolePrimariesButKeepsPins(t *testing.T) {
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	p := policy.Policy{
		Roles: map[string]policy.Role{
			"hot":    {Model: "hot:1b"},
			"cold":   {Model: "cold:1b"},
			"pinned": {Model: "pin:1b"},
		},
		Models:    map[string]policy.Model{"hot:1b": {}, "cold:1b": {}, "pin:1b": {}},
		Retention: policy.Retention{Pinned: []string{"pin:1b"}, ColdAfter: "24h"},
	}
	last := map[string]time.Time{
		"hot:1b":  now.Add(-time.Hour),
		"cold:1b": now.Add(-48 * time.Hour),
		"pin:1b":  now.Add(-48 * time.Hour),
	}
	required := requiredAt(p, last, now.Add(-30*24*time.Hour), now)
	if _, ok := required["hot:1b"]; !ok {
		t.Fatal("a recently used role primary must stay required")
	}
	if _, ok := required["cold:1b"]; ok {
		t.Fatal("a role primary cold beyond cold_after must be demoted")
	}
	if _, ok := required["pin:1b"]; !ok {
		t.Fatal("a pinned model must never be demoted")
	}
	if unknown := requiredAt(p, last, time.Time{}, now); len(unknown) != 3 {
		t.Fatalf("unknown usage must fail closed, got %v", unknown)
	}
	p.Retention.ColdAfter = ""
	if all := requiredAt(p, last, now.Add(-30*24*time.Hour), now); len(all) != 3 {
		t.Fatalf("an empty cold_after must keep every static requirement, got %v", all)
	}
}

func TestEvictRefusesALoadedModel(t *testing.T) {
	h := newRetentionHarness(t)
	h.store.loaded = []string{"llama3.1:8b"}
	if got := h.evict(t, "llama3.1:8b"); got.Refused != "model is loaded in memory" || got.Evicted {
		t.Fatalf("result = %+v", got)
	}
	h.assertNothingDeleted(t)
}

// Residency is checked first, so a live proof can target a loaded model with
// a wrong digest: whichever check runs, nothing can be deleted.
func TestEvictRefusesALoadedModelBeforeLookingAtItsIdentity(t *testing.T) {
	h := newRetentionHarness(t)
	h.store.loaded = []string{"gemma4:12b"}
	h.deps.PrepareMutation = func(context.Context) (ensure.ManagedModelMutation, error) {
		t.Fatal("a refusal on the public pass must not take the lifecycle lock")
		return ensure.ManagedModelMutation{}, nil
	}
	result, err := evictModel(context.Background(), h.deps, evictRequest{Name: "gemma4:12b", Digest: "wrong", Size: 1}, false)
	if err != nil || result.Refused != "model is loaded in memory" {
		t.Fatalf("result = %+v err=%v", result, err)
	}
	h.assertNothingDeleted(t)
}

func TestEvictRefusesWhileARequestIsInFlight(t *testing.T) {
	h := newRetentionHarness(t)
	release, err := modelretention.Fence{Dir: h.paths.FenceDir}.EnterRequest("llama3.1:8b")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got := h.evict(t, "llama3.1:8b"); !strings.Contains(got.Refused, "in flight") {
		t.Fatalf("result = %+v", got)
	}
	h.assertNothingDeleted(t)
}

func TestEvictRefusesAChangedDigestOrARequiredModel(t *testing.T) {
	h := newRetentionHarness(t)
	h.store.tags[0].Digest = strings.Repeat("b", 64)
	if got := h.evict(t, "llama3.1:8b"); !strings.Contains(got.Refused, "identity changed") {
		t.Fatalf("changed digest: %+v", got)
	}
	if got := h.evict(t, "gemma4:12b"); got.Refused != "model is required: primary model of role code.local" {
		t.Fatalf("required model: %+v", got)
	}
	h.assertNothingDeleted(t)
}

func TestEvictRefusesWhenPolicyMakesTheModelRequiredBeforeDeletion(t *testing.T) {
	h := newRetentionHarness(t)
	// The role is reassigned after the decision, while eviction waits for the
	// lifecycle lock: the policy read under the fence must see it.
	edited := false
	prepare := h.deps.PrepareMutation
	h.deps.PrepareMutation = func(ctx context.Context) (ensure.ManagedModelMutation, error) {
		edited = true
		return prepare(ctx)
	}
	h.deps.LoadPolicy = func() (policy.Policy, error) {
		p := retentionPolicy()
		if edited {
			p.Roles["chat.default"] = policy.Role{Model: "llama3.1:8b"}
		}
		return p, nil
	}
	if got := h.evict(t, "llama3.1:8b"); !strings.Contains(got.Refused, "model is required") {
		t.Fatalf("result = %+v", got)
	}
	h.assertNothingDeleted(t)
}

func TestEvictRecordsTheReacquireReceiptThenDeletes(t *testing.T) {
	h := newRetentionHarness(t)
	ctx := context.Background()
	req := evictRequest{Name: "llama3.1:8b", Digest: fallbackDigest, Size: fallbackSize, OperationID: "approved-operation", InstalledAt: h.store.tags[0].ModifiedAt}
	got, err := evictModel(ctx, h.deps, req, false)
	if err != nil || !got.Evicted || got.Refused != "" || got.FreedBytes != fallbackSize {
		t.Fatalf("result = %+v, %v", got, err)
	}
	replayed, err := evictModel(ctx, h.deps, req, false)
	if err != nil || !replayed.Evicted || replayed.FreedBytes != got.FreedBytes {
		t.Fatalf("replay: %+v %v", replayed, err)
	}
	if strings.Join(h.store.methods, ",") != http.MethodDelete || strings.Join(h.store.deletes, ",") != "llama3.1:8b" {
		t.Fatalf("delete calls: methods %v models %v", h.store.methods, h.store.deletes)
	}
	data, err := os.ReadFile(h.paths.ReceiptsFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("receipts = %q, want evicting then evicted", data)
	}
	var first, last modelretention.Receipt
	_ = json.Unmarshal([]byte(lines[0]), &first)
	_ = json.Unmarshal([]byte(lines[1]), &last)
	if first.Status != modelretention.ReceiptEvicting || last.Status != modelretention.ReceiptEvicted {
		t.Fatalf("receipt order = %s, %s", first.Status, last.Status)
	}
	if strings.Join(first.Reacquire, " ") != "resource-ollama models reacquire llama3.1:8b" || first.Bytes != fallbackSize ||
		first.Digest != fallbackDigest || first.OperationID != req.OperationID || !first.InstalledAt.Equal(req.InstalledAt) {
		t.Fatalf("receipt = %+v", first)
	}
}

func TestExactEvictionPreservesVerifiedManifestInReceipt(t *testing.T) {
	h := newRetentionHarness(t)
	req := evictRequest{Name: "llama3.1:8b", Digest: fallbackDigest, Size: fallbackSize}
	h.deps.VerifySavedManifest = func(context.Context, string, string, []byte) (int64, error) {
		return 0, errors.New("pinned blob unavailable")
	}
	got, err := evictModel(t.Context(), h.deps, req, true)
	if err != nil || got.Evicted || !strings.Contains(got.Refused, "pinned blob unavailable") {
		t.Fatalf("unrecoverable eviction: %+v, %v", got, err)
	}
	h.assertNothingDeleted(t)

	root, err := h.deps.ModelRoot()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := ensure.ReadInstalledManifest(root, req.Name)
	if err != nil {
		t.Fatal(err)
	}
	pinnedDigest, err := ensure.InstalledManifestDigest(root, req.Name)
	if err != nil {
		t.Fatal(err)
	}
	req.Digest = strings.TrimPrefix(pinnedDigest, "sha256:")
	h.store.tags[0].Digest = req.Digest
	h.deps.VerifySavedManifest = func(_ context.Context, name, digest string, manifest []byte) (int64, error) {
		if name != req.Name || digest != pinnedDigest || !bytes.Equal(manifest, saved) {
			t.Fatalf("incorrect verification inputs: %s, %s", name, digest)
		}
		return fallbackSize, nil
	}
	got, err = evictModel(t.Context(), h.deps, req, true)
	if err != nil || !got.Evicted || !got.ReacquireExact {
		t.Fatalf("exact eviction: %+v, %v", got, err)
	}
	receipt, ok, err := modelretention.LatestReceipt(h.paths.ReceiptsFile, req.Name)
	if err != nil || !ok || !receipt.ReacquireExact || !slices.Equal(got.Reacquire, receipt.Reacquire) {
		t.Fatalf("exact receipt: %+v, %v", receipt, err)
	}
	path := filepath.Join(filepath.Dir(h.paths.ReceiptsFile), "recovery-manifests", req.Digest+".json")
	if !slices.Equal(receipt.Reacquire, []string{"resource-ollama", "models", "reacquire", req.Name, "--expected-manifest-digest", pinnedDigest, "--manifest", path}) {
		t.Fatalf("restore arguments: %v", receipt.Reacquire)
	}
	if restored, err := os.ReadFile(path); err != nil || !bytes.Equal(restored, saved) {
		t.Fatalf("saved manifest differs: %v", err)
	}
	var args []string
	h.deps.Ensure = func(got []string) error {
		args = got
		return nil
	}
	handler := &Handlers{Stdout: io.Discard, Stderr: io.Discard, Retention: h.deps}
	if err := handler.Reacquire([]string{req.Name, "--timeout-seconds", "45"}); err != nil {
		t.Fatal(err)
	}
	if len(args) < 2 || !slices.Equal(args[2:], []string{"--timeout-seconds", "45", "--expected-manifest-digest", pinnedDigest, "--manifest", path}) {
		t.Fatalf("reacquire from exact receipt: %v", args)
	}
}

func TestRetentionInventoryMarksPrimariesRequiredAndCountsUniqueBytes(t *testing.T) {
	h := newRetentionHarness(t)
	h.store.loaded = []string{"gemma4:12b"}
	inv, err := buildRetentionInventory(context.Background(), h.deps)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]modelretention.InventoryModel{}
	for _, m := range inv.Models {
		byName[m.Name] = m
	}
	fallback, primary := byName["llama3.1:8b"], byName["gemma4:12b"]
	if fallback.Required || fallback.UniqueBytes != fallbackSize || fallback.ModifiedAt.IsZero() || fallback.ReacquireExact {
		t.Fatalf("fallback = %+v", fallback)
	}
	if !primary.Required || !primary.Loaded {
		t.Fatalf("primary = %+v", primary)
	}
	if inv.Schema != modelretention.InventorySchema || inv.StoreBytes != fallbackSize {
		t.Fatalf("inventory = %+v", inv)
	}
}

func TestReacquireRunsEnsureWithADocumentedDirectModelException(t *testing.T) {
	var got []string
	h := &Handlers{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Retention: RetentionDeps{
		Ensure: func(args []string) error { got = args; return nil },
		Paths:  func() (modelretention.Paths, error) { return modelretention.StorePathsAt(t.TempDir(), "ollama") },
		Now:    func() time.Time { return time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC) },
	}}
	if err := h.Reacquire([]string{"llava:7b"}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "--config-base64" {
		t.Fatalf("ensure args = %v", got)
	}
	raw, _ := base64.StdEncoding.DecodeString(got[1])
	cfg, err := ensure.ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Models) != 1 || cfg.Models[0].Ref() != "llava:7b" || cfg.Models[0].Owner != "storage-manager" || cfg.Models[0].ReviewAfter != "2027-02-21" {
		t.Fatalf("ensure config = %+v", cfg)
	}
}

func TestUnloadIdlePreservesInstalledWeightsAndRefusesActiveRequests(t *testing.T) {
	h := newRetentionHarness(t)
	h.store.loaded = []string{"llama3.1:8b", "gemma4:12b"}
	release, err := (modelretention.Fence{Dir: h.paths.FenceDir}).EnterRequest("llama3.1:8b")
	if err != nil {
		t.Fatal(err)
	}
	_, unloadErr := unloadIdle(t.Context(), h.deps, "llama3.1:8b")
	release()
	if !errors.Is(unloadErr, modelretention.ErrModelInUse) {
		t.Fatalf("active model unload: %v", unloadErr)
	}
	result, err := unloadIdle(t.Context(), h.deps, "llama3.1:8b")
	if err != nil || !result.Unloaded || result.Resident {
		t.Fatalf("idle model unload: %+v, %v", result, err)
	}
	if !slices.Equal(h.store.loaded, []string{"gemma4:12b"}) || len(h.store.tags) != 2 {
		t.Fatalf("unexpected residency or installed tags: %v, %v", h.store.loaded, h.store.tags)
	}
	h.assertNothingDeleted(t)
	if replay, err := unloadIdle(t.Context(), h.deps, "llama3.1:8b"); err != nil || replay.Unloaded || replay.Resident {
		t.Fatalf("repeated model unload: %+v, %v", replay, err)
	}
}
