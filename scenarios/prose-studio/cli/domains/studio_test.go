package domains

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestStudioEndpointRoutes(t *testing.T) {
	tests := []struct{ verb, id, method, path string }{
		{"voices", "", "GET", "/studio/voices"}, {"facts", "", "GET", "/jobs/facts"}, {"openings", "", "GET", "/jobs/openings"}, {"write", "", "POST", "/studio/write"},
		{"preview", "", "POST", "/studio/write"},
		{"save", "", "POST", "/studio/save"},
		{"situations-list", "", "GET", "/studio/situations"},
		{"situations-upsert", "", "PUT", "/studio/situations"},
		{"history", "", "GET", "/studio/runs"},
		{"status", "run-123", "GET", "/studio/runs/run-123"},
		{"handoff", "abc", "GET", "/studio/runs/abc/handoff"},
		{"recover", "abc", "POST", "/studio/runs/abc/recover"},
	}
	for _, tt := range tests {
		t.Run(tt.verb, func(t *testing.T) {
			method, path := studioEndpoint(tt.verb, tt.id)
			if method != tt.method || path != tt.path {
				t.Fatalf("route = %s %s, want %s %s", method, path, tt.method, tt.path)
			}
		})
	}
}

func TestStudioHelpIncludesSupportedOperations(t *testing.T) {
	var output bytes.Buffer
	printStudioHelp(&output)
	for _, command := range []string{"handoff", "recover", "--retry-remaining", "status", "history", "preview", "save", "situations list", "situations upsert", "--request-json", "--json", "--browser-source", "--source-url", "--research-query"} {
		if !bytes.Contains(output.Bytes(), []byte(command)) {
			t.Errorf("help does not mention %q", command)
		}
	}
}

func TestResearchFlagConflicts(t *testing.T) {
	for _, args := range [][]string{{"Brief", "--voice", "my-style", "--research"}, {"Brief", "--browser-source", "{}"}, {"Brief", "--local-only", "--source-url", "https://example.org"}, {"Brief", "--research-query", "public topic", "--source-url", "https://example.org"}} {
		if err := runStudioCommand(nil, args); err == nil {
			t.Fatal("incompatible research options accepted")
		}
	}
}

func TestRequestJSONRejectsIgnoredWritingInputs(t *testing.T) {
	for _, args := range [][]string{
		{"preview", "--request-json", `{ "message": "brief" }`, "--local-only"},
		{"--request-json", `{ "message": "brief" }`, "--local-only=false"},
		{"--request-json", `{ "message": "brief" }`, "--situation", "marketing"},
		{"--request-json", `{ "message": "brief" }`, "--count", "1"},
		{"different brief", "--request-json", `{ "message": "brief" }`},
		{"save", "--request-json", `{ "draft": "copy" }`, "--draft", "other copy"},
	} {
		if err := runStudioCommand(nil, args); err == nil || !strings.Contains(err.Error(), "--request-json") {
			t.Fatalf("args %q: expected request-json conflict, got %v", args, err)
		}
	}
}

func TestWaitForWriting(t *testing.T) {
	start := []byte(`{"id":"abc","status":"queued"}`)
	done := []byte(`{"id":"abc","status":"done","drafts":["Ready"]}`)
	reads := 0
	read := func(path string) ([]byte, error) {
		reads++
		if path != "/studio/runs/abc" {
			t.Fatal(path)
		}
		return done, nil
	}
	result, err := waitForWriting(start, 10*time.Second, read)
	if err != nil || reads != 1 || !bytes.Equal(result, done) {
		t.Fatalf("result=%s reads=%d err=%v", result, reads, err)
	}
	_, err = waitForWriting(start, time.Nanosecond, read)
	if err == nil || !strings.Contains(err.Error(), "status abc --wait") || reads != 1 {
		t.Fatalf("resume=%v reads=%d", err, reads)
	}
}

func TestRecoveryDoesNotAcceptWritingOverrides(t *testing.T) {
	for _, args := range [][]string{{"recover", "abc"}, {"recover", "abc", "--message", "replace"}, {"handoff", "abc", "--request-json", "{}"}, {"handoff", ".."}, {"recover", "abc", "--research"}, {"handoff", "abc", "--retry-remaining"}} {
		if err := runStudioCommand(nil, args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestRevisionRefusesUnavailableSourceAndOverrides(t *testing.T) {
	for _, args := range [][]string{{"shorten", "--passage", "x"}, {"shorten", "--passage", "", "--revision-of", "old"}, {"save", "--revision-of", "old", "--passage", "x", "--draft", "abc"}, {"shorten", "--revision-of", ""}, {"shorten", "--version", "2"}, {"shorten", "--revision-of", "old", "--research"}, {"shorten", "--revision-of", "old", "--fact", "replacement"}, {"shorten", "--revision-of", "old", "--version", "0"}, {"preview", "--revision-of", "old", "--message", "brief"}} {
		if err := runStudioCommand(nil, args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestModelInfoViewsExcludeUnrelatedContent(t *testing.T) {
	var out bytes.Buffer
	for _, machine := range []bool{true, false} {
		out.Reset()
		if err := showReceipt([]byte(`{"id":"r","requestedRole":"write.default","drafts":["private"],"steps":[{"name":"draft","model":"actual","provider":"local","inputTokens":21,"outputTokens":12}]}`), machine, &out); err != nil || !strings.Contains(out.String(), "actual") || strings.Contains(out.String(), "private") {
			t.Fatalf("%s %v", out.String(), err)
		}
		out.Reset()
		if err := showModels([]byte(`{"datasets":["private"],"roles":[{"id":"write.default","local":[{"model":"candidate","status":"available"}]}]}`), machine, &out); err != nil || !strings.Contains(out.String(), "candidate") || strings.Contains(out.String(), "private") {
			t.Fatalf("%s %v", out.String(), err)
		}
	}
	if err := showReceipt([]byte(`{"drafts":["private"]}`), true, &out); err == nil {
		t.Fatal("full run accepted as receipt")
	}
}
