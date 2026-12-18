package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"web-console/backends/codex"
	"web-console/internal/sessionstore"
	"web-console/internal/tailer"
)

const (
	claudeTailerSource       = "claude_tailer"
	claudeTailerPollInterval = 2 * time.Second
	codexTailerSource        = "codex_tailer"
	codexVoiceHandoffSource  = "codex_voice_handoff"
	codexPollInterval        = 2 * time.Second
	codexTailInterval        = 500 * time.Millisecond
	codexStaleTimeout        = time.Hour
	grokPollInterval         = 2 * time.Second
	grokTailInterval         = 500 * time.Millisecond
	grokStaleTimeout         = time.Hour
	grokSource               = "grok_tailer"
)

// The three public adapter types remain as narrow compatibility seams for
// server wiring and package-local fixtures. Polling, file reads, decoding,
// checkpointing, and shutdown are owned by internal/tailer.Engine.
type ClaudeTailer struct {
	server      *Server
	checkpoints AgentTranscriptCheckpointStore
	engine      *tailer.Engine
	identity    *claudeIdentityResolver
	threads     *transcriptThreads
	mu          sync.Mutex
	// undiscovered records the live Claude sessions whose transcript discovery
	// skipped on the most recent pass. Discovery used to drop these with a bare
	// continue, which is why an unreadable session and an empty one looked
	// identical from the outside. Keeping the set lets health surfaces report
	// how many sessions are not being captured without re-deriving it.
	undiscovered map[string]bool
}

type CodexTailer struct {
	server      *Server
	checkpoints AgentTranscriptCheckpointStore
	engine      *tailer.Engine
	threads     *transcriptThreads
	mu          sync.Mutex
	watchers    map[string]string
}

type GrokTailer struct {
	server      *Server
	checkpoints AgentTranscriptCheckpointStore
	engine      *tailer.Engine
	mu          sync.Mutex
	watchers    map[string]string
}

func NewClaudeTailer(server *Server) *ClaudeTailer {
	ct := &ClaudeTailer{server: server, undiscovered: make(map[string]bool), threads: &transcriptThreads{}}
	if server != nil {
		ct.checkpoints = server.agentCheckpointStore
		if server.sessionStore != nil {
			ct.identity = newClaudeIdentityResolver(server.sessionStore)
		}
	}
	ct.engine = newClaudeTranscriptEngine(ct)
	return ct
}

// resolveIdentities gives unidentified Claude panes a chance to be bound to a
// transcript before discovery filters them out.
func (ct *ClaudeTailer) resolveIdentities(ctx context.Context) {
	if ct == nil || ct.identity == nil {
		return
	}
	ct.identity.Resolve(ctx)
}

// noteUndiscovered marks a live Claude session as not currently captured.
func (ct *ClaudeTailer) noteUndiscovered(sessionID string) {
	if ct == nil {
		return
	}
	ct.mu.Lock()
	defer ct.mu.Unlock()
	if ct.undiscovered == nil {
		ct.undiscovered = make(map[string]bool)
	}
	ct.undiscovered[sessionID] = true
}

// noteDiscovered clears a session that is being captured again.
func (ct *ClaudeTailer) noteDiscovered(sessionID string) {
	if ct == nil {
		return
	}
	ct.mu.Lock()
	defer ct.mu.Unlock()
	delete(ct.undiscovered, sessionID)
}

// UndiscoveredSessions returns the live Claude sessions whose transcripts the
// last discovery pass could not locate.
func (ct *ClaudeTailer) UndiscoveredSessions() []string {
	if ct == nil {
		return nil
	}
	ct.mu.Lock()
	defer ct.mu.Unlock()
	ids := make([]string, 0, len(ct.undiscovered))
	for id := range ct.undiscovered {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func NewCodexTailer(server *Server) *CodexTailer {
	ct := &CodexTailer{server: server, watchers: make(map[string]string), threads: &transcriptThreads{}}
	if server != nil {
		ct.checkpoints = server.agentCheckpointStore
	}
	ct.engine = newCodexTranscriptEngine(ct, codexStaleTimeout)
	return ct
}

func NewGrokTailer(server *Server) *GrokTailer {
	gt := &GrokTailer{server: server, watchers: make(map[string]string)}
	if server != nil {
		gt.checkpoints = server.agentCheckpointStore
	}
	gt.engine = newGrokTranscriptEngine(gt)
	return gt
}

func (ct *ClaudeTailer) Start() { ct.engine.Start() }
func (ct *CodexTailer) Start()  { ct.engine.Start() }
func (gt *GrokTailer) Start()   { gt.engine.Start() }

func (ct *ClaudeTailer) Stop() { ct.engine.Stop() }
func (ct *CodexTailer) Stop()  { ct.engine.Stop() }
func (gt *GrokTailer) Stop()   { gt.engine.Stop() }

// These scan methods are retained for package-local tests that need one
// deterministic discovery pass without waiting for the engine ticker.
func (ct *ClaudeTailer) scan() { ct.engine.Scan(context.Background()) }

func (ct *CodexTailer) scanForNewFiles() {
	if ct.engine == nil {
		return
	}
	refs, _ := (codexTranscriptSource{tailer: ct}).DiscoverFiles(context.Background())
	ct.mu.Lock()
	for _, ref := range refs {
		ct.watchers[ref.Path] = ref.SessionID
	}
	ct.mu.Unlock()
	ct.engine.Scan(context.Background())
}

func (gt *GrokTailer) scanForNewFiles() { gt.engine.Scan(context.Background()) }

func (ct *CodexTailer) captureAgentInfo(path, sessionID string) {
	if ct.server == nil || ct.server.sessionStore == nil {
		return
	}
	root, ok := codex.ReadRolloutRoot(path)
	if !ok {
		return
	}
	// The session's agent identity is the root thread of its conversation:
	// the thread `codex resume` reopens and the one a goal is set on. A
	// sub-agent's rollout names that root but is never the session's own
	// transcript, so it updates neither the identity nor the rollout path.
	info := sessionstore.AgentInfo{
		AgentType:      sessionstore.AgentCodex,
		AgentSessionID: root.RootID,
		CWD:            root.CWD,
		LastActivityAt: time.Now(),
	}
	if !root.SubAgent {
		info.LastRolloutPath = path
	}
	if err := ct.server.sessionStore.UpdateAgentInfo(context.Background(), sessionID, info); err != nil {
		log.Printf("codex-tailer: UpdateAgentInfo for %s: %v", sessionID, err)
	}
}

func (gt *GrokTailer) captureAgentInfo(updatesPath, sessionID string) {
	if gt.server == nil || gt.server.sessionStore == nil {
		return
	}
	id, cwd := grokSummary(updatesPath)
	if id == "" || id != filepath.Base(filepath.Dir(updatesPath)) {
		return
	}
	info := sessionstore.AgentInfo{
		AgentType:       sessionstore.AgentGrok,
		AgentSessionID:  id,
		CWD:             cwd,
		LastRolloutPath: updatesPath,
		LastActivityAt:  time.Now(),
	}
	if err := gt.server.sessionStore.UpdateAgentInfo(context.Background(), sessionID, info); err != nil {
		log.Printf("grok-tailer: UpdateAgentInfo for %s: %v", sessionID, err)
	}
}

func logGrokAppend(role, sessionID string, result ConversationAppendResult) {
	if result.Appended {
		log.Printf("grok-tailer: appended %s message for session %s (seq=%d)", role, sessionID, result.Sequence)
		return
	}
	log.Printf("grok-tailer: DROPPED %s message for session %s: code=%s reason=%q", role, sessionID, result.Code, result.Reason)
}

func (s *Server) releaseTranscriptReaders(id string) {
	if s.codexTailer != nil {
		s.codexTailer.engine.ReleaseSession(id)
	}
	if s.claudeTailer != nil {
		s.claudeTailer.engine.ReleaseSession(id)
	}
}

func grokSummary(updatesPath string) (string, string) {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(updatesPath), "summary.json"))
	if err != nil {
		return "", ""
	}
	var summary struct {
		Info struct {
			ID  string `json:"id"`
			CWD string `json:"cwd"`
		} `json:"info"`
	}
	if err := json.Unmarshal(data, &summary); err != nil || summary.Info.ID == "" {
		return "", ""
	}
	return summary.Info.ID, summary.Info.CWD
}
