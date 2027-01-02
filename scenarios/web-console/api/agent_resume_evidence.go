package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"web-console/backends/grok"
	conversationH "web-console/handlers/conversation"
	"web-console/internal/sessionstore"
)

// The copied prefix may contain many previous resumes. Persist its exact
// length beside the private rollout before publishing it to any reader.
const resumeOffsetSuffix = ".wc-resume-offset"

func markCopiedRollout(tempPath, target string) error {
	return markResumeOffset(tempPath, target+resumeOffsetSuffix)
}

func markResumeOffset(tempPath, marker string) error {
	info, err := os.Stat(tempPath)
	if err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(strconv.FormatInt(info.Size(), 10)), 0600)
}

// Check only the opening records appended by the replacement. Never scan
// the historical transcript on conversation refresh, or match text inside
// user messages. No marker means this isn't a tracked recovery.
func codexResumeStatus(sessionID, path, id string, status conversationH.CaptureStatus) conversationH.CaptureStatus {
	marker := path + resumeOffsetSuffix
	if sharedCodexBinding(sessionID, path) {
		marker = sharedCodexMarker(sessionID, path)
	}
	offset, modified, tracked := readResumeOffset(marker)
	if !tracked || offset >= 0 && observedCodexResume(path, id, offset) {
		return status
	}
	if time.Since(modified) < 45*time.Second {
		status.State = conversationH.CapturePending
		status.ReasonCode = "codex_resume_pending"
		status.Summary = "Waiting for Codex to open the saved conversation."
		return status
	}
	status.State = conversationH.CaptureUnavailable
	status.ReasonCode = "codex_resume_unconfirmed"
	status.Summary = "Codex resume unconfirmed. Check the terminal before sending a message."
	status.Remediation = "Check for a sign-in prompt or session error, then refresh Messages."
	return status
}

func observedCodexResume(path, id string, offset int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	const limit = 256 * 1024
	scan := bufio.NewScanner(io.NewSectionReader(f, offset, limit))
	scan.Buffer(nil, limit)
	for scan.Scan() {
		var event struct {
			Type    string
			Payload struct {
				Type     string
				ThreadID string `json:"thread_id"`
			}
		}
		if json.Unmarshal(scan.Bytes(), &event) != nil || event.Type != "event_msg" {
			continue
		}
		if event.Payload.Type == "thread_settings_applied" {
			return event.Payload.ThreadID == id
		}
		// Earlier releases may only append a turn start to this verified
		// private root rollout after the user submits their first prompt.
		if event.Payload.Type == "task_started" && (event.Payload.ThreadID == "" || event.Payload.ThreadID == id) {
			return true
		}
	}
	return false
}

// Only a missing marker means an ordinary launch. Malformed or unreadable
// markers must not make historical messages look like fresh activity.
func readResumeOffset(marker string) (int64, time.Time, bool) {
	info, err := os.Lstat(marker)
	if os.IsNotExist(err) {
		return 0, time.Time{}, false
	}
	if err == nil && info.Mode().IsRegular() && info.Size() <= 20 {
		data, readErr := os.ReadFile(marker)
		offset, parseErr := strconv.ParseInt(string(data), 10, 64)
		if readErr == nil && parseErr == nil && offset >= 0 {
			return offset, info.ModTime(), true
		}
		return -1, info.ModTime(), true
	}
	return -1, time.Time{}, true
}

// Grok can remain silent until a new turn, so elapsed time alone is not
// evidence of failure. Require a fresh ACP record for the original session.
func grokResumeStatus(path, id string, status conversationH.CaptureStatus) conversationH.CaptureStatus {
	offset, _, tracked := readResumeOffset(path + resumeOffsetSuffix)
	if !tracked {
		return status
	}
	if offset >= 0 {
		if session, err := firstGrokUpdate(path, offset); err == nil {
			switch session {
			case id:
				return status
			case "":
				status.State = conversationH.CapturePending
				status.ReasonCode = "grok_resume_pending"
				status.Summary = "Saved messages loaded. Waiting for Grok to write a new update."
				return status
			}
		}
	}
	status.State = conversationH.CaptureUnavailable
	status.ReasonCode = "grok_resume_unconfirmed"
	status.Summary = "Grok resume unconfirmed. Check the terminal before sending a message."
	status.Remediation = "Verify the conversation in Grok, then refresh Messages."
	return status
}

// Match the tailer's newline boundary. A partial write is still pending.
func firstGrokUpdate(path string, offset int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() < offset {
		return "", io.ErrUnexpectedEOF
	}
	// A pasted prompt can make the first update hundreds of KiB. Grow only
	// as needed and bound both recovery and live verification to 8 MiB.
	const limit = 8 << 20
	reader := bufio.NewReader(io.NewSectionReader(f, offset, limit))
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF && info.Size()-offset < limit {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if update, ok := grok.ParseUpdateLine(line); ok && update.SessionID != "" {
			return update.SessionID, nil
		}
	}
}

// Bind the baseline to the active profile without writing into Claude's home.
func claudeResumeMarker(id, path string) string {
	return filepath.Join(resolveSessionStateRoot(), "claude-bindings", id, fmt.Sprintf("%x%s", sha256.Sum256([]byte(path)), resumeOffsetSuffix))
}

// Only the absence of a binding directory means an ordinary launch or
// a legacy recovery. An offset for another profile cannot attest this one.
func claudeResumeOffset(sessionID, path string) (int64, bool) {
	marker := claudeResumeMarker(sessionID, path)
	offset, _, tracked := readResumeOffset(marker)
	if tracked {
		return offset, true
	}
	_, err := os.Lstat(filepath.Dir(marker))
	return -1, !os.IsNotExist(err)
}

func claudeResumeStatus(sessionID, path, id string, status conversationH.CaptureStatus) conversationH.CaptureStatus {
	if status.State != conversationH.CaptureCapturing || !validAgentHomeID(sessionID) {
		return status
	}
	offset, tracked := claudeResumeOffset(sessionID, path)
	if !tracked {
		return status
	} else if offset > 0 {
		if observed, err := firstClaudeTurn(path, offset); err == nil {
			switch observed {
			case id:
				return status
			case "":
				status.State = conversationH.CapturePending
				status.ReasonCode = "claude_resume_pending"
				status.Summary = "Saved messages loaded. Waiting for Claude to write a new turn."
				return status
			}
		}
	}
	status.State = conversationH.CaptureUnavailable
	status.ReasonCode = "claude_resume_unconfirmed"
	status.Summary = "Claude resume unconfirmed. Check the terminal before sending a message."
	status.Remediation = "Verify the active Claude profile and conversation, then refresh Messages."
	return status
}

func firstClaudeTurn(path string, offset int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() < offset || !info.Mode().IsRegular() {
		return "", os.ErrInvalid
	}
	const limit = 8 << 20
	reader := bufio.NewReader(io.NewSectionReader(file, offset, limit))
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF && info.Size()-offset < limit {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		var row struct {
			Session string `json:"sessionId"`
			Type    string `json:"type"`
			Message *struct {
				Role string `json:"role"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return "", err
		}
		if row.Type != "user" && row.Type != "assistant" {
			continue
		}
		if row.Session == "" || row.Message == nil || row.Message.Role != row.Type {
			return "", os.ErrInvalid
		}
		return row.Session, nil
	}
}

// Startup output is normal while the operator reads saved messages. For
// recoveries with a baseline, warn only after a matching native turn has
// waited for ingestion. CaptureStatus owns missing and mismatched history.
func claudeTrackingDelayed(meta sessionstore.Metadata, before time.Time) bool {
	home, err := os.UserHomeDir()
	if err != nil || !validAgentHomeID(meta.ID) {
		return false
	}
	path := claudeTranscriptPath(home, meta.CWD, meta.AgentSessionID)
	if path == "" {
		return false
	}
	offset, tracked := claudeResumeOffset(meta.ID, path)
	if !tracked {
		return true
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || offset <= 0 || info.Size() <= offset || info.ModTime().After(before) {
		return false
	}
	observed, err := firstClaudeTurn(path, offset)
	return err == nil && observed == meta.AgentSessionID
}
