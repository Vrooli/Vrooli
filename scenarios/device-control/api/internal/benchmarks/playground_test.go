package benchmarks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestPlaygroundServesCatalogPagesAndScopedOracle(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	oracle := NewPlaygroundOracle()
	router := mux.NewRouter()
	PlaygroundModule(catalog, oracle).Mount(router)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/benchmarks/playground", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), "Benchmark playground")
	require.Contains(t, recorder.Body.String(), "reaction-time")
	require.Contains(t, recorder.Header().Get("Content-Security-Policy"), "default-src 'self'")
	require.Contains(t, recorder.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'")
	require.Equal(t, "SAMEORIGIN", recorder.Header().Get("X-Frame-Options"), "the Studio embeds the playground same-origin")

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/benchmarks/playground/reaction-time", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), `"game":"reaction-time"`)

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/benchmarks/playground/not-a-game", nil))
	require.Equal(t, http.StatusNotFound, recorder.Code)

	token, err := newPlaygroundToken()
	require.NoError(t, err)
	require.NoError(t, oracle.Register(token, "reaction-time", 7))
	require.True(t, oracle.ReportState(token, PlaygroundState{Phase: "waiting", Sequence: 1}))
	require.False(t, oracle.ReportState(token, PlaygroundState{Phase: "stale", Sequence: 0}), "older sequence is ignored")
	metric := 123.5
	body, _ := json.Marshal(PlaygroundResult{Metric: &metric, Success: true, Details: map[string]any{"reaction_ms": metric}})
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/benchmarks/playground/api/"+token+"/result", bytes.NewReader(body)))
	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.False(t, oracle.ReportResult(token, PlaygroundResult{Success: false}), "a second result is refused")
	result, ok := oracle.Result(token)
	require.True(t, ok)
	require.True(t, result.Success)

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/benchmarks/playground/api/short/result", strings.NewReader("{}")))
	require.Equal(t, http.StatusNotFound, recorder.Code)

	bad := `{"metric":"not-a-number","success":true}`
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/benchmarks/playground/api/"+token+"/result", strings.NewReader(bad)))
	require.Equal(t, http.StatusBadRequest, recorder.Code, "malformed result is rejected before the duplicate check")
}

func TestReadyGreenAndFrameDecode(t *testing.T) {
	gray := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 220; y < 380; y++ {
		for x := 280; x < 520; x++ {
			gray.Set(x, y, color.RGBA{220, 231, 226, 255})
		}
	}
	require.False(t, isReadyGreen(gray))
	green := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 220; y < 380; y++ {
		for x := 280; x < 520; x++ {
			green.Set(x, y, color.RGBA{31, 157, 85, 255})
		}
	}
	require.True(t, isReadyGreen(green))

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, green, nil))
	dataURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	decoded, err := decodeFrameImage(dataURL)
	require.NoError(t, err)
	require.True(t, isReadyGreen(decoded))
	_, err = decodeFrameImage("data:image/png;base64,abc")
	require.Error(t, err)
}

type fakePlaygroundSession struct {
	mu     sync.Mutex
	oracle *PlaygroundOracle
	kind   string
	token  string
	clicks int
	text   string
	frames int
	closed bool
}

func (f *fakePlaygroundSession) Navigate(_ context.Context, address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return err
	}
	token := parsed.Query().Get("token")
	kind := ""
	switch {
	case strings.Contains(address, "/reaction-time"):
		kind = "reaction-time"
		f.oracle.ReportState(token, PlaygroundState{Phase: "waiting", Sequence: 1})
	case strings.Contains(address, "/typing-test"):
		kind = "typing-test"
		f.oracle.ReportState(token, PlaygroundState{Phase: "active", Text: "abc def", Sequence: 1})
	case strings.Contains(address, "/aim-trainer"):
		kind = "aim-trainer"
		f.oracle.ReportState(token, PlaygroundState{Phase: "active", Target: &Point{X: 200, Y: 200}, Sequence: 1})
	case strings.Contains(address, "/whack-a-mole"):
		kind = "whack-a-mole"
		f.oracle.ReportState(token, PlaygroundState{Phase: "active", Index: 1, Mole: &Point{X: 200, Y: 160}, Sequence: 1})
	}
	f.mu.Lock()
	f.kind, f.token = kind, token
	f.mu.Unlock()
	return nil
}

func (f *fakePlaygroundSession) Click(_ context.Context, _, _ float64) error {
	f.mu.Lock()
	f.clicks++
	kind := f.kind
	f.mu.Unlock()
	token := f.tokenValue()
	if kind == "reaction-time" {
		metric := 120.5
		f.oracle.ReportResult(token, PlaygroundResult{Metric: &metric, Success: true, Details: map[string]any{"reaction_ms": metric}})
	}
	return nil
}

func (f *fakePlaygroundSession) tokenValue() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.token
}

func (f *fakePlaygroundSession) Text(_ context.Context, text string) error {
	f.mu.Lock()
	f.text += text
	full := f.text
	f.mu.Unlock()
	token := f.tokenValue()
	if full == "abc def" {
		metric := 60.0
		f.oracle.ReportResult(token, PlaygroundResult{Metric: &metric, Success: true, Details: map[string]any{"wpm": metric, "accuracy": 1.0}})
	}
	return nil
}

func (f *fakePlaygroundSession) Key(context.Context, string) error { return nil }

func (f *fakePlaygroundSession) Frame(context.Context) (image.Image, error) {
	f.mu.Lock()
	f.frames++
	frame := f.frames
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	shade := color.RGBA{220, 231, 226, 255}
	if frame >= 2 {
		shade = color.RGBA{31, 157, 85, 255}
	}
	for y := 220; y < 380; y++ {
		for x := 280; x < 520; x++ {
			img.Set(x, y, shade)
		}
	}
	return img, nil
}

func (f *fakePlaygroundSession) Close(context.Context) error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func TestDetectMoleFindsBrownSpriteAtDeclaredCenter(t *testing.T) {
	empty := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			empty.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	_, _, ok := DetectMole(empty)
	require.False(t, ok)
	withMole := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			withMole.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	for y := 268; y <= 332; y++ {
		for x := 368; x <= 432; x++ {
			withMole.Set(x, y, color.RGBA{180, 83, 9, 255})
		}
	}
	x, y, ok := DetectMole(withMole)
	require.True(t, ok)
	require.Equal(t, 400.0, x)
	require.Equal(t, 300.0, y)
}

func TestScriptedRunnerReactionFrameLoopAndTypingModes(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	reaction, _ := catalog.Benchmark("reaction-time")
	typing, _ := catalog.Benchmark("typing-test")
	oracle := NewPlaygroundOracle()
	session := &fakePlaygroundSession{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: reaction, Controller: ControllerSpec{ID: "a", Kind: ControllerScriptedBrowser, Options: map[string]any{"poll_ms": 1}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 120.5, *result.Metric)
	require.GreaterOrEqual(t, result.ObservationCalls, 2)
	require.Equal(t, 1, result.Actions)
	require.GreaterOrEqual(t, session.frames, 2)

	textRunner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: &fakePlaygroundSession{oracle: oracle}},
	}
	textResult, err := textRunner.Execute(context.Background(), TrialSpec{
		Benchmark: typing, Controller: ControllerSpec{ID: "text", Kind: ControllerScriptedBrowser},
		Seed: 2, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, textResult.Success)
	require.Equal(t, 60.0, *textResult.Metric)
	require.Equal(t, 2, textResult.Actions, "focus click plus one text input")

	keysResult, err := (&ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: &fakePlaygroundSession{oracle: oracle}},
	}).Execute(context.Background(), TrialSpec{
		Benchmark: typing, Controller: ControllerSpec{ID: "keys", Kind: ControllerScriptedBrowser, Options: map[string]any{"input_mode": "keys"}},
		Seed: 2, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, keysResult.Success)
	require.Equal(t, 8, keysResult.Actions, "focus click plus one action per character")
}

type fakeBrowserFactory struct{ session ScriptedSession }

func (f fakeBrowserFactory) Open(context.Context, string) (ScriptedSession, error) {
	return f.session, nil
}

func TestServiceRunsExperimentPersistsAndStreamsEvents(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	oracle := NewPlaygroundOracle()
	factory := fakeBrowserFactory{session: &fakePlaygroundSession{oracle: oracle}}
	service := NewService(catalog, oracle, factory, db)
	experiment, err := service.CreateExperiment(context.Background(), "owner", "http://fixture.local", ExperimentRequest{
		Benchmarks:  []string{"reaction-time"},
		Controllers: []ControllerSpec{{ID: "scripted", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "poll_ms": 1}}},
		Policy:      EarlyStopPolicy{MinTrials: 1, MaxTrials: 2, RoundTrials: 1},
	})
	require.NoError(t, err)
	require.NotEmpty(t, experiment.ID)
	var final Experiment
	require.Eventually(t, func() bool {
		got, found, err := service.GetExperiment(context.Background(), experiment.ID)
		if err != nil || !found {
			return false
		}
		final = got
		return got.Status == "completed" || got.Status == "cancelled" || got.Status == "failed"
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "completed", final.Status)
	require.Len(t, final.Arms, 1)
	require.Equal(t, 1, final.Arms[0].TrialsRun, "target meeting stops after the minimum trial")
	require.Equal(t, StopTargetMet, final.Arms[0].StopReason)
	require.Equal(t, "reaction-time/scripted", final.Winners["reaction-time"])

	backlog, events, err := service.Subscribe(context.Background(), experiment.ID, 0)
	require.NoError(t, err)
	require.NotEmpty(t, backlog)
	var seen []string
	for _, event := range backlog {
		seen = append(seen, event.Type)
	}
	require.Contains(t, seen, "trial_started")
	require.Contains(t, seen, "trial_finished")
	require.Contains(t, seen, "arm_stopped")
	require.Contains(t, seen, "experiment_finished")
	_, open := <-events
	require.False(t, open, "completed experiment closes its subscriber channel")

	listed, err := service.ListExperiments(context.Background(), 5)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, experiment.ID, listed[0].ID)
}

type workerBrowserFactory struct {
	mu       sync.Mutex
	oracle   *PlaygroundOracle
	sessions []*fakePlaygroundSession
}

func (f *workerBrowserFactory) Open(context.Context, string) (ScriptedSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session := &fakePlaygroundSession{oracle: f.oracle}
	f.sessions = append(f.sessions, session)
	return session, nil
}

func TestScriptedRunnerOpensOneIsolatedSessionPerWorker(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	reaction, _ := catalog.Benchmark("reaction-time")
	oracle := NewPlaygroundOracle()
	factory := &workerBrowserFactory{oracle: oracle}
	runner := &ScriptedRunner{Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner", Browser: factory}
	spec := ControllerSpec{ID: "scripted", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "poll_ms": 1}}
	for _, slot := range []int{0, 1, 0} {
		_, err := runner.Execute(context.Background(), TrialSpec{
			Benchmark: reaction, Controller: spec, Seed: int64(slot + 1), Timeout: 5 * time.Second, Worker: slot,
		})
		require.NoError(t, err)
	}
	require.Len(t, factory.sessions, 2, "each worker slot reuses its own session")
	require.False(t, factory.sessions[0].closed)
	require.NoError(t, runner.Close(context.Background()))
	require.True(t, factory.sessions[0].closed)
	require.True(t, factory.sessions[1].closed)
}

func TestServiceRunsParallelWorkersWithIsolatedBrowserSessions(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	oracle := NewPlaygroundOracle()
	factory := &workerBrowserFactory{oracle: oracle}
	service := NewService(catalog, oracle, factory, nil)
	experiment, err := service.CreateExperiment(context.Background(), "owner", "http://fixture.local", ExperimentRequest{
		Benchmarks: []string{"reaction-time"},
		Controllers: []ControllerSpec{
			{ID: "a", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "poll_ms": 1}},
			{ID: "b", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "poll_ms": 1}},
		},
		Policy:  EarlyStopPolicy{MinTrials: 1, MaxTrials: 1, RoundTrials: 1},
		Workers: 2,
	})
	require.NoError(t, err)
	var final Experiment
	require.Eventually(t, func() bool {
		got, found, err := service.GetExperiment(context.Background(), experiment.ID)
		if err != nil || !found {
			return false
		}
		final = got
		return got.Status == "completed" || got.Status == "cancelled" || got.Status == "failed"
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, "completed", final.Status)
	require.Equal(t, 2, final.Request.Workers)
	require.Equal(t, "2", final.Environment["workers"])
	require.Len(t, final.Arms, 2)
	for _, arm := range final.Arms {
		require.Equal(t, 1, arm.TrialsRun)
		require.Equal(t, OutcomePassed, arm.Trials[0].Outcome)
	}
	require.Len(t, factory.sessions, 2, "two concurrent arms opened two isolated browser sessions")
	_, events, err := service.Subscribe(context.Background(), experiment.ID, 0)
	require.NoError(t, err)
	_, open := <-events
	require.False(t, open)
}

type gatedReactionSession struct {
	*fakePlaygroundSession
	clicks  chan struct{}
	release chan struct{}
}

func (g *gatedReactionSession) Click(ctx context.Context, x, y float64) error {
	select {
	case g.clicks <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
		return g.fakePlaygroundSession.Click(ctx, x, y)
	case <-ctx.Done():
		return ctx.Err()
	}
}

type gatedBrowserFactory struct{ session ScriptedSession }

func (f gatedBrowserFactory) Open(context.Context, string) (ScriptedSession, error) {
	return f.session, nil
}

func TestListExperimentsOverlaysLiveUpdatesAndSupportsCancel(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	oracle := NewPlaygroundOracle()
	session := &gatedReactionSession{
		fakePlaygroundSession: &fakePlaygroundSession{oracle: oracle},
		clicks:                make(chan struct{}, 4),
		release:               make(chan struct{}, 4),
	}
	service := NewService(catalog, oracle, gatedBrowserFactory{session: session}, db)
	experiment, err := service.CreateExperiment(context.Background(), "owner", "http://fixture.local", ExperimentRequest{
		Benchmarks:  []string{"reaction-time"},
		Controllers: []ControllerSpec{{ID: "gated", Kind: ControllerScriptedBrowser, Options: map[string]any{"observation": "frame", "poll_ms": 1}}},
		Policy:      EarlyStopPolicy{MinTrials: 2, MaxTrials: 2, RoundTrials: 1},
	})
	require.NoError(t, err)

	waitClick := func() {
		select {
		case <-session.clicks:
		case <-time.After(3 * time.Second):
			t.Fatal("trial did not reach click")
		}
	}
	waitClick()
	listed, err := service.ListExperiments(context.Background(), 5)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "running", listed[0].Status, "list must reflect live status while the experiment is in flight")
	require.Equal(t, 0, listed[0].Arms[0].TrialsRun)

	session.release <- struct{}{}
	waitClick()
	require.Eventually(t, func() bool {
		rows, err := service.ListExperiments(context.Background(), 5)
		if err != nil || len(rows) != 1 {
			return false
		}
		return rows[0].Status == "running" && rows[0].Arms[0].TrialsRun == 1
	}, 3*time.Second, 10*time.Millisecond, "list must show live trial updates before final persistence")

	cancelled, err := service.CancelExperiment(experiment.ID)
	require.NoError(t, err)
	require.True(t, cancelled)
	require.Eventually(t, func() bool {
		rows, err := service.ListExperiments(context.Background(), 5)
		if err != nil || len(rows) != 1 {
			return false
		}
		return rows[0].Status == "cancelled"
	}, 5*time.Second, 10*time.Millisecond, "cancelled experiment must persist and surface through list")
	service.mu.Lock()
	live := service.live[experiment.ID]
	service.mu.Unlock()
	require.NotNil(t, live)
	select {
	case <-live.done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled experiment worker did not finish cleanup")
	}
}

func TestTypingFixtureMeasuresFromFixtureStart(t *testing.T) {
	require.Contains(t, playgroundHTML, "const startedAt = performance.now();",
		"typing WPM must include observation and dispatch time instead of clamping to the first input event")
	require.NotContains(t, playgroundHTML, "if (startedAt === null && input.value.length > 0)",
		"a single whole-text input event must not reset the typing timer")
}
