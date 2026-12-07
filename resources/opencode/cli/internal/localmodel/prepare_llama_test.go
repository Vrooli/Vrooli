package localmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"
)

const llamaTestRuntimeSHA256 = "c5c66a8e0b553a1f884d768f6ae7caeb24bc6d50317f205f301e5c8b763ace59"

type llamaScriptedRunner struct {
	calls             []string
	responses         map[string][]byte
	responseSequences map[string][][]byte
	queryErr          map[string]error
}

func (r *llamaScriptedRunner) Run(_ context.Context, name string, args []string, _ io.Writer) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, key)
	if err := r.queryErr[key]; err != nil {
		return nil, err
	}
	if sequence := r.responseSequences[key]; len(sequence) > 0 {
		body := sequence[0]
		r.responseSequences[key] = sequence[1:]
		return body, nil
	}
	if body, ok := r.responses[key]; ok {
		return body, nil
	}
	return nil, nil
}

func TestPrepareLlamaCPPRejectsHealthyEndpointWithWrongModelAndPreservesSelection(t *testing.T) {
	role, model := "code.local", "sensenova-loop-9b-q4_k_m"
	deadline := time.Now().Add(2 * time.Hour).UTC()
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: "http://127.0.0.1:11435", ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	reservation, _ := json.Marshal(llamaReservation{ID: "reservation-1", Role: role, Model: model, Requested: 12 << 30, ExpiresAt: deadline})
	lease, _ := json.Marshal(llamaLease{ReservationID: "reservation-1", ClaimID: "claim-1", Requested: 12 << 30, Admitted: 12 << 30, ExpiresAt: deadline})
	identity, _ := validIdentity()
	identity.Model = "healthy-but-wrong"
	identity.Endpoint = "http://127.0.0.1:11435"
	identity.RuntimeID = llamaServerResource
	identity.RuntimeCommit = llamaServerCommit
	identity.RuntimeSHA256 = llamaTestRuntimeSHA256
	identity.ArtifactSHA256 = llamaModelSHA256
	body, _ := json.Marshal(llamaIdentityReply{RuntimeIdentity: identity})
	runner := &llamaScriptedRunner{responses: map[string][]byte{
		"resource-llama-cpp-server models resolve --role " + role + " --json":                                                               resolution,
		"resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json":                                    reservation,
		"resource-llama-cpp-server capacity confirm-model-reservation --id reservation-1 --json":                                            lease,
		"vrooli resource start " + llamaServerResource + " --no-reclaim --capacity-claim-id claim-1 --capacity-claim-min-bytes 12884901888": []byte("started"),
		"resource-llama-cpp-server runtime identity --json":                                                                                 body,
		"resource-llama-cpp-server capacity release-model-reservation --id reservation-1 --json":                                            []byte(`{"released":true}`),
	}}
	config, configPath := newLocalConfig(t, model)
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	commits := 0
	receipt, err := Prepare(context.Background(), role, Hooks{
		Runtime: "llama-cpp", Runner: runner,
		CommitLlamaSelection: func(ctx context.Context, selectedModel, endpoint string, contextTokens int) error {
			commits++
			return config.PrepareLocalLlamaCPPContext(ctx, selectedModel, endpoint, contextTokens)
		},
	})
	if err == nil || !strings.Contains(err.Error(), "different model or artifact") {
		t.Fatalf("Prepare() error=%v receipt=%+v, want exact model identity rejection", err, receipt)
	}
	after, readErr := os.ReadFile(configPath)
	if commits != 0 || readErr != nil || !bytes.Equal(after, before) {
		t.Fatalf("failed preparation changed selection: commits=%d readErr=%v before=%s after=%s", commits, readErr, before, after)
	}
	if !containsCall(runner.calls, "resource-llama-cpp-server capacity release-model-reservation --id reservation-1 --json") {
		t.Fatal("failed preparation did not release its exact model reservation")
	}
}

func TestPrepareLlamaCPPCommitsOnlyAfterExactIdentityAndStructuredToolProbe(t *testing.T) {
	role, model := "code.local", "sensenova-loop-9b-q4_k_m"
	installLlamaEvidence(t, model)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case "/v1/models":
			_, _ = fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
		case "/v1/chat/completions":
			requests++
			w.Header().Set("Content-Type", "text/event-stream")
			if requests == 1 {
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\n", `{"model":"`+model+`","choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-1","function":{"name":"lookup_fixture","arguments":"{\"city\":\"Oslo\"}"}}]}}]}`, "[DONE]")
			} else {
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\n", `{"model":"`+model+`","choices":[{"delta":{"content":"runtime-ready"}}]}`, "[DONE]")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	deadline := time.Now().Add(2 * time.Hour).UTC()
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: server.URL, ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	reservation, _ := json.Marshal(llamaReservation{ID: "reservation-1", Role: role, Model: model, Requested: 12 << 30, ExpiresAt: deadline})
	lease, _ := json.Marshal(llamaLease{ReservationID: "reservation-1", ClaimID: "claim-1", Requested: 12 << 30, Admitted: 12 << 30, ExpiresAt: deadline})
	identity, _ := validIdentity()
	identity.RuntimeID, identity.RuntimeCommit, identity.RuntimeSHA256 = llamaServerResource, llamaServerCommit, llamaTestRuntimeSHA256
	identity.Model, identity.ArtifactSHA256, identity.Endpoint = model, llamaModelSHA256, server.URL
	body, _ := json.Marshal(llamaIdentityReply{RuntimeIdentity: identity})
	runner := &llamaScriptedRunner{responses: map[string][]byte{
		"resource-llama-cpp-server models resolve --role " + role + " --json":                                                               resolution,
		"resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json":                                    reservation,
		"resource-llama-cpp-server capacity confirm-model-reservation --id reservation-1 --json":                                            lease,
		"vrooli resource start " + llamaServerResource + " --no-reclaim --capacity-claim-id claim-1 --capacity-claim-min-bytes 12884901888": []byte("started"),
		"resource-llama-cpp-server runtime identity --json":                                                                                 body,
		"resource-llama-cpp-server capacity release-model-reservation --id reservation-1 --json":                                            []byte(`{"released":true}`),
	}}
	config, configPath := newLocalConfig(t, model)
	receipt, err := Prepare(context.Background(), role, Hooks{Runtime: "llama-cpp", Runner: runner,
		CommitLlamaSelection: func(_ context.Context, selectedModel, endpoint string, contextTokens int) error {
			if selectedModel != model || endpoint != server.URL+"/v1" || contextTokens != 4096 {
				t.Fatalf("selection input = %q %q %d", selectedModel, endpoint, contextTokens)
			}
			return config.PrepareLocalLlamaCPPContext(context.Background(), selectedModel, endpoint, contextTokens)
		},
	})
	if err != nil {
		t.Fatalf("Prepare() error=%v receipt=%+v", err, receipt)
	}
	if receipt.SelectedModel != "llama-cpp/"+model || receipt.Identity == nil || receipt.ToolReadiness == nil || requests != 2 {
		t.Fatalf("receipt=%+v requests=%d", receipt, requests)
	}
	if countCall(runner.calls, "resource-llama-cpp-server runtime identity --json") != 2 {
		t.Fatalf("runtime identity must be re-read after the tool probe: %v", runner.calls)
	}
	assertBoundToolReadiness(t, receipt, model)
	assertSelectedLocalConfig(t, configPath, "llama-cpp/"+model)
	confirmed := callIndex(runner.calls, "resource-llama-cpp-server capacity confirm-model-reservation --id reservation-1 --json")
	started := callIndex(runner.calls, "vrooli resource start "+llamaServerResource+" --no-reclaim --capacity-claim-id claim-1 --capacity-claim-min-bytes 12884901888")
	if confirmed < 0 || started <= confirmed {
		t.Fatalf("capacity admission must precede a start bound to the admitted claim; calls=%v", runner.calls)
	}
}

func TestPrepareLlamaCPPRejectsIdentityDriftAfterToolProbeAndReleasesReservation(t *testing.T) {
	role, model := "code.local", "sensenova-loop-9b-q4_k_m"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case "/v1/models":
			_, _ = fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
		case "/v1/chat/completions":
			requests++
			w.Header().Set("Content-Type", "text/event-stream")
			if requests == 1 {
				_, _ = fmt.Fprint(w, "data: {\"model\":\""+model+"\",\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"function\":{\"name\":\"lookup_fixture\",\"arguments\":\"{\\\"city\\\":\\\"Oslo\\\"}\"}}]}}]}\n\ndata: [DONE]\n\n")
			} else {
				_, _ = fmt.Fprint(w, "data: {\"model\":\""+model+"\",\"choices\":[{\"delta\":{\"content\":\"runtime-ready\"}}]}\n\ndata: [DONE]\n\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	deadline := time.Now().Add(2 * time.Hour).UTC()
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: server.URL, ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	reservation, _ := json.Marshal(llamaReservation{ID: "reservation-drift", Role: role, Model: model, Requested: 12 << 30, ExpiresAt: deadline})
	lease, _ := json.Marshal(llamaLease{ReservationID: "reservation-drift", ClaimID: "claim-1", Requested: 12 << 30, Admitted: 12 << 30, ExpiresAt: deadline})
	identity, _ := validIdentity()
	identity.RuntimeID, identity.RuntimeCommit, identity.RuntimeSHA256 = llamaServerResource, llamaServerCommit, llamaTestRuntimeSHA256
	identity.Model, identity.ArtifactSHA256, identity.CapacityClaimID, identity.Endpoint = model, llamaModelSHA256, "claim-1", server.URL
	drifted := identity
	drifted.ProcessIncarnation = "different-process-incarnation"
	firstIdentity, _ := json.Marshal(llamaIdentityReply{RuntimeIdentity: identity})
	secondIdentity, _ := json.Marshal(llamaIdentityReply{RuntimeIdentity: drifted})
	runner := &llamaScriptedRunner{
		responses: map[string][]byte{
			"resource-llama-cpp-server models resolve --role " + role + " --json":                                                               resolution,
			"resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json":                                    reservation,
			"resource-llama-cpp-server capacity confirm-model-reservation --id reservation-drift --json":                                        lease,
			"vrooli resource start " + llamaServerResource + " --no-reclaim --capacity-claim-id claim-1 --capacity-claim-min-bytes 12884901888": []byte("started"),
			"resource-llama-cpp-server capacity release-model-reservation --id reservation-drift --json":                                        []byte(`{"released":true}`),
		},
		responseSequences: map[string][][]byte{"resource-llama-cpp-server runtime identity --json": {firstIdentity, secondIdentity}},
	}
	committed := false
	receipt, err := Prepare(context.Background(), role, Hooks{Runtime: "llama-cpp", Runner: runner, CommitLlamaSelection: func(context.Context, string, string, int) error { committed = true; return nil }})
	if err == nil || !strings.Contains(err.Error(), "identity changed") || receipt.Stage != "readiness-identity-recheck" || committed {
		t.Fatalf("receipt=%+v err=%v committed=%v; process drift after tool probe must refuse selection", receipt, err, committed)
	}
	if !containsCall(runner.calls, "resource-llama-cpp-server capacity release-model-reservation --id reservation-drift --json") {
		t.Fatalf("identity drift did not release exact reservation: %v", runner.calls)
	}
}

func TestPrepareLlamaCPPRejectsStaleReservationBeforeRuntimeStart(t *testing.T) {
	role, model := "code.local", "sensenova-loop-9b-q4_k_m"
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: "http://127.0.0.1:11435", ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	reservation, _ := json.Marshal(llamaReservation{ID: "reservation-stale", Role: role, Model: model, Requested: 12 << 30, ExpiresAt: time.Now().Add(-time.Minute)})
	runner := &llamaScriptedRunner{responses: map[string][]byte{
		"resource-llama-cpp-server models resolve --role " + role + " --json":                            resolution,
		"resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json": reservation,
		"resource-llama-cpp-server capacity release-model-reservation --id reservation-stale --json":     []byte(`{"released":true}`),
	}}
	_, err := Prepare(context.Background(), role, Hooks{Runtime: "llama-cpp", Runner: runner, CommitLlamaSelection: func(context.Context, string, string, int) error {
		t.Fatal("stale reservation selected model")
		return nil
	}})
	if err == nil || !strings.Contains(err.Error(), "stale model capacity reservation") {
		t.Fatalf("Prepare() error=%v, want stale reservation refusal", err)
	}
	if containsCall(runner.calls, "vrooli resource start "+llamaServerResource+" --no-reclaim") {
		t.Fatal("stale reservation reached runtime start")
	}
}

func TestPrepareLlamaCPPRejectsIdentityFromDifferentConfirmedClaim(t *testing.T) {
	const role, model = "code.local", "sensenova-loop-9b-q4_k_m"
	deadline := time.Now().Add(2 * time.Hour).UTC()
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: "http://127.0.0.1:11435", ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	reservation, _ := json.Marshal(llamaReservation{ID: "reservation-1", Role: role, Model: model, Requested: 12 << 30, ExpiresAt: deadline})
	lease, _ := json.Marshal(llamaLease{ReservationID: "reservation-1", ClaimID: "claim-1", Requested: 12 << 30, Admitted: 12 << 30, ExpiresAt: deadline})
	identity, _ := validIdentity()
	identity.RuntimeID, identity.RuntimeCommit, identity.RuntimeSHA256 = llamaServerResource, llamaServerCommit, llamaTestRuntimeSHA256
	identity.Model, identity.ArtifactSHA256, identity.CapacityClaimID = model, llamaModelSHA256, "stale-claim"
	identity.Endpoint = "http://127.0.0.1:11435"
	body, _ := json.Marshal(llamaIdentityReply{RuntimeIdentity: identity})
	runner := &llamaScriptedRunner{responses: map[string][]byte{
		"resource-llama-cpp-server models resolve --role " + role + " --json":                                                               resolution,
		"resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json":                                    reservation,
		"resource-llama-cpp-server capacity confirm-model-reservation --id reservation-1 --json":                                            lease,
		"vrooli resource start " + llamaServerResource + " --no-reclaim --capacity-claim-id claim-1 --capacity-claim-min-bytes 12884901888": []byte("started"),
		"resource-llama-cpp-server runtime identity --json":                                                                                 body,
		"resource-llama-cpp-server capacity release-model-reservation --id reservation-1 --json":                                            []byte(`{"released":true}`),
	}}
	committed := false
	receipt, err := Prepare(context.Background(), role, Hooks{Runtime: "llama-cpp", Runner: runner,
		CommitLlamaSelection: func(context.Context, string, string, int) error { committed = true; return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "different capacity claim") || receipt.Stage != "readiness-identity" || committed {
		t.Fatalf("receipt=%+v err=%v committed=%v; stale claim identity must fail before readiness/tools/selection", receipt, err, committed)
	}
	if containsCall(runner.calls, "resource-llama-cpp-server capacity release-model-reservation --id reservation-1 --json") == false {
		t.Fatalf("stale identity failure did not release its preparation reservation: %v", runner.calls)
	}
}

func TestPrepareLlamaCPPStopsOnDuplicateReservationConflict(t *testing.T) {
	role, model := "code.local", "sensenova-loop-9b-q4_k_m"
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: "http://127.0.0.1:11435", ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	reserveCall := "resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json"
	runner := &llamaScriptedRunner{
		responses: map[string][]byte{"resource-llama-cpp-server models resolve --role " + role + " --json": resolution},
		queryErr:  map[string]error{reserveCall: errors.New("an unexpired model capacity reservation already exists")},
	}
	committed := false
	_, err := Prepare(context.Background(), role, Hooks{Runtime: "llama-cpp", Runner: runner, CommitLlamaSelection: func(context.Context, string, string, int) error { committed = true; return nil }})
	if err == nil || !strings.Contains(err.Error(), "already exists") || committed {
		t.Fatalf("Prepare() error=%v committed=%v; duplicate must fail before selection", err, committed)
	}
	if containsCall(runner.calls, "vrooli resource start "+llamaServerResource+" --no-reclaim") {
		t.Fatal("duplicate reservation conflict reached runtime start")
	}
}

func TestPrepareLlamaCPPRejectsStaleConfirmedLeaseBeforeStart(t *testing.T) {
	fault := loadPreparationFault(t, "reservation-expires-during-start")
	if fault.FaultStage != "capacity-admission" || !containsString(fault.MustNotReach, "runtime-start") || fault.PreviousSelection != "preserved" {
		t.Fatalf("fault fixture does not encode fail-before-start recovery contract: %+v", fault)
	}
	role, model := "code.local", "sensenova-loop-9b-q4_k_m"
	resolution, _ := json.Marshal(llamaModelResolution{Role: role, Model: model, Endpoint: "http://127.0.0.1:11435", ArtifactSHA256: llamaModelSHA256, ArtifactBytes: 5818631072, RuntimeCommit: llamaServerCommit, RuntimeVersion: "fixture-build", RuntimeSHA256: llamaTestRuntimeSHA256, Slots: 1, ContextTokens: 4096})
	expires := time.Now().Add(-time.Minute)
	reservation, _ := json.Marshal(llamaReservation{ID: "reservation-expired", Role: role, Model: model, Requested: 12 << 30, ExpiresAt: time.Now().Add(2 * time.Hour)})
	lease, _ := json.Marshal(llamaLease{ReservationID: "reservation-expired", ClaimID: "claim-expired", Requested: 12 << 30, Admitted: 12 << 30, ExpiresAt: expires})
	runner := &llamaScriptedRunner{responses: map[string][]byte{
		"resource-llama-cpp-server models resolve --role " + role + " --json":                                                                     resolution,
		"resource-llama-cpp-server capacity reserve-model --role " + role + " --ttl-seconds 3600 --json":                                          reservation,
		"resource-llama-cpp-server capacity confirm-model-reservation --id reservation-expired --json":                                            lease,
		"vrooli resource start " + llamaServerResource + " --no-reclaim --capacity-claim-id claim-expired --capacity-claim-min-bytes 12884901888": []byte("started"),
		"resource-llama-cpp-server capacity release-model-reservation --id reservation-expired --json":                                            []byte(`{"released":true}`),
	}}
	_, err := Prepare(context.Background(), role, Hooks{Runtime: "llama-cpp", Runner: runner, CommitLlamaSelection: func(context.Context, string, string, int) error {
		t.Fatal("stale confirmed lease selected a model")
		return nil
	}})
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("Prepare() error=%v, want stale confirmed lease refusal", err)
	}
	if containsCall(runner.calls, "resource-llama-cpp-server runtime identity --json") {
		t.Fatal("stale confirmed lease reached runtime identity")
	}
	if !containsCall(runner.calls, "resource-llama-cpp-server capacity release-model-reservation --id reservation-expired --json") {
		t.Fatal("stale confirmed lease did not release its exact reservation")
	}
}

func containsCall(calls []string, want string) bool {
	for _, call := range calls {
		if call == want {
			return true
		}
	}
	return false
}

func countCall(calls []string, want string) int {
	count := 0
	for _, call := range calls {
		if call == want {
			count++
		}
	}
	return count
}

func callIndex(calls []string, want string) int {
	for i, call := range calls {
		if call == want {
			return i
		}
	}
	return -1
}

type preparationFaultCase struct {
	ID                string   `json:"id"`
	FaultStage        string   `json:"fault_stage"`
	MustNotReach      []string `json:"must_not_reach"`
	PreviousSelection string   `json:"previous_selection"`
}

func loadPreparationFault(t *testing.T, id string) preparationFaultCase {
	t.Helper()
	body, err := os.ReadFile("testdata/preparation-faults.json")
	if err != nil {
		t.Fatalf("read preparation fault fixtures: %v", err)
	}
	var fixture struct {
		Schema string                 `json:"schema"`
		Cases  []preparationFaultCase `json:"cases"`
	}
	if err := json.Unmarshal(body, &fixture); err != nil {
		t.Fatalf("decode preparation fault fixtures: %v", err)
	}
	if fixture.Schema != "opencode.local-runtime-preparation-faults/v1" {
		t.Fatalf("unexpected preparation fault fixture schema %q", fixture.Schema)
	}
	for _, item := range fixture.Cases {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("preparation fault fixture %q is missing", id)
	return preparationFaultCase{}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func installLlamaEvidence(t *testing.T, model string) {
	t.Helper()
	contract, err := harnesscontract.Load("")
	if err != nil {
		t.Fatal(err)
	}
	probes := map[string]harnesscontract.ProbeResult{}
	for _, id := range contract.RequiredProbes() {
		probes[id] = harnesscontract.ProbeResult{Pass: true, Detail: "test fixture"}
	}
	evidence := &harnesscontract.Evidence{SchemaVersion: harnesscontract.SchemaVersion, Models: map[string]harnesscontract.ModelEvidence{}}
	evidence.Record(contract.ProbeSuite.Version, model, harnesscontract.ModelEvidence{
		Harness:    contract.Harness.ID,
		ObservedAt: time.Now().UTC(),
		Probes:     probes,
	})
	path := filepath.Join(t.TempDir(), "evidence.json")
	data, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(harnesscontract.EvidenceConfigEnv, path)
}
