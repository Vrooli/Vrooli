package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"web-console/internal/sessionstore"

	conversationH "web-console/handlers/conversation"
)

// The behavior under test is the distinction that did not exist before: an
// empty conversation must be able to say whether it is empty because nothing
// has been said, or because nothing can be read.

func TestDiagnoseNoAgentIsNotAFault(t *testing.T) {
	a := &conversationAdapter{}
	got := a.diagnose(sessionstore.Metadata{ID: "s1", AgentType: sessionstore.AgentNone})
	if got.State != conversationH.CaptureNotApplicable {
		t.Fatalf("state = %q, want %q", got.State, conversationH.CaptureNotApplicable)
	}
	if got.Remediation != "" {
		t.Errorf("a plain terminal must not ask the operator to fix anything, got %q", got.Remediation)
	}
}

func TestDiagnoseSelfIdentifyingAgentAwaitsFirstTurn(t *testing.T) {
	for _, agent := range []sessionstore.Agent{sessionstore.AgentCodex, sessionstore.AgentGrok, sessionstore.AgentOpenCode} {
		got := diagnoseSelfIdentifyingAgent(sessionstore.Metadata{ID: "s1", AgentType: agent})
		// These agents recover identity from their own transcripts, so a
		// missing id only ever means "nothing written yet".
		if got.State != conversationH.CapturePending {
			t.Errorf("%s: state = %q, want %q", agent, got.State, conversationH.CapturePending)
		}
		if got.ReasonCode != captureReasonAwaitingFirstTurn {
			t.Errorf("%s: reason = %q, want %q", agent, got.ReasonCode, captureReasonAwaitingFirstTurn)
		}
	}
}

func TestTranscriptFileStatusReportsMissingHistoryAsAFault(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone.jsonl")
	got := transcriptFileStatus(missing)
	if got.State != conversationH.CaptureUnavailable {
		t.Fatalf("state = %q, want %q", got.State, conversationH.CaptureUnavailable)
	}
	if got.ReasonCode != captureReasonTranscriptMissing {
		t.Errorf("reason = %q, want %q", got.ReasonCode, captureReasonTranscriptMissing)
	}
	if got.TranscriptPath != missing {
		t.Errorf("the path an operator needs must survive into the status, got %q", got.TranscriptPath)
	}
}

func TestTranscriptFileStatusReportsPresentTranscriptAsCapturing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "present.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	got := transcriptFileStatus(path)
	if got.State != conversationH.CaptureCapturing {
		t.Fatalf("state = %q, want %q", got.State, conversationH.CaptureCapturing)
	}
	if got.ReasonCode != "" {
		t.Errorf("a healthy status carries no cause, got %q", got.ReasonCode)
	}
}

func TestCaptureStatusPreservesCurrentFaultWithCopiedHistory(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	path := filepath.Join(t.TempDir(), "missing.jsonl")
	if err := srv.sessionStore.Save(ctx, sessionstore.Metadata{ID: "replacement", AgentType: sessionstore.AgentCodex, AgentSessionID: "root", LastRolloutPath: path}); err != nil {
		t.Fatal(err)
	}
	if _, result := srv.conversations.AppendAssistantEvent(ctx, "original", codexTailerSource, "saved reply"); !result.Appended {
		t.Fatal(result)
	}
	if err := srv.conversations.CopySession(ctx, "original", "replacement"); err != nil {
		t.Fatal(err)
	}
	status := (&conversationAdapter{srv: srv}).CaptureStatus(ctx, "replacement")
	if status.State != conversationH.CaptureUnavailable || status.ReasonCode != captureReasonTranscriptMissing || status.LastCapturedAt == "" || status.Remediation == "" {
		t.Fatalf("missing live capture diagnosis: %+v", status)
	}
}

func TestCodexResumeEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-test-root.jsonl")
	const event = `{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_id":"root"}}` + "\n"
	if err := os.WriteFile(path, []byte(event), 0600); err != nil {
		t.Fatal(err)
	}
	if err := markCopiedRollout(path, path); err != nil {
		t.Fatal(err)
	}
	meta := sessionstore.Metadata{AgentType: sessionstore.AgentCodex, AgentSessionID: "root", LastRolloutPath: path}
	if got := diagnoseSelfIdentifyingAgent(meta); got.ReasonCode != "codex_resume_pending" {
		t.Fatal(got)
	}
	then := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path+resumeOffsetSuffix, then, then); err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{"", strings.Replace(event, "root", "other", 1), `{"type":"response_item","payload":{"type":"thread_settings_applied","thread_id":"root"}}`} {
		if err := os.WriteFile(path, []byte(event+extra), 0600); err != nil {
			t.Fatal(err)
		}
		if got := diagnoseSelfIdentifyingAgent(meta); got.ReasonCode != "codex_resume_unconfirmed" {
			t.Fatal(got)
		}
	}
	if err := os.WriteFile(path, []byte(event+event), 0600); err != nil {
		t.Fatal(err)
	}
	if got := diagnoseSelfIdentifyingAgent(meta); got.State != conversationH.CaptureCapturing {
		t.Fatal(got)
	}
}

func TestGrokResumeEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	const event = `{"method":"session/update","params":{"sessionId":"original","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"hello"}}}}`
	if err := os.WriteFile(path, []byte(event+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := markCopiedRollout(path, path); err != nil {
		t.Fatal(err)
	}
	meta := sessionstore.Metadata{AgentType: sessionstore.AgentGrok, AgentSessionID: "original", LastRolloutPath: path}
	for _, tc := range []struct{ extra, reason string }{
		{"", "grok_resume_pending"},
		{event, "grok_resume_pending"},
		{strings.Replace(event, "original", "different", 1) + "\n" + event + "\n", "grok_resume_unconfirmed"},
		{strings.Replace(event, "hello", strings.Repeat("a", 300<<10), 1) + "\n", ""},
		{event + "\n", ""},
	} {
		if err := os.WriteFile(path, []byte(event+"\n"+tc.extra), 0600); err != nil {
			t.Fatal(err)
		}
		if got := diagnoseSelfIdentifyingAgent(meta); got.ReasonCode != tc.reason {
			t.Fatalf("want %q, got %+v", tc.reason, got)
		}
	}
}

func TestClaudeResumeEvidence(t *testing.T) {
	useIsolatedSessionState(t)
	const session = "replacement"
	const turn = `{"type":"user","sessionId":"original","message":{"role":"user","content":"hello"}}` + "\n"
	path := filepath.Join(t.TempDir(), "original.jsonl")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(turn)
	check := func(reason string) {
		t.Helper()
		got := claudeResumeStatus(session, path, "original", transcriptFileStatus(path))
		if got.ReasonCode != reason || (got.State == conversationH.CaptureCapturing) != (reason == "") {
			t.Fatalf("want %q, got %+v", reason, got)
		}
	}
	check("")
	marker := claudeResumeMarker(session, path)
	if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		t.Fatal(err)
	}
	if err := markResumeOffset(path, marker); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ extra, reason string }{
		{"", "claude_resume_pending"},
		{strings.TrimSpace(turn), "claude_resume_pending"},
		{`{"type":"summary","sessionId":"original"}` + "\n", "claude_resume_pending"},
		{strings.Replace(turn, "original", "other", 1) + turn, "claude_resume_unconfirmed"},
		{"bad\n", "claude_resume_unconfirmed"},
		{turn, ""},
	} {
		write(turn + tc.extra)
		check(tc.reason)
	}
	write("{}\n")
	check("claude_resume_unconfirmed")
	path = filepath.Join(t.TempDir(), "original.jsonl")
	write(turn + turn)
	check("claude_resume_unconfirmed")
	if err := removeSessionAgentHomes(session); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker still present: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != turn+turn {
		t.Fatal("shared history changed")
	}
}

func TestClaudeTrackingDelayedWaitsForUncapturedTurn(t *testing.T) {
	useIsolatedSessionState(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	meta := sessionstore.Metadata{ID: "replacement", CWD: t.TempDir(), AgentSessionID: "original"}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	path := claudeTranscriptPath(home, meta.CWD, meta.AgentSessionID)
	marker := claudeResumeMarker(meta.ID, path)
	for _, name := range []string{path, marker} {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const turn = `{"type":"user","sessionId":"original","message":{"role":"user"}}` + "\n"
	write := func(extra string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(turn+extra), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	if err := markResumeOffset(path, marker); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if claudeTrackingDelayed(meta, later) {
		t.Fatal("reading history is not a tracking delay")
	}
	write(strings.Replace(turn, "original", "unrelated", 1))
	if claudeTrackingDelayed(meta, later) {
		t.Fatal("identity mismatch is a separate capture fault")
	}
	write(turn)
	if claudeTrackingDelayed(meta, time.Now().Add(-time.Minute)) {
		t.Fatal("no ingestion grace period")
	}
	if !claudeTrackingDelayed(meta, later) {
		t.Fatal("uncaptured native turn should trigger warning")
	}
}
