package main

import (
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
	"sync/atomic"
	"testing"
	"time"

	"web-console/backends/grok"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
)

// WC_TEST_GROK_BINARY must be an absolute path to the native executable.
// Inference is simulated locally. No user config or credentials are inherited.
func TestNativeGrokRecoveryRoundTrip(t *testing.T) {
	binary := os.Getenv("WC_TEST_GROK_BINARY")
	if binary == "" {
		t.Skip("set WC_TEST_GROK_BINARY to exercise native Grok")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("expected absolute executable path")
	}
	useIsolatedSessionState(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	var replacementHome string
	srv := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
		replacementHome = spec.Env["GROK_HOME"]
		return ptyfake.NewFakePTYWithOutput(), nil
	})
	srv.sessionStore = sessionstore.NewInMemory()
	srv.sessions.SetStore(srv.sessionStore)
	defer srv.sessions.Shutdown()
	work := t.TempDir()
	var resumed atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"object":"list","data":[{"id":"fixture-model","object":"model","created":1,"owned_by":"fixture"}]}`)
		case "/chat/completions":
			var request struct {
				Model    string
				Messages []struct {
					Role    string
					Content json.RawMessage
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				return
			}
			if request.Model != "fixture-model" {
				t.Errorf("Grok sent a conversation turn to %q, want fixture-model", request.Model)
			}
			// Grok also sends auxiliary requests quoting the latest exchange
			// inside <user_message>. Only direct user turns prove continuity.
			reply := "original-reply-2718"
			var question, answer bool
			for _, m := range request.Messages {
				if m.Role == "assistant" && strings.Contains(string(m.Content), reply) {
					answer = true
				}
				var text string
				if m.Role != "user" || json.Unmarshal(m.Content, &text) != nil {
					continue
				}
				switch strings.TrimSpace(text) {
				case "original-question-1618", "<user_query>\noriginal-question-1618\n</user_query>":
					question = true
				case "followup-3141", "<user_query>\nfollowup-3141\n</user_query>":
					if !question || !answer {
						t.Error("direct follow-up missing original question or reply")
					}
					resumed.Store(true)
					reply = "replacement-reply-5772"
				}
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: "+`{"id":"fixture","object":"chat.completion.chunk","created":1,"model":"fixture-model","choices":[{"index":0,"delta":{"content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":3,"total_tokens":7}}`+"\n\ndata: [DONE]\n\n", reply)
		default:
			http.NotFound(w, r)
		}
	}))
	defer endpoint.Close()
	run := func(home string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, append([]string{"--cwd", work, "--disable-web-search"}, args...)...)
		cmd.Dir = work
		cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "USERPROFILE=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "GROK_HOME=" + home, "GROK_MODELS_BASE_URL=" + endpoint.URL, `GROK_CONFIG={"models":{"default":"fixture-model"}}`, "XAI_API_KEY=xai-" + strings.Repeat("a", 64), "HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9", "ALL_PROXY=http://127.0.0.1:9", "NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=localhost,127.0.0.1,::1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("native Grok: %v %.600s", err, out)
		}
	}
	// Start from the desktop create path without a shim. A fresh server
	// recovers using only the metadata observed by the original reader.
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	ctx := context.Background()
	var home string
	original := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
		home = spec.Env["GROK_HOME"]
		return ptyfake.NewFakePTYWithOutput(), nil
	})
	stopOriginal := sync.OnceFunc(original.sessions.Shutdown)
	defer stopOriginal()
	original.sessionStore = srv.sessionStore
	original.sessions.SetStore(original.sessionStore)
	creator := sessionsH.Adapter{Manager: original.sessions, Store: original.sessionStore, Events: original.events, Metrics: original.metrics, DirectAgentHome: desktopAgentHome}
	created, err := creator.Create(ctx, sessionsH.CreateInput{Origin: "ui", AgentType: "grok", LaunchCommand: "grok --model fixture-model", ExecuteLaunchCommand: true, WorkingDir: work, Cols: 100, Rows: 32, Backend: "persistent"})
	if err != nil {
		t.Fatal(err)
	}
	if home != grok.SessionHomePath(resolveSessionStateRoot(), created.ID) {
		t.Fatalf("unexpected initial GROK_HOME %q", home)
	}
	run(home, "--model", "fixture-model", "--single", "original-question-1618")
	firstReader := NewGrokTailer(original)
	func() {
		defer firstReader.Stop()
		firstReader.scanForNewFiles()
		waitForEventCount(t, original.conversations, created.ID, 2, 4*time.Second)
	}()
	stopOriginal()
	meta, err := original.sessionStore.Get(ctx, created.ID)
	if err != nil || meta.AgentSessionID == "" || meta.LastRolloutPath == "" {
		t.Fatalf("initial reader did not record the native thread: %v", err)
	}
	thread := meta.AgentSessionID
	if err := srv.sessionStore.MarkOrphaned(ctx, created.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	recovery := &sessionsH.Adapter{Manager: srv.sessions, Store: srv.sessionStore, Events: srv.events, Metrics: srv.metrics,
		Conversations: srv.conversations, PlanAgentRecovery: srv.planAgentRecovery, ReleaseTranscriptReaders: srv.releaseTranscriptReaders,
		AgentHistoryPresent: archivedAgentHistoryPresent, Workspace: srv.workspace}
	resp := recoverWithDurableRetry(t, ctx, recovery, created.ID)
	args := strings.Fields(resp.CommandSent)
	if len(args) != 5 || args[0] != "grok" || args[1] != "--resume" || args[2] != thread || args[3] != "--model" || args[4] != "fixture-model" {
		t.Fatalf("unexpected command: %q", args)
	}
	id := resp.NewSessionID
	if replacementHome != grok.SessionHomePath(resolveSessionStateRoot(), id) {
		t.Fatalf("wrong GROK_HOME: %q", replacementHome)
	}
	reader := NewGrokTailer(srv)
	defer reader.Stop()
	reader.scanForNewFiles()
	waitForEventCount(t, srv.conversations, id, 2, 4*time.Second)
	adapter := &conversationAdapter{srv: srv}
	if status := adapter.CaptureStatus(ctx, id); status.ReasonCode != "grok_resume_pending" {
		t.Fatalf("copied history marked live: %+v", status)
	}
	observe := observeRecoveryStream(t, srv, id)
	run(replacementHome, append(args[1:], "--single", "followup-3141")...)
	if !resumed.Load() {
		t.Fatal("native follow-up lacked the original conversation")
	}
	events := waitForEventCount(t, srv.conversations, id, 4, 4*time.Second).Events
	if status := adapter.CaptureStatus(ctx, id); status.ReasonCode != "" {
		t.Fatalf("live update unrecognized: %+v", status)
	}
	observe(events[2:])
	if len(events) != 4 {
		t.Fatalf("wanted two turns, got %d events", len(events))
	}
	for i, text := range []string{"original-question-1618", "original-reply-2718", "followup-3141", "replacement-reply-5772"} {
		if events[i].Text != text {
			t.Fatalf("event %d: %q", i, events[i].Text)
		}
	}
}
