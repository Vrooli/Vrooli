//go:build integration && linux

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
	"sync/atomic"
	"testing"
	"time"
	"web-console/internal/pty"

	"github.com/google/uuid"
	"web-console/backends/opencode"
	"web-console/internal/backend"
	"web-console/internal/sessionstore"
)

// Delay only display delivery. The native server, input writer, tmux
// control channel and OpenCode TUI all keep running.
type delayedGoalDisplay struct {
	*tmuxPTY
	hold    atomic.Bool
	release <-chan struct{}
}

func (d *delayedGoalDisplay) Read(b []byte) (int, error) {
	n, err := d.tmuxPTY.Read(b)
	if d.hold.Load() {
		<-d.release
	}
	return n, err
}

// Reattach the actual OpenCode TUI on a mobile-sized tmux pane. All model
// traffic stays in the fixture and both OpenCode processes use empty homes.
func TestGoalOpenCodeMobileReattach(t *testing.T)  { runMobileGoal(t, false) }
func TestGoalOpenCodeMobileFirstTurn(t *testing.T) { runMobileGoal(t, true) }

func runMobileGoal(t *testing.T, fresh bool) {
	requireTmux(t)
	useIsolatedSessionState(t)
	socket, err := os.MkdirTemp("/tmp", "wc-mobile-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socket)
	t.Setenv("WC_TMUX_SOCKET", filepath.Join(socket, "tmux.sock"))
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		reply := "fixture ready\nGOAL-STATUS: continue - verify the whole result"
		if strings.LastIndex(body, "## Objective") > strings.LastIndex(body, `"role":"user"`) {
			reply = "## Objective\n- mobile summary fixture\n## Next Move\n- verify"
		} else if strings.Contains(body, "preserve the violet fixture") {
			if !strings.Contains(body, "mobile summary fixture") {
				t.Error("restored guidance arrived without the native summary")
			}
			reply = "fixture done\nGOAL-STATUS: achieved"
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
	stream, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(stream)
	if !scanner.Scan() || !strings.HasPrefix(scanner.Text(), "server listening on http://127.0.0.1:") {
		t.Fatal("local server unavailable", scanner.Text())
	}
	base := strings.TrimPrefix(scanner.Text(), "server listening on ")
	client := opencode.NewV2HTTPClient(base, pw)

	post := func(path, body string) string {
		req, err := http.NewRequestWithContext(ctx, "POST", base+path, strings.NewReader(body))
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
			t.Fatalf("post %s returned %s", path, resp.Status)
		}
		return ack.Data.ID
	}
	thread := ""
	if !fresh {
		thread = post("/api/session", fmt.Sprintf(`{"title":"fixture","location":{"directory":%q},"model":{"providerID":"fixture","id":"loop"}}`, work))
		post("/api/session/"+thread+"/prompt", `{"text":"initial request"}`)
	}
	waitFor := func(timeout time.Duration, check func() bool) bool {
		for until := time.Now().Add(timeout); time.Now().Before(until) && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
			if check() {
				return true
			}
		}
		return false
	}
	history := func() []opencode.Emission {
		messages, err := client.SessionMessages(ctx, thread)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := opencode.Normalize(messages, opencode.Cursor{})
		return out
	}
	if !fresh && !waitFor(8*time.Second, func() bool { return len(history()) == 2 }) {
		t.Fatal("fixture reply unavailable")
	}
	id := uuid.NewString()
	name := tmuxSessionPrefix + id
	width, height, ready := "44", "26", "Ask "
	args := []string{"opencode", "--server", base}
	if !fresh {
		width, height, ready = "51", "29", "fixture ready"
		args = append(args, "-s", thread)
	}
	pane := tmuxCmd(append([]string{"-f", "/dev/null", "new-session", "-d", "-s", name, "-x", width, "-y", height, "-c", work}, args...)...)
	pane.Env = append(cmd.Env, "TERM=xterm-256color", "LANG=C.UTF-8", "SHELL=/bin/sh")
	pane.Dir = work
	if out, err := pane.CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	}
	defer tmuxCmd("kill-server").Run()
	capture := func() string { out, _ := tmuxCmd("capture-pane", "-pt", name).Output(); return string(out) }
	if !waitFor(9*time.Second, func() bool { return strings.Contains(capture(), ready) }) {
		t.Fatalf("OpenCode did not render: %q", capture())
	}
	s := newFakeTestServerWithFactory(nil)
	s.sessions.SetActivityFactory(s.newActivityDetector)
	gate, release := context.WithCancel(ctx)
	defer release()
	display := &delayedGoalDisplay{release: gate.Done()}
	s.sessions.SetTmuxHooks(func(name string) (pty.PTY, error) {
		attached, err := tmuxAttach(name)
		if err != nil {
			return nil, err
		}
		display.tmuxPTY = attached
		return display, nil
	}, DiscoverTmuxSessions, refreshTmuxOptions, func(name string) { _ = tmuxCmd("kill-session", "-t", name).Run() }, tmuxSessionPrefix)
	s.sessionStore = sessionstore.NewInMemory()
	m := sessionstore.Metadata{ID: id, CWD: work, AgentType: sessionstore.AgentOpenCode, AgentSessionID: thread, Backend: backend.Persistent, Status: sessionstore.StatusAwaitingRecovery, Cols: 140, Rows: 46, Created: time.Now(), OrphanedAt: time.Now()}
	if err := s.sessionStore.Save(ctx, m); err != nil {
		t.Fatal(err)
	}
	s.opencodeWatcher = &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{{claimed: map[string]string{thread: id}, client: client}}}
	if ok, err := s.sessions.ReattachInterrupted(ctx, s.sessionStore, m); err != nil || !ok {
		t.Fatalf("reattach: %v", err)
	}
	defer s.sessions.Delete(context.Background(), id)
	sess, ok := s.sessions.Get(id)
	if !ok {
		t.Fatal("reattachment lost")
	}
	describe := func() string {
		v, screen := sess.ScreenWithText(false)
		a, _ := sess.Activity()
		return fmt.Sprintf("cursor=%+v grid=%dx%d state=%s revision=%d emu=%q tmux=%q", v.Cursor, len(v.Cells[0]), len(v.Cells), a.State, sess.InputRevision(), screen, capture())
	}
	if fresh {
		if !waitFor(3*time.Second, func() bool { _, text := sess.ScreenWithText(false); return strings.Contains(text, "Ask ") }) {
			t.Fatal(describe())
		}
		sess.ActivityDetector().OnFrame()
		db := setupTestDB(t)
		if _, err := db.Exec("INSERT INTO sessions(id) VALUES(?)", id); err != nil {
			t.Fatal(err)
		}
		const first = "Check the first task on mobile."
		goals := &conversationGoals{db: db, observe: s.goalObserve, send: s.goalSend, decide: func(context.Context, goalDecisionInput) (goalDecision, error) {
			return goalDecision{Prompt: first}, nil
		}}
		state, err := goals.process(ctx, id, goalRequest{Action: "start", Mode: "managed", Objective: first}, false)
		if err != nil || state.Goal == nil || state.Goal.Status != "running" {
			t.Fatalf("start: %v %+v %s", err, state.Goal, describe())
		}
		if !waitFor(8*time.Second, func() bool {
			sessions, e := client.ListSessions(ctx, work)
			if e != nil || len(sessions) != 1 {
				return false
			}
			thread = sessions[0].ID
			return len(history()) >= 2
		}) {
			t.Fatal(describe())
		}
		out := history()
		if len(out) != 2 || out[0].Role != "user" || out[0].Text != first || out[1].Role != "assistant" || sess.InputRevision() != 2 {
			t.Fatalf("wrong first turn: %+v %s", out, describe())
		}
		return
	}
	var o goalObservation
	if !waitFor(8*time.Second, func() bool { o, err = s.goalObserve(ctx, id); return err == nil && o.Idle }) {
		t.Fatalf("no composer: %+v %v %s", o, err, describe())
	}
	v, _ := sess.ScreenWithText(false)
	if len(v.Cells) != 29 || len(v.Cells[0]) != 51 {
		t.Fatal(describe())
	}
	const prompt = "Continue this managed goal. Keep the original acceptance criteria.\nCheck every previously reported result and retain the established evidence.\nRe-read the charter, then carry the next substantive task to verification.\nExplain outstanding work and record how each result was checked.\nEnd with GOAL-STATUS: continue or GOAL-STATUS: achieved."
	// Simulate the stale Web Console view observed on a recovered pane.
	display.hold.Store(true)
	defer release()
	sent := make(chan error, 1)
	go func() { sent <- s.goalSend(ctx, id, o, prompt) }()
	if !waitFor(3*time.Second, func() bool { return strings.Contains(capture(), "[Pasted ~5 lines]") }) {
		t.Fatalf("paste never appeared in the pane: %s", describe())
	}
	select {
	case err := <-sent:
		t.Fatalf("delivery returned before repaint: %v %s", err, describe())
	case <-time.After(750 * time.Millisecond):
	}
	v, _ = sess.ScreenWithText(false)
	if !goalEmptyComposer(v, m.AgentType) || sess.InputRevision() != o.InputRevision+1 || len(history()) != 2 {
		t.Fatalf("expected one staged paste and no Enter: %s", describe())
	}
	release()
	if err := <-sent; err != nil {
		t.Fatalf("send: %v %s", err, describe())
	}
	if !waitFor(6*time.Second, func() bool { return len(history()) >= 4 }) {
		t.Fatalf("no provider turn: %s", describe())
	}
	out := history()
	if len(out) != 4 || out[2].Role != "user" || out[2].Text != prompt || out[3].Role != "assistant" || sess.InputRevision() != o.InputRevision+2 {
		t.Fatalf("unexpected receipt: %+v %s", out, describe())
	}
	t.Logf("native session %s, post-reattach user message %s, reply %s", thread, out[2].MessageID, out[3].MessageID)

	// Optional cross-scenario replay. The running policy endpoint only
	// evaluates observations. The provider remains the isolated loopback.
	manager := os.Getenv("WC_TEST_GOAL_DECISION_URL")
	if manager == "" {
		return
	}
	watcher := s.opencodeWatcher.captures[0]
	var cursor opencode.Cursor
	refresh := func() bool {
		messages, err := client.SessionMessages(ctx, thread)
		if err != nil {
			t.Fatal(err)
		}
		watcher.cacheContextUsage(thread, messages)
		events, next := opencode.Normalize(messages, cursor)
		cursor = next
		for _, e := range events {
			s.conversations.AppendNativeEvent(ctx, id, opencodeSource, e.Role, e.Text, &NativeProvenance{Provider: "opencode", SessionID: thread, MessageID: e.MessageID, TurnID: e.TurnID, BoundaryID: e.PartID})
		}
		o, err = s.goalObserve(ctx, id)
		return err == nil && o.Idle
	}
	if !waitFor(6*time.Second, func() bool { return refresh() && o.ReplyID == out[3].MessageID && o.ContextTokens >= 6000 }) {
		t.Fatalf("usage unavailable: %+v %s", o, describe())
	}
	db := setupTestDB(t)
	if _, err := db.Exec("INSERT INTO sessions(id) VALUES(?)", id); err != nil {
		t.Fatal(err)
	}
	g := &conversationGoals{db: db, observe: s.goalObserve, send: func(ctx context.Context, id string, o goalObservation, prompt string) error {
		err := s.goalSend(ctx, id, o, prompt)
		if err != nil {
			t.Logf("goal submission: %v %s", err, describe())
		}
		return err
	}, compact: s.goalCompaction,
		decide: func(ctx context.Context, in goalDecisionInput) (goalDecision, error) {
			in.ContextLimit = 16000 // the isolated provider's declared capacity
			return requestGoalDecision(ctx, manager, in)
		}}
	record := goalRecord{Binding: o.Binding, Steering: "preserve the violet fixture", Goal: &conversationGoal{Mode: "managed", Status: "running", Turns: 1, Objective: "finish the mobile fixture"}}
	if err := g.save(ctx, id, &record); err != nil {
		t.Fatal(err)
	}
	g.sweep(ctx)
	held, err := g.load(ctx, id)
	if err != nil || held.Compaction == nil || held.Compaction.Reply != out[3].MessageID || held.Goal.Turns != 1 {
		t.Fatalf("no summary barrier: %+v %v", held.Goal, err)
	}
	t.Logf("policy: %s", held.Compaction.Decision.Reason)
	if !waitFor(10*time.Second, func() bool {
		if !refresh() {
			return false
		}
		g.sweep(ctx)
		current, err := g.load(ctx, id)
		if err != nil || current.Goal.Status != "running" {
			t.Fatalf("continuation stopped: %+v %v", current.Goal, err)
		}
		return current.Goal.Turns == 2
	}) {
		t.Fatalf("no continuation: %s", describe())
	}
	if !waitFor(8*time.Second, func() bool { return refresh() && strings.Contains(o.Output, "fixture done") }) {
		t.Fatalf("missing restored reply: %s", describe())
	}
	n := 0
	for _, e := range history() {
		if e.Role == "user" && strings.Contains(e.Text, record.Steering) {
			n++
			if strings.Count(e.Text, record.Steering) != 1 || strings.Count(e.Text, record.Goal.Objective) != 1 {
				t.Fatal("lost or duplicated objective or steering")
			}
		}
	}
	if n != 1 || sess.InputRevision() != 4 {
		t.Fatalf("unexpected deliveries %d revision %d", n, sess.InputRevision())
	}
	t.Logf("mobile summary %s resumed as %s", held.Compaction.Request, o.ReplyID)
}
