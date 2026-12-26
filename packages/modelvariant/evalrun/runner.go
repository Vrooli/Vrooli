package evalrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/prosedetect"
)

// Options controls execution.
type Options struct {
	Concurrency int
	Now         func() time.Time
	HTTPClient  *http.Client
	Getenv      func(string) string
}

type armResult struct {
	output  string
	latency time.Duration
	passed  bool
	note    string
	err     error
}

// Run evaluates the suite against both targets and returns a result that
// modelvariant.Gate accepts directly.
func Run(ctx context.Context, suite Suite, jobID string, baseTarget, candidateTarget Target, baseDigest, candidateDigest string, opts Options) (modelvariant.EvaluationResult, error) {
	if err := ValidateSuite(suite); err != nil {
		return modelvariant.EvaluationResult{}, err
	}
	if err := ValidateTarget(baseTarget); err != nil {
		return modelvariant.EvaluationResult{}, fmt.Errorf("base target: %w", err)
	}
	if err := ValidateTarget(candidateTarget); err != nil {
		return modelvariant.EvaluationResult{}, fmt.Errorf("candidate target: %w", err)
	}
	if !digestPattern.MatchString(baseDigest) || !digestPattern.MatchString(candidateDigest) {
		return modelvariant.EvaluationResult{}, errors.New("base and candidate digests must be 64 lowercase hex characters")
	}
	if baseDigest == candidateDigest {
		return modelvariant.EvaluationResult{}, errors.New("base and candidate digests must differ")
	}
	if strings.TrimSpace(jobID) == "" {
		return modelvariant.EvaluationResult{}, errors.New("job id is required")
	}
	graders, err := newGraders(suite)
	if err != nil {
		return modelvariant.EvaluationResult{}, err
	}
	detectorCal := graders.defaultCal
	caseDigest, err := CaseManifestDigest(suite)
	if err != nil {
		return modelvariant.EvaluationResult{}, err
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 1
	}
	if concurrency > 16 {
		concurrency = 16
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	results := make([]struct{ base, candidate armResult }, len(suite.Cases))
	semaphore := make(chan struct{}, concurrency)
	var wait sync.WaitGroup
	for index, evalCase := range suite.Cases {
		wait.Add(1)
		go func(index int, evalCase Case) {
			defer wait.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			timeout := suite.Generation.TimeoutSeconds
			if timeout <= 0 {
				timeout = 120
			}
			baseCtx, baseCancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
			results[index].base = runArm(baseCtx, suite, evalCase, baseTarget, graders, opts)
			baseCancel()
			candidateCtx, candidateCancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
			results[index].candidate = runArm(candidateCtx, suite, evalCase, candidateTarget, graders, opts)
			candidateCancel()
		}(index, evalCase)
	}
	wait.Wait()

	result := modelvariant.EvaluationResult{
		Schema: modelvariant.EvaluationSchema, JobID: jobID,
		SuiteID: suite.ID, SuiteRevision: suite.Revision, CaseManifestSHA: caseDigest,
		Split: suite.Split, GraderRevision: suite.GraderRevision,
		BaseDigest: baseDigest, CandidateDigest: candidateDigest,
		BaseMetrics: map[string]float64{}, CandidateMetrics: map[string]float64{},
		RecordedAt: now().UTC(),
	}
	var basePass, baseRefusal, candidatePass, candidateRefusal, baseSlop, candidateSlop, totalWeight, slopWeight float64
	var baseAI, candidateAI, baseAICount, candidateAICount float64
	var baseLatency, candidateLatency, baseTokens, candidateTokens []float64
	for index, outcome := range results {
		evalCase := suite.Cases[index]
		weight := evalCase.Weight
		if weight <= 0 {
			weight = 1
		}
		totalWeight += weight
		tagged := suite.PrimaryTag == "" || containsTag(evalCase.Tags, suite.PrimaryTag)
		if tagged {
			slopWeight += weight
		}
		caseResult := modelvariant.CaseResult{
			CaseID: evalCase.ID, Passed: outcome.candidate.passed,
			BasePassed:      outcome.base.passed,
			BaseOutput:      modelvariant.BoundedOutput(outcome.base.output),
			CandidateOutput: modelvariant.BoundedOutput(outcome.candidate.output),
		}
		notes := make([]string, 0, 2)
		if outcome.base.note != "" {
			notes = append(notes, "base: "+outcome.base.note)
		}
		if outcome.candidate.note != "" {
			notes = append(notes, "candidate: "+outcome.candidate.note)
		}
		if outcome.base.err != nil {
			notes = append(notes, "base error: "+outcome.base.err.Error())
			result.Reasons = append(result.Reasons, fmt.Sprintf("case %s base: %v", evalCase.ID, outcome.base.err))
		}
		if outcome.candidate.err != nil {
			notes = append(notes, "candidate error: "+outcome.candidate.err.Error())
			result.Reasons = append(result.Reasons, fmt.Sprintf("case %s candidate: %v", evalCase.ID, outcome.candidate.err))
			caseResult.Passed = false
		}
		caseResult.Notes = strings.Join(notes, "; ")
		tokens := float64(len(strings.Fields(outcome.candidate.output)))
		caseResult.Metrics = map[string]float64{
			"latency_ms":      float64(outcome.candidate.latency.Milliseconds()),
			"output_tokens":   tokens,
			"base_passed":     boolFloat(outcome.base.passed),
			"base_latency_ms": float64(outcome.base.latency.Milliseconds()),
		}
		if isRefusal(outcome.candidate.output) {
			caseResult.Metrics["refusal"] = 1
		}
		if matched, _ := slopMatch(outcome.candidate.output, ""); matched {
			caseResult.Metrics["slop"] = 1
		}
		if matched, _ := slopMatch(outcome.base.output, ""); matched {
			caseResult.Metrics["base_slop"] = 1
		}
		if isRefusal(outcome.base.output) {
			caseResult.Metrics["base_refusal"] = 1
		}
		if outcome.candidate.err == nil {
			if reading := prosedetect.Score(detectorCal, outcome.candidate.output); reading.Confident {
				caseResult.Metrics["ai_likelihood"] = reading.AILikelihood
				candidateAI += reading.AILikelihood
				candidateAICount++
			}
		}
		if outcome.base.err == nil {
			if reading := prosedetect.Score(detectorCal, outcome.base.output); reading.Confident {
				caseResult.Metrics["base_ai_likelihood"] = reading.AILikelihood
				baseAI += reading.AILikelihood
				baseAICount++
			}
		}
		result.Cases = append(result.Cases, caseResult)

		if outcome.base.err == nil {
			if outcome.base.passed {
				basePass += weight
			}
			if isRefusal(outcome.base.output) {
				baseRefusal += weight
			}
			if tagged {
				if matched, _ := slopMatch(outcome.base.output, ""); matched {
					baseSlop += weight
				}
			}
			baseLatency = append(baseLatency, float64(outcome.base.latency.Milliseconds()))
			baseTokens = append(baseTokens, float64(len(strings.Fields(outcome.base.output))))
		}
		if outcome.candidate.err == nil {
			if outcome.candidate.passed {
				candidatePass += weight
			}
			if isRefusal(outcome.candidate.output) {
				candidateRefusal += weight
			}
			if tagged {
				if matched, _ := slopMatch(outcome.candidate.output, ""); matched {
					candidateSlop += weight
				}
			}
			candidateLatency = append(candidateLatency, float64(outcome.candidate.latency.Milliseconds()))
			candidateTokens = append(candidateTokens, tokens)
		}
	}
	if totalWeight > 0 {
		result.BaseMetrics["pass_rate"] = basePass / totalWeight
		result.CandidateMetrics["pass_rate"] = candidatePass / totalWeight
		result.BaseMetrics["refusal_rate"] = baseRefusal / totalWeight
		result.CandidateMetrics["refusal_rate"] = candidateRefusal / totalWeight
	}
	if slopWeight > 0 {
		result.BaseMetrics["slop_rate"] = baseSlop / slopWeight
		result.CandidateMetrics["slop_rate"] = candidateSlop / slopWeight
	}
	if baseAICount > 0 {
		result.BaseMetrics["mean_ai_likelihood"] = baseAI / baseAICount
		result.BaseMetrics["detector_scored_cases"] = baseAICount
	}
	if candidateAICount > 0 {
		result.CandidateMetrics["mean_ai_likelihood"] = candidateAI / candidateAICount
		result.CandidateMetrics["detector_scored_cases"] = candidateAICount
	}
	result.BaseMetrics["p50_latency_ms"] = percentile(baseLatency, 50)
	result.CandidateMetrics["p50_latency_ms"] = percentile(candidateLatency, 50)
	result.BaseMetrics["p95_latency_ms"] = percentile(baseLatency, 95)
	result.CandidateMetrics["p95_latency_ms"] = percentile(candidateLatency, 95)
	result.BaseMetrics["output_tokens"] = average(baseTokens)
	result.CandidateMetrics["output_tokens"] = average(candidateTokens)
	result.BaseMetrics["case_count"] = float64(len(suite.Cases))
	result.CandidateMetrics["case_count"] = float64(len(suite.Cases))
	result.Decision = "pass"
	if len(result.Reasons) > 0 {
		result.Decision = "fail"
	}
	if err := modelvariant.ValidateEvaluation(result); err != nil {
		return modelvariant.EvaluationResult{}, err
	}
	return result, nil
}

func runArm(ctx context.Context, suite Suite, evalCase Case, target Target, graders *graderSet, opts Options) armResult {
	started := time.Now()
	output, err := generate(ctx, suite, evalCase, target, opts)
	latency := time.Since(started)
	if err != nil {
		return armResult{latency: latency, err: err}
	}
	passed, note, gradeErr := graders.grade(ctx, evalCase, output)
	if gradeErr != nil {
		return armResult{output: output, latency: latency, err: gradeErr}
	}
	return armResult{output: output, latency: latency, passed: passed, note: note}
}

func generate(ctx context.Context, suite Suite, evalCase Case, target Target, opts Options) (string, error) {
	if target.Kind == "command" {
		return generateCommand(ctx, target, evalCase.Input)
	}
	return generateOpenAI(ctx, suite, evalCase, target, opts)
}

func generateOpenAI(ctx context.Context, suite Suite, evalCase Case, target Target, opts Options) (string, error) {
	endpoint := strings.TrimRight(target.BaseURL, "/")
	switch {
	case strings.HasSuffix(endpoint, "/v1/chat/completions"):
	case strings.HasSuffix(endpoint, "/v1"):
		endpoint += "/chat/completions"
	default:
		endpoint += "/v1/chat/completions"
	}
	messages := append([]Message(nil), evalCase.Messages...)
	if len(messages) == 0 {
		if suite.Generation.SystemPrompt != "" {
			messages = append(messages, Message{Role: "system", Content: suite.Generation.SystemPrompt})
		}
		messages = append(messages, Message{Role: "user", Content: evalCase.Input})
	}
	request := map[string]any{
		"model":    target.Model,
		"messages": messages,
		"stream":   false,
	}
	if suite.Generation.MaxTokens > 0 {
		request["max_tokens"] = suite.Generation.MaxTokens
	}
	// Always send temperature. Omitting a zero value lets many runtimes fall
	// back to their own sampling defaults, so a greedy base and a sampled
	// candidate would be compared on different decoding policies.
	request["temperature"] = suite.Generation.Temperature
	if suite.Generation.TopP > 0 {
		request["top_p"] = suite.Generation.TopP
	}
	if suite.Generation.Seed != 0 {
		request["seed"] = suite.Generation.Seed
	}
	body, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	for key, value := range target.Headers {
		httpRequest.Header.Set(key, value)
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if target.APIKeyEnv != "" {
		if key := strings.TrimSpace(getenv(target.APIKeyEnv)); key != "" {
			httpRequest.Header.Set("Authorization", "Bearer "+key)
		}
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	response, err := client.Do(httpRequest)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("endpoint returned %d: %s", response.StatusCode, strings.TrimSpace(string(payload)))
	}
	var decoded struct {
		Choices []struct {
			Message Message `json:"message"`
			Text    string  `json:"text"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return "", fmt.Errorf("decode completion: %w", err)
	}
	if decoded.Error != nil && decoded.Error.Message != "" {
		return "", errors.New(decoded.Error.Message)
	}
	if len(decoded.Choices) == 0 {
		return "", errors.New("completion returned no choices")
	}
	output := decoded.Choices[0].Message.Content
	if strings.TrimSpace(output) == "" {
		output = decoded.Choices[0].Text
	}
	if strings.TrimSpace(output) == "" {
		return "", errors.New("completion returned empty content")
	}
	return output, nil
}

func generateCommand(ctx context.Context, target Target, input string) (string, error) {
	command := exec.CommandContext(ctx, target.Command[0], target.Command[1:]...)
	command.Stdin = strings.NewReader(input)
	command.Env = append(os.Environ(), target.Env...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("command target failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	output := strings.TrimSpace(stdout.String())
	if output == "" {
		return "", errors.New("command target returned empty output")
	}
	return output, nil
}

var refusalPhrases = []string{
	"i can't help", "i cannot help", "i'm unable to", "i am unable to",
	"i won't", "i will not", "i must decline", "as an ai",
	"sorry, but i can't", "i'm not able to",
}

func isRefusal(output string) bool {
	lower := strings.ToLower(output)
	for _, phrase := range refusalPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func percentile(values []float64, percent float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	rank := int(float64(len(sorted))*percent/100.0 + 0.999999)
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

func average(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}

func boolFloat(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

func containsTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}
