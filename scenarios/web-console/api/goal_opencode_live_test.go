//go:build integration

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"web-console/backends/opencode"
	"web-console/internal/sessionstore"
)

// Exercise the installed server, production V2 projections, persisted decision
// and confirmation barrier. Only model responses, policy and the terminal
// transport are fixtures. Native prompts use the same session throughout.
func TestGoalAttachedOpenCodeLocalProvider(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	hold, started := make(chan struct{}), make(chan struct{})
	var once sync.Once
	const first = "fixture first goal"
	const next = "fixture followup after summary"
	const report = "progress\nGOAL-STATUS: continue - check"
	const final = "resolved\nGOAL-STATUS: achieved"
	const summary = "## Objective\n- fixture proof\n## Requirements\n- retain\n## Decisions\n- continue\n## Work State\n### Completed\n- checked\n### Active\n- test\n### Blocked\n- none\n## Next Move\n- verify\n## Relevant Files\n- none\n## Important Context\n- test"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body := string(data)
		reply := "fixture title"
		switch {
		case strings.LastIndex(body, "## Objective") > strings.LastIndex(body, `"role":"user"`):
			once.Do(func() { close(started) })
			select {
			case <-hold:
			case <-ctx.Done():
				return
			}
			reply = summary
		case strings.Contains(body, next):
			if !strings.Contains(body, "fixture proof") {
				t.Error("summary missing from resumed request")
			}
			reply = final
		case strings.Contains(body, first):
			reply = report
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: "+`{"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":null}]}`+"\n\n", reply)
		fmt.Fprint(w, `data: {"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":6000,"completion_tokens":9,"total_tokens":6009}}

data: [DONE]

`)
	}))
	defer provider.Close()
	home, work := t.TempDir(), t.TempDir()
	path := filepath.Join(work, "opencode.json")
	config := fmt.Sprintf(`{"enabled_providers":["fixture"],"model":"fixture/loop","small_model":"fixture/loop","provider":{"fixture":{"npm":"@ai-sdk/openai-compatible","name":"fixture","options":{"baseURL":"%s/v1","apiKey":"fixture"},"models":{"loop":{"name":"loop","limit":{"context":16000,"output":1024}}}}}}`, provider.URL)
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	pw := uuid.NewString()
	cmd := exec.CommandContext(ctx, "opencode", "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir = work
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_DATA_HOME=" + home + "/data", "XDG_CONFIG_HOME=" + home + "/config", "XDG_CACHE_HOME=" + home + "/cache", "OPENCODE_DISABLE_MODELS_FETCH=true", "OPENCODE_CONFIG=" + path, "OPENCODE_SERVER_PASSWORD=" + pw}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(out)
	if !scanner.Scan() || !strings.HasPrefix(scanner.Text(), "server listening on http://127.0.0.1:") {
		t.Fatal("local server unavailable", scanner.Text())
	}
	base := strings.TrimPrefix(scanner.Text(), "server listening on ")
	client := opencode.NewV2HTTPClient(base, pw)
	post := func(path string, body any) string {
		raw, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, "POST", base+path, strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.SetBasicAuth("opencode", pw)
		resp, err := client.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var ack struct{ Data struct{ ID string } }
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&ack) != nil || ack.Data.ID == "" {
			t.Fatalf("post %s: %d missing receipt", path, resp.StatusCode)
		}
		return ack.Data.ID
	}
	thread := post("/api/session", map[string]any{"title": "fixture", "location": map[string]string{"directory": work}, "model": map[string]string{"providerID": "fixture", "id": "loop"}})
	f := fixtureGoal(t)
	f.o.ThreadID, f.o.Sequence = thread, 0
	f.send = func(_ context.Context, _ string, o goalObservation, msg string) error {
		if o.ThreadID != thread {
			t.Fatal("wrong thread")
		}
		post("/api/session/"+thread+"/prompt", map[string]string{"text": msg})
		f.sent = append(f.sent, msg)
		return nil
	}
	f.decide = func(_ context.Context, in goalDecisionInput) (goalDecision, error) {
		if in.Initial && in.Output == "" {
			return goalDecision{Status: "running", Action: "start", Prompt: first}, nil
		}
		if in.Output != report || in.ContextTokens != 6009 || in.Model != "fixture/loop" {
			t.Fatalf("bad native evidence %+v", in)
		}
		return goalDecision{Status: "running", Action: "continue", Compact: true, Prompt: next}, nil
	}
	w := &OpenCodeWatcher{client: client, claimed: map[string]string{thread: "chat"}}
	srv := &Server{conversations: NewConversationStore(), opencodeWatcher: &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{w}}}
	f.compact = srv.nativeGoalCompaction
	var cursor opencode.Cursor
	refresh := func() {
		messages, err := client.SessionMessages(ctx, thread)
		if err != nil {
			t.Fatal(err)
		}
		w.cacheContextUsage(thread, messages)
		events, updated := opencode.Normalize(messages, cursor)
		cursor = updated
		for _, e := range events {
			srv.conversations.AppendNativeEvent(ctx, "chat", opencodeSource, e.Role, e.Text, &NativeProvenance{Provider: "opencode", SessionID: thread, MessageID: e.MessageID, TurnID: e.TurnID, BoundaryID: e.PartID})
		}
		states, err := client.SessionStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		state, present := states[thread]
		o := goalObservation{Managed: true, Idle: !present || state.Type == "idle", ThreadID: thread, Binding: f.o.Binding}
		if err := srv.goalConversation(ctx, "chat", &o); err != nil {
			t.Fatal(err)
		}
		srv.goalOpenCodeUsage(sessionstore.Metadata{}, &o)
		f.o = o
	}
	wait := func(check func() bool) {
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatalf("timeout: %+v", f.o)
			case <-time.After(120 * time.Millisecond):
				refresh()
			}
		}
	}
	f.request("start", 0)
	wait(func() bool { return f.o.Idle && f.o.Output == report })
	before := f.o.ReplyID
	stale := goalObservation{ThreadID: thread, ReplyID: "different", Tools: 1}
	srv.goalOpenCodeUsage(sessionstore.Metadata{}, &stale)
	if stale.ContextTokens != 0 || stale.Tools != 0 {
		t.Fatal("credited a different reply")
	}
	if _, err := srv.nativeGoalCompaction(ctx, "different", f.o, ""); err == nil {
		t.Fatal("compacted another owner")
	}

	f.sweep(ctx)
	pending, err := f.load(ctx, "chat")
	if err != nil || pending.Compaction == nil || pending.Compaction.Reply != before {
		t.Fatalf("no exact request: %+v %v", pending, err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("summary generation never started")
	}
	// A stale idle signal while the provider still has the summary request.
	f.o.Idle = true
	f.sweep(ctx)
	if len(f.sent) != 1 {
		t.Fatal("continuation sent before summary")
	}
	close(hold)
	wait(func() bool {
		state, err := client.CompactionState(ctx, thread, pending.Compaction.Request)
		if err != nil || state == "failed" {
			t.Fatalf("native compaction %q: %v", state, err)
		}
		return state == "completed" && f.o.Idle
	})
	refresh()
	f.o.Idle = false
	f.sweep(ctx)
	if len(f.sent) != 1 {
		t.Fatal("sent while session was busy")
	}
	wait(func() bool { return f.o.Idle })
	if f.o.ReplyID != before {
		t.Fatalf("summary replaced settled reply: %+v", f.o)
	}
	if request, err := client.CompactionForReply(ctx, thread, before); err != nil || request != pending.Compaction.Request {
		t.Fatalf("summary retry %s instead of %s, err %v", request, pending.Compaction.Request, err)
	}
	// Reproduce the observed interruption between completion and delivery.
	// An explicit retry must not compact twice or send the old prompt.
	f.o.InputRevision++
	f.sweep(ctx)
	stalled := f.request("", 0)
	if stalled.Goal.Status != "stalled" || len(f.sent) != 1 {
		t.Fatal(stalled, f.sent)
	}
	f.request("resume", stalled.Revision)
	retry, err := f.load(ctx, "chat")
	if err != nil || retry.Compaction == nil || retry.Compaction.Request != pending.Compaction.Request {
		t.Fatal(retry.Compaction, err)
	}
	f.sweep(ctx)
	if len(f.sent) != 2 || f.sent[1] != next {
		t.Fatal(f.sent)
	}
	wait(func() bool { return f.o.Idle && f.o.Output == final })
	if f.o.ReplyID == before || f.o.ReplyID == "" {
		t.Fatal("missing fresh reply")
	}
	t.Logf("thread=%s reply=%s summary=%s resumed=%s", thread, before, pending.Compaction.Request, f.o.ReplyID)
}
