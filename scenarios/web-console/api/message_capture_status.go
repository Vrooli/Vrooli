package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"web-console/internal/sessionstore"

	conversationH "web-console/handlers/conversation"
)

// Message capture is the pipeline that turns what an agent says in a terminal
// into stored conversation events. It has several independent preconditions —
// the session must run a known agent, that agent must be identified, its
// transcript must exist and be readable — and until this file existed every one
// of them failed the same way: the reader skipped the session and the Messages
// view rendered "no events yet".
//
// That message was frequently false. This diagnosis exists so the reason a
// conversation is empty travels with the empty conversation, and so the states
// that resolve on their own (PENDING) are never dressed up as faults while the
// states that need an operator (UNAVAILABLE) are never dressed down as silence.
//
// Every reason code below is stable: the UI selects copy and remediation from
// it, and operators grep logs for it.
const (
	captureReasonNoAgent            = "no_agent"
	captureReasonCodexDisconnected  = "codex_owner_unavailable"
	captureReasonSessionUnknown     = "session_unknown"
	captureReasonAgentUnidentified  = "agent_unidentified"
	captureReasonWorkingDirUnknown  = "working_dir_unknown"
	captureReasonTranscriptMissing  = "transcript_missing"
	captureReasonTranscriptUnread   = "transcript_unreadable"
	captureReasonAwaitingFirstTurn  = "awaiting_first_turn"
	captureReasonHookNotRegistered  = "hook_not_registered"
	captureReasonUnsupportedAgent   = "unsupported_agent"
	captureRemediationRegisterHooks = "Run 'web-console hooks register' to reconnect message capture, then use the session once."
)

// CaptureStatus diagnoses one session's message capture. It is deliberately
// read-only and cheap: a metadata lookup, a file check and bounded resume evidence, and — for Claude
// sessions that are not yet identified — the already-cached hook status. It is
// called on every conversation Get, so it must never block on the network.
func (a *conversationAdapter) CaptureStatus(ctx context.Context, sessionID string) conversationH.CaptureStatus {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || a.srv == nil {
		return conversationH.CaptureStatus{
			State:      conversationH.CaptureUnavailable,
			ReasonCode: captureReasonSessionUnknown,
			Summary:    "This session could not be found.",
		}
	}

	meta, ok := a.sessionMetadata(ctx, sessionID)
	if !ok {
		return conversationH.CaptureStatus{
			State:      conversationH.CaptureUnavailable,
			ReasonCode: captureReasonSessionUnknown,
			Summary:    "This session could not be found.",
			Detail:     fmt.Sprintf("No metadata row exists for session %s.", sanitizeID(sessionID)),
		}
	}

	status := a.diagnose(meta)
	status.LastCapturedAt = a.lastCapturedAt(ctx, sessionID)
	// Copied history is evidence of past activity. It cannot establish
	// that the replacement process still has a readable transcript.
	return status
}

// diagnose resolves the capture state from session metadata and cached reader evidence. Split out
// from CaptureStatus so the decision table is testable without a store.
func (a *conversationAdapter) diagnose(meta sessionstore.Metadata) conversationH.CaptureStatus {
	// App-server sessions stream from the registered native owner. A rollout
	// path or an earlier turn cannot prove that this generation is connected.
	if meta.AgentType == sessionstore.AgentCodex && meta.LaunchMode == sessionstore.LaunchModeCodexAppServer {
		if a.srv != nil && a.srv.managedCodex.capturesThread(meta) {
			return conversationH.CaptureStatus{State: conversationH.CaptureCapturing, Summary: "Messages are being captured."}
		}
		return conversationH.CaptureStatus{
			State: conversationH.CaptureUnavailable, ReasonCode: captureReasonCodexDisconnected,
			Summary:     "This Codex thread is disconnected.",
			Remediation: "Check session recovery before sending another message.",
		}
	}
	switch meta.AgentType {
	case sessionstore.AgentNone, "":
		return conversationH.CaptureStatus{
			State:      conversationH.CaptureNotApplicable,
			ReasonCode: captureReasonNoAgent,
			Summary:    "This is a plain terminal, so there are no messages to show.",
			Detail:     "Messages are captured from coding agents. Start one in this terminal to see a conversation here.",
		}
	case sessionstore.AgentClaude:
		return a.diagnoseClaude(meta)
	case sessionstore.AgentOpenCode:
		if meta.AgentSessionID != "" {
			return a.openCodeStatus(meta)
		}
		fallthrough
	case sessionstore.AgentCodex, sessionstore.AgentGrok:
		return diagnoseSelfIdentifyingAgent(meta)
	default:
		return conversationH.CaptureStatus{
			State:      conversationH.CaptureUnavailable,
			ReasonCode: captureReasonUnsupportedAgent,
			Summary:    "Web Console can't record messages for this kind of agent yet.",
			Detail:     fmt.Sprintf("Unrecognized agent type %q.", string(meta.AgentType)),
		}
	}
}

// diagnoseClaude covers the agent with the most failure modes, because Claude
// is the only one that cannot name its own transcript. Codex and Grok write an
// identity record their tailers read back; Claude does not, so identification
// depends on the Stop hook or on the process-attribution fallback. Each of
// those can be absent for a different reason, and each gets its own answer.
func (a *conversationAdapter) diagnoseClaude(meta sessionstore.Metadata) conversationH.CaptureStatus {
	if meta.AgentSessionID == "" {
		// Not yet identified. Whether this resolves on its own depends entirely
		// on whether the hook that performs identification is actually wired
		// up, so ask before choosing between "wait" and "fix something".
		hookRegistered, _, hookReason, _ := a.srv.checkClaudeHooks(true)
		if !hookRegistered {
			return conversationH.CaptureStatus{
				State:       conversationH.CaptureUnavailable,
				ReasonCode:  captureReasonHookNotRegistered,
				Summary:     "Web Console can’t identify this Claude session yet.",
				Detail:      hookReason,
				Remediation: captureRemediationRegisterHooks,
			}
		}
		if meta.CWD == "" {
			return conversationH.CaptureStatus{
				State:      conversationH.CapturePending,
				ReasonCode: captureReasonWorkingDirUnknown,
				Summary:    "Waiting to identify the agent in this terminal.",
				Detail:     "This session has no recorded working directory yet, so its message history can't be located. It will be identified the next time the agent replies.",
			}
		}
		return conversationH.CaptureStatus{
			State:      conversationH.CapturePending,
			ReasonCode: captureReasonAwaitingFirstTurn,
			Summary:    "Waiting for the first reply in this session.",
			Detail:     "Message capture identifies a Claude session from its first completed turn. Send a message to start the conversation.",
		}
	}

	if meta.CWD == "" {
		return conversationH.CaptureStatus{
			State:       conversationH.CaptureUnavailable,
			ReasonCode:  captureReasonWorkingDirUnknown,
			Summary:     "Messages aren't being captured — Web Console doesn't know where this session is running.",
			Detail:      fmt.Sprintf("Session %s is identified as Claude session %s but has no recorded working directory, which is required to locate its message history.", sanitizeID(meta.ID), sanitizeID(meta.AgentSessionID)),
			Remediation: "Start a new session to restore message capture; sessions record their working directory when they are created.",
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return conversationH.CaptureStatus{
			State:      conversationH.CaptureUnavailable,
			ReasonCode: captureReasonTranscriptUnread,
			Summary:    "Messages aren't being captured — Web Console can't reach the message history on disk.",
			Detail:     fmt.Sprintf("Home directory unavailable: %v", err),
		}
	}
	path := claudeTranscriptPath(home, meta.CWD, meta.AgentSessionID)
	return claudeResumeStatus(meta.ID, path, meta.AgentSessionID, transcriptFileStatus(path))
}

// diagnoseSelfIdentifyingAgent covers Codex, Grok and OpenCode. Their tailers
// recover identity from the transcript itself, so a missing agent session id
// only ever means "nothing written yet" — never a broken pipeline.
func diagnoseSelfIdentifyingAgent(meta sessionstore.Metadata) conversationH.CaptureStatus {
	if meta.AgentSessionID == "" {
		return conversationH.CaptureStatus{
			State:      conversationH.CapturePending,
			ReasonCode: captureReasonAwaitingFirstTurn,
			Summary:    "Waiting for the first reply in this session.",
			Detail:     "Message capture starts as soon as the agent writes its first response.",
		}
	}
	if meta.LastRolloutPath == "" {
		return conversationH.CaptureStatus{
			State:      conversationH.CaptureCapturing,
			ReasonCode: "",
			Summary:    "Messages are being captured.",
		}
	}
	status := transcriptFileStatus(meta.LastRolloutPath)
	if status.State != conversationH.CaptureCapturing {
		return status
	}
	switch meta.AgentType {
	case sessionstore.AgentGrok:
		return grokResumeStatus(meta.LastRolloutPath, meta.AgentSessionID, status)
	case sessionstore.AgentCodex:
		return codexResumeStatus(meta.ID, meta.LastRolloutPath, meta.AgentSessionID, status)
	}
	return status
}

// transcriptFileStatus turns the presence and readability of a transcript file
// into a capture state. A missing file for an already-identified session is a
// genuine fault: the identity came from somewhere, so the file existed once.
func transcriptFileStatus(path string) conversationH.CaptureStatus {
	info, err := os.Stat(path)
	switch {
	case err == nil && !info.IsDir():
		return conversationH.CaptureStatus{
			State:          conversationH.CaptureCapturing,
			Summary:        "Messages are being captured.",
			TranscriptPath: path,
		}
	case os.IsNotExist(err):
		return conversationH.CaptureStatus{
			State:          conversationH.CaptureUnavailable,
			ReasonCode:     captureReasonTranscriptMissing,
			Summary:        "Messages aren't being captured — this session's message history is missing.",
			Detail:         fmt.Sprintf("Expected the agent's history file at %s, but it no longer exists.", path),
			Remediation:    "The history file may have been cleaned up. Messages already captured are still shown; new ones will resume if the agent recreates it.",
			TranscriptPath: path,
		}
	default:
		detail := fmt.Sprintf("Could not read %s", path)
		if err != nil {
			detail = fmt.Sprintf("%s: %v", detail, err)
		}
		return conversationH.CaptureStatus{
			State:          conversationH.CaptureUnavailable,
			ReasonCode:     captureReasonTranscriptUnread,
			Summary:        "Messages aren't being captured — this session's message history can't be read.",
			Detail:         detail,
			Remediation:    "Check that the file is readable by the account running Web Console.",
			TranscriptPath: path,
		}
	}
}

// sessionMetadata prefers the durable row and falls back to the live session
// manager, so a session created before the store was reachable still reports a
// real state instead of "not found".
func (a *conversationAdapter) sessionMetadata(ctx context.Context, sessionID string) (sessionstore.Metadata, bool) {
	if a.srv.sessionStore != nil {
		if meta, err := a.srv.sessionStore.Get(ctx, sessionID); err == nil && meta.ID != "" {
			return meta, true
		}
	}
	if a.srv.sessions != nil {
		if _, ok := a.srv.sessions.Get(sessionID); ok {
			return sessionstore.Metadata{ID: sessionID}, true
		}
	}
	return sessionstore.Metadata{}, false
}

// lastCapturedAt reports when this session last produced a stored message.
func (a *conversationAdapter) lastCapturedAt(ctx context.Context, sessionID string) string {
	if a.srv.conversations == nil {
		return ""
	}
	// One row, read by the (session_id, sequence) index: this runs on every
	// conversation Get and poll.
	createdAt, found := a.srv.conversations.LatestEventCreatedAt(ctx, sessionID)
	if !found || createdAt.IsZero() {
		return ""
	}
	return createdAt.UTC().Format(time.RFC3339)
}

func (a *conversationAdapter) openCodeStatus(meta sessionstore.Metadata) conversationH.CaptureStatus {
	created := meta.Created
	if a.srv != nil {
		if a.srv.sessions != nil {
			if pane, ok := a.srv.sessions.Get(meta.ID); ok && pane != nil && pane.CreatedAt.After(created) {
				created = pane.CreatedAt
			}
		}
		major := providerMajor(meta.ProviderVersion)
		for _, w := range a.srv.opencodeWatcher.snapshot() {
			if major != 0 && major != w.major {
				continue
			}
			w.mu.Lock()
			obs := w.observations[meta.AgentSessionID]
			connected := w.client != nil && w.claimed[meta.AgentSessionID] == meta.ID
			w.mu.Unlock()
			if !connected || obs.pane != meta.ID || !obs.ok || time.Since(obs.started) > 2*opencodeReconcileInterval {
				continue
			}
			if obs.latest == 0 || obs.latest < created.UnixMilli() {
				return conversationH.CaptureStatus{State: conversationH.CapturePending, ReasonCode: "opencode_resume_pending", Summary: "Waiting for a new OpenCode turn. Check the terminal if you expected a reply."}
			}
			return conversationH.CaptureStatus{State: conversationH.CaptureCapturing, Summary: "Messages are being captured."}
		}
	}
	if time.Since(created) < 2*opencodeReconcileInterval {
		return conversationH.CaptureStatus{State: conversationH.CapturePending, ReasonCode: "opencode_capture_pending", Summary: "Connecting to the OpenCode conversation."}
	}
	return conversationH.CaptureStatus{State: conversationH.CaptureUnavailable, ReasonCode: "opencode_capture_unavailable", Summary: "Can’t read new OpenCode messages. Check the terminal and refresh."}
}

// Invalidate cached diagnoses only on transitions. Clients re-read the
// current state, so replayed notifications cannot restore stale diagnoses.
func (s *Server) captureChanged(pane string) {
	if s != nil && s.hub != nil && pane != "" {
		s.hub.Publish(HubEnvelope{Kind: HubKindConversationCaptureChanged, SessionID: pane, Payload: struct{}{}})
	}
}
