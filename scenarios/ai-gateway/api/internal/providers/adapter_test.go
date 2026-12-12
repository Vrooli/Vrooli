package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestAdapter_ListRoles_ParsesResourcePolicyOutput(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY] [REQ:AIGW-INVENTORY-ROLES]
	runner := &fakeRunner{results: map[string]Result{
		"resource-ollama policy roles --json": {Stdout: `{
			"roles": [
				{
					"schema_version": "2026-06-10",
					"role": "embedding.default",
					"required_capabilities": ["embedding"],
					"capabilities": ["embedding"]
				},
				{
					"schema_version": "2026-06-10",
					"role": "chat.default",
					"required_capabilities": ["chat", "generate"],
					"capabilities": ["chat", "generate", "summarize"]
				}
			]
		}`},
	}}

	inventory, err := (Adapter{
		Provider:    ProviderOllama,
		CommandName: "resource-ollama",
		Locality:    "local",
		Runner:      runner,
	}).ListRoles(context.Background())
	if err != nil {
		t.Fatalf("ListRoles() error = %v", err)
	}
	if got, want := len(inventory.Roles), 2; got != want {
		t.Fatalf("roles len = %d, want %d", got, want)
	}
	if inventory.Roles[0].Role != "chat.default" {
		t.Fatalf("roles sorted by role, first = %q", inventory.Roles[0].Role)
	}
	role := inventory.Roles[1]
	if role.Provider != ProviderOllama || role.Locality != "local" || role.Status != "available" {
		t.Fatalf("role metadata = %+v", role)
	}
	if strings.Join(role.Capabilities, ",") != "embedding" {
		t.Fatalf("capabilities = %v", role.Capabilities)
	}
	if role.PolicySchemaVersion != "2026-06-10" {
		t.Fatalf("policy schema = %q", role.PolicySchemaVersion)
	}
	if len(runner.Commands) != 2 || runner.Commands[0].String() != "resource-ollama policy roles --json" || runner.Commands[1].String() != "resource-ollama models inventory --json" {
		t.Fatalf("commands = %+v", runner.Commands)
	}
}

func TestAdapter_ListRoles_MapsMalformedJSON(t *testing.T) { // [REQ:AIGW-PROVIDER-FAILURES]
	runner := &fakeRunner{results: map[string]Result{
		"resource-openrouter policy roles --json": {Stdout: `not-json`},
	}}

	_, err := (Adapter{
		Provider:    ProviderOpenRouter,
		CommandName: "resource-openrouter",
		Locality:    "remote",
		Runner:      runner,
	}).ListRoles(context.Background())
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) {
		t.Fatalf("error = %T %v, want CommandError", err, err)
	}
	if cmdErr.Code != "malformed_json" {
		t.Fatalf("code = %q", cmdErr.Code)
	}
}

func TestOllamaRoleInventoryBindsRuntimeIdentityToCurrentDigest(t *testing.T) {
	digest := strings.Repeat("c", 64)
	runner := &fakeRunner{results: map[string]Result{
		"resource-ollama policy roles --json":     {Stdout: `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","rights":{"artifact_id":"artifact-1","revision":"rev-1"},"runtime_identity":{"provider":"ollama","model":"qwen3.5:9b","artifact_id":"artifact-1","artifact_revision":"rev-1","digest_kind":"ollama_model_contents","digest":"` + digest + `","source":"ollama /api/tags","observed_at":"2026-11-11"},"required_capabilities":["generate"]}]}`},
		"resource-ollama models inventory --json": {Stdout: `{"source":"ollama /api/tags","models":[{"name":"qwen3.5:9b","digest":"` + digest + `"}]}`},
	}}
	inventory, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: runner}).ListRoles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Roles) != 1 {
		t.Fatalf("roles = %+v", inventory.Roles)
	}
	role := inventory.Roles[0]
	if role.RuntimeIdentity == nil || role.ObservedRuntimeDigest != digest || role.RuntimeIdentity.Digest != digest {
		t.Fatalf("runtime identity was not bound to observed inventory: %+v", role)
	}
	if len(inventory.Warnings) != 0 {
		t.Fatalf("warnings = %v, want none for matching model and digest", inventory.Warnings)
	}
}

func TestOllamaRoleInventoryWarnsWhenConfiguredModelIsNotProvenPresent(t *testing.T) {
	policy := `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","required_capabilities":["chat"]}]}`
	cases := map[string]struct {
		policyOutput    string
		inventoryOutput string
		inventoryErr    error
		wantWarning     string
	}{
		"missing installed tag": {
			inventoryOutput: `{"models":[{"name":"qwen3.5:4b","digest":"` + strings.Repeat("d", 64) + `"}]}`,
			wantWarning:     `ollama role "chat.default" selects model "qwen3.5:9b" that is absent from installed model inventory`,
		},
		"digest missing": {
			inventoryOutput: `{"models":[{"name":"qwen3.5:9b"}]}`,
			wantWarning:     `ollama role "chat.default" model "qwen3.5:9b" has no observed installed digest`,
		},
		"owner read failed": {
			inventoryErr: errors.New("owner unavailable"),
			wantWarning:  "Ollama installed model inventory unavailable; model-tag, digest, and rights state remain unknown",
		},
		"models field malformed": {
			inventoryOutput: `{}`,
			wantWarning:     "Ollama installed model inventory unavailable; model-tag, digest, and rights state remain unknown",
		},
		"installed entry missing name": {
			inventoryOutput: `{"models":[{}]}`,
			wantWarning:     "Ollama installed model inventory unavailable; model-tag, digest, and rights state remain unknown",
		},
		"configured model missing": {
			policyOutput:    `{"roles":[{"schema_version":"1","role":"chat.default","locality":"local","required_capabilities":["chat"]}]}`,
			inventoryOutput: `{"models":[]}`,
			wantWarning:     `ollama role "chat.default" has no configured model identity`,
		},
		"runtime identity missing": {
			policyOutput:    `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","required_capabilities":["chat"]}]}`,
			inventoryOutput: `{"models":[{"name":"qwen3.5:9b","digest":"` + strings.Repeat("d", 64) + `"}]}`,
			wantWarning:     `ollama role "chat.default" model "qwen3.5:9b" has no configured runtime artifact identity; currency is unknown`,
		},
		"runtime identity digest missing": {
			policyOutput:    `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","required_capabilities":["chat"],"runtime_identity":{"provider":"ollama","model":"qwen3.5:9b"}}]}`,
			inventoryOutput: `{"models":[{"name":"qwen3.5:9b","digest":"` + strings.Repeat("d", 64) + `"}]}`,
			wantWarning:     `ollama role "chat.default" model "qwen3.5:9b" runtime artifact identity has no configured digest; currency is unknown`,
		},
		"installed digest malformed": {
			policyOutput:    `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","required_capabilities":["chat"],"runtime_identity":{"provider":"ollama","model":"qwen3.5:9b","digest":"` + strings.Repeat("c", 64) + `"}}]}`,
			inventoryOutput: `{"models":[{"name":"qwen3.5:9b","digest":"not-a-digest"}]}`,
			wantWarning:     `ollama role "chat.default" model "qwen3.5:9b" has a malformed observed installed digest; currency is unknown`,
		},
		"configured identity digest malformed": {
			policyOutput:    `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","required_capabilities":["chat"],"runtime_identity":{"provider":"ollama","model":"qwen3.5:9b","digest":"not-a-digest"}}]}`,
			inventoryOutput: `{"models":[{"name":"qwen3.5:9b","digest":"` + strings.Repeat("d", 64) + `"}]}`,
			wantWarning:     `ollama role "chat.default" model "qwen3.5:9b" runtime artifact identity has a malformed digest; currency is unknown`,
		},
		"installed digest differs from configured identity": {
			policyOutput:    `{"roles":[{"schema_version":"1","role":"chat.default","model":"qwen3.5:9b","locality":"local","required_capabilities":["chat"],"runtime_identity":{"provider":"ollama","model":"qwen3.5:9b","artifact_id":"artifact-1","artifact_revision":"rev-1","digest_kind":"ollama_model_contents","digest":"` + strings.Repeat("c", 64) + `","source":"ollama /api/tags","observed_at":"2026-11-11"}}]}`,
			inventoryOutput: `{"models":[{"name":"qwen3.5:9b","digest":"` + strings.Repeat("d", 64) + `"}]}`,
			wantWarning:     `ollama role "chat.default" model "qwen3.5:9b" has an installed digest different from its configured runtime identity`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			policyOutput := tc.policyOutput
			if policyOutput == "" {
				policyOutput = policy
			}
			runner := &fakeRunner{results: map[string]Result{
				"resource-ollama policy roles --json": {Stdout: policyOutput},
			}}
			if tc.inventoryErr != nil {
				runner.errors = map[string]error{"resource-ollama models inventory --json": tc.inventoryErr}
			} else {
				runner.results["resource-ollama models inventory --json"] = Result{Stdout: tc.inventoryOutput}
			}
			inventory, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: runner}).ListRoles(context.Background())
			if err != nil {
				t.Fatalf("ListRoles() error = %v", err)
			}
			if len(inventory.Warnings) != 1 || inventory.Warnings[0] != tc.wantWarning {
				t.Fatalf("warnings = %v, want [%q]", inventory.Warnings, tc.wantWarning)
			}
		})
	}
}

func TestAdapter_Smoke_MapsMissingBinary(t *testing.T) { // [REQ:AIGW-INVENTORY-SMOKE] [REQ:AIGW-PROVIDER-FAILURES]
	runner := &fakeRunner{errors: map[string]error{
		"resource-openrouter policy roles --json": &CommandError{Code: "missing_binary", Command: "resource-openrouter policy roles --json", ExitCode: -1},
	}}

	smoke := (Adapter{
		Provider:    ProviderOpenRouter,
		CommandName: "resource-openrouter",
		Locality:    "remote",
		Runner:      runner,
	}).Smoke(context.Background())
	if smoke.Status != "unavailable" || smoke.Code != "missing_binary" {
		t.Fatalf("smoke = %+v", smoke)
	}
}

func TestAdapterMultimodalUsesJSONStdinAndNeverArgv(t *testing.T) { // [REQ:AIGW-MULTIMODAL-CONTRACT]
	runner := &fakeRunner{results: map[string]Result{
		"resource-ollama gateway generate --role vision.default --json --input-json-stdin": {Stdout: `{"response":"ok"}`},
	}}
	image := []byte{1, 2, 3}
	command, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: runner}).executionCommand(ExecutionRequest{
		Kind:        sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION,
		Role:        "vision.default",
		InputText:   "describe",
		Timeout:     time.Second,
		Attachments: []*sharedv1.Attachment{{MediaType: "image/png", Payload: &sharedv1.Attachment_InlineBytes{InlineBytes: image}}},
	})
	if err != nil {
		t.Fatalf("executionCommand: %v", err)
	}
	if command.String() != "resource-ollama gateway generate --role vision.default --json --input-json-stdin" {
		t.Fatalf("command = %q", command.String())
	}
	var envelope struct {
		Prompt string `json:"prompt"`
		Images []struct {
			DataB64 string `json:"data_b64"`
		} `json:"images"`
	}
	if err := json.Unmarshal([]byte(command.Stdin), &envelope); err != nil {
		t.Fatalf("decode stdin: %v", err)
	}
	if envelope.Prompt != "describe" || len(envelope.Images) != 1 || envelope.Images[0].DataB64 != base64.StdEncoding.EncodeToString(image) {
		t.Fatalf("envelope = %+v", envelope)
	}
}

func TestOllamaExecutionBindsExactResolvedModel(t *testing.T) {
	rightsSHA := strings.Repeat("e", 64)
	evaluatedAt := "2026-11-11T12:00:00Z"
	command, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local"}).executionCommand(ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION, Role: "chat.default", ExpectedModel: "qwen3.5:9b", ExpectedArtifactDigest: strings.Repeat("c", 64),
		ExpectedRightsDecisionSHA256: rightsSHA, ExpectedRightsEvaluatedAt: evaluatedAt,
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, InputText: "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command.String(), "--expected-model qwen3.5:9b") ||
		!strings.Contains(command.String(), "--expected-artifact-digest "+strings.Repeat("c", 64)) ||
		!strings.Contains(command.String(), "--expected-rights-decision-sha256 "+rightsSHA) ||
		!strings.Contains(command.String(), "--expected-rights-evaluated-at "+evaluatedAt) ||
		!strings.Contains(command.String(), "--require-loopback") {
		t.Fatalf("execution command did not bind resolved model and rights receipt: %q", command.String())
	}
}

func TestOllamaLocalOnlyEmbeddingPassesLoopbackAndExpectedArtifactDigest(t *testing.T) {
	command, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local"}).executionCommand(ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_TEXT_EMBEDDING, Role: "embedding.default",
		ExpectedModel: "nomic-embed-text:latest", ExpectedArtifactDigest: strings.Repeat("d", 64),
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, InputText: "text",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command.String(), "gateway embed") || !strings.Contains(command.String(), "--require-loopback") ||
		!strings.Contains(command.String(), "--expected-artifact-digest "+strings.Repeat("d", 64)) {
		t.Fatalf("local-only embedding command is not artifact and endpoint bound: %q", command.String())
	}
}

func TestAdapterPiiDetectorExecutionCommand(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	adapter := Adapter{Provider: ProviderPiiDetector, CommandName: "resource-pii-detector", Locality: "local"}

	command, err := adapter.executionCommand(ExecutionRequest{
		Kind:      sharedv1.RequestKind_REQUEST_KIND_DETECT_PII,
		Role:      "pii.small",
		InputText: "mail me at bob@example.com",
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatalf("executionCommand() error = %v", err)
	}
	if command.String() != "resource-pii-detector gateway detect --text-stdin --json" {
		t.Fatalf("command = %q", command.String())
	}
	if command.Stdin != "mail me at bob@example.com" {
		t.Fatalf("stdin = %q", command.Stdin)
	}

	// The detector only executes DETECT_PII; any other kind is an unsupported
	// request against this provider.
	if _, err := adapter.executionCommand(ExecutionRequest{
		Kind:      sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION,
		Role:      "pii.small",
		InputText: "x",
	}); err == nil {
		t.Fatalf("expected unsupported_kind error for TEXT_GENERATION on pii-detector")
	}
}

// Every resource-backed default adapter must be both registered and admitted
// by ExecRunner's command allow-list; a registered adapter whose command the
// runner refuses fails every call with unsupported_command, which is how the
// pii-detector provider shipped unexecutable.
func TestNewDefaultAdaptersAreExecutableResourceCommands(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	want := map[string]string{
		ProviderOllama: "resource-ollama", ProviderOpenRouter: "resource-openrouter",
		ProviderOrcaRouter: "resource-orcarouter", ProviderAbliteration: "resource-abliteration",
		ProviderSubQ: "resource-subq", ProviderPiiDetector: "resource-pii-detector", ProviderOllaya: "resource-ollaya",
		ProviderProse: "resource-prose",
	}
	for _, adapter := range NewDefaultAdapters(nil) {
		if want[adapter.Provider] != adapter.CommandName {
			t.Fatalf("adapter %s command = %q, want %q", adapter.Provider, adapter.CommandName, want[adapter.Provider])
		}
		if !allowedResourceCommand(adapter.CommandName) {
			t.Fatalf("ExecRunner refuses registered command %q", adapter.CommandName)
		}
		delete(want, adapter.Provider)
	}
	if len(want) != 0 {
		t.Fatalf("NewDefaultAdapters did not register %v", want)
	}
}

func TestAdapterOllayaDecisionCommandCarriesBodyOnStdinAndDeadline(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local"}
	body := `{"state":"stop","questions":{"q":{"type":"noul"}}}`
	command, err := adapter.executionCommand(ExecutionRequest{Kind: sharedv1.RequestKind_REQUEST_KIND_DECISION, Role: "decide.local", InputText: body, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if command.String() != "resource-ollaya gateway decide --role decide.local --input-stdin --json --timeout 30s" || command.Stdin != body {
		t.Fatalf("command = %q stdin = %q", command.String(), command.Stdin)
	}
	if command.Timeout <= 30*time.Second {
		t.Fatalf("runner timeout %s must exceed the resource deadline so the resource reports its own timeout", command.Timeout)
	}
	if _, err := adapter.executionCommand(ExecutionRequest{Kind: sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION, Role: "decide.local", InputText: "x"}); err == nil {
		t.Fatal("a decision model must refuse a typed-value request")
	}
}

func TestAdapterOllayaExecutionCarriesExpectedRightsAndManifestIdentity(t *testing.T) {
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local"}
	command, err := adapter.executionCommand(ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_DECISION, Role: "decide.local.accurate", InputText: `{"state":"x"}`,
		Timeout: 30 * time.Second, ExpectedModel: "winnow:e4b", ExpectedArtifactDigest: strings.Repeat("d", 64),
		ExpectedRightsDecisionSHA256: strings.Repeat("e", 64), ExpectedRightsEvaluatedAt: "2026-11-11T20:00:00Z",
		ExpectedRightsReceiptSHA256: strings.Repeat("f", 64), ExpectedPolicyFileSHA256: strings.Repeat("a", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"--expected-model winnow:e4b", "--expected-artifact-digest " + strings.Repeat("d", 64),
		"--expected-rights-decision-sha256 " + strings.Repeat("e", 64), "--expected-rights-evaluated-at 2026-11-11T20:00:00Z",
		"--expected-rights-receipt-sha256 " + strings.Repeat("f", 64), "--expected-policy-file-sha256 " + strings.Repeat("a", 64),
	} {
		if !strings.Contains(command.String(), expected) {
			t.Fatalf("command %q is missing %q", command.String(), expected)
		}
	}
}

// One resource can serve a local role and a hosted role; the per-role
// declaration wins over the adapter default, for routing and for resolution.
func TestAdapterHonorsPerRoleLocalityAndStatus(t *testing.T) { // [REQ:AIGW-INVENTORY-ROLES]
	runner := &fakeRunner{results: map[string]Result{
		"resource-ollaya policy roles --json":                            {Stdout: `{"roles":[{"schema_version":"1","policy_sha256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff","role":"decide.local","capabilities":["decide"]},{"schema_version":"1","policy_sha256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff","role":"decide.jev.edenai","capabilities":["decide"],"locality":"remote","status":"unconfigured"}]}`},
		"resource-ollaya policy resolve --role decide.jev.edenai --json": {Stdout: `{"role":"decide.jev.edenai","model":"typesafe/jev-latest","locality":"remote","schema_version":"1","policy_sha256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}`},
		"resource-ollaya policy resolve --role decide.local --json":      {Stdout: `{"role":"decide.local","model":"laya","schema_version":"1","policy_sha256":"ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}`},
	}}
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local", Runner: runner}
	inventory, err := adapter.ListRoles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, role := range inventory.Roles {
		got[role.Role] = role.Locality + "/" + role.Status
	}
	if got["decide.local"] != "local/available" || got["decide.jev.edenai"] != "remote/unconfigured" {
		t.Fatalf("roles = %v", got)
	}
	for role, locality := range map[string]string{"decide.jev.edenai": "remote", "decide.local": "local"} {
		resolved, err := adapter.ResolveRole(context.Background(), role)
		if err != nil || resolved.Locality != locality {
			t.Fatalf("ResolveRole(%s) = %+v, %v; want locality %s", role, resolved, err, locality)
		}
		if locality == "local" && (resolved.PolicySchemaVersion != "1" || resolved.PolicyFileSHA256 != strings.Repeat("f", 64)) {
			t.Fatalf("ResolveRole(%s) policy identity = %q/%q", role, resolved.PolicySchemaVersion, resolved.PolicyFileSHA256)
		}
	}
}

func TestRedactRemovesSecretishOutput(t *testing.T) { // [REQ:AIGW-PROVIDER-FAILURES]
	got := redact(`Authorization: Bearer abc123 token="secret-value" safe`)
	if strings.Contains(got, "abc123") || strings.Contains(got, "secret-value") {
		t.Fatalf("redact leaked secretish values: %q", got)
	}
}

type fakeRunner struct {
	results  map[string]Result
	errors   map[string]error
	Commands []Command
}

var _ CommandRunner = (*fakeRunner)(nil)

func (f *fakeRunner) Run(_ context.Context, command Command) (Result, error) {
	f.Commands = append(f.Commands, command)
	key := command.String()
	if err, ok := f.errors[key]; ok {
		return f.results[key], err
	}
	if result, ok := f.results[key]; ok {
		return result, nil
	}
	return Result{}, &CommandError{Code: "missing_fixture", Command: key, ExitCode: -1}
}

func TestAdapterOpenRouterCommandCarriesTemperatureOnlyWhenSet(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	adapter := Adapter{Provider: ProviderOpenRouter, CommandName: "resource-openrouter", Locality: "remote"}

	deterministic := 0.0
	command, err := adapter.executionCommand(ExecutionRequest{
		Kind:        sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION,
		Role:        "extract.structured",
		InputText:   "source",
		Temperature: &deterministic,
	})
	if err != nil {
		t.Fatalf("executionCommand() error = %v", err)
	}
	if !strings.Contains(command.String(), "--temperature 0") {
		t.Fatalf("explicit temperature missing from command: %s", command.String())
	}

	// Absent the flag the resource falls through to its own request_defaults.
	// Passing a value the gateway does not have would make that fallback dead.
	command, err = adapter.executionCommand(ExecutionRequest{
		Kind:      sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION,
		Role:      "extract.structured",
		InputText: "source",
	})
	if err != nil {
		t.Fatalf("executionCommand() error = %v", err)
	}
	if strings.Contains(command.String(), "--temperature") {
		t.Fatalf("unset temperature must not reach the command: %s", command.String())
	}
}

func TestAdapterLocalOnlyStructuredExecutionRequiresLoopbackAtResourceOwner(t *testing.T) {
	adapter := Adapter{Provider: ProviderOllama, CommandName: "resource-ollama"}
	command, err := adapter.executionCommand(ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION, Role: "chat.default",
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, InputText: "source", SchemaJSON: `{"type":"object"}`,
	})
	if err != nil {
		t.Fatalf("executionCommand() error = %v", err)
	}
	if !strings.Contains(command.String(), "--require-loopback") {
		t.Fatalf("local-only execution must ask the resource owner to verify its effective endpoint: %s", command)
	}
	remoteCommand, err := adapter.executionCommand(ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION, Role: "chat.default",
		Profile: sharedv1.Profile_PROFILE_LOCAL_FIRST, InputText: "source", SchemaJSON: `{"type":"object"}`,
	})
	if err != nil {
		t.Fatalf("executionCommand() error = %v", err)
	}
	if strings.Contains(remoteCommand.String(), "--require-loopback") {
		t.Fatalf("non-local-only execution must retain its existing route policy: %s", remoteCommand)
	}
}

func TestAdapterResolveRoleDecodesSamplingSupportAndCap(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	cases := []struct {
		name        string
		provider    string
		commandName string
		stdout      string
		wantSupport SamplingSupport
		wantCap     int32
	}{
		{
			name:        "ollama role-level cap and declaration",
			provider:    ProviderOllama,
			commandName: "resource-ollama",
			stdout:      `{"role":"write.default","model":"gemma4:12b","sampling_support":{"temperature":"honored"},"max_tokens":8192}`,
			wantSupport: SamplingHonored,
			wantCap:     8192,
		},
		{
			name:        "openrouter cap nested under request_defaults",
			provider:    ProviderOpenRouter,
			commandName: "resource-openrouter",
			stdout:      `{"role":"write.default","model":"vendor/model","sampling_support":{"temperature":"ignored"},"request_defaults":{"max_tokens":16384}}`,
			wantSupport: SamplingIgnored,
			wantCap:     16384,
		},
		{
			name:        "ollama policy string cap",
			provider:    ProviderOllama,
			commandName: "resource-ollama",
			stdout:      `{"role":"write.default","model":"gemma4:12b","max_tokens":"8192"}`,
			wantSupport: SamplingUnknown,
			wantCap:     8192,
		},
		{
			name:        "request defaults string cap",
			provider:    ProviderOpenRouter,
			commandName: "resource-openrouter",
			stdout:      `{"role":"write.default","model":"vendor/model","request_defaults":{"max_tokens":"16384"}}`,
			wantSupport: SamplingUnknown,
			wantCap:     16384,
		},
		{
			name:        "absent declaration is unknown, absent cap is zero",
			provider:    ProviderOllama,
			commandName: "resource-ollama",
			stdout:      `{"role":"write.default","model":"gemma4:12b"}`,
			wantSupport: SamplingUnknown,
			wantCap:     0,
		},
		{
			name:        "unfamiliar state degrades to unknown rather than failing the route",
			provider:    ProviderOllama,
			commandName: "resource-ollama",
			stdout:      `{"role":"write.default","model":"gemma4:12b","sampling_support":{"temperature":"probably"}}`,
			wantSupport: SamplingUnknown,
			wantCap:     0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{results: map[string]Result{
				tc.commandName + " policy resolve --role write.default --json": {Stdout: tc.stdout},
			}}
			resolved, err := (Adapter{Provider: tc.provider, CommandName: tc.commandName, Runner: runner}).
				ResolveRole(context.Background(), "write.default")
			if err != nil {
				t.Fatalf("ResolveRole() error = %v", err)
			}
			if got := resolved.TemperatureSupport(); got != tc.wantSupport {
				t.Fatalf("TemperatureSupport() = %q, want %q", got, tc.wantSupport)
			}
			if resolved.MaxOutputTokens != tc.wantCap {
				t.Fatalf("MaxOutputTokens = %d, want %d", resolved.MaxOutputTokens, tc.wantCap)
			}
		})
	}
}

func TestAdapterMeteredExecutePreservesTypedCreditFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":"insufficient credits"}`))
	}))
	defer server.Close()
	adapter := Adapter{
		Provider: ProviderMetered,
		Metered:  NewMeteredClient(MeteredClientOptions{BaseURL: server.URL}),
	}
	ctx := WithAccessToken(context.Background(), "Bearer token")
	_, err := adapter.Execute(ctx, ExecutionRequest{Kind: sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION, Role: "classify.fast", InputText: "x"})
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) || cmdErr.Code != CodeInsufficientCredits {
		t.Fatalf("error = %v, want insufficient-credits CommandError (no generic provider_failed flattening)", err)
	}
	if !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("error = %v, lost the ErrInsufficientCredits sentinel across the adapter seam", err)
	}
}

// LPBS has no temperature field on its wire contract, so the gateway cannot
// transmit the value even in principle. That is provider incapacity, and it
// must not be reported as a merely undeclared preference.
func TestAdapterMeteredRoleRejectsTemperature(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	resolved, err := (Adapter{Provider: ProviderMetered, Metered: &MeteredClient{}}).
		ResolveRole(context.Background(), "write.default")
	if err != nil {
		t.Fatalf("ResolveRole() error = %v", err)
	}
	if got := resolved.TemperatureSupport(); got != SamplingRejected {
		t.Fatalf("metered TemperatureSupport() = %q, want %q", got, SamplingRejected)
	}
}

func TestOllamaExecutionCommandRequiresExpectedWorkerDigest(t *testing.T) {
	digest := "2a654d98e6fba55d452b7043684e9b57a947e393bbffa62485a7aac05ee4eefd"
	command, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local"}).executionCommand(ExecutionRequest{
		Kind:                 sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION,
		Role:                 "chat.small",
		InputText:            "hello",
		Profile:              sharedv1.Profile_PROFILE_LOCAL_ONLY,
		ExpectedWorkerDigest: digest,
	})
	if err != nil {
		t.Fatalf("executionCommand() error = %v", err)
	}
	joined := strings.Join(command.Args, " ")
	if !strings.Contains(joined, "--require-loopback") || !strings.Contains(joined, "--require-worker-digest "+digest) {
		t.Fatalf("args = %v, want loopback and worker-digest requirements", command.Args)
	}
}

func TestOllamaCPUOnlyExecutionRequiresVerifiedOneShotReceipt(t *testing.T) {
	digest := strings.Repeat("c", 64)
	request := ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION,
		Role: "chat.quality", InputText: "Workplace English fixture",
		ExpectedModel: "qwen3.5:9b", ExpectedArtifactDigest: digest,
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, CPUOnly: true, Timeout: 90 * time.Second,
	}
	command := "resource-ollama gateway generate --role chat.quality --expected-model qwen3.5:9b --expected-artifact-digest " + digest +
		" --json --prompt-stdin --require-loopback --cpu-only --one-shot --timeout 1m15s --require-worker-digest " + digest
	valid := `{"response":"chapter","worker":{"model":"qwen3.5:9b","digest":"sha256:` + digest + `","processor":"cpu","size_vram_bytes":0,"observed_at":"2026-11-30T10:00:00Z"},"worker_cleanup_verified":true}`
	for _, tc := range []struct {
		name, output string
		accept       bool
	}{
		{name: "verified one-shot", output: valid, accept: true},
		{name: "missing worker", output: `{"response":"chapter"}`},
		{name: "missing zero measurement", output: strings.Replace(valid, `"size_vram_bytes":0,`, "", 1)},
		{name: "GPU allocation", output: strings.Replace(valid, `"size_vram_bytes":0`, `"size_vram_bytes":1`, 1)},
		{name: "missing cleanup", output: strings.Replace(valid, `"worker_cleanup_verified":true`, `"worker_cleanup_verified":false`, 1)},
		{name: "wrong worker digest", output: strings.Replace(valid, digest, strings.Repeat("d", 64), 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{results: map[string]Result{command: {Stdout: tc.output}}}
			adapter := Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: runner}
			result, err := adapter.Execute(context.Background(), request)
			if !tc.accept {
				if err == nil || !strings.Contains(err.Error(), "CPU worker and cleanup receipt") || result.OutputText != "" {
					t.Fatalf("expected receipt rejection with no output, got %+v, %v", result, err)
				}
				return
			}
			if err != nil || result.OutputText != valid || result.CPUWorker == nil ||
				result.CPUWorker.Model != request.ExpectedModel || result.CPUWorker.Digest != digest || result.CPUWorker.ObservedAt.IsZero() {
				t.Fatalf("verified CPU execution = %+v, %v", result, err)
			}
		})
	}
}

func TestCPUOnlyExecutionRejectsRemoteAdapterBeforeDispatch(t *testing.T) {
	runner := &fakeRunner{}
	adapter := Adapter{Provider: ProviderOpenRouter, CommandName: "resource-openrouter", Locality: "remote", Runner: runner}
	_, err := adapter.Execute(context.Background(), ExecutionRequest{
		Kind: sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION, Role: "chat.quality", InputText: "fixture",
		Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, CPUOnly: true,
	})
	if err == nil || len(runner.Commands) != 0 {
		t.Fatalf("CPU-only execution dispatched a remote adapter: %v, %v", runner.Commands, err)
	}
}

func TestOpenAICompatibleProvidersShareExecutionShape(t *testing.T) { // [REQ:AIGW-PROVIDER-CLI-ONLY]
	for _, provider := range []string{ProviderOrcaRouter, ProviderAbliteration, ProviderSubQ} {
		adapter := Adapter{Provider: provider, CommandName: "resource-" + provider, Locality: "remote"}
		command, err := adapter.executionCommand(ExecutionRequest{
			Kind:            sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION,
			Role:            "chat.default",
			InputText:       "hello",
			MaxOutputTokens: 64,
		})
		if err != nil {
			t.Fatalf("%s execution command: %v", provider, err)
		}
		want := "resource-" + provider + " generate --role chat.default --json --max-tokens 64"
		if command.String() != want || command.Stdin != "hello" {
			t.Fatalf("%s command = %q stdin = %q", provider, command.String(), command.Stdin)
		}
	}
}

func TestNonOpenRouterProvidersRejectSpendCaps(t *testing.T) {
	adapter := Adapter{Provider: ProviderOrcaRouter, CommandName: "resource-orcarouter"}
	_, err := adapter.executionCommand(ExecutionRequest{
		Kind:      sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION,
		Role:      "chat.default",
		InputText: "hello",
		SpendLimit: &inferencev1.SpendLimit{
			MaxCostMicros: 1,
			OperationId:   "op",
		},
	})
	if err == nil {
		t.Fatal("expected unsupported spend cap")
	}
}

// A local decision role's declared bounds ride the resource's resolve and roles
// output into the gateway, which sizes requests from them.
func TestAdapterDecodesDecisionLimitsAndPlacementFromResolveAndRoles(t *testing.T) {
	const bounds = `"limits":{"context_tokens":8192,"max_options":255,"max_questions":256},"placement":{"device":"gpu","vram_bytes":6442450944,"ram_bytes":0}`
	runner := &fakeRunner{results: map[string]Result{
		"resource-ollaya policy resolve --role decide.local.kev --json": {Stdout: `{"role":"decide.local.kev","model":"kev:4b","locality":"local",` + bounds + `}`},
		"resource-ollaya policy roles --json":                           {Stdout: `{"roles":[{"role":"decide.local.kev","model":"kev:4b","locality":"local","required_capabilities":["decide"],` + bounds + `}]}`},
	}}
	adapter := Adapter{Provider: ProviderOllaya, CommandName: "resource-ollaya", Locality: "local", Family: FamilyDecision, Runner: runner}
	want := DecisionLimits{ContextTokens: 8192, MaxOptions: 255, MaxQuestions: 256}

	resolved, err := adapter.ResolveRole(context.Background(), "decide.local.kev")
	if err != nil {
		t.Fatalf("ResolveRole() error = %v", err)
	}
	if resolved.Limits == nil || *resolved.Limits != want || resolved.Placement == nil || resolved.Placement.Device != "gpu" || resolved.Placement.VRAMBytes != 6442450944 {
		t.Fatalf("resolved = %+v / %+v, want the declared limits and placement", resolved.Limits, resolved.Placement)
	}
	inventory, err := adapter.ListRoles(context.Background())
	if err != nil {
		t.Fatalf("ListRoles() error = %v", err)
	}
	if got := inventory.Roles[0]; got.Limits == nil || *got.Limits != want || got.Placement == nil || got.Placement.Device != "gpu" || got.Model != "kev:4b" {
		t.Fatalf("inventory role = %+v, want the declared limits and placement", got)
	}
}

func TestLocalWritingAndSummaryCarryTheGovernedRoleDeadline(t *testing.T) {
	for _, tc := range []struct {
		role    string
		profile sharedv1.Profile
		want    string
	}{
		{"write.default", sharedv1.Profile_PROFILE_LOCAL_ONLY, "4m0s"},
		{"summarize.default", sharedv1.Profile_PROFILE_LOCAL_ONLY, "4m0s"},
		{"write.default", sharedv1.Profile_PROFILE_LOCAL_FIRST, ""},
		{"classify.fast", sharedv1.Profile_PROFILE_LOCAL_ONLY, ""},
	} {
		command, err := (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local"}).executionCommand(ExecutionRequest{
			Kind: sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION, Role: tc.role,
			InputText: "fixture", Profile: tc.profile, Timeout: 4 * time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := command.Env["OLLAMA_GATEWAY_ACQUIRE_TIMEOUT"]; got != tc.want {
			t.Errorf("%s %s resource timeout = %q, want %q", tc.role, tc.profile, got, tc.want)
		}
	}
}

func TestAdapterResourceNameIsTheCommandsResource(t *testing.T) {
	for command, want := range map[string]string{
		"resource-ollama":       "ollama",
		"resource-pii-detector": "pii-detector",
		" resource-ollaya ":     "ollaya",
		"ollama":                "",
		"resource-":             "",
		"":                      "",
	} {
		if got := (Adapter{CommandName: command}).ResourceName(); got != want {
			t.Errorf("ResourceName(%q) = %q, want %q", command, got, want)
		}
	}
}
