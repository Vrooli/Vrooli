package agenttranscript

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// MessageKind says what a transcript row is. Only KindMessage, KindAttachment
// and KindNotice are conversation; the rest is the work between turns.
type MessageKind string

const (
	// KindMessage is natural-language text one participant wrote to another.
	KindMessage MessageKind = "message"
	// KindAttachment is content the human attached to a message (an image).
	KindAttachment MessageKind = "attachment"
	// KindNotice is a short lifecycle fact worth one quiet line: an
	// interruption, a usage-limit reset, a slash command, a finished subagent.
	KindNotice MessageKind = "notice"
	// KindContext is material a harness or program injected for the model
	// (instructions, environment, skills, compaction summaries).
	KindContext MessageKind = "context"
	// KindToolCall and KindToolResult are the agent's tool use.
	KindToolCall   MessageKind = "tool_call"
	KindToolResult MessageKind = "tool_result"
	// KindReasoning is model reasoning a harness exposes as text.
	KindReasoning MessageKind = "reasoning"
)

// IsConversation reports whether rows of this kind belong in the conversation
// itself rather than in the work collapsed between turns.
func (k MessageKind) IsConversation() bool {
	return k == "" || k == KindMessage || k == KindAttachment || k == KindNotice
}

// MessageAuthor is who actually wrote a row's text, independent of the
// channel (role) a harness delivered it on.
type MessageAuthor string

const (
	AuthorHuman      MessageAuthor = "human"
	AuthorAgent      MessageAuthor = "agent"
	AuthorHarness    MessageAuthor = "harness"
	AuthorAutomation MessageAuthor = "automation"
	// AuthorPeer is another agent: a teammate, a parent agent briefing a
	// subagent, or a subagent reporting back.
	AuthorPeer MessageAuthor = "peer"
)

// ThreadKind distinguishes the agents whose traffic forms a thread.
type ThreadKind string

const (
	ThreadSubagent ThreadKind = "subagent"
	ThreadTeammate ThreadKind = "teammate"
	ThreadReview   ThreadKind = "review"
)

// ThreadRef identifies the agent thread a row belongs to. The zero value is
// the session's own (main) thread.
type ThreadRef struct {
	// ID is the harness-native thread or agent id when one exists.
	ID string
	// Name is the agent's display name (a nickname or teammate name).
	Name string
	// Description is what the agent was asked to do, or its agent path.
	Description string
	ParentID    string
	Kind        ThreadKind
}

// Key is the stable thread identity stored with each row: the native agent id
// when the harness gives one (so a teammate's own transcript and the messages
// its lead receives from it share a thread), otherwise the agent's name.
func (t ThreadRef) Key() string {
	if id := strings.TrimSpace(t.ID); id != "" {
		return id
	}
	if name := strings.TrimSpace(t.Name); name != "" {
		return "teammate:" + name
	}
	return ""
}

// IsZero reports whether the ref names the main thread.
func (t ThreadRef) IsZero() bool { return t.Key() == "" }

// Classification is the structured answer to "what is this row and who wrote
// it", carried on Message and persisted by consumers.
type Classification struct {
	Kind       MessageKind
	Author     MessageAuthor
	AuthorName string
	// Label is a short machine label: the tool name for tool rows, the
	// recogniser's reason for injected rows ("interrupted", "skill", ...).
	Label  string
	Thread ThreadRef
}

type classRule struct {
	Harnesses      []string      `json:"harnesses"`
	Role           string        `json:"role"`
	Prefix         string        `json:"prefix"`
	Pattern        string        `json:"pattern"`
	Kind           MessageKind   `json:"kind"`
	Author         MessageAuthor `json:"author"`
	AuthorName     string        `json:"author_name"`
	NamePattern    string        `json:"name_pattern"`
	ThreadFromName bool          `json:"thread_from_name"`
	Label          string        `json:"label"`

	pattern     *regexp.Regexp
	namePattern *regexp.Regexp
}

//go:embed message-classes.json
var messageClassesJSON []byte

var messageClassRules, leadAgentNames = mustLoadClassRules(messageClassesJSON)

func mustLoadClassRules(data []byte) ([]classRule, map[string]bool) {
	var doc struct {
		LeadAgentNames []string    `json:"lead_agent_names"`
		Rules          []classRule `json:"rules"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		panic(fmt.Sprintf("agenttranscript: message-classes.json: %v", err))
	}
	leads := make(map[string]bool, len(doc.LeadAgentNames))
	for _, name := range doc.LeadAgentNames {
		leads[name] = true
	}
	for index := range doc.Rules {
		rule := &doc.Rules[index]
		if (rule.Prefix == "") == (rule.Pattern == "") {
			panic(fmt.Sprintf("agenttranscript: message class rule %d needs exactly one of prefix or pattern", index))
		}
		if rule.Pattern != "" {
			rule.pattern = regexp.MustCompile(rule.Pattern)
		}
		if rule.NamePattern != "" {
			rule.namePattern = regexp.MustCompile(rule.NamePattern)
		}
	}
	return doc.Rules, leads
}

// peerThread is the thread a peer's message is filed under: the sender's own,
// except for a lead, whose messages are this agent's prompts.
func peerThread(id, name string) ThreadRef {
	if leadAgentNames[name] {
		return ThreadRef{}
	}
	return ThreadRef{ID: id, Name: name, Kind: ThreadTeammate}
}

func (r classRule) matches(harness, role, text string) bool {
	if r.Role != "" && r.Role != role {
		return false
	}
	if len(r.Harnesses) > 0 {
		found := false
		for _, candidate := range r.Harnesses {
			if candidate == harness {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if r.pattern != nil {
		return r.pattern.MatchString(text)
	}
	return strings.HasPrefix(text, r.Prefix)
}

// defaultClassification is what an unrecognised row is: the channel's own
// author writing a message.
func defaultClassification(role string) Classification {
	if role == "user" {
		return Classification{Kind: KindMessage, Author: AuthorHuman}
	}
	return Classification{Kind: KindMessage, Author: AuthorAgent}
}

// ClassifyText classifies a row from its text alone. It recognises this
// package's own tool encoding (FormatToolEvent) and the injected shapes in
// message-classes.json; everything else is a message from the channel's
// author. Consumers that only stored text (hooks, older rows) use this; the
// dialect parsers start from native structure and fall back to it.
func ClassifyText(harness, role, text string) Classification {
	trimmed := strings.TrimSpace(text)
	if role == "assistant" {
		if name, kind, ok := ParseToolEventText(trimmed); ok {
			return Classification{Kind: kind, Author: AuthorAgent, Label: name}
		}
	}
	if class, ok := matchClassRule(harness, role, trimmed); ok {
		return class
	}
	return defaultClassification(role)
}

func matchClassRule(harness, role, trimmed string) (Classification, bool) {
	for _, rule := range messageClassRules {
		if !rule.matches(harness, role, trimmed) {
			continue
		}
		class := Classification{Kind: rule.Kind, Author: rule.Author, AuthorName: rule.AuthorName, Label: rule.Label}
		if rule.namePattern != nil {
			if match := rule.namePattern.FindStringSubmatch(trimmed); len(match) > 1 {
				class.AuthorName = strings.TrimSpace(match[1])
			}
		}
		if rule.ThreadFromName && class.AuthorName != "" {
			class.Thread = peerThread("", class.AuthorName)
		}
		return class, true
	}
	return Classification{}, false
}

// ParseToolEventText recognises text produced by FormatToolEvent and returns
// the tool name and kind. It is the decoding half of that encoding, so rows
// stored as text by any consumer can be classified without re-reading the
// native transcript.
func ParseToolEventText(text string) (string, MessageKind, bool) {
	var kind MessageKind
	var rest string
	switch {
	case strings.HasPrefix(text, "[Tool call: "):
		kind, rest = KindToolCall, text[len("[Tool call: "):]
	case strings.HasPrefix(text, "[Tool result: "):
		kind, rest = KindToolResult, text[len("[Tool result: "):]
	default:
		return "", "", false
	}
	end := strings.Index(rest, "]")
	if end < 0 || strings.Contains(rest[:end], "\n") {
		return "", "", false
	}
	return rest[:end], kind, true
}

// Classify fills the message's classification from its text when the parser
// did not set one, and completes the defaults for a classified message.
func (m *Message) classify(harness string) {
	if m.Kind == "" {
		class := ClassifyText(harness, m.Role, m.Text)
		m.Kind, m.Author, m.AuthorName, m.Label = class.Kind, class.Author, class.AuthorName, class.Label
		if m.Thread.IsZero() {
			m.Thread = class.Thread
		}
	}
	if m.Author == "" {
		m.Author = defaultClassification(m.Role).Author
	}
}

// InThread files a message under an agent thread the consumer identified from
// the transcript file (a Codex subagent rollout or a Claude subagent file).
// Inside such a thread the user channel carries the parent agent's brief, not
// the human, so a human-authored message is re-attributed to the peer that
// spawned the thread.
func (m *Message) InThread(thread ThreadRef) {
	if thread.IsZero() {
		return
	}
	m.Thread = thread
	if m.Role == "user" && (m.Author == "" || m.Author == AuthorHuman) {
		m.Author = AuthorPeer
	}
}

// classifyMessages completes the classification of each parsed message.
func classifyMessages(harness string, messages []Message) []Message {
	for index := range messages {
		messages[index].classify(harness)
	}
	return messages
}

// ToolMessage builds the portable assistant row for one tool call or result.
func ToolMessage(name, kind, id string, raw json.RawMessage) Message {
	messageKind := KindToolCall
	if kind == "result" {
		messageKind = KindToolResult
	}
	return Message{Role: "assistant", Text: FormatToolEvent(name, kind, id, raw), Kind: messageKind, Author: AuthorAgent, Label: strings.TrimSpace(name)}
}
