package agenttranscript

import (
	"encoding/json"
	"strings"
)

// CodexRolloutSessionMeta is the shared payload shape of the native
// session_meta record. Embedding it in a larger runner payload keeps these
// fields defined once without coupling runner lifecycle interpretation here.
type CodexRolloutSessionMeta struct {
	ID           string          `json:"id"`
	SessionID    string          `json:"session_id"`
	CWD          string          `json:"cwd"`
	ForkedFromID string          `json:"forked_from_id"`
	ThreadSource string          `json:"thread_source"`
	Source       json.RawMessage `json:"source"`
	// AgentNickname and AgentPath name a subagent thread ("Hilbert",
	// "/root/sc9_owner"); both are empty on a root thread.
	AgentNickname string `json:"agent_nickname"`
	AgentPath     string `json:"agent_path"`
}

// Thread returns the agent thread a rollout records, or the zero ref for the
// session's root thread. A subagent rollout carries its spawn in
// source.subagent.thread_spawn; an automatic approval review carries
// source.subagent.other ("guardian").
func (m CodexRolloutSessionMeta) Thread() ThreadRef {
	var source struct {
		Subagent json.RawMessage `json:"subagent"`
	}
	if len(m.Source) == 0 || json.Unmarshal(m.Source, &source) != nil || len(source.Subagent) == 0 {
		if m.ThreadSource != "subagent" && m.ThreadSource != "guardian_review" {
			return ThreadRef{}
		}
	}
	var subagent struct {
		ThreadSpawn *struct {
			ParentThreadID string `json:"parent_thread_id"`
			AgentPath      string `json:"agent_path"`
			AgentNickname  string `json:"agent_nickname"`
			AgentRole      string `json:"agent_role"`
		} `json:"thread_spawn"`
		Other string `json:"other"`
	}
	_ = json.Unmarshal(source.Subagent, &subagent)
	thread := ThreadRef{ID: strings.TrimSpace(m.ID), Name: strings.TrimSpace(m.AgentNickname), Description: strings.TrimSpace(m.AgentPath), Kind: ThreadSubagent}
	if spawn := subagent.ThreadSpawn; spawn != nil {
		thread.ParentID = spawn.ParentThreadID
		if thread.Name == "" {
			thread.Name = spawn.AgentNickname
		}
		if thread.Description == "" {
			thread.Description = spawn.AgentPath
		}
		if thread.Description == "" {
			thread.Description = spawn.AgentRole
		}
	}
	if subagent.Other != "" || m.ThreadSource == "guardian_review" {
		// Every approval review is its own short rollout; they read as one
		// running thread of reviews rather than one group per approval.
		thread.Kind = ThreadReview
		thread.ID = "auto-review"
		thread.ParentID = strings.TrimSpace(m.SessionID)
		if thread.Name == "" {
			thread.Name = "Auto-review"
		}
	}
	if thread.ID == "" {
		return ThreadRef{}
	}
	return thread
}

// ParseCodexRolloutSessionMeta reads the session_meta envelope and its shared
// payload fields from one native rollout line.
func ParseCodexRolloutSessionMeta(line []byte) (CodexRolloutSessionMeta, bool) {
	var record struct {
		Type    string                  `json:"type"`
		Payload CodexRolloutSessionMeta `json:"payload"`
	}
	if err := json.Unmarshal(line, &record); err != nil || record.Type != "session_meta" {
		return CodexRolloutSessionMeta{}, false
	}
	return record.Payload, true
}
