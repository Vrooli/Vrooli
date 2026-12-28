package benchmarks

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
	strategybrowsertarget "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/browsertarget"
)

// ScriptedSession is the narrow subset of browser control the scripted
// playground controller needs. The production implementation uses Device
// Control's managed browser targets; tests inject a fake.
type ScriptedSession interface {
	Navigate(ctx context.Context, address string) error
	Click(ctx context.Context, x, y float64) error
	Text(ctx context.Context, text string) error
	Key(ctx context.Context, key string) error
	Frame(ctx context.Context) (image.Image, error)
	Close(ctx context.Context) error
}

// ScriptedBrowserFactory opens one isolated managed browser session per
// experiment for an owner.
type ScriptedBrowserFactory interface {
	Open(ctx context.Context, owner string) (ScriptedSession, error)
}

// ScriptedRunner executes built-in playground benchmarks through a managed
// browser session. It implements TrialExecutor, TrialGater and Close.
type ScriptedRunner struct {
	Oracle  *PlaygroundOracle
	Browser ScriptedBrowserFactory
	BaseURL string
	Owner   string

	Traces TraceRecorder

	mu       sync.Mutex
	sessions map[int]ScriptedSession
}

// Gate checks that the benchmark and controller can run before any trial.
func (r *ScriptedRunner) Gate(ctx context.Context, benchmark Benchmark, controller ControllerSpec) error {
	switch controller.Kind {
	case ControllerScriptedBrowser, ControllerOllamaBrowser, ControllerGraphBrowser:
	default:
		return fmt.Errorf("playground requires %s, %s or %s, not %q", ControllerScriptedBrowser, ControllerOllamaBrowser, ControllerGraphBrowser, controller.Kind)
	}
	if err := ValidatePlaygroundBenchmark(benchmark); err != nil && benchmark.Family == FamilyPlayground {
		// A planned playground entry fails closed with its declared reason.
		return err
	}
	if benchmark.Family != FamilyPlayground || benchmark.Fixture == "" {
		return fmt.Errorf("benchmark %q has no local playground fixture", benchmark.ID)
	}
	if controller.Kind == ControllerOllamaBrowser {
		if !modelFixtureSupported(benchmark.Fixture) {
			return fmt.Errorf("ollama-browser supports turn-based fixtures 2048 and minesweeper, not %q", benchmark.Fixture)
		}
		cfg, err := resolveOllamaConfig(controller)
		if err != nil {
			return err
		}
		if err := probeOllama(ctx, cfg); err != nil {
			return err
		}
	}
	if controller.Kind == ControllerGraphBrowser {
		if !graphFixtureSupported(benchmark.Fixture) {
			return fmt.Errorf("graph-browser supports %s, not %q", graphBrowserFixtureSummary, benchmark.Fixture)
		}
		cfg, err := resolveGraphConfig(controller)
		if err != nil {
			return err
		}
		if err := validateGraphFixtureCapabilities(cfg.Spec, benchmark.Fixture); err != nil {
			return err
		}
		if cfg.UsesModel {
			if err := probeOllama(ctx, cfg.Model); err != nil {
				return err
			}
		}
	}
	if controller.OptionBool("record_trace") {
		if err := validateTraceOption(controller, benchmark.Fixture); err != nil {
			return err
		}
	}
	if strings.TrimSpace(r.BaseURL) == "" {
		return fmt.Errorf("benchmark playground base URL is unavailable")
	}
	if _, err := r.ensureSessionFor(ctx, 0); err != nil {
		return err
	}
	return nil
}

// ensureSessionFor returns the isolated browser session owned by one worker
// slot. Each concurrent worker gets its own page so trials cannot navigate or
// type over each other; a slot runs at most one trial at a time.
func (r *ScriptedRunner) ensureSessionFor(ctx context.Context, worker int) (ScriptedSession, error) {
	if worker < 0 {
		worker = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if session := r.sessions[worker]; session != nil {
		return session, nil
	}
	if r.Browser == nil {
		return nil, fmt.Errorf("managed browser is unavailable")
	}
	session, err := r.Browser.Open(ctx, r.Owner)
	if err != nil {
		return nil, fmt.Errorf("open benchmark browser: %w", err)
	}
	if r.sessions == nil {
		r.sessions = map[int]ScriptedSession{}
	}
	r.sessions[worker] = session
	return session, nil
}

// Close releases every managed browser claim opened by the runner.
func (r *ScriptedRunner) Close(ctx context.Context) error {
	r.mu.Lock()
	sessions := r.sessions
	r.sessions = nil
	r.mu.Unlock()
	var firstErr error
	for _, session := range sessions {
		if err := session.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Execute runs one playground trial. The fixture oracle supplies the outcome;
// the controller only exercises the browser observation/action path.
func (r *ScriptedRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	kind := trial.Controller.Kind
	if kind != ControllerScriptedBrowser && kind != ControllerOllamaBrowser && kind != ControllerGraphBrowser {
		return TrialResult{}, fmt.Errorf("scripted runner cannot execute controller kind %q", trial.Controller.Kind)
	}
	if err := ValidatePlaygroundBenchmark(trial.Benchmark); err != nil {
		return TrialResult{}, err
	}
	if r.Oracle == nil {
		return TrialResult{}, fmt.Errorf("playground oracle is unavailable")
	}
	var modelCfg ollamaConfig
	if kind == ControllerOllamaBrowser {
		if !modelFixtureSupported(trial.Benchmark.Fixture) {
			return TrialResult{}, fmt.Errorf("ollama-browser supports turn-based fixtures 2048 and minesweeper, not %q", trial.Benchmark.Fixture)
		}
		var err error
		modelCfg, err = resolveOllamaConfig(trial.Controller)
		if err != nil {
			return TrialResult{}, err
		}
	}
	var graphCfg graphControllerConfig
	if kind == ControllerGraphBrowser {
		if !graphFixtureSupported(trial.Benchmark.Fixture) {
			return TrialResult{}, fmt.Errorf("graph-browser supports %s, not %q", graphBrowserFixtureSummary, trial.Benchmark.Fixture)
		}
		var err error
		graphCfg, err = resolveGraphConfig(trial.Controller)
		if err != nil {
			return TrialResult{}, err
		}
		if err := validateGraphFixtureCapabilities(graphCfg.Spec, trial.Benchmark.Fixture); err != nil {
			return TrialResult{}, err
		}
	}
	recordTrace := trial.Controller.OptionBool("record_trace")
	if recordTrace {
		if err := validateTraceOption(trial.Controller, trial.Benchmark.Fixture); err != nil {
			return TrialResult{}, err
		}
	}
	session, err := r.ensureSessionFor(ctx, trial.Worker)
	if err != nil {
		return TrialResult{}, err
	}
	token, err := newPlaygroundToken()
	if err != nil {
		return TrialResult{}, err
	}
	if err := r.Oracle.Register(token, trial.Benchmark.Fixture, trial.Seed); err != nil {
		return TrialResult{}, err
	}
	defer r.Oracle.Delete(token)

	started := time.Now()
	base := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	pageURL := fmt.Sprintf("%s/benchmarks/playground/%s?token=%s&seed=%d",
		base, url.PathEscape(trial.Benchmark.Fixture), token, trial.Seed)
	if maxMoves := trial.Controller.OptionInt("max_moves", 0); maxMoves > 0 {
		if maxMoves > 10000 {
			maxMoves = 10000
		}
		pageURL += fmt.Sprintf("&max_moves=%d", maxMoves)
	}
	if err := session.Navigate(ctx, pageURL); err != nil {
		return TrialResult{}, fmt.Errorf("open benchmark page: %w", err)
	}
	actions := 0
	observations := 0
	var traceAcc *traceAccumulator
	if recordTrace {
		source := "frame"
		if stateTraceFixtureSupported(trial.Benchmark.Fixture) {
			source = "state"
		}
		trace := &ObservationTrace{
			ID: uuid.NewString(), ExperimentID: trial.ExperimentID,
			BenchmarkID: trial.Benchmark.ID, ControllerID: trial.Controller.EffectiveID(),
			Trial: trial.Trial, Fixture: trial.Benchmark.Fixture, Source: source,
			Seed: trial.Seed, CreatedAt: time.Now().UTC(),
		}
		if source == "state" {
			traceAcc = newStateTraceAccumulator(trace, trial.Seed)
		} else {
			traceAcc = newTraceAccumulator(trace, trial.Seed)
		}
	}
	run := &playgroundRun{
		ctx: ctx, session: session, oracle: r.Oracle, token: token,
		benchmark: trial.Benchmark, controller: trial.Controller,
		actions: &actions, observations: &observations, trace: traceAcc,
	}
	var playErr error
	if kind == ControllerOllamaBrowser {
		switch trial.Benchmark.Fixture {
		case "2048":
			playErr = run.model2048(ctx, modelCfg)
		case "minesweeper":
			playErr = run.modelMinesweeper(ctx, modelCfg)
		default:
			playErr = fmt.Errorf("ollama-browser does not support fixture %q", trial.Benchmark.Fixture)
		}
	} else if kind == ControllerGraphBrowser {
		playErr = run.graphBrowser(ctx, graphCfg)
	} else {
		switch trial.Benchmark.Fixture {
		case "reaction-time":
			playErr = run.reactionTime()
		case "aim-trainer":
			playErr = run.aimTrainer()
		case "whack-a-mole":
			playErr = run.whackAMole()
		case "typing-test":
			playErr = run.typingTest()
		case "2048":
			playErr = run.game2048()
		case "snake":
			playErr = run.snake()
		case "chrome-dino":
			playErr = run.chromeDino()
		case "flappy-bird":
			playErr = run.flappyBird()
		case "pong":
			playErr = run.pong()
		case "tetris":
			playErr = run.tetris()
		case "rhythm":
			playErr = run.rhythm()
		case "minesweeper":
			playErr = run.minesweeper()
		default:
			playErr = fmt.Errorf("no scripted controller for fixture %q", trial.Benchmark.Fixture)
		}
	}
	if playErr != nil {
		return TrialResult{}, playErr
	}
	var recordedTrace ObservationTrace
	if traceAcc != nil {
		recordedTrace = traceAcc.result()
		if r.Traces == nil {
			return TrialResult{}, fmt.Errorf("observation trace recorder is unavailable")
		}
		if err := r.Traces.RecordTrace(ctx, recordedTrace); err != nil {
			return TrialResult{}, fmt.Errorf("record observation trace: %w", err)
		}
	}
	result, ok := r.waitResult(ctx, token)
	if !ok {
		return TrialResult{}, fmt.Errorf("playground trial produced no result")
	}
	outcome := OutcomeFailed
	if result.Success {
		outcome = OutcomePassed
	}
	evidence := result.Details
	if kind == ControllerOllamaBrowser {
		merged := map[string]any{}
		for key, value := range result.Details {
			merged[key] = value
		}
		merged["model"] = modelCfg.Model
		merged["endpoint"] = modelCfg.Endpoint
		merged["prompt_style"] = modelCfg.PromptStyle
		merged["history"] = modelCfg.History
		merged["inference_calls"] = run.inferenceCalls
		merged["input_tokens"] = run.inputTokens
		merged["output_tokens"] = run.outputTokens
		evidence = merged
	}
	if kind == ControllerGraphBrowser {
		merged := map[string]any{}
		for key, value := range result.Details {
			merged[key] = value
		}
		if run.graphSummary != nil {
			merged["graph"] = map[string]any{
				"ticks":           run.graphSummary.Ticks,
				"duration_micros": run.graphSummary.DurationMicros,
				"nodes":           run.graphSummary.Nodes,
			}
		}
		if run.graphUsedModel {
			merged["model"] = run.graphModel
			merged["endpoint"] = graphCfg.Model.Endpoint
		}
		merged["inference_calls"] = run.inferenceCalls
		merged["input_tokens"] = run.inputTokens
		merged["output_tokens"] = run.outputTokens
		evidence = merged
	}
	if recordedTrace.ID != "" {
		if evidence == nil {
			evidence = map[string]any{}
		}
		evidence["trace_id"] = recordedTrace.ID
		evidence["trace_entries"] = len(recordedTrace.Entries)
	}
	return TrialResult{
		Outcome:          outcome,
		Metric:           result.Metric,
		Success:          result.Success,
		Reason:           result.Reason,
		WallMS:           time.Since(started).Milliseconds(),
		Actions:          actions,
		ObservationCalls: observations,
		InferenceCalls:   run.inferenceCalls,
		InputTokens:      run.inputTokens,
		OutputTokens:     run.outputTokens,
		Evidence:         evidence,
	}, nil
}

// ValidatePlaygroundBenchmark rejects fixtures that have no scripted
// controller yet. Planned catalog entries remain visible but fail closed.
func ValidatePlaygroundBenchmark(benchmark Benchmark) error {
	if benchmark.Family != FamilyPlayground || benchmark.Fixture == "" {
		return fmt.Errorf("benchmark %q has no local playground fixture", benchmark.ID)
	}
	switch benchmark.Fixture {
	case "reaction-time", "aim-trainer", "whack-a-mole", "typing-test",
		"2048", "snake", "chrome-dino", "flappy-bird", "pong", "tetris", "rhythm", "minesweeper":
		return nil
	default:
		return fmt.Errorf("fixture %q does not have a runnable playground controller", benchmark.Fixture)
	}
}

func (r *ScriptedRunner) waitResult(ctx context.Context, token string) (PlaygroundResult, bool) {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if result, ok := r.Oracle.Result(token); ok {
			return *result, true
		}
		select {
		case <-ctx.Done():
			return PlaygroundResult{}, false
		case <-ticker.C:
		}
	}
}

type playgroundRun struct {
	trace             *traceAccumulator
	ctx               context.Context
	session           ScriptedSession
	oracle            *PlaygroundOracle
	token             string
	benchmark         Benchmark
	controller        ControllerSpec
	actions           *int
	observations      *int
	inferenceCalls    int
	inputTokens       int
	outputTokens      int
	recentActionsList []string
	graphSummary      *agentgraph.Summary
	graphUsedModel    bool
	graphModel        string
}

func (r *playgroundRun) pollInterval() time.Duration {
	ms := r.controller.OptionInt("poll_ms", 25)
	if ms < 1 {
		ms = 1
	}
	if ms > 500 {
		ms = 500
	}
	return time.Duration(ms) * time.Millisecond
}

func (r *playgroundRun) waitForState(ready func(PlaygroundState) bool) (PlaygroundState, error) {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, ok := r.oracle.Result(r.token); ok {
			// The fixture may publish its result before (or without) another
			// state update. Return a terminal state so callers stop waiting.
			return PlaygroundState{Phase: "done"}, nil
		}
		if state, ok := r.oracle.State(r.token); ok {
			*r.observations++
			if ready(state) {
				return state, nil
			}
		}
		select {
		case <-r.ctx.Done():
			return PlaygroundState{}, r.ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *playgroundRun) click(x, y float64) error {
	*r.actions++
	return r.session.Click(r.ctx, x, y)
}

func (r *playgroundRun) reactionTime() error {
	observation := r.controller.OptionString("observation", "frame")
	if observation == "oracle" {
		if _, err := r.waitForState(func(state PlaygroundState) bool { return state.Phase == "ready" }); err != nil {
			return err
		}
		return r.click(400, 300)
	}
	for {
		select {
		case <-r.ctx.Done():
			return r.ctx.Err()
		default:
		}
		img, err := r.session.Frame(r.ctx)
		if err != nil {
			return fmt.Errorf("capture benchmark frame: %w", err)
		}
		*r.observations++
		state, hasState := r.oracle.State(r.token)
		if r.trace != nil {
			phase, positive := "", false
			if hasState {
				phase, positive = state.Phase, state.Phase == "ready"
			}
			r.trace.addFrame(img, phase, positive)
		}
		if isReadyGreen(img) {
			return r.click(400, 300)
		}
		if hasState && state.Phase == "done" {
			return nil
		}
		time.Sleep(r.pollInterval())
	}
}

// isReadyGreen samples the target region in the fixed 800x600 playground.
// The target label sits at the exact center, so sample four interior corners
// away from the glyphs and require most of them to be green.
func isReadyGreen(img image.Image) bool {
	bounds := img.Bounds()
	if bounds.Dx() == 0 || bounds.Dy() == 0 {
		return false
	}
	points := [][2]float64{{320, 250}, {480, 250}, {320, 350}, {480, 350}, {350, 280}}
	greenSamples := 0
	for _, point := range points {
		x := bounds.Min.X + int(point[0]*float64(bounds.Dx())/800)
		y := bounds.Min.Y + int(point[1]*float64(bounds.Dy())/600)
		if x < bounds.Min.X || x >= bounds.Max.X || y < bounds.Min.Y || y >= bounds.Max.Y {
			continue
		}
		red, green, blue, _ := img.At(x, y).RGBA()
		r, g, b := int(red>>8), int(green>>8), int(blue>>8)
		if g > 110 && g > r+30 && g > b+30 {
			greenSamples++
		}
	}
	return greenSamples >= 3
}

func (r *playgroundRun) aimTrainer() error {
	lastHits := -1
	var lastX, lastY float64
	for {
		if _, ok := r.oracle.Result(r.token); ok {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && state.Target != nil && state.Target.X != 0 && state.Target.Y != 0)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		if state.Hits != lastHits || state.Target.X != lastX || state.Target.Y != lastY {
			lastHits, lastX, lastY = state.Hits, state.Target.X, state.Target.Y
			if err := r.click(state.Target.X, state.Target.Y); err != nil {
				return err
			}
		}
		time.Sleep(r.pollInterval())
	}
}

var moleCenters = [][2]float64{
	{200, 160}, {400, 160}, {600, 160},
	{200, 300}, {400, 300}, {600, 300},
	{200, 440}, {400, 440}, {600, 440},
}

func (r *playgroundRun) whackAMole() error {
	observation := r.controller.OptionString("observation", "frame")
	if observation == "oracle" {
		lastIndex := -1
		lastSeenIndex := -1
		for {
			if _, ok := r.oracle.Result(r.token); ok {
				return nil
			}
			state, err := r.waitForState(func(state PlaygroundState) bool {
				return state.Phase == "done" || (state.Phase == "active" && state.Index != 0 && state.Index != lastSeenIndex)
			})
			if err != nil {
				return err
			}
			if state.Phase == "done" {
				return nil
			}
			lastSeenIndex = state.Index
			if state.Mole != nil && state.Index != lastIndex {
				lastIndex = state.Index
				if err := r.click(state.Mole.X, state.Mole.Y); err != nil {
					return err
				}
			}
			time.Sleep(r.pollInterval())
		}
	}
	// Frame-loop baseline: detect the mole from the real browser image, not
	// from the oracle coordinates, then click its center.
	var lastClick time.Time
	for {
		if _, ok := r.oracle.Result(r.token); ok {
			return nil
		}
		if state, ok := r.oracle.State(r.token); ok && state.Phase == "done" {
			return nil
		}
		img, err := r.session.Frame(r.ctx)
		if err != nil {
			return fmt.Errorf("capture whack-a-mole frame: %w", err)
		}
		*r.observations++
		if state, hasState := r.oracle.State(r.token); hasState || r.trace != nil {
			if r.trace != nil {
				phase, positive := "", false
				if hasState {
					phase, positive = state.Phase, state.Mole != nil
				}
				r.trace.addFrame(img, phase, positive)
			}
		}
		if x, y, ok := DetectMole(img); ok && time.Since(lastClick) >= 80*time.Millisecond {
			if err := r.click(x, y); err != nil {
				return err
			}
			lastClick = time.Now()
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// DetectMole samples the declared 3x3 hole centers in an 800x600 frame for
// the brown mole sprite. It returns the detected center so the action path
// only needs the image and the declared board layout.
func DetectMole(img image.Image) (float64, float64, bool) {
	bounds := img.Bounds()
	if bounds.Dx() == 0 || bounds.Dy() == 0 {
		return 0, 0, false
	}
	for _, center := range moleCenters {
		if isMoleCenter(img, center[0], center[1]) {
			return center[0], center[1], true
		}
	}
	return 0, 0, false
}

func isMoleCenter(img image.Image, x, y float64) bool {
	bounds := img.Bounds()
	brown := 0
	for _, offset := range [][2]float64{{0, 0}, {-12, 0}, {12, 0}, {0, -12}, {0, 12}} {
		px := bounds.Min.X + int((x+offset[0])*float64(bounds.Dx())/800)
		py := bounds.Min.Y + int((y+offset[1])*float64(bounds.Dy())/600)
		if px < bounds.Min.X || px >= bounds.Max.X || py < bounds.Min.Y || py >= bounds.Max.Y {
			continue
		}
		red, green, blue, _ := img.At(px, py).RGBA()
		r, g, b := int(red>>8), int(green>>8), int(blue>>8)
		if r > 130 && g < 125 && b < 90 && r > g+40 {
			brown++
		}
	}
	return brown >= 3
}

func (r *playgroundRun) typingTest() error {
	state, err := r.waitForState(func(state PlaygroundState) bool {
		return state.Phase == "done" || (state.Phase == "active" && state.Text != "")
	})
	if err != nil {
		return err
	}
	if state.Phase == "done" {
		return nil
	}
	// Focus the input at its fixed 800x600 coordinates.
	if err := r.click(400, 328); err != nil {
		return err
	}
	mode := r.controller.OptionString("input_mode", "text")
	if mode == "keys" {
		for _, char := range state.Text {
			if err := r.ctx.Err(); err != nil {
				return err
			}
			*r.actions++
			if err := r.session.Text(r.ctx, string(char)); err != nil {
				return err
			}
		}
		return nil
	}
	*r.actions++
	return r.session.Text(r.ctx, state.Text)
}

// managedBrowserTargets is the managed browser target lifecycle the
// benchmark runner needs. *browsertargets.Service satisfies it in production;
// tests inject a concurrency-aware fake.
type managedBrowserTargets interface {
	Create(ctx context.Context, owner, name, requestID string) (browsertargets.Target, error)
	Claim(ctx context.Context, owner string, id uuid.UUID, token string) (browsertargets.Target, error)
	UpdateViewport(ctx context.Context, owner string, id uuid.UUID, token string, viewport browsertargets.ViewportSize) (browsertargets.ViewportSize, error)
	Release(ctx context.Context, owner string, id uuid.UUID, token string) error
	Remove(ctx context.Context, owner string, id uuid.UUID) error
	Navigate(ctx context.Context, owner string, id uuid.UUID, token, address string) (string, error)
	Input(ctx context.Context, owner string, id uuid.UUID, token string, event browsertargets.InputEvent) (*driver.ForwardInputResponse, error)
	Frame(ctx context.Context, owner string, id uuid.UUID) (*driver.GetFrameResponse, error)
}

// ManagedBrowserFactory adapts Device Control's managed browser target
// service to the scripted playground controller. Each Open creates one
// isolated target so concurrent workers never share a claim, and Close retires
// that target so benchmark runs leave no browser profiles behind.
type ManagedBrowserFactory struct {
	Targets   managedBrowserTargets
	Name      string
	RequestID string
	Viewport  browsertargets.ViewportSize
}

// benchmarkTargetRequestID keeps each worker's target unique while allowing an
// operator-configured prefix for stable identification in logs.
func benchmarkTargetRequestID(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "benchmarks-playground"
	}
	suffix := uuid.NewString()
	if limit := 128 - len(suffix) - 1; len(prefix) > limit {
		prefix = prefix[:limit]
	}
	return prefix + "-" + suffix
}

func (f *ManagedBrowserFactory) retire(ctx context.Context, owner string, id uuid.UUID) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = f.Targets.Remove(cleanupCtx, owner, id)
}

func (f *ManagedBrowserFactory) Open(ctx context.Context, owner string) (ScriptedSession, error) {
	if f == nil || f.Targets == nil {
		return nil, browsertargets.ErrUnavailable
	}
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = "Benchmark playground"
	}
	requestID := benchmarkTargetRequestID(f.RequestID)
	viewport := f.Viewport
	if viewport.Width <= 0 || viewport.Height <= 0 {
		viewport = browsertargets.ViewportSize{Width: 800, Height: 600}
	}
	target, err := f.Targets.Create(ctx, owner, name, requestID)
	if err != nil {
		return nil, err
	}
	claimed, err := f.Targets.Claim(ctx, owner, target.ID, "")
	if err != nil {
		f.retire(ctx, owner, target.ID)
		return nil, fmt.Errorf("claim benchmark browser: %w", err)
	}
	if _, err := f.Targets.UpdateViewport(ctx, owner, target.ID, claimed.LeaseID, viewport); err != nil {
		_ = f.Targets.Release(ctx, owner, target.ID, claimed.LeaseID)
		f.retire(ctx, owner, target.ID)
		return nil, fmt.Errorf("size benchmark browser: %w", err)
	}
	session := &managedBrowserSession{
		targets: f.Targets, owner: owner, id: target.ID, lease: claimed.LeaseID,
		stop: make(chan struct{}),
	}
	go session.keepAlive()
	return session, nil
}

type managedBrowserSession struct {
	targets   managedBrowserTargets
	owner     string
	id        uuid.UUID
	lease     string
	stop      chan struct{}
	closeOnce sync.Once
}

// keepAlive renews the managed browser control lease while a long trial (for
// example Minesweeper or Tetris) runs. The target service expires a claim
// after one minute without activity; an oracle-driven controller can run
// longer than that without issuing browser input.
func (s *managedBrowserSession) keepAlive() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = s.targets.Claim(ctx, s.owner, s.id, s.lease)
			cancel()
		}
	}
}

// DeviceID exposes the managed target as the Device Control browser device
// selector so architecture fixtures can create agent sessions against it.
func (s *managedBrowserSession) DeviceID() string {
	return strategybrowsertarget.DevicePrefix + s.id.String()
}

func (s *managedBrowserSession) Navigate(ctx context.Context, address string) error {
	_, err := s.targets.Navigate(ctx, s.owner, s.id, s.lease, address)
	return err
}

func (s *managedBrowserSession) Click(ctx context.Context, x, y float64) error {
	if x < 0 || y < 0 {
		return fmt.Errorf("invalid click coordinates")
	}
	_, err := s.targets.Input(ctx, s.owner, s.id, s.lease, browsertargets.InputEvent{
		Type: "pointer", Action: "click", Button: "left", X: &x, Y: &y,
	})
	return err
}

func (s *managedBrowserSession) Text(ctx context.Context, text string) error {
	_, err := s.targets.Input(ctx, s.owner, s.id, s.lease, browsertargets.InputEvent{
		Type: "keyboard", Text: text,
	})
	return err
}

func (s *managedBrowserSession) Key(ctx context.Context, key string) error {
	_, err := s.targets.Input(ctx, s.owner, s.id, s.lease, browsertargets.InputEvent{
		Type: "keyboard", Key: key,
	})
	return err
}

func (s *managedBrowserSession) Frame(ctx context.Context) (image.Image, error) {
	frame, err := s.targets.Frame(ctx, s.owner, s.id)
	if err != nil {
		return nil, err
	}
	return decodeFrameImage(frame.Image)
}

func (s *managedBrowserSession) Close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		if s.stop != nil {
			close(s.stop)
		}
	})
	releaseErr := s.targets.Release(ctx, s.owner, s.id, s.lease)
	retireErr := s.targets.Remove(ctx, s.owner, s.id)
	return errors.Join(releaseErr, retireErr)
}

func decodeFrameImage(dataURL string) (image.Image, error) {
	encoded, ok := strings.CutPrefix(dataURL, "data:image/jpeg;base64,")
	if !ok {
		return nil, errors.New("frame is not a JPEG data URL")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode frame base64: %w", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode frame JPEG: %w", err)
	}
	return img, nil
}
