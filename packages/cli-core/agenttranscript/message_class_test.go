package agenttranscript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The cases below are real rows: live-rows.jsonl holds text captured by Web
// Console (truncated to the first 700 characters), claude-native.jsonl holds
// real Claude Code transcript records with long content shortened, and
// codex-session-meta.jsonl holds real Codex session_meta records with the
// base instructions removed.

func readJSONLines(t *testing.T, name string, visit func(line []byte)) {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", "message-classes", name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<24)
	for scanner.Scan() {
		visit(scanner.Bytes())
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestClassifyTextOverCapturedRows(t *testing.T) {
	count := 0
	readJSONLines(t, "live-rows.jsonl", func(line []byte) {
		var row struct {
			Source     string  `json:"source"`
			Harness    string  `json:"harness"`
			Role       string  `json:"role"`
			Text       string  `json:"text"`
			Kind       string  `json:"kind"`
			Author     string  `json:"author"`
			AuthorName *string `json:"author_name"`
			Label      *string `json:"label"`
			Thread     *string `json:"thread"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		count++
		got := ClassifyText(row.Harness, row.Role, row.Text)
		name := row.Source + " " + row.Role + " " + truncateForName(row.Text)
		if string(got.Kind) != row.Kind || string(got.Author) != row.Author {
			t.Errorf("%s: got %s/%s, want %s/%s", name, got.Kind, got.Author, row.Kind, row.Author)
		}
		if row.Label != nil && got.Label != *row.Label {
			t.Errorf("%s: label %q, want %q", name, got.Label, *row.Label)
		}
		if row.AuthorName != nil && got.AuthorName != *row.AuthorName {
			t.Errorf("%s: author name %q, want %q", name, got.AuthorName, *row.AuthorName)
		}
		if row.Thread != nil && got.Thread.Key() != *row.Thread {
			t.Errorf("%s: thread %q, want %q", name, got.Thread.Key(), *row.Thread)
		}
		if got.Label == "peer_message" && row.AuthorName == nil && got.AuthorName == "" {
			t.Errorf("%s: a peer message must name its sender", name)
		}
	})
	if count < 30 {
		t.Fatalf("expected the captured corpus, read %d rows", count)
	}
}

func truncateForName(text string) string {
	if len(text) > 40 {
		return text[:40]
	}
	return text
}

func TestParseClaudeNativeRecords(t *testing.T) {
	want := map[string]struct {
		kind       MessageKind
		author     MessageAuthor
		authorName string
		thread     string
	}{
		"peer":              {KindMessage, AuthorPeer, "implementer", "a9be8e23a3fb93fd3"},
		"task-notification": {KindNotice, AuthorHarness, "", ""},
		"auto-continuation": {KindNotice, AuthorAutomation, "", ""},
		"scheduled":         {KindMessage, AuthorAutomation, "", ""},
		"compact":           {KindContext, AuthorHarness, "", ""},
		"meta":              {KindContext, AuthorHarness, "", ""},
		"human":             {KindMessage, AuthorHuman, "", ""},
		"tool_use":          {KindToolCall, AuthorAgent, "", ""},
		// A teammate's brief inside its own sidechain transcript names the
		// lead in its text, but belongs to the teammate's thread.
		"sidechain": {KindMessage, AuthorPeer, "team-lead", "ar1-review-w1-5ead0f610f1c7e12"},
	}
	seen := map[string]bool{}
	readJSONLines(t, "claude-native.jsonl", func(line []byte) {
		var record struct {
			Case string          `json:"case"`
			Line json.RawMessage `json:"line"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		expected, ok := want[record.Case]
		if !ok {
			t.Fatalf("unexpected case %q", record.Case)
		}
		seen[record.Case] = true
		messages := ParseMessages(HarnessClaude, record.Line)
		if len(messages) == 0 {
			t.Fatalf("%s: no messages parsed", record.Case)
		}
		got := messages[0]
		if got.Kind != expected.kind || got.Author != expected.author {
			t.Errorf("%s: got %s/%s, want %s/%s", record.Case, got.Kind, got.Author, expected.kind, expected.author)
		}
		if expected.authorName != "" && got.AuthorName != expected.authorName {
			t.Errorf("%s: author name %q, want %q", record.Case, got.AuthorName, expected.authorName)
		}
		if got.Thread.Key() != expected.thread {
			t.Errorf("%s: thread %q, want %q", record.Case, got.Thread.Key(), expected.thread)
		}
	})
	for name := range want {
		if !seen[name] {
			t.Errorf("case %s missing from testdata", name)
		}
	}
}

func TestCodexSessionMetaThread(t *testing.T) {
	var threads []ThreadRef
	readJSONLines(t, "codex-session-meta.jsonl", func(line []byte) {
		meta, ok := ParseCodexRolloutSessionMeta(line)
		if !ok {
			t.Fatalf("not a session_meta record")
		}
		threads = append(threads, meta.Thread())
	})
	if len(threads) != 3 {
		t.Fatalf("read %d records", len(threads))
	}
	if !threads[0].IsZero() {
		t.Errorf("root rollout must be the main thread, got %+v", threads[0])
	}
	subagent := threads[1]
	if subagent.Kind != ThreadSubagent || subagent.Name != "Hilbert" || subagent.Description != "/root/sc9_owner_fresh2" ||
		subagent.ParentID != "01a20f5e-2bed-7123-ace8-a5d080ac2dbd" || subagent.Key() != "01a217a4-8fcd-7b60-b228-fc99db6fc8d8" {
		t.Errorf("subagent thread = %+v", subagent)
	}
	if review := threads[2]; review.Kind != ThreadReview || review.Key() != "auto-review" {
		t.Errorf("guardian review thread = %+v", review)
	}
}

func TestParseMessagesClassifiesToolRows(t *testing.T) {
	call := ParseMessages(HarnessCodex, []byte(`{"timestamp":"2026-11-26T11:36:31.000Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"call_1","input":"ls"}}`))
	result := ParseMessages(HarnessCodex, []byte(`{"timestamp":"2026-11-26T11:36:32.000Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_1","output":"ok"}}`))
	if len(call) != 1 || call[0].Kind != KindToolCall || call[0].Label != "exec" {
		t.Fatalf("call = %+v", call)
	}
	if len(result) != 1 || result[0].Kind != KindToolResult {
		t.Fatalf("result = %+v", result)
	}
	if name, kind, ok := ParseToolEventText(call[0].Text); !ok || name != "exec" || kind != KindToolCall {
		t.Fatalf("FormatToolEvent output must decode, got %q %q %v", name, kind, ok)
	}
}

func TestInThreadReattributesTheBrief(t *testing.T) {
	message := Message{Role: "user", Text: "Read the brief and report back.", Kind: KindMessage, Author: AuthorHuman}
	message.InThread(ThreadRef{ID: "01a217a4", Kind: ThreadSubagent})
	if message.Author != AuthorPeer || message.Thread.Key() != "01a217a4" {
		t.Fatalf("got %+v", message)
	}
	reply := Message{Role: "assistant", Text: "Done.", Kind: KindMessage, Author: AuthorAgent}
	reply.InThread(ThreadRef{ID: "01a217a4", Kind: ThreadSubagent})
	if reply.Author != AuthorAgent {
		t.Fatalf("a subagent's own reply stays the agent's, got %+v", reply)
	}
}
