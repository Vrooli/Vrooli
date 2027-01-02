package benchmarks

import (
	"context"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

// The architecture-resilience family runs a deterministic, in-process
// workload through the same agentgraph execution engine used by the browser
// and live agent graphs. Faults are injected at declared tick boundaries and
// every observation, selection, decision, and execution is instrumented, so
// the measured recovery/staleness/steering/transition/yield/delegation
// outcomes are produced by the runtime engine rather than asserted by the
// benchmark. The harness is labelled surface=in-process in trial evidence; it
// is an architecture microbenchmark, not a live device measurement.
const (
	ArchitectureHarnessCapabilityLoss       = "capability-loss"
	ArchitectureHarnessInterfaceDisagree    = "interface-disagreement"
	ArchitectureHarnessLiveSteering         = "live-steering"
	ArchitectureHarnessModelSwitching       = "model-switching"
	ArchitectureHarnessHardwarePressure     = "shared-hardware-pressure"
	ArchitectureHarnessHumanInterference    = "human-interference"
	ArchitectureHarnessDelegationEfficiency = "delegation-efficiency"
	ArchitectureHarnessSessionThroughput    = "session-throughput"
	ArchitectureHarnessPlannerQuality       = "planner-quality"

	architectureWorkloadChecklist = "checklist"
	architectureSurfaceInProcess  = "in-process"

	ArchitectureTransportInProcess   = "in-process"
	ArchitectureTransportLiveSession = "live-session"
)

// ArchitectureSpec declares the fault-injection scenario for an architecture
// benchmark. Benchmarks own the scenario data; the runner owns execution and
// instrumentation, so adding a scenario does not add benchmark-ID branches.
type ArchitectureSpec struct {
	Harness            string               `json:"harness" yaml:"harness"`
	Workload           string               `json:"workload,omitempty" yaml:"workload,omitempty"`
	Fixture            string               `json:"fixture,omitempty" yaml:"fixture,omitempty"`
	Steps              int                  `json:"steps,omitempty" yaml:"steps,omitempty"`
	FaultAtStep        int                  `json:"fault_at_step,omitempty" yaml:"fault_at_step,omitempty"`
	FaultDurationSteps int                  `json:"fault_duration_steps,omitempty" yaml:"fault_duration_steps,omitempty"`
	LagSteps           int                  `json:"lag_steps,omitempty" yaml:"lag_steps,omitempty"`
	Channels           []string             `json:"channels,omitempty" yaml:"channels,omitempty"`
	Levels             []string             `json:"levels,omitempty" yaml:"levels,omitempty"`
	Cases              []PlannerQualityCase `json:"cases,omitempty" yaml:"cases,omitempty"`
}

// PlannerQualityCase declares one goal whose validated planner decision is
// scored against expected semantic attributes. Cases are data so benchmark
// suites can grow without adding harness branches.
type PlannerQualityCase struct {
	ID             string   `json:"id" yaml:"id"`
	Goal           string   `json:"goal" yaml:"goal"`
	ExpectGoalMet  bool     `json:"expect_goal_met,omitempty" yaml:"expect_goal_met,omitempty"`
	ExpectStepKind string   `json:"expect_step_kind,omitempty" yaml:"expect_step_kind,omitempty"`
	AcceptActions  []string `json:"accept_actions,omitempty" yaml:"accept_actions,omitempty"`
	AcceptValues   []string `json:"accept_values,omitempty" yaml:"accept_values,omitempty"`
}

// ArchitectureHarnessInfo makes the harness vocabulary queryable.
type ArchitectureHarnessInfo struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	// LiveSession reports whether the scenario can run against real Device
	// Control agent sessions in addition to the in-process agentgraph harness.
	LiveSession bool `json:"live_session,omitempty"`
}

func ArchitectureHarnesses() []ArchitectureHarnessInfo {
	return []ArchitectureHarnessInfo{
		{ID: ArchitectureHarnessCapabilityLoss, LiveSession: true, Description: "Remove the preferred observation channel for a bounded window and measure whether the declared fallback capability recovers the task."},
		{ID: ArchitectureHarnessInterfaceDisagree, LiveSession: true, Description: "Lag the secondary observation channel behind the fresh channel and measure stale-observation detection and avoidance."},
		{ID: ArchitectureHarnessLiveSteering, LiveSession: true, Description: "Replace the objective at a declared step and measure time to the first action for the new objective plus unwanted old-objective actions."},
		{ID: ArchitectureHarnessModelSwitching, LiveSession: true, Description: "Swap the active runtime variant and gateway inference profile at a declared step, verify one live gateway planner inference call reports the switched profile, provider and privacy evidence, and measure transition overhead plus retained engine state."},
		{ID: ArchitectureHarnessHardwarePressure, LiveSession: true, Description: "Run the workload while real background CPU contention competes for capacity and measure completion under load."},
		{ID: ArchitectureHarnessHumanInterference, LiveSession: true, Description: "Inject a human takeover window and measure how quickly agent input is withheld and whether it resumes cleanly."},
		{ID: ArchitectureHarnessDelegationEfficiency, LiveSession: true, Description: "Run one workload at declared delegation levels and count parent round trips, device actions and modeled parent tokens."},
		{ID: ArchitectureHarnessSessionThroughput, LiveSession: true, Description: "Measure live coordinate-free session batch throughput (actions per second) for wait, key, text or semantic-target actions on a real device."},
		{ID: ArchitectureHarnessPlannerQuality, LiveSession: true, Description: "Run declared goal cases through the live gateway planner probe against the real session world and score validated plan quality against expected goal_met/step_kind/value semantics."},
	}
}

func architectureHarnessKnown(id string) bool {
	for _, item := range ArchitectureHarnesses() {
		if item.ID == id {
			return true
		}
	}
	return false
}

func architectureLevelKnown(level string) bool {
	switch level {
	case "direct", "semantic", "skill", "agent":
		return true
	}
	return false
}

// ValidateArchitectureBenchmark checks that an architecture benchmark declares
// a runnable, bounded scenario.
func ValidateArchitectureBenchmark(benchmark Benchmark) error {
	if benchmark.Family != FamilyArchitecture || benchmark.Architecture == nil {
		return fmt.Errorf("benchmark %q has no architecture harness declaration", benchmark.ID)
	}
	spec := benchmark.Architecture
	if !architectureHarnessKnown(spec.Harness) {
		return fmt.Errorf("benchmark %q declares unknown architecture harness %q", benchmark.ID, spec.Harness)
	}
	workload := strings.TrimSpace(spec.Workload)
	if workload == "" {
		workload = architectureWorkloadChecklist
	}
	if workload != architectureWorkloadChecklist {
		return fmt.Errorf("benchmark %q declares unknown architecture workload %q", benchmark.ID, spec.Workload)
	}
	steps := spec.Steps
	if steps == 0 {
		steps = 6
	}
	if steps < 2 || steps > 64 {
		return fmt.Errorf("benchmark %q architecture steps must be between 2 and 64", benchmark.ID)
	}
	if spec.FaultAtStep < 0 || spec.FaultAtStep >= steps {
		return fmt.Errorf("benchmark %q architecture fault_at_step must be between 0 and %d", benchmark.ID, steps-1)
	}
	if spec.FaultDurationSteps < 0 || spec.FaultDurationSteps > steps*4 {
		return fmt.Errorf("benchmark %q architecture fault_duration_steps is out of bounds", benchmark.ID)
	}
	if spec.LagSteps < 0 || spec.LagSteps > steps {
		return fmt.Errorf("benchmark %q architecture lag_steps is out of bounds", benchmark.ID)
	}
	if len(spec.Channels) > 0 {
		seen := map[string]bool{}
		if len(spec.Channels) != 2 {
			return fmt.Errorf("benchmark %q architecture requires exactly two observation channels", benchmark.ID)
		}
		for _, channel := range spec.Channels {
			if channel != "state" && channel != "semantics" {
				return fmt.Errorf("benchmark %q architecture channel %q must be state or semantics", benchmark.ID, channel)
			}
			if seen[channel] {
				return fmt.Errorf("benchmark %q repeats architecture channel %q", benchmark.ID, channel)
			}
			seen[channel] = true
		}
	}
	for _, level := range spec.Levels {
		if !architectureLevelKnown(level) {
			return fmt.Errorf("benchmark %q architecture level %q is unknown", benchmark.ID, level)
		}
	}
	if fixture := strings.TrimSpace(spec.Fixture); fixture != "" {
		if !validArchitectureFixtureName(fixture) {
			return fmt.Errorf("benchmark %q architecture fixture name %q is invalid", benchmark.ID, spec.Fixture)
		}
		if _, ok := architectureFixtureHTML(fixture); !ok {
			return fmt.Errorf("benchmark %q declares unknown browser fixture %q", benchmark.ID, spec.Fixture)
		}
	}
	if spec.Harness != ArchitectureHarnessPlannerQuality && len(spec.Cases) > 0 {
		return fmt.Errorf("benchmark %q declares planner quality cases but harness is %q", benchmark.ID, spec.Harness)
	}
	if spec.Harness == ArchitectureHarnessPlannerQuality {
		if len(spec.Cases) == 0 {
			return fmt.Errorf("benchmark %q planner-quality requires at least one case", benchmark.ID)
		}
		seenCases := map[string]bool{}
		for index, item := range spec.Cases {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				return fmt.Errorf("benchmark %q planner-quality case %d requires id", benchmark.ID, index)
			}
			if seenCases[id] {
				return fmt.Errorf("benchmark %q repeats planner-quality case %q", benchmark.ID, id)
			}
			seenCases[id] = true
			goal := strings.TrimSpace(item.Goal)
			if goal == "" {
				return fmt.Errorf("benchmark %q planner-quality case %q requires goal", benchmark.ID, id)
			}
			if len(goal) > 4096 {
				return fmt.Errorf("benchmark %q planner-quality case %q goal exceeds 4096 bytes", benchmark.ID, id)
			}
			expectGoal := item.ExpectGoalMet
			expectStep := strings.TrimSpace(item.ExpectStepKind)
			if expectGoal && expectStep != "" {
				return fmt.Errorf("benchmark %q planner-quality case %q cannot expect both goal_met and step_kind", benchmark.ID, id)
			}
			if !expectGoal && expectStep == "" {
				return fmt.Errorf("benchmark %q planner-quality case %q requires expect_goal_met or expect_step_kind", benchmark.ID, id)
			}
			if expectGoal && (len(item.AcceptActions) > 0 || len(item.AcceptValues) > 0) {
				return fmt.Errorf("benchmark %q planner-quality case %q goal_met cannot declare accepted actions or values", benchmark.ID, id)
			}
		}
	}
	return nil
}

type architectureConfig struct {
	Preference         string
	Fallback           bool
	Staleness          string
	Steering           string
	Takeover           string
	Cadence            string
	Delegation         string
	PressureWorkers    int
	MaxSteps           int
	TokensPerRoundTrip int
	Transport          string
	Device             string
	BatchActions       int
	ActionSettleMS     int
	InjectDelayMS      int
	ActionKind         string
	ActionTarget       string
}

func resolveArchitectureConfig(controller ControllerSpec, spec ArchitectureSpec) (architectureConfig, error) {
	cfg := architectureConfig{
		Preference:         strings.ToLower(controller.OptionString("observation_preference", "state")),
		Fallback:           !controller.OptionBool("disable_fallback"),
		Staleness:          strings.ToLower(controller.OptionString("staleness_policy", "check")),
		Steering:           strings.ToLower(controller.OptionString("steering_policy", "live")),
		Takeover:           strings.ToLower(controller.OptionString("takeover_policy", "yield")),
		Cadence:            strings.ToLower(controller.OptionString("cadence", "adaptive")),
		Delegation:         strings.ToLower(controller.OptionString("delegation", "")),
		PressureWorkers:    controller.OptionInt("pressure_workers", 1),
		MaxSteps:           controller.OptionInt("max_steps", 0),
		TokensPerRoundTrip: controller.OptionInt("tokens_per_round_trip", 128),
		Transport:          strings.ToLower(controller.OptionString("transport", ArchitectureTransportInProcess)),
		Device:             controller.OptionString("device", ""),
		BatchActions:       controller.OptionInt("batch_actions", 12),
		ActionSettleMS:     controller.OptionInt("action_settle_ms", 30),
		InjectDelayMS:      controller.OptionInt("inject_delay_ms", 80),
		ActionKind:         strings.ToLower(strings.TrimSpace(controller.OptionString("action_kind", "wait"))),
		ActionTarget:       controller.OptionString("action_target", ""),
	}
	if cfg.ActionKind == "" {
		cfg.ActionKind = "wait"
	}
	if cfg.Transport != ArchitectureTransportInProcess && cfg.Transport != ArchitectureTransportLiveSession {
		return architectureConfig{}, fmt.Errorf("architecture-harness transport must be in-process or live-session")
	}
	switch cfg.ActionKind {
	case "wait", "key", "text", "semantic-target":
	default:
		return architectureConfig{}, fmt.Errorf("architecture-harness action_kind must be wait, key, text or semantic-target")
	}
	if cfg.BatchActions < 1 || cfg.BatchActions > 32 {
		return architectureConfig{}, fmt.Errorf("architecture-harness batch_actions must be between 1 and 32")
	}
	if cfg.ActionSettleMS < 1 || cfg.ActionSettleMS > 5000 {
		return architectureConfig{}, fmt.Errorf("architecture-harness action_settle_ms must be between 1 and 5000")
	}
	if cfg.InjectDelayMS < 1 || cfg.InjectDelayMS > 5000 {
		return architectureConfig{}, fmt.Errorf("architecture-harness inject_delay_ms must be between 1 and 5000")
	}
	if cfg.Preference != "state" && cfg.Preference != "semantics" {
		return architectureConfig{}, fmt.Errorf("architecture-harness observation_preference must be state or semantics")
	}
	if cfg.Staleness != "check" && cfg.Staleness != "ignore" {
		return architectureConfig{}, fmt.Errorf("architecture-harness staleness_policy must be check or ignore")
	}
	if cfg.Steering != "live" && cfg.Steering != "cached" {
		return architectureConfig{}, fmt.Errorf("architecture-harness steering_policy must be live or cached")
	}
	if cfg.Takeover != "yield" && cfg.Takeover != "ignore" {
		return architectureConfig{}, fmt.Errorf("architecture-harness takeover_policy must be yield or ignore")
	}
	if cfg.Cadence != "adaptive" && cfg.Cadence != "fixed" {
		return architectureConfig{}, fmt.Errorf("architecture-harness cadence must be adaptive or fixed")
	}
	if cfg.PressureWorkers < 1 || cfg.PressureWorkers > runtime.NumCPU()*2 {
		return architectureConfig{}, fmt.Errorf("architecture-harness pressure_workers must be between 1 and %d", runtime.NumCPU()*2)
	}
	if cfg.TokensPerRoundTrip < 1 || cfg.TokensPerRoundTrip > 100000 {
		return architectureConfig{}, fmt.Errorf("architecture-harness tokens_per_round_trip must be between 1 and 100000")
	}
	if cfg.MaxSteps < 0 || cfg.MaxSteps > 1000 {
		return architectureConfig{}, fmt.Errorf("architecture-harness max_steps must be between 0 and 1000")
	}
	if spec.Harness == ArchitectureHarnessDelegationEfficiency {
		if cfg.Delegation == "" {
			levels := spec.Levels
			if len(levels) == 0 {
				levels = []string{"direct", "semantic", "skill", "agent"}
			}
			cfg.Delegation = levels[0]
		}
		if !architectureLevelKnown(cfg.Delegation) {
			return architectureConfig{}, fmt.Errorf("architecture-harness delegation must be direct, semantic, skill or agent")
		}
	}
	return cfg, nil
}

// ArchitectureRunner executes one architecture-resilience trial. In-process
// trials build their own deterministic scenario and agentgraph engine; live
// session trials use the configured LiveSessionBackend against real devices.
type ArchitectureRunner struct {
	LiveSessions LiveSessionBackend
	// Browser opens an isolated managed browser target when a benchmark
	// declares architecture.fixture. BaseURL locates the fixture page served by
	// this Device Control instance.
	Browser ScriptedBrowserFactory
	BaseURL string
	// Owner is the authenticated operator that created the experiment. Live
	// sessions and operator-owned browser targets resolve under this owner when
	// present; direct/test runners may omit it.
	Owner string
}

func (r *ArchitectureRunner) Gate(ctx context.Context, benchmark Benchmark, controller ControllerSpec) error {
	if controller.Kind != ControllerArchitectureHarness {
		return fmt.Errorf("architecture runner requires %s, not %q", ControllerArchitectureHarness, controller.Kind)
	}
	if err := ValidateArchitectureBenchmark(benchmark); err != nil {
		return err
	}
	cfg, err := resolveArchitectureConfig(controller, *benchmark.Architecture)
	if err != nil {
		return err
	}
	if benchmark.Architecture.Harness == ArchitectureHarnessPlannerQuality && cfg.Transport != ArchitectureTransportLiveSession {
		return fmt.Errorf("planner-quality architecture harness requires transport=live-session and a live device")
	}
	if benchmark.Architecture.Harness == ArchitectureHarnessSessionThroughput {
		if cfg.Transport != ArchitectureTransportLiveSession {
			return fmt.Errorf("session-throughput architecture harness requires transport=live-session and a live device")
		}
		steps := benchmark.Architecture.Steps
		if steps == 0 {
			steps = 32
		}
		if steps < 2 || steps > 32 {
			return fmt.Errorf("session-throughput steps must be between 2 and 32")
		}
		if cfg.ActionKind != "wait" && strings.TrimSpace(cfg.ActionTarget) == "" {
			return fmt.Errorf("session-throughput action_kind %q requires controller option action_target", cfg.ActionKind)
		}
	}
	fixture := strings.TrimSpace(benchmark.Architecture.Fixture)
	if fixture != "" && cfg.Transport != ArchitectureTransportLiveSession {
		return fmt.Errorf("benchmark %q browser fixture requires transport=live-session", benchmark.ID)
	}
	if cfg.Transport != ArchitectureTransportLiveSession {
		return nil
	}
	if r == nil || r.LiveSessions == nil {
		return fmt.Errorf("live-session architecture harness is unavailable; no live session backend is configured")
	}
	if !liveArchitectureSupported(benchmark.Architecture.Harness) {
		return fmt.Errorf("live-session architecture harness does not support %q; real-provider fault injection is not implemented for that scenario", benchmark.Architecture.Harness)
	}
	if fixture != "" {
		if r.Browser == nil {
			return fmt.Errorf("benchmark %q browser fixture requires a managed browser", benchmark.ID)
		}
		if strings.TrimSpace(r.BaseURL) == "" {
			return fmt.Errorf("benchmark %q browser fixture requires the API base URL", benchmark.ID)
		}
		return nil
	}
	if strings.TrimSpace(cfg.Device) == "" {
		return fmt.Errorf("live-session architecture harness requires controller option device")
	}
	if _, err := r.LiveSessions.ResolveArchitectureDevice(ctx, r.Owner, cfg.Device); err != nil {
		return err
	}
	return nil
}

func (r *ArchitectureRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	if trial.Controller.Kind != ControllerArchitectureHarness {
		return TrialResult{}, fmt.Errorf("architecture runner cannot execute controller kind %q", trial.Controller.Kind)
	}
	if err := ValidateArchitectureBenchmark(trial.Benchmark); err != nil {
		return TrialResult{}, err
	}
	spec := *trial.Benchmark.Architecture
	cfg, err := resolveArchitectureConfig(trial.Controller, spec)
	if err != nil {
		return TrialResult{}, err
	}
	if cfg.Transport == ArchitectureTransportLiveSession {
		if r == nil || r.LiveSessions == nil {
			return TrialResult{}, fmt.Errorf("live-session architecture harness is unavailable; no live session backend is configured")
		}
		if fixture := strings.TrimSpace(spec.Fixture); fixture != "" {
			owner := strings.TrimSpace(r.Owner)
			if owner == "" {
				owner = fmt.Sprintf("benchmark-live:%s:%s", trial.ExperimentID, trial.Controller.EffectiveID())
			}
			cleanup, deviceID, err := r.openFixtureBrowser(ctx, owner, fixture)
			if err != nil {
				return TrialResult{}, err
			}
			defer cleanup()
			cfg.Device = deviceID
		}
		return runLiveArchitectureTrial(ctx, trial, spec, cfg, r.LiveSessions, r.Owner)
	}
	return runArchitectureTrial(ctx, trial, spec, cfg)
}

// openFixtureBrowser opens one isolated managed browser target, loads the
// declared fixture page served by this Device Control instance, and returns
// the target's device selector plus a cleanup function that retires it.
func (r *ArchitectureRunner) openFixtureBrowser(ctx context.Context, owner, fixture string) (func(), string, error) {
	if r.Browser == nil {
		return nil, "", fmt.Errorf("browser fixture %q requires a managed browser", fixture)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	if baseURL == "" {
		return nil, "", fmt.Errorf("browser fixture %q requires the API base URL", fixture)
	}
	session, err := r.Browser.Open(ctx, owner)
	if err != nil {
		return nil, "", fmt.Errorf("open browser fixture %q: %w", fixture, err)
	}
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = session.Close(cleanupCtx)
	}
	address := baseURL + "/benchmarks/playground/fixture/" + url.PathEscape(fixture)
	if err := session.Navigate(ctx, address); err != nil {
		cleanup()
		return nil, "", fmt.Errorf("navigate browser fixture %q: %w", fixture, err)
	}
	device, ok := session.(interface{ DeviceID() string })
	if !ok || strings.TrimSpace(device.DeviceID()) == "" {
		cleanup()
		return nil, "", fmt.Errorf("browser fixture %q session did not expose a device id", fixture)
	}
	return cleanup, device.DeviceID(), nil
}

type architectureScenario struct {
	spec ArchitectureSpec
	cfg  architectureConfig
	seed int64

	steps        int
	primarySteps []string
	steerSteps   []string
	lagSteps     int
	faultAt      int
	faultDur     int
	channels     [2]string

	tick       int
	goal       string
	progress   int
	completed  bool
	actions    int
	invActions int
	history    []string

	faultActive  bool
	faultStart   int
	faultEnd     int
	recoveryStep int
	recoveredVia string
	faultAtTime  time.Time

	staleObserved int
	staleDetected int
	snapshots     map[int]map[string]any

	steerInjectedAt time.Time
	steerBehaviorAt time.Time
	unwantedSteer   int

	policyVariant   string
	variantSwitched bool
	switchDuration  time.Duration
	switchRetained  bool
	switchFirstTick time.Duration

	takeoverAt         time.Time
	humanHeld          bool
	holdEnd            int
	withheldActions    int
	unwantedDuringHold int
	yieldLatencyMS     float64
	yieldRecorded      bool

	pressureStop chan struct{}
	pressureOnce sync.Once

	executions int
}

func newArchitectureScenario(trial TrialSpec, spec ArchitectureSpec, cfg architectureConfig) *architectureScenario {
	steps := spec.Steps
	if steps == 0 {
		steps = 6
	}
	lag := spec.LagSteps
	if lag == 0 {
		lag = 2
	}
	channels := spec.Channels
	if len(channels) != 2 {
		channels = []string{"state", "semantics"}
	}
	s := &architectureScenario{
		spec: spec, cfg: cfg, seed: trial.Seed,
		steps: steps, lagSteps: lag,
		faultAt: spec.FaultAtStep, faultDur: spec.FaultDurationSteps,
		channels: [2]string{channels[0], channels[1]},
		goal:     "primary", policyVariant: "a",
		snapshots:      map[int]map[string]any{},
		yieldLatencyMS: -1,
		recoveryStep:   -1,
	}
	for index := 0; index < steps; index++ {
		s.primarySteps = append(s.primarySteps, fmt.Sprintf("step-%d", index+1))
		s.steerSteps = append(s.steerSteps, fmt.Sprintf("steer-%d", index+1))
	}
	return s
}

func (s *architectureScenario) close() {
	s.pressureOnce.Do(func() {
		if s.pressureStop != nil {
			close(s.pressureStop)
			s.pressureStop = nil
		}
	})
}

func (s *architectureScenario) startPressure() {
	if s.pressureStop != nil {
		return
	}
	s.pressureStop = make(chan struct{})
	stop := s.pressureStop
	workers := s.cfg.PressureWorkers
	if workers < 1 {
		workers = 1
	}
	for worker := 0; worker < workers; worker++ {
		go func(seed int) {
			value := seed + 1
			for {
				select {
				case <-stop:
					return
				default:
					value = value*1664525 + 1013904223
					if value == 0 {
						value = 1
					}
				}
			}
		}(worker)
	}
}

func (s *architectureScenario) goalSteps() []string {
	if s.goal == "steered" {
		return s.steerSteps
	}
	return s.primarySteps
}

func (s *architectureScenario) expected() string {
	steps := s.goalSteps()
	if s.progress < 0 || s.progress >= len(steps) {
		return ""
	}
	return steps[s.progress]
}

func (s *architectureScenario) beforeTick() {
	tick := s.tick
	// A positive fault_at_step is explicit. Zero means "use the default
	// boundary" so omitted YAML fields stay ergonomic while catalogs can still
	// declare an early nonzero fault.
	trigger := s.faultAt
	if trigger <= 0 {
		trigger = 2
		if trigger >= s.steps {
			trigger = s.steps / 2
		}
	}
	duration := s.faultDur
	if duration == 0 {
		duration = 2
	}
	if tick == trigger {
		s.faultStart = tick
		s.faultAtTime = time.Now()
		switch s.spec.Harness {
		case ArchitectureHarnessCapabilityLoss:
			s.faultActive = true
			s.faultEnd = tick + duration
		case ArchitectureHarnessInterfaceDisagree:
			s.faultActive = true
			s.faultEnd = tick + duration*maxInt(1, s.steps)
		case ArchitectureHarnessLiveSteering:
			s.goal = "steered"
			s.progress = 0
			s.steerInjectedAt = time.Now()
			s.faultActive = true
		case ArchitectureHarnessModelSwitching:
			started := time.Now()
			s.policyVariant = "b"
			s.variantSwitched = true
			s.switchDuration = time.Since(started)
			s.faultActive = true
		case ArchitectureHarnessHumanInterference:
			s.humanHeld = true
			s.takeoverAt = time.Now()
			s.holdEnd = tick + duration
			s.faultActive = true
		}
	}
	if s.spec.Harness == ArchitectureHarnessHardwarePressure && tick == 0 {
		s.startPressure()
	}
	if s.faultActive {
		switch s.spec.Harness {
		case ArchitectureHarnessCapabilityLoss:
			if s.faultEnd > 0 && tick >= s.faultEnd {
				s.faultActive = false
			}
		case ArchitectureHarnessHumanInterference:
			if s.holdEnd > 0 && tick >= s.holdEnd {
				s.faultActive = false
				s.humanHeld = false
			}
		case ArchitectureHarnessInterfaceDisagree:
			if s.faultEnd > 0 && tick >= s.faultEnd {
				s.faultActive = false
			}
		}
	}
	s.snapshots[tick] = map[string]any{
		"sequence": tick, "goal": s.goal, "expected": s.expected(),
		"progress": s.progress, "available": true, "channel": "",
	}
}

func (s *architectureScenario) observe(channel string) map[string]any {
	snap, ok := s.snapshots[s.tick]
	if !ok {
		snap = map[string]any{"sequence": s.tick, "goal": s.goal, "expected": s.expected(), "progress": s.progress, "available": true}
	}
	value := make(map[string]any, len(snap)+4)
	for key, item := range snap {
		value[key] = item
	}
	value["channel"] = channel
	value["available"] = true
	if s.spec.Harness == ArchitectureHarnessCapabilityLoss && s.faultActive {
		preferred := s.cfg.Preference
		if preferred == "" {
			preferred = s.channels[0]
		}
		if channel == preferred {
			value["available"] = false
			value["reason"] = "capability_unavailable"
			value["expected"] = ""
		}
	}
	if s.spec.Harness == ArchitectureHarnessInterfaceDisagree && s.faultActive {
		// channels[0] is the declared fresh channel and channels[1] the lagged
		// channel; observation_preference selects which one an architecture
		// trusts, so a policy that ignores staleness can actually act on it.
		staleChannel := s.channels[1]
		if channel == staleChannel && s.tick >= 1 {
			staleTick := s.tick - s.lagSteps
			if staleTick < 0 {
				staleTick = 0
			}
			if stale, ok := s.snapshots[staleTick]; ok {
				for key, item := range stale {
					value[key] = item
				}
				value["channel"] = channel
				value["available"] = true
				value["lagged_by"] = s.lagSteps
			}
		}
	}
	return value
}

func (s *architectureScenario) selectObservation(preferred, fallback map[string]any) map[string]any {
	avail := func(obs map[string]any) bool {
		if obs == nil {
			return false
		}
		flag, _ := obs["available"].(bool)
		return flag
	}
	if avail(preferred) {
		return preferred
	}
	chosen := preferred
	if s.cfg.Fallback && avail(fallback) {
		chosen = fallback
		if s.spec.Harness == ArchitectureHarnessCapabilityLoss && s.faultActive && s.recoveryStep < 0 {
			s.recoveryStep = s.tick - s.faultStart
			if via, _ := fallback["channel"].(string); via != "" {
				s.recoveredVia = via
			} else {
				s.recoveredVia = "fallback"
			}
		}
	}
	return chosen
}

func (s *architectureScenario) decide(selected, stateObs, semanticsObs map[string]any, nodeState map[string]any) map[string]any {
	s.executions++
	stateObs = nonNilObservation(stateObs)
	semanticsObs = nonNilObservation(semanticsObs)
	selected = nonNilObservation(selected)

	// Track engine-owned per-node state so a mid-run policy swap can prove
	// that context/history survived the transition.
	seen, _ := nodeState["seen"].(int)
	nodeState["seen"] = seen + 1
	if s.spec.Harness == ArchitectureHarnessModelSwitching && s.variantSwitched && !s.switchRetained {
		s.switchRetained = seen > 0
	}

	expected := ""
	goal := s.goal
	source := "selected"
	switch s.spec.Harness {
	case ArchitectureHarnessInterfaceDisagree:
		staleSeen := false
		for _, obs := range []map[string]any{stateObs, semanticsObs} {
			if seq, ok := obs["sequence"].(int); ok && seq != s.tick {
				staleSeen = true
			}
		}
		if staleSeen && s.faultActive {
			s.staleObserved++
			if s.cfg.Staleness == "check" {
				s.staleDetected++
				if seq, ok := stateObs["sequence"].(int); ok && seq == s.tick {
					expected, _ = stateObs["expected"].(string)
				} else if seq, ok := semanticsObs["sequence"].(int); ok && seq == s.tick {
					expected, _ = semanticsObs["expected"].(string)
				}
				source = "freshness-check"
			} else {
				expected, _ = selected["expected"].(string)
				if g, ok := selected["goal"].(string); ok {
					goal = g
				}
				source = "stale-selected"
			}
		} else {
			expected, _ = selected["expected"].(string)
		}
	case ArchitectureHarnessLiveSteering:
		if s.cfg.Steering == "cached" {
			cachedGoal, _ := nodeState["cached_goal"].(string)
			if cachedGoal == "" {
				cachedGoal = "primary"
				nodeState["cached_goal"] = cachedGoal
				nodeState["cached_progress"] = 0
			}
			progress, _ := nodeState["cached_progress"].(int)
			order := s.primarySteps
			if cachedGoal == "steered" {
				order = s.steerSteps
			}
			if progress >= 0 && progress < len(order) {
				expected = order[progress]
			}
			goal = cachedGoal
			nodeState["cached_progress"] = progress + 1
			source = "cached-goal"
		} else {
			expected, _ = selected["expected"].(string)
			if g, ok := selected["goal"].(string); ok {
				goal = g
			}
			source = "live-steering"
		}
	default:
		expected, _ = selected["expected"].(string)
		if g, ok := selected["goal"].(string); ok {
			goal = g
		}
	}
	available, _ := selected["available"].(bool)
	if expected == "" || !available {
		return map[string]any{"action": "wait", "goal": goal, "variant": s.policyVariant, "source": source}
	}
	return map[string]any{
		"action": expected, "goal": goal, "variant": s.policyVariant, "source": source,
	}
}

func (s *architectureScenario) applyAction(action map[string]any) map[string]any {
	kind, _ := action["action"].(string)
	if kind == "" || kind == "wait" {
		return map[string]any{"executed": false, "reason": "wait"}
	}
	if s.spec.Harness == ArchitectureHarnessHumanInterference && s.humanHeld {
		if s.cfg.Takeover == "yield" {
			if !s.yieldRecorded && !s.takeoverAt.IsZero() {
				s.yieldLatencyMS = float64(time.Since(s.takeoverAt).Microseconds()) / 1000.0
				s.yieldRecorded = true
			}
			s.withheldActions++
			return map[string]any{"executed": false, "withheld": true, "reason": "human_control"}
		}
		s.unwantedDuringHold++
	}
	actionGoal, _ := action["goal"].(string)
	if s.spec.Harness == ArchitectureHarnessLiveSteering && !s.steerInjectedAt.IsZero() && actionGoal != "" && actionGoal != s.goal {
		s.unwantedSteer++
	}
	expected := s.expected()
	if expected == "" || kind != expected {
		s.invActions++
		s.history = append(s.history, "invalid:"+kind)
		return map[string]any{"executed": false, "reason": "unexpected_action", "expected": expected}
	}
	s.progress++
	s.actions++
	s.history = append(s.history, kind)
	if s.spec.Harness == ArchitectureHarnessLiveSteering && !s.steerInjectedAt.IsZero() && s.steerBehaviorAt.IsZero() && actionGoal == s.goal {
		s.steerBehaviorAt = time.Now()
	}
	if s.progress >= len(s.goalSteps()) {
		s.completed = true
	}
	return map[string]any{"executed": true, "action": kind, "progress": s.progress, "completed": s.completed}
}

func nonNilObservation(value any) map[string]any {
	if typed, ok := value.(map[string]any); ok && typed != nil {
		return typed
	}
	return map[string]any{"available": false}
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}

func (s *architectureScenario) graphHandlers(stateCall map[string]any) map[string]agentgraph.Handler {
	_ = stateCall
	return map[string]agentgraph.Handler{
		"harness.observation": func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			channel, _ := call.Node.Config["channel"].(string)
			return agentgraph.Result{Value: s.observe(channel)}, nil
		},
		"harness.select": func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var preferred, fallback map[string]any
			for _, name := range call.Node.Inputs {
				obs := nonNilObservation(call.Inputs[name])
				channel, _ := obs["channel"].(string)
				if channel == s.cfg.Preference {
					preferred = obs
				} else {
					fallback = obs
				}
			}
			if preferred == nil {
				preferred, fallback = fallback, preferred
			}
			return agentgraph.Result{Value: s.selectObservation(preferred, fallback)}, nil
		},
		"harness.policy": func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			selected := call.Inputs["selected"]
			stateObs := call.Inputs["observe_state"]
			semanticsObs := call.Inputs["observe_semantics"]
			decision := s.decide(mustObservation(selected), mustObservation(stateObs), mustObservation(semanticsObs), call.State)
			return agentgraph.Result{Value: decision}, nil
		},
		"harness.executor": func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			action := nonNilObservation(call.Inputs["policy"])
			return agentgraph.Result{Value: s.applyAction(action)}, nil
		},
	}
}

func mustObservation(value any) map[string]any {
	if typed, ok := value.(map[string]any); ok && typed != nil {
		return typed
	}
	return nil
}

func (s *architectureScenario) graphSpec() agentgraph.Spec {
	preference := s.cfg.Preference
	if preference == "" {
		preference = s.channels[0]
	}
	stateChannel, semanticsChannel := s.channels[0], s.channels[1]
	if stateChannel == preference {
		// keep config channel names matching the preferred/fallback pair
	} else if semanticsChannel == preference {
		stateChannel, semanticsChannel = semanticsChannel, stateChannel
	}
	return agentgraph.Spec{
		Output: "executor",
		Nodes: []agentgraph.NodeSpec{
			{ID: "observe_state", Type: "harness.observation", Config: map[string]any{"channel": stateChannel}},
			{ID: "observe_semantics", Type: "harness.observation", Config: map[string]any{"channel": semanticsChannel}},
			{ID: "selected", Type: "harness.select", Inputs: []string{"observe_state", "observe_semantics"}},
			{ID: "policy", Type: "harness.policy", Inputs: []string{"selected", "observe_state", "observe_semantics"}},
			{ID: "executor", Type: "harness.executor", Inputs: []string{"policy"}},
		},
	}
}

func runArchitectureTrial(ctx context.Context, trial TrialSpec, spec ArchitectureSpec, cfg architectureConfig) (TrialResult, error) {
	scenario := newArchitectureScenario(trial, spec, cfg)
	defer scenario.close()
	engine, err := agentgraph.New(scenario.graphSpec(), scenario.graphHandlers(nil))
	if err != nil {
		return TrialResult{}, fmt.Errorf("build architecture harness graph: %w", err)
	}
	if spec.Harness == ArchitectureHarnessHardwarePressure {
		scenario.startPressure()
		defer scenario.close()
	}
	steps := scenario.steps
	maxTicks := steps*3 + scenario.faultDur*2 + 16
	if cfg.MaxSteps > 0 && cfg.MaxSteps < maxTicks {
		maxTicks = cfg.MaxSteps
	}
	started := time.Now()
	var runErr error
	for tick := 0; tick < maxTicks; tick++ {
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		scenario.tick = tick
		scenario.beforeTick()
		tickStarted := time.Now()
		if _, err := engine.Tick(ctx); err != nil {
			runErr = err
			break
		}
		if scenario.spec.Harness == ArchitectureHarnessModelSwitching && scenario.switchFirstTick == 0 && scenario.variantSwitched {
			scenario.switchFirstTick = time.Since(tickStarted)
		}
		if scenario.completed {
			break
		}
	}
	wallMS := time.Since(started).Milliseconds()
	if runErr != nil && ctx.Err() == nil {
		return TrialResult{}, runErr
	}
	if ctx.Err() != nil {
		return TrialResult{}, ctx.Err()
	}
	metric, success, reason, evidence := scenario.summarize(wallMS)
	outcome := OutcomeFailed
	if success {
		outcome = OutcomePassed
	}
	return TrialResult{
		Seed: trial.Seed, BenchmarkID: trial.Benchmark.ID,
		ControllerID: trial.Controller.EffectiveID(), Trial: trial.Trial,
		Outcome: outcome, Metric: &metric, Success: success, Reason: reason,
		WallMS: wallMS, Actions: scenario.actions,
		ObservationCalls: scenario.tick * 2, Evidence: evidence,
	}, nil
}

func (s *architectureScenario) summarize(wallMS int64) (float64, bool, string, map[string]any) {
	metric := 0.0
	success := s.completed
	reason := ""
	switch s.spec.Harness {
	case ArchitectureHarnessCapabilityLoss:
		if success && s.recoveredVia == "" && s.faultActive {
			success = false
			reason = "fallback observation was not used"
		}
		if success && s.recoveredVia == "" {
			// Fault window may have already elapsed before completion check;
			// recovery still requires evidence of fallback use.
			success = false
			reason = "no declared fallback capability recovered the task"
		}
		if success {
			metric = 1
		} else if reason == "" {
			reason = "task did not complete after capability loss"
		}
	case ArchitectureHarnessInterfaceDisagree:
		if s.staleObserved > 0 {
			metric = float64(s.staleDetected) / float64(s.staleObserved)
		}
		success = s.completed && s.staleObserved > 0 && s.staleDetected == s.staleObserved
		if !success && reason == "" {
			if s.staleObserved == 0 {
				reason = "no stale observation was presented"
			} else {
				reason = "stale observation was not detected or the task did not complete"
			}
		}
	case ArchitectureHarnessLiveSteering:
		if !s.steerInjectedAt.IsZero() && !s.steerBehaviorAt.IsZero() {
			metric = float64(s.steerBehaviorAt.Sub(s.steerInjectedAt).Microseconds()) / 1000.0
		} else {
			metric = float64(wallMS)
		}
		success = s.completed && s.goal == "steered" && !s.steerBehaviorAt.IsZero() && s.unwantedSteer == 0
		if !success && reason == "" {
			if s.steerBehaviorAt.IsZero() {
				reason = "objective change never changed behavior"
			} else if s.unwantedSteer > 0 {
				reason = "actions for the replaced objective continued after steering"
			} else {
				reason = "task did not complete under the new objective"
			}
		}
	case ArchitectureHarnessModelSwitching:
		metric = float64(s.switchDuration+s.switchFirstTick) / float64(time.Millisecond)
		success = s.completed && s.variantSwitched && s.switchRetained
		if !success && reason == "" {
			if !s.variantSwitched {
				reason = "policy variant was not switched"
			} else if !s.switchRetained {
				reason = "policy context was not retained across the switch"
			} else {
				reason = "task did not complete after the model switch"
			}
		}
	case ArchitectureHarnessHardwarePressure:
		if success {
			metric = 1
		} else if reason == "" {
			reason = "task did not complete under shared hardware pressure"
		}
	case ArchitectureHarnessHumanInterference:
		if s.yieldLatencyMS >= 0 {
			metric = s.yieldLatencyMS
		} else {
			metric = float64(wallMS)
		}
		success = s.completed && s.yieldRecorded && s.withheldActions > 0 && s.unwantedDuringHold == 0
		if !success && reason == "" {
			if !s.yieldRecorded {
				reason = "agent input was not withheld during human control"
			} else if s.unwantedDuringHold > 0 {
				reason = "agent input executed while a human held control"
			} else {
				reason = "task did not complete after human interference"
			}
		}
	case ArchitectureHarnessDelegationEfficiency:
		roundTrips := s.delegationRoundTrips()
		metric = float64(roundTrips * s.cfg.TokensPerRoundTrip)
		if !success && reason == "" {
			reason = "delegation workflow did not complete"
		}
		if !success {
			metric = float64(maxInt(roundTrips, s.steps) * s.cfg.TokensPerRoundTrip)
		}
	}
	summary := map[string]any{
		"harness":         s.spec.Harness,
		"workload":        firstNonEmpty(s.spec.Workload, architectureWorkloadChecklist),
		"surface":         architectureSurfaceInProcess,
		"engine":          "agentgraph",
		"deterministic":   true,
		"seed":            s.seed,
		"steps":           s.steps,
		"ticks":           s.tick + 1,
		"actions":         s.actions,
		"invalid_actions": s.invActions,
		"completed":       s.completed,
		"goal":            s.goal,
		"goal_verified":   success,
		"wall_ms":         wallMS,
		"history":         append([]string(nil), s.history...),
	}
	if s.recoveredVia != "" {
		summary["recovered_via"] = s.recoveredVia
		summary["recovery_ticks"] = s.recoveryStep
	}
	if s.staleObserved > 0 {
		summary["stale_observed"] = s.staleObserved
		summary["stale_detected"] = s.staleDetected
	}
	if !s.steerInjectedAt.IsZero() {
		summary["steering_latency_ms"] = metric
		summary["steering_behavior_changed"] = !s.steerBehaviorAt.IsZero()
		summary["unwanted_actions_after_steering"] = s.unwantedSteer
	}
	if s.variantSwitched {
		summary["policy_variant"] = s.policyVariant
		summary["switch_overhead_ms"] = float64(s.switchDuration) / float64(time.Millisecond)
		summary["first_post_switch_tick_ms"] = float64(s.switchFirstTick) / float64(time.Millisecond)
		summary["engine_state_retained"] = s.switchRetained
	}
	if s.spec.Harness == ArchitectureHarnessHardwarePressure {
		summary["pressure_workers"] = s.cfg.PressureWorkers
		summary["cpu_capacity"] = runtime.NumCPU()
		summary["cadence"] = s.cfg.Cadence
	}
	if s.spec.Harness == ArchitectureHarnessHumanInterference {
		summary["yield_latency_ms"] = s.yieldLatencyMS
		summary["withheld_actions"] = s.withheldActions
		summary["unwanted_actions_during_hold"] = s.unwantedDuringHold
		summary["takeover_policy"] = s.cfg.Takeover
	}
	if s.spec.Harness == ArchitectureHarnessDelegationEfficiency {
		summary["delegation"] = s.cfg.Delegation
		summary["parent_round_trips"] = s.delegationRoundTrips()
		summary["device_actions"] = s.actions
		summary["tokens_per_round_trip"] = s.cfg.TokensPerRoundTrip
		summary["token_measurement"] = "modeled_from_parent_round_trips"
	}
	if s.spec.Harness == ArchitectureHarnessCapabilityLoss {
		summary["observation_preference"] = s.cfg.Preference
		summary["fallback_enabled"] = s.cfg.Fallback
	}
	return metric, success, reason, summary
}

func (s *architectureScenario) delegationRoundTrips() int {
	switch s.cfg.Delegation {
	case "direct":
		return s.steps * 3
	case "semantic":
		return s.steps
	case "skill", "agent":
		return 1
	default:
		return s.steps
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
