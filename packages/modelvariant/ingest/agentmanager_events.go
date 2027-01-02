package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ingestAgentManagerEvents reads the supported Agent Manager events API through
// its CLI. The durable transcript is a runner stdout capture; it often carries
// tool output rather than the operator's prompts. The events API is the owner's
// message source, so this adapter enumerates known runs and asks the CLI for
// each run's message events.
//
// The command is an argv template. `{run_id}` and `{after_sequence}` are
// replaced in every element. When `{after_sequence}` is absent, a non-zero
// cursor is appended as `--after-sequence N`. Pagination continues while a page
// is full, and the per-run cursor is written under the ingest output directory
// so a later `resume: true` run continues where this one stopped.
func ingestAgentManagerEvents(ctx context.Context, source Source, outputDir string) (sourceResult, error) {
	runsDir := source.Path
	if candidate := filepath.Join(source.Path, "runs"); isDir(candidate) {
		runsDir = candidate
	}
	names := make([]string, 0)
	if len(source.RunIDs) > 0 {
		for _, id := range source.RunIDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				names = append(names, trimmed)
			}
		}
	} else {
		entries, err := os.ReadDir(runsDir)
		if err != nil {
			return sourceResult{}, fmt.Errorf("read agent-manager run root: %w", err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
	}
	sort.Strings(names)
	maxRuns := source.MaxRuns
	if maxRuns <= 0 {
		maxRuns = 100
	}
	timeout := source.TimeoutSeconds
	if timeout <= 0 {
		timeout = 120
	}
	maxPages := source.MaxPages
	if maxPages <= 0 {
		maxPages = 20
	}
	command := append([]string(nil), source.Command...)
	if len(command) == 0 {
		command = []string{"agent-manager", "run", "events", "{run_id}", "--json", "--limit", "1000"}
	}
	pageLimit := source.PageLimit
	if pageLimit <= 0 {
		pageLimit = limitFromArgv(command)
	}
	allowed := map[string]bool{}
	for _, runner := range source.RunnerTypes {
		allowed[strings.ToLower(strings.TrimSpace(runner))] = true
	}

	cursorPath := ""
	cursors := eventsCursor{Schema: "model-variant-events-cursor/v1", Runs: map[string]int64{}}
	if strings.TrimSpace(outputDir) != "" {
		cursorPath = filepath.Join(outputDir, "events-cursor.json")
		if source.Resume {
			existing, err := readEventsCursor(cursorPath)
			if err != nil {
				return sourceResult{}, err
			}
			cursors = existing
		}
	}

	rows := make([]Row, 0)
	skipped := 0
	warnings := make([]string, 0)
	queried := 0
	pages := 0
	events := 0
	lastSequence := int64(0)
	for _, name := range names {
		if queried >= maxRuns {
			warnings = append(warnings, fmt.Sprintf("stopped after max_runs=%d; raise the cap to ingest more runs", maxRuns))
			break
		}
		if err := ctx.Err(); err != nil {
			return sourceResult{}, err
		}
		runDir := filepath.Join(runsDir, name)
		metaPath := filepath.Join(runDir, "meta.json")
		var meta agentRunMeta
		metaBody, err := os.ReadFile(metaPath)
		if err != nil {
			if len(source.RunIDs) == 0 {
				skipped++
				continue
			}
			meta = agentRunMeta{RunID: name}
		} else if err := json.Unmarshal(metaBody, &meta); err != nil {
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
		queried++
		cursor := cursors.Runs[meta.RunID]
		if source.AfterSequence > cursor {
			cursor = source.AfterSequence
		}
		messages := make([]Message, 0)
		toolCalls := 0
		for pageIndex := 0; pageIndex < maxPages; pageIndex++ {
			argv := buildEventArgv(command, meta.RunID, cursor)
			cwd := runDir
			if !isDir(cwd) {
				cwd = source.Path
			}
			if info, err := os.Stat(cwd); err == nil && info.Mode().IsRegular() {
				cwd = filepath.Dir(cwd)
			}
			body, stderr, err := runEventCommand(ctx, argv, cwd, timeout)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: events unavailable: %v: %s", meta.RunID, err, stderr))
				skipped++
				break
			}
			page, err := parseEventPage(body)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: unreadable events page: %v", meta.RunID, err))
				skipped++
				break
			}
			pages++
			events += page.Events
			appendPageMessages(&messages, page.Messages)
			toolCalls += page.ToolCalls
			if page.Events == 0 {
				break
			}
			if page.MaxSequence > cursor {
				cursor = page.MaxSequence
			} else if pageLimit <= 0 || page.Events < pageLimit {
				break
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: events page made no sequence progress at %d; stopping", meta.RunID, cursor))
				break
			}
			if pageLimit > 0 && page.Events < pageLimit {
				break
			}
			if pageIndex == maxPages-1 {
				warnings = append(warnings, fmt.Sprintf("%s: reached max_pages=%d at sequence %d; set resume to continue", meta.RunID, maxPages, cursor))
			}
		}
		if cursor > lastSequence {
			lastSequence = cursor
		}
		if cursor > 0 {
			cursors.Runs[meta.RunID] = cursor
		}
		if len(messages) == 0 {
			skipped++
			continue
		}
		conversation, turnSkipped := conversationRows("agent-manager-events", meta, "agent-manager run events "+meta.RunID, messages, toolCalls, source)
		skipped += turnSkipped
		rows = append(rows, conversation...)
	}
	if cursorPath != "" && len(cursors.Runs) > 0 {
		cursors.UpdatedAt = time.Now().UTC()
		if err := writeEventsCursor(cursorPath, cursors); err != nil {
			return sourceResult{}, err
		}
	}
	return sourceResult{
		Rows: rows, Skipped: skipped, Warnings: warnings,
		Pages: pages, Events: events, LastSequence: lastSequence,
	}, nil
}

func appendPageMessages(out *[]Message, page []Message) {
	for _, message := range page {
		if len(*out) > 0 {
			last := (*out)[len(*out)-1]
			if last.Role == message.Role && last.Content == message.Content {
				continue
			}
		}
		*out = append(*out, message)
	}
}

func limitFromArgv(argv []string) int {
	for index := 0; index < len(argv)-1; index++ {
		if argv[index] == "--limit" {
			value, err := strconv.Atoi(argv[index+1])
			if err == nil && value > 0 {
				return value
			}
		}
	}
	return 0
}

func buildEventArgv(command []string, runID string, afterSequence int64) []string {
	argv := make([]string, 0, len(command)+3)
	hasRun, hasAfter := false, false
	for _, arg := range command {
		if strings.Contains(arg, "{run_id}") {
			hasRun = true
		}
		if strings.Contains(arg, "{after_sequence}") {
			hasAfter = true
		}
		replaced := strings.ReplaceAll(arg, "{run_id}", runID)
		replaced = strings.ReplaceAll(replaced, "{after_sequence}", strconv.FormatInt(afterSequence, 10))
		argv = append(argv, replaced)
	}
	if !hasRun {
		argv = append(argv, runID)
	}
	if afterSequence > 0 && !hasAfter {
		argv = append(argv, "--after-sequence", strconv.FormatInt(afterSequence, 10))
	}
	return argv
}

type eventEnvelope struct {
	Sequence     json.RawMessage `json:"sequence"`
	EventType    string          `json:"eventType"`
	EventTypeAlt string          `json:"event_type"`
	Message      *struct {
		Role            string `json:"role"`
		Content         string `json:"content"`
		Source          string `json:"source"`
		EvidenceOnly    bool   `json:"evidenceOnly"`
		EvidenceOnlyAlt bool   `json:"evidence_only"`
	} `json:"message"`
}

type eventPage struct {
	Messages    []Message
	ToolCalls   int
	Events      int
	MaxSequence int64
}

func parseEventPage(body []byte) (eventPage, error) {
	var response struct {
		Events []eventEnvelope `json:"events"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return eventPage{}, err
	}
	page := eventPage{Messages: make([]Message, 0, len(response.Events)), Events: len(response.Events)}
	for _, event := range response.Events {
		if sequence := sequenceValue(event.Sequence); sequence > page.MaxSequence {
			page.MaxSequence = sequence
		}
		eventType := event.EventType
		if eventType == "" {
			eventType = event.EventTypeAlt
		}
		if eventType != "" && !strings.Contains(strings.ToUpper(eventType), "MESSAGE") {
			if strings.Contains(strings.ToLower(eventType), "tool") {
				page.ToolCalls++
			}
			continue
		}
		if event.Message == nil || event.Message.EvidenceOnly || event.Message.EvidenceOnlyAlt {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(event.Message.Role))
		switch role {
		case "user", "assistant", "system":
		default:
			continue
		}
		if role == "user" && suppressedUserSource(event.Message.Source) {
			continue
		}
		content := strings.TrimSpace(event.Message.Content)
		if role == "user" && looksLikeInjectedContext(content) {
			continue
		}
		if content == "" {
			continue
		}
		if len(page.Messages) > 0 && page.Messages[len(page.Messages)-1].Role == role && page.Messages[len(page.Messages)-1].Content == content {
			continue
		}
		page.Messages = append(page.Messages, Message{Role: role, Content: content})
	}
	return page, nil
}

func sequenceValue(raw json.RawMessage) int64 {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if text == "" || text == "null" {
		return 0
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func parseEventMessages(body []byte) ([]Message, int) {
	page, err := parseEventPage(body)
	if err != nil {
		return nil, 0
	}
	return page.Messages, page.ToolCalls
}

type eventsCursor struct {
	Schema    string           `json:"schema"`
	Runs      map[string]int64 `json:"runs"`
	UpdatedAt time.Time        `json:"updated_at"`
}

func readEventsCursor(path string) (eventsCursor, error) {
	cursor := eventsCursor{Schema: "model-variant-events-cursor/v1", Runs: map[string]int64{}}
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cursor, nil
	}
	if err != nil {
		return cursor, fmt.Errorf("read events cursor: %w", err)
	}
	if err := json.Unmarshal(body, &cursor); err != nil {
		return cursor, fmt.Errorf("decode events cursor: %w", err)
	}
	if cursor.Runs == nil {
		cursor.Runs = map[string]int64{}
	}
	return cursor, nil
}

func writeEventsCursor(path string, cursor eventsCursor) error {
	body, err := json.MarshalIndent(cursor, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	if err := writeAtomic(path, body); err != nil {
		return fmt.Errorf("write events cursor: %w", err)
	}
	return nil
}

func suppressedUserSource(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "tool_output", "tool_result", "injected_context", "notification", "hook":
		return true
	default:
		return false
	}
}

// looksLikeInjectedContext catches the runner envelopes that are stored with an
// empty source field but are not operator prompts. They are instructions,
// environment, or goal machinery, not training conversation.
func looksLikeInjectedContext(content string) bool {
	lower := strings.ToLower(strings.TrimSpace(content))
	for _, prefix := range []string{
		"<codex_internal_context", "<environment_context", "<instructions>",
		"# agents.md instructions", "<user_instructions", "<previous_chat>",
		"agent manager lineage:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func runEventCommand(ctx context.Context, argv []string, dir string, timeoutSeconds int) ([]byte, string, error) {
	if len(argv) == 0 {
		return nil, "", fmt.Errorf("empty events command")
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()
	command := exec.CommandContext(runCtx, argv[0], argv[1:]...)
	command.Dir = dir
	command.Env = os.Environ()
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return nil, strings.TrimSpace(stderr.String()), err
	}
	if stdout.Len() > 32<<20 {
		return nil, "", fmt.Errorf("events output exceeds 32 MiB")
	}
	return stdout.Bytes(), strings.TrimSpace(stderr.String()), nil
}
