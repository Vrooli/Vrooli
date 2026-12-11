package models

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/policy"
)

// fakeDaemon is the injected daemon seam for deterministic tests.
type fakeDaemon struct {
	models               []string
	listErr              error
	shows                map[string]ensure.ShowResponse
	showErr              map[string]error
	toolNames            map[string][]string // model -> tool_call names to return
	toolArguments        map[string]map[string]any
	followupText         map[string]string
	errorFollowupText    map[string]string
	errorFollowupRetries bool
	badDomainModel       bool
	badImageCommand      bool
	chatErr              map[string]error
	chatImages           []string
	chatRequests         []ensure.ChatRequest
	chatCalls            int
	generateCalls        int
	emptyChat            bool
	inventory            []ensure.ModelInfo
	inventoryUnavailable bool
}

func (f *fakeDaemon) ListModels(ctx context.Context) ([]string, error) {
	return f.models, f.listErr
}

func (f *fakeDaemon) ListModelInventory(ctx context.Context) ([]ensure.ModelInfo, error) {
	if f.inventoryUnavailable {
		return nil, nil
	}
	if f.inventory == nil {
		out := make([]ensure.ModelInfo, 0, len(f.models))
		for _, model := range f.models {
			out = append(out, ensure.ModelInfo{Name: model, Digest: strings.Repeat("d", 64)})
		}
		return out, nil
	}
	return f.inventory, nil
}

func (f *fakeDaemon) ShowModel(ctx context.Context, model string) (ensure.ShowResponse, error) {
	if f.showErr != nil {
		if err := f.showErr[model]; err != nil {
			return ensure.ShowResponse{}, err
		}
	}
	return f.shows[model], nil
}

func (f *fakeDaemon) Chat(ctx context.Context, in ensure.ChatRequest) (ensure.ChatResponse, error) {
	f.chatCalls++
	f.chatRequests = append(f.chatRequests, in)
	for _, message := range in.Messages {
		f.chatImages = append(f.chatImages, message.Images...)
	}
	if f.chatErr != nil {
		if err := f.chatErr[in.Model]; err != nil {
			return ensure.ChatResponse{}, err
		}
	}
	var resp ensure.ChatResponse
	if len(in.Messages) > 0 && in.Messages[len(in.Messages)-1].Role == "user" && strings.Contains(in.Messages[len(in.Messages)-1].Content, "confirmation_token") {
		resp.Message.Content = "The tool result was written; confirmation_token=local-model-tool-ready"
		if f.followupText != nil && f.followupText[in.Model] != "" {
			resp.Message.Content = f.followupText[in.Model]
		}
		return resp, nil
	}
	if len(in.Messages) > 0 && in.Messages[len(in.Messages)-1].Role == "user" && strings.Contains(strings.ToLower(in.Messages[len(in.Messages)-1].Content), "report the error") {
		if f.errorFollowupRetries {
			var tc ensure.ChatToolCall
			tc.Function.Name = "write"
			tc.Function.Arguments = map[string]any{"path": "/protected/hello.txt", "content": "hi"}
			resp.Message.ToolCalls = append(resp.Message.ToolCalls, tc)
			return resp, nil
		}
		resp.Message.Content = "The write failed: permission denied because /protected is read-only."
		if f.errorFollowupText != nil {
			if text, ok := f.errorFollowupText[in.Model]; ok {
				resp.Message.Content = text
			}
		}
		return resp, nil
	}
	if len(in.Messages) > 0 && in.Messages[len(in.Messages)-1].Role == "user" && strings.Contains(strings.ToLower(in.Messages[len(in.Messages)-1].Content), "image-tools") {
		var tc ensure.ChatToolCall
		tc.Function.Name = "shell"
		command := `image-tools ai generate --prompt "a bunny" --wait --out /tmp/bunny.png`
		if f.badImageCommand {
			command = `image-tools generate --output /tmp/bunny.png "a bunny"`
		}
		tc.Function.Arguments = map[string]any{
			"command":     command,
			"description": "Generate a bunny image",
		}
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, tc)
		return resp, nil
	}
	if len(in.Messages) > 0 && in.Messages[len(in.Messages)-1].Role == "user" && strings.Contains(strings.ToLower(in.Messages[len(in.Messages)-1].Content), "generate_image") {
		var tc ensure.ChatToolCall
		tc.Function.Name = "generate_image"
		model := "flux-1"
		if f.badDomainModel {
			model = "m"
		}
		tc.Function.Arguments = map[string]any{"model": model, "prompt": "a red cube"}
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, tc)
		return resp, nil
	}
	for _, name := range f.toolNames[in.Model] {
		var tc ensure.ChatToolCall
		tc.Function.Name = name
		if f.toolArguments != nil && f.toolArguments[in.Model] != nil {
			tc.Function.Arguments = f.toolArguments[in.Model]
		} else {
			tc.Function.Arguments = map[string]any{"path": "/tmp/hello.txt", "content": "hi"}
		}
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, tc)
	}
	if len(resp.Message.ToolCalls) == 0 {
		resp.Message.Content = `{"name":"write_file","arguments":{}}` // narrated as text
	}
	if f.emptyChat {
		resp.Message.Content = ""
	}
	return resp, nil
}

func (f *fakeDaemon) Generate(ctx context.Context, in ensure.GenerateRequest) (ensure.GenerateResponse, error) {
	f.generateCalls++
	if len(in.Images) > 0 {
		return ensure.GenerateResponse{Response: "generated vision response"}, nil
	}
	return ensure.GenerateResponse{}, nil
}

func testProbeAuthorization(err error) func() error {
	return func() error { return err }
}

func testModelAuthorizer(err error) ModelAuthorizer {
	return func(_, _, _ string) error { return err }
}

func TestCurrentModelDigestRequiresExactInventoryEntry(t *testing.T) {
	want := strings.Repeat("a", 64)
	d := &fakeDaemon{inventory: []ensure.ModelInfo{{Name: "qwen3.5:9b", Digest: want}}}
	got, err := CurrentModelDigest(context.Background(), d, "qwen3.5:9b")
	if err != nil || got != want {
		t.Fatalf("CurrentModelDigest = %q, %v; want %q", got, err, want)
	}
	if _, err := CurrentModelDigest(context.Background(), d, "qwen3.5:4b"); err == nil {
		t.Fatal("missing exact runtime model identity was accepted")
	}
	d.inventoryUnavailable = true
	if _, err := CurrentModelDigest(context.Background(), d, "qwen3.5:9b"); err == nil {
		t.Fatal("missing runtime inventory was accepted")
	}
}

func TestDoctorRechecksCurrentArtifactDigestBeforeToolSmoke(t *testing.T) {
	digest := strings.Repeat("e", 64)
	d := &fakeDaemon{
		models:    []string{"gemma4:12b"},
		inventory: []ensure.ModelInfo{{Name: "gemma4:12b", Digest: digest}},
		shows:     map[string]ensure.ShowResponse{"gemma4:12b": {Template: "{{ .Messages }}", Capabilities: []string{"completion", "tools", "vision"}}},
		toolNames: map[string][]string{"gemma4:12b": {"write"}},
	}
	var gotDigest string
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, func(_, _, got string) error {
		gotDigest = got
		return nil
	})
	if err != nil || !res.Pass {
		t.Fatalf("Doctor = %+v, %v", res, err)
	}
	if gotDigest != digest {
		t.Fatalf("doctor authorizer digest=%q, want %q", gotDigest, digest)
	}
}

func TestList(t *testing.T) {
	d := &fakeDaemon{models: []string{"gemma4:12b", "qwen3.5:9b"}}
	res, err := List(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Models) != 2 {
		t.Fatalf("models=%v", res.Models)
	}
}

func TestInventoryAttributesPolicyReachabilityAndRegeneration(t *testing.T) {
	d := &fakeDaemon{inventory: []ensure.ModelInfo{
		{Name: "orphan:latest", Digest: "sha256:orphan", Size: 11},
		{Name: "primary:latest", Digest: "sha256:primary", Size: 22},
	}}
	p := policy.Policy{Roles: map[string]policy.Role{
		"code.local": {Model: "primary:latest", Fallbacks: []string{"fallback:latest"}},
	}}
	res, err := Inventory(context.Background(), d, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Models) != 2 || res.TotalBytes != 33 {
		t.Fatalf("inventory = %+v", res)
	}
	if res.Models[0].Name != "orphan:latest" || res.Models[0].PolicyReachable {
		t.Fatalf("orphan reachability = %+v", res.Models[0])
	}
	if res.Models[0].Regenerable || res.Models[1].Regenerable {
		t.Fatalf("tag inventory implied exact regeneration without owner evidence: %+v", res.Models)
	}
	for _, model := range res.Models {
		if model.RegenerableReason == "" {
			t.Fatalf("missing regeneration evidence reason: %+v", model)
		}
	}
	if !res.Models[1].PolicyReachable {
		t.Fatalf("policy reachability = %+v, want primary reachable", res.Models[1])
	}
}

func TestProbeTools_StructuredCallsPass(t *testing.T) {
	d := &fakeDaemon{toolNames: map[string][]string{"gemma4:12b": {"write"}}}
	res, err := ProbeTools(context.Background(), d, "gemma4:12b", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !res.SupportsTools || !res.SupportsMultiTurnTools || res.FollowupToken != "local-model-tool-ready" {
		t.Errorf("expected supports_tools, got %+v", res)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0] != "write" {
		t.Errorf("tool calls = %v", res.ToolCalls)
	}
	if len(d.chatRequests) < 4 || d.chatRequests[0].Model != "gemma4:12b" || d.chatRequests[1].Model != d.chatRequests[0].Model {
		t.Fatalf("tool probe did not make the expected calls against the exact same model: %+v", d.chatRequests)
	}
	if !res.Passed {
		t.Fatalf("full suite should pass for a capable fake: %+v", res)
	}
	conversation := d.chatRequests[1].Messages
	if len(conversation) < 5 || conversation[len(conversation)-3].Role != "assistant" || len(conversation[len(conversation)-3].ToolCalls) != 1 || conversation[len(conversation)-2].Role != "tool" || conversation[len(conversation)-2].ToolName != "write" {
		t.Fatalf("follow-up omitted the exact structured tool exchange: %+v", conversation)
	}
}

func TestProbeToolsRejectsWrongArgumentsAndFollowupThatIgnoresToolResult(t *testing.T) {
	for _, tc := range []struct {
		name string
		d    *fakeDaemon
	}{
		{name: "wrong arguments", d: &fakeDaemon{toolNames: map[string][]string{"m": {"write"}}, toolArguments: map[string]map[string]any{"m": {"path": "other.txt", "content": "hi"}}}},
		{name: "ignored tool result", d: &fakeDaemon{toolNames: map[string][]string{"m": {"write"}}, followupText: map[string]string{"m": "done"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ProbeTools(context.Background(), tc.d, "m", testProbeAuthorization(nil))
			if err != nil || res.SupportsMultiTurnTools {
				t.Fatalf("ProbeTools = %+v, %v; weak multi-turn result must fail closed", res, err)
			}
		})
	}
}

func TestProbeToolsReauthorizesExactModelBeforeFollowup(t *testing.T) {
	d := &fakeDaemon{toolNames: map[string][]string{"m": {"write"}}}
	checks := 0
	res, err := ProbeTools(context.Background(), d, "m", func() error {
		checks++
		if checks == 2 {
			return errors.New("model digest changed after structured tool call")
		}
		return nil
	})
	if err == nil || checks != 2 || d.chatCalls != 1 || res.SupportsMultiTurnTools {
		t.Fatalf("ProbeTools=%+v err=%v checks=%d chatCalls=%d; follow-up must be withheld after rights/digest drift", res, err, checks, d.chatCalls)
	}
}

func TestProbeTools_TextOnlyFails(t *testing.T) {
	d := &fakeDaemon{toolNames: map[string][]string{}} // returns no tool_calls
	res, err := ProbeTools(context.Background(), d, "weakmodel", testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.SupportsTools {
		t.Errorf("expected supports_tools=false for a text-only response, got %+v", res)
	}
}

func TestProbeTools_InfraErrorPropagates(t *testing.T) {
	d := &fakeDaemon{chatErr: map[string]error{"m": errors.New("connection refused")}}
	res, err := ProbeTools(context.Background(), d, "m", testProbeAuthorization(nil))
	if err == nil {
		t.Fatal("expected error to propagate")
	}
	if res.SupportsTools {
		t.Error("infra error must not report supports_tools")
	}
}

func TestProbeVisionSendsImageAndPassesOnResponse(t *testing.T) {
	d := &fakeDaemon{}
	res, err := ProbeVision(context.Background(), d, "gemma4:12b", []byte("image-bytes"), testProbeAuthorization(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !res.SupportsVision {
		t.Fatalf("expected supports_vision, got %+v", res)
	}
	if len(d.chatImages) != 1 || d.chatImages[0] == "" {
		t.Fatalf("expected one base64 image, got %v", d.chatImages)
	}
}

func TestProbeToolsRightsDenialStopsBeforeProviderCall(t *testing.T) {
	d := &fakeDaemon{}
	res, err := ProbeTools(context.Background(), d, "gemma4:12b", testProbeAuthorization(errors.New("rights unknown")))
	if err == nil || res.Error != "rights unknown" {
		t.Fatalf("unqualified probe result=%+v err=%v", res, err)
	}
	if d.chatCalls != 0 {
		t.Fatalf("unqualified tool probe invoked chat %d times", d.chatCalls)
	}
}

func TestProbeVisionRechecksRightsBeforeGenerateFallback(t *testing.T) {
	d := &fakeDaemon{emptyChat: true}
	checks := 0
	authorize := func() error {
		checks++
		if checks == 1 {
			return nil
		}
		return errors.New("artifact or context changed")
	}
	res, err := ProbeVision(context.Background(), d, "gemma4:12b", []byte("image-bytes"), authorize)
	if err == nil || res.Error != "artifact or context changed" {
		t.Fatalf("stale fallback rights result=%+v err=%v", res, err)
	}
	if checks != 2 || d.chatCalls != 1 || d.generateCalls != 0 {
		t.Fatalf("checks=%d chat=%d generate=%d", checks, d.chatCalls, d.generateCalls)
	}
}

// testPolicy builds a minimal in-memory policy mirroring the real shape.
func testPolicy() policy.Policy {
	return policy.Policy{
		SchemaVersion: "test",
		Roles: map[string]policy.Role{
			"code.local": {
				Model:                "gemma4:12b",
				RequiredCapabilities: []string{"generate", "code", "tools"},
			},
			"chat.default": {
				Model:                "qwen3.5:9b",
				RequiredCapabilities: []string{"generate", "chat"},
			},
			"embedding.default": {
				Model:                "nomic-embed-text:latest",
				RequiredCapabilities: []string{"embedding"},
			},
		},
		Models: map[string]policy.Model{
			"gemma4:12b":              {Capabilities: []string{"completion", "tools"}, Modalities: policy.Modalities{Input: []policy.Modality{policy.ModalityText, policy.ModalityImage}, Output: []policy.Modality{policy.ModalityText}}},
			"qwen3.5:9b":              {Capabilities: []string{"completion", "tools"}, Modalities: policy.Modalities{Input: []policy.Modality{policy.ModalityText}, Output: []policy.Modality{policy.ModalityText}}},
			"nomic-embed-text:latest": {Capabilities: []string{"embedding"}, Modalities: policy.Modalities{Input: []policy.Modality{policy.ModalityText}, Output: []policy.Modality{policy.ModalityVector}}},
		},
	}
}

// TestDoctor_StubTemplateButToolsWork is the cornerstone: gemma4's stub
// template must be FLAGGED (warn) yet the role PASSES because the live tool
// smoke succeeds (behavioral authority). This is the regression that protects
// the proven-working production model from over-blocking.
func TestDoctor_StubTemplateButToolsWork(t *testing.T) {
	d := &fakeDaemon{
		models:    []string{"gemma4:12b"},
		shows:     map[string]ensure.ShowResponse{"gemma4:12b": {Template: "{{ .Prompt }}", Capabilities: []string{"completion", "tools", "vision"}}},
		toolNames: map[string][]string{"gemma4:12b": {"write"}},
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pass {
		t.Fatalf("expected overall pass, got %+v", res.Models)
	}
	mr := res.Models[0]
	if !mr.StubTemplate {
		t.Error("expected stub template to be flagged")
	}
	if !mr.Pass {
		t.Error("expected the role to pass (tool smoke is authoritative)")
	}
	if !hasCheck(mr, "template", StatusWarn) {
		t.Error("expected a warn-level template check")
	}
	if !hasCheck(mr, "tool_smoke", StatusPass) {
		t.Error("expected a passing tool_smoke check")
	}
}

// TestDoctor_ToolSmokeFailureFails: a tool role whose model does NOT emit
// structured tool_calls must FAIL — the real silent-success failure class.
func TestDoctor_ToolSmokeFailureFails(t *testing.T) {
	d := &fakeDaemon{
		models:    []string{"gemma4:12b"},
		shows:     map[string]ensure.ShowResponse{"gemma4:12b": {Template: "{{ .Messages }}", Capabilities: []string{"completion", "tools"}}},
		toolNames: map[string][]string{}, // no tool_calls -> text-only
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass {
		t.Fatal("expected fail when the tool smoke returns no structured tool_calls")
	}
	if !hasCheck(res.Models[0], "tool_smoke", StatusFail) {
		t.Error("expected a failing tool_smoke check")
	}
}

func TestDoctor_ToolResultIgnoredFails(t *testing.T) {
	d := &fakeDaemon{
		models:       []string{"gemma4:12b"},
		shows:        map[string]ensure.ShowResponse{"gemma4:12b": {Template: "{{ .Messages }}", Capabilities: []string{"completion", "tools"}}},
		toolNames:    map[string][]string{"gemma4:12b": {"write"}},
		followupText: map[string]string{"gemma4:12b": "I did not use the tool result."},
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass || !hasCheck(res.Models[0], "tool_smoke", StatusFail) {
		t.Fatalf("doctor accepted a model that ignored the tool result: %+v", res.Models)
	}
}

// TestDoctor_MissingCapabilityFails: live model lacking a required capability.
func TestDoctor_MissingCapabilityFails(t *testing.T) {
	d := &fakeDaemon{
		models:    []string{"gemma4:12b"},
		shows:     map[string]ensure.ShowResponse{"gemma4:12b": {Template: "{{ .Messages }}", Capabilities: []string{"completion"}}}, // no tools
		toolNames: map[string][]string{"gemma4:12b": {"write"}},
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass {
		t.Fatal("expected fail when live capabilities lack 'tools'")
	}
	if !hasCheck(res.Models[0], "capabilities", StatusFail) {
		t.Error("expected a failing capabilities check")
	}
}

func TestDoctor_MissingDeclaredImageInputFails(t *testing.T) {
	d := &fakeDaemon{
		models:    []string{"gemma4:12b"},
		shows:     map[string]ensure.ShowResponse{"gemma4:12b": {Template: "{{ .Messages }}", Capabilities: []string{"completion", "tools"}}},
		toolNames: map[string][]string{"gemma4:12b": {"write"}},
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass {
		t.Fatal("expected fail when declared image input is absent from live capabilities")
	}
	if !hasCheck(res.Models[0], "modalities.image_input", StatusFail) {
		t.Fatal("expected a failing image-input modality check")
	}
}

// TestDoctor_NotInstalledFails: role model not pulled.
func TestDoctor_NotInstalledFails(t *testing.T) {
	d := &fakeDaemon{models: []string{"qwen3.5:9b"}} // gemma4 absent
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass || res.Models[0].Installed {
		t.Fatal("expected fail for a non-installed role model")
	}
}

// TestDoctor_NonToolRoleSkipsSmoke: embedding role passes without a tool smoke.
func TestDoctor_NonToolRoleSkipsSmoke(t *testing.T) {
	d := &fakeDaemon{
		models: []string{"nomic-embed-text:latest"},
		shows:  map[string]ensure.ShowResponse{"nomic-embed-text:latest": {Template: "{{ .Prompt }}", Capabilities: []string{"embedding"}}},
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"embedding.default"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pass {
		t.Fatalf("expected embedding role to pass, got %+v", res.Models)
	}
	if !hasCheck(res.Models[0], "tool_smoke", StatusSkip) {
		t.Error("expected tool_smoke to be skipped for a non-tool role")
	}
}

// TestDoctor_ShowInfraErrorSkips: a daemon /api/show error must not fail the
// model (can't prove it's bad).
func TestDoctor_ShowInfraErrorSkips(t *testing.T) {
	d := &fakeDaemon{
		models:  []string{"gemma4:12b"},
		showErr: map[string]error{"gemma4:12b": errors.New("connection refused")},
	}
	res, err := Doctor(context.Background(), d, testPolicy(), DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pass {
		t.Error("an /api/show infra error must skip, not fail")
	}
}

// TestDoctor_ModelSwapInheritsValidation proves the gate is role-keyed, not
// model-keyed: swapping code.local's model to a different ref re-runs the same
// validation against the new model.
func TestDoctor_ModelSwapInheritsValidation(t *testing.T) {
	p := testPolicy()
	role := p.Roles["code.local"]
	role.Model = "qwen3.5:9b" // swap the model filling the role
	p.Roles["code.local"] = role

	d := &fakeDaemon{
		models:    []string{"qwen3.5:9b"},
		shows:     map[string]ensure.ShowResponse{"qwen3.5:9b": {Template: "{{ .Messages }}", Capabilities: []string{"completion", "tools"}}},
		toolNames: map[string][]string{"qwen3.5:9b": {"write"}},
	}
	res, err := Doctor(context.Background(), d, p, DoctorOptions{Roles: []string{"code.local"}}, testModelAuthorizer(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pass || res.Models[0].Model != "qwen3.5:9b" {
		t.Fatalf("swapped model must inherit the role's validation, got %+v", res.Models)
	}
}

func TestIsStubTemplate(t *testing.T) {
	cases := []struct {
		tmpl string
		stub bool
	}{
		{"{{ .Prompt }}", true},
		{"", true},
		{"{{ .System }}\n{{ .Prompt }}", false},
		{"{{ range .Messages }}{{ .Content }}{{ end }}", false},
		{"{{ if .Tools }}tools{{ end }}{{ .Prompt }}", false},
	}
	for _, tc := range cases {
		if got := isStubTemplate(tc.tmpl); got != tc.stub {
			t.Errorf("isStubTemplate(%q)=%v want %v", tc.tmpl, got, tc.stub)
		}
	}
}

func TestMissingCapabilities(t *testing.T) {
	// generate/code map to completion; tools maps to tools.
	missing := missingCapabilities([]string{"generate", "code", "tools"}, []string{"completion"})
	if len(missing) != 1 || missing[0] != "tools" {
		t.Errorf("missing=%v want [tools]", missing)
	}
	if m := missingCapabilities([]string{"generate", "code", "tools"}, []string{"completion", "tools"}); len(m) != 0 {
		t.Errorf("expected no missing, got %v", m)
	}
}

func hasCheck(mr DoctorModelResult, name string, status CheckStatus) bool {
	for _, c := range mr.Checks {
		if c.Name == name && c.Status == status {
			return true
		}
	}
	return false
}
