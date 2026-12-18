package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"web-console/backends/codex"

	"github.com/google/uuid"
	conversationH "web-console/handlers/conversation"
	"web-console/internal/sessionstore"
)

// Opt in with WC_TEST_CODEX_EXECUTABLE pointing at an installed binary.
// The explicit home uses a loopback Responses fixture for post-recovery turns.
func TestNativeCodexRecoveryRoundTrip(t *testing.T) {
	exe := os.Getenv("WC_TEST_CODEX_EXECUTABLE")
	if exe == "" {
		t.Skip("set WC_TEST_CODEX_EXECUTABLE for the native app-server test")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("provider executable must be an absolute path")
	}
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "default-home", true: "descriptor-home"}[custom], func(t *testing.T) {
			verifyNativeRecovery(t, exe, custom)
		})
	}
}

func verifyNativeRecovery(t *testing.T, exe string, custom bool) {
	home := t.TempDir()
	descriptor := sessionstore.LaunchDescriptor{Agent: "codex", LaunchMode: string(sessionstore.LaunchModeCodexAppServer)}
	providerHome := filepath.Join(home, ".codex")
	if custom {
		providerHome = filepath.Join(home, "explicit-home")
		descriptor.Environment = map[string]string{"CODEX_HOME": providerHome}
	}
	raw, err := json.Marshal(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_EXECUTABLE", exe)
	t.Setenv("CODEX_HOME", filepath.Join(home, "unrelated-parent"))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("CODEX_API_KEY", "")
	provider := "openai"
	if custom {
		provider = "fixture"
		configureRecoveryResponses(t, providerHome)
	}
	thread := uuid.NewString()
	turn := uuid.NewString()
	when := time.Now().UTC().AddDate(0, 0, -21).Truncate(time.Second)
	dir := filepath.Join(providerHome, "sessions", when.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "rollout-"+when.Format("2006-01-02T15-04-05")+"-"+thread+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(kind string, payload map[string]any) {
		t.Helper()
		if err := json.NewEncoder(f).Encode(map[string]any{"timestamp": when, "type": kind, "payload": payload}); err != nil {
			t.Fatal(err)
		}
	}
	write("session_meta", map[string]any{"id": thread, "timestamp": when, "cwd": home, "originator": "codex_cli_rs", "cli_version": "0.167.0", "source": "cli", "model_provider": provider})
	write("event_msg", map[string]any{"type": "task_started", "turn_id": turn, "model_context_window": 10000})
	write("event_msg", map[string]any{"type": "user_message", "message": "offline fixture", "images": []string{}, "local_images": []string{}, "text_elements": []string{}})
	write("response_item", map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": "offline fixture"}}})
	write("event_msg", map[string]any{"type": "task_complete", "turn_id": turn, "last_agent_message": "recorded response"})
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(home, "console.db")
	db := setupTestDBAt(t, dbPath)
	row := sessionstore.Metadata{ID: "native-fixture", AgentType: sessionstore.AgentCodex, LaunchMode: sessionstore.LaunchModeCodexAppServer, NativeThreadID: thread, LastVerifiedTurnID: turn, NativeTransport: "stdio", ProviderVersion: "1.0.0", CWD: home, LaunchDescriptorJSON: string(raw)}
	if err := sessionstore.NewSQL(db).Save(t.Context(), row); err != nil {
		t.Fatal(err)
	}

	for boot := 1; boot <= 2; boot++ {
		if boot > 1 {
			db = openTestSQLite(t, dbPath)
		}
		history := NewConversationStoreWithRepository(NewSQLConversationRepository(db))
		store := sessionstore.NewSQL(db)
		registry := newManagedCodexRegistry(store)
		srv := &Server{managedCodex: registry, sessionStore: store, conversations: history, hub: NewConversationHub()}
		registry.setRegistrar(srv.registerManagedCodexOwner)
		registry.captureChanged = srv.captureChanged
		completed := make(chan string, 1)
		registry.setEventSink(func(id string, e codex.NativeEvent) {
			srv.captureManagedCodexEvent(id, e)
			if id == row.ID && e.ThreadID == thread && e.Kind == "turn/completed" {
				select {
				case completed <- e.TurnID:
				default:
					t.Error("duplicate completion")
				}
			}
		})
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = registry.Shutdown(ctx)
		})
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		err := registry.Recover(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		owner, ok := registry.owner(row.ID)
		if !ok {
			t.Fatalf("boot %d: no registered provider", boot)
		}
		verify, done := context.WithTimeout(t.Context(), 10*time.Second)
		reader := newConversationAdapter(srv)
		if status := reader.CaptureStatus(verify, row.ID); status.State != conversationH.CaptureCapturing {
			t.Fatalf("boot %d: live native reader: %+v", boot, status)
		}
		listed, listErr := registry.Get(verify, row.ID)
		confirmed, readErr := owner.VerifyThread(verify, thread, turn)
		previous := turn
		if custom && confirmed {
			var loseOwner func()
			if boot == 2 {
				loseOwner = func() {
					if err := owner.CloseContext(verify); err != nil {
						t.Fatal(err)
					}
				}
			}
			observe := observeRecoveryWithLoss(t, srv, row.ID, loseOwner)
			next, err := owner.StartTurn(verify, fmt.Sprintf("continue-%d", boot))
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-verify.Done():
				t.Fatalf("boot %d: missing turn completion", boot)
			case turn = <-completed:
				if turn != next || turn == previous {
					t.Fatalf("boot %d: wrong turn completed", boot)
				}
			}
			want := []string{"continue-1", "reply-1", "continue-2", "reply-2"}
			rows := history.ListSession(verify, row.ID).Events
			if len(rows) != 2*boot {
				t.Fatalf("boot %d: captured %d conversation rows, want %d", boot, len(rows), 2*boot)
			}
			for i, event := range rows {
				if event.Text != want[i] || event.NativeProvenance == nil || event.NativeProvenance.SessionID != thread {
					t.Fatalf("boot %d: incorrect history at row %d (%q)", boot, i, event.Text)
				}
				if i < 2*(boot-1) {
					continue
				}
				if event.NativeProvenance.TurnID != turn {
					t.Fatalf("boot %d: wrong native turn at %d", boot, i)
				}
			}
			observe(rows[len(rows)-2:])
		}
		shutdownErr := registry.Shutdown(verify)
		if status := reader.CaptureStatus(verify, row.ID); status.State != conversationH.CaptureUnavailable {
			t.Fatalf("boot %d: retired native reader: %+v", boot, status)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		done()
		if listErr != nil || listed.NativeThreadID != thread || listed.LastVerifiedTurnID != previous {
			t.Fatalf("boot %d: session projection lost the provider thread or turn: %v", boot, listErr)
		}
		if shutdownErr != nil || readErr != nil || !confirmed {
			t.Fatalf("boot %d: confirmed=%v read=%v shutdown=%v", boot, confirmed, readErr, shutdownErr)
		}
	}
}

// Only a real resume carries both the seed and the preceding generated reply
// into the second request. A replacement thread with a saved ID cannot pass.
func configureRecoveryResponses(t *testing.T, home string) {
	t.Helper()
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/responses") {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Model string          `json:"model"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		if body.Model != "gpt-5" {
			t.Errorf("Codex sent a turn to %q instead of the configured gpt-5", body.Model)
		}
		input := string(body.Input)
		boot := 1
		if strings.Contains(input, "continue-2") {
			boot = 2
		}
		if !strings.Contains(input, "offline fixture") || !strings.Contains(input, "continue-1") || (boot == 2 && !strings.Contains(input, "reply-1")) {
			t.Errorf("boot %d: resumed request missing history", boot)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, `event: response.created
data: {"type":"response.created","response":{"id":"resp_%[1]d","status":"in_progress"}}

event: response.output_item.added
data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_%[1]d","type":"message","role":"assistant","content":[]}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_%[1]d","delta":"reply-%[1]d"}

event: response.output_item.done
data: {"type":"response.output_item.done","output_index":0,"item":{"id":"msg_%[1]d","type":"message","role":"assistant","content":[{"type":"output_text","text":"reply-%[1]d"}]}}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_%[1]d","status":"completed"}}

`, boot)
	}))
	t.Cleanup(endpoint.Close)
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(key, "http://127.0.0.1:9")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`model = "gpt-5"
model_provider = "fixture"
[model_providers.fixture]
name = "Local fixture"
base_url = "%s/v1"
wire_api = "responses"
request_max_retries = 0
stream_max_retries = 0
`, endpoint.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
}
