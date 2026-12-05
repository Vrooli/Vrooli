package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/upstream"
)

func TestLeaseAcquireUsesOwnerIdentityAndVerifiedResidentWithoutRestart(t *testing.T) {
	p, err := policy.Load(shippedModelPolicyPath(t))
	if err != nil {
		t.Fatal(err)
	}
	role, modelName := "decide.local.accurate", p.Roles["decide.local.accurate"].Model
	model := p.Models[modelName]
	var resident atomic.Bool
	var loads, lifecycleCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": upstream.InstalledName(modelName), "digest": model.Digest}}})
		case "/api/generate":
			loads.Add(1)
			resident.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{"done": true})
		case "/api/ps":
			models := []map[string]any{}
			if resident.Load() {
				models = append(models, map[string]any{"name": upstream.InstalledName(modelName) + "@sha256:" + model.Digest, "device": "cuda:0", "size_vram": model.Placement.VRAMBytes})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	values := map[string]string{
		"OLLAYA_URL": server.URL, "OLLAYA_MODEL_POLICY_PATH": shippedModelPolicyPath(t),
		"VROOLI_RUNTIME_DIR": t.TempDir(),
	}
	getenv := func(key string) string { return values[key] }
	var output bytes.Buffer
	h := &Handlers{
		GetEnv: getenv, HTTP: server.Client(), Now: time.Now, Stdout: &output, Stderr: &bytes.Buffer{},
		LoadSlot: func(context.Context) (func(), error) { return func() {}, nil },
		CapacityAdmit: func(_ context.Context, kind string, n int64) (bool, string, error) {
			if kind != admitKindVRAM || n != model.Placement.VRAMBytes {
				t.Errorf("capacity ask = %s/%d", kind, n)
			}
			return true, "", nil
		},
		Residents: func(context.Context) ([]upstream.ResidentModel, error) {
			if !resident.Load() {
				return nil, nil
			}
			return []upstream.ResidentModel{{Name: upstream.InstalledName(modelName) + "@sha256:" + model.Digest, Device: "cuda:0", SizeVRAM: model.Placement.VRAMBytes}}, nil
		},
		RunControlPlane: func(context.Context, string, ...string) ([]byte, error) { lifecycleCalls.Add(1); return nil, nil },
	}
	h.Stdin = bytes.NewBufferString(fmt.Sprintf(`{"owner":"device-control","resource_role":%q,"max_dwell_ms":120000,"queue_timeout_ms":3000}`, role))
	if err := h.AcquireResidencyLease([]string{"--input-stdin", "--json"}); err != nil {
		t.Fatal(err)
	}
	var response residencyLeaseCommandResponse
	if err := json.Unmarshal(output.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "acquired" || response.ResourceRole != role || response.Model != modelName || response.Digest != model.Digest || response.DeclaredVRAMBytes != model.Placement.VRAMBytes || response.LeaseID == "" || response.ExpiresAtUnixMS <= time.Now().UnixMilli() || !response.MemoryObserved || response.ResidentBeforeAcquire || response.ObservedVRAMBytes != model.Placement.VRAMBytes || response.EnsureResidentMS < 0 {
		t.Fatalf("lease response = %+v", response)
	}
	if loads.Load() != 1 || lifecycleCalls.Load() != 0 {
		t.Fatalf("loads=%d lifecycle calls=%d", loads.Load(), lifecycleCalls.Load())
	}
}

func TestLeaseQueueTimeoutRefusesBeforeLoading(t *testing.T) {
	p, err := policy.Load(shippedModelPolicyPath(t))
	if err != nil {
		t.Fatal(err)
	}
	role, model := "decide.local.accurate", p.Roles["decide.local.accurate"].Model
	var loads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/generate" {
			loads.Add(1)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": upstream.InstalledName(model), "digest": p.Models[model].Digest}}})
	}))
	defer server.Close()
	values := map[string]string{"OLLAYA_URL": server.URL, "OLLAYA_MODEL_POLICY_PATH": shippedModelPolicyPath(t), "VROOLI_RUNTIME_DIR": t.TempDir()}
	h := &Handlers{GetEnv: func(key string) string { return values[key] }, HTTP: server.Client(), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
		LoadSlot: func(context.Context) (func(), error) { return nil, context.DeadlineExceeded },
		CapacityAdmit: func(context.Context, string, int64) (bool, string, error) {
			t.Fatal("capacity queried after queue timeout")
			return false, "", nil
		},
	}
	h.Stdin = bytes.NewBufferString(fmt.Sprintf(`{"owner":"device-control","resource_role":%q,"max_dwell_ms":120000,"queue_timeout_ms":3000}`, role))
	if err := h.AcquireResidencyLease([]string{"--input-stdin", "--json"}); err != nil {
		t.Fatal(err)
	}
	var response residencyLeaseCommandResponse
	if err := json.Unmarshal(h.Stdout.(*bytes.Buffer).Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "refused" || response.Reason != "queue_timeout" || loads.Load() != 0 {
		t.Fatalf("response=%+v loads=%d", response, loads.Load())
	}
}
