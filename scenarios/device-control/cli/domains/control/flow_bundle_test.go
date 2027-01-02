package control

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

func TestFlowRunEncodedPayloadWritesSignedEvidenceBundle(t *testing.T) {
	payload := []byte("image-bytes")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	var received struct {
		Flow       json.RawMessage `json:"flow"`
		DeviceID   string          `json:"device_id"`
		Actor      string          `json:"actor"`
		LeaseToken string          `json:"lease_token"`
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/flows/run":
			if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
				t.Error(err)
			}
			result := map[string]any{
				"run_id": "node-run", "disposition": "passed",
				"evidence": []map[string]any{{"id": "ev-1", "sha256": digest, "size_bytes": len(payload)}},
			}
			_ = json.NewEncoder(w).Encode(result)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/evidence/ev-1":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var run cliapp.Command
	for _, candidate := range FlowGroup(core).Subcommands {
		if candidate.Name == "run" {
			run = candidate
			break
		}
	}
	if run.RunCtx == nil {
		t.Fatal("flow run command missing")
	}
	flowJSON := []byte(`{"id":"remote-flow","steps":[{"id":"wait","kind":"wait"}]}`)
	encoded := base64.RawURLEncoding.EncodeToString(flowJSON)
	out := filepath.Join(t.TempDir(), "flow-bundle.tar.gz")
	var stdout bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, []string{
		"--encoded-flow", encoded, "--device", "remote-tv", "--actor", "owner", "--lease", "held-lease", "--bundle-out", out, "--json",
	}, core, &stdout, &stdout)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(received.Flow, flowJSON) || received.DeviceID != "remote-tv" || received.Actor != "owner" || received.LeaseToken != "held-lease" {
		t.Fatalf("received flow request = %+v", received)
	}
	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	bundle, err := flowbundle.Read(file)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	if !bytes.Contains(bundle.Result, []byte(`"run_id":"node-run"`)) || string(bundle.Evidence["ev-1"]) != string(payload) {
		t.Fatalf("bundle = %+v", bundle)
	}
}

func TestFlowRunRejectsAmbiguousOrMalformedFlowSource(t *testing.T) {
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: "http://127.0.0.1:1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var run cliapp.Command
	for _, candidate := range FlowGroup(core).Subcommands {
		if candidate.Name == "run" {
			run = candidate
		}
	}
	for name, args := range map[string][]string{
		"neither":    {"--device", "phone"},
		"both":       {"--file", "flow.json", "--encoded-flow", "e30", "--device", "phone"},
		"bad base64": {"--encoded-flow", "!!!", "--device", "phone"},
	} {
		t.Run(name, func(t *testing.T) {
			var output bytes.Buffer
			ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, args, core, &output, &output)
			if err != nil {
				t.Fatal(err)
			}
			if err := run.RunCtx(ctx); err == nil {
				t.Fatalf("args %v should have been refused before a request", args)
			}
		})
	}
}

func TestFlowRunDispatchesStepHookOnlyAsCompleteBinding(t *testing.T) {
	var received struct {
		StepHook *struct {
			URL   string `json:"url"`
			Token string `json:"token"`
		} `json:"step_hook"`
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/flows/run" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"run_id":"node-run","disposition":"stopped"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var run cliapp.Command
	for _, candidate := range FlowGroup(core).Subcommands {
		if candidate.Name == "run" {
			run = candidate
		}
	}
	encoded := base64.RawURLEncoding.EncodeToString([]byte(`{"steps":[{"id":"session-1","kind":"wait"}]}`))
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, []string{
		"--encoded-flow", encoded, "--device", "remote-tv", "--actor", "owner", "--lease", "held-lease",
		"--step-hook-url", "https://control.example/api/v1/agent-sessions/s1/batch-hooks", "--step-hook-token", "hook-token-1234", "--json",
	}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received.StepHook == nil || received.StepHook.URL != "https://control.example/api/v1/agent-sessions/s1/batch-hooks" || received.StepHook.Token != "hook-token-1234" {
		t.Fatalf("step hook = %+v", received.StepHook)
	}
	for _, args := range [][]string{
		{"--encoded-flow", encoded, "--device", "remote-tv", "--step-hook-url", "https://control.example/hook"},
		{"--encoded-flow", encoded, "--device", "remote-tv", "--step-hook-token", "hook-token-1234"},
	} {
		ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, args, core, &out, &out)
		if err != nil {
			t.Fatal(err)
		}
		if err := run.RunCtx(ctx); err == nil {
			t.Fatalf("incomplete step hook binding %v must be refused", args)
		}
	}
}
