package inference

import (
	"context"
	"testing"

	"ai-gateway/internal/providers"
	providermocks "ai-gateway/internal/providers/mocks"
	"ai-gateway/internal/rolecatalog"

	"github.com/stretchr/testify/require"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestExtractJSONValueStripsOnlyExactTerminalLocalModelEndTokens(t *testing.T) {
	for _, token := range []string{"<end_of_turn>", "</s>", "<eos>", "<|im_end|>", "<|eot_id|>", "<|eom_id|>", "<|end_of_text|>", "<|endoftext|>"} {
		require.Equal(t, `"synthetic prose"`, ExtractJSONValue(`"synthetic prose"`+token), token)
		require.Equal(t, `{"a":1}`, ExtractJSONValue(`{"a":1}`+token), token)
	}
	for _, raw := range []string{
		`"synthetic prose"<end_of_turn><end_of_turn>`,
		`"synthetic prose"<start_of_turn>`,
		`"synthetic prose"<|im_start|>`,
		`"synthetic prose"<start_of_image>`,
		`"synthetic prose"<image_soft_token>`,
		`"synthetic prose"<div>`,
		`"synthetic prose" "second"`,
	} {
		got := ExtractJSONValue(raw)
		require.NotEqual(t, `"synthetic prose"`, got, raw)
	}
}

func TestOllamaTerminalTokenAcceptedBeforeSchemaValidationThroughPipeline(t *testing.T) {
	for _, tc := range []struct {
		name  string
		raw   string
		valid bool
	}{
		{"gemma end_of_turn", `{"response":"\"synthetic prose\"<end_of_turn>","eval_count":3}`, true},
		{"sentencepiece eos", `{"response":"\"synthetic prose\"</s>","eval_count":3}`, true},
		{"chatml im_end", `{"response":"\"synthetic prose\"<|im_end|>","eval_count":3}`, true},
		{"extra json value", `{"response":"\"synthetic prose\" \"second\"","eval_count":3}`, false},
		{"arbitrary suffix", `{"response":"\"synthetic prose\"<div>","eval_count":3}`, false},
		{"repeated end token", `{"response":"\"synthetic prose\"<end_of_turn><end_of_turn>","eval_count":3}`, false},
		{"start token", `{"response":"\"synthetic prose\"<start_of_turn>","eval_count":3}`, false},
		{"media token", `{"response":"\"synthetic prose\"<image_soft_token>","eval_count":3}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &providermocks.FakeRunner{DefaultOK: true, Default: providers.Result{Stdout: tc.raw}}
			configureQualifiedLocalRole(runner, "write.default", "gemma4:12b", "local")
			catalog := singleRoleCatalog("write.default", rolecatalog.InferenceRole{
				Sampling:   overridableRoleSampling(0.9),
				Candidates: []rolecatalog.Candidate{{Provider: providers.ProviderOllama, ResourceRole: "write.default", Reason: "local"}},
			})
			repository, err := NewResourceRepositoryWithRightsContextSource(catalog, []providers.Adapter{{
				Provider: providers.ProviderOllama, Locality: "local", CommandName: "resource-ollama", Runner: runner,
			}}, fixtureRightsContext)
			require.NoError(t, err)
			response := NewService(repository).Run(context.Background(), ProviderRequest{
				PrivacyProvenance: "tests.explicit_internal_input",
				Source:            "source",
				SchemaJSON:        `{"type":"string"}`,
				Role:              "write.default",
				Profile:           sharedv1.Profile_PROFILE_LOCAL_ONLY,
				PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
			})
			if tc.valid {
				require.True(t, response.GetValidated(), response.GetError().GetMessage())
				require.Equal(t, `"synthetic prose"`, response.GetValueJson())
				return
			}
			require.False(t, response.GetValidated())
			require.NotNil(t, response.GetError())
		})
	}
}
