package summarize

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

var ErrSummarizeModelNotInstalled = errors.New("summarize model is not installed")

const defaultOllamaGatewayBin = "resource-ollama"

// GatewayRunner runs resource-ollama gateway commands. Tests inject a fake
// runner; production uses exec.CommandContext.
type GatewayRunner func(ctx context.Context, args []string, stdin string) ([]byte, error)

// TaskRequest is the owner-derived summarization task passed to a typed
// inference adapter. It keeps execution intent separate from CLI encoding.
type TaskRequest struct {
	Selector               string
	SelectorIsRole         bool
	Instruction            string
	Source                 string
	MaxOutputTokens        int
	ContextTier            int
	ExpectedModel          string
	ExpectedArtifactDigest string
	RightsDecisionSHA256   string
	RightsEvaluatedAt      string
	RightsReceiptSHA256    string
	PolicyFileSHA256       string
}

type TaskRunner func(ctx context.Context, request TaskRequest) ([]byte, error)

// Summarizer calls the resource-ollama gateway to summarize text for TTS
// consumption.
type Summarizer struct {
	Bin        string
	Runner     GatewayRunner
	TaskRunner TaskRunner
}

// NewSummarizer creates a summarizer backed by the resource-ollama gateway.
// The legacy parameters are ignored; they are retained so existing bootstrap
// call sites can migrate without a wider constructor churn.
func NewSummarizer(_ string, _ any) *Summarizer {
	return &Summarizer{
		Bin:    defaultOllamaGatewayBin,
		Runner: nil,
	}
}

// NewSummarizerWithRunner creates a gateway-backed summarizer with an injected
// runner for tests.
func NewSummarizerWithRunner(bin string, runner GatewayRunner) *Summarizer {
	if strings.TrimSpace(bin) == "" {
		bin = defaultOllamaGatewayBin
	}
	return &Summarizer{Bin: bin, Runner: runner}
}

// NewSummarizerWithTaskRunner creates a summarizer backed by an owner-typed
// inference adapter instead of the resource CLI argument protocol.
func NewSummarizerWithTaskRunner(runner TaskRunner) *Summarizer {
	return &Summarizer{TaskRunner: runner}
}

// summarizeSystemPrompts maps summarization levels to system prompts.
// Prompts state what to retain and what to remove; bounded output-token budgets
// control length because small instruction-tuned models may ignore soft
// percentage targets.
var summarizeSystemPrompts = map[string]string{
	"light":    "Tighten the following text for text-to-speech. Budget: at most 55% of the source word count. Remove filler, examples, and redundant phrasing. Keep technical details verbatim. End on a complete sentence. No preamble, no greeting, no restating the request — output only the tightened text.",
	"moderate": "Produce a spoken summary under the output budget. Cover the key outcome, decisions, approvals, actions, owners, dates, numbers, risks, and contingencies in source order. Preserve named owners with their action and deadline, and preserve dates and amounts exactly. Omit background and repetition before key details. If all details cannot fit, prioritize committed decisions and required actions. End with a complete sentence. Output only the summary.",
	"heavy":    fmt.Sprintf("Write a brief spoken summary of the following text. Budget: at most 2 sentences and %d words total. Focus on the single actionable takeaway. No preamble, no greeting, no restating the request — output only the summary.", briefSummaryWordLimit),
}

// summarizeTokenBudget returns the hard max-output-tokens (Ollama num_predict)
// for a given summarization level, sized against the input text. Token count is
// estimated as len(text)/4 characters per token, which matches the rough
// heuristic used by the qwen3 and llama tokenizers.
func summarizeTokenBudget(level string, inputChars int) int {
	inputTokens := inputChars / 4
	if inputTokens < 1 {
		inputTokens = 1
	}
	switch level {
	case "heavy":
		return 120
	case "light":
		budget := inputTokens * 65 / 100
		if budget < 90 {
			return 90
		}
		return min(budget, maxSummaryOutputTokens)
	default: // moderate and unknown
		// The compact model can need more than 35% of estimated input tokens
		// to finish a fact-preserving summary. A generous ceiling leaves room
		// for short reports without allowing long transcripts to request an
		// unbounded completion.
		budget := inputTokens * 55 / 100
		if budget < 120 {
			return 120
		}
		return min(budget, maxSummaryOutputTokens)
	}
}

const maxSummaryOutputTokens = 2048

// reasoningHeadroomTokens is extra num_predict budget reserved only when an
// operator explicitly chooses a reasoning model. The default summarizer model
// is non-reasoning, so normal TTS summaries stay fast and tightly bounded.
const reasoningHeadroomTokens = 2048

// SummarizerResponse carries the answer plus the diagnostic signals we need
// to distinguish a real empty response from a truncated/stripped one.
type SummarizerResponse struct {
	Model                string `json:"model"`
	TotalDurationNS      int64  `json:"total_duration"`
	LoadDurationNS       int64  `json:"load_duration"`
	PromptEvalCount      int    `json:"prompt_eval_count"`
	PromptEvalDurationNS int64  `json:"prompt_eval_duration"`
	EvalDurationNS       int64  `json:"eval_duration"`
	// Content is the final post-strip, trimmed summary. May be empty — callers
	// must inspect RawContent/DoneReason to classify the failure.
	Content string
	// RawContent is the pre-strip, trimmed model output. Used for diagnostics
	// (logging a short snippet, detecting think-tag truncation).
	RawContent string
	// DoneReason is Ollama's completion reason ("stop", "length", "load", ...).
	DoneReason string
	// EvalCount is the number of tokens Ollama generated.
	EvalCount int
}

// Summarize sends text to resource-ollama with a level-appropriate system prompt and
// returns the stripped summary plus diagnostic fields. We pass `think: false`
// through the gateway so reasoning models skip their <think> block entirely.
func (s *Summarizer) Summarize(ctx context.Context, text, selector, level string) (SummarizerResponse, error) {
	return s.SummarizeAtContextTier(ctx, text, selector, level, 0)
}

// SummarizeAtContextTier runs the same caller prompt and model selector with
// an optional resource-ollama context tier. The zero value preserves ordinary
// caller behavior. Evaluation code uses a nonzero tier only for a frozen arm;
// resource-ollama remains the authority that admits or rejects that setting.
func (s *Summarizer) SummarizeAtContextTier(ctx context.Context, text, selector, level string, contextTier int) (SummarizerResponse, error) {
	return s.SummarizeAtContextTierWithRights(ctx, text, selector, level, contextTier, "", "")
}

// SummarizeAtContextTierWithRights binds an owner-verified rights decision to
// the resource execution check. The ordinary caller leaves both values empty
// and resource-ollama continues to perform its own current rights check.
func (s *Summarizer) SummarizeAtContextTierWithRights(ctx context.Context, text, selector, level string, contextTier int, rightsDecisionSHA256, rightsEvaluatedAt string) (SummarizerResponse, error) {
	return s.SummarizeAtContextTierWithExecutionIdentity(ctx, text, selector, level, contextTier, "", "", rightsDecisionSHA256, rightsEvaluatedAt, "", "")
}

// SummarizeAtContextTierWithExecutionIdentity binds a call to an owner-verified
// role/model/artifact and current rights decision. The ordinary caller leaves
// these values empty and resource-ollama continues to perform its own current
// rights and identity checks.
func (s *Summarizer) SummarizeAtContextTierWithExecutionIdentity(ctx context.Context, text, selector, level string, contextTier int, expectedModel, expectedArtifactDigest, rightsDecisionSHA256, rightsEvaluatedAt, rightsReceiptSHA256, policyFileSHA256 string) (SummarizerResponse, error) {
	if s == nil {
		return SummarizerResponse{}, fmt.Errorf("summarizer is nil")
	}
	if contextTier < 0 {
		return SummarizerResponse{}, fmt.Errorf("context tier must not be negative")
	}
	if (rightsDecisionSHA256 == "") != (rightsEvaluatedAt == "") {
		return SummarizerResponse{}, fmt.Errorf("rights decision SHA-256 and evaluation timestamp must be supplied together")
	}
	if (expectedModel == "") != (expectedArtifactDigest == "") {
		return SummarizerResponse{}, fmt.Errorf("expected model and artifact digest must be supplied together")
	}
	if (rightsReceiptSHA256 == "") != (policyFileSHA256 == "") {
		return SummarizerResponse{}, fmt.Errorf("expected rights receipt and policy-file SHA-256 must be supplied together")
	}
	systemPrompt, ok := summarizeSystemPrompts[level]
	if !ok {
		systemPrompt = summarizeSystemPrompts["moderate"]
	}
	numPredict := summarizeTokenBudget(level, len(text))
	if isReasoningModel(selector) {
		numPredict += reasoningHeadroomTokens
	}

	selector = strings.TrimSpace(selector)
	if selector == "" {
		selector = DefaultSummarizeModel
	}
	task := TaskRequest{
		Selector: selector, SelectorIsRole: SelectorIsRole(selector), Instruction: systemPrompt,
		Source: text, MaxOutputTokens: numPredict, ContextTier: contextTier,
		ExpectedModel: expectedModel, ExpectedArtifactDigest: expectedArtifactDigest,
		RightsDecisionSHA256: rightsDecisionSHA256, RightsEvaluatedAt: rightsEvaluatedAt,
		RightsReceiptSHA256: rightsReceiptSHA256, PolicyFileSHA256: policyFileSHA256,
	}
	var out []byte
	var err error
	if s.TaskRunner != nil {
		out, err = s.TaskRunner(ctx, task)
	} else {
		selectorFlag := "--model"
		if task.SelectorIsRole {
			selectorFlag = "--role"
		}
		args := []string{
			"gateway", "chat", selectorFlag, task.Selector,
			"--system", task.Instruction, "--max-tokens", strconv.Itoa(task.MaxOutputTokens),
			"--temperature", "0.2", "--think=false", "--json", "--prompt-stdin",
		}
		if task.ContextTier > 0 {
			args = append(args, "--context-budget", strconv.Itoa(task.ContextTier))
		}
		if task.RightsDecisionSHA256 != "" {
			args = append(args, "--expected-rights-decision-sha256", task.RightsDecisionSHA256, "--expected-rights-evaluated-at", task.RightsEvaluatedAt)
		}
		if task.ExpectedModel != "" {
			args = append(args, "--expected-model", task.ExpectedModel, "--expected-artifact-digest", task.ExpectedArtifactDigest)
		}
		if task.RightsReceiptSHA256 != "" {
			args = append(args, "--expected-rights-receipt-sha256", task.RightsReceiptSHA256, "--expected-policy-file-sha256", task.PolicyFileSHA256)
		}
		runner := s.Runner
		if runner == nil {
			bin := strings.TrimSpace(s.Bin)
			if bin == "" {
				bin = defaultOllamaGatewayBin
			}
			runner = func(ctx context.Context, args []string, stdin string) ([]byte, error) {
				return runGatewayCLI(ctx, bin, args, stdin)
			}
		}
		out, err = runner(ctx, args, task.Source)
	}
	if err != nil {
		if looksLikeMissingOllamaModel(err.Error()) {
			return SummarizerResponse{}, fmt.Errorf("%w: %s", ErrSummarizeModelNotInstalled, err.Error())
		}
		return SummarizerResponse{}, fmt.Errorf("resource-ollama gateway chat: %w", err)
	}

	var result struct {
		Model                string `json:"model"`
		Response             string `json:"response"`
		DoneReason           string `json:"done_reason"`
		EvalCount            int    `json:"eval_count"`
		TotalDurationNS      int64  `json:"total_duration"`
		LoadDurationNS       int64  `json:"load_duration"`
		PromptEvalCount      int    `json:"prompt_eval_count"`
		PromptEvalDurationNS int64  `json:"prompt_eval_duration"`
		EvalDurationNS       int64  `json:"eval_duration"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return SummarizerResponse{}, fmt.Errorf("decode response: %w", err)
	}

	raw := strings.TrimSpace(result.Response)
	return SummarizerResponse{
		Model:                strings.TrimSpace(result.Model),
		TotalDurationNS:      result.TotalDurationNS,
		LoadDurationNS:       result.LoadDurationNS,
		PromptEvalCount:      result.PromptEvalCount,
		PromptEvalDurationNS: result.PromptEvalDurationNS,
		EvalDurationNS:       result.EvalDurationNS,
		Content:              StripThinkTags(raw),
		RawContent:           raw,
		DoneReason:           result.DoneReason,
		EvalCount:            result.EvalCount,
	}, nil
}

func runGatewayCLI(ctx context.Context, bin string, args []string, stdin string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, err
	}
	return out, nil
}

func isReasoningModel(model string) bool {
	return IsReasoningModel(model)
}

func looksLikeMissingOllamaModel(body string) bool {
	body = strings.ToLower(body)
	return strings.Contains(body, "model") &&
		(strings.Contains(body, "not found") || strings.Contains(body, "pull"))
}

// StripThinkTags removes <think>...</think> blocks that reasoning models
// (e.g. qwen3) emit before their actual answer.
//
// qwen3's chat template prefills "<think>\n" into the prompt, so the
// generated content frequently *starts inside* the think block — there
// is a closing </think> but no opening <think>. We treat any text
// before the first </think> as reasoning to strip.
func StripThinkTags(s string) string {
	if firstClose := strings.Index(s, "</think>"); firstClose >= 0 {
		firstOpen := strings.Index(s, "<think>")
		if firstOpen < 0 || firstOpen > firstClose {
			s = s[firstClose+len("</think>"):]
		}
	}
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(s, "</think>")
		if end < 0 {
			// Unclosed tag — strip from <think> to end
			s = s[:start]
			break
		}
		s = s[:start] + s[end+len("</think>"):]
	}
	return strings.TrimSpace(s)
}
