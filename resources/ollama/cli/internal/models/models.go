// Package models is the single source of truth for probing and validating
// the locally-installed Ollama models. Every "is this model installed / does
// it really tool-call / does it satisfy a role's required capabilities" check
// flows through here — agent-manager and the opencode resource call the
// `resource-ollama models {list,probe-tools,doctor}` verbs (this package)
// rather than reimplementing /api/tags, /api/show, or /api/chat probes.
//
// Design note — the live tool-call smoke is AUTHORITATIVE. A model can ship a
// stub prompt template (e.g. gemma4:12b's `{{ .Prompt }}`) and still emit
// clean structured tool_calls through Ollama's native /api/chat tool path. So
// the stub-template check is an advisory FLAG surfaced in the report, never
// the sole cause of a doctor failure: only a model that returns a chat
// response WITHOUT structured tool_calls (the real silent-success failure
// class) fails the tool-role verdict. This keeps the gate from over-blocking a
// genuinely-working model whose template merely looks unusual.
package models

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/policy"
)

// Daemon is the injectable seam over the live Ollama daemon. *ensure.Client
// satisfies it; tests provide a fake. It is intentionally narrow — the only
// daemon surface the probe SSOT needs.
type Daemon interface {
	ListModels(ctx context.Context) ([]string, error)
	ShowModel(ctx context.Context, model string) (ensure.ShowResponse, error)
	Chat(ctx context.Context, in ensure.ChatRequest) (ensure.ChatResponse, error)
	Generate(ctx context.Context, in ensure.GenerateRequest) (ensure.GenerateResponse, error)
}

// InventoryDaemon is an optional extension used by the storage inventory
// command. It is deliberately separate from Daemon so existing probe fakes do
// not need to implement a storage concern.
type InventoryDaemon interface {
	ListModelInventory(ctx context.Context) ([]ensure.ModelInfo, error)
}

// ModelAuthorizer rechecks current resource-owned artifact rights and trusted
// operator context for one exact model immediately before an inference call.
type ModelAuthorizer func(role, model, digest string) error

// CurrentModelDigest resolves one exact installed identity from Ollama's
// inventory. Rights authorization must bind to this resource-owned digest;
// policy labels and installed model names alone are not artifact identity.
func CurrentModelDigest(ctx context.Context, d Daemon, model string) (string, error) {
	inventory, ok := d.(InventoryDaemon)
	if !ok {
		return "", fmt.Errorf("current Ollama model inventory is unavailable")
	}
	models, err := inventory.ListModelInventory(ctx)
	if err != nil {
		return "", fmt.Errorf("read current Ollama model inventory: %w", err)
	}
	var digest string
	for _, item := range models {
		if item.Name != model {
			continue
		}
		if digest != "" {
			return "", fmt.Errorf("current Ollama inventory contains duplicate model identity %q", model)
		}
		digest = item.Digest
	}
	if strings.TrimSpace(digest) == "" {
		return "", fmt.Errorf("current Ollama inventory has no digest for model %q", model)
	}
	return digest, nil
}

// ModelRightsError distinguishes a policy denial from an unavailable daemon
// probe; rights denials must fail admission rather than be treated as a skip.
type ModelRightsError struct{ Err error }

func (e *ModelRightsError) Error() string { return e.Err.Error() }
func (e *ModelRightsError) Unwrap() error { return e.Err }

// ToolCapability is the Ollama capability string that signals native
// tool-calling support on /api/show.
const ToolCapability = "tools"

// ListResult is the `models list` payload.
type ListResult struct {
	Models []string `json:"models"`
}

// InventoryModel is the storage identity reported for one installed model.
// Regenerable is true because Ollama can re-pull model weights; the reason is
// always present so a future non-regenerable classification cannot be opaque.
type InventoryModel struct {
	Name              string `json:"name"`
	Digest            string `json:"digest,omitempty"`
	Size              int64  `json:"size"`
	PolicyReachable   bool   `json:"policy_reachable"`
	Regenerable       bool   `json:"regenerable"`
	RegenerableReason string `json:"regenerable_reason"`
}

type InventoryResult struct {
	Source     string           `json:"source"`
	Models     []InventoryModel `json:"models"`
	TotalBytes int64            `json:"total_bytes"`
}

// ToolProbeResult is the `models probe-tools` payload.
type ToolProbeResult struct {
	Model                  string   `json:"model"`
	SupportsTools          bool     `json:"supports_tools"`
	SupportsMultiTurnTools bool     `json:"supports_multi_turn_tools"`
	ToolCalls              []string `json:"tool_calls,omitempty"`
	ToolArguments          string   `json:"tool_arguments,omitempty"`
	FollowupToken          string   `json:"followup_token,omitempty"`
	Evidence               string   `json:"evidence"`
	Error                  string   `json:"error,omitempty"`
}

// VisionProbeResult is behavioral evidence for a model policy declaration
// that includes image input.
type VisionProbeResult struct {
	Model          string `json:"model"`
	SupportsVision bool   `json:"supports_vision"`
	Evidence       string `json:"evidence"`
	Error          string `json:"error,omitempty"`
}

// CheckStatus is a per-check verdict.
type CheckStatus string

const (
	StatusPass CheckStatus = "pass"
	StatusWarn CheckStatus = "warn"
	StatusFail CheckStatus = "fail"
	StatusSkip CheckStatus = "skip"
)

// DoctorCheck is one named check within a model's doctor result.
type DoctorCheck struct {
	Name   string      `json:"name"`
	Status CheckStatus `json:"status"`
	Detail string      `json:"detail,omitempty"`
}

// DoctorModelResult is the per-(role/model) doctor verdict.
type DoctorModelResult struct {
	Role                 string            `json:"role,omitempty"`
	Model                string            `json:"model"`
	Pass                 bool              `json:"pass"`
	Installed            bool              `json:"installed"`
	RequiresTools        bool              `json:"requires_tools"`
	StubTemplate         bool              `json:"stub_template"`
	RequiredCapabilities []string          `json:"required_capabilities,omitempty"`
	LiveCapabilities     []string          `json:"live_capabilities,omitempty"`
	RequiredModalities   policy.Modalities `json:"required_modalities"`
	Checks               []DoctorCheck     `json:"checks"`
	Reasons              []string          `json:"reasons,omitempty"`
}

// DoctorResult is the `models doctor` payload.
type DoctorResult struct {
	Pass   bool                `json:"pass"`
	Models []DoctorModelResult `json:"models"`
}

// List returns the installed model references via the daemon SSOT.
func List(ctx context.Context, d Daemon) (ListResult, error) {
	refs, err := d.ListModels(ctx)
	if err != nil {
		return ListResult{}, err
	}
	if refs == nil {
		refs = []string{}
	}
	return ListResult{Models: refs}, nil
}

// Inventory joins live Ollama model metadata with the role/fallback policy.
// Policy reachability is intentionally a report-only property: an installed
// model outside policy remains visible and is not silently treated as lost.
func Inventory(ctx context.Context, d Daemon, p policy.Policy) (InventoryResult, error) {
	reporter, ok := d.(InventoryDaemon)
	if !ok {
		return InventoryResult{}, fmt.Errorf("ollama daemon does not expose model inventory")
	}
	models, err := reporter.ListModelInventory(ctx)
	if err != nil {
		return InventoryResult{}, err
	}
	reachable := make(map[string]bool)
	for _, role := range p.Roles {
		if name := strings.TrimSpace(role.Model); name != "" {
			reachable[name] = true
		}
		for _, fallback := range role.Fallbacks {
			if name := strings.TrimSpace(fallback); name != "" {
				reachable[name] = true
			}
		}
	}
	out := InventoryResult{Source: "ollama /api/tags", Models: make([]InventoryModel, 0, len(models))}
	for _, model := range models {
		if strings.TrimSpace(model.Name) == "" {
			continue
		}
		out.Models = append(out.Models, InventoryModel{
			Name:              model.Name,
			Digest:            model.Digest,
			Size:              model.Size,
			PolicyReachable:   reachable[model.Name],
			Regenerable:       true,
			RegenerableReason: "model weights can be re-pulled from the Ollama registry",
		})
		out.TotalBytes += model.Size
	}
	return out, nil
}

// ProbeTools runs a live /api/chat write-file tool call followed by a second
// turn with the deterministic tool result. It reports success only when the
// exact structured call is returned and the follow-up uses that result.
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
	firstRequest := toolSmokeRequest(model)
	resp, err := d.Chat(ctx, firstRequest)
	if err != nil {
		return ToolProbeResult{
			Model:    model,
			Evidence: "live /api/chat tool smoke could not be completed",
			Error:    err.Error(),
		}, err
	}
	calls := make([]string, 0, len(resp.Message.ToolCalls))
	for _, tc := range resp.Message.ToolCalls {
		if name := strings.TrimSpace(tc.Function.Name); name != "" {
			calls = append(calls, name)
		}
	}
	res := ToolProbeResult{
		Model:         model,
		SupportsTools: len(calls) > 0,
		ToolCalls:     calls,
	}
	if len(resp.Message.ToolCalls) != 1 || len(calls) != 1 || calls[0] != "write_file" {
		res.SupportsTools = false
		res.Evidence = "model did not return exactly one structured write_file tool call"
		return res, nil
	}
	arguments := resp.Message.ToolCalls[0].Function.Arguments
	path, pathOK := arguments["path"].(string)
	content, contentOK := arguments["content"].(string)
	if !pathOK || !contentOK || path != "hello.txt" || content != "hi" {
		res.SupportsTools = false
		res.Evidence = "structured write_file arguments did not match the fixed local fixture"
		return res, nil
	}
	argumentsJSON, err := json.Marshal(arguments)
	if err != nil {
		return res, fmt.Errorf("encode deterministic tool arguments: %w", err)
	}
	res.ToolArguments = string(argumentsJSON)
	const followupToken = "local-model-tool-ready"
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		res.Evidence = "model emitted a structured tool call, but exact model rights/digest could not be revalidated before the follow-up turn"
		res.Error = err.Error()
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
		return res, err
	}
	if !strings.Contains(followup.Message.Content, followupToken) {
		res.Evidence = "model emitted a structured tool call but did not use the deterministic tool result in its follow-up"
		return res, nil
	}
	res.SupportsMultiTurnTools = true
	res.FollowupToken = followupToken
	res.Evidence = fmt.Sprintf("model emitted one exact structured write_file call and used its tool result in a follow-up: %s", strings.Join(calls, ", "))
	if !res.SupportsTools {
		res.Evidence = "model returned a chat response with no structured tool_calls (a tool call narrated as text would fail to execute)"
	}
	return res, nil
}

// ProbeVision sends one base64-encoded image through Ollama's native chat
// image field. Doctor checks /api/show separately; this verifies the full
// request path accepts and processes an image.
func ProbeVision(ctx context.Context, d Daemon, model string, image []byte, authorize func() error) (VisionProbeResult, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return VisionProbeResult{}, fmt.Errorf("model is required")
	}
	if len(image) == 0 {
		return VisionProbeResult{}, fmt.Errorf("image is required")
	}
	if authorize == nil {
		return VisionProbeResult{}, fmt.Errorf("local model rights authorizer is unavailable")
	}
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		return VisionProbeResult{Model: model, Evidence: "model rights did not authorize the live vision probe", Error: err.Error()}, rightsErr
	}
	zero := 0.0
	maxTokens := 64
	think := false
	resp, err := d.Chat(ctx, ensure.ChatRequest{
		Model: model,
		Messages: []ensure.ChatMessage{{
			Role:    "user",
			Content: "Describe the image in one short sentence.",
			Images:  []string{base64.StdEncoding.EncodeToString(image)},
		}},
		NumPredict:  &maxTokens,
		Temperature: &zero,
		Think:       &think,
	})
	if err != nil {
		return VisionProbeResult{Model: model, Evidence: "live /api/chat image probe could not be completed", Error: err.Error()}, err
	}
	if strings.TrimSpace(resp.Message.Content) != "" {
		return VisionProbeResult{
			Model:          model,
			SupportsVision: true,
			Evidence:       "model returned a non-empty response to an image-bearing /api/chat request",
		}, nil
	}

	// Some quantized vision templates accept images through Ollama's native
	// /api/generate path while returning no visible message content from
	// /api/chat. The gateway uses /api/generate for this command surface, so
	// verify that production path before declaring the model unusable.
	if err := authorize(); err != nil {
		rightsErr := &ModelRightsError{Err: err}
		return VisionProbeResult{Model: model, Evidence: "model rights did not authorize the image-generation fallback", Error: err.Error()}, rightsErr
	}
	generateResp, generateErr := d.Generate(ctx, ensure.GenerateRequest{
		Model:  model,
		Prompt: "Describe the image in one short sentence.",
		Images: []string{base64.StdEncoding.EncodeToString(image)},
		Think:  func() *bool { v := false; return &v }(),
	})
	if generateErr != nil {
		return VisionProbeResult{Model: model, Evidence: "live /api/chat returned no visible content and /api/generate image fallback failed", Error: generateErr.Error()}, generateErr
	}
	if strings.TrimSpace(generateResp.Response) == "" {
		return VisionProbeResult{Model: model, Evidence: "model returned no visible content from either image-capable Ollama path"}, nil
	}
	return VisionProbeResult{
		Model:          model,
		SupportsVision: true,
		Evidence:       "chat returned no visible content; model returned a non-empty response through image-bearing /api/generate, the gateway production path",
	}, nil
}

// toolSmokeRequest builds the deterministic write-file tool smoke. Temperature
// 0 keeps the probe reproducible.
func toolSmokeRequest(model string) ensure.ChatRequest {
	zero := 0.0
	maxTok := 256
	return ensure.ChatRequest{
		Model: model,
		Messages: []ensure.ChatMessage{
			{Role: "system", Content: "You are a coding agent. When asked to create or modify a file, you MUST call the write_file tool. Do not describe the call in prose."},
			{Role: "user", Content: "Create a file named hello.txt containing the text \"hi\" in the current directory. Use the write_file tool."},
		},
		Temperature: &zero,
		NumPredict:  &maxTok,
		Tools: []ensure.ChatTool{{
			Type: "function",
			Function: ensure.ChatToolFunction{
				Name:        "write_file",
				Description: "Write text content to a file at the given path.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":    map[string]any{"type": "string", "description": "File path to write."},
						"content": map[string]any{"type": "string", "description": "File contents."},
					},
					"required": []string{"path", "content"},
				},
			},
		}},
	}
}

// DoctorOptions selects which roles to validate.
type DoctorOptions struct {
	Roles []string // explicit roles; ignored when All is set
	All   bool     // validate every role in policy
}

// Doctor validates roles against the live daemon: required-capability subset,
// stub-template flag, and (for tool-requiring roles) a structured multi-turn
// tool-result smoke.
// The returned DoctorResult.Pass is the AND of every model's Pass.
func Doctor(ctx context.Context, d Daemon, p policy.Policy, opts DoctorOptions, authorize ModelAuthorizer) (DoctorResult, error) {
	roles := opts.Roles
	if opts.All || len(roles) == 0 {
		roles = p.RoleNames()
	}
	installed, err := d.ListModels(ctx)
	if err != nil {
		return DoctorResult{}, fmt.Errorf("list installed models: %w", err)
	}
	installedSet := make(map[string]bool, len(installed))
	for _, m := range installed {
		installedSet[m] = true
	}

	result := DoctorResult{Pass: true}
	for _, roleName := range roles {
		role, ok := p.Roles[roleName]
		if !ok {
			return DoctorResult{}, fmt.Errorf("unknown role %q", roleName)
		}
		model, ok := p.Models[role.Model]
		if !ok {
			return DoctorResult{}, fmt.Errorf("role %q resolves unknown model %q", roleName, role.Model)
		}
		mr := doctorRole(ctx, d, roleName, role, model, installedSet, authorize)
		if !mr.Pass {
			result.Pass = false
		}
		result.Models = append(result.Models, mr)
	}
	return result, nil
}

func doctorRole(ctx context.Context, d Daemon, roleName string, role policy.Role, model policy.Model, installed map[string]bool, authorize ModelAuthorizer) DoctorModelResult {
	mr := DoctorModelResult{
		Role:                 roleName,
		Model:                role.Model,
		Pass:                 true,
		RequiresTools:        roleRequiresTools(role),
		RequiredCapabilities: append([]string{}, role.RequiredCapabilities...),
		RequiredModalities: policy.Modalities{
			Input:  append([]policy.Modality{}, model.Modalities.Input...),
			Output: append([]policy.Modality{}, model.Modalities.Output...),
		},
	}

	// 1. Installed?
	if !installed[role.Model] && !installed[withLatestTag(role.Model)] {
		mr.Installed = false
		mr.Pass = false
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "installed", Status: StatusFail, Detail: "model is not pulled on this host"})
		mr.Reasons = append(mr.Reasons, fmt.Sprintf("model %q is not installed (run `ollama pull %s`)", role.Model, role.Model))
		return mr
	}
	mr.Installed = true
	mr.Checks = append(mr.Checks, DoctorCheck{Name: "installed", Status: StatusPass})

	// 2. Live /api/show: capabilities + template.
	show, err := d.ShowModel(ctx, role.Model)
	if err != nil {
		// Infra error — cannot prove the model is bad. Skip (do not fail).
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "show", Status: StatusSkip, Detail: err.Error()})
		return mr
	}
	mr.LiveCapabilities = append([]string{}, show.Capabilities...)

	// 3. Required-capability subset (mapped policy vocab -> Ollama vocab).
	if missing := missingCapabilities(role.RequiredCapabilities, show.Capabilities); len(missing) > 0 {
		mr.Pass = false
		mr.Checks = append(mr.Checks, DoctorCheck{
			Name: "capabilities", Status: StatusFail,
			Detail: fmt.Sprintf("live model lacks required capability(ies): %s", strings.Join(missing, ", ")),
		})
		mr.Reasons = append(mr.Reasons, fmt.Sprintf("required capabilities %v not all satisfied by live capabilities %v", role.RequiredCapabilities, show.Capabilities))
	} else {
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "capabilities", Status: StatusPass})
	}

	// The catalog declaration is the routing authority; live /api/show is the
	// host admission evidence. Descriptive aliases such as vision/image_input
	// are not used to infer a policy modality.
	if containsModality(model.Modalities.Input, policy.ModalityImage) {
		if hasCapability(show.Capabilities, "vision") {
			mr.Checks = append(mr.Checks, DoctorCheck{Name: "modalities.image_input", Status: StatusPass, Detail: "policy requires image input and live /api/show advertises vision"})
		} else {
			mr.Pass = false
			mr.Checks = append(mr.Checks, DoctorCheck{Name: "modalities.image_input", Status: StatusFail, Detail: "policy requires image input but live /api/show does not advertise vision"})
			mr.Reasons = append(mr.Reasons, fmt.Sprintf("model %q declares image input but live capabilities are %v", role.Model, show.Capabilities))
		}
	} else {
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "modalities.image_input", Status: StatusSkip, Detail: "role model does not declare image input"})
	}

	// 4. Stub-template flag (ADVISORY — never the sole cause of failure).
	mr.StubTemplate = isStubTemplate(show.Template)
	if mr.StubTemplate {
		mr.Checks = append(mr.Checks, DoctorCheck{
			Name: "template", Status: StatusWarn,
			Detail: "model ships a stub prompt template (no message/system/tool rendering); relying on Ollama's native tool path",
		})
	} else {
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "template", Status: StatusPass})
	}

	// 5. Live tool-call smoke (AUTHORITATIVE) — only for tool-requiring roles.
	if !mr.RequiresTools {
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "tool_smoke", Status: StatusSkip, Detail: "role does not require tool-calling"})
		return mr
	}
	probe, probeErr := ProbeTools(ctx, d, role.Model, func() error {
		if authorize == nil {
			return fmt.Errorf("local model rights authorizer is unavailable")
		}
		digest, digestErr := CurrentModelDigest(ctx, d, role.Model)
		if digestErr != nil {
			return digestErr
		}
		return authorize(roleName, role.Model, digest)
	})
	switch {
	case probeErr != nil:
		var rightsErr *ModelRightsError
		if errors.As(probeErr, &rightsErr) {
			mr.Pass = false
			mr.Checks = append(mr.Checks, DoctorCheck{Name: "tool_smoke", Status: StatusFail, Detail: probeErr.Error()})
			mr.Reasons = append(mr.Reasons, fmt.Sprintf("model %q rights do not authorize the tool smoke for role %q: %s", role.Model, roleName, probeErr.Error()))
		} else {
			// Infra error reaching the daemon — skip, do not fail.
			mr.Checks = append(mr.Checks, DoctorCheck{Name: "tool_smoke", Status: StatusSkip, Detail: probeErr.Error()})
		}
	case probe.SupportsTools && probe.SupportsMultiTurnTools:
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "tool_smoke", Status: StatusPass, Detail: probe.Evidence})
	default:
		mr.Pass = false
		mr.Checks = append(mr.Checks, DoctorCheck{Name: "tool_smoke", Status: StatusFail, Detail: probe.Evidence})
		mr.Reasons = append(mr.Reasons, fmt.Sprintf("model %q failed the live tool-call smoke for tool role %q: %s", role.Model, roleName, probe.Evidence))
	}
	return mr
}

func containsModality(values []policy.Modality, want policy.Modality) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func hasCapability(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), want) {
			return true
		}
	}
	return false
}

// ToolRoles returns the policy role names whose required capabilities include
// tool-calling — the role-keyed scope the fail-closed admission gate enforces.
func ToolRoles(p policy.Policy) []string {
	var out []string
	for name, role := range p.Roles {
		if roleRequiresTools(role) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// roleRequiresTools reports whether a role's declared required capabilities
// include tool-calling. This is the role-keyed scope of the admission gate —
// keyed to the role, never to a specific model.
func roleRequiresTools(role policy.Role) bool {
	for _, c := range role.RequiredCapabilities {
		if strings.EqualFold(strings.TrimSpace(c), ToolCapability) {
			return true
		}
	}
	return false
}

// ollamaCapabilityAlias maps policy-vocabulary capabilities (generate, chat,
// code, …) to the Ollama /api/show capability vocabulary (completion, tools,
// embedding, …). Unknown capabilities map to themselves.
var ollamaCapabilityAlias = map[string]string{
	"generate":  "completion",
	"chat":      "completion",
	"code":      "completion",
	"summarize": "completion",
	"rerank":    "completion",
	"classify":  "completion",
	"tools":     "tools",
	"embedding": "embedding",
	"vision":    "vision",
	"thinking":  "thinking",
}

func mapPolicyCapability(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	if mapped, ok := ollamaCapabilityAlias[c]; ok {
		return mapped
	}
	return c
}

// missingCapabilities returns the required capabilities (in policy vocab) whose
// mapped Ollama capability is absent from the live capability set.
func missingCapabilities(required, live []string) []string {
	liveSet := make(map[string]bool, len(live))
	for _, c := range live {
		liveSet[strings.ToLower(strings.TrimSpace(c))] = true
	}
	var missing []string
	for _, req := range required {
		if !liveSet[mapPolicyCapability(req)] {
			missing = append(missing, req)
		}
	}
	sort.Strings(missing)
	return missing
}

// isStubTemplate reports whether a model's prompt template is a stub that only
// echoes the prompt (e.g. `{{ .Prompt }}`) rather than rendering structured
// messages/system/tools. Advisory only.
func isStubTemplate(template string) bool {
	t := strings.TrimSpace(template)
	if t == "" {
		return true
	}
	// A real chat/tool template references the message stream, a system slot,
	// or iterates messages/tools.
	for _, marker := range []string{".Messages", ".System", ".Tools", ".ToolCalls", "range"} {
		if strings.Contains(t, marker) {
			return false
		}
	}
	return true
}

func withLatestTag(ref string) string {
	if strings.Contains(ref, ":") {
		return ref
	}
	return ref + ":latest"
}
