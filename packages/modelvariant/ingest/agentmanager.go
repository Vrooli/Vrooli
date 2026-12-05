package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type agentRunMeta struct {
	RunID      string `json:"run_id"`
	RunnerType string `json:"runner_type"`
	PID        int    `json:"runner_pid"`
	StartedAt  string `json:"started_at"`
	WorkingDir string `json:"working_dir"`
	SessionID  string `json:"session_id"`
}

type transcriptEvent struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Result  string `json:"result"`
	IsError bool   `json:"is_error"`
	Message *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Item *struct {
		Type             string `json:"type"`
		Text             string `json:"text"`
		Command          string `json:"command"`
		AggregatedOutput string `json:"aggregated_output"`
	} `json:"item"`
}

type contentBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Content json.RawMessage `json:"content"`
}

func ingestAgentManager(ctx context.Context, source Source) ([]Row, int, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, nil, err
	}
	runsDir := source.Path
	if candidate := filepath.Join(source.Path, "runs"); isDir(candidate) {
		runsDir = candidate
	}
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("read agent-manager run root: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	allowed := map[string]bool{}
	for _, runner := range source.RunnerTypes {
		allowed[strings.ToLower(strings.TrimSpace(runner))] = true
	}
	maxTranscript := source.MaxTranscriptBytes
	if maxTranscript <= 0 {
		maxTranscript = 64 << 20
	}
	rows := make([]Row, 0)
	skipped := 0
	warnings := make([]string, 0)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, 0, nil, err
		}
		runDir := filepath.Join(runsDir, name)
		metaPath := filepath.Join(runDir, "meta.json")
		metaBody, err := os.ReadFile(metaPath)
		if err != nil {
			skipped++
			continue
		}
		var meta agentRunMeta
		if err := json.Unmarshal(metaBody, &meta); err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: unreadable meta.json: %v", name, err))
			skipped++
			continue
		}
		if meta.RunID == "" {
			meta.RunID = name
		}
		if len(allowed) > 0 && !allowed[strings.ToLower(meta.RunnerType)] {
			skipped++
			continue
		}
		transcriptPath := filepath.Join(runDir, "transcript.ndjson")
		info, err := os.Lstat(transcriptPath)
		if err != nil || !info.Mode().IsRegular() {
			skipped++
			continue
		}
		if info.Size() > maxTranscript {
			warnings = append(warnings, fmt.Sprintf("%s: transcript skipped, %d bytes exceeds max_transcript_bytes", meta.RunID, info.Size()))
			skipped++
			continue
		}
		body, err := os.ReadFile(transcriptPath)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: transcript unreadable: %v", meta.RunID, err))
			skipped++
			continue
		}
		messages, toolCalls := parseTranscript(body)
		if len(messages) == 0 {
			skipped++
			continue
		}
		conversation, turnSkipped := conversationRows("agent-manager", meta, transcriptPath, messages, toolCalls, source)
		skipped += turnSkipped
		rows = append(rows, conversation...)
	}
	return rows, skipped, warnings, nil
}

func conversationRows(sourceKind string, meta agentRunMeta, ref string, messages []Message, toolCalls int, source Source) ([]Row, int) {
	splitTurns := true
	if source.SplitTurns != nil {
		splitTurns = *source.SplitTurns
	}
	requireUser := true
	if source.RequireUser != nil {
		requireUser = *source.RequireUser
	}
	turns := splitMessageTurns(messages, splitTurns, requireUser)
	if len(turns) == 0 {
		return nil, 1
	}
	rows := make([]Row, 0, len(turns))
	skipped := 0
	workspace := filepath.Base(meta.WorkingDir)
	if workspace == "." {
		workspace = ""
	}
	for index, turn := range turns {
		turn = mergeConsecutive(turn)
		if len(turn) < 2 {
			skipped++
			continue
		}
		row := Row{
			"id":          fmt.Sprintf("%s:%s:%d", sourceKind, meta.RunID, index+1),
			"source":      sourceKind,
			"repo":        "agent-manager",
			"task_family": defaultString(meta.RunnerType, "agent_run"),
			"group":       "agent-run:" + meta.RunID,
			"messages":    turn,
			"metadata": map[string]any{
				"run_id":      meta.RunID,
				"runner_type": meta.RunnerType,
				"started_at":  meta.StartedAt,
				"workspace":   workspace,
				"session_id":  meta.SessionID,
				"source_ref":  shortRef(ref),
				"turn":        index + 1,
				"tool_calls":  toolCalls,
			},
		}
		applyGroup(row, source)
		rows = append(rows, row)
	}
	return rows, skipped
}

func parseTranscript(body []byte) ([]Message, int) {
	messages := make([]Message, 0)
	toolCalls := 0
	lines := strings.Split(string(body), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var event transcriptEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event.Item != nil && event.Item.Type == "command_execution" {
			toolCalls++
		}
		role, text, ok := eventMessage(event)
		if !ok || strings.TrimSpace(text) == "" {
			continue
		}
		if len(messages) > 0 && messages[len(messages)-1].Role == role && messages[len(messages)-1].Content == text {
			continue
		}
		messages = append(messages, Message{Role: role, Content: strings.TrimSpace(text)})
	}
	if len(messages) == 0 {
		return nil, toolCalls
	}
	return messages, toolCalls
}

func eventMessage(event transcriptEvent) (string, string, bool) {
	switch event.Type {
	case "assistant", "user":
		if event.Message == nil {
			return "", "", false
		}
		role := event.Message.Role
		if role != "assistant" && role != "user" {
			role = event.Type
		}
		text, ok := extractContent(event.Message.Content)
		return role, text, ok
	case "message":
		if event.Message == nil || event.Message.Role == "" {
			return "", "", false
		}
		text, ok := extractContent(event.Message.Content)
		return event.Message.Role, text, ok
	case "item.completed":
		if event.Item == nil {
			return "", "", false
		}
		switch event.Item.Type {
		case "agent_message", "assistant_message":
			return "assistant", event.Item.Text, strings.TrimSpace(event.Item.Text) != ""
		case "user_message":
			return "user", event.Item.Text, strings.TrimSpace(event.Item.Text) != ""
		}
	case "result":
		if event.IsError || strings.TrimSpace(event.Result) == "" {
			return "", "", false
		}
		return "assistant", event.Result, true
	}
	return "", "", false
}

func extractContent(raw json.RawMessage) (string, bool) {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text), strings.TrimSpace(text) != ""
	}
	var blocks []contentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", false
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type != "text" || strings.TrimSpace(block.Text) == "" {
			continue
		}
		parts = append(parts, strings.TrimSpace(block.Text))
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "\n\n"), true
}

func splitMessageTurns(messages []Message, split, requireUser bool) [][]Message {
	if !split {
		if requireUser && !hasRole(messages, "user") {
			return nil
		}
		if !hasRole(messages, "assistant") {
			return nil
		}
		return [][]Message{append([]Message(nil), messages...)}
	}
	turns := make([][]Message, 0)
	current := make([]Message, 0)
	flush := func() {
		if len(current) == 0 {
			return
		}
		if requireUser && !hasRole(current, "user") {
			current = nil
			return
		}
		if !hasRole(current, "assistant") {
			current = nil
			return
		}
		turns = append(turns, current)
		current = nil
	}
	for _, message := range messages {
		if message.Role == "user" {
			flush()
			current = append(current, message)
			continue
		}
		current = append(current, message)
	}
	flush()
	return turns
}

func mergeConsecutive(messages []Message) []Message {
	out := make([]Message, 0, len(messages))
	for _, message := range messages {
		if len(out) > 0 && out[len(out)-1].Role == message.Role {
			out[len(out)-1].Content += "\n\n" + message.Content
			continue
		}
		out = append(out, message)
	}
	return out
}

func hasRole(messages []Message, role string) bool {
	for _, message := range messages {
		if message.Role == role {
			return true
		}
	}
	return false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func shortRef(ref string) string {
	if !filepath.IsAbs(ref) {
		return ref
	}
	return filepath.Base(filepath.Dir(ref)) + "/" + filepath.Base(ref)
}
