package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"web-console/backends/codex"
	"web-console/internal/sessionstore"
)

// App-server Codex owns its thread through RPC. Rollouts are evidence only
// for persistent terminals with a confirmed root and session binding.
func terminalGoalSession(meta sessionstore.Metadata) compactSession {
	cs := compactSession{ID: meta.ID, Harness: string(meta.AgentType)}
	if meta.LaunchMode == sessionstore.LaunchModeCodexAppServer || meta.AgentSessionID == "" {
		return compactSession{}
	}
	switch meta.AgentType {
	case sessionstore.AgentCodex:
		home := codex.SessionHomePath(resolveSessionStateRoot(), meta.ID)
		if root, path := resolveCodexRollout(home, meta.AgentSessionID, meta.LastRolloutPath); root == meta.AgentSessionID && ownedCodexRollout(filepath.Join(home, "sessions"), path) {
			cs.Transcript = path
		}
	case sessionstore.AgentClaude:
		home, err := os.UserHomeDir()
		if err == nil {
			cs.Transcript = claudeTranscriptPath(home, meta.CWD, meta.AgentSessionID)
		}
	default:
		return compactSession{}
	}
	if desc, err := sessionstore.ParseLaunchDescriptor(meta.LaunchDescriptorJSON); err == nil {
		cs.Model = desc.Model
		cs.CompactionPointTokens = int64(desc.ContextLimitTokens)
	}
	return cs
}

func (m *compactionManager) terminalUsage(o *goalObservation, cs compactSession) {
	if cs.Transcript == "" {
		return
	}
	o.Terminal = cs
	if !o.Idle {
		return
	}
	reading, err := m.readTranscriptContext(cs)
	if err != nil {
		return
	}
	if reading.GoalActive {
		o.Managed = false
		o.Reason = skipGoal
		return
	}
	if !reading.Found || o.OutputSequence == 0 {
		return
	}
	o.ContextTokens, o.Model, o.ContextLimit = reading.Tokens, reading.Model, cs.CompactionPointTokens
	if o.Model == "" {
		o.Model = cs.Model
	}
	if reading.Window > 0 && (o.ContextLimit == 0 || reading.Window < o.ContextLimit) {
		o.ContextLimit = reading.Window
	}
}

func (o goalObservation) decisionHarness() string {
	if o.Terminal.Harness == "claude" {
		return "claude-code"
	}
	return o.Terminal.Harness
}

// The offset and preceding bytes bind a receipt to the same transcript
// across worker restarts. A truncated or replaced file cannot confirm it.
func terminalCompactionCursor(path string, offset int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if offset < 0 {
		offset = st.Size()
	}
	if offset <= 0 || offset > st.Size() {
		return "", errors.New("transcript changed")
	}
	b := make([]byte, min(offset, 4096))
	if _, err := f.ReadAt(b, offset-int64(len(b))); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%x", offset, sha256.Sum256(append([]byte(path+"\x00"), b...))), nil
}

var errGoalQuiet = errors.New("waiting for a quiet composer")

func (m *compactionManager) terminalGoalCompaction(o goalObservation, request string, submit func() error) (string, error) {
	cs := o.Terminal
	if cs.Transcript == "" || o.NativeOwner != "" || o.NativeStatus == "running" {
		return "failed", errors.New("terminal unavailable or built-in goal active")
	}
	if request != "" {
		raw, _, _ := strings.Cut(request, ":")
		offset, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || offset <= 0 {
			return "failed", nil
		}
		cursor, err := terminalCompactionCursor(cs.Transcript, offset)
		if err != nil || cursor != request {
			return "failed", nil
		}
		reading, err := m.readTranscriptContext(cs)
		if err != nil || reading.GoalActive {
			return "failed", nil
		}
		if !compactionRecorded(cs.Transcript, offset, cs.Harness) {
			return "running", nil
		}
		return "completed", nil
	}
	if !o.Idle || o.ContextTokens <= 0 {
		return "", errors.New("missing settled usage")
	}
	if _, pinned := m.PinnedStance(cs.ID); pinned {
		return "", errors.New("pinned manual stance pending")
	}
	cursor, err := terminalCompactionCursor(cs.Transcript, -1)
	if err != nil {
		return "", err
	}
	reading := m.inspect(cs)
	if reason := compactSkipReason(reading, false); reason != "" {
		if reason == skipRecent {
			return "", errGoalQuiet
		}
		return "", errors.New(reason)
	}
	// Managed eligibility uses the configured model percentage; skipSmall
	// only applies to manual compaction. All other safeguards still apply.
	if reading.tokens != o.ContextTokens {
		return "", errors.New("context changed before compaction")
	}
	if err := submit(); err != nil {
		return "", err
	}
	return cursor, nil
}

// Serialize the manual, bulk and armed paths with the goal worker. Its
// durable state keeps the reservation between sweeps and across restarts.
func (c *conversationGoals) reserveManualCompact(ctx context.Context, id string) (func(), string) {
	done := make(chan struct{})
	if _, busy := c.locks.LoadOrStore(id, done); busy {
		return nil, skipInProgress
	}
	release := func() { c.locks.Delete(id); close(done) }
	r, err := c.load(ctx, id)
	if err != nil || r.Intent != "" || r.active() && (r.Goal.Status == "running" || r.Compaction != nil) {
		release()
		return nil, skipGoal
	}
	return release, ""
}

func pendingSummaryTimeout(p *pendingGoalCompaction) time.Duration {
	if p.Terminal {
		return compactVerifyTimeout
	}
	return 2 * time.Minute
}

// Claude projects the command and summary as native rows in the same
// conversation. Neither is a new reply to the managed follow-up.
func terminalCompactionRow(e ConversationEvent) bool {
	switch e.Label {
	case "compaction_summary":
		return e.Kind == "context"
	case "slash_command":
		return e.Kind == "notice" && e.AuthorName == "/compact"
	case "command_output":
		return e.Kind == "notice" && strings.HasPrefix(e.Text, "<local-command-stdout>Compacted")
	}
	return false
}
