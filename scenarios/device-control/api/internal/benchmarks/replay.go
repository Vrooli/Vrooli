package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

const replayMaxPredictions = 64

// ReplayDetectorInfo is the declared vocabulary of offline perception
// detectors. A detector is a pure frame -> positive/negative decision; replay
// scores it against recorded oracle labels without a browser or device.
type ReplayDetectorInfo struct {
	ID            string `json:"id"`
	Fixture       string `json:"fixture"`
	Description   string `json:"description"`
	PositiveLabel string `json:"positive_label"`
	NegativeLabel string `json:"negative_label"`
}

type replayDetector struct {
	ReplayDetectorInfo
	classify func(image.Image) bool
}

func replayDetectors() []replayDetector {
	return []replayDetector{
		{
			ReplayDetectorInfo: ReplayDetectorInfo{
				ID: "green-target", Fixture: "reaction-time",
				Description:   "Classify a fixed 800x600 playground frame as ready when the target region is green.",
				PositiveLabel: "ready", NegativeLabel: "not_ready",
			},
			classify: isReadyGreen,
		},
		{
			ReplayDetectorInfo: ReplayDetectorInfo{
				ID: "brown-mole", Fixture: "whack-a-mole",
				Description:   "Detect the brown mole sprite in a fixed 800x600 whack-a-mole frame.",
				PositiveLabel: "mole", NegativeLabel: "empty",
			},
			classify: func(img image.Image) bool {
				_, _, ok := DetectMole(img)
				return ok
			},
		},
	}
}

// ReplayDetectors is the declared detector vocabulary returned with the
// benchmark catalog.
func ReplayDetectors() []ReplayDetectorInfo {
	detectors := replayDetectors()
	out := make([]ReplayDetectorInfo, 0, len(detectors))
	for _, detector := range detectors {
		out = append(out, detector.ReplayDetectorInfo)
	}
	return out
}

// ReplayPolicyInfo declares a turn-based policy that can be scored offline over
// recorded fixture states. Policies are pure state -> action choices.
type ReplayPolicyInfo struct {
	ID          string `json:"id"`
	Fixture     string `json:"fixture"`
	Description string `json:"description"`
}

type replayPolicy struct {
	ReplayPolicyInfo
	decide func(state map[string]any) (map[string]any, error)
}

func replayPolicies() []replayPolicy {
	return []replayPolicy{
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-2048", Fixture: "2048",
				Description: "Run the deterministic expectimax 2048 policy on the recorded grid.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				grid, ok := parseGrid2048(state["grid"])
				if !ok {
					return nil, fmt.Errorf("2048 observation has an invalid grid")
				}
				direction := choose2048Move(grid)
				if direction == "" {
					return nil, fmt.Errorf("2048 has no legal move in an active game")
				}
				return map[string]any{"action": strings.ToLower(strings.TrimPrefix(direction, "Arrow"))}, nil
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "deduction-minesweeper", Fixture: "minesweeper",
				Description: "Run constraint deduction with lowest-risk fallback on the recorded board.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				revealed, ok := parseMineGrid(state["revealed"])
				if !ok {
					return nil, fmt.Errorf("minesweeper observation has an invalid revealed grid")
				}
				rows, cols := len(revealed), len(revealed[0])
				flagged, ok := parseBoolGrid(state["flagged"], rows, cols)
				if !ok {
					flagged = make([][]bool, rows)
					for index := range flagged {
						flagged[index] = make([]bool, cols)
					}
				}
				move, _, ok := chooseMinesweeperMoveWithConfidence(revealed, flagged)
				if !ok {
					return nil, fmt.Errorf("minesweeper has no legal move in an active game")
				}
				name := "reveal"
				if move.flag {
					name = "flag"
				}
				return map[string]any{"action": name, "row": move.r, "col": move.c}, nil
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-snake", Fixture: "snake",
				Description: "Run BFS-to-food with flood-fill safety on the recorded snake state.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				cells, ok := parseSnakeCells(state["snake"])
				if !ok || len(cells) == 0 {
					return map[string]any{"action": "wait"}, nil
				}
				foodX, foodY, _ := dataPoint(state, "food")
				food := snakeCell{X: int(foodX), Y: int(foodY)}
				current := dataString(state, "direction")
				desired := chooseSnakeDirection(int(dataFloat(state, "grid_w")), int(dataFloat(state, "grid_h")), cells, food, current)
				if desired == "" || desired == current {
					return map[string]any{"action": "wait"}, nil
				}
				return map[string]any{"action": desired}, nil
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-chrome-dino", Fixture: "chrome-dino",
				Description: "Jump when the nearest obstacle is within the recorded jump distance.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				if !dataBool(state, "on_ground") {
					return map[string]any{"action": "wait"}, nil
				}
				obstacles, _ := state["obstacles"].([]any)
				gap := math.Inf(1)
				for _, raw := range obstacles {
					obstacle, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					x := dataFloat(obstacle, "x")
					width := dataFloat(obstacle, "w")
					distance := x - 120
					if x+width >= 120 && distance >= 0 && distance < gap {
						gap = distance
					}
				}
				if gap <= 92 {
					return map[string]any{"action": "space"}, nil
				}
				return map[string]any{"action": "wait"}, nil
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-flappy-bird", Fixture: "flappy-bird",
				Description: "Flap when the bird is below the next pipe gap center.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				birdY := dataFloat(state, "bird_y")
				target := 300.0
				if pipes, ok := state["pipes"].([]any); ok {
					bestX := math.Inf(1)
					for _, raw := range pipes {
						pipe, ok := raw.(map[string]any)
						if !ok {
							continue
						}
						x := dataFloat(pipe, "x")
						if x+dataFloat(pipe, "w") < 150 {
							continue
						}
						if x < bestX {
							bestX = x
							target = dataFloat(pipe, "gap_y") + dataFloat(pipe, "gap_h")/2
						}
					}
				}
				if birdY > target+16 {
					return map[string]any{"action": "space"}, nil
				}
				return map[string]any{"action": "wait"}, nil
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-pong", Fixture: "pong",
				Description: "Predict the ball bounce and press toward the intercept within 14 px.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				ball, ok := state["ball"].(map[string]any)
				if !ok {
					return map[string]any{"action": "wait"}, nil
				}
				ballX := dataFloat(ball, "x")
				ballY := dataFloat(ball, "y")
				vx := dataFloat(ball, "vx")
				vy := dataFloat(ball, "vy")
				ballSize := dataFloat(state, "ball_size")
				if ballSize <= 0 {
					ballSize = 20
				}
				paddleX := dataFloat(state, "paddle_x")
				paddleW := dataFloat(state, "paddle_w")
				paddleH := dataFloat(state, "paddle_h")
				paddleY := dataFloat(state, "paddle_y")
				targetY := ballY + ballSize/2
				if vx < -0.01 {
					t := (ballX - (paddleX + paddleW)) / -vx
					if t < 0 {
						t = 0
					}
					targetY = reflectPosition(ballY+vy*t, ballSize, 0, 600) + ballSize/2
				}
				center := paddleY + paddleH/2
				diff := targetY - center
				if diff > 14 {
					return map[string]any{"action": "down"}, nil
				}
				if diff < -14 {
					return map[string]any{"action": "up"}, nil
				}
				return map[string]any{"action": "wait"}, nil
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-tetris", Fixture: "tetris",
				Description: "Choose rotation and target column from the recorded board and active piece.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				board, ok := parseBoard(state["board"])
				if !ok {
					return map[string]any{"action": "wait"}, nil
				}
				shape, activeX, _, _, ok := parseActivePiece(state["active"])
				if !ok {
					return map[string]any{"action": "wait"}, nil
				}
				rotations, targetX := chooseTetrisPlan(board, shape)
				if rotations < 0 || rotations > 3 {
					rotations = 0
				}
				switch {
				case rotations > 0:
					return map[string]any{"action": "up"}, nil
				case targetX < activeX:
					return map[string]any{"action": "left"}, nil
				case targetX > activeX:
					return map[string]any{"action": "right"}, nil
				default:
					return map[string]any{"action": "space"}, nil
				}
			},
		},
		{
			ReplayPolicyInfo: ReplayPolicyInfo{
				ID: "heuristic-rhythm", Fixture: "rhythm",
				Description: "Press the lane key for the next note due within 25 ms.",
			},
			decide: func(state map[string]any) (map[string]any, error) {
				next, ok := state["next"].(map[string]any)
				if !ok || next == nil {
					return map[string]any{"action": "wait"}, nil
				}
				due := dataFloat(next, "due_in_ms")
				if due > 25 || due < -250 {
					return map[string]any{"action": "wait"}, nil
				}
				lane := int(dataFloat(next, "lane"))
				if lane < 0 || lane >= len(rhythmLaneKeys) {
					return map[string]any{"action": "wait"}, nil
				}
				return map[string]any{"action": rhythmLaneKeys[lane]}, nil
			},
		},
	}
}

// ReplayPolicies is the declared turn-based replay policy vocabulary returned
// with the benchmark catalog.
func ReplayPolicies() []ReplayPolicyInfo {
	policies := replayPolicies()
	out := make([]ReplayPolicyInfo, 0, len(policies))
	for _, policy := range policies {
		out = append(out, policy.ReplayPolicyInfo)
	}
	return out
}

func replayPolicyFor(id, fixture string) (replayPolicy, error) {
	for _, policy := range replayPolicies() {
		if policy.ID != id {
			continue
		}
		if fixture != "" && policy.Fixture != fixture {
			return replayPolicy{}, fmt.Errorf("policy %q is for fixture %q, not %q", id, policy.Fixture, fixture)
		}
		return policy, nil
	}
	return replayPolicy{}, fmt.Errorf("unknown replay policy %q", id)
}

func canonicalActionKey(action map[string]any) string {
	if len(action) == 0 {
		return ""
	}
	name, _ := action["action"].(string)
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	if row, ok := actionInteger(action["row"]); ok {
		if col, okCol := actionInteger(action["col"]); okCol {
			return fmt.Sprintf("%s:%d,%d", name, row, col)
		}
	}
	return name
}

// ReplayModelPolicy declares an optional Ollama model decision policy to score
// offline over a recorded state trace. Options reuse the ollama-browser option
// vocabulary (endpoint, model, prompt_style, history, temperature, max_tokens,
// timeout_ms, seed).
type ReplayModelPolicy struct {
	ID      string         `json:"id,omitempty"`
	Options map[string]any `json:"options,omitempty"`
}

// ReplayRequest selects frame detectors and/or turn-based state policies.
// Empty selections default to every declared evaluator for the trace fixture
// unless a model policy is declared, in which case only the model policy runs
// unless named policies are also requested.
// ReplayGraphPolicy declares a configurable agent graph to replay over a
// recorded state trace. Spec is the same graph document as graph-browser;
// Options supply model settings when the graph contains policy.ollama.
type ReplayGraphPolicy struct {
	ID      string         `json:"id,omitempty"`
	Spec    any            `json:"spec"`
	Options map[string]any `json:"options,omitempty"`
}

type ReplayRequest struct {
	Detectors []string            `json:"detectors,omitempty"`
	Policies  []string            `json:"policies,omitempty"`
	Model     *ReplayModelPolicy  `json:"model,omitempty"`
	Graphs    []ReplayGraphPolicy `json:"graphs,omitempty"`
}

func replayDetectorFor(id, fixture string) (replayDetector, error) {
	for _, detector := range replayDetectors() {
		if detector.ID != id {
			continue
		}
		if fixture != "" && detector.Fixture != fixture {
			return replayDetector{}, fmt.Errorf("detector %q is for fixture %q, not %q", id, detector.Fixture, fixture)
		}
		return detector, nil
	}
	return replayDetector{}, fmt.Errorf("unknown replay detector %q", id)
}

// ReplayPrediction is one offline decision compared with the recorded label.
type ReplayPrediction struct {
	Sequence    int     `json:"sequence"`
	Phase       string  `json:"phase,omitempty"`
	Label       bool    `json:"label"`
	Predicted   bool    `json:"predicted"`
	Correct     bool    `json:"correct"`
	LatencyMS   float64 `json:"latency_ms"`
	FrameSHA256 string  `json:"frame_sha256,omitempty"`
	Error       string  `json:"error,omitempty"`
}

// DetectorReplayResult scores one detector on one trace.
type DetectorReplayResult struct {
	Detector       string             `json:"detector"`
	Kind           string             `json:"kind,omitempty"`
	Fixture        string             `json:"fixture"`
	PositiveLabel  string             `json:"positive_label"`
	NegativeLabel  string             `json:"negative_label"`
	Entries        int                `json:"entries"`
	Scored         int                `json:"scored"`
	TruePositive   int                `json:"true_positive"`
	FalsePositive  int                `json:"false_positive"`
	TrueNegative   int                `json:"true_negative"`
	FalseNegative  int                `json:"false_negative"`
	DecodeErrors   int                `json:"decode_errors"`
	ModelErrors    int                `json:"model_errors,omitempty"`
	Accuracy       *float64           `json:"accuracy,omitempty"`
	Precision      *float64           `json:"precision,omitempty"`
	Recall         *float64           `json:"recall,omitempty"`
	MeanLatencyMS  *float64           `json:"mean_latency_ms,omitempty"`
	P95LatencyMS   *float64           `json:"p95_latency_ms,omitempty"`
	Model          string             `json:"model,omitempty"`
	PromptStyle    string             `json:"prompt_style,omitempty"`
	InferenceCalls int                `json:"inference_calls,omitempty"`
	InputTokens    int                `json:"input_tokens,omitempty"`
	OutputTokens   int                `json:"output_tokens,omitempty"`
	Predictions    []ReplayPrediction `json:"predictions,omitempty"`
}

// StateReplayPrediction is one offline policy decision compared with the
// action recorded alongside the same state.
type StateReplayPrediction struct {
	Sequence  int            `json:"sequence"`
	Recorded  map[string]any `json:"recorded,omitempty"`
	Predicted map[string]any `json:"predicted,omitempty"`
	Match     bool           `json:"match"`
	Error     string         `json:"error,omitempty"`
	LatencyMS float64        `json:"latency_ms"`
}

// StatePolicyReplayResult scores one turn-based policy over a recorded trace.
type StatePolicyReplayResult struct {
	Policy          string                  `json:"policy"`
	Kind            string                  `json:"kind"`
	Fixture         string                  `json:"fixture"`
	Entries         int                     `json:"entries"`
	Scored          int                     `json:"scored"`
	Matched         int                     `json:"matched"`
	Mismatched      int                     `json:"mismatched"`
	Errors          int                     `json:"errors"`
	ActionAgreement *float64                `json:"action_agreement,omitempty"`
	MeanLatencyMS   *float64                `json:"mean_latency_ms,omitempty"`
	P95LatencyMS    *float64                `json:"p95_latency_ms,omitempty"`
	Model           string                  `json:"model,omitempty"`
	PromptStyle     string                  `json:"prompt_style,omitempty"`
	History         int                     `json:"history,omitempty"`
	InferenceCalls  int                     `json:"inference_calls,omitempty"`
	InputTokens     int                     `json:"input_tokens,omitempty"`
	OutputTokens    int                     `json:"output_tokens,omitempty"`
	Predictions     []StateReplayPrediction `json:"predictions,omitempty"`
}

// GraphReplayResult scores one declared agent graph over a recorded state
// trace, including action agreement, latency and per-node telemetry.
type GraphReplayResult struct {
	Graph           string                          `json:"graph"`
	Fixture         string                          `json:"fixture"`
	Entries         int                             `json:"entries"`
	Scored          int                             `json:"scored"`
	Matched         int                             `json:"matched"`
	Mismatched      int                             `json:"mismatched"`
	Errors          int                             `json:"errors"`
	ActionAgreement *float64                        `json:"action_agreement,omitempty"`
	MeanLatencyMS   *float64                        `json:"mean_latency_ms,omitempty"`
	P95LatencyMS    *float64                        `json:"p95_latency_ms,omitempty"`
	Ticks           int                             `json:"ticks"`
	DurationMicros  int64                           `json:"duration_micros"`
	Nodes           map[string]agentgraph.NodeStats `json:"nodes,omitempty"`
	Model           string                          `json:"model,omitempty"`
	InferenceCalls  int                             `json:"inference_calls,omitempty"`
	InputTokens     int                             `json:"input_tokens,omitempty"`
	OutputTokens    int                             `json:"output_tokens,omitempty"`
	Predictions     []StateReplayPrediction         `json:"predictions,omitempty"`
}

// ReplayEvaluation is the durable result of replaying detectors or policies on a trace.
type ReplayEvaluation struct {
	ID           string                    `json:"id"`
	TraceID      string                    `json:"trace_id"`
	ExperimentID string                    `json:"experiment_id,omitempty"`
	BenchmarkID  string                    `json:"benchmark_id,omitempty"`
	Fixture      string                    `json:"fixture,omitempty"`
	CreatedAt    time.Time                 `json:"created_at"`
	Results      []DetectorReplayResult    `json:"results"`
	Policies     []StatePolicyReplayResult `json:"policies,omitempty"`
	Graphs       []GraphReplayResult       `json:"graphs,omitempty"`
}

// EvaluateReplay runs declared detectors or state policies over a recorded
// trace. Frame traces default to every detector for the fixture; turn-based
// state traces default to every policy for the fixture. It never contacts a
// browser or device; state policies are pure CPU, frame detectors decode
// bounded stored images.
func EvaluateReplay(ctx context.Context, trace ObservationTrace, request ReplayRequest) (ReplayEvaluation, error) {
	if err := ctx.Err(); err != nil {
		return ReplayEvaluation{}, err
	}
	if len(trace.Entries) == 0 {
		return ReplayEvaluation{}, fmt.Errorf("observation trace %q has no entries", trace.ID)
	}
	evaluation := ReplayEvaluation{
		TraceID: trace.ID, ExperimentID: trace.ExperimentID,
		BenchmarkID: trace.BenchmarkID, Fixture: trace.Fixture,
	}
	if trace.Source == "state" {
		if len(request.Detectors) > 0 {
			return ReplayEvaluation{}, fmt.Errorf("frame detectors cannot replay state trace %q; use policies", trace.ID)
		}
		return evaluateStatePolicies(ctx, trace, request, evaluation)
	}
	if len(request.Policies) > 0 || len(request.Graphs) > 0 {
		return ReplayEvaluation{}, fmt.Errorf("state policies cannot replay frame trace %q; use detectors", trace.ID)
	}
	return evaluateFrameDetectors(ctx, trace, request.Detectors, request.Model, evaluation)
}

func evaluateFrameDetectors(ctx context.Context, trace ObservationTrace, detectorIDs []string, modelPolicy *ReplayModelPolicy, evaluation ReplayEvaluation) (ReplayEvaluation, error) {
	if len(detectorIDs) == 0 && modelPolicy == nil {
		for _, detector := range replayDetectors() {
			if detector.Fixture == trace.Fixture {
				detectorIDs = append(detectorIDs, detector.ID)
			}
		}
		if len(detectorIDs) == 0 {
			return ReplayEvaluation{}, fmt.Errorf("no replay detectors are declared for fixture %q", trace.Fixture)
		}
	}
	seen := map[string]bool{}
	evaluation.Results = make([]DetectorReplayResult, 0, len(detectorIDs)+1)
	for _, id := range detectorIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		detector, err := replayDetectorFor(id, trace.Fixture)
		if err != nil {
			return ReplayEvaluation{}, err
		}
		result := DetectorReplayResult{
			Detector: detector.ID, Kind: "declared", Fixture: detector.Fixture,
			PositiveLabel: detector.PositiveLabel, NegativeLabel: detector.NegativeLabel,
			Entries: len(trace.Entries),
		}
		latencies := make([]float64, 0, len(trace.Entries))
		for _, entry := range trace.Entries {
			if entry.FrameDataURL == "" {
				continue
			}
			started := time.Now()
			img, err := decodeFrameImage(entry.FrameDataURL)
			if err != nil {
				result.DecodeErrors++
				continue
			}
			predicted := detector.classify(img)
			latency := float64(time.Since(started).Microseconds()) / 1000.0
			latencies = append(latencies, latency)
			correct := predicted == entry.Positive
			result.Scored++
			switch {
			case predicted && entry.Positive:
				result.TruePositive++
			case predicted && !entry.Positive:
				result.FalsePositive++
			case !predicted && !entry.Positive:
				result.TrueNegative++
			case !predicted && entry.Positive:
				result.FalseNegative++
			}
			if len(result.Predictions) < replayMaxPredictions {
				result.Predictions = append(result.Predictions, ReplayPrediction{
					Sequence: entry.Sequence, Phase: entry.Phase,
					Label: entry.Positive, Predicted: predicted, Correct: correct,
					LatencyMS: latency, FrameSHA256: entry.FrameSHA256,
				})
			}
		}
		if result.Scored > 0 {
			accuracy := float64(result.TruePositive+result.TrueNegative) / float64(result.Scored)
			result.Accuracy = &accuracy
			if predictedPositive := result.TruePositive + result.FalsePositive; predictedPositive > 0 {
				precision := float64(result.TruePositive) / float64(predictedPositive)
				result.Precision = &precision
			}
			if actualPositive := result.TruePositive + result.FalseNegative; actualPositive > 0 {
				recall := float64(result.TruePositive) / float64(actualPositive)
				result.Recall = &recall
			}
		}
		if len(latencies) > 0 {
			result.MeanLatencyMS, result.P95LatencyMS = latencyStats(latencies)
		}
		evaluation.Results = append(evaluation.Results, result)
	}
	if modelPolicy != nil {
		modelResult, err := evaluateVisionModelDetector(ctx, trace, *modelPolicy)
		if err != nil {
			return ReplayEvaluation{}, err
		}
		if seen[modelResult.Detector] {
			return ReplayEvaluation{}, fmt.Errorf("replay detector id %q is repeated", modelResult.Detector)
		}
		evaluation.Results = append(evaluation.Results, modelResult)
	}
	return evaluation, nil
}

type visionReplayTask struct {
	PositiveLabel string
	NegativeLabel string
	Positive      string
	Negative      string
}

func visionReplayFixture(fixture string) (visionReplayTask, bool) {
	switch fixture {
	case "reaction-time":
		return visionReplayTask{
			PositiveLabel: "ready", NegativeLabel: "not_ready",
			Positive: "the target box is green and ready to click",
			Negative: "the target box is still waiting (not green)",
		}, true
	case "whack-a-mole":
		return visionReplayTask{
			PositiveLabel: "mole", NegativeLabel: "empty",
			Positive: "a brown mole is visible on the stage",
			Negative: "no mole is visible",
		}, true
	default:
		return visionReplayTask{}, false
	}
}

func visionReplayPrompt(task visionReplayTask, fixture, style string) string {
	guided := ""
	if style == "guided" {
		guided = " Inspect the relevant region carefully before deciding."
	}
	return fmt.Sprintf("You are classifying one fixed 800x600 screenshot from a %s task.%s Positive (%s): %s. Negative (%s): %s. Reply with exactly one JSON object and no prose: {\"positive\": true} or {\"positive\": false}.",
		fixture, guided, task.PositiveLabel, task.Positive, task.NegativeLabel, task.Negative)
}

func evaluateVisionModelDetector(ctx context.Context, trace ObservationTrace, policy ReplayModelPolicy) (DetectorReplayResult, error) {
	task, ok := visionReplayFixture(trace.Fixture)
	if !ok {
		return DetectorReplayResult{}, fmt.Errorf("vision replay policy supports frame fixtures reaction-time and whack-a-mole, not %q", trace.Fixture)
	}
	detectorID := strings.TrimSpace(policy.ID)
	if detectorID == "" {
		detectorID = "ollama-vision"
	}
	if len(detectorID) > 64 {
		return DetectorReplayResult{}, fmt.Errorf("vision replay detector id exceeds 64 bytes")
	}
	options := policy.Options
	if options == nil {
		options = map[string]any{}
	}
	cfg, err := resolveOllamaConfig(ControllerSpec{ID: detectorID, Kind: ControllerOllamaBrowser, Options: options})
	if err != nil {
		return DetectorReplayResult{}, err
	}
	if err := probeOllama(ctx, cfg); err != nil {
		return DetectorReplayResult{}, err
	}
	run := &playgroundRun{}
	result := DetectorReplayResult{
		Detector: detectorID, Kind: "ollama-vision", Fixture: trace.Fixture,
		PositiveLabel: task.PositiveLabel, NegativeLabel: task.NegativeLabel,
		Entries: len(trace.Entries), Model: cfg.Model, PromptStyle: cfg.PromptStyle,
	}
	prompt := visionReplayPrompt(task, trace.Fixture, cfg.PromptStyle)
	latencies := make([]float64, 0, len(trace.Entries))
	for _, entry := range trace.Entries {
		encoded, hasImage := strings.CutPrefix(entry.FrameDataURL, "data:image/jpeg;base64,")
		if !hasImage || encoded == "" {
			result.DecodeErrors++
			continue
		}
		started := time.Now()
		choice, decideErr := run.askModelAction(ctx, cfg,
			[]ollamaMessage{{Role: "user", Content: prompt, Images: []string{encoded}}},
			func(action map[string]any) (string, error) {
				positive, ok := action["positive"].(bool)
				if !ok {
					return "", fmt.Errorf("response must contain boolean field \"positive\"")
				}
				if positive {
					return "true", nil
				}
				return "false", nil
			})
		latency := float64(time.Since(started).Microseconds()) / 1000.0
		latencies = append(latencies, latency)
		prediction := ReplayPrediction{
			Sequence: entry.Sequence, Phase: entry.Phase, Label: entry.Positive,
			LatencyMS: latency, FrameSHA256: entry.FrameSHA256,
		}
		if decideErr != nil {
			result.ModelErrors++
			prediction.Error = decideErr.Error()
		} else {
			predicted := choice == "true"
			prediction.Predicted = predicted
			prediction.Correct = predicted == entry.Positive
			result.Scored++
			switch {
			case predicted && entry.Positive:
				result.TruePositive++
			case predicted && !entry.Positive:
				result.FalsePositive++
			case !predicted && !entry.Positive:
				result.TrueNegative++
			case !predicted && entry.Positive:
				result.FalseNegative++
			}
		}
		if len(result.Predictions) < replayMaxPredictions {
			result.Predictions = append(result.Predictions, prediction)
		}
	}
	result.InferenceCalls = run.inferenceCalls
	result.InputTokens = run.inputTokens
	result.OutputTokens = run.outputTokens
	if result.Scored > 0 {
		accuracy := float64(result.TruePositive+result.TrueNegative) / float64(result.Scored)
		result.Accuracy = &accuracy
		if predictedPositive := result.TruePositive + result.FalsePositive; predictedPositive > 0 {
			precision := float64(result.TruePositive) / float64(predictedPositive)
			result.Precision = &precision
		}
		if actualPositive := result.TruePositive + result.FalseNegative; actualPositive > 0 {
			recall := float64(result.TruePositive) / float64(actualPositive)
			result.Recall = &recall
		}
	}
	if len(latencies) > 0 {
		result.MeanLatencyMS, result.P95LatencyMS = latencyStats(latencies)
	}
	return result, nil
}

func evaluateStatePolicies(ctx context.Context, trace ObservationTrace, request ReplayRequest, evaluation ReplayEvaluation) (ReplayEvaluation, error) {
	policyIDs := request.Policies
	if len(policyIDs) == 0 && request.Model == nil && len(request.Graphs) == 0 {
		for _, policy := range replayPolicies() {
			if policy.Fixture == trace.Fixture {
				policyIDs = append(policyIDs, policy.ID)
			}
		}
		if len(policyIDs) == 0 {
			return ReplayEvaluation{}, fmt.Errorf("no replay policies are declared for fixture %q", trace.Fixture)
		}
	}
	seen := map[string]bool{}
	evaluation.Policies = make([]StatePolicyReplayResult, 0, len(policyIDs)+1)
	for _, id := range policyIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		policy, err := replayPolicyFor(id, trace.Fixture)
		if err != nil {
			return ReplayEvaluation{}, err
		}
		result := StatePolicyReplayResult{
			Policy: policy.ID, Kind: "declared", Fixture: policy.Fixture, Entries: len(trace.Entries),
		}
		latencies := make([]float64, 0, len(trace.Entries))
		for _, entry := range trace.Entries {
			if entry.State == nil {
				continue
			}
			result.Scored++
			started := time.Now()
			predicted, decideErr := policy.decide(entry.State)
			latency := float64(time.Since(started).Microseconds()) / 1000.0
			latencies = append(latencies, latency)
			prediction := StateReplayPrediction{
				Sequence: entry.Sequence, Recorded: entry.Action,
				Predicted: predicted, LatencyMS: latency,
			}
			if decideErr != nil {
				result.Errors++
				prediction.Error = decideErr.Error()
			} else {
				recordedKey := canonicalActionKey(entry.Action)
				predictedKey := canonicalActionKey(predicted)
				if recordedKey != "" && recordedKey == predictedKey {
					result.Matched++
					prediction.Match = true
				} else {
					result.Mismatched++
				}
			}
			if len(result.Predictions) < replayMaxPredictions {
				result.Predictions = append(result.Predictions, prediction)
			}
		}
		if result.Scored > 0 {
			agreement := float64(result.Matched) / float64(result.Scored)
			result.ActionAgreement = &agreement
		}
		if len(latencies) > 0 {
			result.MeanLatencyMS, result.P95LatencyMS = latencyStats(latencies)
		}
		evaluation.Policies = append(evaluation.Policies, result)
	}
	if request.Model != nil {
		modelResult, err := evaluateModelPolicy(ctx, trace, *request.Model)
		if err != nil {
			return ReplayEvaluation{}, err
		}
		if seen[modelResult.Policy] {
			return ReplayEvaluation{}, fmt.Errorf("replay policy id %q is repeated", modelResult.Policy)
		}
		seen[modelResult.Policy] = true
		evaluation.Policies = append(evaluation.Policies, modelResult)
	}
	for _, graph := range request.Graphs {
		graphResult, err := evaluateGraphPolicy(ctx, trace, graph)
		if err != nil {
			return ReplayEvaluation{}, err
		}
		if seen[graphResult.Graph] {
			return ReplayEvaluation{}, fmt.Errorf("replay policy id %q is repeated", graphResult.Graph)
		}
		seen[graphResult.Graph] = true
		evaluation.Graphs = append(evaluation.Graphs, graphResult)
	}
	return evaluation, nil
}

type replayGraphHost struct {
	*graphBrowserHost
	recordedEntries []TraceEntry
	entryIndex      int
	capturedAction  map[string]any
}

func (h *replayGraphHost) History(limit int) []string {
	return recordedHistory(h.recordedEntries, h.entryIndex, limit, h.fixture)
}

func (h *replayGraphHost) ExecuteAction(_ context.Context, action map[string]any) (map[string]any, error) {
	h.capturedAction = copyAnyMap(action)
	return map[string]any{"executed": true, "replay": true, "fixture": h.fixture}, nil
}

func evaluateGraphPolicy(ctx context.Context, trace ObservationTrace, policy ReplayGraphPolicy) (GraphReplayResult, error) {
	graphID := strings.TrimSpace(policy.ID)
	if graphID == "" {
		graphID = "graph"
	}
	if len(graphID) > 64 {
		return GraphReplayResult{}, fmt.Errorf("replay graph id exceeds 64 bytes")
	}
	if policy.Spec == nil {
		return GraphReplayResult{}, fmt.Errorf("replay graph %q requires a spec", graphID)
	}
	options := make(map[string]any, len(policy.Options)+1)
	for key, value := range policy.Options {
		options[key] = value
	}
	options["graph"] = policy.Spec
	cfg, err := resolveGraphConfig(ControllerSpec{ID: graphID, Kind: ControllerGraphBrowser, Options: options})
	if err != nil {
		return GraphReplayResult{}, err
	}
	if cfg.UsesModel {
		if err := probeOllama(ctx, cfg.Model); err != nil {
			return GraphReplayResult{}, err
		}
	}
	run := &playgroundRun{}
	baseHost := &graphBrowserHost{run: run, fixture: trace.Fixture, model: cfg.Model}
	host := &replayGraphHost{graphBrowserHost: baseHost, recordedEntries: trace.Entries}
	engine, err := agentgraph.New(cfg.Spec, graphHandlers(host, trace.Fixture))
	if err != nil {
		return GraphReplayResult{}, err
	}
	result := GraphReplayResult{
		Graph: graphID, Fixture: trace.Fixture, Entries: len(trace.Entries),
	}
	latencies := make([]float64, 0, len(trace.Entries))
	for index, entry := range trace.Entries {
		if entry.State == nil {
			continue
		}
		result.Scored++
		host.entryIndex = index
		host.capturedAction = nil
		baseHost.setState(PlaygroundState{Phase: "active", Data: entry.State})
		started := time.Now()
		_, tickErr := engine.Tick(ctx)
		latency := float64(time.Since(started).Microseconds()) / 1000.0
		latencies = append(latencies, latency)
		prediction := StateReplayPrediction{
			Sequence: entry.Sequence, Recorded: entry.Action, LatencyMS: latency,
		}
		if tickErr != nil {
			result.Errors++
			prediction.Error = tickErr.Error()
		} else if host.capturedAction == nil {
			result.Errors++
			prediction.Error = "graph did not produce an executed action"
		} else {
			prediction.Predicted = copyAnyMap(host.capturedAction)
			recordedKey := canonicalActionKey(entry.Action)
			predictedKey := canonicalActionKey(host.capturedAction)
			if recordedKey != "" && recordedKey == predictedKey {
				result.Matched++
				prediction.Match = true
			} else {
				result.Mismatched++
			}
		}
		if len(result.Predictions) < replayMaxPredictions {
			result.Predictions = append(result.Predictions, prediction)
		}
	}
	summary := engine.Summary()
	result.Ticks = summary.Ticks
	result.DurationMicros = summary.DurationMicros
	result.Nodes = summary.Nodes
	if cfg.UsesModel {
		result.Model = cfg.Model.Model
	}
	result.InferenceCalls = run.inferenceCalls
	result.InputTokens = run.inputTokens
	result.OutputTokens = run.outputTokens
	if result.Scored > 0 {
		agreement := float64(result.Matched) / float64(result.Scored)
		result.ActionAgreement = &agreement
	}
	if len(latencies) > 0 {
		result.MeanLatencyMS, result.P95LatencyMS = latencyStats(latencies)
	}
	return result, nil
}

func recordedHistory(entries []TraceEntry, index, limit int, fixture string) []string {
	if limit <= 0 || index <= 0 {
		return nil
	}
	start := index - limit
	if start < 0 {
		start = 0
	}
	history := make([]string, 0, index-start)
	for _, entry := range entries[start:index] {
		name, _ := entry.Action["action"].(string)
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		if row, ok := actionInteger(entry.Action["row"]); ok {
			if col, okCol := actionInteger(entry.Action["col"]); okCol {
				history = append(history, fmt.Sprintf("%s(%d,%d)", name, row, col))
				continue
			}
		}
		history = append(history, name)
	}
	return history
}

func evaluateModelPolicy(ctx context.Context, trace ObservationTrace, policy ReplayModelPolicy) (StatePolicyReplayResult, error) {
	if !modelFixtureSupported(trace.Fixture) {
		return StatePolicyReplayResult{}, fmt.Errorf("model replay policy supports turn-based fixtures 2048 and minesweeper, not %q", trace.Fixture)
	}
	policyID := strings.TrimSpace(policy.ID)
	if policyID == "" {
		policyID = "ollama"
	}
	if len(policyID) > 64 {
		return StatePolicyReplayResult{}, fmt.Errorf("model replay policy id exceeds 64 bytes")
	}
	options := policy.Options
	if options == nil {
		options = map[string]any{}
	}
	cfg, err := resolveOllamaConfig(ControllerSpec{ID: policyID, Kind: ControllerOllamaBrowser, Options: options})
	if err != nil {
		return StatePolicyReplayResult{}, err
	}
	if err := probeOllama(ctx, cfg); err != nil {
		return StatePolicyReplayResult{}, err
	}
	run := &playgroundRun{}
	result := StatePolicyReplayResult{
		Policy: policyID, Kind: "ollama", Fixture: trace.Fixture, Entries: len(trace.Entries),
		Model: cfg.Model, PromptStyle: cfg.PromptStyle, History: cfg.History,
	}
	latencies := make([]float64, 0, len(trace.Entries))
	for index, entry := range trace.Entries {
		if entry.State == nil {
			continue
		}
		result.Scored++
		history := recordedHistory(trace.Entries, index, cfg.History, trace.Fixture)
		started := time.Now()
		predicted, decideErr := modelReplayDecision(ctx, run, cfg, trace.Fixture, entry.State, history)
		latency := float64(time.Since(started).Microseconds()) / 1000.0
		latencies = append(latencies, latency)
		prediction := StateReplayPrediction{
			Sequence: entry.Sequence, Recorded: entry.Action,
			Predicted: predicted, LatencyMS: latency,
		}
		if decideErr != nil {
			result.Errors++
			prediction.Error = decideErr.Error()
		} else {
			recordedKey := canonicalActionKey(entry.Action)
			predictedKey := canonicalActionKey(predicted)
			if recordedKey != "" && recordedKey == predictedKey {
				result.Matched++
				prediction.Match = true
			} else {
				result.Mismatched++
			}
		}
		if len(result.Predictions) < replayMaxPredictions {
			result.Predictions = append(result.Predictions, prediction)
		}
	}
	result.InferenceCalls = run.inferenceCalls
	result.InputTokens = run.inputTokens
	result.OutputTokens = run.outputTokens
	if result.Scored > 0 {
		agreement := float64(result.Matched) / float64(result.Scored)
		result.ActionAgreement = &agreement
	}
	if len(latencies) > 0 {
		result.MeanLatencyMS, result.P95LatencyMS = latencyStats(latencies)
	}
	return result, nil
}

func modelReplayDecision(ctx context.Context, run *playgroundRun, cfg ollamaConfig, fixture string, state map[string]any, history []string) (map[string]any, error) {
	switch fixture {
	case "2048":
		grid, ok := parseGrid2048(state["grid"])
		if !ok {
			return nil, fmt.Errorf("2048 observation has an invalid grid")
		}
		legal := legal2048Actions(grid)
		if len(legal) == 0 {
			return nil, fmt.Errorf("2048 has no legal move in an active game")
		}
		choice, err := run.askModelAction(ctx, cfg, model2048Messages(grid, legal, cfg.PromptStyle, history), func(action map[string]any) (string, error) {
			name, _ := action["action"].(string)
			name = strings.ToLower(strings.TrimSpace(name))
			if containsString(legal, name) {
				return name, nil
			}
			return "", fmt.Errorf("action %q is not in legal actions %v", name, legal)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": choice}, nil
	case "minesweeper":
		revealed, ok := parseMineGrid(state["revealed"])
		if !ok {
			return nil, fmt.Errorf("minesweeper observation has an invalid revealed grid")
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(state["flagged"], rows, cols)
		if !ok {
			return nil, fmt.Errorf("minesweeper observation has an invalid flagged grid")
		}
		messages := modelMinesweeperMessages(revealed, flagged, int(dataFloat(state, "safe_revealed")), int(dataFloat(state, "safe_total")), cfg.PromptStyle, history)
		choice, err := run.askModelAction(ctx, cfg, messages, func(action map[string]any) (string, error) {
			parsed, err := validateMineAction(action, revealed, flagged)
			if err != nil {
				return "", err
			}
			encoded, _ := json.Marshal(map[string]any{"action": parsed.Action, "row": parsed.Row, "col": parsed.Col})
			return string(encoded), nil
		})
		if err != nil {
			return nil, err
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(choice), &parsed); err != nil {
			return nil, fmt.Errorf("decode validated mine action: %w", err)
		}
		move, err := validateMineAction(parsed, revealed, flagged)
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": move.Action, "row": move.Row, "col": move.Col}, nil
	default:
		return nil, fmt.Errorf("model replay policy does not support fixture %q", fixture)
	}
}

func latencyStats(values []float64) (*float64, *float64) {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	total := 0.0
	for _, value := range sorted {
		total += value
	}
	mean := total / float64(len(sorted))
	index := int(math.Ceil(0.95*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	p95 := sorted[index]
	return &mean, &p95
}
