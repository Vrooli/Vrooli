package orchestration

import (
	"os"
	"path/filepath"
	"testing"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner/codecs"
	"agent-manager/internal/domain"
	"agent-manager/internal/structuredresult"
)

func TestRecoveredOpenCodeSplitFinish(t *testing.T) {
	for _, match := range []bool{true, false} {
		text := `{"type":"text","part":{"type":"text","sessionID":"s","messageID":"m","id":"p","text":"{\"ok\":true}"}}` + "\n"
		message := "m"
		if !match {
			message = "other"
		}
		finish := `{"type":"step_finish","part":{"sessionID":"s","messageID":"` + message + `","reason":"stop"}}` + "\n"
		result := recoverOpenCodeSplit(t, text, finish)
		if !match {
			if result.FinalOutput != "" {
				t.Fatal("unrelated finish selected text")
			}
			continue
		}
		spec := &domain.ResultSpec{Kind: domain.ResultSpecKindJSONSchema, Schema: []byte(`{"type":"object","required":["ok"],"properties":{"ok":{"type":"boolean"}}}`)}
		if got := (structuredresult.Resolver{}).Resolve(t.Context(), spec, result); got.Status != domain.StructuredResultSuccess {
			t.Fatalf("split result unavailable: %+v", got)
		}
	}
}

func TestRecoveredOpenCodeManagerVerdict(t *testing.T) {
	text := `{"type":"text","part":{"sessionID":"s","messageID":"m","text":"Done.\nGOAL-STATUS: achieved"}}` + "\n"
	finish := `{"type":"step_finish","part":{"sessionID":"s","messageID":"m","reason":"stop"}}` + "\n"
	result := recoverOpenCodeSplit(t, text, finish)
	if v, _ := CompletionVerdict(result.FinalOutput); v != GoalAchieved {
		t.Fatalf("recovered verdict: %s", v)
	}
}

func recoverOpenCodeSplit(t *testing.T, text, finish string) *domain.RunResult {
	t.Helper()
	r, repos, store := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
	path := filepath.Join(t.TempDir(), "transcript.ndjson")
	for i, data := range []string{text, text + finish} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		terminal, err := r.drainTranscript(t.Context(), run, path, nil, codecs.NewOpenCodeForTest())
		if err != nil || (terminal != nil) != (i == 1) {
			t.Fatalf("drain %d: %+v %v", i, terminal, err)
		}
	}
	events, err := store.Get(t.Context(), run.ID, event.GetOptions{AfterSequence: -1})
	if err != nil {
		t.Fatal(err)
	}
	result := domain.ResolveRunResult(events, true, 0, "completed")
	if len(result.Candidates) != 1 {
		t.Fatalf("got %d candidates", len(result.Candidates))
	}
	return result
}
