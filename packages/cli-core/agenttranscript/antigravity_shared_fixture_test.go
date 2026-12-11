package agenttranscript

import (
	"bufio"
	"os"
	"path/filepath"
	"testing"
)

func TestAntigravitySharedConsumerFixtureUsesNativeDialect(t *testing.T) {
	file, err := os.Open(filepath.Join("testdata", "antigravity-shared-consumer.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	var messages []Message
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		messages = append(messages, ParseMessages("antigravity", scanner.Bytes())...)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 {
		t.Fatalf("shared Antigravity fixture decoded to %d messages, want user, assistant, generic assistant, and tool result", len(messages))
	}
	for i, message := range messages {
		if message.Text == "" || message.OccurredAt.IsZero() {
			t.Fatalf("message %d lacks shared codec text or source time: %+v", i, message)
		}
	}
	if messages[3].Role != "assistant" || messages[3].Text != "antigravity-generic-record-482 sanitized generic response" || messages[3].OccurredAt.UTC().Format("15:04:05Z") != "10:00:03Z" || messages[3].NativeRecordType != "GENERIC" || messages[3].NativeRecordSequence != 4 {
		t.Fatalf("shared generic Antigravity record = %+v", messages[3])
	}
}
