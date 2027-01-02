package permissions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/agentharness"
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
)

// This opt-in test uses the installed V2 CLI and policy runner, but no account,
// provider credentials, shared policy state or production session. All three runs
// receive the same harmless command. Only the local policy decision changes.
func TestInstalledOpenCodeV2Policy(t *testing.T) {
	binary := os.Getenv("VROOLI_TEST_OPENCODE_BINARY")
	if binary == "" {
		t.Skip("set VROOLI_TEST_OPENCODE_BINARY to the absolute installed OpenCode V2 binary")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("absolute binary path required")
	}
	runner, err := exec.LookPath("vrooli-policy-runner")
	if err != nil {
		t.Fatal(err)
	}
	a, err := DefaultAdapter()
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := os.ReadFile(a.PluginPathV2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plugin, []byte(a.RenderV2Plugin())) || a.policyRunner() != "vrooli-policy-runner" {
		t.Fatal("installed V2 plugin differs from the resource projection or uses a custom runner")
	}
	versionCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	version, err := exec.CommandContext(versionCtx, binary, "--version").Output()
	major, parsed := opencodeversion.ParseMajor(string(version))
	if err != nil || !parsed || major != 2 {
		t.Fatalf("expected OpenCode V2, got %q: %v", version, err)
	}
	t.Log(strings.TrimSpace(string(version)))
	for _, action := range []agentharness.DecisionAction{agentharness.ActionAllow, agentharness.ActionDeny, agentharness.ActionAsk} {
		t.Run(string(action), func(t *testing.T) {
			home := t.TempDir()
			config := filepath.Join(home, ".config", "opencode")
			if err := os.MkdirAll(filepath.Join(config, "plugins"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(config, "plugins", filepath.Base(a.PluginPathV2)), plugin, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(runner, filepath.Join(home, "vrooli-policy-runner")); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			store := agentharness.NewBundleStore(filepath.Join(home, "policy"))
			if err := store.PublishProvider(agentharness.ProviderSnapshot{
				ProviderID: "scenario-dependency-analyzer", Version: "local-canary",
				Capabilities: []agentharness.ProviderCapability{{ID: "dependency-policy", IdealPosture: "exercise the local policy bridge", DeclaredMaturity: agentharness.MaturityEnforcing, SupportsAnalysis: true, SupportsEnforce: true}},
				Health:       agentharness.ProviderHealth{State: agentharness.HealthHealthy, CheckedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)},
				Readiness:    agentharness.ProviderReadiness{State: "ready", RollbackPlan: "temporary fixture"},
				Evidence:     agentharness.EvidenceClean, CapturedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
				Rules: []agentharness.PolicyRule{{EvaluatorID: "scenario-dependency-analyzer:canary", Risk: agentharness.RiskUnknown, Action: action, Reason: "local canary"}},
			}); err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var results []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Messages []struct {
						Role    string
						Content json.RawMessage
					}
					Tools []json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				tool := len(request.Tools) > 0
				for _, m := range request.Messages {
					if m.Role == "tool" {
						mu.Lock()
						results = append(results, string(m.Content))
						mu.Unlock()
						tool = false
					}
				}
				delta, reason := `{"role":"assistant","content":"done"}`, "stop"
				if tool {
					delta = `{"role":"assistant","tool_calls":[{"index":0,"id":"fixture1","type":"function","function":{"name":"shell","arguments":"{\"command\":\"printf LOCAL_CANARY\",\"description\":\"Print local marker\"}"}}]}`
					reason = "tool_calls"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, `data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":%s,"finish_reason":null}]}

data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":%q}]}

data: [DONE]

`, delta, reason)
			}))
			defer server.Close()
			cfg := fmt.Sprintf(`{"enabled_providers":["fixture"],"model":"fixture/loop","small_model":"fixture/loop","provider":{"fixture":{"npm":"@ai-sdk/openai-compatible","name":"fixture","options":{"baseURL":"%s/v1","apiKey":"fixture"},"models":{"loop":{"name":"loop","limit":{"context":16000,"output":1024}}}}}}`, server.URL)
			path := filepath.Join(config, "opencode.json")
			if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "run", "local canary", "--format", "json", "-m", "fixture/loop")
			cmd.Dir = home
			cmd.Env = []string{"HOME=" + home, "PATH=" + home + ":/usr/bin:/bin", "SHELL=/bin/bash", "LANG=C.UTF-8", "OPENCODE_DISABLE_MODELS_FETCH=true", "OPENCODE_CONFIG=" + path, "VROOLI_AGENT_POLICY_HOME=" + filepath.Join(home, "policy"), "VROOLI_AGENT_POLICY_MODE=enforcing"}
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("local canary: %v %.1100s", err, b)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(results) != 1 {
				t.Fatalf("expected one tool result, got %d", len(results))
			}
			asked := strings.Contains(results[0], "permission.rejected") && strings.Contains(results[0], "cannot ask the user")
			if asked != (action == agentharness.ActionAsk) {
				t.Fatalf("unexpected %s prompt result: %.250s", action, results[0])
			}
			allowed, denied := strings.Contains(results[0], "LOCAL_CANARY"), strings.Contains(results[0], "Vrooli policy denied this action") && strings.Contains(results[0], "permission.rejected")
			if allowed != (action == agentharness.ActionAllow) || denied != (action == agentharness.ActionDeny) {
				t.Fatalf("unexpected %s result: %.250s", action, results[0])
			}
		})
	}
}
