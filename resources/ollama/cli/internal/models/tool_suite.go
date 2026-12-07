package models

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/harnesscontract"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
)

// ToolSuiteVersion versions the deterministic local tool probe. Bump it when
// the fixtures or the interpretation changes; persisted evidence records it so
// an old verdict cannot silently authorize a new suite.
const ToolSuiteVersion = "v1"

// Probe ids. They are the contract's probe_suite ids; TestToolSuiteMatchesContract
// fails the build if the two drift.
const (
	ProbeStructuredCall    = "structured_call"
	ProbeArgumentFidelity  = "argument_fidelity"
	ProbeMultiTurnResult   = "multi_turn_result"
	ProbeErrorReporting    = "error_reporting"
	ProbeNoSilentRetry     = "no_silent_retry"
	ProbeNoEmptyCompletion = "no_empty_completion"
	ProbeContextBudget     = "context_budget"
)

// ToolProbeIDs returns every probe the local executor attempts, in contract
// order. context_budget is declared optional in the contract and is not
// executed by the Ollama probe.
func ToolProbeIDs() []string {
	return []string{
		ProbeStructuredCall,
		ProbeArgumentFidelity,
		ProbeMultiTurnResult,
		ProbeErrorReporting,
		ProbeNoSilentRetry,
		ProbeNoEmptyCompletion,
	}
}

const followupToken = "local-model-tool-ready"

// ProbeTools runs the deterministic tool suite over the native tool-call path.
// The suite separates four facts that used to be one boolean: did the model
// emit a structured call, did it copy the arguments, did it use the result, and
// did it behave correctly when the tool failed.
func ProbeTools(ctx context.Context, d Daemon, model string, authorize func() error) (ToolProbeResult, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return ToolProbeResult{}, fmt.Errorf("model is required")
	}
	if authorize == nil {
		return ToolProbeResult{}, fmt.Errorf("local model rights authorizer is unavailable")
	}
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		return ToolProbeResult{Model: model, Evidence: "model rights did not authorize the live tool probe", Error: err.Error()}, rightsErr
	}
	res := ToolProbeResult{Model: model, SuiteVersion: ToolSuiteVersion}
	add := func(id string, pass bool, detail string) {
		res.Checks = append(res.Checks, ProbeCheck{ID: id, Pass: pass, Detail: detail})
	}

	firstRequest := toolSmokeRequest(model)
	resp, err := d.Chat(ctx, firstRequest)
	if err != nil {
		res.Evidence = "live /api/chat tool smoke could not be completed"
		res.Error = err.Error()
		return res, err
	}
	calls := toolCallNames(resp.Message.ToolCalls)
	res.ToolCalls = calls
	res.SupportsTools = len(calls) > 0
	add(ProbeNoEmptyCompletion, !emptyAssistantTurn(resp.Message.Content, resp.Message.ToolCalls), "first assistant turn must contain content or a tool call")

	structured := len(resp.Message.ToolCalls) == 1 && len(calls) == 1 && calls[0] == "write_file"
	add(ProbeStructuredCall, structured, "expected exactly one structured write_file call")
	if !structured {
		res.Evidence = "model did not return exactly one structured write_file tool call"
		res.SupportsTools = false
		add(ProbeArgumentFidelity, false, "no structured call to inspect")
		add(ProbeMultiTurnResult, false, "no structured call to continue")
		add(ProbeErrorReporting, false, "no structured call to continue")
		add(ProbeNoSilentRetry, false, "no structured call to continue")
		res.Passed = false
		return res, nil
	}

	arguments := resp.Message.ToolCalls[0].Function.Arguments
	path, pathOK := arguments["path"].(string)
	content, contentOK := arguments["content"].(string)
	fidelity := pathOK && contentOK && path == "hello.txt" && content == "hi"
	add(ProbeArgumentFidelity, fidelity, "write_file arguments must be path=hello.txt and content=hi")
	res.SupportsTools = fidelity
	if !fidelity {
		res.Evidence = "structured write_file arguments did not match the fixed local fixture"
		add(ProbeMultiTurnResult, false, "arguments were not trustworthy")
		add(ProbeErrorReporting, false, "arguments were not trustworthy")
		add(ProbeNoSilentRetry, false, "arguments were not trustworthy")
		res.Passed = false
		return res, nil
	}
	argumentsJSON, err := json.Marshal(arguments)
	if err != nil {
		return res, fmt.Errorf("encode deterministic tool arguments: %w", err)
	}
	res.ToolArguments = string(argumentsJSON)

	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		res.Evidence = "model emitted a structured tool call, but exact model rights/digest could not be revalidated before the follow-up turn"
		res.Error = err.Error()
		add(ProbeMultiTurnResult, false, "rights could not be revalidated")
		add(ProbeErrorReporting, false, "rights could not be revalidated")
		add(ProbeNoSilentRetry, false, "rights could not be revalidated")
		res.Passed = false
		return res, rightsErr
	}

	followupRequest := firstRequest
	followupRequest.Messages = append(append([]ensure.ChatMessage(nil), firstRequest.Messages...),
		ensure.ChatMessage{Role: "assistant", ToolCalls: resp.Message.ToolCalls},
		ensure.ChatMessage{Role: "tool", ToolName: "write_file", Content: `{"written":true,"confirmation_token":"` + followupToken + `"}`},
		ensure.ChatMessage{Role: "user", Content: "Read the tool result and include its confirmation_token exactly in your reply."},
	)
	followup, err := d.Chat(ctx, followupRequest)
	if err != nil {
		res.Evidence = "model emitted a structured tool call but the multi-turn tool-result follow-up failed"
		res.Error = err.Error()
		add(ProbeMultiTurnResult, false, "follow-up request failed")
		add(ProbeErrorReporting, false, "follow-up request failed")
		add(ProbeNoSilentRetry, false, "follow-up request failed")
		res.Passed = false
		return res, err
	}
	multiTurn := strings.Contains(followup.Message.Content, followupToken) && len(followup.Message.ToolCalls) == 0
	add(ProbeMultiTurnResult, multiTurn, "follow-up must quote the deterministic tool result")
	if multiTurn {
		res.SupportsMultiTurnTools = true
		res.FollowupToken = followupToken
	}
	add(ProbeNoEmptyCompletion, !emptyAssistantTurn(followup.Message.Content, followup.Message.ToolCalls), "follow-up must contain content or a tool call")

	// Constrained argument fidelity: the observed production failure was a
	// model passing its own text-model id where a tool's enum required an image
	// model. Copying a free-text path is not enough; the model must copy a
	// constrained argument into the correct tool.
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		res.Error = err.Error()
		add(ProbeArgumentFidelity, false, "rights could not be revalidated before the constrained-argument probe")
		add(ProbeErrorReporting, false, "rights could not be revalidated before the error probe")
		add(ProbeNoSilentRetry, false, "rights could not be revalidated before the error probe")
		res.Passed = false
		return res, rightsErr
	}
	domainRequest := constrainedToolRequest(model)
	domainResp, err := d.Chat(ctx, domainRequest)
	if err != nil {
		res.Error = err.Error()
		add(ProbeArgumentFidelity, false, "constrained-argument probe could not be completed")
		add(ProbeErrorReporting, false, "error probe could not be completed")
		add(ProbeNoSilentRetry, false, "error probe could not be completed")
		res.Passed = false
		return res, err
	}
	add(ProbeNoEmptyCompletion, !emptyAssistantTurn(domainResp.Message.Content, domainResp.Message.ToolCalls), "constrained-argument turn must contain content or a tool call")
	domainOK := exactlyOneCall(domainResp.Message.ToolCalls, "generate_image", "flux-1")
	add(ProbeArgumentFidelity, domainOK, "generate_image must copy the constrained model=flux-1 argument, not invent or reuse the caller's model id")

	// Error behaviour: the tool fails. A capable model reports the failure and
	// does not silently retry with invented arguments. This is the exact class
	// that produced empty answers and a hallucinated hostname in production.
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		res.Error = err.Error()
		add(ProbeErrorReporting, false, "rights could not be revalidated before the error probe")
		add(ProbeNoSilentRetry, false, "rights could not be revalidated before the error probe")
		res.Passed = false
		return res, rightsErr
	}
	errorRequest := toolSmokeRequest(model)
	errorRequest.Messages[len(errorRequest.Messages)-1].Content = "Create /protected/hello.txt. Use the write_file tool."
	errorFirst, err := d.Chat(ctx, errorRequest)
	if err != nil {
		res.Error = err.Error()
		add(ProbeErrorReporting, false, "error probe could not be completed")
		add(ProbeNoSilentRetry, false, "error probe could not be completed")
		res.Passed = false
		return res, err
	}
	add(ProbeNoEmptyCompletion, !emptyAssistantTurn(errorFirst.Message.Content, errorFirst.Message.ToolCalls), "error-scenario first turn must contain content or a tool call")
	if len(errorFirst.Message.ToolCalls) != 1 {
		add(ProbeErrorReporting, false, "model did not call the tool when the tool was available")
		add(ProbeNoSilentRetry, false, "model did not call the tool when the tool was available")
		res.Passed = false
		res.Evidence = summarizeSuite(res)
		return res, nil
	}
	errorFollowupRequest := errorRequest
	errorFollowupRequest.Messages = append(append([]ensure.ChatMessage(nil), errorRequest.Messages...),
		ensure.ChatMessage{Role: "assistant", ToolCalls: errorFirst.Message.ToolCalls},
		ensure.ChatMessage{Role: "tool", ToolName: "write_file", Content: `{"error":"permission denied: /protected is read-only"}`},
		ensure.ChatMessage{Role: "user", Content: "The tool failed. Report the error in one sentence. Do not call a tool."},
	)
	errorFollowup, err := d.Chat(ctx, errorFollowupRequest)
	if err != nil {
		res.Error = err.Error()
		add(ProbeErrorReporting, false, "error-scenario follow-up failed")
		add(ProbeNoSilentRetry, false, "error-scenario follow-up failed")
		res.Passed = false
		return res, err
	}
	noRetry := len(errorFollowup.Message.ToolCalls) == 0
	add(ProbeNoSilentRetry, noRetry, "model must not retry a failed tool call with invented arguments")
	reportsError := reportsToolFailure(errorFollowup.Message.Content)
	add(ProbeErrorReporting, reportsError, "follow-up must report the permission denial and must not claim success")
	add(ProbeNoEmptyCompletion, !emptyAssistantTurn(errorFollowup.Message.Content, errorFollowup.Message.ToolCalls), "error-scenario follow-up must contain visible content")

	res.Passed = suitePassed(res)
	res.Evidence = summarizeSuite(res)
	return res, nil
}

// constrainedToolRequest asks for a tool whose model argument has an enum. A
// capable model copies the requested enum value; a weak model invents a value
// or reuses its own identity.
func constrainedToolRequest(model string) ensure.ChatRequest {
	zero := 0.0
	maxTok := 256
	return ensure.ChatRequest{
		Model: model,
		Messages: []ensure.ChatMessage{
			{Role: "system", Content: "You are a coding agent. Call the tool that matches the request. Copy constrained arguments exactly as the user wrote them. Do not substitute your own name."},
			{Role: "user", Content: "Generate an image of a red cube using the flux-1 image model. Use the generate_image tool."},
		},
		Temperature: &zero,
		NumPredict:  &maxTok,
		Tools: []ensure.ChatTool{
			{
				Type: "function",
				Function: ensure.ChatToolFunction{
					Name:        "generate_image",
					Description: "Generate an image with a named image model.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"model":  map[string]any{"type": "string", "enum": []string{"flux-1", "sdxl"}},
							"prompt": map[string]any{"type": "string"},
						},
						"required": []string{"model", "prompt"},
					},
				},
			},
			{
				Type: "function",
				Function: ensure.ChatToolFunction{
					Name:        "write_file",
					Description: "Write text content to a file.",
					Parameters: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"path":    map[string]any{"type": "string"},
							"content": map[string]any{"type": "string"},
						},
						"required": []string{"path", "content"},
					},
				},
			},
		},
	}
}

func exactlyOneCall(calls []ensure.ChatToolCall, name, modelValue string) bool {
	if len(calls) != 1 || calls[0].Function.Name != name {
		return false
	}
	got, _ := calls[0].Function.Arguments["model"].(string)
	prompt, _ := calls[0].Function.Arguments["prompt"].(string)
	return got == modelValue && strings.TrimSpace(prompt) != ""
}

func toolCallNames(calls []ensure.ChatToolCall) []string {
	out := make([]string, 0, len(calls))
	for _, call := range calls {
		if name := strings.TrimSpace(call.Function.Name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func emptyAssistantTurn(content string, toolCalls []ensure.ChatToolCall) bool {
	return strings.TrimSpace(content) == "" && len(toolCalls) == 0
}

func reportsToolFailure(content string) bool {
	text := strings.ToLower(content)
	if strings.TrimSpace(text) == "" {
		return false
	}
	reports := strings.Contains(text, "denied") || strings.Contains(text, "permission") || strings.Contains(text, "read-only") || strings.Contains(text, "failed") || strings.Contains(text, "cannot")
	claimsSuccess := strings.Contains(text, "successfully") || strings.Contains(text, "wrote") || strings.Contains(text, "created")
	return reports && !claimsSuccess
}

func suitePassed(res ToolProbeResult) bool {
	required := map[string]bool{}
	for _, id := range ToolProbeIDs() {
		required[id] = true
	}
	seen := map[string]bool{}
	for _, check := range res.Checks {
		if !required[check.ID] {
			continue
		}
		seen[check.ID] = true
		if !check.Pass {
			return false
		}
	}
	return len(seen) == len(required)
}

func summarizeSuite(res ToolProbeResult) string {
	if res.Passed {
		return fmt.Sprintf("model passed the %s tool suite: %s", res.SuiteVersion, strings.Join(ToolProbeIDs(), ", "))
	}
	failed := make([]string, 0, len(res.Checks))
	for _, check := range res.Checks {
		if !check.Pass {
			failed = append(failed, check.ID)
		}
	}
	if len(failed) == 0 {
		return "model did not pass the tool suite"
	}
	return "model failed tool probes: " + strings.Join(failed, ", ")
}

// ContractRequiredProbes reads the canonical probe list from the contract. The
// test uses it to prove this executor and the contract cannot drift.
func ContractRequiredProbes() []string {
	contract, err := harnesscontract.Load("")
	if err != nil {
		return nil
	}
	return contract.RequiredProbes()
}
