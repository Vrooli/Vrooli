package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"web-console/backends/opencode"
	"web-console/internal/sessionstore"
)

type failingConversationRepository struct {
	ConversationRepository
	failAppend *bool
}

func TestOpenCodeWatcherCachesLatestNativeContextUsage(t *testing.T) {
	w := &OpenCodeWatcher{}
	var assistant opencode.MessageWithParts
	assistant.Info.Role = "assistant"
	assistant.Info.ModelID = "provider/model-x"
	assistant.Info.Tokens.Input = 120_000
	assistant.Info.Tokens.Cache.Read = 10_000
	assistant.Info.Tokens.Cache.Write = 2_000
	var user opencode.MessageWithParts
	user.Info.Role = "user"
	w.cacheContextUsage("native-session", []opencode.MessageWithParts{assistant, user})
	usage, ok := w.ContextUsage("native-session")
	if !ok || !usage.Found || usage.Tokens != 132_000 || usage.Model != "provider/model-x" {
		t.Fatalf("cached usage = %+v, %v", usage, ok)
	}
	w.cacheContextUsage("native-session", []opencode.MessageWithParts{user})
	usage, ok = w.ContextUsage("native-session")
	if ok || usage.Found {
		t.Fatalf("missing native usage must not return a stale reading: %+v, %v", usage, ok)
	}
}

func (r *failingConversationRepository) AppendEvent(ctx context.Context, event ConversationEvent) (ConversationEvent, error) {
	if *r.failAppend {
		return ConversationEvent{}, errors.New("injected conversation append failure")
	}
	return r.ConversationRepository.AppendEvent(ctx, event)
}

// fakeOpenCodeClient is a programmable opencode.Client for watcher tests.
type fakeOpenCodeClient struct {
	mu       sync.Mutex
	sessions []opencode.Session
	messages map[string][]opencode.MessageWithParts
	// eventsFn, if set, drives the SSE seam; nil blocks until ctx cancel.
	eventsFn      func(ctx context.Context, onEvent func(opencode.Event)) error
	messageErrors map[string]error
	listCalls     int
	listDirs      []string
	eventCalls    int
	messageCalls  []string
	replies       []string // "requestID:reply" per ReplyPermission call

	// scopeByDirectory makes ListSessions behave like a real managed server:
	// an empty directory resolves to serverDirectory and only sessions whose
	// Directory matches the resolved scope are returned.
	scopeByDirectory bool
	serverDirectory  string
}

func (f *fakeOpenCodeClient) ReplyPermission(_ context.Context, _, requestID, reply string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = append(f.replies, requestID+":"+reply)
	return nil
}

func (f *fakeOpenCodeClient) ListSessions(_ context.Context, directory string) ([]opencode.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	f.listDirs = append(f.listDirs, directory)
	if f.scopeByDirectory {
		if directory == "" {
			directory = f.serverDirectory
		}
		var scoped []opencode.Session
		for _, s := range f.sessions {
			if s.Directory == directory {
				scoped = append(scoped, s)
			}
		}
		return scoped, nil
	}
	return append([]opencode.Session(nil), f.sessions...), nil
}

func (f *fakeOpenCodeClient) SessionMessages(_ context.Context, sessionID string) ([]opencode.MessageWithParts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messageCalls = append(f.messageCalls, sessionID)
	if err := f.messageErrors[sessionID]; err != nil {
		return nil, err
	}
	return append([]opencode.MessageWithParts(nil), f.messages[sessionID]...), nil
}

func TestOpenCodeWatcherPreservesArchivedClaimsWithoutFetchingHistory(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	ctx := context.Background()
	if err := srv.sessionStore.UpdateAgentInfo(ctx, paneID, sessionstore.AgentInfo{AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_archived", CWD: "/work"}); err != nil {
		t.Fatal(err)
	}
	_, retained := srv.conversations.AppendNativeEvent(ctx, paneID, opencodeSource, "user", "already retained", &NativeProvenance{Provider: "opencode", SessionID: "ses_archived", MessageID: "retained"})
	if !retained.Appended {
		t.Fatal("could not seed retained conversation")
	}
	if err := srv.sessionStore.MarkArchived(ctx, paneID, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	client := &fakeOpenCodeClient{sessions: []opencode.Session{ocSession("ses_archived", "/work")}, messages: map[string][]opencode.MessageWithParts{"ses_archived": {ocUser(10, "retained provider message")}}}
	w.reconcileAll(ctx, client)
	if len(client.messageCalls) != 0 {
		t.Fatalf("archived history fetched: %v", client.messageCalls)
	}
	if err := srv.sessionStore.Save(ctx, sessionstore.Metadata{ID: "unbound", AgentType: sessionstore.AgentOpenCode, CWD: "/work", Created: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	w.reconcileAll(ctx, client)
	if len(client.messageCalls) != 0 || w.claimed["ses_archived"] != "" {
		t.Fatal("archived native identity was released for reassignment")
	}
	if state := srv.conversations.ListSession(ctx, paneID); len(state.Events) != 1 || state.Events[0].Text != "already retained" {
		t.Fatal("retained archive content changed")
	}
	if err := srv.sessionStore.MarkUnarchived(ctx, paneID); err != nil {
		t.Fatal(err)
	}
	w.reconcileAll(ctx, client)
	if len(client.messageCalls) != 1 || len(srv.conversations.ListSession(ctx, paneID).Events) != 2 {
		t.Fatal("explicit unarchive did not resume capture")
	}
	if err := srv.sessionStore.Delete(ctx, paneID); err != nil {
		t.Fatal(err)
	}
	w.reconcileAll(ctx, client)
	if len(client.messageCalls) != 1 {
		t.Fatal("missing metadata target was polled after deletion")
	}
}

func (f *fakeOpenCodeClient) SessionStatus(context.Context) (map[string]opencode.SessionStatus, error) {
	return map[string]opencode.SessionStatus{}, nil
}
func (f *fakeOpenCodeClient) AbortSession(context.Context, string) error                  { return nil }
func (f *fakeOpenCodeClient) RevertMessage(context.Context, string, string, string) error { return nil }

func (f *fakeOpenCodeClient) Events(ctx context.Context, onEvent func(opencode.Event)) error {
	f.mu.Lock()
	f.eventCalls++
	fn := f.eventsFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, onEvent)
	}
	<-ctx.Done()
	return ctx.Err()
}

// ocSession builds a session stamped as created now (after the test pane).
func ocSession(id, dir string) opencode.Session {
	s := opencode.Session{ID: id, Directory: dir}
	s.Time.Created = time.Now().UnixMilli()
	return s
}

// ocUser builds a user message with the native ids OpenCode always supplies.
// The ids matter: AppendNativeEvent dedups on provenance, so fixtures without
// them collapse distinct messages into one.
func ocUser(created int64, text string) opencode.MessageWithParts {
	id := fmt.Sprintf("msg_user_%d", created)
	m := opencode.MessageWithParts{Parts: []opencode.Part{{ID: id + "_part", Type: "text", Text: text}}}
	m.Info.ID = id
	m.Info.Role = "user"
	m.Info.Time.Created = created
	return m
}

func ocAssistant(parent string, created, completed int64, text string) opencode.MessageWithParts {
	id := fmt.Sprintf("msg_asst_%d_%d", created, completed)
	m := opencode.MessageWithParts{Parts: []opencode.Part{{ID: id + "_part", Type: "text", Text: text}}}
	m.Info.ID = id
	m.Info.ParentID = parent
	m.Info.Role = "assistant"
	m.Info.Time.Created = created
	m.Info.Time.Completed = completed
	return m
}

// newOpenCodeWatcherTest wires a watcher with an in-memory checkpoint store and
// a sessionStore seeded with one live opencode pane (CWD /work).
func newOpenCodeWatcherTest(t *testing.T) (*Server, *OpenCodeWatcher, string) {
	t.Helper()
	srv, sess := newCodexTailerTestServer(t)
	srv.agentCheckpointStore = NewInMemoryAgentTranscriptCheckpointStore()
	store := sessionstore.NewInMemory()
	if err := store.Save(context.Background(), sessionstore.Metadata{
		ID:        sess.ID,
		AgentType: sessionstore.AgentOpenCode,
		CWD:       "/work",
		Created:   time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	srv.sessionStore = store
	w := &OpenCodeWatcher{
		server:      srv,
		checkpoints: srv.agentCheckpointStore,
		claimed:     map[string]string{},
	}
	return srv, w, sess.ID
}

func TestOpenCodeWatcherResolvesMissingPaneCWD(t *testing.T) {
	cwd := t.TempDir()
	t.Setenv("WC_DEFAULT_CWD", cwd)
	srv, sess := newCodexTailerTestServer(t)
	srv.agentCheckpointStore = NewInMemoryAgentTranscriptCheckpointStore()
	store := sessionstore.NewInMemory()
	if err := store.Save(context.Background(), sessionstore.Metadata{
		ID: sess.ID, AgentType: sessionstore.AgentOpenCode, Created: time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	srv.sessionStore = store
	w := &OpenCodeWatcher{server: srv, checkpoints: srv.agentCheckpointStore, claimed: map[string]string{}}
	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", cwd)},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "hi")},
		},
	}

	w.reconcileAll(context.Background(), client)

	if state := srv.conversations.ListSession(context.Background(), sess.ID); len(state.Events) != 1 {
		t.Fatalf("missing-CWD pane was not attributed: %+v", state.Events)
	}
}

func TestOpenCodeWatcher_BackfillAttributesAndReconciles(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "hi"), ocAssistant("msg_user_10", 20, 30, "hello back")},
		},
	}

	w.reconcileAll(context.Background(), client)

	// The managed server scopes listing to its own directory, so the watcher
	// must also query each live pane's cwd to discover cross-directory sessions.
	client.mu.Lock()
	dirs := append([]string(nil), client.listDirs...)
	client.mu.Unlock()
	if !slices.Contains(dirs, "/work") {
		t.Fatalf("watcher did not query the pane cwd; queried %v", dirs)
	}

	state := srv.conversations.ListSession(context.Background(), paneID)
	if len(state.Events) != 2 {
		t.Fatalf("expected 2 events, got %d: %+v", len(state.Events), state.Events)
	}
	if state.Events[0].Source != opencodeSource || state.Events[0].Text != "hi" {
		t.Fatalf("user event wrong: %+v", state.Events[0])
	}
	if state.Events[1].Text != "hello back" {
		t.Fatalf("assistant event wrong: %+v", state.Events[1])
	}
	// Agent identity persisted for recovery.
	meta, _ := srv.sessionStore.Get(context.Background(), paneID)
	if meta.AgentSessionID != "ses_a" {
		t.Fatalf("expected agent session id ses_a, got %q", meta.AgentSessionID)
	}
}

// A single managed `opencode serve` scopes its session listing to its own
// working directory. A pane started elsewhere is invisible to that unscoped
// list, and used to be silently uncaptured. The watcher must query the pane's
// own cwd to find it.

func TestOpenCodeMajorVersion(t *testing.T) {
	dir := t.TempDir()
	for version, want := range map[string]int{"1.19.5": 1, "opencode v2.2.5": 2} {
		path := filepath.Join(dir, strings.ReplaceAll(version, " ", "-"))
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+version+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		raw, err := probeOpenCodeVersion(context.Background(), path, dir, os.Environ())
		if got := providerMajor(raw); err != nil || got != want {
			t.Errorf("%q major = %d, want %d", version, got, want)
		}
	}
}

func TestOpenCodeWatcherCapturesV2Sessions(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	created := time.Now().UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"data": []map[string]any{{
					"id": "ses_v2", "title": "v2", "location": map[string]string{"directory": "/work"},
					"time": map[string]int64{"created": created, "updated": created},
				}},
				"cursor": map[string]any{"previous": nil, "next": nil},
			})
		case "/api/session/ses_v2/message":
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "msg_u", "type": "user", "text": "hi from v2", "time": map[string]int64{"created": created + 1}},
					{"id": "msg_a", "type": "assistant", "time": map[string]int64{"created": created + 2, "completed": created + 3}, "content": []map[string]string{{"type": "text", "text": "hello from v2"}}},
				},
				"cursor": map[string]any{"previous": nil, "next": nil},
			})
		default:
			http.NotFound(rw, r)
		}
	}))
	defer server.Close()

	w.reconcileAll(context.Background(), opencode.NewV2HTTPClient(server.URL, ""))

	state := srv.conversations.ListSession(context.Background(), paneID)
	if len(state.Events) != 2 || state.Events[0].Text != "hi from v2" || state.Events[1].Text != "hello from v2" {
		t.Fatalf("v2 events = %+v", state.Events)
	}
	meta, _ := srv.sessionStore.Get(context.Background(), paneID)
	if meta.AgentSessionID != "ses_v2" {
		t.Fatalf("v2 attribution = %q", meta.AgentSessionID)
	}
}

func TestOpenCodeWatcher_DiscoversSessionsOutsideServerScope(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t) // pane cwd is /work
	client := &fakeOpenCodeClient{
		scopeByDirectory: true,
		serverDirectory:  "/server", // server runs in a different directory
		sessions:         []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "hi"), ocAssistant("msg_user_10", 20, 30, "hello")},
		},
	}

	w.reconcileAll(context.Background(), client)

	state := srv.conversations.ListSession(context.Background(), paneID)
	if len(state.Events) != 2 {
		t.Fatalf("session in the pane's directory must be discovered; got %d events: %+v", len(state.Events), state.Events)
	}
}

func TestOpenCodeWatcher_ReconcileIsIdempotent(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "hi"), ocAssistant("msg_user_10", 20, 30, "hello")},
		},
	}
	ctx := context.Background()
	w.reconcileAll(ctx, client)
	w.reconcileAll(ctx, client)
	w.reconcileAll(ctx, client)

	state := srv.conversations.ListSession(context.Background(), paneID)
	if len(state.Events) != 2 {
		t.Fatalf("re-running reconciliation must not duplicate; got %d: %+v", len(state.Events), state.Events)
	}
}

func TestOpenCodeWatcher_DoesNotAdvanceCursorWhenProjectionAppendFails(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	failAppend := true
	srv.conversations = NewConversationStoreWithRepository(&failingConversationRepository{
		ConversationRepository: NewInMemoryConversationRepository(),
		failAppend:             &failAppend,
	})
	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "retry me")},
		},
	}

	w.reconcileAll(context.Background(), client)
	if state := srv.conversations.ListSession(context.Background(), paneID); len(state.Events) != 0 {
		t.Fatalf("failed projection must not create a conversation event: %+v", state.Events)
	}
	if _, ok, err := srv.agentCheckpointStore.Get(context.Background(), opencodeSource, "ses_a"); err != nil {
		t.Fatalf("read checkpoint: %v", err)
	} else if ok {
		t.Fatal("failed projection must leave the native cursor behind for retry")
	}

	failAppend = false
	w.reconcileAll(context.Background(), client)
	state := srv.conversations.ListSession(context.Background(), paneID)
	if len(state.Events) != 1 || state.Events[0].Text != "retry me" {
		t.Fatalf("retry should recover the previously failed projection: %+v", state.Events)
	}
	if _, ok, err := srv.agentCheckpointStore.Get(context.Background(), opencodeSource, "ses_a"); err != nil {
		t.Fatalf("read retry checkpoint: %v", err)
	} else if !ok {
		t.Fatal("successful retry must advance the native cursor")
	}
}

func TestOpenCodeWatcher_FiltersByDirectory(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	client := &fakeOpenCodeClient{
		// Session in a DIFFERENT directory than the pane's cwd.
		sessions: []opencode.Session{ocSession("ses_other", "/somewhere/else")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_other": {ocUser(10, "not mine")},
		},
	}
	w.reconcileAll(context.Background(), client)

	if state := srv.conversations.ListSession(context.Background(), paneID); len(state.Events) != 0 {
		t.Fatalf("session from another directory must not be attributed; got %+v", state.Events)
	}
}

func TestOpenCodeWatcher_SkipsAmbiguousSameDirCandidates(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	// Add a SECOND live opencode pane in the same cwd → a single session matches
	// both panes and must not be routed to either.
	second, err := srv.sessions.Create(context.Background(), "", 80, 24, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.sessions.Delete(context.Background(), second.ID) }()
	store := srv.sessionStore
	if err := store.Save(context.Background(), sessionstore.Metadata{
		ID:        second.ID,
		AgentType: sessionstore.AgentOpenCode,
		CWD:       "/work",
		Created:   time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "ambiguous")},
		},
	}
	w.reconcileAll(context.Background(), client)

	if state := srv.conversations.ListSession(context.Background(), paneID); len(state.Events) != 0 {
		t.Fatalf("ambiguous candidate must not be routed; got %+v", state.Events)
	}
	if state := srv.conversations.ListSession(context.Background(), second.ID); len(state.Events) != 0 {
		t.Fatalf("ambiguous candidate must not be routed; got %+v", state.Events)
	}
}

func TestOpenCodeWatcher_ReconnectsAndReconciles(t *testing.T) {
	srv, _, paneID := newOpenCodeWatcherTest(t)

	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "hi"), ocAssistant("msg_user_10", 20, 30, "hello")},
		},
	}
	// First Events call returns immediately (simulating a dropped stream); the
	// run loop must reconnect and call Events again.
	var once sync.Once
	client.eventsFn = func(ctx context.Context, _ func(opencode.Event)) error {
		var first bool
		once.Do(func() { first = true })
		if first {
			return context.DeadlineExceeded // stream dropped
		}
		<-ctx.Done()
		return ctx.Err()
	}

	w := &OpenCodeWatcher{
		server:      srv,
		checkpoints: srv.agentCheckpointStore,
		claimed:     map[string]string{},
		startServer: func(context.Context) (opencode.Server, func(), error) {
			return opencode.Server{URL: "http://127.0.0.1:0", Major: 1}, func() {}, nil
		},
		newClient:         func(opencode.Server) opencode.Client { return client },
		reconcileInterval: 50 * time.Millisecond,
		reconnectBackoff:  20 * time.Millisecond,
		stopCh:            make(chan struct{}),
	}
	w.Start()
	t.Cleanup(w.Stop)

	state := waitForEventCount(t, srv.conversations, paneID, 2, 3*time.Second)
	if state.Events[1].Text != "hello" {
		t.Fatalf("unexpected events after reconnect: %+v", state.Events)
	}
	client.mu.Lock()
	calls := client.eventCalls
	client.mu.Unlock()
	if calls < 2 {
		t.Fatalf("expected at least one reconnect (>=2 Events calls), got %d", calls)
	}
}

func TestOpenCodeWatcher_RestoresClaimsAfterRestart(t *testing.T) {
	srv, _, paneID := newOpenCodeWatcherTest(t)
	// Simulate a pane already attributed before restart.
	if err := srv.sessionStore.UpdateAgentInfo(context.Background(), paneID, sessionstore.AgentInfo{
		AgentType:      sessionstore.AgentOpenCode,
		AgentSessionID: "ses_a",
	}); err != nil {
		t.Fatal(err)
	}
	w := &OpenCodeWatcher{
		server:      srv,
		checkpoints: srv.agentCheckpointStore,
		claimed:     map[string]string{},
	}

	client := &fakeOpenCodeClient{
		sessions: []opencode.Session{ocSession("ses_a", "/work")},
		messages: map[string][]opencode.MessageWithParts{
			"ses_a": {ocUser(10, "resumed"), ocAssistant("msg_user_10", 20, 30, "after restart")},
		},
	}
	w.reconcileAll(context.Background(), client)

	state := srv.conversations.ListSession(context.Background(), paneID)
	if len(state.Events) != 2 || state.Events[0].Text != "resumed" {
		t.Fatalf("restored claim should reconcile existing session; got %+v", state.Events)
	}
}

type observedOpenCodeClient struct {
	*fakeOpenCodeClient
	lists chan struct{}
}

func (c *observedOpenCodeClient) ListSessions(ctx context.Context, directory string) ([]opencode.Session, error) {
	sessions, err := c.fakeOpenCodeClient.ListSessions(ctx, directory)
	select {
	case c.lists <- struct{}{}:
	default:
	}
	return sessions, err
}

func TestOpenCodeWatcherKeepalivesDoNotFetchConversationHistory(t *testing.T) {
	srv, _, paneID := newOpenCodeWatcherTest(t)
	callbacks := make(chan func(opencode.Event), 1)
	fake := &fakeOpenCodeClient{sessions: []opencode.Session{ocSession("ses_a", "/work")}, messages: map[string][]opencode.MessageWithParts{"ses_a": {ocUser(10, "first")}}}
	fake.eventsFn = func(ctx context.Context, onEvent func(opencode.Event)) error {
		callbacks <- onEvent
		<-ctx.Done()
		return ctx.Err()
	}
	client := &observedOpenCodeClient{fakeOpenCodeClient: fake, lists: make(chan struct{}, 1000)}
	w := &OpenCodeWatcher{server: srv, checkpoints: srv.agentCheckpointStore, claimed: map[string]string{}, startServer: func(context.Context) (opencode.Server, func(), error) {
		return opencode.Server{Major: 1}, func() {}, nil
	}, newClient: func(opencode.Server) opencode.Client { return client }, reconcileInterval: time.Hour, stopCh: make(chan struct{})}
	w.Start()
	t.Cleanup(w.Stop)
	onEvent := <-callbacks
	waitForEventCount(t, srv.conversations, paneID, 1, time.Second)
	// Initial discovery queries both the server directory and pane cwd.
initialLists:
	for {
		select {
		case <-client.lists:
		default:
			break initialLists
		}
	}
	for i := 0; i < 100; i++ {
		onEvent(opencode.Event{Type: "server.heartbeat"})
		onEvent(opencode.Event{Type: "server.connected"})
	}
	select {
	case <-client.lists:
		t.Fatal("stream keepalive fetched sessions/history despite no conversation changes")
	case <-time.After(100 * time.Millisecond):
	}
	// A content event still catches up the complete native history promptly.
	fake.mu.Lock()
	fake.messages["ses_a"] = append(fake.messages["ses_a"], ocAssistant("msg_user_10", 20, 30, "second"))
	fake.mu.Unlock()
	onEvent(opencode.Event{Type: "message.updated", Properties: map[string]interface{}{"sessionID": "ses_a"}})
	state := waitForEventCount(t, srv.conversations, paneID, 2, time.Second)
	if state.Events[1].Text != "second" {
		t.Fatalf("content event did not reconcile: %+v", state.Events)
	}
}

func TestOpenCodeCaptureServerDisablesOnlyItsOwnFileWatcher(t *testing.T) {
	parent := []string{"PATH=/tools", "OPENCODE_EXPERIMENTAL_DISABLE_FILEWATCHER=false", "UNCHANGED=value"}
	original := slices.Clone(parent)
	cmd := openCodeCaptureServerCommand("/tools/opencode", "/project", parent)
	if !slices.Equal(parent, original) {
		t.Fatal("capture helper mutated interactive launch environment")
	}
	if cmd.Dir != "/project" || !slices.Equal(cmd.Args, []string{"/tools/opencode", "serve", "--hostname", "127.0.0.1", "--port", "0"}) {
		t.Fatalf("capture ownership/listener changed: %+v", cmd)
	}
	var flags []string
	for _, entry := range cmd.Environ() {
		if strings.HasPrefix(entry, "OPENCODE_EXPERIMENTAL_DISABLE_FILEWATCHER=") {
			flags = append(flags, entry)
		}
	}
	if !slices.Equal(flags, []string{"OPENCODE_EXPERIMENTAL_DISABLE_FILEWATCHER=true"}) {
		t.Fatalf("helper override is ambiguous: %+v", flags)
	}
}

func TestOpenCodeRecoveredPaneOwnsCapture(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("restart=%t", restart), func(t *testing.T) {
			ctx := context.Background()
			srv, w, old := newOpenCodeWatcherTest(t)
			const native = "ses_exact"
			const next = "recovered"
			client := &fakeOpenCodeClient{sessions: []opencode.Session{ocSession(native, "/work")}, messages: map[string][]opencode.MessageWithParts{native: {ocUser(10, "before")}}}
			w.reconcileAll(ctx, client)
			if err := srv.sessionStore.Save(ctx, sessionstore.Metadata{ID: next, AgentType: sessionstore.AgentOpenCode, AgentSessionID: native, CWD: "/work", Status: sessionstore.StatusLive}); err != nil {
				t.Fatal(err)
			}
			if err := srv.conversations.CopySession(ctx, old, next); err != nil {
				t.Fatal(err)
			}
			// The source advanced after the copy. Its cursor must not hide this turn.
			client.messages[native] = append(client.messages[native], ocUser(20, "during"))
			calls := len(client.messageCalls)
			w.reconcileAll(ctx, client)
			if len(client.messageCalls) != calls {
				t.Fatal("polled a conversation with two live owners")
			}
			// Simulate a read already in progress when the second pane appeared.
			w.reconcileSession(ctx, client, native, old)
			if err := srv.sessionStore.MarkDismissed(ctx, old, next); err != nil {
				t.Fatal(err)
			}
			if restart {
				w = &OpenCodeWatcher{server: srv, checkpoints: srv.agentCheckpointStore, claimed: map[string]string{}}
			}
			client.messages[native] = append(client.messages[native], ocUser(30, "after"))
			w.reconcileAll(ctx, client)
			w.reconcileAll(ctx, client)
			// A delayed refresh from the old pane cannot reclaim the session.
			w.reconcileSession(ctx, client, native, old)
			if got := w.claimed[native]; got != next {
				t.Fatalf("capture still bound to %q", got)
			}
			got := srv.conversations.ListSession(ctx, next).Events
			if len(got) != 3 || got[0].Text != "before" || got[1].Text != "during" || got[2].Text != "after" {
				t.Fatalf("recovered transcript: %+v", got)
			}
			if n := len(srv.conversations.ListSession(ctx, old).Events); n != 2 {
				t.Fatalf("dismissed pane grew to %d events", n)
			}
		})
	}
}

func TestOpenCodeWatcherRestartsCaptureAndReplaysOnlyMissingMessages(t *testing.T) {
	srv, _, pane := newOpenCodeWatcherTest(t)
	ctx := context.Background()
	if err := srv.sessionStore.UpdateAgentInfo(ctx, pane, sessionstore.AgentInfo{AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_a"}); err != nil {
		t.Fatal(err)
	}
	died := make(chan struct{})
	first := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_a": {ocUser(10, "first")}}}
	second := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_a": {ocUser(10, "first"), ocUser(20, "while offline")}}}
	w := NewOpenCodeWatcher(srv)
	w.reconnectBackoff = time.Millisecond
	w.reconcileInterval = time.Hour
	attempts, stops := 0, 0
	w.startServer = func(context.Context) (opencode.Server, func(), error) {
		attempts++
		stop := func() { stops++ }
		switch attempts {
		case 1:
			return opencode.Server{}, nil, errors.New("startup failed")
		case 2:
			return opencode.Server{Major: 1, URL: "first", Done: died}, stop, nil
		default:
			return opencode.Server{Major: 1, URL: "second"}, stop, nil
		}
	}
	w.newClient = func(server opencode.Server) opencode.Client {
		if server.URL == "first" {
			return first
		}
		return second
	}
	w.Start()
	t.Cleanup(func() {
		w.Stop()
		if attempts != 3 || stops != 2 || w.nativeClient() != nil {
			t.Errorf("attempts=%d stops=%d stale=%t", attempts, stops, w.nativeClient() != nil)
		}
	})
	waitForEventCount(t, srv.conversations, pane, 1, 3*time.Second)
	w.setPendingPermission(pane, "stale-request")
	close(died)
	state := waitForEventCount(t, srv.conversations, pane, 2, 3*time.Second)
	if len(state.Events) != 2 || state.Events[0].Text != "first" || state.Events[1].Text != "while offline" || w.nativeClient() != second {
		t.Fatalf("after restart: %+v", state.Events)
	}
	if err := w.ReplyPermission(ctx, pane, "once"); err == nil {
		t.Fatal("old request survived capture exit")
	}
}

func TestOpenCodeWatcherStopCancelsStartup(t *testing.T) {
	srv, _, _ := newOpenCodeWatcherTest(t)
	w := NewOpenCodeWatcher(srv)
	started := make(chan struct{})
	w.startServer = func(ctx context.Context) (opencode.Server, func(), error) {
		close(started)
		<-ctx.Done()
		return opencode.Server{}, nil, ctx.Err()
	}
	w.Start()
	<-started
	stopped := make(chan struct{})
	go func() { w.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("shutdown stalled during capture startup")
	}
}

func TestOpenCodeWatcherCaptureEvidence(t *testing.T) {
	srv, w, pane := newOpenCodeWatcherTest(t)
	srv.opencodeWatcher = &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{w}}
	a := conversationAdapter{srv: srv}
	ctx := context.Background()
	meta, _ := srv.sessionStore.Get(ctx, pane)
	meta.AgentSessionID = "ses_a"
	meta.ProviderVersion = "2.3.2"
	w.major = 2
	client := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_a": {ocUser(10, "old")}}}
	check := func(reason string) {
		t.Helper()
		if status := a.diagnose(meta); status.ReasonCode != reason {
			t.Fatalf("want %q got %+v", reason, status)
		}
	}
	w.client = client
	reconcile := func() { w.reconcileSession(ctx, client, "ses_a", pane) }
	reconcile()
	check("opencode_resume_pending")
	client.messages["ses_a"] = append(client.messages["ses_a"], ocUser(time.Now().UnixMilli()+1, "new"))
	reconcile()
	check("")
	w.client = nil
	check("opencode_capture_pending")
	w.client = client
	meta.ProviderVersion = "1.19.5"
	check("opencode_capture_pending")
	meta.ProviderVersion = "2.3.2"
	meta.ID = "replacement"
	check("opencode_capture_unavailable")
	meta.ID = pane
	client.messages["ses_a"] = nil
	reconcile()
	check("opencode_resume_pending")
	obs := w.observations["ses_a"]
	obs.started = time.Now().Add(-time.Minute)
	w.observations["ses_a"] = obs
	check("opencode_capture_pending")
}

func TestOpenCodeWatcherMigratesTimestampCursorWithoutDuplicates(t *testing.T) {
	srv, w, pane := newOpenCodeWatcherTest(t)
	ctx := context.Background()
	client := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_a": {ocUser(10, "first")}}}
	reconcile := func() { w.reconcileSession(ctx, client, "ses_a", pane) }
	reconcile()
	w.saveCursor("ses_a", pane, opencode.Cursor{LastUserCreated: 10})
	missing := ocUser(10, "missing")
	missing.Info.ID = "msg_other"
	missing.Parts[0].ID = "part_other"
	client.messages["ses_a"] = append(client.messages["ses_a"], missing)
	reconcile()
	reconcile()
	got := srv.conversations.ListSession(ctx, pane).Events
	if len(got) != 2 || got[0].Text != "first" || got[1].Text != "missing" || got[1].Sequence != 2 {
		t.Fatalf("migration: %+v", got)
	}
}

func TestOpenCodeWatcherSignalsSilentCaptureChanges(t *testing.T) {
	srv, w, pane := newOpenCodeWatcherTest(t)
	srv.hub = NewConversationHub()
	sub, _, _ := srv.hub.Subscribe(0)
	defer srv.hub.Unsubscribe(sub)
	client := &fakeOpenCodeClient{messageErrors: make(map[string]error)}
	w.client = client
	check := func(want int) {
		t.Helper()
		if len(sub.events) != want {
			t.Fatalf("got %d notifications, want %d", len(sub.events), want)
		}
		for range want {
			event := <-sub.events
			if event.Kind != HubKindConversationCaptureChanged || event.SessionID != pane {
				t.Fatalf("unexpected event %+v", event)
			}
		}
	}
	reconcile := func() { w.reconcileSession(context.Background(), client, "ses_a", pane) }
	reconcile()
	reconcile()
	check(1)
	client.messageErrors["ses_a"] = errors.New("reader offline")
	reconcile()
	reconcile()
	check(1)
	delete(client.messageErrors, "ses_a")
	reconcile()
	check(1)
	w.disconnectReader()
	check(1)
	reconcile() // late response from disconnected client
	check(0)
	w.client = &fakeOpenCodeClient{}
	w.reconcileSession(context.Background(), w.client, "ses_a", pane)
	check(1)
}

func TestGoalWaitsForOpenCodeFinalAfterIdleStatus(t *testing.T) {
	w := &OpenCodeWatcher{claimed: map[string]string{"native": "chat"}}
	s := &Server{opencodeWatcher: &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{w}}}
	step := ocAssistant("parent", 1, 2, "Let me record the work:")
	step.Info.Finish = "tool-calls"
	final := ocAssistant("parent", 3, 4, "GOAL-STATUS: continue - next film")
	final.Info.Finish = "stop"
	streaming := final
	streaming.Info.Time.Completed = 0
	o := goalObservation{Idle: true, ThreadID: "native", OutputSequence: 2, ReplyID: step.Info.ID}
	for _, messages := range [][]opencode.MessageWithParts{{step}, {step, streaming}, {step, final}} {
		w.cacheContextUsage("native", messages)
		s.goalOpenCodeUsage(sessionstore.Metadata{}, &o)
		if !o.UsagePending {
			t.Fatal("evaluated intermediate progress")
		}
	}
	o.ReplyID = final.Info.ID
	s.goalOpenCodeUsage(sessionstore.Metadata{}, &o)
	if o.UsagePending {
		t.Fatal("final report never became eligible")
	}
}
