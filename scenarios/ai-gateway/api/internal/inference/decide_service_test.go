package inference

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

// serviceWorld wires the real Service over a resource repository whose
// classify.fast candidate is a scripted Ollama, so the enum fallback runs the
// production typed path: schema gate, provider walk and local validation.
func serviceWorld(t *testing.T, world *decisionWorld, ollamaValue string, options ...ServiceOption) *Service {
	t.Helper()
	world.runner.DefaultOK = true
	world.runner.Default = providers.Result{Stdout: `{"response":` + ollamaValue + `,"prompt_eval_count":250,"eval_count":7}`}
	configureQualifiedLocalRole(world.runner, "classify.routing", "qwen3.5:4b", "local")
	catalog := rolecatalog.RoleCatalog{SchemaVersion: 1, Roles: map[string]rolecatalog.InferenceRole{
		decideRole: {Kind: rolecatalog.RoleKindDecision, TimeoutMS: 30000, Candidates: []rolecatalog.Candidate{
			{Provider: "ollaya", ResourceRole: "decide.local", Reason: "local"},
			{Provider: "ai-gateway", ResourceRole: "classify.fast", Reason: "enum"},
		}},
		"classify.fast": {Sampling: deterministicRoleSampling(), Candidates: []rolecatalog.Candidate{{Provider: "ollama", ResourceRole: "classify.routing", Reason: "local"}}},
	}}
	repository, err := NewResourceRepositoryWithRightsContextSource(catalog, []providers.Adapter{
		{Provider: providers.ProviderOllaya, Locality: "local", CommandName: "resource-ollaya", Runner: world.runner},
		{Provider: providers.ProviderOllama, Locality: "local", CommandName: "resource-ollama", Runner: world.runner},
	}, fixtureRightsContext)
	require.NoError(t, err)
	return NewService(repository, options...)
}

func TestDecideFallbackRunsTheProductionClassifyPath(t *testing.T) {
	world := newDecisionWorld().refusesResolve("decide.local", providers.CodeUnreachable)
	service := serviceWorld(t, world, `"{\"kind\":\"approval\"}"`)
	response := service.Decide(context.Background(), DecisionRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Role:              decideRole, State: "Looks great, ship it.",
		Questions: []*inferencev1.DecisionQuestion{choice("kind", "correction", "approval", "question")},
	})
	require.Nil(t, response.GetError())
	require.Equal(t, inferencev1.DecisionMethod_DECISION_METHOD_LLM_ENUM, response.GetMethod())
	require.Equal(t, "approval", response.GetAnswers()[0].GetChoice())
	require.Equal(t, "qwen3.5:4b", response.GetModel())
	require.EqualValues(t, 250, response.GetUsage().GetInputTokens())

	var generate string
	for _, command := range world.runner.Commands {
		if strings.Contains(command.String(), "gateway generate") {
			generate = command.String()
		}
	}
	require.Contains(t, generate, `"enum":["correction","approval","question"]`, "the enum grammar reaches the local model")
}

func TestDecideBatchPreservesPrivacyProvenanceOnEnumFallback(t *testing.T) {
	world := newDecisionWorld().refusesResolve("decide.local", providers.CodeUnreachable)
	service := serviceWorld(t, world, `"{\"kind\":\"approval\"}"`)
	provenance := "agent_manager.operator_authored_intervention_corpus"
	template := DecisionRequest{
		Role: decideRole, Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY,
		Questions: []*inferencev1.DecisionQuestion{
			choice("kind", "correction", "approval", "question"),
		},
		PrivacyProvenance: provenance,
	}
	response := service.DecideBatch(context.Background(), template, []DecisionRequest{{State: "state one"}})
	require.Len(t, response.GetResults(), 1)
	for _, result := range response.GetResults() {
		require.Nil(t, result.GetError(), "%+v", result)
	}
	var generate string
	for _, command := range world.runner.Commands {
		if strings.Contains(command.String(), "gateway generate") {
			generate = command.String()
		}
	}
	require.NotEmpty(t, generate, "the batch enum fallback must execute the typed classify path")
	require.NotContains(t, generate, provenance, "privacy attribution must not enter model prompts")
}

func TestDecideRefusesVrooliCreditsWithoutDispatch(t *testing.T) {
	world := newDecisionWorld()
	service := serviceWorld(t, world, `"{\\"kind\\":\\"approval\\"}"`)
	request := DecisionRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Role:              decideRole, State: "Should this action proceed?", RootOperationID: "operation-credit-decide",
		Questions: []*inferencev1.DecisionQuestion{choice("kind", "approval", "refuse")},
	}
	response := service.Decide(providers.WithSource(context.Background(), "vrooli-credits"), request)
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, response.GetError().GetCode())
	require.Empty(t, world.runner.Commands, "credit decisions must fail before route resolution or provider dispatch")
	require.Zero(t, response.GetUsage().GetInputTokens())
	require.Zero(t, response.GetUsage().GetOutputTokens())
}

func TestDecideBatchRefusesVrooliCreditsWithoutDispatch(t *testing.T) {
	world := newDecisionWorld()
	service := serviceWorld(t, world, `"{\\"kind\\":\\"approval\\"}"`)
	template := DecisionRequest{
		Role: decideRole, Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY,
		Questions:         []*inferencev1.DecisionQuestion{choice("kind", "approval", "refuse")},
		PrivacyProvenance: "tests.explicit_internal_input",
	}
	response := service.DecideBatch(providers.WithSource(context.Background(), "vrooli-credits"), template, []DecisionRequest{
		{State: "Should this action proceed?", RootOperationID: "operation-credit-decide-1"},
		{State: "Should this other action proceed?", RootOperationID: "operation-credit-decide-2"},
	})
	require.Len(t, response.GetResults(), 2)
	for _, result := range response.GetResults() {
		require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, result.GetError().GetCode())
		require.Zero(t, result.GetUsage().GetInputTokens())
		require.Zero(t, result.GetUsage().GetOutputTokens())
	}
	require.Empty(t, world.runner.Commands, "credit decision batches must fail before route resolution or provider dispatch")
}

func TestDecideFallbackRejectsALabelOutsideTheEnum(t *testing.T) {
	world := newDecisionWorld().refusesResolve("decide.local", providers.CodeUnreachable)
	service := serviceWorld(t, world, `"{\"kind\":\"refund\"}"`)
	response := service.Decide(context.Background(), DecisionRequest{
		PrivacyProvenance: "tests.explicit_internal_input",
		Role:              decideRole, State: "x", Questions: []*inferencev1.DecisionQuestion{choice("kind", "correction", "approval")},
	})
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, response.GetError().GetCode())
	require.Equal(t, []string{"SKIPPED:unreachable", "FAILED:provider_failed"}, statuses(response))
	require.Contains(t, response.GetCandidates()[1].GetDetail(), "VALIDATION_FAILED")
	require.EqualValues(t, 500, response.GetUsage().GetInputTokens(), "both repair attempts are billed")
}

func TestDecideBatchPreservesOrderAndIsolatesBadItems(t *testing.T) {
	world := newDecisionWorld().resolves("decide.local", "local").answers("decide.local", answeredOutput)
	service := serviceWorld(t, world, `"{\"kind\":\"correction\"}"`)
	template := operatorMessage()
	template.Role = decideRole
	// The local decision model has no qualified rights/runtime mapping in this
	// fixture. Exercise the supported typed enum fallback with its supported
	// choice question, while retaining the separate authorization tests for the
	// unknown local candidate.
	template.Questions = []*inferencev1.DecisionQuestion{choice("kind", "correction", "approval", "question")}
	response := service.DecideBatch(context.Background(), template, []DecisionRequest{
		{State: "Stop."}, {State: "", StateJSON: `"scalar"`}, {StateJSON: `{"operator":"revert it"}`},
	})
	require.Len(t, response.GetResults(), 3)
	require.Nil(t, response.GetResults()[0].GetError())
	require.Equal(t, "state_json", response.GetResults()[1].GetError().GetConstruct(), "a bad item fails alone")
	require.Nil(t, response.GetResults()[2].GetError())
	require.EqualValues(t, 500, response.GetUsage().GetInputTokens(), "two successful typed enum fallbacks aggregate their provider-reported usage")

	refused := service.DecideBatch(context.Background(), DecisionRequest{PrivacyProvenance: "tests.explicit_internal_input", Role: decideRole}, []DecisionRequest{{State: "a"}, {State: "b"}})
	require.Len(t, refused.GetResults(), 1, "a bad question set fails the batch once")
	require.Equal(t, "questions", refused.GetResults()[0].GetError().GetConstruct())

	over := make([]DecisionRequest, MaxBatchSize+1)
	require.Equal(t, "items", service.DecideBatch(context.Background(), template, over).GetResults()[0].GetError().GetConstruct())
}

func TestDecideWithoutADecisionRepositoryIsUnavailable(t *testing.T) {
	response := NewService(nil).Decide(context.Background(), DecisionRequest{PrivacyProvenance: "tests.explicit_internal_input", Role: "decide.fast", State: "x", Questions: []*inferencev1.DecisionQuestion{noul("q")}})
	require.Equal(t, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, response.GetError().GetCode())
	response = NewService(UnavailableRepository{Reason: "catalog is malformed"}).Decide(context.Background(), DecisionRequest{PrivacyProvenance: "tests.explicit_internal_input", Role: "decide.fast", State: "x", Questions: []*inferencev1.DecisionQuestion{noul("q")}})
	require.Equal(t, "catalog is malformed", response.GetError().GetMessage())
}
