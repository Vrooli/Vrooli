package inference

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-gateway/internal/providers"
	providermocks "ai-gateway/internal/providers/mocks"
	"ai-gateway/internal/rolecatalog"

	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

// repairingRepository returns an invalid value once, then a valid one, and
// records every request it saw so the repair path can be inspected.
type repairingRepository struct {
	mu       sync.Mutex
	requests []ProviderRequest
	values   []string
}

func (r *repairingRepository) Run(_ context.Context, request ProviderRequest) (ProviderResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, request)
	value := r.values[len(r.values)-1]
	if len(r.requests) <= len(r.values) {
		value = r.values[len(r.requests)-1]
	}
	return ProviderResult{ValueJSON: value, Provider: "fake", Model: "test", InputTokens: 5, OutputTokens: 2, ProviderCallsMade: 1}, nil
}

func (r *repairingRepository) snapshot() []ProviderRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ProviderRequest(nil), r.requests...)
}

func TestServiceReAsksOnceWhenLocalValidationRejectsTheFirstValue(t *testing.T) {
	repository := &repairingRepository{values: []string{`{"label":"wrong"}`, `{"label":"infra"}`}}
	service := NewService(repository)

	response := service.Run(t.Context(), ProviderRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Source:            "connection refused",
		SchemaJSON:        `{"type":"object","required":["label"],"properties":{"label":{"enum":["infra"]}}}`,
		Instruction:       "Classify by root cause.",
		Role:              "classify.fast",
	})

	require.True(t, response.GetValidated())
	require.Equal(t, `{"label":"infra"}`, response.GetValueJson())
	require.EqualValues(t, 2, response.GetProviderCallsMade())

	requests := repository.snapshot()
	require.Len(t, requests, 2, "a rejected value should be re-asked exactly once")
	require.Equal(t, "Classify by root cause.", requests[0].Instruction)
	require.Contains(t, requests[1].Instruction, "Classify by root cause.",
		"the repair attempt must preserve the caller's original intent")
	require.Contains(t, requests[1].Instruction, "rejected by local schema validation",
		"the repair attempt must carry the validator's reason")
	require.Equal(t, requests[0].SchemaJSON, requests[1].SchemaJSON,
		"repair changes instruction only; the schema gate stays the single description of what is enforceable")

	// Usage is billed for the work performed, not only the successful attempt.
	require.EqualValues(t, 10, response.GetUsage().GetInputTokens())
	require.EqualValues(t, 4, response.GetUsage().GetOutputTokens())
}

func TestServiceStopsReAskingAfterTheAttemptBudget(t *testing.T) {
	repository := &repairingRepository{values: []string{`{"label":"wrong"}`}}
	service := NewService(repository)

	response := service.Run(t.Context(), ProviderRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Source:            "source",
		SchemaJSON:        `{"type":"object","required":["label"],"properties":{"label":{"enum":["infra"]}}}`,
		Role:              "classify.fast",
	})

	require.False(t, response.GetValidated())
	require.Equal(t, "INFERENCE_ERROR_CODE_VALIDATION_FAILED", response.GetError().GetCode().String())
	require.Len(t, repository.snapshot(), MaxValidationAttempts,
		"an unbounded repair loop would make cost unpredictable for callers")
	require.EqualValues(t, MaxValidationAttempts, response.GetProviderCallsMade())
}

func TestServiceGenericProviderCallLimitIncludesValidationRepair(t *testing.T) {
	repository := &repairingRepository{values: []string{`{"label":"wrong"}`, `{"label":"infra"}`}}
	response := NewService(repository).Run(t.Context(), ProviderRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Source:            "source", SchemaJSON: `{"type":"object","required":["label"],"properties":{"label":{"enum":["infra"]}}}`,
		Role: "classify.fast", MaxProviderCalls: 1,
	})
	require.False(t, response.GetValidated())
	require.EqualValues(t, 1, response.GetProviderCallsMade())
	require.Len(t, repository.snapshot(), 1, "the total cap must prevent schema repair dispatch")
}

func TestServiceRejectsProviderCallLimitAboveGatewayMaximumBeforeDispatch(t *testing.T) {
	repository := &repairingRepository{values: []string{`"value"`}}
	response := NewService(repository).Run(t.Context(), ProviderRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Source:            "source", SchemaJSON: `{"type":"string"}`, Role: "classify.fast", MaxProviderCalls: MaxProviderCalls + 1,
	})
	require.Equal(t, "INFERENCE_ERROR_CODE_INVALID_REQUEST", response.GetError().GetCode().String())
	require.Equal(t, "max_provider_calls", response.GetError().GetConstruct())
	require.Empty(t, repository.snapshot())
}

func TestRunBatchValidatesInternalProviderCallLimitsBeforeDispatch(t *testing.T) {
	repository := &repairingRepository{values: []string{`"unused"`}}
	response := NewService(repository).RunBatch(t.Context(), []ProviderRequest{
		{PrivacyProvenance: "tests.explicit_internal_input", Source: "source", SchemaJSON: `{"type":"string"}`, Role: "classify.fast", MaxProviderCalls: -1},
		{PrivacyProvenance: "tests.explicit_internal_input", Source: "source", SchemaJSON: `{"type":"string"}`, Role: "classify.fast", MaxProviderCalls: MaxProviderCalls + 1},
	})
	require.Len(t, response.GetResults(), 2)
	for _, result := range response.GetResults() {
		require.Equal(t, "INFERENCE_ERROR_CODE_INVALID_REQUEST", result.GetError().GetCode().String())
		require.Empty(t, result.GetProviderCallsMade())
	}
	require.Empty(t, repository.snapshot(), "invalid per-item bounds must be refused before provider execution")
}

// A provider failure is terminal here: the repository already walks every
// declared candidate before reporting one, so re-asking would only duplicate
// that work.
func TestServiceDoesNotReAskAfterAProviderFailure(t *testing.T) {
	repository := &countingFailingRepository{}
	service := NewService(repository)

	response := service.Run(t.Context(), ProviderRequest{PrivacyProvenance: "tests.explicit_internal_input", Source: "source", SchemaJSON: `{"type":"string"}`, Role: "classify.fast"})

	require.False(t, response.GetValidated())
	require.Equal(t, "INFERENCE_ERROR_CODE_UNAVAILABLE", response.GetError().GetCode().String())
	require.Equal(t, 1, repository.calls())
}

func TestBrowserProviderFailureAfterDispatchIsNotActionableNoRoute(t *testing.T) {
	repository := &countingFailingRepository{}
	response := NewService(repository).Run(t.Context(), ProviderRequest{
		PrivacyProvenance: "tests.explicit_internal_input", Source: "source",
		SchemaJSON: `{"type":"object"}`, Role: "browser.plan", RootOperationID: strings.Repeat("d", 64),
		BrowserSession: &inferencev1.BrowserSessionBinding{RunId: "87026a72-90ba-4e0b-9897-b2b09dc8a750", SessionId: "bas-session-1", GrantReceipt: "grant-receipt"},
	})
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, response.GetError().GetCode())
	require.NotEqual(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, response.GetError().GetCode())
	require.EqualValues(t, 1, response.GetProviderCallsMade())
	require.Equal(t, 1, repository.calls())
}

type countingFailingRepository struct {
	mu    sync.Mutex
	count int
}

func (r *countingFailingRepository) Run(context.Context, ProviderRequest) (ProviderResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	return ProviderResult{ProviderCallsMade: 1}, ErrUnavailable
}

func (r *countingFailingRepository) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count
}

func TestRunCPUOnlySkipsOtherProvidersAndRequiresWorkerReceipt(t *testing.T) {
	const model = "qwen3.5:9b"
	digest := strings.Repeat("c", 64)
	for _, tc := range []struct {
		name, worker string
		verified     bool
	}{
		{name: "observed CPU worker", worker: `,"worker":{"model":"` + model + `","digest":"` + digest + `","processor":"cpu","size_vram_bytes":0,"observed_at":"2026-11-30T10:00:00Z"},"worker_cleanup_verified":true`, verified: true},
		{name: "unattested output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ollama := &providermocks.FakeRunner{}
			other := &providermocks.FakeRunner{}
			configureQualifiedLocalRole(ollama, "chat.quality", model, "local")
			ollama.DefaultOK = true
			ollama.Default = providers.Result{Stdout: `{"response":"{}","eval_count":2` + tc.worker + `}`}
			catalog, err := rolecatalog.LoadCatalog("../../../config/inference-role-catalog.json")
			require.NoError(t, err)
			role := catalog.Roles["chat.quality"]
			require.Len(t, role.Candidates, 1)
			require.Equal(t, providers.ProviderOllama, role.Candidates[0].Provider)
			require.Equal(t, "chat.quality", role.Candidates[0].ResourceRole)
			role.Candidates = append(role.Candidates, rolecatalog.Candidate{
				Provider: providers.ProviderOpenRouter, ResourceRole: "chat.quality", Reason: "synthetic hosted fallback",
			})
			catalog.Roles["chat.quality"] = role
			repo, err := NewResourceRepositoryWithRightsContextSource(catalog, []providers.Adapter{
				{Provider: providers.ProviderOpenRouter, Locality: "remote", CommandName: "resource-openrouter", Runner: other},
				{Provider: providers.ProviderOllama, Locality: "local", CommandName: "resource-ollama", Runner: ollama},
			}, fixtureRightsContext)
			require.NoError(t, err)
			response := NewService(repo).Run(t.Context(), ProviderRequest{
				Role: "chat.quality", Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, CPUOnly: true,
				PrivacyProvenance: "tests.explicit_internal_input", Source: "synthetic book trial",
				SchemaJSON: `{"type":"object"}`, MaxProviderCalls: 1,
			})
			require.Empty(t, other.Commands)
			require.EqualValues(t, 1, response.GetProviderCallsMade())
			require.Equal(t, tc.verified, response.GetValidated(), "%v", response.GetError())
			command := ollama.Commands[len(ollama.Commands)-1]
			require.Equal(t, 9*time.Minute, command.Timeout)
			require.Contains(t, command.String(), "--cpu-only --one-shot --timeout 8m45s")
			if !tc.verified {
				require.Empty(t, response.GetValueJson())
				require.Nil(t, response.GetCpuWorker())
				return
			}
			require.Equal(t, model, response.GetCpuWorker().GetModel())
			require.Equal(t, digest, response.GetCpuWorker().GetArtifactDigestSha256())
			require.Equal(t, "2026-11-30T10:00:00Z", response.GetCpuWorker().GetObservedAt())
		})
	}
}

func TestRoleTimeoutReachesTheProviderCommand(t *testing.T) {
	runner := &providermocks.FakeRunner{Results: map[string]providers.Result{
		"resource-ollama policy resolve --role classify.routing --json":                                                                 {Stdout: `{"role":"classify.routing","model":"qwen3.5:4b","sampling_support":{"temperature":"honored"}}`},
		"resource-ollama gateway generate --role classify.routing --json --prompt-stdin --temperature 0 --format {\"type\":\"string\"}": {Stdout: `{"response":"\"infra\"","eval_count":2}`},
	}}
	catalog := rolecatalog.RoleCatalog{SchemaVersion: 1, Roles: map[string]rolecatalog.InferenceRole{
		"classify.fast": {TimeoutMS: 45000, Sampling: deterministicRoleSampling(), Candidates: []rolecatalog.Candidate{{Provider: "ollama", ResourceRole: "classify.routing", Reason: "test"}}},
	}}
	configureQualifiedLocalRole(runner, "classify.routing", "qwen3.5:4b", "local")
	runner.DefaultOK = true
	runner.Default = providers.Result{Stdout: `{"response":"\"infra\"","eval_count":2}`}
	repository, err := NewResourceRepositoryWithRightsContextSource(catalog, []providers.Adapter{{Provider: providers.ProviderOllama, Locality: "local", CommandName: "resource-ollama", Runner: runner}}, fixtureRightsContext)
	require.NoError(t, err)

	_, err = repository.Run(context.Background(), ProviderRequest{PrivacyProvenance: "tests.explicit_internal_input", Source: "s", SchemaJSON: `{"type":"string"}`, Role: "classify.fast"})
	require.NoError(t, err)

	var generate *providers.Command
	for index := range runner.Commands {
		if strings.Contains(strings.Join(runner.Commands[index].Args, " "), "gateway generate") {
			generate = &runner.Commands[index]
		}
	}
	require.NotNil(t, generate, "the generate command should have been issued")
	require.Equal(t, 45*time.Second, generate.Timeout,
		"generation must not inherit providers.DefaultCommandTimeout, which is sized for metadata commands")
	require.Greater(t, generate.Timeout, providers.DefaultCommandTimeout)
}

func TestRoleTimeoutFallsBackToTheDefaultWhenUndeclared(t *testing.T) {
	require.Equal(t, rolecatalog.DefaultRoleTimeout, rolecatalog.InferenceRole{}.Timeout())
	require.Equal(t, 2*time.Second, rolecatalog.InferenceRole{TimeoutMS: 2000}.Timeout())
}

func TestCatalogRejectsATimeoutBeyondTheMaximum(t *testing.T) {
	catalog := rolecatalog.RoleCatalog{SchemaVersion: 1, Roles: map[string]rolecatalog.InferenceRole{
		"classify.fast": {
			TimeoutMS:  int(rolecatalog.MaxRoleTimeout/time.Millisecond) + 1,
			Candidates: []rolecatalog.Candidate{{Provider: "ollama", ResourceRole: "classify.routing", Reason: "test"}},
		},
	}}
	require.ErrorContains(t, catalog.Validate(), "exceeds")
}

// The catalog validator was widened to accept the pii-detector provider
// alongside ollama/openrouter/lpbs; an unknown provider must still be rejected.
func TestCatalogValidatesProviderWidening(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		wantErr  string
	}{
		{name: "pii-detector accepted", provider: "pii-detector"},
		{name: "unknown provider rejected", provider: "bogus", wantErr: "unsupported"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog := rolecatalog.RoleCatalog{SchemaVersion: 1, Roles: map[string]rolecatalog.InferenceRole{
				"detect.pii.default": {Sampling: deterministicRoleSampling(), Candidates: []rolecatalog.Candidate{
					{Provider: tc.provider, ResourceRole: "pii.small", Reason: "test"},
				}},
			}}
			if tc.wantErr == "" {
				require.NoError(t, catalog.Validate())
			} else {
				require.ErrorContains(t, catalog.Validate(), tc.wantErr)
			}
		})
	}
}

// A malformed catalog must degrade typed inference alone. Routing, measures,
// and conformance have no dependency on it and must keep serving.
func TestUnavailableRepositoryReportsAStatedReason(t *testing.T) {
	service := NewService(UnavailableRepository{Reason: "catalog is unreadable"})
	response := service.Run(t.Context(), ProviderRequest{PrivacyProvenance: "tests.explicit_internal_input", Source: "s", SchemaJSON: `{"type":"string"}`, Role: "classify.fast"})

	require.False(t, response.GetValidated())
	require.Equal(t, "INFERENCE_ERROR_CODE_UNAVAILABLE", response.GetError().GetCode().String())
	require.Contains(t, response.GetError().GetMessage(), "catalog is unreadable")
}

// The batch endpoint exists so a program can classify at volume; running items
// one at a time would defeat its purpose.
func TestServiceBatchRunsItemsConcurrently(t *testing.T) {
	const items = MaxBatchConcurrency
	repository := &blockingRepository{gate: make(chan struct{}), arrived: make(chan struct{}, items)}
	service := NewService(repository)

	requests := make([]ProviderRequest, items)
	for index := range requests {
		requests[index] = ProviderRequest{PrivacyProvenance: "tests.explicit_internal_input", Source: "s", SchemaJSON: `{"type":"string"}`, Role: "classify.fast"}
	}

	done := make(chan *struct{}, 1)
	go func() {
		service.RunBatch(context.Background(), requests)
		done <- nil
	}()

	// Every worker must reach the provider before any is released. Sequential
	// execution cannot satisfy this and fails the test by timeout.
	for count := 0; count < items; count++ {
		select {
		case <-repository.arrived:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d items were in flight; batch is running sequentially", count, items)
		}
	}
	close(repository.gate)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("batch did not complete after workers were released")
	}
}

type blockingRepository struct {
	gate    chan struct{}
	arrived chan struct{}
}

func (r *blockingRepository) Run(_ context.Context, request ProviderRequest) (ProviderResult, error) {
	r.arrived <- struct{}{}
	<-r.gate
	return ProviderResult{ValueJSON: `"` + request.Source + `"`, Provider: "fake", Model: "test", ProviderCallsMade: 1}, nil
}
