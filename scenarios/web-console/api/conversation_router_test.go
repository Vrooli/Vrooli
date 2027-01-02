package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"web-console/integrations/audiotools"
	"web-console/internal/audioports"
)

type testSummarizer struct {
	out audioports.SummarizeOutput
	err error
}

func (s testSummarizer) Summarize(context.Context, audioports.SummarizeInput) (audioports.SummarizeOutput, error) {
	return s.out, s.err
}

type recordingSummarizer struct {
	calls atomic.Int32
	input chan audioports.SummarizeInput
}

func (s *recordingSummarizer) Summarize(_ context.Context, input audioports.SummarizeInput) (audioports.SummarizeOutput, error) {
	s.calls.Add(1)
	s.input <- input
	return audioports.SummarizeOutput{Text: "A concise reply."}, nil
}

// conversation_router_test.go: post-audio-tools-adoption.
//
// The pre-adoption tests in this file (TestAsyncSummarizeAndNotify_*,
// TestHandleSummarizeEvent_*) exercised a contract that has moved
// entirely into audio-tools: the in-process TTS cache + Ollama-direct
// summarizer + cache-invalidation-on-summarize sequence are all owned
// by the audio-tools scenario now (see scenarios/audio-tools/api/...).
//
// These tests cover web-console's routing boundary: the session must exist,
// and long spoken replies must reach audio-tools under the cached policy.

func TestAppendConversationEvent_MissingSession(t *testing.T) {
	srv := newFakeTestServer()
	result := srv.AppendAssistant(context.Background(), "hello", "", "test")
	if result.Appended {
		t.Error("expected failure for empty session")
	}
	if result.Code != "conversation_target_missing" {
		t.Errorf("expected code conversation_target_missing, got %s", result.Code)
	}
}

func TestAppendConversationEvent_UnknownSession(t *testing.T) {
	srv := newFakeTestServer()
	result := srv.AppendAssistant(context.Background(), "hello", "nonexistent", "test")
	if result.Appended {
		t.Error("expected failure for unknown session")
	}
}

func TestAppendUserConversationEvent_MissingSession(t *testing.T) {
	srv := newFakeTestServer()
	result := srv.AppendUser(context.Background(), "hello", "", "test")
	if result.Appended {
		t.Error("expected failure for empty session")
	}
}

func TestAppendUserConversationEvent_UnknownSession(t *testing.T) {
	srv := newFakeTestServer()
	result := srv.AppendUser(context.Background(), "hello", "nonexistent", "test")
	if result.Appended {
		t.Error("expected failure for unknown session")
	}
}

func TestSummarizeHelpersAndAsyncPaths(t *testing.T) {
	if got := splitIntoSpeechParagraphs(" one \n\n\n two "); len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("paragraphs = %#v", got)
	}
	if splitIntoSpeechParagraphs(" \n\n") != nil {
		t.Fatal("blank summary should produce no paragraphs")
	}
	for _, err := range []error{audiotools.ErrTimeout, audiotools.ErrUnavailable, audiotools.ErrFailedPrecondition, errors.New("detail")} {
		if got := summarizeErrorMessage(err); got == "" {
			t.Fatalf("empty summary error for %v", err)
		}
	}
	if summarizeErrorMessage(nil) != "" {
		t.Fatal("nil summary error was not empty")
	}

	if result := conversationAppendFailure("code", "reason", "source", "session"); result.Appended || result.Code != "code" {
		t.Fatalf("failure result = %#v", result)
	}
}

func TestAppendAssistantAutoSummarizesSpokenReplyAtThreshold(t *testing.T) {
	srv := newFakeTestServer()
	sess, err := srv.sessions.Create(context.Background(), "", 80, 24, "", nil)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	t.Cleanup(func() { _ = srv.sessions.Delete(context.Background(), sess.ID) })

	summarizer := &recordingSummarizer{input: make(chan audioports.SummarizeInput, 1)}
	srv.summarizer = summarizer
	text := "This assistant response is exactly at the trigger threshold."
	srv.SetSummarizeAutoPolicy(SummarizeAutoPolicy{Enabled: true, CharThreshold: len(text), Level: "moderate", TimeoutSeconds: 2})
	result := srv.AppendAssistant(context.Background(), text, sess.ID, "codex")
	if !result.Appended {
		t.Fatalf("append assistant reply: %+v", result)
	}

	select {
	case input := <-summarizer.input:
		if input.Text != text || input.Level != "moderate" || input.TimeoutSeconds != 2 {
			t.Fatalf("summarizer input = %+v", input)
		}
	case <-time.After(time.Second):
		t.Fatal("spoken assistant reply at threshold did not trigger summarization")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if event, ok := srv.conversations.GetEvent(context.Background(), sess.ID, result.EventID); ok && event.Summarized {
			if len(event.SpeechParagraphs) != 1 || event.SpeechParagraphs[0] != "A concise reply." {
				t.Fatalf("updated speech paragraphs = %#v", event.SpeechParagraphs)
			}
			if got := summarizer.calls.Load(); got != 1 {
				t.Fatalf("summarizer calls = %d, want exactly one", got)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("summarized event update was not persisted")
}

func TestAppendAssistantAutoSummarizePolicySkipsShortOrDisabledReplies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy SummarizeAutoPolicy
		text   string
	}{
		{name: "below threshold", policy: SummarizeAutoPolicy{Enabled: true, CharThreshold: 20}, text: "short reply"},
		{name: "disabled", policy: SummarizeAutoPolicy{Enabled: false, CharThreshold: 1}, text: "long enough assistant reply"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeTestServer()
			sess, err := srv.sessions.Create(context.Background(), "", 80, 24, "", nil)
			if err != nil {
				t.Fatalf("create session: %v", err)
			}
			t.Cleanup(func() { _ = srv.sessions.Delete(context.Background(), sess.ID) })
			summarizer := &recordingSummarizer{input: make(chan audioports.SummarizeInput, 1)}
			srv.summarizer = summarizer
			srv.SetSummarizeAutoPolicy(tc.policy)
			srv.AppendAssistant(context.Background(), tc.text, sess.ID, "codex")
			time.Sleep(20 * time.Millisecond)
			if got := summarizer.calls.Load(); got != 0 {
				t.Fatalf("summarizer calls = %d, want 0", got)
			}
		})
	}
}
