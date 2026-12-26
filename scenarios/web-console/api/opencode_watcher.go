package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cli-core/agenttranscript"
	"github.com/vrooli/cli-core/cliutil"
	"web-console/backends/opencode"
	"web-console/internal/config"
	"web-console/internal/sessionstore"

	"github.com/vrooli/vrooli/packages/capabilityprobe"
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
)

var errOpenCodeServeTimeout = errors.New("opencode serve did not report a listening URL in time")

const (
	opencodeSource            = "opencode_api"
	opencodeReconcileInterval = 15 * time.Second
	opencodeReconnectBackoff  = 2 * time.Second
	// attribution slack tolerates a small clock/timing gap between web-console
	// recording the pane and opencode stamping the session it spawns.
	opencodeAttributionSlack = 10 * time.Second
)

// OpenCodeWatcher captures OpenCode conversations through the `opencode serve`
// HTTP API. It owns a single loopback server instance, subscribes to its SSE
// event stream, and reconciles affected sessions through the full-history
// `/session/{id}/message` endpoint rather than trusting deltas. A per-session
// high-water-mark cursor (persisted in agent_transcript_checkpoints) makes
// restart and SSE reconnect idempotent.
//
// Attribution is by identity first: the launcher preselects an OpenCode 2
// session id and records it per pane (opencodeversion.PaneBinding), and the
// pane binds when that session appears. Panes without a binding fall back to
// directory + creation time + mutual uniqueness over root sessions only.
// Ambiguous matches are skipped, never guessed, so one project's sessions
// never bleed into another pane.
//
// DOC: docs/guides/CONVERSATION_TRACKING.md
// DOC: docs/internal/TEMPORAL-FLOWS.md
type OpenCodeWatcher struct {
	server        *Server
	checkpoints   AgentTranscriptCheckpointStore
	target        openCodeCaptureTarget // protected by the owning group's mutex
	targetChanged chan struct{}

	// Seams for tests: startServer yields a server descriptor + stop func;
	// newClient builds the matching API client.
	startServer func(context.Context) (opencode.Server, func(), error)
	newClient   func(server opencode.Server) opencode.Client

	// bindingRoot resolves the Web Console session state root that holds the
	// launcher's per-pane native session bindings. Nil disables bindings.
	bindingRoot func() string

	reconcileInterval time.Duration
	reconnectBackoff  time.Duration
	// major is the OpenCode generation this capture server speaks. Zero means
	// unknown (the historical single-server test/fallback path).
	major int

	stopCh chan struct{}
	wg     sync.WaitGroup

	mu           sync.Mutex
	observations map[string]openCodeObservation
	client       opencode.Client
	claimed      map[string]string // opencode session id -> web-console session id
	contextUsage map[string]openCodeContextUsage
	// badBindings remembers panes whose unreadable binding was already logged.
	badBindings map[string]bool
	// pendingPermission is the permission request each pane is waiting on:
	// web-console session id -> OpenCode request id.
	pendingPermission map[string]string
}

func NewOpenCodeWatcher(server *Server) *OpenCodeWatcher {
	return &OpenCodeWatcher{
		server:            server,
		checkpoints:       server.agentCheckpointStore,
		contextUsage:      make(map[string]openCodeContextUsage),
		startServer:       spawnOpenCodeServe,
		newClient:         opencode.NewClient,
		bindingRoot:       resolveSessionStateRoot,
		reconcileInterval: opencodeReconcileInterval,
		reconnectBackoff:  opencodeReconnectBackoff,
		stopCh:            make(chan struct{}),
		claimed:           make(map[string]string),
	}
}

func (w *OpenCodeWatcher) Start() {
	w.wg.Add(1)
	go w.run()
}

func (w *OpenCodeWatcher) Stop() {
	close(w.stopCh)
	w.wg.Wait()
}

func (w *OpenCodeWatcher) run() {
	defer w.wg.Done()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-w.stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()
	base := w.reconnectBackoff
	if base <= 0 {
		base = opencodeReconnectBackoff
	}
	delay := base
	for ctx.Err() == nil {
		started := time.Now()
		server, stop, err := w.startServer(ctx)
		if err == nil {
			w.watchServer(ctx, server)
		}
		if stop != nil {
			stop()
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= time.Minute {
			delay = base
		}
		if err != nil {
			log.Printf("opencode-watcher: capture unavailable (%v), retrying in %s", err, delay)
		} else {
			log.Printf("opencode-watcher: capture process exited, restarting in %s", delay)
		}
		select {
		case <-ctx.Done():
			return
		case <-w.targetChanged:
			delay = base
			continue
		case <-time.After(delay):
		}
		delay = min(2*delay, time.Minute)
	}
}

// A dropped event stream can reuse the current server. Process exit requires
// a fresh port and credentials. Drain the old reader before replaying history.
func (w *OpenCodeWatcher) watchServer(parent context.Context, server opencode.Server) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		select {
		case <-server.Done:
			cancel()
		case <-ctx.Done():
		}
	}()
	log.Printf("opencode-watcher: managed server at %s (API v%d)", server.URL, server.Major)
	client := w.newClient(server)
	w.mu.Lock()
	w.client = client
	w.mu.Unlock()
	var worker sync.WaitGroup
	defer func() {
		cancel()
		w.disconnectReader()
		worker.Wait()
	}()

	// Debounced reconcile worker fed by SSE events and a periodic safety-net
	// ticker. Coalescing avoids a full reconcile per message.part.updated burst.
	trigger := make(chan struct{}, 1)
	worker.Go(func() { w.reconcileWorker(ctx, client, trigger) })

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		// One reconcile on (re)connect catches anything the stream missed while
		// we were not subscribed.
		signal(trigger)
		err := client.Events(ctx, func(ev opencode.Event) {
			// Transport liveness carries no changed conversation. The explicit
			// connection reconcile above and the safety ticker already cover
			// recovery; a heartbeat must not reload every retained history.
			if ev.Type == "server.heartbeat" || ev.Type == "server.connected" {
				return
			}
			w.applyActivity(ev)
			signal(trigger)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("opencode-watcher: event stream ended (%v); reconnecting", err)
		}
		backoff := w.reconnectBackoff
		if backoff <= 0 {
			backoff = opencodeReconnectBackoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (w *OpenCodeWatcher) reconcileWorker(ctx context.Context, client opencode.Client, trigger <-chan struct{}) {
	interval := w.reconcileInterval
	if interval <= 0 {
		interval = opencodeReconcileInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.reconcileAll(ctx, client)
		case <-trigger:
			w.reconcileAll(ctx, client)
		}
	}
}

func (w *OpenCodeWatcher) captureEligible(m sessionstore.Metadata) bool {
	if m.AgentType != sessionstore.AgentOpenCode || m.Retired() || m.Status == sessionstore.StatusAwaitingRecovery {
		return false
	}
	major := providerMajor(m.ProviderVersion)
	return (w.major == 0 || major == 0 || major == w.major) && w.paneIsLive(m)
}

// Use one catalog snapshot for discovery and delivery. A recovery copies the
// native ID to a new pane and dismisses the old one, even while this watcher
// keeps running. Never pick between two live owners by SQL or map order.
func (w *OpenCodeWatcher) reconcileAll(ctx context.Context, client opencode.Client) {
	if w.server == nil || w.server.sessionStore == nil {
		return
	}
	metas, err := w.server.sessionStore.List(ctx)
	if err != nil {
		return
	}
	active := make(map[string]bool)
	var live []sessionstore.Metadata
	// Empty owner lists reserve identities without polling a retired pane.
	owners := make(map[string][]string)
	for _, m := range metas {
		if m.AgentType != sessionstore.AgentOpenCode {
			continue
		}
		id := m.AgentSessionID
		if id != "" && len(owners[id]) == 0 {
			owners[id] = nil
		}
		if !w.captureEligible(m) {
			continue
		}
		active[m.ID] = true
		live = append(live, m)
		if id != "" {
			owners[id] = append(owners[id], m.ID)
		}
	}
	panes := w.attributionPanes(live)
	if len(panes) > 0 {
		sessions, err := w.listCandidateSessions(ctx, client, panes)
		if err != nil {
			log.Printf("opencode-watcher: list sessions: %v", err)
		} else {
			// Retained identities stay reserved without fetching archived transcripts.
			available := sessions[:0]
			for _, session := range sessions {
				if _, reserved := owners[session.ID]; !reserved {
					available = append(available, session)
				}
			}
			w.attribute(panes, available)
		}
	}
	w.mu.Lock()
	for id, obs := range w.observations {
		if !active[obs.pane] {
			delete(w.observations, id)
		}
	}
	pairs := make(map[string]string, len(w.claimed))
	for id, pane := range w.claimed {
		// A pane can host more than one successive native run.
		if active[pane] {
			pairs[id] = pane
		}
	}
	w.mu.Unlock()
	for id, candidates := range owners {
		if len(candidates) == 1 {
			pairs[id] = candidates[0]
		} else {
			delete(pairs, id)
		}
	}
	for id, pane := range pairs {
		if ctx.Err() != nil {
			return
		}
		w.reconcileSession(ctx, client, id, pane)
	}
}

// listCandidateSessions fetches sessions for every directory a pane awaiting
// attribution might occupy. A managed `opencode serve` scopes GET /session to
// its own working directory, so one unscoped list only ever exposes panes that
// share that directory and silently hides the rest. Listing each pane cwd closes
// that gap; the unscoped list stays as a fallback for panes whose cwd is unknown.
func (w *OpenCodeWatcher) listCandidateSessions(ctx context.Context, client opencode.Client, panes []openCodeAttributionPane) ([]opencode.Session, error) {
	queries := append([]string{""}, opencodePaneDirectories(panes)...)
	seen := make(map[string]bool)
	var sessions []opencode.Session
	var firstErr error
	for _, directory := range queries {
		found, err := client.ListSessions(ctx, directory)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, session := range found {
			if seen[session.ID] {
				continue
			}
			seen[session.ID] = true
			sessions = append(sessions, session)
		}
	}
	if len(sessions) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return sessions, nil
}

// paneIsLive keeps dead catalog rows from widening attribution ambiguity. A
// manager that has not been wired (older test/embedding) keeps the metadata as
// the only evidence.
func (w *OpenCodeWatcher) paneIsLive(meta sessionstore.Metadata) bool {
	if w.server == nil || w.server.sessions == nil {
		return true
	}
	if _, ok := w.server.sessions.Get(meta.ID); ok {
		return true
	}
	// A restarted API may not have reattached every tmux pane yet. The durable
	// row is still authoritative while the pane is not archived, orphaned or
	// detached; otherwise the messages view stays empty until someone clicks
	// the pane again.
	return meta.ArchivedAt.IsZero() && meta.OrphanedAt.IsZero()
}

// openCodeAttributionPane is a live opencode pane that still needs a native
// session: either it has none yet, or its launch binding names a newer one
// (OpenCode was started again in the same pane).
type openCodeAttributionPane struct {
	meta sessionstore.Metadata
	// binding is the launch-time session the pane recorded; bound reports
	// whether one exists for this capture's major.
	binding opencodeversion.PaneBinding
	bound   bool
}

// attributionPanes returns the panes that are waiting for a native session.
// The pane's resolved cwd is filled in so listing and the directory fallback
// see the launch directory rather than "anywhere".
func (w *OpenCodeWatcher) attributionPanes(metas []sessionstore.Metadata) []openCodeAttributionPane {
	root := ""
	if w.bindingRoot != nil {
		root = w.bindingRoot()
	}
	w.mu.Lock()
	claimedSession := make(map[string]bool, len(w.claimed))
	claimedPane := make(map[string]bool, len(w.claimed))
	for ocID, wcID := range w.claimed {
		claimedSession[ocID] = true
		claimedPane[wcID] = true
	}
	w.mu.Unlock()

	var panes []openCodeAttributionPane
	for _, m := range metas {
		binding, bound := w.paneLaunchBinding(root, m.ID)
		if bound && w.major > 0 && binding.ProviderMajor > 0 && binding.ProviderMajor != w.major {
			continue // launched on the other major; that capture binds it
		}
		switch {
		case bound && binding.NativeSessionID != m.AgentSessionID && !claimedSession[binding.NativeSessionID]:
			// A launch binding the pane has not adopted yet.
		case !bound && m.AgentSessionID == "" && !claimedPane[m.ID]:
			// An unbound pane left to the directory fallback.
		default:
			continue
		}
		if strings.TrimSpace(m.CWD) == "" {
			// Older rows could lose the resolved launch directory after the
			// adapter overwrote the manager's value. An empty value means the
			// default launch directory, not "every directory".
			m.CWD = config.ResolveWorkingDir()
		}
		panes = append(panes, openCodeAttributionPane{meta: m, binding: binding, bound: bound})
	}
	return panes
}

// paneLaunchBinding reads the session the launcher preselected for this pane.
func (w *OpenCodeWatcher) paneLaunchBinding(root, paneID string) (opencodeversion.PaneBinding, bool) {
	if strings.TrimSpace(root) == "" {
		return opencodeversion.PaneBinding{}, false
	}
	binding, ok, err := opencodeversion.ReadPaneBinding(root, paneID)
	if err != nil {
		w.mu.Lock()
		if w.badBindings == nil {
			w.badBindings = make(map[string]bool)
		}
		first := !w.badBindings[paneID]
		w.badBindings[paneID] = true
		w.mu.Unlock()
		if first {
			log.Printf("opencode-watcher: ignoring unreadable launch binding for pane %s: %v", paneID, err)
		}
		return opencodeversion.PaneBinding{}, false
	}
	return binding, ok
}

// opencodePaneDirectories returns the distinct cwds of panes awaiting a
// session — the directories a session could be started in. Claimed panes
// reconcile through the claim map, so they need no listing.
func opencodePaneDirectories(panes []openCodeAttributionPane) []string {
	seen := make(map[string]bool)
	var directories []string
	for _, p := range panes {
		directory := p.meta.CWD
		if directory == "" || seen[directory] {
			continue
		}
		seen[directory] = true
		directories = append(directories, directory)
	}
	return directories
}

// attribute binds native sessions to panes.
//
// A pane whose launcher preselected its session is bound by identity as soon as
// that session exists (OpenCode creates it on the first prompt). Such a pane
// never takes part in the directory fallback, so it can neither be misrouted
// nor make another pane ambiguous.
//
// The directory fallback covers panes without a binding (OpenCode 1, or
// `--continue`). It considers only root sessions — a subagent child belongs to
// its parent's conversation — and claims a pair only when it is mutually unique:
// the session matches exactly one candidate pane and that pane matches exactly
// one session. Concurrent same-directory sessions are skipped, never guessed.
func (w *OpenCodeWatcher) attribute(panes []openCodeAttributionPane, sessions []opencode.Session) {
	if w.server == nil || w.server.sessionStore == nil || len(panes) == 0 {
		return
	}

	w.mu.Lock()
	claimedSession := make(map[string]bool, len(w.claimed))
	for ocID := range w.claimed {
		claimedSession[ocID] = true
	}
	w.mu.Unlock()

	sessionByID := make(map[string]opencode.Session, len(sessions))
	for _, s := range sessions {
		sessionByID[s.ID] = s
	}
	reserved := make(map[string]bool)
	var fallback []sessionstore.Metadata
	for _, p := range panes {
		if !p.bound {
			fallback = append(fallback, p.meta)
			continue
		}
		id := p.binding.NativeSessionID
		reserved[id] = true
		if s, ok := sessionByID[id]; ok && !claimedSession[id] {
			w.claim(p.meta.ID, s, "launch binding")
			claimedSession[id] = true
		}
	}
	if len(fallback) == 0 {
		return
	}

	// Candidate edges between fallback panes and unclaimed root sessions.
	paneMatches := make(map[string][]string)    // pane id -> session ids
	sessionMatches := make(map[string][]string) // session id -> pane ids
	for _, s := range sessions {
		if claimedSession[s.ID] || reserved[s.ID] || s.ParentID != "" {
			continue
		}
		for _, p := range fallback {
			if !opencodeSessionMatchesPane(s, p) {
				continue
			}
			paneMatches[p.ID] = append(paneMatches[p.ID], s.ID)
			sessionMatches[s.ID] = append(sessionMatches[s.ID], p.ID)
		}
	}

	for paneID, sessionIDs := range paneMatches {
		if len(sessionIDs) != 1 {
			continue // pane is ambiguous across sessions
		}
		sID := sessionIDs[0]
		if len(sessionMatches[sID]) != 1 {
			continue // session is ambiguous across panes
		}
		w.claim(paneID, sessionByID[sID], "directory match")
	}
}

// opencodeSessionMatchesPane is the per-edge attribution predicate: a session
// created at/after the pane (minus slack) and, when the pane's cwd is known,
// in the same directory.
func opencodeSessionMatchesPane(s opencode.Session, p sessionstore.Metadata) bool {
	if !p.Created.IsZero() {
		earliest := p.Created.Add(-opencodeAttributionSlack).UnixMilli()
		// A pane can resume an older session (for example after a Web Console
		// restart), so creation alone is too strict. A session updated after the
		// pane is evidence that this pane is using it now.
		if s.Time.Created < earliest && s.Time.Updated < earliest {
			return false
		}
	}
	if p.CWD != "" && s.Directory != p.CWD {
		return false
	}
	return true
}

func (w *OpenCodeWatcher) claim(paneID string, s opencode.Session, how string) {
	w.mu.Lock()
	if _, exists := w.claimed[s.ID]; exists {
		w.mu.Unlock()
		return
	}
	w.claimed[s.ID] = paneID
	w.mu.Unlock()

	if w.server.sessionStore != nil {
		if err := w.server.sessionStore.UpdateAgentInfo(context.Background(), paneID, sessionstore.AgentInfo{
			AgentType:      sessionstore.AgentOpenCode,
			AgentSessionID: s.ID,
			CWD:            s.Directory,
			LastActivityAt: time.Now(),
		}); err != nil {
			// Do not permanently consume the native session when its catalog
			// projection could not be persisted. A later reconciliation can
			// safely retry the attribution.
			w.mu.Lock()
			delete(w.claimed, s.ID)
			w.mu.Unlock()
			log.Printf("opencode-watcher: persist attribution %s -> %s: %v", s.ID, paneID, err)
			return
		}
	}
	log.Printf("opencode-watcher: attributed session %s -> pane %s (%s)", s.ID, paneID, how)
}

type openCodeObservation struct {
	pane    string
	started time.Time
	latest  int64
	ok      bool
}

// A reader can fail or recover without adding a single conversation row.

func (w *OpenCodeWatcher) disconnectReader() {
	w.mu.Lock()
	previous := w.observations
	w.client = nil
	w.observations = nil
	w.pendingPermission = nil
	w.mu.Unlock()
	notified := make(map[string]bool)
	for _, obs := range previous {
		if obs.ok && !notified[obs.pane] {
			notified[obs.pane] = true
			w.server.captureChanged(obs.pane)
		}
	}
}

func (w *OpenCodeWatcher) observe(client opencode.Client, id string, obs openCodeObservation) {
	w.mu.Lock()
	prev := w.observations[id]
	if w.client != client || prev.started.After(obs.started) {
		w.mu.Unlock()
		return
	}
	if w.observations == nil {
		w.observations = make(map[string]openCodeObservation)
	}
	w.observations[id] = obs
	w.mu.Unlock()
	if prev.pane != obs.pane || prev.ok != obs.ok || (obs.ok && (obs.started.Sub(prev.started) > 2*opencodeReconcileInterval || (prev.latest > 0 && obs.latest == 0))) {
		w.server.captureChanged(obs.pane)
	}
}

func (w *OpenCodeWatcher) reconcileSession(ctx context.Context, client opencode.Client, ocID, wcID string) {
	obs := openCodeObservation{pane: wcID, started: time.Now()}
	messages, err := client.SessionMessages(ctx, ocID)
	if err != nil {
		if ctx.Err() == nil {
			w.observe(client, ocID, obs)
		}
		log.Printf("opencode-watcher: messages for %s: %v", ocID, err)
		return
	}
	// Ownership can change during provider I/O. Discard a late response for
	// the retired source instead of moving the claim and checkpoint back.
	if w.server.sessionStore != nil {
		meta, err := w.server.sessionStore.Get(ctx, wcID)
		if err != nil || !w.captureEligible(meta) {
			return
		}
	}
	// The provider response confirms this server actually serves the session.
	// Keep provider I/O outside the lock shared with activity and permission events.
	w.mu.Lock()
	w.claimed[ocID] = wcID
	w.mu.Unlock()
	w.cacheContextUsage(ocID, messages)
	// The old pane may have advanced after CopySession. Replay once on
	// transfer and let durable native event identities suppress copied rows.
	cur := w.loadCursor(ocID, wcID)
	emissions, next := opencode.Normalize(messages, cur)
	var published []ConversationEvent
	allAppended := true
	for _, e := range emissions {
		provenance := &NativeProvenance{Provider: "opencode", SessionID: ocID, MessageID: e.MessageID, TurnID: e.TurnID, BoundaryID: e.PartID}
		event, result := w.server.conversations.AppendNativeEvent(ctx, wcID, opencodeSource, e.Role, e.Text, provenance)
		if result.Appended && !result.Duplicate {
			published = append(published, event)
		}
		if !result.Appended {
			log.Printf("opencode-watcher: could not save %s message for pane %s: %s", e.Role, wcID, result.Code)
			allAppended = false
		}
	}
	obs.ok = allAppended
	// A saved checkpoint can outlive the history served by this reader.
	for _, m := range messages {
		if !next.Seen[m.Info.ID] {
			continue
		}
		switch m.Info.Role {
		case "user":
			obs.latest = max(obs.latest, m.Info.Time.Created)
		case "assistant":
			obs.latest = max(obs.latest, m.Info.Time.Completed)
		}
	}
	w.observe(client, ocID, obs)
	for _, event := range published {
		w.server.publishConversationEvent(event)
	}
	if allAppended && len(emissions) > 0 {
		w.saveCursor(ocID, wcID, next)
	} else if !allAppended {
		// Keep the native cursor behind any dropped projection so the next
		// reconciliation retries the event instead of making an intact native
		// message permanently invisible to Web Console.
		log.Printf("opencode-watcher: cursor not advanced for %s because a message projection failed", ocID)
	}
}

type openCodeContextUsage struct {
	CreditProvider      string
	ReplyID, ReplyModel string
	StepPending         bool
	Output, Context     int64
	Tools               int
	Tokens              int64
	Model               string
	Found               bool
	ObservedAt          time.Time
}

func (w *OpenCodeWatcher) cacheContextUsage(nativeSessionID string, messages []opencode.MessageWithParts) {
	usage := openCodeContextUsage{}
	// Keep turn evidence separate from the last known context reading.
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Info.Role == "user" {
			break
		}
		// The status endpoint can become idle before the next transcript
		// refresh. A completed tool step is still an intermediate reply.
		if m.Info.Role == "assistant" && usage.ReplyID == "" && (m.Info.Time.Completed == 0 || m.Info.Finish == "tool-calls") {
			usage.StepPending = true
		}
		if m.Info.Role != "assistant" || m.Info.Time.Completed == 0 {
			continue
		}
		t := m.Info.Tokens
		usage.Output += t.Output + t.Reasoning
		if usage.ReplyID == "" {
			usage.ReplyID, usage.ReplyModel = m.Info.ID, m.Info.ModelID
			if !usage.StepPending {
				usage.CreditProvider = m.CreditProvider
			}
			usage.Context = t.Input + t.Cache.Read + t.Cache.Write
			if usage.Context > 0 {
				usage.Context += t.Output + t.Reasoning
			}
		}
		usage.Tools += m.SuccessfulTools
		for _, p := range m.Parts {
			if p.Type == "tool" && agenttranscript.OpenCodeToolSucceeded(p.Tool, p.State) {
				usage.Tools++
			}
		}
	}
	for i := len(messages) - 1; i >= 0; i-- {
		info, err := json.Marshal(messages[i].Info)
		if err != nil {
			continue
		}
		tokens, model, found := agenttranscript.OpenCodeUsage(info)
		if found {
			usage.Tokens, usage.Model, usage.Found = tokens, model, true
			break
		}
	}
	if usage.Found || usage.ReplyID != "" {
		usage.ObservedAt = time.Now()
	}
	w.mu.Lock()
	if w.contextUsage == nil {
		w.contextUsage = make(map[string]openCodeContextUsage)
	}
	old, seen := w.contextUsage[nativeSessionID]
	w.contextUsage[nativeSessionID] = usage
	pane := w.claimed[nativeSessionID]
	w.mu.Unlock()
	if w.server != nil && (usage.CreditProvider != "" || old.CreditProvider != "") {
		failure := ""
		if usage.CreditProvider != "" {
			failure = usage.ReplyID
		}
		w.server.sessionNotifier.creditTransition(pane, failure, seen)
	}
}

func (w *OpenCodeWatcher) ContextUsage(nativeSessionID string) (openCodeContextUsage, bool) {
	if w == nil {
		return openCodeContextUsage{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	usage, ok := w.contextUsage[nativeSessionID]
	if !ok || time.Since(usage.ObservedAt) > 2*opencodeReconcileInterval {
		return openCodeContextUsage{}, false
	}
	return usage, true
}

func (w *OpenCodeWatcher) nativeClient() opencode.Client {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.client
}

// ownsNativeSession reports whether this capture loop has attributed the
// native session. It lets a multi-version supervisor route control calls to
// the server that actually holds the session.
func (w *OpenCodeWatcher) ownsNativeSession(nativeSessionID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, ok := w.claimed[nativeSessionID]
	return ok
}

func (w *OpenCodeWatcher) ownsWebSession(webSessionID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, id := range w.claimed {
		if id == webSessionID {
			return true
		}
	}
	return false
}

// reconcileNativeSession is the postcondition handoff used by native control:
// only a verified owner result may trigger projection reconciliation.
func (w *OpenCodeWatcher) reconcileNativeSession(ctx context.Context, nativeSessionID, webSessionID string) {
	client := w.nativeClient()
	if client == nil || strings.TrimSpace(nativeSessionID) == "" || strings.TrimSpace(webSessionID) == "" {
		return
	}
	w.reconcileSession(ctx, client, nativeSessionID, webSessionID)
}

func (w *OpenCodeWatcher) loadCursor(ocID, wcID string) opencode.Cursor {
	if w.checkpoints == nil {
		return opencode.Cursor{}
	}
	cp, ok, err := w.checkpoints.Get(context.Background(), opencodeSource, ocID)
	if err != nil || !ok || cp.SessionID != wcID || cp.Cursor == "" {
		return opencode.Cursor{}
	}
	var cur opencode.Cursor
	if err := json.Unmarshal([]byte(cp.Cursor), &cur); err != nil {
		return opencode.Cursor{}
	}
	return cur
}

func (w *OpenCodeWatcher) saveCursor(ocID, wcID string, cur opencode.Cursor) {
	if w.checkpoints == nil {
		return
	}
	data, err := json.Marshal(cur)
	if err != nil {
		return
	}
	if err := w.checkpoints.Save(context.Background(), AgentTranscriptCheckpoint{
		Source:    opencodeSource,
		SourceKey: ocID,
		SessionID: wcID,
		Cursor:    string(data),
		UpdatedAt: time.Now().UTC(),
	}); err != nil {
		log.Printf("opencode-watcher: save cursor for %s: %v", ocID, err)
	}
}

var (
	opencodeListeningRE = regexp.MustCompile(`listening on (http://\S+)`)
	opencodePasswordRE  = regexp.MustCompile(`server password (\S+)`)
	openCodeRelease     = regexp.MustCompile(`(?i)(?:^|\s)v?([0-9]+\.[0-9]+(?:\.[0-9]+)?)\b`)
)

// spawnOpenCodeServe starts a loopback-only `opencode serve` and returns its
// base URL plus a stop func. Binds 127.0.0.1 with an OS-chosen port; never
// exposed beyond loopback. Returns an error for the supervisor to retry when the
// binary is absent or never prints a listening URL.
func spawnOpenCodeServe(ctx context.Context) (opencode.Server, func(), error) {
	path, err := capabilityprobe.ManagedLookPath("opencode")
	if err != nil {
		return opencode.Server{}, nil, err
	}
	return spawnOpenCodeServeForPath(ctx, path, 0)
}

// spawnOpenCodeServeForPath starts the capture server for one concrete
// OpenCode binary. A host can have both a V1 and a V2 managed copy; each
// captures only the sessions its own database/API exposes.
func spawnOpenCodeServeForPath(ctx context.Context, path string, expectedMajor int) (opencode.Server, func(), error) {
	parent := capabilityprobe.ManagedEnviron()
	launchContext, err := cliutil.ResolveLaunchContext(cliutil.LaunchContextRequest{
		WorkingDir:  config.ResolveWorkingDir(),
		Environment: parent,
	})
	if err != nil {
		return opencode.Server{}, nil, fmt.Errorf("resolve opencode context: %w", err)
	}
	env := cliutil.PrepareLaunchEnvironment(parent, launchContext)
	return startOpenCodeCapture(ctx, path, launchContext.WorkingDir, env, expectedMajor)
}

func startOpenCodeCapture(ctx context.Context, path, dir string, env []string, expectedMajor int) (opencode.Server, func(), error) {
	version, err := probeOpenCodeVersion(ctx, path, dir, env)
	if err != nil {
		return opencode.Server{}, nil, err
	}
	major := providerMajor(version)
	if expectedMajor != 0 && major != expectedMajor {
		return opencode.Server{}, nil, fmt.Errorf("expected OpenCode %d, found %d", expectedMajor, major)
	}
	if ctx.Err() != nil {
		return opencode.Server{}, nil, ctx.Err()
	}
	cmd := openCodeCaptureServerCommand(path, dir, env)
	pr, pw, err := os.Pipe()
	if err != nil {
		return opencode.Server{}, nil, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return opencode.Server{}, nil, err
	}
	pw.Close() // parent keeps only the read end

	urlCh := make(chan string, 1)
	passwordCh := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			line := scanner.Text()
			if m := opencodeListeningRE.FindStringSubmatch(line); m != nil {
				select {
				case urlCh <- m[1]:
				default:
				}
			}
			if m := opencodePasswordRE.FindStringSubmatch(line); m != nil {
				select {
				case passwordCh <- m[1]:
				default:
				}
			}
		}
		// Drain the rest so the child never blocks on a full pipe.
		_, _ = io.Copy(io.Discard, pr)
	}()

	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop := sync.OnceFunc(func() {
		_ = cmd.Process.Kill()
		<-done
		_ = pr.Close()
	})

	var url string
	select {
	case <-ctx.Done():
		stop()
		return opencode.Server{}, nil, ctx.Err()
	case <-done:
		stop()
		return opencode.Server{}, nil, errors.New("opencode serve exited during startup")
	case url = <-urlCh:
	case <-time.After(15 * time.Second):
		stop()
		return opencode.Server{}, nil, errOpenCodeServeTimeout
	}
	server := opencode.Server{URL: url, Major: major, Done: done}
	if major >= 2 {
		select {
		case <-ctx.Done():
			stop()
			return opencode.Server{}, nil, ctx.Err()
		case <-done:
			stop()
			return opencode.Server{}, nil, errors.New("opencode serve exited during startup")
		case server.Password = <-passwordCh:
		case <-time.After(2 * time.Second):
			stop()
			return opencode.Server{}, nil, fmt.Errorf("opencode v%d did not report its server password", major)
		}
	}
	return server, stop, nil
}

// This server only observes native history and answers control requests. It
// does not edit a project or run prompts, so repository filesystem watching is
// unnecessary. Scope the supported flag to this child; interactive OpenCode
// panes retain their own launch environment and file-watching behavior.
func openCodeCaptureServerCommand(path, workingDir string, environment []string) *exec.Cmd {
	cmd := exec.Command(path, "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir = workingDir
	cmd.Env = append(append([]string(nil), environment...), "OPENCODE_EXPERIMENTAL_DISABLE_FILEWATCHER=true")
	return cmd
}

// Use the same bounded probe for desktop launch, discovery and capture.
// A failed probe is not evidence that the binary speaks the v1 API.
func probeOpenCodeVersion(parent context.Context, path, dir string, env []string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.WaitDelay = time.Second
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	match := openCodeRelease.FindSubmatch(out)
	if err != nil || match == nil || providerMajor(string(match[1])) == 0 {
		return "", errors.New("could not determine the installed OpenCode version")
	}
	return string(match[1]), nil
}
