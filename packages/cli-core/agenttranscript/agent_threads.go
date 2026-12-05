package agenttranscript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ClaudeSubagentFiles lists the subagent transcripts Claude Code writes beside
// a session transcript: <session>.jsonl has its subagents (Task/Agent tool
// workers and in-process teammates) in <session>/subagents/agent-<id>.jsonl.
func ClaudeSubagentFiles(sessionTranscript string) []string {
	dir := filepath.Join(strings.TrimSuffix(sessionTranscript, ".jsonl"), "subagents")
	matches, err := filepath.Glob(filepath.Join(dir, "agent-*.jsonl"))
	if err != nil {
		return nil
	}
	sort.Strings(matches)
	return matches
}

// IsClaudeSubagentFile reports whether path is a subagent transcript.
func IsClaudeSubagentFile(path string) bool {
	base := filepath.Base(path)
	return filepath.Base(filepath.Dir(path)) == "subagents" && strings.HasPrefix(base, "agent-") && strings.HasSuffix(base, ".jsonl")
}

// ClaudeSubagentThread names the thread of a subagent transcript from the
// agent's meta file (agent-<id>.meta.json): its name or agent type, what it
// was asked to do, and whether it is a teammate. The id is the agentId every
// record in the file carries, so the ref keys the same thread the parser
// derives from isSidechain records.
func ClaudeSubagentThread(path string) (ThreadRef, bool) {
	if !IsClaudeSubagentFile(path) {
		return ThreadRef{}, false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "agent-"), ".jsonl")
	thread := ThreadRef{ID: id, Kind: ThreadSubagent}
	data, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".meta.json")
	if err != nil {
		return thread, true
	}
	var meta struct {
		AgentType   string `json:"agentType"`
		Description string `json:"description"`
		Name        string `json:"name"`
		TaskKind    string `json:"taskKind"`
		ToolUseID   string `json:"toolUseId"`
	}
	if json.Unmarshal(data, &meta) != nil {
		return thread, true
	}
	thread.Name = firstNonEmpty(meta.Name, meta.AgentType)
	thread.Description = strings.TrimSpace(meta.Description)
	if meta.TaskKind == "in_process_teammate" {
		thread.Kind = ThreadTeammate
	}
	return thread, true
}

// CodexRolloutThread reads a rollout's session_meta record and returns the
// agent thread it records; the zero ref is the session's root thread.
func CodexRolloutThread(path string) (ThreadRef, bool) {
	file, err := os.Open(path)
	if err != nil {
		return ThreadRef{}, false
	}
	defer file.Close()
	// session_meta embeds the base instructions, so its line can be long.
	reader := bufio.NewReaderSize(file, 256*1024)
	line, err := reader.ReadBytes('\n')
	if len(line) == 0 && err != nil {
		return ThreadRef{}, false
	}
	meta, ok := ParseCodexRolloutSessionMeta(line)
	if !ok {
		return ThreadRef{}, false
	}
	return meta.Thread(), true
}
