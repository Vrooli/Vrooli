package benchmarks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func colorFrame(green bool) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	shade := color.RGBA{220, 231, 226, 255}
	if green {
		shade = color.RGBA{31, 157, 85, 255}
	}
	for y := 220; y < 380; y++ {
		for x := 280; x < 520; x++ {
			img.Set(x, y, shade)
		}
	}
	return img
}

func TestTraceAccumulatorKeepsRarePositiveAndBoundsEntries(t *testing.T) {
	trace := &ObservationTrace{ID: "trace-1", Fixture: "reaction-time", Source: "frame"}
	accumulator := newTraceAccumulator(trace, 7)
	for i := 0; i < 120; i++ {
		accumulator.addFrame(colorFrame(false), "waiting", false)
	}
	accumulator.addFrame(colorFrame(true), "ready", true)
	for i := 0; i < 40; i++ {
		accumulator.addFrame(colorFrame(false), "waiting", false)
	}
	result := accumulator.result()
	require.LessOrEqual(t, len(result.Entries), traceMaxEntries)
	require.Equal(t, 161, result.Seen)
	require.Equal(t, result.Seen-len(result.Entries), result.Dropped)
	positive := 0
	previous := 0
	for _, entry := range result.Entries {
		require.Greater(t, entry.Sequence, previous, "entries stay ordered by original observation sequence")
		previous = entry.Sequence
		require.NotEmpty(t, entry.FrameDataURL)
		require.NotEmpty(t, entry.FrameSHA256)
		require.LessOrEqual(t, entry.FrameBytes, traceMaxFrameBytes)
		if entry.Positive {
			positive++
		}
	}
	require.Equal(t, 1, positive, "the single ready frame survives a long negative run")
}

type tracedReactionSession struct {
	oracle *PlaygroundOracle
	token  string
	frames int
}

func (s *tracedReactionSession) Navigate(_ context.Context, address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return err
	}
	s.token = parsed.Query().Get("token")
	s.oracle.ReportState(s.token, PlaygroundState{Phase: "waiting", Sequence: 1})
	return nil
}

func (s *tracedReactionSession) Click(context.Context, float64, float64) error {
	metric := 95.0
	s.oracle.ReportResult(s.token, PlaygroundResult{Metric: &metric, Success: true, Details: map[string]any{"reaction_ms": metric}})
	return nil
}

func (s *tracedReactionSession) Text(context.Context, string) error { return nil }
func (s *tracedReactionSession) Key(context.Context, string) error  { return nil }
func (s *tracedReactionSession) Close(context.Context) error        { return nil }
func (s *tracedReactionSession) Frame(context.Context) (image.Image, error) {
	s.frames++
	if s.frames >= 2 {
		s.oracle.ReportState(s.token, PlaygroundState{Phase: "ready", Sequence: 2})
		return colorFrame(true), nil
	}
	return colorFrame(false), nil
}

type tracedFactory struct{ oracle *PlaygroundOracle }

func (f tracedFactory) Open(context.Context, string) (ScriptedSession, error) {
	return &tracedReactionSession{oracle: f.oracle}, nil
}

func TestScriptedRunnerRecordsTraceAndReplayScoresDetectorOffline(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	reaction, _ := catalog.Benchmark("reaction-time")
	oracle := NewPlaygroundOracle()
	service := NewService(catalog, oracle, tracedFactory{oracle: oracle}, nil)
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: tracedFactory{oracle: oracle}, Traces: service,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := runner.Execute(ctx, TrialSpec{
		ExperimentID: "exp-trace", Benchmark: reaction,
		Controller: ControllerSpec{ID: "frame", Kind: ControllerScriptedBrowser, Options: map[string]any{
			"observation": "frame", "poll_ms": 1, "record_trace": true,
		}},
		Seed: 3, Timeout: 5 * time.Second, Worker: 0,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	traceID, _ := result.Evidence["trace_id"].(string)
	require.NotEmpty(t, traceID)
	require.NoError(t, runner.Close(context.Background()))

	summaries, err := service.ListTraces(context.Background(), "exp-trace", 10)
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	require.Equal(t, traceID, summaries[0].ID)
	require.GreaterOrEqual(t, summaries[0].Entries, 2)
	require.GreaterOrEqual(t, summaries[0].Positive, 1)

	trace, found, err := service.GetTrace(context.Background(), traceID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "reaction-time", trace.Fixture)

	evaluation, err := service.ReplayTrace(context.Background(), traceID, ReplayRequest{})
	require.NoError(t, err)
	require.NotEmpty(t, evaluation.ID)
	require.Equal(t, traceID, evaluation.TraceID)
	require.Len(t, evaluation.Results, 1)
	metrics := evaluation.Results[0]
	require.Equal(t, "green-target", metrics.Detector)
	require.NotNil(t, metrics.Accuracy)
	require.Equal(t, 1.0, *metrics.Accuracy)
	require.GreaterOrEqual(t, metrics.TruePositive, 1)
	require.GreaterOrEqual(t, metrics.TrueNegative, 1)
	require.NotNil(t, metrics.MeanLatencyMS)
	require.NotNil(t, metrics.P95LatencyMS)

	replays, err := service.ListReplays(context.Background(), traceID, 10)
	require.NoError(t, err)
	require.Len(t, replays, 1)
	require.Equal(t, evaluation.ID, replays[0].ID)

	_, err = service.ReplayTrace(context.Background(), traceID, ReplayRequest{Detectors: []string{"brown-mole"}})
	require.Error(t, err, "a detector declared for another fixture fails closed")
}

func TestReplayPersistsAcrossServiceRestartAndRejectsUnknownTrace(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "traces.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	oracle := NewPlaygroundOracle()
	service := NewService(catalog, oracle, nil, db)
	entry := TraceEntry{Sequence: 1, Phase: "ready", Positive: true, FrameBytes: 100}
	trace := ObservationTrace{
		ID: "trace-persisted", ExperimentID: "exp-1", BenchmarkID: "reaction-time",
		ControllerID: "frame", Trial: 1, Fixture: "reaction-time", Source: "frame",
		CreatedAt: time.Now().UTC(), Seen: 1, Entries: []TraceEntry{entry},
	}
	require.NoError(t, service.RecordTrace(context.Background(), trace))

	restarted := NewService(catalog, oracle, nil, db)
	got, found, err := restarted.GetTrace(context.Background(), "trace-persisted")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "exp-1", got.ExperimentID)

	evaluation, err := restarted.ReplayTrace(context.Background(), "trace-persisted", ReplayRequest{})
	require.NoError(t, err)
	require.Equal(t, 0, evaluation.Results[0].Scored, "entries without frames are not silently scored")
	require.Equal(t, 1, evaluation.Results[0].Entries)
	replays, err := restarted.ListReplays(context.Background(), "trace-persisted", 5)
	require.NoError(t, err)
	require.Len(t, replays, 1)

	_, err = restarted.ReplayTrace(context.Background(), "missing", ReplayRequest{})
	require.ErrorIs(t, err, ErrTraceNotFound)
}

func TestTraceOptionFailsClosedOutsideSupportedFixtures(t *testing.T) {
	require.Error(t, validateTraceOption(ControllerSpec{
		Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "oracle", "record_trace": true},
	}, "reaction-time"))
	require.Error(t, validateTraceOption(ControllerSpec{
		Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "record_trace": true},
	}, "aim-trainer"))
	require.NoError(t, validateTraceOption(ControllerSpec{
		Kind: ControllerScriptedBrowser, Options: map[string]any{"record_trace": true},
	}, "snake"))
	require.NoError(t, validateTraceOption(ControllerSpec{
		Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "record_trace": true},
	}, "whack-a-mole"))
	require.NoError(t, validateTraceOption(ControllerSpec{
		Kind: ControllerScriptedBrowser, Options: map[string]any{"record_trace": true},
	}, "2048"))
	require.NoError(t, validateTraceOption(ControllerSpec{
		Kind: ControllerGraphBrowser, Options: map[string]any{"record_trace": true},
	}, "minesweeper"))
	require.Error(t, validateTraceOption(ControllerSpec{
		Kind: ControllerExternalCommand, Options: map[string]any{"record_trace": true},
	}, "2048"))
}

func TestScriptedTurnBasedTraceReplaysHeuristicPolicy(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	game, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	service := NewService(catalog, oracle, nil, nil)
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session}, Traces: service,
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: game,
		Controller: ControllerSpec{ID: "scripted", Kind: ControllerScriptedBrowser, Options: map[string]any{
			"poll_ms": 1, "record_trace": true,
		}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	traceID, _ := result.Evidence["trace_id"].(string)
	require.NotEmpty(t, traceID)
	trace, found, err := service.GetTrace(context.Background(), traceID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "state", trace.Source)
	require.Len(t, trace.Entries, 2)
	require.NotEmpty(t, trace.Entries[0].Action)

	evaluation, err := service.ReplayTrace(context.Background(), traceID, ReplayRequest{})
	require.NoError(t, err)
	require.Empty(t, evaluation.Results)
	require.Len(t, evaluation.Policies, 1)
	policy := evaluation.Policies[0]
	require.Equal(t, "heuristic-2048", policy.Policy)
	require.Equal(t, 2, policy.Scored)
	require.Equal(t, 2, policy.Matched)
	require.Zero(t, policy.Mismatched)
	require.NotNil(t, policy.ActionAgreement)
	require.Equal(t, 1.0, *policy.ActionAgreement)
	require.NotNil(t, policy.MeanLatencyMS)

	_, err = service.ReplayTrace(context.Background(), traceID, ReplayRequest{Detectors: []string{"green-target"}})
	require.Error(t, err, "frame detectors cannot replay a state trace")
	_, err = service.ReplayTrace(context.Background(), traceID, ReplayRequest{Policies: []string{"deduction-minesweeper"}})
	require.ErrorContains(t, err, "fixture")
}

func TestStatePolicyReplayReportsDisagreementAndErrors(t *testing.T) {
	grid := []any{[]any{2.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}}
	parsed, ok := parseGrid2048(grid)
	require.True(t, ok)
	best := strings.ToLower(strings.TrimPrefix(choose2048Move(parsed), "Arrow"))
	require.NotEmpty(t, best)
	wrong := "up"
	if best == "up" {
		wrong = "left"
	}
	trace := ObservationTrace{
		ID: "state-trace", Fixture: "2048", Source: "state", Seen: 3, Entries: []TraceEntry{
			{Sequence: 1, State: map[string]any{"grid": grid}, Action: map[string]any{"action": best}},
			{Sequence: 2, State: map[string]any{"grid": grid}, Action: map[string]any{"action": wrong}},
			{Sequence: 3, State: map[string]any{"grid": "invalid"}, Action: map[string]any{"action": best}},
		},
	}
	evaluation, err := EvaluateReplay(context.Background(), trace, ReplayRequest{})
	require.NoError(t, err)
	require.Len(t, evaluation.Policies, 1)
	result := evaluation.Policies[0]
	require.Equal(t, 3, result.Scored)
	require.Equal(t, 1, result.Matched)
	require.Equal(t, 1, result.Mismatched)
	require.Equal(t, 1, result.Errors)
	require.NotNil(t, result.ActionAgreement)
	require.InDelta(t, 1.0/3.0, *result.ActionAgreement, 1e-9)
	require.Contains(t, result.Predictions[2].Error, "invalid grid")

	_, err = EvaluateReplay(context.Background(), trace, ReplayRequest{Policies: []string{"heuristic-2048"}})
	require.NoError(t, err)
	_, err = EvaluateReplay(context.Background(), trace, ReplayRequest{Policies: []string{"missing-policy"}})
	require.ErrorContains(t, err, "unknown replay policy")
}

func TestGraphTurnBasedTraceReplaysPolicy(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	game, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	service := NewService(catalog, oracle, nil, nil)
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session}, Traces: service,
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark:  game,
		Controller: graphController("heuristic-graph", heuristic2048Graph(), map[string]any{"record_trace": true}),
		Seed:       1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	traceID, _ := result.Evidence["trace_id"].(string)
	require.NotEmpty(t, traceID)
	trace, found, err := service.GetTrace(context.Background(), traceID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "state", trace.Source)
	require.Len(t, trace.Entries, 2)
	evaluation, err := service.ReplayTrace(context.Background(), traceID, ReplayRequest{Policies: []string{"heuristic-2048"}})
	require.NoError(t, err)
	require.Equal(t, 1.0, *evaluation.Policies[0].ActionAgreement)
}

func TestModelTurnBasedTraceRecordsDecisions(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`, `{"action":"right"}`}}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	game, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	service := NewService(catalog, oracle, nil, nil)
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session}, Traces: service,
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: game,
		Controller: ControllerSpec{ID: "model", Kind: ControllerOllamaBrowser, Options: map[string]any{
			"endpoint": server.URL, "model": "test-model", "poll_ms": 1, "record_trace": true,
		}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	traceID, _ := result.Evidence["trace_id"].(string)
	require.NotEmpty(t, traceID)
	trace, found, err := service.GetTrace(context.Background(), traceID)
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, trace.Entries, 2)
	require.Equal(t, "left", trace.Entries[0].Action["action"])
	require.Equal(t, "right", trace.Entries[1].Action["action"])
}

func TestMinesweeperStatePolicyReplaysRecordedDecision(t *testing.T) {
	state := map[string]any{
		"revealed": []any{[]any{0.0, -1.0}, []any{-1.0, -1.0}},
		"flagged":  []any{[]any{false, false}, []any{false, false}},
	}
	policy, err := replayPolicyFor("deduction-minesweeper", "minesweeper")
	require.NoError(t, err)
	action, err := policy.decide(state)
	require.NoError(t, err)
	trace := ObservationTrace{
		ID: "mine-trace", Fixture: "minesweeper", Source: "state", Seen: 1,
		Entries: []TraceEntry{{Sequence: 1, State: state, Action: action}},
	}
	evaluation, err := EvaluateReplay(context.Background(), trace, ReplayRequest{})
	require.NoError(t, err)
	require.Len(t, evaluation.Policies, 1)
	result := evaluation.Policies[0]
	require.Equal(t, "deduction-minesweeper", result.Policy)
	require.Equal(t, 1, result.Matched)
	require.Equal(t, 1.0, *result.ActionAgreement)
}

func TestModelReplayPolicyScoresRecordedStatesWithTokensAndHistory(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`, `{"action":"right"}`}, prompt: 11, eval: 3}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	first := []any{[]any{2.0, 2.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}}
	second := []any{[]any{2.0, 2.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}}
	trace := ObservationTrace{
		ID: "model-replay", Fixture: "2048", Source: "state", Seen: 2,
		Entries: []TraceEntry{
			{Sequence: 1, State: map[string]any{"grid": first}, Action: map[string]any{"action": "left"}},
			{Sequence: 2, State: map[string]any{"grid": second}, Action: map[string]any{"action": "right"}},
		},
	}
	request := ReplayRequest{Model: &ReplayModelPolicy{
		ID: "ollama-guided", Options: map[string]any{
			"endpoint": server.URL, "model": "test-model", "prompt_style": "guided", "history": 1,
		},
	}}
	evaluation, err := EvaluateReplay(context.Background(), trace, request)
	require.NoError(t, err)
	require.Empty(t, evaluation.Results)
	require.Len(t, evaluation.Policies, 1, "a declared model policy runs alone when no named policies are requested")
	result := evaluation.Policies[0]
	require.Equal(t, "ollama-guided", result.Policy)
	require.Equal(t, "ollama", result.Kind)
	require.Equal(t, "test-model", result.Model)
	require.Equal(t, "guided", result.PromptStyle)
	require.Equal(t, 1, result.History)
	require.Equal(t, 2, result.Scored)
	require.Equal(t, 2, result.Matched)
	require.Equal(t, 1.0, *result.ActionAgreement)
	require.Equal(t, 2, result.InferenceCalls)
	require.Equal(t, 22, result.InputTokens)
	require.Equal(t, 6, result.OutputTokens)
	require.NotNil(t, result.MeanLatencyMS)
	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	require.Contains(t, fake.requests[0].Messages[0].Content, "Silently compare")
	require.NotContains(t, fake.requests[0].Messages[1].Content, "Recent actions:")
	require.Contains(t, fake.requests[1].Messages[1].Content, "Recent actions: left")
	fake.mu.Unlock()

	missing := ReplayRequest{Model: &ReplayModelPolicy{Options: map[string]any{
		"endpoint": server.URL, "model": "missing-model",
	}}}
	_, err = EvaluateReplay(context.Background(), trace, missing)
	require.ErrorContains(t, err, "not available")

}

func frameDataURL(t *testing.T, positive bool) string {
	t.Helper()
	var buffer bytes.Buffer
	require.NoError(t, jpeg.Encode(&buffer, colorFrame(positive), &jpeg.Options{Quality: 80}))
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buffer.Bytes())
}

func TestVisionModelReplayScoresFrameTraceOffline(t *testing.T) {
	fake := &fakeOllama{model: "vision-test", actions: []string{`not-json`, `{"positive":true}`, `{"positive":false}`}, prompt: 5, eval: 2}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	trace := ObservationTrace{
		ID: "vision-replay", Fixture: "reaction-time", Source: "frame", Seen: 2,
		Entries: []TraceEntry{
			{Sequence: 1, Phase: "ready", Positive: true, FrameDataURL: frameDataURL(t, true), FrameSHA256: "a"},
			{Sequence: 2, Phase: "waiting", Positive: false, FrameDataURL: frameDataURL(t, false), FrameSHA256: "b"},
		},
	}
	evaluation, err := EvaluateReplay(context.Background(), trace, ReplayRequest{Model: &ReplayModelPolicy{
		ID: "vision-ollama", Options: map[string]any{
			"endpoint": server.URL, "model": "vision-test", "prompt_style": "guided",
			"timeout_ms": 30000, "max_tokens": 32,
		},
	}})
	require.NoError(t, err)
	require.Empty(t, evaluation.Policies)
	require.Len(t, evaluation.Results, 1, "a declared vision model runs alone when no named detectors are requested")
	result := evaluation.Results[0]
	require.Equal(t, "vision-ollama", result.Detector)
	require.Equal(t, "ollama-vision", result.Kind)
	require.Equal(t, "vision-test", result.Model)
	require.Equal(t, "guided", result.PromptStyle)
	require.Equal(t, 2, result.Scored)
	require.Equal(t, 1, result.TruePositive)
	require.Equal(t, 1, result.TrueNegative)
	require.Zero(t, result.FalsePositive)
	require.Zero(t, result.FalseNegative)
	require.Zero(t, result.ModelErrors)
	require.NotNil(t, result.Accuracy)
	require.Equal(t, 1.0, *result.Accuracy)
	require.Equal(t, 3, result.InferenceCalls, "one invalid response retried once before the valid frame")
	require.Equal(t, 15, result.InputTokens)
	require.Equal(t, 6, result.OutputTokens)
	require.NotNil(t, result.MeanLatencyMS)
	fake.mu.Lock()
	require.Len(t, fake.requests, 3)
	require.Len(t, fake.requests[0].Messages[0].Images, 1)
	require.NotContains(t, fake.requests[0].Messages[0].Images[0], "data:image")
	require.Contains(t, fake.requests[0].Messages[0].Content, "Inspect the relevant region")
	require.Contains(t, fake.requests[0].Messages[0].Content, "green")
	fake.mu.Unlock()
}

func TestGraphReplayScoresDeclaredArchitectureAndNodeTelemetry(t *testing.T) {
	grid := []any{[]any{2.0, 2.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}}
	parsed, ok := parseGrid2048(grid)
	require.True(t, ok)
	best := strings.ToLower(strings.TrimPrefix(choose2048Move(parsed), "Arrow"))
	require.NotEmpty(t, best)
	trace := ObservationTrace{
		ID: "graph-trace", Fixture: "2048", Source: "state", Seen: 2,
		Entries: []TraceEntry{
			{Sequence: 1, State: map[string]any{"grid": grid}, Action: map[string]any{"action": best}},
			{Sequence: 2, State: map[string]any{"grid": grid}, Action: map[string]any{"action": best}},
		},
	}
	evaluation, err := EvaluateReplay(context.Background(), trace, ReplayRequest{Graphs: []ReplayGraphPolicy{
		{ID: "heuristic-graph", Spec: heuristic2048Graph()},
	}})
	require.NoError(t, err)
	require.Empty(t, evaluation.Policies, "a declared graph runs alone when no named policies are requested")
	require.Len(t, evaluation.Graphs, 1)
	result := evaluation.Graphs[0]
	require.Equal(t, "heuristic-graph", result.Graph)
	require.Equal(t, 2, result.Scored)
	require.Equal(t, 2, result.Matched)
	require.Zero(t, result.Errors)
	require.Equal(t, 2, result.Ticks)
	require.Equal(t, 2, result.Nodes["fast"].Executions)
	require.Equal(t, 2, result.Nodes["execute"].Executions)
	require.Equal(t, 1.0, *result.ActionAgreement)
	require.NotNil(t, result.MeanLatencyMS)
	require.Greater(t, result.DurationMicros, int64(0))

	_, err = EvaluateReplay(context.Background(), trace, ReplayRequest{Graphs: []ReplayGraphPolicy{{ID: "missing-spec"}}})
	require.ErrorContains(t, err, "requires a spec")
	_, err = EvaluateReplay(context.Background(), ObservationTrace{
		ID: "frame-trace", Fixture: "reaction-time", Source: "frame",
		Entries: []TraceEntry{{Sequence: 1}},
	}, ReplayRequest{Graphs: []ReplayGraphPolicy{{ID: "g", Spec: heuristic2048Graph()}}})
	require.ErrorContains(t, err, "state policies cannot replay frame trace")
}

func TestGraphReplayRunsModelNodeWithRecordedHistoryAndTokens(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`, `{"action":"right"}`}, prompt: 11, eval: 3}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	grid := []any{[]any{2.0, 2.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}}
	trace := ObservationTrace{
		ID: "model-graph-trace", Fixture: "2048", Source: "state", Seen: 2,
		Entries: []TraceEntry{
			{Sequence: 1, State: map[string]any{"grid": grid}, Action: map[string]any{"action": "left"}},
			{Sequence: 2, State: map[string]any{"grid": grid}, Action: map[string]any{"action": "right"}},
		},
	}
	evaluation, err := EvaluateReplay(context.Background(), trace, ReplayRequest{Graphs: []ReplayGraphPolicy{{
		ID: "model-graph", Spec: model2048Graph("guided", 1),
		Options: map[string]any{"endpoint": server.URL, "model": "test-model"},
	}}})
	require.NoError(t, err)
	require.Len(t, evaluation.Graphs, 1)
	result := evaluation.Graphs[0]
	require.Equal(t, "test-model", result.Model)
	require.Equal(t, 2, result.Matched)
	require.Equal(t, 2, result.InferenceCalls)
	require.Equal(t, 22, result.InputTokens)
	require.Equal(t, 6, result.OutputTokens)
	require.Equal(t, 2, result.Nodes["slow"].Calls)
	require.Equal(t, 2, result.Nodes["execute"].Executions)
	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	require.Contains(t, fake.requests[0].Messages[0].Content, "Silently compare")
	require.Contains(t, fake.requests[1].Messages[1].Content, "Recent actions: left")
	fake.mu.Unlock()
}

func TestRemainingGamePoliciesReplayRecordedStates(t *testing.T) {
	cases := []struct {
		policy  string
		fixture string
		state   map[string]any
		want    string
	}{
		{
			policy: "heuristic-snake", fixture: "snake",
			state: map[string]any{
				"grid_w": 6.0, "grid_h": 6.0, "direction": "right",
				"snake": []any{map[string]any{"x": 3.0, "y": 3.0}, map[string]any{"x": 2.0, "y": 3.0}, map[string]any{"x": 1.0, "y": 3.0}},
				"food":  map[string]any{"x": 3.0, "y": 1.0},
			},
			want: "up",
		},
		{
			policy: "heuristic-chrome-dino", fixture: "chrome-dino",
			state: map[string]any{"on_ground": true, "obstacles": []any{map[string]any{"x": 150.0, "w": 20.0}}},
			want:  "space",
		},
		{
			policy: "heuristic-chrome-dino", fixture: "chrome-dino",
			state: map[string]any{"on_ground": true, "obstacles": []any{map[string]any{"x": 400.0, "w": 20.0}}},
			want:  "wait",
		},
		{
			policy: "heuristic-flappy-bird", fixture: "flappy-bird",
			state: map[string]any{"bird_y": 400.0, "pipes": []any{map[string]any{"x": 100.0, "w": 60.0, "gap_y": 200.0, "gap_h": 200.0}}},
			want:  "space",
		},
		{
			policy: "heuristic-flappy-bird", fixture: "flappy-bird",
			state: map[string]any{"bird_y": 250.0, "pipes": []any{map[string]any{"x": 100.0, "w": 60.0, "gap_y": 200.0, "gap_h": 200.0}}},
			want:  "wait",
		},
		{
			policy: "heuristic-pong", fixture: "pong",
			state: map[string]any{
				"ball": map[string]any{"x": 700.0, "y": 300.0, "vx": -5.0, "vy": 0.0}, "ball_size": 20.0,
				"paddle_x": 680.0, "paddle_w": 10.0, "paddle_h": 80.0, "paddle_y": 300.0,
			},
			want: "up",
		},
		{
			policy: "heuristic-pong", fixture: "pong",
			state: map[string]any{
				"ball": map[string]any{"x": 700.0, "y": 300.0, "vx": -5.0, "vy": 0.0}, "ball_size": 20.0,
				"paddle_x": 680.0, "paddle_w": 10.0, "paddle_h": 80.0, "paddle_y": 50.0,
			},
			want: "down",
		},
		{
			policy: "heuristic-tetris", fixture: "tetris",
			state: map[string]any{
				"board":  []any{[]any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}},
				"active": map[string]any{"shape": []any{[]any{1.0}}, "x": 0.0, "y": 0.0, "rot": 0.0},
			},
			want: "space",
		},
		{
			policy: "heuristic-rhythm", fixture: "rhythm",
			state: map[string]any{"next": map[string]any{"index": 1.0, "lane": 2.0, "due_in_ms": 10.0}},
			want:  "j",
		},
		{
			policy: "heuristic-rhythm", fixture: "rhythm",
			state: map[string]any{"next": map[string]any{"index": 1.0, "lane": 2.0, "due_in_ms": 50.0}},
			want:  "wait",
		},
	}
	for _, tc := range cases {
		policy, err := replayPolicyFor(tc.policy, tc.fixture)
		require.NoError(t, err, tc.policy)
		action, err := policy.decide(tc.state)
		require.NoError(t, err, tc.policy)
		require.Equal(t, tc.want, action["action"], "%s", tc.policy)
	}
}
