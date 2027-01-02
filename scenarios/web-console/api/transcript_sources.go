package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cli-core/agenttranscript"
	"web-console/backends/codex"
	"web-console/backends/grok"
	"web-console/internal/sessionstore"
	"web-console/internal/tailer"
)

type claudeTranscriptSource struct {
	tailer  *ClaudeTailer
	homeDir func() (string, error)
}

func (s claudeTranscriptSource) DiscoverFiles(ctx context.Context) ([]tailer.FileRef, error) {
	if s.tailer == nil || s.tailer.server == nil || s.tailer.server.sessionStore == nil {
		return nil, nil
	}
	homeDir := s.homeDir
	if homeDir == nil {
		homeDir = os.UserHomeDir
	}
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	// Identify before discovering. Claude cannot name its own transcript, so a
	// pane whose Stop hook has not fired carries no session id and would be
	// skipped below forever. The resolver adopts what it can prove and leaves
	// anything ambiguous alone; it is cheap when there is nothing to do.
	s.tailer.resolveIdentities(ctx)

	rows, err := s.tailer.server.sessionStore.List(ctx)
	if err != nil {
		return nil, err
	}
	files := make([]tailer.FileRef, 0, len(rows))
	for _, row := range rows {
		if row.Status != sessionstore.StatusLive || row.AgentType != sessionstore.AgentClaude || !row.ArchivedAt.IsZero() {
			continue
		}
		if row.AgentSessionID == "" || row.CWD == "" {
			// Not yet identified. This is a reportable state rather than a
			// silent skip — see conversationAdapter.CaptureStatus, which turns
			// it into an explanation the Messages view can render.
			s.tailer.noteUndiscovered(row.ID)
			continue
		}
		path := claudeTranscriptPath(home, row.CWD, row.AgentSessionID)
		if _, statErr := os.Stat(path); statErr != nil {
			s.tailer.noteUndiscovered(row.ID)
			continue
		}
		s.tailer.noteDiscovered(row.ID)
		files = append(files, tailer.FileRef{Path: path, SessionID: row.ID})
		// Subagents and in-process teammates write their own transcripts
		// beside the session's; their rows land in the session under their
		// own thread so the Messages view can group them.
		for _, subagent := range agenttranscript.ClaudeSubagentFiles(path) {
			files = append(files, tailer.FileRef{Path: subagent, SessionID: row.ID})
		}
	}
	return files, nil
}

func (s claudeTranscriptSource) DecodeLine(path string, line []byte) ([]tailer.Event, error) {
	var thread agenttranscript.ThreadRef
	if s.tailer != nil {
		thread = s.tailer.threads.lookup(path, agenttranscript.ClaudeSubagentThread)
	}
	messages := agenttranscript.ParseMessages(agenttranscript.HarnessClaude, line)
	events := make([]tailer.Event, 0, len(messages))
	for _, message := range messages {
		message.InThread(thread)
		events = append(events, tailer.Event{Role: message.Role, Text: message.Text, OccurredAt: message.OccurredAt, Class: messageClassification(message), Commit: true})
	}
	return events, nil
}

// Claude records can contain multiple blocks. Prefer the native UUID so
// copied or compacted logs retain the same identity. Older logs have offsets.
func (s claudeTranscriptSource) DecodeLineAt(path string, line []byte, offset int64) ([]tailer.Event, error) {
	rows, err := s.DecodeLine(path, line)
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	var record struct {
		UUID string `json:"uuid"`
	}
	if err := json.Unmarshal(line, &record); err != nil {
		return nil, err
	}
	key := record.UUID
	if key == "" {
		key = "offset:" + strconv.FormatInt(offset, 10)
	}
	for i := range rows {
		rows[i].Record = &tailer.RecordIdentity{SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), TurnID: key, MessageID: "block:" + strconv.Itoa(i)}
	}
	return rows, nil
}

// messageClassification carries a parsed message's native classification to
// the store.
func messageClassification(message agenttranscript.Message) *agenttranscript.Classification {
	return &agenttranscript.Classification{
		Kind: message.Kind, Author: message.Author, AuthorName: message.AuthorName, Label: message.Label, Thread: message.Thread,
	}
}

// transcriptThreads caches the agent thread each transcript file records (read
// once from the file's own metadata), so decoding a line never re-reads it.
type transcriptThreads struct {
	mu    sync.Mutex
	paths map[string]agenttranscript.ThreadRef
}

func (t *transcriptThreads) lookup(path string, read func(string) (agenttranscript.ThreadRef, bool)) agenttranscript.ThreadRef {
	if t == nil {
		return agenttranscript.ThreadRef{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if thread, ok := t.paths[path]; ok {
		return thread
	}
	thread, ok := read(path)
	if !ok {
		return agenttranscript.ThreadRef{}
	}
	if t.paths == nil {
		t.paths = make(map[string]agenttranscript.ThreadRef)
	}
	t.paths[path] = thread
	return thread
}

func (claudeTranscriptSource) CaptureAgentInfo(string, string) {}

type codexTranscriptSource struct{ tailer *CodexTailer }

func isCodexRollout(name string) bool {
	return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
}

// A resumed thread keeps its original date directory. Only admit a stored
// pointer inside this pane's own rollout tree, including after symlink resolution.
func ownedCodexRollout(base, path string) bool {
	if !isCodexRollout(filepath.Base(path)) {
		return false
	}
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return false
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realBase, realPath)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	stat, err := os.Stat(realPath)
	return err == nil && stat.Mode().IsRegular()
}

func (s codexTranscriptSource) DiscoverFiles(ctx context.Context) ([]tailer.FileRef, error) {
	if s.tailer == nil || s.tailer.server == nil || s.tailer.server.sessions == nil {
		return nil, nil
	}
	var pinned map[string]string
	if store := s.tailer.server.sessionStore; store != nil {
		var err error
		pinned, err = store.LiveCodexRollouts(ctx)
		if err != nil {
			return nil, err
		}
	}
	now := time.Now()
	files := make([]tailer.FileRef, 0)
	for _, sess := range s.tailer.server.sessions.List() {
		baseDir := sessionCodexSessionsDir(sess.ID)
		path := pinned[sess.ID]
		if path != "" && (ownedCodexRollout(baseDir, path) || sharedCodexBinding(sess.ID, path)) {
			files = append(files, tailer.FileRef{Path: path, SessionID: sess.ID})
		}
		for day := 0; day >= -1; day-- {
			date := now.AddDate(0, 0, day)
			dir := filepath.Join(baseDir, date.Format("2006"), date.Format("01"), date.Format("02"))
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if !entry.Type().IsRegular() || !isCodexRollout(entry.Name()) || filepath.Join(dir, entry.Name()) == path {
					continue
				}
				files = append(files, tailer.FileRef{Path: filepath.Join(dir, entry.Name()), SessionID: sess.ID})
			}
		}
	}
	return files, nil
}

func (s codexTranscriptSource) DecodeLine(path string, line []byte) ([]tailer.Event, error) {
	return s.messageEvents(path, agenttranscript.ParseCodexRecord(line).Messages), nil
}

func (s codexTranscriptSource) messageEvents(path string, messages []agenttranscript.Message) []tailer.Event {
	if len(messages) == 0 {
		return nil
	}
	// Every rollout in a session's Codex home is tailed into the session;
	// subagent and approval-review rollouts are filed under their thread.
	var thread agenttranscript.ThreadRef
	if s.tailer != nil {
		thread = s.tailer.threads.lookup(path, agenttranscript.CodexRolloutThread)
	}
	events := make([]tailer.Event, 0, len(messages))
	for _, message := range messages {
		message.InThread(thread)
		if message.Role == "user" {
			input := codex.ParseUserInput(message.Text)
			if input.Text == "" {
				continue
			}
			source := codexTailerSource
			if input.VoiceHandoff {
				source = codexVoiceHandoffSource
			}
			events = append(events, tailer.Event{Role: message.Role, Text: input.Text, Source: source, OccurredAt: message.OccurredAt, Class: messageClassification(message), Commit: true})
		} else {
			events = append(events, tailer.Event{Role: message.Role, Text: message.Text, OccurredAt: message.OccurredAt, Class: messageClassification(message), Commit: true})
		}
	}
	return events
}

func (s codexTranscriptSource) CaptureAgentInfo(path, sessionID string) {
	if s.tailer != nil {
		s.tailer.captureAgentInfo(path, sessionID)
	}
}

type grokTranscriptSource struct {
	tailer *GrokTailer
	mu     sync.Mutex
	turns  map[string]*grok.TurnAccumulator
}

func (s *grokTranscriptSource) DiscoverFiles(context.Context) ([]tailer.FileRef, error) {
	if s == nil || s.tailer == nil || s.tailer.server == nil || s.tailer.server.sessions == nil {
		return nil, nil
	}
	files := make([]tailer.FileRef, 0)
	for _, sess := range s.tailer.server.sessions.List() {
		matches, err := filepath.Glob(filepath.Join(sessionGrokSessionsDir(sess.ID), "*", "*", "updates.jsonl"))
		if err != nil {
			continue
		}
		for _, path := range matches {
			files = append(files, tailer.FileRef{Path: path, SessionID: sess.ID})
		}
	}
	return files, nil
}

// A watcher may stop mid-turn. Its successor replays from the last
// committed boundary and must not inherit the abandoned partial text.
func (s *grokTranscriptSource) ReleaseLineState(path string) {
	s.mu.Lock()
	delete(s.turns, path)
	s.mu.Unlock()
}

// A turn may contain identical tool results, or even repeat the preceding
// question and answer. Use the completion record offset and row ordinal,
// which are stable across replay and private-home recovery.
func (s *grokTranscriptSource) DecodeLineAt(path string, line []byte, offset int64) ([]tailer.Event, error) {
	events, err := s.DecodeLine(path, line)
	if err != nil {
		return nil, err
	}
	for i := range events {
		if events[i].Text == "" {
			continue
		}
		events[i].Record = &tailer.RecordIdentity{
			SessionID: filepath.Base(filepath.Dir(path)),
			TurnID:    "updates:" + strconv.FormatInt(offset, 10),
			MessageID: events[i].Role + ":" + strconv.Itoa(i),
		}
	}
	return events, nil
}

func (s *grokTranscriptSource) DecodeLine(path string, line []byte) ([]tailer.Event, error) {
	record, ok := grok.ParseUpdateLine(line)
	// An empty slice tells the engine to checkpoint a skipped line. Even an
	// unrecognized record between chunks must leave the cursor at the boundary.
	if !ok || record.SessionID != filepath.Base(filepath.Dir(path)) {
		return []tailer.Event{{Ignored: true}}, nil
	}
	s.mu.Lock()
	if s.turns == nil {
		s.turns = make(map[string]*grok.TurnAccumulator)
	}
	// TurnAccumulator contains strings.Builder values and must never be copied.
	acc := s.turns[path]
	if acc == nil {
		acc = &grok.TurnAccumulator{}
		s.turns[path] = acc
	}
	turn, done := acc.Add(record)
	if done {
		delete(s.turns, path)
	}
	s.mu.Unlock()
	if !done {
		return []tailer.Event{{Ignored: true}}, nil
	}
	events := make([]tailer.Event, 0, 2+len(turn.ToolCalls))
	if turn.User != "" {
		events = append(events, tailer.Event{Role: "user", Text: turn.User, Commit: true})
	}
	for _, toolCall := range turn.ToolCalls {
		events = append(events, tailer.Event{Role: "assistant", Text: toolCall, Commit: true})
	}
	if turn.Assistant != "" {
		events = append(events, tailer.Event{Role: "assistant", Text: turn.Assistant, Commit: true})
	}
	if len(events) == 0 {
		return []tailer.Event{{Commit: true}}, nil
	}
	return events, nil
}

func (s *grokTranscriptSource) CaptureAgentInfo(path, sessionID string) {
	if s != nil && s.tailer != nil {
		s.tailer.captureAgentInfo(path, sessionID)
	}
}

func newClaudeTranscriptEngine(ct *ClaudeTailer) *tailer.Engine {
	return tailer.New(tailer.Config{
		Name:             claudeTailerSource,
		Source:           claudeTranscriptSource{tailer: ct},
		StopUndiscovered: true,
		Checkpoints:      ct.checkpoints,
		PollInterval:     claudeTailerPollInterval,
		TailInterval:     500 * time.Millisecond,
		Dispatch: func(event tailer.Event, sessionID string) bool {
			return ct.server.appendTranscript(context.Background(), transcriptRole(event.Role), event.Text, sessionID, claudeTailerSource, event.OccurredAt, event.Class, transcriptProvenance("claude", event.Record)).Appended
		},
	})
}

func newCodexTranscriptEngine(ct *CodexTailer, staleTimeout time.Duration) *tailer.Engine {
	return tailer.New(tailer.Config{
		Name:         codexTailerSource,
		Source:       codexTranscriptSource{tailer: ct},
		Checkpoints:  ct.checkpoints,
		PollInterval: codexPollInterval,
		TailInterval: codexTailInterval,
		StaleTimeout: staleTimeout,
		Dispatch: func(event tailer.Event, sessionID string) bool {
			source := codexTailerSource
			if event.Role == "user" && event.Source == codexVoiceHandoffSource {
				source = codexVoiceHandoffSource
			}
			return ct.server.appendTranscript(context.Background(), transcriptRole(event.Role), event.Text, sessionID, source, event.OccurredAt, event.Class, transcriptProvenance("codex", event.Record)).Appended
		},
	})
}

func transcriptProvenance(provider string, record *tailer.RecordIdentity) *NativeProvenance {
	if record == nil {
		return nil
	}
	return &NativeProvenance{Provider: provider, SessionID: record.SessionID, TurnID: record.TurnID, MessageID: record.MessageID}
}

func transcriptRole(role string) ConversationRole {
	if role == "user" {
		return ConversationRoleUser
	}
	return ConversationRoleAssistant
}

func newGrokTranscriptEngine(gt *GrokTailer) *tailer.Engine {
	source := &grokTranscriptSource{tailer: gt}
	return tailer.New(tailer.Config{
		Name:             grokSource,
		StopUndiscovered: true,
		Source:           source,
		Checkpoints:      gt.checkpoints,
		PollInterval:     grokPollInterval,
		TailInterval:     grokTailInterval,
		StaleTimeout:     grokStaleTimeout,
		Dispatch: func(event tailer.Event, sessionID string) bool {
			record := event.Record
			if record == nil {
				return false
			}
			provenance := transcriptProvenance("grok", record)
			result := gt.server.appendTranscript(context.Background(), transcriptRole(event.Role), event.Text, sessionID, grokSource, event.OccurredAt, nil, provenance)
			if !result.Duplicate {
				logGrokAppend(event.Role, sessionID, result)
			}
			return result.Appended
		},
	})
}
