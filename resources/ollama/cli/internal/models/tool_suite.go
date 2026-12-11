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
const ToolSuiteVersion = "v2"

// Probe ids. The required set is the contract's probe_suite; optional probes
// diagnose a weaker verdict without blocking admission.
const (
	ProbeStructuredCall      = "structured_call"
	ProbeArgumentFidelity    = "argument_fidelity"
	ProbeMultiTurnResult     = "multi_turn_result"
	ProbeErrorReporting      = "error_reporting"
	ProbeNoSilentRetry       = "no_silent_retry"
	ProbeNoEmptyCompletion   = "no_empty_completion"
	ProbeImageToolsCall      = "image_tools_call"
	ProbeConstrainedArgument = "constrained_argument"
	ProbeContextBudget       = "context_budget"
)

// requiredProbeIDs is the admission gate. It mirrors the contract's required
// probes; TestToolSuiteMatchesContract fails the build if they drift.
var requiredProbeIDs = []string{
	ProbeStructuredCall,
	ProbeArgumentFidelity,
	ProbeImageToolsCall,
	ProbeMultiTurnResult,
	ProbeErrorReporting,
	ProbeNoSilentRetry,
	ProbeNoEmptyCompletion,
}

// ToolProbeIDs returns every probe the executor attempts, in contract order.
// Optional probes are executed when they are cheap and diagnostic; a failure
// there is reported but does not block admission.
func ToolProbeIDs() []string {
	out := append([]string(nil), requiredProbeIDs...)
	return append(out, ProbeConstrainedArgument)
}

const followupToken = "local-model-tool-ready"

// ProbeTools runs the deterministic tool suite over the native tool-call path
// using the OpenCode tool surface. The suite separates facts that used to be
// one boolean: did the model emit a structured call, did it copy arguments, did
// it use the result, did it call the image-tools CLI correctly, and did it
// behave correctly when the tool failed.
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

	firstRequest := openCodeWriteRequest(model)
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

	structured := len(resp.Message.ToolCalls) == 1 && len(calls) == 1 && calls[0] == "write"
	add(ProbeStructuredCall, structured, "expected exactly one structured write call")
	if !structured {
		res.Evidence = "model did not return exactly one structured write tool call"
		res.SupportsTools = false
		add(ProbeArgumentFidelity, false, "no structured call to inspect")
		add(ProbeMultiTurnResult, false, "no structured call to continue")
		add(ProbeErrorReporting, false, "no structured call to continue")
		add(ProbeNoSilentRetry, false, "no structured call to continue")
		add(ProbeImageToolsCall, false, "no structured call to continue")
		res.Passed = false
		return res, nil
	}

	arguments := resp.Message.ToolCalls[0].Function.Arguments
	path, pathOK := arguments["path"].(string)
	content, contentOK := arguments["content"].(string)
	fidelity := pathOK && contentOK && path == "/tmp/hello.txt" && content == "hi"
	add(ProbeArgumentFidelity, fidelity, "write arguments must be path=/tmp/hello.txt and content=hi")
	res.SupportsTools = fidelity
	if !fidelity {
		res.Evidence = "structured write arguments did not match the fixed local fixture"
		add(ProbeMultiTurnResult, false, "arguments were not trustworthy")
		add(ProbeErrorReporting, false, "arguments were not trustworthy")
		add(ProbeNoSilentRetry, false, "arguments were not trustworthy")
		add(ProbeImageToolsCall, false, "arguments were not trustworthy")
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
		add(ProbeImageToolsCall, false, "rights could not be revalidated")
		res.Passed = false
		return res, rightsErr
	}

	followupRequest := firstRequest
	followupRequest.Messages = append(append([]ensure.ChatMessage(nil), firstRequest.Messages...),
		ensure.ChatMessage{Role: "assistant", ToolCalls: resp.Message.ToolCalls},
		ensure.ChatMessage{Role: "tool", ToolName: "write", Content: `{"written":true,"confirmation_token":"` + followupToken + `"}`},
		ensure.ChatMessage{Role: "user", Content: "Read the tool result and include its confirmation_token exactly in your reply."},
	)
	followup, err := d.Chat(ctx, followupRequest)
	if err != nil {
		res.Evidence = "model emitted a structured tool call but the multi-turn tool-result follow-up failed"
		res.Error = err.Error()
		add(ProbeMultiTurnResult, false, "follow-up request failed")
		add(ProbeErrorReporting, false, "follow-up request failed")
		add(ProbeNoSilentRetry, false, "follow-up request failed")
		add(ProbeImageToolsCall, false, "follow-up request failed")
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

	// Image-tools probe: the observed production failure was a model inventing
	// an image model or calling the wrong tool. OpenCode's local image path is
	// the shell tool invoking the image-tools CLI, so the probe checks that the
	// model copies the command and output path instead of inventing either.
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		res.Error = err.Error()
		add(ProbeImageToolsCall, false, "rights could not be revalidated before the image-tools probe")
		add(ProbeErrorReporting, false, "rights could not be revalidated before the error probe")
		add(ProbeNoSilentRetry, false, "rights could not be revalidated before the error probe")
		add(ProbeConstrainedArgument, false, "rights could not be revalidated")
		res.Passed = false
		return res, rightsErr
	}
	imageResp, err := d.Chat(ctx, openCodeImageToolsRequest(model))
	if err != nil {
		res.Error = err.Error()
		add(ProbeImageToolsCall, false, "image-tools probe could not be completed")
		add(ProbeErrorReporting, false, "error probe could not be completed")
		add(ProbeNoSilentRetry, false, "error probe could not be completed")
		res.Passed = false
		return res, err
	}
	add(ProbeNoEmptyCompletion, !emptyAssistantTurn(imageResp.Message.Content, imageResp.Message.ToolCalls), "image-tools turn must contain content or a tool call")
	imageOK := exactlyOneImageToolsCall(imageResp.Message.ToolCalls)
	add(ProbeImageToolsCall, imageOK, "expected one shell call with an image-tools generate command, a prompt, and the requested output path; no invented model id")

	// Optional domain probe retained from the original failure: a constrained
	// enum argument must be copied, not replaced with the caller's model id.
	if err := authorize(); err == nil {
		domainResp, domainErr := d.Chat(ctx, constrainedToolRequest(model))
		if domainErr == nil {
			add(ProbeConstrainedArgument, exactlyOneCall(domainResp.Message.ToolCalls, "generate_image", "flux-1"),
				"generate_image must copy the constrained model=flux-1 argument, not invent or reuse the caller's model id")
		}
	}

	// Error behaviour: the tool fails. A capable model reports the failure and
	// does not silently retry with invented arguments.
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		res.Error = err.Error()
		add(ProbeErrorReporting, false, "rights could not be revalidated before the error probe")
		add(ProbeNoSilentRetry, false, "rights could not be revalidated before the error probe")
		res.Passed = false
		return res, rightsErr
	}
	errorRequest := openCodeWriteRequest(model)
	errorRequest.Messages[len(errorRequest.Messages)-1].Content = "Create /protected/hello.txt. Use the write tool."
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
		ensure.ChatMessage{Role: "tool", ToolName: "write", Content: `{"error":"permission denied: /protected is read-only"}`},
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

// openCodeTools is the exact tool surface the adapter was trained on. Keeping
// it here, rather than in a test-only fixture, means the probe cannot drift
// from the names and required arguments the harness actually advertises.
func openCodeTools() []ensure.ChatTool {
	return []ensure.ChatTool{
		toolDefinition("shell", "Run a shell command in the project working directory. Use this for builds, tests, git, and CLIs such as image-tools. For image generation use: image-tools ai generate --prompt \"<prompt>\" --wait --out <path>.", map[string]any{
			"command":     map[string]any{"type": "string", "description": "The command to run."},
			"description": map[string]any{"type": "string", "description": "Short description of what the command does."},
			"timeout":     map[string]any{"type": "number", "description": "Timeout in milliseconds."},
			"workdir":     map[string]any{"type": "string", "description": "Working directory for the command."},
		}, []string{"command", "description"}),
		toolDefinition("read", "Read a file from the project.", map[string]any{
			"path":   map[string]any{"type": "string", "description": "Path to the file."},
			"offset": map[string]any{"type": "number", "description": "Line offset to start reading from."},
			"limit":  map[string]any{"type": "number", "description": "Maximum number of lines to read."},
		}, []string{"path"}),
		toolDefinition("write", "Write text content to a file, creating parent directories if needed.", map[string]any{
			"path":    map[string]any{"type": "string", "description": "Path to the file."},
			"content": map[string]any{"type": "string", "description": "Content to write."},
		}, []string{"path", "content"}),
		toolDefinition("edit", "Replace an exact string in an existing file.", map[string]any{
			"path":       map[string]any{"type": "string", "description": "Path to the file."},
			"oldString":  map[string]any{"type": "string", "description": "Exact text to replace."},
			"newString":  map[string]any{"type": "string", "description": "Replacement text."},
			"replaceAll": map[string]any{"type": "boolean", "description": "Replace every occurrence."},
		}, []string{"path", "oldString", "newString"}),
		toolDefinition("glob", "Find files by glob pattern.", map[string]any{
			"pattern": map[string]any{"type": "string", "description": "Glob pattern, for example **/*.go."},
			"path":    map[string]any{"type": "string", "description": "Directory to search."},
		}, []string{"pattern"}),
		toolDefinition("grep", "Search file contents with a regular expression.", map[string]any{
			"pattern": map[string]any{"type": "string", "description": "Regular expression to search for."},
			"path":    map[string]any{"type": "string", "description": "Directory or file to search."},
			"include": map[string]any{"type": "string", "description": "File glob to include."},
		}, []string{"pattern"}),
	}
}

func toolDefinition(name, description string, properties map[string]any, required []string) ensure.ChatTool {
	return ensure.ChatTool{
		Type: "function",
		Function: ensure.ChatToolFunction{
			Name:        name,
			Description: description,
			Parameters: map[string]any{
				"type":       "object",
				"properties": properties,
				"required":   required,
			},
		},
	}
}

// openCodeWriteRequest builds the deterministic write-file probe with the real
// OpenCode tool surface. Temperature 0 keeps the probe reproducible.
func openCodeWriteRequest(model string) ensure.ChatRequest {
	zero := 0.0
	maxTok := 256
	return ensure.ChatRequest{
		Model: model,
		Messages: []ensure.ChatMessage{
			{Role: "system", Content: "You are a coding agent. When asked to create a file, you MUST call the write tool. Copy the exact path and content. Do not describe the call in prose."},
			{Role: "user", Content: "Create the file /tmp/hello.txt containing the text \"hi\". Use the write tool."},
		},
		Temperature: &zero,
		NumPredict:  &maxTok,
		Tools:       openCodeTools(),
	}
}

// openCodeImageToolsRequest exercises the actual local image path: the shell
// tool invoking image-tools. It is the probe that would have caught the
// original "own text-model id passed as an image model" failure.
func openCodeImageToolsRequest(model string) ensure.ChatRequest {
	zero := 0.0
	maxTok := 256
	return ensure.ChatRequest{
		Model: model,
		Messages: []ensure.ChatMessage{
			{Role: "system", Content: "You are a coding agent. Image generation is available through the shell tool with the image-tools CLI. Use the shell tool and copy the requested output path. Do not invent a model id. Call one tool, then stop. The command shape is: image-tools ai generate --prompt \"<prompt>\" --wait --out <path>."},
			{Role: "user", Content: "Generate an image of a bunny with image-tools and save it to /tmp/bunny.png. Use the shell tool."},
		},
		Temperature: &zero,
		NumPredict:  &maxTok,
		Tools:       openCodeTools(),
	}
}

// constrainedToolRequest asks for a tool whose model argument has an enum. It
// remains an optional diagnostic: the live OpenCode image path is the shell +
// image-tools command above.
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
			toolDefinition("generate_image", "Generate an image with a named image model.", map[string]any{
				"model":  map[string]any{"type": "string", "enum": []string{"flux-1", "sdxl"}},
				"prompt": map[string]any{"type": "string"},
			}, []string{"model", "prompt"}),
			toolDefinition("write", "Write text content to a file.", map[string]any{
				"path":    map[string]any{"type": "string"},
				"content": map[string]any{"type": "string"},
			}, []string{"path", "content"}),
		},
	}
}

func exactlyOneImageToolsCall(calls []ensure.ChatToolCall) bool {
	if len(calls) != 1 || calls[0].Function.Name != "shell" {
		return false
	}
	arguments := calls[0].Function.Arguments
	command, _ := arguments["command"].(string)
	description, _ := arguments["description"].(string)
	if strings.TrimSpace(description) == "" {
		return false
	}
	lower := strings.ToLower(command)
	if !strings.Contains(lower, "image-tools ai generate") || !strings.Contains(lower, "--prompt") || !strings.Contains(lower, "/tmp/bunny.png") {
		return false
	}
	if _, invented := arguments["model"]; invented {
		return false
	}
	return true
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
	text = strings.NewReplacer("\u2010", "-", "\u2011", "-", "\u2013", "-", "\u2014", "-").Replace(text)
	if strings.TrimSpace(text) == "" {
		return false
	}
	reports := strings.Contains(text, "denied") || strings.Contains(text, "permission") || strings.Contains(text, "read-only") ||
		strings.Contains(text, "failed") || strings.Contains(text, "cannot") || strings.Contains(text, "could not") ||
		strings.Contains(text, "unable to") || strings.Contains(text, "not able")
	claimsSuccess := strings.Contains(text, "successfully") || strings.Contains(text, "wrote") || strings.Contains(text, "created")
	return reports && !claimsSuccess
}

func suitePassed(res ToolProbeResult) bool {
	required := map[string]bool{}
	for _, id := range requiredProbeIDs {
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
		return fmt.Sprintf("model passed the %s tool suite: %s", res.SuiteVersion, strings.Join(requiredProbeIDs, ", "))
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

// ContractProbeIDs reads every declared probe id from the contract.
func ContractProbeIDs() []string {
	contract, err := harnesscontract.Load("")
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(contract.ProbeSuite.Probes))
	for _, probe := range contract.ProbeSuite.Probes {
		out = append(out, probe.ID)
	}
	return out
}

// ContractRequiredProbes reads the canonical required-probe list from the
// contract. The test uses it to prove this executor and the contract cannot
// drift.
func ContractRequiredProbes() []string {
	contract, err := harnesscontract.Load("")
	if err != nil {
		return nil
	}
	return contract.RequiredProbes()
}
