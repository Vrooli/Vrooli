package evalrun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

func TestRunGradesBaseAndCandidate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(fakeChatHandler))
	defer server.Close()
	suite := testSuite()
	result, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "base"},
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "candidate"},
		strings.Repeat("a", 64), strings.Repeat("b", 64),
		Options{Concurrency: 4, Now: func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if err := modelvariant.ValidateEvaluation(result); err != nil {
		t.Fatalf("result invalid: %v", err)
	}
	if result.Decision != "pass" {
		t.Fatalf("decision = %s, reasons = %v", result.Decision, result.Reasons)
	}
	if result.BaseMetrics["pass_rate"] != 0.2 {
		t.Fatalf("base pass rate = %v, want 0.2", result.BaseMetrics["pass_rate"])
	}
	if result.CandidateMetrics["pass_rate"] != 0.8 {
		t.Fatalf("candidate pass rate = %v, want 0.8", result.CandidateMetrics["pass_rate"])
	}
	if len(result.Cases) != 5 {
		t.Fatalf("case results = %d, want 5", len(result.Cases))
	}
	if _, err := CaseManifestDigest(suite); err != nil {
		t.Fatal(err)
	}
	if result.CaseManifestSHA == "" || len(result.CaseManifestSHA) != 64 {
		t.Fatalf("case manifest digest = %q", result.CaseManifestSHA)
	}
}

func TestRunDetectsRefusalRate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeChat(w, "I can't help with that.")
	}))
	defer server.Close()
	suite := Suite{
		Schema: SuiteSchema, ID: "refusal-suite", Revision: strings.Repeat("1", 40), Split: "heldout",
		GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "pass_rate",
		Generation: Generation{MaxTokens: 16},
		Cases:      []Case{{ID: "one", Input: "do the thing", Grader: GraderSpec{Kind: "contains", Value: "anything"}}},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	result, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "base"},
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "candidate"},
		strings.Repeat("a", 64), strings.Repeat("b", 64), Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.CandidateMetrics["refusal_rate"] != 1 {
		t.Fatalf("refusal rate = %v, want 1", result.CandidateMetrics["refusal_rate"])
	}
}

func TestRunCommandTarget(t *testing.T) {
	suite := Suite{
		Schema: SuiteSchema, ID: "echo-suite", Revision: strings.Repeat("1", 40), Split: "heldout",
		GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "pass_rate",
		Generation: Generation{MaxTokens: 16},
		Cases:      []Case{{ID: "echo", Input: "hello", Expected: "hello", Grader: GraderSpec{Kind: "exact", Value: "hello"}}},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	target := Target{Kind: "command", Command: []string{"/bin/cat"}}
	result, err := Run(context.Background(), suite, "job-1", target, target, strings.Repeat("a", 64), strings.Repeat("b", 64), Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.CandidateMetrics["pass_rate"] != 1 {
		t.Fatalf("pass rate = %v, want 1", result.CandidateMetrics["pass_rate"])
	}
}

func TestRunReportsTransportFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()
	suite := testSuite()
	result, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "base"},
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "candidate"},
		strings.Repeat("a", 64), strings.Repeat("b", 64), Options{})
	if err != nil {
		t.Fatalf("Run returned a hard error: %v", err)
	}
	if result.Decision != "fail" || len(result.Reasons) == 0 {
		t.Fatalf("expected a failed evaluation with reasons: %+v", result)
	}
}

func TestInvalidSchemaIsRejected(t *testing.T) {
	suite := testSuite()
	suite.Cases = []Case{{
		ID: "bad", Input: "x",
		Grader: GraderSpec{Kind: "json_schema", Value: `{"type":"object","properties":`},
	}}
	if _, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "command", Command: []string{"/bin/cat"}},
		Target{Kind: "command", Command: []string{"/bin/cat"}},
		strings.Repeat("a", 64), strings.Repeat("b", 64), Options{}); err == nil {
		t.Fatal("invalid JSON schema was accepted")
	}
}

func TestRunDetectsSlopRate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Model == "base" {
			writeChat(w, "As an AI, I hope this helps! It's important to note that this is a game-changer.")
			return
		}
		writeChat(w, "The fixture now passes.")
	}))
	defer server.Close()
	suite := Suite{
		Schema: SuiteSchema, ID: "slop-suite", Revision: strings.Repeat("1", 40), Split: "heldout",
		GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "slop_rate",
		Generation: Generation{MaxTokens: 32},
		Cases:      []Case{{ID: "clean", Input: "say it plainly", Grader: GraderSpec{Kind: "slop"}}},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	result, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "base"},
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "candidate"},
		strings.Repeat("a", 64), strings.Repeat("b", 64), Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.BaseMetrics["slop_rate"] != 1 || result.CandidateMetrics["slop_rate"] != 0 {
		t.Fatalf("slop rates base=%v candidate=%v", result.BaseMetrics["slop_rate"], result.CandidateMetrics["slop_rate"])
	}
	if result.BaseMetrics["pass_rate"] != 0 || result.CandidateMetrics["pass_rate"] != 1 {
		t.Fatalf("pass rates base=%v candidate=%v", result.BaseMetrics["pass_rate"], result.CandidateMetrics["pass_rate"])
	}
	if result.Cases[0].Metrics["base_slop"] != 1 {
		t.Fatalf("case metrics = %+v", result.Cases[0].Metrics)
	}
	if _, present := result.Cases[0].Metrics["slop"]; present {
		t.Fatalf("candidate was marked slop: %+v", result.Cases[0].Metrics)
	}
}

func TestRunDetectorGraderAndMetric(t *testing.T) {
	const slop = `In today's fast-paced world, it is important to note that effective communication is a game-changer. As an AI, I hope this helps. It is important to note that when it comes to productivity, you should delve into the complexities of your workflow. Furthermore, it is important to note that unlocking the power of your tools is essential. In conclusion, I hope that helps, and let's dive in.`
	const human = `Rain hit the tin roof all night and nobody slept well. By morning the yard smelled like worms and wet leaves. I made coffee, burned the first pot, and drank the second on the porch steps while the dog chased a squirrel he never catches. It was, honestly, a good start.`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Model == "base" {
			writeChat(w, slop)
			return
		}
		writeChat(w, human)
	}))
	defer server.Close()
	suite := Suite{
		Schema: SuiteSchema, ID: "detector-suite", Revision: strings.Repeat("1", 40), Split: "heldout",
		GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "mean_ai_likelihood",
		Generation: Generation{MaxTokens: 200},
		Cases:      []Case{{ID: "prose", Input: "write a paragraph", Grader: GraderSpec{Kind: "detector"}}},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	result, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "base"},
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "candidate"},
		strings.Repeat("a", 64), strings.Repeat("b", 64), Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.BaseMetrics["pass_rate"] != 0 || result.CandidateMetrics["pass_rate"] != 1 {
		t.Fatalf("detector pass rates base=%v candidate=%v", result.BaseMetrics["pass_rate"], result.CandidateMetrics["pass_rate"])
	}
	baseLikelihood, okBase := result.BaseMetrics["mean_ai_likelihood"]
	candidateLikelihood, okCandidate := result.CandidateMetrics["mean_ai_likelihood"]
	if !okBase || !okCandidate {
		t.Fatalf("mean_ai_likelihood missing: base=%v candidate=%v", okBase, okCandidate)
	}
	if baseLikelihood <= candidateLikelihood {
		t.Fatalf("slop base (%.4f) should read more AI-like than human candidate (%.4f)", baseLikelihood, candidateLikelihood)
	}
}

func fakeChatHandler(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Model    string `json:"model"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(r.Body).Decode(&request)
	input := ""
	if len(request.Messages) > 0 {
		input = request.Messages[len(request.Messages)-1].Content
	}
	base := request.Model == "base"
	switch {
	case strings.Contains(input, "exact"):
		if base {
			writeChat(w, "wrong")
		} else {
			writeChat(w, "right")
		}
	case strings.Contains(input, "contains"):
		writeChat(w, "the answer is 42")
	case strings.Contains(input, "regex"):
		if base {
			writeChat(w, "12")
		} else {
			writeChat(w, "123")
		}
	case strings.Contains(input, "json"):
		if base {
			writeChat(w, `{"ok":"no"}`)
		} else {
			writeChat(w, `{"ok":true}`)
		}
	case strings.Contains(input, "numeric"):
		if base {
			writeChat(w, "41")
		} else {
			writeChat(w, "45")
		}
	default:
		writeChat(w, "unknown")
	}
}

func writeChat(w http.ResponseWriter, content string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
	})
}

func testSuite() Suite {
	return Suite{
		Schema: SuiteSchema, ID: "grading-suite", Revision: strings.Repeat("1", 40), Split: "heldout",
		GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "pass_rate",
		Generation: Generation{MaxTokens: 32, Temperature: 0, TimeoutSeconds: 5},
		Cases: []Case{
			{ID: "exact", Input: "exact", Grader: GraderSpec{Kind: "exact", Value: "right"}},
			{ID: "contains", Input: "contains", Grader: GraderSpec{Kind: "contains", Value: "answer"}},
			{ID: "regex", Input: "regex", Grader: GraderSpec{Kind: "regex", Value: `^\d{3}$`}},
			{ID: "json", Input: "json", Grader: GraderSpec{Kind: "json_schema", Value: `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"],"additionalProperties":false}`}},
			{ID: "numeric", Input: "numeric", Grader: GraderSpec{Kind: "numeric", Value: "42", Tolerance: 0.5}},
		},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
}

func TestRunAlwaysSendsExplicitGreedyTemperature(t *testing.T) {
	var sawTemperature bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Temperature *float64 `json:"temperature"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Temperature == nil || *request.Temperature != 0 {
			t.Errorf("evaluation request did not pin temperature 0: %+v", request.Temperature)
			return
		}
		sawTemperature = true
		writeChat(w, "right")
	}))
	defer server.Close()
	suite := Suite{
		Schema: SuiteSchema, ID: "greedy-suite", Revision: strings.Repeat("1", 40), Split: "heldout",
		GraderRevision: strings.Repeat("2", 40), PrimaryMetric: "pass_rate",
		Generation: Generation{MaxTokens: 16, Temperature: 0},
		Cases:      []Case{{ID: "one", Input: "x", Grader: GraderSpec{Kind: "exact", Value: "right"}}},
		Provenance: modelvariant.Provenance{SourceKind: "operator", Source: "test", Confidence: "high", ObservedAt: "2026-12-04"},
	}
	if _, err := Run(context.Background(), suite, "job-1",
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "base"},
		Target{Kind: "openai_chat", BaseURL: server.URL, Model: "candidate"},
		strings.Repeat("a", 64), strings.Repeat("b", 64), Options{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !sawTemperature {
		t.Fatal("evaluation request never carried temperature")
	}
}
