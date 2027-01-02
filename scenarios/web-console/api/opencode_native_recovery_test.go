package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"web-console/backends/opencode"
	conversationH "web-console/handlers/conversation"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
)

// Exercise OpenCode's CLI, SQLite persistence and capture API in isolation.
// Only model inference and the terminal transport are simulated.
func TestNativeOpenCodeRecoveryRoundTrip(t *testing.T) {
	nativeOpenCodeRecovery(t, nil)
}

func nativeOpenCodeRecovery(t *testing.T, interact func(*testing.T, *exec.Cmd, string)) {
	binary := os.Getenv("WC_TEST_OPENCODE_BINARY")
	if binary == "" {
		t.Skip("set WC_TEST_OPENCODE_BINARY to a native OpenCode executable")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("expected absolute path")
	}
	useIsolatedSessionState(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	var terminal *ptyfake.FakePTYWithOutput
	var modelConfig, selected string
	managed := binary
	srv := newFakeTestServerWithFactory(func(spec pty.LaunchSpec) (pty.PTY, error) {
		terminal = ptyfake.NewFakePTYWithOutput()
		selected = spec.Env["WC_OPENCODE_BINARY"]
		modelConfig = spec.Env["OPENCODE_CONFIG_CONTENT"]
		return terminal, nil
	})
	srv.sessionStore = sessionstore.NewInMemory()
	srv.sessions.SetStore(srv.sessionStore)
	defer srv.sessions.Shutdown()
	home := os.Getenv("HOME")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	work := t.TempDir()
	var resumed, repeated atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var request struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Error(err)
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		if request.Model != "local" {
			t.Errorf("OpenCode sent a turn to %q instead of the selected local model", request.Model)
		}
		reply := "answer-fixture-274"
		if strings.Contains(string(body), "followup-fixture-379") {
			if strings.Contains(string(body), "hello-fixture-957") && strings.Contains(string(body), reply) {
				resumed.Store(true)
			}
			reply = "continued-fixture-527"
		}
		if strings.Contains(string(body), "third-fixture-381") {
			if strings.Contains(string(body), "hello-fixture-957") && strings.Contains(string(body), "answer-fixture-274") &&
				strings.Contains(string(body), "followup-fixture-379") && strings.Contains(string(body), "continued-fixture-527") {
				repeated.Store(true)
			}
			reply = "third-answer-829"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: "+`{"id":"test","object":"chat.completion.chunk","created":1,"model":"local","choices":[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`+"\n\ndata: [DONE]\n\n", reply)
	}))
	defer endpoint.Close()
	// A lost override must be observable even when the provider accepts both
	// models. Keep the project default and the explicit choice on loopback.
	config := fmt.Sprintf(`{"provider":{"fixture":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"%s/v1","apiKey":"fixture"},"models":{"local":{"name":"Local"},"fallback":{"name":"Project default"}}}},"model":"fixture/fallback","small_model":"fixture/local"}`, endpoint.URL)
	if err := os.WriteFile(filepath.Join(work, "opencode.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + os.Getenv("PATH"), "OPENCODE_DISABLE_MODELS_FETCH=1", "OPENCODE_DISABLE_AUTOUPDATE=1", "HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9", "NO_PROXY=localhost,127.0.0.1"}
	version, err := probeOpenCodeVersion(context.Background(), binary, work, env)
	if err != nil {
		t.Fatal(err)
	}
	major := providerMajor(version)
	if major != 1 && major != 2 {
		t.Fatalf("unsupported OpenCode major %d", major)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	run := func(prompt string) {
		t.Helper()
		terminal.Mu.Lock()
		if len(terminal.Inputs) != 1 {
			terminal.Mu.Unlock()
			t.Fatal("expected a single terminal submission")
		}
		command := strings.TrimSpace(string(terminal.Inputs[0]))
		args := strings.Fields(command)
		terminal.Mu.Unlock()
		if selected != managed {
			t.Fatalf("selected %q want %q", selected, managed)
		}
		if len(args) == 0 || args[0] != `"$WC_OPENCODE_BINARY"` {
			t.Fatalf("unexpected launch: %v", args)
		}
		cmd := exec.CommandContext(ctx, selected, args[1:]...)
		cmd.Env = env
		if runtime.GOOS != "windows" {
			if interact == nil {
				command = strings.Replace(command, args[0], args[0]+" run", 1) + " " + prompt
			}
			cmd = exec.CommandContext(ctx, "/bin/sh", "-c", "exec "+command)
			cmd.Env = append(env, "WC_OPENCODE_BINARY="+selected)
		}
		cmd.Dir = work
		if major == 2 {
			var modelDoc struct {
				Model string `json:"model"`
			}
			if err := json.Unmarshal([]byte(modelConfig), &modelDoc); err != nil || modelDoc.Model != "fixture/local" {
				t.Fatalf("missing interactive model: %q %v", modelConfig, err)
			}
			cmd.Env = append(cmd.Env, "OPENCODE_CONFIG_CONTENT="+modelConfig)
		}
		if interact != nil {
			interact(t, cmd, prompt)
			return
		}
		if runtime.GOOS == "windows" {
			cmd.Args = append(append([]string{selected, "run"}, args[1:]...), prompt)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %.500s", err, out)
		}
	}
	adapter := sessionsH.Adapter{Manager: srv.sessions, Store: srv.sessionStore, Events: srv.events, Metrics: srv.metrics, Conversations: srv.conversations, OpenCodeHistory: openCodeHistory, AgentHistoryPresent: archivedAgentHistoryPresent, PrepareOpenCode: prepareDesktopOpenCode}
	created, err := adapter.Create(ctx, sessionsH.CreateInput{AgentType: "opencode", LaunchCommand: "opencode -m fixture/local", ExecuteLaunchCommand: true, Backend: "persistent", Origin: "ui", WorkingDir: work, Cols: 100, Rows: 32})
	if err != nil {
		t.Fatal(err)
	}
	old := created.ID
	run("hello-fixture-957")
	capture, stop, err := startOpenCodeCapture(ctx, binary, work, env, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	client := opencode.NewClient(capture)
	rows, err := client.ListSessions(ctx, work)
	if err != nil || len(rows) != 1 {
		t.Fatalf("native sessions %v: %v", rows, err)
	}
	id := rows[0].ID
	initial, err := srv.sessionStore.Get(ctx, old)
	if err != nil || providerMajor(initial.ProviderVersion) != major || initial.LaunchCommand != "opencode -m fixture/local" || major == 2 && initial.AgentSessionID != id {
		t.Fatalf("launch metadata: %+v %v", initial, err)
	}
	watcher := NewOpenCodeWatcher(srv)
	watcher.major = major
	watcher.checkpoints = NewInMemoryAgentTranscriptCheckpointStore()
	watcher.reconcileInterval = 300 * time.Millisecond
	watcher.reconnectBackoff = 20 * time.Millisecond
	allowRestart := make(chan struct{})
	restarting := make(chan struct{})
	initialCapture := true
	watcher.startServer = func(parent context.Context) (opencode.Server, func(), error) {
		if initialCapture {
			initialCapture = false
			return capture, stop, nil
		}
		select {
		case <-restarting:
		default:
			close(restarting)
		}
		select {
		case <-parent.Done():
			return opencode.Server{}, nil, parent.Err()
		case <-allowRestart:
			return startOpenCodeCapture(parent, binary, work, env, 0)
		}
	}
	srv.opencodeWatcher = &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{watcher}}
	captureReader := conversationAdapter{srv: srv}
	watcher.Start()
	defer watcher.Stop()
	waitForEventCount(t, srv.conversations, old, 2, 10*time.Second)
	// Simulate losing only the capture child. Keep its replacement offline
	// through the next exchange so catching up requires a fresh API client.
	stop()
	select {
	case <-restarting:
	case <-time.After(5 * time.Second):
		t.Fatal("capture process exit did not trigger a restart")
	}
	if err := srv.sessionStore.MarkArchived(ctx, old, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	archive, err := adapter.ListArchived(ctx)
	if err != nil || len(archive) != 1 || archive[0].RestoreState != sessionsH.RestoreStateReopenable {
		t.Fatalf("before recovery: %+v %v", archive, err)
	}
	result := recoverWithDurableRetry(t, ctx, &adapter, old)
	args := strings.Fields(result.CommandSent)
	if len(args) < 3 || args[0] != `"$WC_OPENCODE_BINARY"` || args[1] != "--session" || args[2] != id {
		t.Fatalf("resume command %v", args)
	}
	observe := observeRecoveryStream(t, srv, result.NewSessionID)
	run("followup-fixture-379")
	if !resumed.Load() {
		t.Fatal("original context missing from follow-up")
	}
	if status := captureReader.CaptureStatus(ctx, result.NewSessionID); status.State == conversationH.CaptureCapturing || status.LastCapturedAt == "" {
		t.Fatalf("offline with copied history: %+v", status)
	}
	close(allowRestart)
	events := waitForEventCount(t, srv.conversations, result.NewSessionID, 4, 15*time.Second).Events
	observe(events[2:])
	if len(events) != 4 || events[3].Text != "continued-fixture-527" {
		t.Fatalf("replacement events %+v", events)
	}

	// Interrupt the recovered pane and resume again. Reuse the watcher to
	// exercise claim transfer and the existing transcript checkpoint.
	if err := srv.sessionStore.MarkOrphaned(ctx, result.NewSessionID, time.Now()); err != nil {
		t.Fatal(err)
	}
	// The scripted case models archives created before provider version tracking.
	if interact == nil {
		legacy, err := srv.sessionStore.Get(ctx, result.NewSessionID)
		if err != nil {
			t.Fatal(err)
		}
		legacy.ProviderVersion = ""
		if err := srv.sessionStore.Save(ctx, legacy); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate a changed default between crashes. Submit the actual terminal
	// input through a shell, including an install path with shell metacharacters.
	if runtime.GOOS != "windows" {
		root := filepath.Join(home, "managed $copy's")
		t.Setenv("OPENCODE_DATA_DIR", root)
		managed = filepath.Join(root, "cli", version+"-"+runtime.GOOS+"-"+runtime.GOARCH, "node_modules", "fixture", "bin", "opencode")
		if err := os.MkdirAll(filepath.Dir(managed), 0700); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\nexec '" + strings.ReplaceAll(binary, "'", "'\\''") + "' \"$@\"\n"
		if err := os.WriteFile(managed, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "opencode"), []byte(fmt.Sprintf("#!/bin/sh\necho %d.0.0\n", 3-major)), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	next := recoverWithDurableRetry(t, ctx, &adapter, result.NewSessionID)
	meta, err := srv.sessionStore.Get(ctx, next.NewSessionID)
	if err != nil || meta.AgentSessionID != id || meta.LaunchCommand != initial.LaunchCommand || providerMajor(meta.ProviderVersion) != major {
		t.Fatalf("second recovery metadata: %+v %v", meta, err)
	}
	observeNext := observeRecoveryStream(t, srv, next.NewSessionID)
	run("third-fixture-381")
	if !repeated.Load() {
		t.Fatal("second recovery lost prior model context")
	}
	got := waitForEventCount(t, srv.conversations, next.NewSessionID, 6, 10*time.Second)
	if status := captureReader.CaptureStatus(ctx, next.NewSessionID); status.State != conversationH.CaptureCapturing {
		t.Fatalf("after new native turn: %+v", status)
	}
	want := []string{"hello-fixture-957", "answer-fixture-274", "followup-fixture-379", "continued-fixture-527", "third-fixture-381", "third-answer-829"}
	observeNext(got.Events[4:])
	if len(got.Events) != len(want) || got.Cursor.LastSeenSequence != 0 {
		t.Fatalf("second recovery: %+v", got)
	}
	for i, event := range got.Events {
		if event.Sequence != int64(i+1) || event.Text != want[i] || event.SessionID != next.NewSessionID {
			t.Fatalf("recovered event %d: %+v", i, event)
		}
	}
}
