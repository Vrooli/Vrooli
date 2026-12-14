package agenttranscript

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// Message is the portable conversational portion of a native transcript line.
// Tool calls keep a portable assistant text form (FormatToolEvent) so search
// and selection can retain them, and Kind says structurally what each row is
// so consumers never have to sniff text to tell a tool call from a reply.
type Message struct {
	Role      string
	Text      string
	SessionID string
	// Kind, Author, AuthorName and Label classify the row (see
	// message_class.go). ParseMessages always sets Kind and Author.
	Kind       MessageKind
	Author     MessageAuthor
	AuthorName string
	Label      string
	// Thread is the agent thread the row belongs to; zero is the main thread.
	Thread ThreadRef
	// NativeRecordType and NativeRecordSequence retain source ordering metadata
	// when a harness defines records inside a native transcript. Zero values
	// mean the format did not expose these fields.
	NativeRecordType     string
	NativeRecordSequence int64
	// OccurredAt is source-native message time. It remains zero when the
	// format does not provide a valid occurrence timestamp; ingestion time is
	// deliberately owned by the consuming store.
	OccurredAt time.Time
}

// TextPart is one native message part. JoinTextParts applies the shared rule
// for prose extraction while excluding tools and lifecycle records.
type TextPart struct {
	Type string
	Text string
}

// ClaudeContentBlock is one text or tool block in a Claude message.
type ClaudeContentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ClaudeUsage is the native per-message token accounting payload.
type ClaudeUsage struct {
	InputTokens              int                  `json:"input_tokens"`
	OutputTokens             int                  `json:"output_tokens"`
	CacheCreationInputTokens int                  `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int                  `json:"cache_read_input_tokens,omitempty"`
	ServerToolUse            *ClaudeServerToolUse `json:"server_tool_use,omitempty"`
}

// ClaudeServerToolUse contains provider-reported server tool counters.
type ClaudeServerToolUse struct {
	WebSearchRequests int `json:"web_search_requests,omitempty"`
}

// ClaudeContentParts decodes Claude's string or content-block message shapes.
// A bare string is returned as one text block.
func ClaudeContentParts(raw []byte) ([]ClaudeContentBlock, bool) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []ClaudeContentBlock{{Type: "text", Text: text}}, true
	}
	var blocks []ClaudeContentBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil, false
	}
	return blocks, true
}

// ClaudeTextParts returns text blocks in native order. It accepts both the
// legacy bare-string message and the current content-block message shape.
// Provider-specific ANSI cleanup stays with the consuming runner.
func ClaudeTextParts(raw []byte) []string {
	blocks, ok := ClaudeContentParts(raw)
	if !ok {
		return nil
	}
	var parts []string
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return parts
}

// JoinTextParts joins non-empty prose parts with newlines.
func JoinTextParts(parts []TextPart) string {
	var pieces []string
	for _, part := range parts {
		if part.Type == "text" && strings.TrimSpace(part.Text) != "" {
			pieces = append(pieces, strings.TrimSpace(part.Text))
		}
	}
	return strings.Join(pieces, "\n")
}

// ExtractTextContent reads text from Codex message content. It accepts strings,
// arrays, and typed text blocks while preserving the source order.
func ExtractTextContent(raw []byte) string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	var parts []string
	var collect func(any)
	collect = func(item any) {
		switch value := item.(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				parts = append(parts, value)
			}
		case []any:
			for _, child := range value {
				collect(child)
			}
		case map[string]any:
			if text, ok := value["text"].(string); ok && strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		}
	}
	collect(value)
	return strings.Join(parts, "\n")
}

// ParseMessages extracts human-authored and assistant text plus selectable
// tool calls/results from the common JSONL dialects. Callers keep their richer
// parser for lifecycle and accounting data.
func ParseMessages(harness string, line []byte) []Message {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	format, ok := FormatFor(harness)
	if !ok {
		return nil
	}
	return classifyMessages(harness, parseDialectMessages(format.MessageDialect, line))
}

func parseDialectMessages(dialect string, line []byte) []Message {
	switch dialect {
	case "claude-jsonl":
		return addRecordOccurrenceTime(parseClaudeMessages(line), ParseTimestamp(line))
	case "codex-rollout":
		return parseCodexMessages(line, nil)
	case "opencode-message":
		return parseOpenCodeMessages(line)
	case "grok-acp":
		return parseGrokMessages(line)
	case "antigravity-stdout", "antigravity-cli-jsonl":
		return parseAntigravityMessages(line)
	case "qwen-code-jsonl":
		return ParseQwenMessages(line)
	default:
		return nil
	}
}

// addRecordOccurrenceTime applies an explicit JSONL record timestamp to the
// messages extracted from that record. Claude and Codex attach time outside
// their message payload; the timestamp describes the containing native record.
func addRecordOccurrenceTime(messages []Message, occurredAt time.Time) []Message {
	if occurredAt.IsZero() {
		return messages
	}
	for index := range messages {
		messages[index].OccurredAt = occurredAt
	}
	return messages
}

// ContainsMessageMarker reports whether a native transcript line for harness
// contains a receipt marker in a parsed conversational message. It ignores
// malformed and unrelated records by inheriting the shared dialect parser's
// semantics; callers must supply a unique marker.
func ContainsMessageMarker(harness, marker string, lines [][]byte) bool {
	if strings.TrimSpace(marker) == "" {
		return false
	}
	for _, line := range lines {
		for _, message := range ParseMessages(harness, line) {
			if strings.Contains(message.Text, marker) {
				return true
			}
		}
	}
	return false
}

// HandoffTranscriptReceipt is derived from records observed in the target's
// own native transcript. Delivery means the user prompt appeared there;
// consumption requires the assistant to emit the same unique marker.
type HandoffTranscriptReceipt struct {
	Delivered bool
	Consumed  bool
}

func InspectHandoffTranscript(harness, marker string, lines [][]byte) HandoffTranscriptReceipt {
	var receipt HandoffTranscriptReceipt
	if strings.TrimSpace(marker) == "" {
		return receipt
	}
	for _, line := range lines {
		for _, message := range ParseMessages(harness, line) {
			if !strings.Contains(message.Text, marker) {
				continue
			}
			switch message.Role {
			case "user":
				receipt.Delivered = true
			case "assistant":
				// The assistant must respond after this marker was delivered in
				// the same target transcript. A coincidental or stale assistant
				// occurrence before delivery is not a consumption receipt.
				if receipt.Delivered {
					receipt.Consumed = true
				}
			}
		}
	}
	return receipt
}

func formatToolMessage(name, kind string, raw json.RawMessage) string {
	label := strings.TrimSpace(name)
	if label == "" {
		label = "tool"
	}
	body := strings.TrimSpace(string(raw))
	if body == "" || body == "null" {
		return "[Tool " + kind + ": " + label + "]"
	}
	var pretty any
	if json.Unmarshal(raw, &pretty) == nil {
		if encoded, err := json.MarshalIndent(pretty, "", "  "); err == nil {
			body = string(encoded)
		}
	}
	return "[Tool " + kind + ": " + label + "]\n" + body
}

// FormatToolEvent renders a tool call/result as portable assistant content for
// conversation stores that preserve only text, keeping the native ID visible.
func FormatToolEvent(name, kind, id string, raw json.RawMessage) string {
	return formatToolMessage(name, kind, raw) + toolCallIDSuffix(id)
}

func parseGrokMessages(line []byte) []Message {
	update, ok := ParseGrokUpdate(line)
	if !ok {
		return nil
	}
	role := ""
	switch update.Kind {
	case "user_message_chunk":
		role = "user"
	case "agent_message_chunk":
		role = "assistant"
	case "tool_call", "tool_call_update":
		if text := GrokToolMessage(update); text != "" {
			return []Message{{Role: "assistant", Text: text, SessionID: update.SessionID}}
		}
	}
	if role == "" || strings.TrimSpace(update.Text) == "" {
		return nil
	}
	return []Message{{Role: role, Text: update.Text, SessionID: update.SessionID}}
}

func parseAntigravityMessages(line []byte) []Message {
	text := strings.TrimSpace(string(line))
	if text == "" {
		return nil
	}
	if !strings.HasPrefix(text, "{") {
		return []Message{{Role: "assistant", Text: text}}
	}
	var payload struct {
		Type           string          `json:"type"`
		Source         string          `json:"source"`
		StepIndex      int64           `json:"step_index"`
		Text           string          `json:"text"`
		Content        string          `json:"content"`
		Message        string          `json:"message"`
		Output         string          `json:"output"`
		SessionID      string          `json:"sessionId"`
		SnakeSessionID string          `json:"session_id"`
		ConversationID string          `json:"conversationId"`
		CreatedAt      json.RawMessage `json:"created_at"`
		ToolCalls      []struct {
			Name string          `json:"name"`
			Args json.RawMessage `json:"args"`
		} `json:"tool_calls"`
	}
	if json.Unmarshal([]byte(text), &payload) != nil {
		if strings.Contains(text, `"step_index"`) || strings.Contains(text, `"created_at"`) {
			return nil
		}
		return []Message{{Role: "assistant", Text: text}}
	}
	if payload.Type != "" {
		return parseAntigravityCLITranscript(payload.Type, payload.Source, payload.StepIndex, payload.Content, payload.ToolCalls, payload.CreatedAt)
	}
	for _, candidate := range []string{payload.Text, payload.Content, payload.Message, payload.Output} {
		if strings.TrimSpace(candidate) != "" {
			sessionID := payload.SessionID
			if sessionID == "" {
				sessionID = payload.SnakeSessionID
			}
			if sessionID == "" {
				sessionID = payload.ConversationID
			}
			return []Message{{Role: "assistant", Text: candidate, SessionID: sessionID}}
		}
	}
	sessionID := payload.SessionID
	if sessionID == "" {
		sessionID = payload.SnakeSessionID
	}
	if sessionID == "" {
		sessionID = payload.ConversationID
	}
	if sessionID != "" {
		return []Message{{SessionID: sessionID}}
	}
	return nil
}

func parseAntigravityCLITranscript(recordType, source string, stepIndex int64, content string, toolCalls []struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}, createdAt json.RawMessage) []Message {
	role := ""
	switch recordType {
	case "USER_INPUT":
		role = "user"
	case "PLANNER_RESPONSE":
		role = "assistant"
	case "GENERIC":
		if source != "MODEL" {
			return nil
		}
		role = "assistant"
	case "RUN_COMMAND", "VIEW_FILE", "GREP_SEARCH", "SEARCH_WEB", "READ_URL_CONTENT", "LIST_DIRECTORY", "ASK_QUESTION":
		role = "assistant"
	default:
		return nil
	}
	occurredAt := ParseTimestampValue(createdAt)
	var messages []Message
	if strings.TrimSpace(content) != "" {
		text := content
		if recordType != "USER_INPUT" && recordType != "PLANNER_RESPONSE" && recordType != "GENERIC" {
			encoded, _ := json.Marshal(content)
			text = FormatToolEvent(recordType, "result", "", encoded)
		}
		messages = append(messages, Message{Role: role, Text: text, OccurredAt: occurredAt, NativeRecordType: recordType, NativeRecordSequence: stepIndex})
	}
	if recordType == "PLANNER_RESPONSE" {
		for _, call := range toolCalls {
			if strings.TrimSpace(call.Name) == "" {
				continue
			}
			messages = append(messages, Message{
				Role: "assistant", Text: FormatToolEvent(call.Name, "call", "", call.Args), OccurredAt: occurredAt,
				NativeRecordType: recordType, NativeRecordSequence: stepIndex,
			})
		}
	}
	return messages
}

func parseOpenCodeMessages(line []byte) []Message {
	var record struct {
		Info struct {
			Role      string `json:"role"`
			SessionID string `json:"sessionID"`
			Time      struct {
				Created json.RawMessage `json:"created"`
			} `json:"time"`
		} `json:"info"`
		Parts []json.RawMessage `json:"parts"`
	}
	if json.Unmarshal(line, &record) != nil || (record.Info.Role != "user" && record.Info.Role != "assistant") {
		return nil
	}
	// OpenCode's archive time.created is an explicit Unix-millisecond
	// timestamp describing the enclosing message record and therefore applies
	// to each searchable part emitted from that record.
	occurredAt := ParseTimestampValue(record.Info.Time.Created)
	var out []Message
	for _, raw := range record.Parts {
		var part struct {
			Type   string          `json:"type"`
			Text   string          `json:"text"`
			Tool   string          `json:"tool"`
			CallID string          `json:"callID"`
			State  json.RawMessage `json:"state"`
			Input  json.RawMessage `json:"input"`
		}
		if json.Unmarshal(raw, &part) != nil {
			continue
		}
		if part.Type == "text" && strings.TrimSpace(part.Text) != "" {
			out = append(out, Message{Role: record.Info.Role, Text: part.Text, SessionID: record.Info.SessionID, OccurredAt: occurredAt})
		} else if part.Type == "tool" {
			payload := part.Input
			if len(payload) == 0 {
				payload = part.State
			}
			out = append(out, Message{Role: "assistant", Text: FormatToolEvent(part.Tool, "call", part.CallID, payload), SessionID: record.Info.SessionID, OccurredAt: occurredAt})
		}
	}
	return out
}

// claudeRecordHints are the native fields Claude Code writes beside a user
// record to say where it came from. They outrank nothing a text recogniser
// matched, but decide every record no recogniser knows.
type claudeRecordHints struct {
	IsMeta           bool   `json:"isMeta"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	IsSidechain      bool   `json:"isSidechain"`
	AgentID          string `json:"agentId"`
	TurnOrigin       string `json:"turnOrigin"`
	Origin           struct {
		Kind         string `json:"kind"`
		From         string `json:"from"`
		Name         string `json:"name"`
		SenderTaskID string `json:"senderTaskId"`
	} `json:"origin"`
}

func (h claudeRecordHints) classify(text string) Classification {
	// A peer record names its sender's agent id natively; the text form
	// only carries a display name, so the native origin goes first.
	if h.Origin.Kind == "peer" {
		name := firstNonEmpty(h.Origin.Name, h.Origin.From)
		class := Classification{Kind: KindMessage, Author: AuthorPeer, AuthorName: name, Label: "peer_message"}
		class.Thread = peerThread(firstNonEmpty(h.Origin.SenderTaskID, h.Origin.From), name)
		return class
	}
	if class, ok := matchClassRule(HarnessClaude, "user", strings.TrimSpace(text)); ok {
		return class
	}
	switch {
	case h.IsCompactSummary:
		return Classification{Kind: KindContext, Author: AuthorHarness, Label: "compaction_summary"}
	case h.Origin.Kind == "task-notification":
		return Classification{Kind: KindNotice, Author: AuthorHarness, Label: "task_notification"}
	case h.Origin.Kind == "auto-continuation":
		return Classification{Kind: KindNotice, Author: AuthorAutomation, Label: "auto_continuation"}
	case h.TurnOrigin == "scheduled":
		return Classification{Kind: KindMessage, Author: AuthorAutomation, Label: "scheduled"}
	case h.IsMeta:
		return Classification{Kind: KindContext, Author: AuthorHarness, Label: "injected"}
	}
	return defaultClassification("user")
}

// thread is the subagent thread a sidechain record belongs to. Claude writes
// subagent transcripts to their own files; the consumer that reads those files
// adds the name and description from the agent's meta file.
func (h claudeRecordHints) thread() ThreadRef {
	if !h.IsSidechain || strings.TrimSpace(h.AgentID) == "" {
		return ThreadRef{}
	}
	return ThreadRef{ID: strings.TrimSpace(h.AgentID), Kind: ThreadSubagent}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseClaudeMessages(line []byte) []Message {
	var entry struct {
		claudeRecordHints
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil || (entry.Type != "user" && entry.Type != "assistant") {
		return nil
	}
	var out []Message
	blocks, ok := ClaudeContentParts(entry.Message.Content)
	if ok {
		for _, block := range blocks {
			if entry.Type == "user" && block.Type == "tool_result" {
				return nil
			}
		}
		out = make([]Message, 0, len(blocks))
		for _, block := range blocks {
			if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
				out = append(out, Message{Role: entry.Type, Text: block.Text})
			} else if entry.Type == "assistant" && block.Type == "tool_use" &&
				strings.TrimSpace(block.ID) != "" && strings.TrimSpace(block.Name) != "" {
				out = append(out, ToolMessage(block.Name, "call", block.ID, block.Input))
			}
		}
	}
	thread := entry.thread()
	for index := range out {
		message := &out[index]
		if message.Role == "user" {
			class := entry.classify(message.Text)
			message.Kind, message.Author, message.AuthorName, message.Label, message.Thread = class.Kind, class.Author, class.AuthorName, class.Label, class.Thread
		}
		// A sidechain record belongs to its subagent's thread whatever its
		// text says: a teammate's brief names the lead, not the thread.
		message.InThread(thread)
	}
	return out
}

// CodexRecord preserves the envelope and item identity for readers that
// reconcile paired event_msg and response_item records in stream order.
type CodexRecord struct {
	Envelope    string
	PayloadType string
	ItemID      string
	Messages    []Message
}

// ParseCodexRecord also exposes the legacy agent_message.message preview.
// Stateless ParseMessages callers cannot reconcile its following mirror.
func ParseCodexRecord(line []byte) CodexRecord {
	var record CodexRecord
	record.Messages = classifyMessages(HarnessCodex, parseCodexMessages(line, &record))
	return record
}

func parseCodexMessages(line []byte, stream *CodexRecord) []Message {
	var record map[string]json.RawMessage
	if json.Unmarshal(line, &record) != nil {
		return nil
	}
	if stream != nil {
		_ = json.Unmarshal(record["type"], &stream.Envelope)
	}
	messages := codexRecordMessages(record, stream)
	if len(messages) == 0 {
		return nil
	}
	return addRecordOccurrenceTime(messages, ParseTimestampValue(record["timestamp"]))
}

func codexRecordMessages(record map[string]json.RawMessage, stream *CodexRecord) []Message {
	var payload struct {
		ID      json.RawMessage `json:"id"`
		Type    string          `json:"type"`
		Text    string          `json:"text"`
		Message string          `json:"message"`
		Role    string          `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Name      string          `json:"name"`
		CallID    string          `json:"call_id"`
		Input     json.RawMessage `json:"input"`
		Arguments json.RawMessage `json:"arguments"`
		Output    json.RawMessage `json:"output"`
	}
	if json.Unmarshal(record["payload"], &payload) == nil {
		if stream != nil {
			stream.PayloadType = payload.Type
			_ = json.Unmarshal(payload.ID, &stream.ItemID)
			if stream.Envelope == "event_msg" && payload.Type == "agent_message" && payload.Text == "" {
				payload.Text = payload.Message
			}
		}
		switch payload.Type {
		case "function_call", "custom_tool_call":
			input := payload.Input
			if len(input) == 0 {
				input = payload.Arguments
			}
			return []Message{ToolMessage(payload.Name, "call", payload.CallID, input)}
		case "function_call_output", "custom_tool_call_output":
			return []Message{ToolMessage(payload.Name, "result", payload.CallID, payload.Output)}
		case "user_message":
			text := payload.Text
			if text == "" {
				text = payload.Message
			}
			if strings.TrimSpace(text) != "" {
				return []Message{{Role: "user", Text: text}}
			}
		case "agent_message", "assistant_message":
			if strings.TrimSpace(payload.Text) != "" {
				return []Message{{Role: "assistant", Text: payload.Text}}
			}
		}
		if payload.Role == "user" || payload.Role == "assistant" {
			var out []Message
			for _, content := range payload.Content {
				// Codex uses input_text for user content and output_text for
				// assistant output. Keep the neutral text form for older logs,
				// but don't surface the opposite role's typed content.
				if payload.Role == "user" && content.Type != "input_text" && content.Type != "text" {
					continue
				}
				if payload.Role == "assistant" && content.Type != "output_text" && content.Type != "text" {
					continue
				}
				if strings.TrimSpace(content.Text) != "" {
					out = append(out, Message{Role: payload.Role, Text: content.Text})
				}
			}
			return out
		}
	}
	var item struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Text    string `json:"text"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(record["item"], &item) == nil {
		role := ""
		if item.Type == "user_message" || item.Role == "user" {
			role = "user"
		}
		if item.Type == "agent_message" || item.Type == "assistant_message" || item.Role == "assistant" {
			role = "assistant"
		}
		if role != "" {
			if strings.TrimSpace(item.Text) != "" {
				return []Message{{Role: role, Text: item.Text}}
			}
			var out []Message
			for _, content := range item.Content {
				if content.Type == "text" && strings.TrimSpace(content.Text) != "" {
					out = append(out, Message{Role: role, Text: content.Text})
				}
			}
			return out
		}
	}
	return nil
}

func toolCallIDSuffix(id string) string {
	if strings.TrimSpace(id) == "" {
		return ""
	}
	return "\nCall ID: " + id
}
