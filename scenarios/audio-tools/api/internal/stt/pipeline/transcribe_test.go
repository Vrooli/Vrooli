package pipeline

import (
	"strings"
	"testing"
)

func TestIsWhisperHallucination(t *testing.T) {
	cases := map[string]bool{
		"thanks for watching":  true,
		"Thanks for watching.": true,
		"THANKS!":              true,
		"(beep)":               true,
		"[BLANK_AUDIO]":        true,
		". . . . . . . . . .":  true,
		".\n .\t .":            true,
		"wait . . .":           false,
		"v1.2.3":               false,
		"C++":                  false,
		"good morning":         false,
		"genuine text here":    false,
		strings.TrimSpace(strings.Repeat("it's no me, ", 44)):                     true,
		strings.TrimSpace(strings.Repeat("it's no me, ", 7) + "then we stopped."): false,
		strings.TrimSpace(strings.Repeat("no, ", 30)):                             false,
		strings.TrimSpace(strings.Repeat("thank you, ", 20)):                      false,
		"I heard the phrase three times: it's no me, it's no me, it's no me.":     false,
	}
	for in, want := range cases {
		if got := IsWhisperHallucination(in); got != want {
			t.Errorf("IsWhisperHallucination(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestLastNWords(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"one two three four", 2, "three four"},
		{"single", 5, "single"},
		{"", 3, ""},
		{"a b c", 0, ""},
		{"a b c d e", 3, "c d e"},
	}
	for _, tc := range cases {
		if got := LastNWords(tc.in, tc.n); got != tc.want {
			t.Errorf("LastNWords(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
}

func TestTruncateForLog(t *testing.T) {
	if got := TruncateForLog("short", 10); got != "short" {
		t.Fatalf("got %q", got)
	}
	if got := TruncateForLog("abcdefghij", 5); got != "abcde…" {
		t.Fatalf("got %q", got)
	}
}

func TestDeduplicateOverlap(t *testing.T) {
	cases := []struct {
		acc, new, want string
	}{
		{"", "hello world", "hello world"},
		{"hello world", "", "hello world"},
		{"hello world", "world today", "hello world today"},
		{"good morning everyone", "everyone please", "good morning everyone please"},
		{"a b c", "d e", "a b c d e"},
	}
	for _, tc := range cases {
		got := DeduplicateOverlap(tc.acc, tc.new)
		if got != tc.want {
			t.Errorf("DeduplicateOverlap(%q, %q) = %q, want %q", tc.acc, tc.new, got, tc.want)
		}
	}
}

func TestDeduplicateOverlapBoundedDoesNotDeleteARepeatedPhrase(t *testing.T) {
	accumulated := "the quick brown fox jumps over the lazy dog and then the team reviews the final checklist"
	newText := "the team reviews the final checklist before the release"

	got := DeduplicateOverlapBounded(accumulated, newText, 5)
	want := accumulated + " " + newText
	if got != want {
		t.Fatalf("bounded overlap deleted a repeated phrase: got %q, want %q", got, want)
	}
}

func TestDeduplicateOverlapBoundedStillRemovesPhysicalOverlap(t *testing.T) {
	got := DeduplicateOverlapBounded("one two three four five", "four five six seven", 2)
	if got != "one two three four five six seven" {
		t.Fatalf("got %q", got)
	}
}

func TestNormalizeTranscriptText(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"whitespace only", " \n\t ", ""},
		{"whisper newlines and leading spaces", " The most varied experience teaches it what are the\n qualities to which it principally owes the fact that it\n still exists,\n", "The most varied experience teaches it what are the qualities to which it principally owes the fact that it still exists,"},
		{"numbered list", " 1. Review.\r\n 2. Ship.", "1. Review.\n2. Ship."},
		{"paragraph with soft wrap", "Hello\n there.\n \nThanks.", "Hello there.\n\nThanks."},
		{"tabs and repeated spaces", "hello\t\tworld  again ", "hello world again"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeTranscriptText(tc.in); got != tc.want {
				t.Fatalf("NormalizeTranscriptText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestResolveWhisperURLDefault(t *testing.T) {
	t.Setenv("AUDIO_WHISPER_URL", "")
	t.Setenv("WC_WHISPER_URL", "")
	got := ResolveWhisperURL()
	if got == "" {
		t.Fatalf("expected non-empty default whisper URL")
	}
	if !strings.HasPrefix(got, "http") {
		t.Fatalf("expected http(s) URL, got %q", got)
	}
}

func TestWhisperLanguageCodeReducesLocaleToISO639Base(t *testing.T) {
	for _, tc := range []struct{ hint, want string }{
		{hint: "en-US", want: "en"},
		{hint: "pt-BR", want: "pt"},
		{hint: "zh-Hant-TW", want: "zh"},
		{hint: "", want: ""},
		{hint: "und", want: ""},
		{hint: "not a locale", want: ""},
	} {
		t.Run(tc.hint, func(t *testing.T) {
			if got := whisperLanguageCode(tc.hint); got != tc.want {
				t.Fatalf("whisperLanguageCode(%q) = %q, want %q", tc.hint, got, tc.want)
			}
		})
	}
}

func TestWhisperRetryAndSuppressionAreSeparate(t *testing.T) {
	loop := strings.Repeat("Big up. ", 30)
	if !NeedsContextRetry(loop) || IsWhisperHallucination(loop) {
		t.Fatal("a two-word loop should request independent decoding without suppressing the original")
	}
	for _, s := range []string{strings.Repeat("No. ", 40), strings.Repeat("Big up. ", 11), strings.Repeat("Big up. ", 12) + strings.Repeat("Other words follow. ", 4)} {
		if NeedsContextRetry(s) {
			t.Fatalf("unexpected retry for %q", s)
		}
	}
}

func TestPromptHistory(t *testing.T) {
	for _, tc := range []struct {
		text  string
		limit int
		want  string
	}{
		{"start Go go go go go go go GO.", 8, ""},
		{"Go go go go go go go", 8, "Go go go go go go go"},
		{"5.4 54 54 54 54 54 54 54", 8, "5.4 54 54 54 54 54 54 54"},
		{"say it say it say it say it", 8, "say it say it say it say it"},
		{"start here", 0, ""},
	} {
		if got := PromptHistory(tc.text, tc.limit); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestRepeatedLetterLoop(t *testing.T) {
	for _, text := range []string{
		strings.Repeat("A", 128),
		strings.Repeat(strings.Repeat("A", 56)+"\n", 31) + "AAAAAAAA",
		strings.Repeat("あ", 128) + "。",
	} {
		if WhisperSuppressionRule(text) != "dominant_repetition" || !NeedsContextRetry(text) || UsableContextRetry(text) || PromptHistory(text, 2) != "" {
			t.Errorf("loop escaped recovery safeguards, bytes=%d", len(text))
		}
	}
	for _, text := range []string{
		strings.Repeat("A", 127), strings.Repeat("0", 200), strings.Repeat("I ", 140),
		strings.Repeat("No. ", 100), "Type " + strings.Repeat("x", 130), strings.Repeat("ha", 128),
	} {
		if IsWhisperHallucination(text) || NeedsContextRetry(text) {
			t.Errorf("ordinary repetition suppressed: %q", text)
		}
	}
}

func TestOverlapPreservesTranscriptStructure(t *testing.T) {
	for _, tc := range []struct{ left, right, want string }{
		{"你好", "世界。", "你好世界。"},
		{"明日、", "東京へ", "明日、東京へ"},
		{"新しい", "メモ", "新しいメモ"},
		{"한국어", "문장", "한국어 문장"},
		{"Tasks\n1. Build", "2. Deploy", "Tasks\n1. Build\n2. Deploy"},
		{"- Call", "- Ship", "- Call\n- Ship"},
		{"Version", "2. Next", "Version 2. Next"},
		{"Tasks\n1. Build", "Build\n2. Deploy\n3. Report", "Tasks\n1. Build\n2. Deploy\n3. Report"},
		{"First section", "section\n\nNext paragraph", "First section\n\nNext paragraph"},
	} {
		if got := DeduplicateOverlapBounded(tc.left, tc.right, 1); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
