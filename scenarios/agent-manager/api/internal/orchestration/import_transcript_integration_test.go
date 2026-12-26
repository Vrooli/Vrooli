package orchestration_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/codecs"
	runnercore "agent-manager/internal/adapters/runner/core"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/structuredresult"
	"agent-manager/internal/transcriptindex"
	"github.com/google/uuid"
)

type labelExtractor struct {
	label string
	calls int
}

func (e *labelExtractor) Extract(context.Context, structuredresult.ExtractRequest) (structuredresult.ExtractResponse, error) {
	e.calls++
	value, _ := json.Marshal(e.label)
	return structuredresult.ExtractResponse{Candidate: value, Provider: "test"}, nil
}

// failingLabelExtractor stands in for a provider outage.
type failingLabelExtractor struct{ calls int }

func (e *failingLabelExtractor) Extract(context.Context, structuredresult.ExtractRequest) (structuredresult.ExtractResponse, error) {
	e.calls++
	return structuredresult.ExtractResponse{}, errors.New("provider unavailable")
}

// TestImportTranscriptPersistsAgainstSQLite exercises the real repositories,
// not a fake RunRepository. In particular, it proves imported runs satisfy the
// non-null runs.task_id foreign key through the durable synthetic task.
func TestImportTranscriptPersistsAgainstSQLite(t *testing.T) {
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	registry := runner.NewRegistry()
	if err := registry.Register(runnercore.NewRunner(codecs.NewCodexForTest(), nil, nil)); err != nil {
		t.Fatalf("register codex runner: %v", err)
	}
	svc := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs,
		orchestration.WithEvents(eventStore),
		orchestration.WithRunners(registry),
		orchestration.WithRunStateRoot(t.TempDir()),
		orchestration.WithConfig(orchestration.OrchestratorConfig{DefaultTimeout: time.Minute, MaxConcurrentRuns: 1}),
		orchestration.WithInvocationReadModel(repos.InvocationReadModel),
	)
	orchestration.NewTranscriptIndex(svc, repos.TranscriptIndex, transcriptindex.Config{Roots: transcriptindex.RootConfig{Home: t.TempDir()}, RecallMaxBytes: transcriptindex.DefaultRecallMaxBytes})
	path := filepath.Join(t.TempDir(), "codex.jsonl")
	body := "{\"type\":\"thread.started\",\"thread_id\":\"import-test\"}\n{\"type\":\"turn.completed\"}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	request := orchestration.ImportTranscriptRequest{Path: path, RunnerType: domain.RunnerTypeCodex, Label: "sqlite", SourceHarness: "resource:codex/sessions", SourceSessionID: "import-test"}
	run, err := svc.ImportTranscript(context.Background(), request)
	if err != nil {
		t.Fatalf("import transcript against SQLite: %v", err)
	}
	if run.TaskID.String() == "00000000-0000-0000-0000-000000000000" || run.ExecutionMode != domain.ExecutionModeImported {
		t.Fatalf("imported run = %+v", run)
	}
	task, err := svc.GetTask(context.Background(), run.TaskID)
	if err != nil || task.Title != "Imported external transcripts" {
		t.Fatalf("synthetic task = %+v, %v", task, err)
	}
	persisted, err := svc.GetRun(context.Background(), run.ID)
	if err != nil || persisted == nil || persisted.TaskID != run.TaskID {
		t.Fatalf("persisted run = %+v, %v", persisted, err)
	}
	// Durable provenance comes from the file's native format/identity, not the
	// caller's policy-scope hint.
	if persisted.ImportSourceHarness != "codex" || persisted.ImportSourceSessionID != "import-test" || persisted.ImportedAt == nil || persisted.TranscriptPath != path {
		t.Fatalf("import provenance = %+v", persisted)
	}
	friction, err := svc.RuntimeFrictionReport(context.Background(), persisted.CreatedAt.Add(-time.Hour), persisted.CreatedAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("runtime friction including imported run: %v", err)
	}
	if friction.Coverage.ImportedRuns != 1 || !friction.Coverage.ImportedRunsIncluded || friction.Coverage.RunsObserved != 1 || friction.Coverage.UnknownRuns != 1 {
		t.Fatalf("runtime friction did not include imported run: %+v", friction.Coverage)
	}
	before, err := eventStore.Count(context.Background(), run.ID)
	if err != nil || before == 0 {
		t.Fatalf("imported events = %d, %v", before, err)
	}
	again, err := svc.ImportTranscript(context.Background(), request)
	if err != nil {
		t.Fatalf("repeat import: %v", err)
	}
	if again.ID != run.ID {
		t.Fatalf("repeat import created %s, want existing %s", again.ID, run.ID)
	}
	if count, err := eventStore.Count(context.Background(), run.ID); err != nil || count != before {
		t.Fatalf("repeat import re-read the file: events = %d, %v", count, err)
	}
}

func TestReplayRebuildsEvictedRecallFromTheSourceFile(t *testing.T) {
	db, repos, eventStore := testutil.SetupTestDBWithRepos(t)
	registry := runner.NewRegistry()
	if err := registry.Register(runnercore.NewRunner(codecs.NewCodexForTest(), nil, nil)); err != nil {
		t.Fatalf("register codex runner: %v", err)
	}
	svc := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs,
		orchestration.WithEvents(eventStore), orchestration.WithRunners(registry),
		orchestration.WithRunStateRoot(t.TempDir()),
		orchestration.WithConfig(orchestration.OrchestratorConfig{DefaultTimeout: time.Minute, MaxConcurrentRuns: 1}),
		orchestration.WithInvocationReadModel(repos.InvocationReadModel),
	)
	orchestration.NewTranscriptIndex(svc, repos.TranscriptIndex, transcriptindex.Config{Roots: transcriptindex.RootConfig{Home: t.TempDir()}, RecallMaxBytes: transcriptindex.DefaultRecallMaxBytes})
	path := filepath.Join(t.TempDir(), "codex-rehydrate.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"thread.started\",\"thread_id\":\"rehydrate-test\"}\n{\"type\":\"turn.completed\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := orchestration.ImportTranscriptRequest{Path: path, RunnerType: domain.RunnerTypeCodex, SourceHarness: "web-console", SourceSessionID: "rehydrate-test"}
	run, err := svc.ImportTranscript(context.Background(), request)
	if err != nil {
		t.Fatalf("initial import: %v", err)
	}
	if count, err := eventStore.Count(context.Background(), run.ID); err != nil || count == 0 {
		t.Fatalf("initial imported events = %d, %v", count, err)
	}
	if _, err := db.DB.Exec(`DELETE FROM run_events WHERE run_id = ?`, run.ID.String()); err != nil {
		t.Fatalf("evict imported events: %v", err)
	}
	if count, err := eventStore.Count(context.Background(), run.ID); err != nil || count != 0 {
		t.Fatalf("evicted imported events = %d, %v", count, err)
	}
	// An explicit replay is a recall request: the events come back from the
	// source file the indexer read, not from a private copy.
	if _, err := svc.ReplayInvocationFacts(context.Background(), run.ID); err != nil {
		t.Fatalf("replay after eviction: %v", err)
	}
	if count, err := eventStore.Count(context.Background(), run.ID); err != nil || count == 0 {
		t.Fatalf("rebuilt imported events = %d, %v", count, err)
	}
}

func TestImportTranscriptLabelsUseHarnessThenGeneratedPrecedence(t *testing.T) {
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	registry := runner.NewRegistry()
	if err := registry.Register(runnercore.NewRunner(codecs.NewClaudeForTest(), nil, nil)); err != nil {
		t.Fatalf("register claude runner: %v", err)
	}
	if err := registry.Register(runnercore.NewRunner(codecs.NewCodexForTest(), nil, nil)); err != nil {
		t.Fatalf("register codex runner: %v", err)
	}
	extractor := &labelExtractor{label: "Generated Codex Session"}
	svc := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs,
		orchestration.WithEvents(eventStore), orchestration.WithRunners(registry),
		orchestration.WithLabelGenerator(extractor), orchestration.WithRunStateRoot(t.TempDir()),
		orchestration.WithConfig(orchestration.OrchestratorConfig{DefaultTimeout: time.Minute, MaxConcurrentRuns: 1}),
		orchestration.WithInvocationReadModel(repos.InvocationReadModel),
	)
	orchestration.NewTranscriptIndex(svc, repos.TranscriptIndex, transcriptindex.Config{Roots: transcriptindex.RootConfig{Home: t.TempDir()}, RecallMaxBytes: transcriptindex.DefaultRecallMaxBytes})

	claudePath := filepath.Join(t.TempDir(), "claude.jsonl")
	if err := os.WriteFile(claudePath, []byte("{\"type\":\"ai-title\",\"aiTitle\":\"Known Claude title\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	claudeRun, err := svc.ImportTranscript(context.Background(), orchestration.ImportTranscriptRequest{Path: claudePath, RunnerType: domain.RunnerTypeClaudeCode, SourceHarness: "claude", SourceSessionID: "claude-title"})
	if err != nil {
		t.Fatalf("import claude transcript: %v", err)
	}
	if claudeRun.Label != "Known Claude title" || claudeRun.LabelSource != domain.RunLabelSourceHarness {
		t.Fatalf("claude label=(%q,%q)", claudeRun.Label, claudeRun.LabelSource)
	}
	persistedClaude, err := svc.GetRun(context.Background(), claudeRun.ID)
	if err != nil {
		t.Fatalf("get claude run: %v", err)
	}
	if persistedClaude.Label != claudeRun.Label || persistedClaude.LabelSource != claudeRun.LabelSource {
		t.Fatalf("persisted claude label=(%q,%q)", persistedClaude.Label, persistedClaude.LabelSource)
	}

	codexPath := filepath.Join(t.TempDir(), "codex.jsonl")
	if err := os.WriteFile(codexPath, []byte("{\"type\":\"thread.started\",\"thread_id\":\"codex-title\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"I will fix the flaky import test.\"}}\n{\"type\":\"turn.completed\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	codexRun, err := svc.ImportTranscript(context.Background(), orchestration.ImportTranscriptRequest{Path: codexPath, RunnerType: domain.RunnerTypeCodex, SourceHarness: "codex", SourceSessionID: "codex-title"})
	if err != nil {
		t.Fatalf("import codex transcript: %v", err)
	}
	if codexRun.Label != "Generated Codex Session" || codexRun.LabelSource != domain.RunLabelSourceGenerated {
		t.Fatalf("codex label=(%q,%q)", codexRun.Label, codexRun.LabelSource)
	}
	if extractor.calls != 1 {
		t.Fatalf("label generator calls=%d want 1", extractor.calls)
	}
	runs, err := svc.ListRuns(context.Background(), orchestration.RunListOptions{ListOptions: orchestration.ListOptions{Limit: 10}})
	if err != nil {
		t.Fatalf("list labeled runs: %v", err)
	}
	seenLabels := map[string]bool{}
	for _, item := range runs {
		seenLabels[item.Label] = true
	}
	if !seenLabels["Known Claude title"] || !seenLabels["Generated Codex Session"] {
		t.Fatalf("list labels=%v", seenLabels)
	}
}

// A transcript that nothing names must be labelled `placeholder`, never
// `generated`. Consumers filter on `generated` expecting provider-written prose
// about the work; a deterministic session identifier is not that, and marking
// it generated makes the label's own provenance untrue.
func TestImportTranscriptLabelsUsePlaceholderWhenNothingNamesTheWork(t *testing.T) {
	for _, tc := range []struct {
		name      string
		generator structuredresult.Extractor
	}{
		{name: "no generator configured", generator: nil},
		{name: "generator outage", generator: &failingLabelExtractor{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repos, eventStore, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			registry := runner.NewRegistry()
			if err := registry.Register(runnercore.NewRunner(codecs.NewCodexForTest(), nil, nil)); err != nil {
				t.Fatalf("register codex runner: %v", err)
			}
			options := []orchestration.Option{
				orchestration.WithEvents(eventStore), orchestration.WithRunners(registry),
				orchestration.WithRunStateRoot(t.TempDir()),
				orchestration.WithConfig(orchestration.OrchestratorConfig{DefaultTimeout: time.Minute, MaxConcurrentRuns: 1}),
				orchestration.WithInvocationReadModel(repos.InvocationReadModel),
			}
			if tc.generator != nil {
				options = append(options, orchestration.WithLabelGenerator(tc.generator))
			}
			svc := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs, options...)
			orchestration.NewTranscriptIndex(svc, repos.TranscriptIndex, transcriptindex.Config{Roots: transcriptindex.RootConfig{Home: t.TempDir()}, RecallMaxBytes: transcriptindex.DefaultRecallMaxBytes})

			path := filepath.Join(t.TempDir(), "codex.jsonl")
			if err := os.WriteFile(path, []byte("{\"type\":\"thread.started\",\"thread_id\":\"anon-session\"}\n{\"type\":\"turn.completed\"}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			run, err := svc.ImportTranscript(context.Background(), orchestration.ImportTranscriptRequest{
				Path: path, RunnerType: domain.RunnerTypeCodex, SourceHarness: "codex", SourceSessionID: "anon-session",
			})
			if err != nil {
				t.Fatalf("import transcript: %v", err)
			}
			if run.LabelSource != domain.RunLabelSourcePlaceholder {
				t.Fatalf("label source = %q, want placeholder (label %q)", run.LabelSource, run.Label)
			}
			if !strings.Contains(run.Label, "anon-session") {
				t.Fatalf("placeholder label %q should identify the session", run.Label)
			}
			persisted, err := svc.GetRun(context.Background(), run.ID)
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if persisted.LabelSource != domain.RunLabelSourcePlaceholder {
				t.Fatalf("persisted label source = %q, want placeholder", persisted.LabelSource)
			}
		})
	}
}

// The transcript index owns imported usage after its optional recall expires.
func TestImportedCodexAccountingSurvivesRecallEviction(t *testing.T) {
	db, repos, eventStore := testutil.SetupTestDBWithRepos(t)
	registry := runner.NewRegistry()
	if err := registry.Register(runnercore.NewRunner(codecs.NewCodexForTest(), nil, nil)); err != nil {
		t.Fatal(err)
	}
	svc := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs,
		orchestration.WithEvents(eventStore),
		orchestration.WithRunners(registry),
		orchestration.WithRunStateRoot(t.TempDir()),
		orchestration.WithInvocationReadModel(repos.InvocationReadModel),
	)
	orchestration.NewTranscriptIndex(svc, repos.TranscriptIndex, transcriptindex.Config{
		Roots: transcriptindex.RootConfig{Home: t.TempDir()}, RecallMaxBytes: transcriptindex.DefaultRecallMaxBytes,
	})

	for _, complete := range []bool{true, false} {
		name := "completed"
		if !complete {
			name = "unclosed"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "codex.jsonl")
			body := strings.Join([]string{
				`{"timestamp":"2026-01-01T12:00:00Z","type":"session_meta","payload":{"id":"` + name + `"}}`,
				`{"timestamp":"2026-01-01T12:00:01Z","type":"event_msg","payload":{"type":"task_started"}}`,
				`{"timestamp":"2026-01-01T12:00:02Z","type":"turn_context","payload":{"model":"gpt-6-luna"}}`,
				`{"timestamp":"2026-01-01T12:00:03Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":200,"cached_input_tokens":150,"output_tokens":20}}}}`,
				"",
			}, "\n")
			if complete {
				body += `{"timestamp":"2026-01-01T12:00:04Z","type":"event_msg","payload":{"type":"task_complete"}}` + "\n"
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			// An idle import is settled by Agent Manager even if Codex never
			// closed its last turn.
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
			run, err := svc.ImportTranscript(t.Context(), orchestration.ImportTranscriptRequest{
				Path: path, RunnerType: domain.RunnerTypeCodex, SourceHarness: "web-console", SourceSessionID: name,
			})
			if err != nil {
				t.Fatal(err)
			}

			if count, err := eventStore.Count(t.Context(), run.ID); err != nil || count == 0 {
				t.Fatalf("initial recall events = %d, %v", count, err)
			}
			if _, err := db.DB.ExecContext(t.Context(), `DELETE FROM run_events WHERE run_id = ?`, run.ID.String()); err != nil {
				t.Fatal(err)
			}
			// The read must use the durable index. The native file cannot
			// silently recreate the missing optional events.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}

			account, err := svc.RunAccounting(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !account.Terminal || account.TokensKnown != complete || account.ChargeMeasured ||
				account.Tokens != 220 || account.CacheReadTokens != 150 || account.NonCacheTokens != 70 {
				t.Fatalf("usage after recall eviction = %+v", account)
			}
			_, batch, err := svc.RunAccountingBatch(t.Context(), []uuid.UUID{run.ID})
			if err != nil {
				t.Fatal(err)
			}
			if got := batch[run.ID]; got.Tokens != account.Tokens || got.TokensKnown != account.TokensKnown ||
				got.CacheReadTokens != account.CacheReadTokens || got.NonCacheTokens != account.NonCacheTokens || got.ChargeMeasured {
				t.Fatalf("batch accounting differs: single=%+v batch=%+v", account, got)
			}
			report, err := svc.BuildRunReport(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if report.Tokens != account.Tokens || len(report.Events) != 0 {
				t.Fatalf("report tokens=%d event counts=%v, want indexed tokens=%d and empty recall", report.Tokens, report.Events, account.Tokens)
			}
			if report.RequestedModel != "" || report.ActualModel != "" || len(report.UsageModelObservations) != 1 ||
				report.UsageModelObservations[0].Model != "gpt-6-luna" || report.UsageModelObservations[0].UsageReports == 0 {
				t.Fatalf("report model evidence = run requested=%q actual=%q usage=%+v", report.RequestedModel, report.ActualModel, report.UsageModelObservations)
			}
		})
	}
}
