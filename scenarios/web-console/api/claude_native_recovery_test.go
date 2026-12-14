package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/backend"
	"web-console/internal/sessionstore"
)

// The actual Claude CLI writes and resumes the transcript. Only the model
// stream and terminal transport are simulated, with no inherited credentials.
func TestNativeClaudeRecoveryRoundTrip(t *testing.T) {
	binary := os.Getenv("WC_TEST_CLAUDE_BINARY")
	if binary == "" {
		t.Skip("set WC_TEST_CLAUDE_BINARY to the native Claude executable")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("expected absolute executable path")
	}
	srv := newRecoveryTestServer(t)
	defer srv.sessions.Shutdown()
	home := os.Getenv("HOME")
	config := filepath.Join(home, "custom profile")
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	work := filepath.Join(t.TempDir(), "repo.name_1 (test) α")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	const model = "claude-sonnet-4-6"
	var resumed atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages json.RawMessage
			Model    string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		reply := "answer-fixture-274"
		input := string(req.Messages)
		if strings.Contains(input, "hello-fixture-957") && req.Model != model {
			t.Errorf("Claude sent a conversation turn to %q, want %q", req.Model, model)
		}
		if strings.Contains(input, "followup-fixture-379") {
			if strings.Contains(input, "hello-fixture-957") && strings.Contains(input, reply) {
				resumed.Store(true)
			}
			reply = "continued-fixture-527"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			fmt.Sprintf(`{"type":"message_start","message":{"id":"msg_%s","type":"message","role":"assistant","model":%q,"content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":0}}}`, reply, req.Model),
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%q}}`, reply),
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":3}}`,
			`{"type":"message_stop"}`,
		} {
			var header struct{ Type string }
			if err := json.Unmarshal([]byte(event), &header); err != nil {
				t.Error(err)
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", header.Type, event)
		}
	}))
	defer endpoint.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, append([]string{"-p", "--tools", "", "--output-format", "json"}, args...)...)
		cmd.Dir = work
		cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + config, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "ANTHROPIC_API_KEY=sk-ant-fixture", "ANTHROPIC_BASE_URL=" + endpoint.URL, "HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9", "NO_PROXY=localhost,127.0.0.1"}
		cmd.Stderr = io.Discard
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("native Claude %v %.400s", err, out)
		}
		var response struct {
			ID string `json:"session_id"`
		}
		if err := json.Unmarshal(out, &response); err != nil || response.ID == "" {
			t.Fatalf("Claude response %v %.400s", err, out)
		}
		return response.ID
	}
	started := time.Now().Add(-time.Second)
	id := run("--model", model, "hello-fixture-957")
	if _, err := os.Stat(claudeTranscriptPath(home, work, id)); err != nil {
		t.Fatal(err)
	}
	pane, err := srv.sessions.Create(ctx, "/bin/bash", 100, 32, backend.Persistent, nil)
	if err != nil {
		t.Fatal(err)
	}
	old := pane.ID
	if err := srv.sessionStore.UpdateAgentInfo(ctx, old, sessionstore.AgentInfo{AgentType: sessionstore.AgentClaude, CWD: work, LaunchCommand: "claude --model " + model}); err != nil {
		t.Fatal(err)
	}
	srv.agentCheckpointStore = NewInMemoryAgentTranscriptCheckpointStore()
	srv.claudeTailer = NewClaudeTailer(srv)
	defer srv.claudeTailer.Stop()
	// The print process already exited. Supply its observed launch window
	// and let ordinary discovery locate the transcript without a Stop hook.
	srv.claudeTailer.identity.discover = func() ([]agentProcess, error) {
		return []agentProcess{{PID: 42, SessionID: old, WorkingDir: work, StartedAt: started}}, nil
	}
	srv.claudeTailer.scan()
	if events := srv.conversations.ListSession(ctx, old).Events; len(events) != 2 {
		t.Fatalf("original events %+v", events)
	}
	if err := srv.sessionStore.MarkArchived(ctx, old, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	adapter := sessionsH.Adapter{Manager: srv.sessions, Store: srv.sessionStore, Events: srv.events, Metrics: srv.metrics, Conversations: srv.conversations, PlanAgentRecovery: srv.planAgentRecovery, AgentHistoryPresent: archivedAgentHistoryPresent, ReleaseTranscriptReaders: srv.releaseTranscriptReaders}
	result := recoverWithDurableRetry(t, ctx, &adapter, old)
	args := strings.Fields(result.CommandSent)
	if len(args) != 5 || args[0] != "claude" || args[1] != "--resume" || args[2] != id || args[3] != "--model" || args[4] != model {
		t.Fatalf("resume command %v", args)
	}
	capture := &conversationAdapter{srv: srv}
	if got := capture.CaptureStatus(ctx, result.NewSessionID); got.ReasonCode != "claude_resume_pending" {
		t.Fatalf("copied history counted as live: %+v", got)
	}
	observe := observeRecoveryStream(t, srv, result.NewSessionID)
	if got := run(append(args[1:], "followup-fixture-379")...); got != id || !resumed.Load() {
		t.Fatalf("original context missing or identity changed: %s", got)
	}
	srv.claudeTailer.scan()
	events := srv.conversations.ListSession(ctx, result.NewSessionID).Events
	observe(events[2:])
	if got := capture.CaptureStatus(ctx, result.NewSessionID); got.ReasonCode != "" {
		t.Fatalf("resumed turn not verified: %+v", got)
	}
	if len(events) != 4 || events[3].Text != "continued-fixture-527" {
		t.Fatalf("replacement events %+v", events)
	}
}

func TestClaudeRecoveryUsesActiveProfileWithoutOwningItsFiles(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	defer srv.sessions.Shutdown()
	profile := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", profile)
	home := os.Getenv("HOME")
	const id = "claude-profile"
	saveOrphan(t, srv, id, sessionstore.AgentClaude, "native-thread")
	cwd := t.TempDir()
	if err := srv.sessionStore.UpdateAgentInfo(ctx, id, sessionstore.AgentInfo{CWD: cwd}); err != nil {
		t.Fatal(err)
	}
	path := claudeTranscriptPath(home, cwd, "native-thread")
	writeClaudeTranscript(t, path, `{"type":"user","message":{"content":"one"}}`)
	if got := NativeArchiveRootsFromHome(home).FirstPath("claude"); got != filepath.Join(profile, "projects") {
		t.Fatalf("native search root %q", got)
	}
	adapter := sessionsH.Adapter{Store: srv.sessionStore, Manager: srv.sessions, AgentHistoryPresent: archivedAgentHistoryPresent}
	rows, err := adapter.ListRecoverable(ctx)
	if err != nil || len(rows) != 1 || !rows[0].Recoverable {
		t.Fatalf("original eligibility %+v %v", rows, err)
	}
	meta, err := srv.sessionStore.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if size, err := archivedAgentHistorySize(meta); err != nil || size != 0 {
		t.Fatalf("derived path counted for retention: %d %v", size, err)
	}
	for name, body := range map[string]string{
		"truncated":     `{"type":"user",`,
		"preamble only": `{"type":"file-history-snapshot"}`,
		"wrong project": `{"type":"user","cwd":"/unrelated","message":{"content":"one"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			rows, err := adapter.ListRecoverable(ctx)
			if err != nil || len(rows) != 1 || rows[0].Recoverable {
				t.Fatalf("invalid history offered resume %+v %v", rows, err)
			}
			if _, err := adapter.Recover(ctx, sessionsH.RecoverInput{ID: id}); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
				t.Fatalf("invalid history accepted: %v", err)
			}
		})
	}
	if err := os.WriteFile(path, []byte(`{"type":"user","message":{"content":"one"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	rows, err = adapter.ListRecoverable(ctx)
	if err != nil || len(rows) != 1 || rows[0].Recoverable {
		t.Fatalf("changed profile eligibility %+v %v", rows, err)
	}
	if _, err := adapter.Recover(ctx, sessionsH.RecoverInput{ID: id}); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
		t.Fatalf("missing conversation: %v", err)
	}
	if len(srv.sessions.List()) != 0 {
		t.Fatal("started a shell without the original conversation")
	}
}
