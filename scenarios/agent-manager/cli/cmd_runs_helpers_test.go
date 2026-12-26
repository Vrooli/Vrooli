package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	clitest "agent-manager/cli/internal/testutil"

	"github.com/vrooli/cli-core/cliutil"
	"google.golang.org/protobuf/encoding/protojson"

	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

func TestRunRecoverPreservesHistoricalRangeWithoutChangingNormalRequest(t *testing.T) {
	clitest.IsolateCredentialBroker(t)
	t.Setenv(cliutil.EnvIdentityToken, "")
	const id = "e13a9412-aec5-4aac-8125-1f6bd4b39052"
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprint(selected), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					_, _ = w.Write([]byte(`{"status":"healthy"}`))
					return
				}
				calls++
				body := readAll(t, r)
				if selected {
					var request apipb.RecoverRunRequest
					if err := protojson.Unmarshal(body, &request); err != nil {
						t.Error(err)
					}
					if request.RunId != id || request.TranscriptFromByte == nil || request.GetTranscriptFromByte() != 0 || request.GetTranscriptThroughByte() != 128 || request.GetTranscriptSha256() != strings.Repeat("a", 64) {
						t.Errorf("range changed: %+v", &request)
					}
				} else if len(body) != 0 {
					t.Errorf("normal recover gained a body: %s", body)
				}
				_, _ = w.Write([]byte(`{"recovered":true}`))
			}))
			defer server.Close()
			app, err := NewApp()
			if err != nil {
				t.Fatal(err)
			}
			api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
			app.services = NewServices(api)
			args := []string{"--api-base", server.URL, "run", "recover", id, "--json"}
			if selected {
				args = append(args, "--transcript-from-byte", "0", "--transcript-through-byte", "128", "--transcript-sha256", strings.Repeat("a", 64))
			}
			if err := app.Run(args); err != nil {
				t.Fatal(err)
			}
			for _, invalid := range []string{"--transcript-from-byte=-1", "--transcript-through-byte=-1", "--transcript-sha256="} {
				if err := app.Run([]string{"--api-base", server.URL, "run", "recover", id, invalid, "--json"}); err == nil {
					t.Errorf("explicit invalid range selected ordinary recovery: %s", invalid)
				}
			}

			if calls != 1 {
				t.Fatalf("requests%d", calls)
			}
		})
	}
}

func TestRunContinueAppRoutingPreservesRetainedRequest(t *testing.T) {
	clitest.IsolateCredentialBroker(t)
	const id = "e13a9412-aec5-4aac-8125-1f6bd4b39052"
	const message = "Resume checkpoint α.\nRetain the original objective."
	for _, tc := range []struct {
		name, key string
		reinstall bool
	}{
		{"replay-safe", "retained-request-71", false},
		{"reinstall-goal", "retained-request-71", true},
		{"legacy-key-omitted", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(cliutil.EnvIdentityToken, "")
			calls := 0
			var received domainpb.ContinueRunRequest
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Path == "/health" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"status":"healthy"}`))
					return
				}
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/runs/"+id+"/continue" {
					t.Errorf("unexpected owner operation: %s %s", r.Method, r.URL.Path)
				}
				if err := protojson.Unmarshal(readAll(t, r), &received); err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"success":true,"run":{"id":"` + id + `","status":"RUN_STATUS_RUNNING"}}`))
			}))
			defer server.Close()
			app, err := NewApp()
			if err != nil {
				t.Fatal(err)
			}
			api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
			app.services = NewServices(api)
			args := []string{"--api-base", server.URL, "run", "continue", id, "--message", message, "--json"}
			if tc.key != "" {
				args = append(args, "--idempotency-key", tc.key)
			}
			if tc.reinstall {
				args = append(args, "--reinstall-goal")
			}
			if err := app.Run(args); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || received.RunId != id || received.Message != message || received.IdempotencyKey != tc.key || received.ReinstallGoal != tc.reinstall {
				t.Fatalf("retained request changed: calls=%d request=%+v", calls, &received)
			}
		})
	}
}

func TestRunContinueAppRoutingPreservesRefusalAndValidation(t *testing.T) {
	clitest.IsolateCredentialBroker(t)
	t.Setenv(cliutil.EnvIdentityToken, "")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"healthy"}`))
			return
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"owner refused continuation: retained executor is active"}`))
	}))
	defer server.Close()
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
	app.services = NewServices(api)
	args := []string{"--api-base", server.URL, "run", "continue", "retained-run", "--idempotency-key", "retained-request", "--json"}
	if err := app.Run(args); err == nil || !strings.Contains(err.Error(), "--message is required") || calls != 0 {
		t.Fatalf("missing message reached owner: calls=%d err=%v", calls, err)
	}
	args = append(args, "--message", "Resume retained checkpoint", "--reinstall-goal")
	if err := app.Run(args); err == nil || !strings.Contains(err.Error(), "owner refused continuation") || calls != 1 {
		t.Fatalf("owner refusal hidden or automatically retried: calls=%d err=%v", calls, err)
	}
	// A run identity reaches the owner, which admits only its own lineage.
	t.Setenv(cliutil.EnvIdentityToken, "run-token")
	if err := app.Run(args); err == nil || !strings.Contains(err.Error(), "owner refused continuation") || calls != 2 {
		t.Fatalf("run identity continuation did not reach the owner: calls=%d err=%v", calls, err)
	}
}

func TestRunCreateProfileRoleAndModelAreOptional(t *testing.T) {
	const profile = "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct {
		name, profile, role, model string
	}{
		{"catalog default", "", "", ""},
		{"role and model", "", "code.default", "chosen-model"},
		{"saved profile and model", profile, "", "chosen-model"},
		{"saved profile", profile, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var received apipb.CreateRunRequest
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/runs" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(readAll(t, r), &received); err != nil {
					t.Error(err)
				}
				body, err := protojson.Marshal(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "run-1"}})
				if err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(body)
			}))
			defer server.Close()
			api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
			args := []string{"create", "--task-id=11111111-1111-4111-8111-111111111111", "--json"}
			if tc.profile != "" {
				args = append(args, "--profile-id="+tc.profile)
			}
			if tc.role != "" {
				args = append(args, "--role-ref="+tc.role)
			}
			if tc.model != "" {
				args = append(args, "--model="+tc.model)
			}
			if err := (&App{services: NewServices(api)}).cmdRun(args); err != nil {
				t.Fatal(err)
			}
			if received.GetAgentProfileId() != tc.profile || received.GetInlineConfig().GetRoleRef() != tc.role {
				t.Fatalf("profile = %q, role = %q", received.GetAgentProfileId(), received.GetInlineConfig().GetRoleRef())
			}
			if tc.model != "" {
				if received.InlineConfig == nil || received.InlineConfig.Model == nil || received.InlineConfig.GetModel() != tc.model {
					t.Fatalf("model override = %+v", received.InlineConfig)
				}
			} else if received.InlineConfig != nil && received.InlineConfig.Model != nil {
				t.Fatalf("unexpected model override = %q", received.InlineConfig.GetModel())
			}
		})
	}
}

func TestRunCreateUntilOverrideIsForwarded(t *testing.T) {
	var received apipb.CreateRunRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(readAll(t, r), &received); err != nil {
			t.Error(err)
		}
		body, err := protojson.Marshal(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "run-until"}})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
	if err := (&App{services: NewServices(api)}).cmdRun([]string{"create", "--task-id=11111111-1111-4111-8111-111111111111", "--profile-id=22222222-2222-4222-8222-222222222222", "--until=file GOAL_DONE.txt exists", "--json"}); err != nil {
		t.Fatal(err)
	}
	if received.InlineConfig == nil || received.InlineConfig.GetUntil() != "file GOAL_DONE.txt exists" {
		t.Fatalf("until override = %+v", received.InlineConfig)
	}
}

func TestRunCreateParentRunIDIsForwarded(t *testing.T) {
	var received apipb.CreateRunRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(readAll(t, r), &received); err != nil {
			t.Error(err)
		}
		body, err := protojson.Marshal(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "child-run"}})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
	if err := (&App{services: NewServices(api)}).cmdRun([]string{
		"create", "--task-id=11111111-1111-4111-8111-111111111111", "--profile-id=22222222-2222-4222-8222-222222222222",
		"--parent-run-id=33333333-3333-4333-8333-333333333333", "--json",
	}); err != nil {
		t.Fatal(err)
	}
	if received.GetParentRunId() != "33333333-3333-4333-8333-333333333333" {
		t.Fatalf("parent run ID = %q, want 33333333-3333-4333-8333-333333333333", received.GetParentRunId())
	}
}

func TestRunCreateReadsExactAdmissionContractAndForwardsParentBinding(t *testing.T) {
	raw := []byte("{\"target\": \"frozen\"}\n")
	path := filepath.Join(t.TempDir(), "contract.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var received apipb.CreateRunRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(readAll(t, r), &received); err != nil {
			t.Error(err)
		}
		body, err := protojson.Marshal(&apipb.CreateRunResponse{Run: &domainpb.Run{Id: "child-run"}})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: server.URL} }, nil)
	args := []string{"create", "--task-id=11111111-1111-4111-8111-111111111111", "--profile-id=22222222-2222-4222-8222-222222222222",
		"--parent-run-id=33333333-3333-4333-8333-333333333333", "--parent-contract-id=research:topic:stream", "--admission-contract=research:topic:stream=" + path, "--json"}
	if err := (&App{services: NewServices(api)}).cmdRun(args); err != nil {
		t.Fatal(err)
	}
	if received.ParentContractId == nil || received.GetParentContractId() != "research:topic:stream" || len(received.GetAdmissionContracts()) != 1 {
		t.Fatalf("contract request = %+v", received)
	}
	contract := received.GetAdmissionContracts()[0]
	sum := sha256.Sum256(raw)
	if string(contract.GetJsonSnapshot()) != string(raw) || contract.GetSha256() != hex.EncodeToString(sum[:]) {
		t.Fatalf("snapshot changed in transit: %+v", contract)
	}
}

func TestRunAttachAndDetachUseTypedIdentityEndpoints(t *testing.T) {
	var attachRequest apipb.AttachRunRequest
	var detachRequest apipb.DetachRunRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/runs/attach":
			if r.Method != http.MethodPost {
				t.Errorf("attach method = %s", r.Method)
			}
			if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(readAll(t, r), &attachRequest); err != nil {
				t.Error(err)
			}
			body, err := protojson.Marshal(&apipb.AttachRunResponse{
				Run:           &domainpb.Run{Id: "attached-run"},
				IdentityToken: "token-once",
			})
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = w.Write(body)
		case "/api/v1/runs/attached-run/detach":
			if r.Method != http.MethodPost {
				t.Errorf("detach method = %s", r.Method)
			}
			if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(readAll(t, r), &detachRequest); err != nil {
				t.Error(err)
			}
			body, err := protojson.Marshal(&apipb.DetachRunResponse{Run: &domainpb.Run{
				Id:     "attached-run",
				Status: domainpb.RunStatus_RUN_STATUS_COMPLETE,
			}})
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{DefaultBase: server.URL}
	}, nil)
	app := &App{services: NewServices(api)}

	if err := app.cmdRun([]string{"attach", "--harness-kind=codex", "--harness-session-id=session-1", "--process-id=42", "--json"}); err != nil {
		t.Fatal(err)
	}
	if attachRequest.GetHarnessKind() != "codex" || attachRequest.GetHarnessSessionId() != "session-1" || attachRequest.GetProcessId() != 42 {
		t.Fatalf("attach request = %+v", &attachRequest)
	}
	if err := app.cmdRun([]string{"attach", "--harness-kind=codex", "--harness-session-id=init-session", "--process-id=1", "--json"}); err == nil {
		t.Fatal("attach accepted PID 1 as a physical harness identity")
	}

	if err := app.cmdRun([]string{"detach", "attached-run", "--reason", "finished", "--json"}); err != nil {
		t.Fatal(err)
	}
	if detachRequest.GetRunId() != "attached-run" || detachRequest.GetReason() != "finished" {
		t.Fatalf("detach request = %+v", &detachRequest)
	}
}

func TestRejectRunIdentityLifecycleCommand(t *testing.T) {
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "run-token")

	for _, subcommand := range []string{
		"apply-investigation", "approve",
		"reject", "sandbox-sync",
	} {
		if err := rejectRunIdentityLifecycleCommand(subcommand); err == nil {
			t.Errorf("%s was not rejected for a run identity", subcommand)
		}
	}

	// Lineage operations reach the API, which admits only the caller's own
	// lineage; quiesce reaches it to admit an effort orchestrator's own scenario;
	// delete reaches it to admit an approved run-deletion grant on that run.
	for _, subcommand := range []string{"get", "report", "events", "diff", "park", "create", "identity", "stop", "continue", "wake", "quiesce", "recover", "delete", "stop-all", "stop-by-tag"} {
		if err := rejectRunIdentityLifecycleCommand(subcommand); err != nil {
			t.Errorf("%s was unexpectedly rejected: %v", subcommand, err)
		}
	}

	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "")
	if err := rejectRunIdentityLifecycleCommand("create"); err != nil {
		t.Fatalf("operator create was unexpectedly rejected: %v", err)
	}
}

func TestRegisteredRunCommandsApplyRunIdentityPreflight(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "run-token")

	for _, command := range app.runCommands() {
		if command.Name != "create" {
			continue
		}
		if err := command.Run(nil); err == nil {
			t.Fatal("registered create command bypassed the run-identity preflight")
		}
		return
	}
	t.Fatal("registered create command not found")
}

func readAll(t *testing.T, r *http.Request) []byte {
	t.Helper()
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r.Body); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseResultSpecJSONInputsAndFailures(t *testing.T) {
	t.Run("no configuration", func(t *testing.T) {
		spec, err := parseResultSpec("", "", "", false)
		if err != nil || spec != nil {
			t.Fatalf("parseResultSpec() = %#v, %v; want nil, nil", spec, err)
		}
	})

	t.Run("inline schema", func(t *testing.T) {
		spec, err := parseResultSpec(`{"type":"object"}`, "", "", false)
		if err != nil {
			t.Fatal(err)
		}
		if spec.Kind != domainpb.ResultSpecKind_RESULT_SPEC_KIND_JSON_SCHEMA || string(spec.Schema) != `{"type":"object"}` || spec.ExtractionRole != "" {
			t.Fatalf("unexpected spec: %+v", spec)
		}
	})

	t.Run("schema file with extraction", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "schema.json")
		if err := os.WriteFile(path, []byte(`{"type":"string"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		spec, err := parseResultSpec("", path, "", true)
		if err != nil {
			t.Fatal(err)
		}
		if spec.ExtractionMode != domainpb.StructuredExtractionMode_STRUCTURED_EXTRACTION_MODE_CONSTRAINED_FALLBACK || spec.ExtractionRole != "extract.structured" {
			t.Fatalf("unexpected extraction config: %+v", spec)
		}
	})

	for _, test := range []struct {
		name, schema, file, classification string
	}{
		{"multiple fields", `{}`, "schema.json", "yes,no"},
		{"empty classification", "", "", " , "},
		{"invalid schema", `not-json`, "", ""},
		{"missing schema file", "", filepath.Join(t.TempDir(), "missing.json"), ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseResultSpec(test.schema, test.file, test.classification, false); err == nil {
				t.Fatal("expected parse failure")
			}
		})
	}
}

func TestRunEventDataStringSupportsEveryDisplayablePayload(t *testing.T) {
	tests := []struct {
		name  string
		event *domainpb.RunEvent
	}{
		{"log", &domainpb.RunEvent{Data: &domainpb.RunEvent_Log{Log: &domainpb.LogEventData{Message: "message"}}}},
		{"message", &domainpb.RunEvent{Data: &domainpb.RunEvent_Message{Message: &domainpb.MessageEventData{Content: "message"}}}},
		{"message deleted", &domainpb.RunEvent{Data: &domainpb.RunEvent_MessageDeleted{MessageDeleted: &domainpb.MessageDeletedEventData{}}}},
		{"tool call", &domainpb.RunEvent{Data: &domainpb.RunEvent_ToolCall{ToolCall: &domainpb.ToolCallEventData{}}}},
		{"tool result", &domainpb.RunEvent{Data: &domainpb.RunEvent_ToolResult{ToolResult: &domainpb.ToolResultEventData{}}}},
		{"status", &domainpb.RunEvent{Data: &domainpb.RunEvent_Status{Status: &domainpb.StatusEventData{}}}},
		{"metric", &domainpb.RunEvent{Data: &domainpb.RunEvent_Metric{Metric: &domainpb.MetricEventData{}}}},
		{"artifact", &domainpb.RunEvent{Data: &domainpb.RunEvent_Artifact{Artifact: &domainpb.ArtifactEventData{}}}},
		{"error", &domainpb.RunEvent{Data: &domainpb.RunEvent_Error{Error: &domainpb.ErrorEventData{}}}},
		{"progress", &domainpb.RunEvent{Data: &domainpb.RunEvent_Progress{Progress: &domainpb.ProgressEventData{}}}},
		{"rate limit", &domainpb.RunEvent{Data: &domainpb.RunEvent_RateLimit{RateLimit: &domainpb.RateLimitEventData{}}}},
		{"compaction", &domainpb.RunEvent{Data: &domainpb.RunEvent_Compaction{Compaction: &domainpb.CompactionEventData{}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := runEventDataString(test.event)
			if got == "" {
				t.Fatal("expected JSON payload")
			}
		})
	}
	if got := runEventDataString(nil); got != "" {
		t.Fatalf("nil event = %q", got)
	}
	if got := runEventDataString(&domainpb.RunEvent{}); got != "" {
		t.Fatalf("event without data = %q", got)
	}
}

func TestRunEventDataStringDoesNotMutateEvent(t *testing.T) {
	event := &domainpb.RunEvent{Data: &domainpb.RunEvent_Log{Log: &domainpb.LogEventData{Message: "stable"}}}
	before := event.GetLog()
	_ = runEventDataString(event)
	if !reflect.DeepEqual(before, event.GetLog()) {
		t.Fatal("rendering must not mutate the event payload")
	}
}

func TestRunCreateEchoesAMistypedID(t *testing.T) {
	err := requireUUIDFlag("--task-id", "cd963a1c-40b3-4247-85af-7a5751ed87a")
	if err == nil || !strings.Contains(err.Error(), `"cd963a1c-40b3-4247-85af-7a5751ed87a"`) || !strings.Contains(err.Error(), "35 characters") {
		t.Fatalf("a truncated task ID was not echoed with its length: %v", err)
	}
	if err := requireUUIDFlag("--task-id", "cd963a1c-40b3-4247-85af-7a5751ed87a1"); err != nil {
		t.Fatal(err)
	}
}
