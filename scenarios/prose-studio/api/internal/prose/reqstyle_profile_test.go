package prose

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProfileRecordAndInspectableResolution(t *testing.T) {
	t.Run("persists versioned profile data and sends the resolved instruction [REQ:PS-P0-004]", func(t *testing.T) {
		gw := &reqstyleGateway{responses: []GatewayCandidate{{Text: "A concrete draft.", Provider: "fixture", Model: "fixture-model"}}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "inspect-voice", Directives: []string{"Use concrete verbs."}})
		require.NoError(t, err)
		first, err := s.CreateProfile(ctx, Profile{
			Key: "inspect-profile", StyleRefs: []string{"inspect-voice"},
			Mode: "agent", SelectionPolicy: "coverage",
			Sampler:          Sampler{Kind: "direct", K: 1, TemperatureStance: "0.3"},
			Constraints:      Constraints{MinWords: 2, MaxWords: 12},
			MeasurementTiers: []string{"deterministic"},
			Budget:           Budget{MaxOutputTokens: 512, MaxSessionCost: 5000},
			GatewayRole:      "write.diverse",
		})
		require.NoError(t, err)
		require.Equal(t, 1, first.Version)
		second, err := s.CreateProfile(ctx, Profile{
			Key: "inspect-profile", StyleRefs: []string{"inspect-voice"},
			Mode: "agent", SelectionPolicy: "threshold_then_rarest",
			Sampler:          Sampler{Kind: "direct", K: 1, TemperatureStance: "0.3"},
			Constraints:      Constraints{MinWords: 2, MaxWords: 12},
			MeasurementTiers: []string{"deterministic"},
			Budget:           Budget{MaxOutputTokens: 1024, MaxSessionCost: 5000},
			GatewayRole:      "write.diverse",
		})
		require.NoError(t, err)
		require.Equal(t, 2, second.Version)

		resolved, err := s.ResolveProfile(ctx, "inspect-profile")
		require.NoError(t, err)
		require.Equal(t, 2, resolved.Profile.Version)
		require.Equal(t, []string{"inspect-voice"}, resolved.Profile.StyleRefs)
		require.Equal(t, "threshold_then_rarest", resolved.Profile.SelectionPolicy)
		require.Equal(t, []string{"deterministic"}, resolved.Profile.MeasurementTiers)
		require.Equal(t, 1024, resolved.Profile.Budget.MaxOutputTokens)
		require.Equal(t, 5000, resolved.Profile.Budget.MaxSessionCost)
		require.Equal(t, "write.diverse", resolved.Profile.GatewayRole)
		require.Equal(t, "direct", resolved.Profile.Sampler.Kind)
		require.Equal(t, 2, resolved.Profile.Constraints.MinWords)
		require.Len(t, resolved.Styles, 1)
		require.Contains(t, resolved.InstructionText, "Use concrete verbs.")

		wantInstruction := resolved.InstructionText
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "inspect-profile", Query: "write a line", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 1)
		require.Len(t, gw.calls, 1)
		require.Equal(t, wantInstruction, gw.calls[0].Instruction)
	})
}

func TestIntrospectableKindRegistry(t *testing.T) {
	t.Run("exposes every kind with a parameter schema [REQ:PS-P0-005]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		registry := s.Registry()
		sections := map[string][]RegistryKind{
			"samplers": registry.Samplers, "policies": registry.Policies,
			"metrics": registry.Metrics, "transforms": registry.Transforms,
		}
		kinds := map[string]map[string]RegistryKind{}
		for name, list := range sections {
			require.NotEmpty(t, list, name)
			kinds[name] = map[string]RegistryKind{}
			for _, kind := range list {
				require.NotEmpty(t, kind.Kind)
				require.NotEmpty(t, kind.Description)
				require.NotNil(t, kind.ParameterSchema)
				require.NotContains(t, kinds[name], kind.Kind)
				kinds[name][kind.Kind] = kind
			}
		}
		require.Contains(t, kinds["samplers"], "direct")
		require.Contains(t, kinds["samplers"], "vs_standard")
		require.Contains(t, kinds["samplers"]["direct"].ParameterSchema, "k")
		require.Contains(t, kinds["samplers"]["vs_standard"].ParameterSchema, "tau")
		for _, policy := range []string{"take_first", "sample_uniform", "threshold_then_rarest", "continuation_least_redundant", "coverage", "human_pick"} {
			require.Contains(t, kinds["policies"], policy)
		}
		require.Contains(t, kinds["policies"]["threshold_then_rarest"].ParameterSchema, "threshold")
		require.Contains(t, kinds["policies"]["coverage"].ParameterSchema, "bins")
		for _, operation := range []string{"reading_level", "elaboration", "simplification"} {
			require.Contains(t, kinds["transforms"], operation)
		}
		require.Contains(t, kinds["transforms"]["reading_level"].ParameterSchema, "target_grade")
		require.Contains(t, kinds["metrics"], "deterministic")
		require.Contains(t, kinds["metrics"]["deterministic"].ParameterSchema, "lexicon")
	})
}

func TestSamplerStrategiesCarryProfileData(t *testing.T) {
	t.Run("direct and verbalized-distribution read count threshold and temperature from profile [REQ:PS-P0-006]", func(t *testing.T) {
		gw := &reqstyleGateway{responses: []GatewayCandidate{
			{Text: "First distinct draft.", Provider: "fixture", Model: "fixture-model"},
			{Text: "Second distinct draft.", Provider: "fixture", Model: "fixture-model"},
		}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "direct-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2, TemperatureStance: "0.2"}, Budget: Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		direct, err := s.latestProfile(ctx, "direct-profile")
		require.NoError(t, err)
		require.Equal(t, 2, direct.Sampler.K)
		require.Equal(t, "0.2", direct.Sampler.TemperatureStance)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "direct-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 2)
		require.Equal(t, "direct", gw.calls[0].Strategy)
		require.Equal(t, 2, gw.calls[0].K)
		require.Equal(t, "0.2", gw.calls[0].TemperatureStance)

		_, err = s.CreateProfile(ctx, Profile{
			Key: "vs-profile", Mode: "agent", SelectionPolicy: "threshold_then_rarest",
			Sampler: Sampler{Kind: "vs_standard", K: 2, Tau: 0.37, TemperatureStance: "0.7"},
			Budget:  Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		vs, err := s.latestProfile(ctx, "vs-profile")
		require.NoError(t, err)
		require.Equal(t, "vs_standard", vs.Sampler.Kind)
		require.Equal(t, 2, vs.Sampler.K)
		require.InDelta(t, 0.37, vs.Sampler.Tau, 1e-9)
		resolved, err := s.ResolveProfile(ctx, "vs-profile")
		require.NoError(t, err)
		require.Contains(t, resolved.InstructionText, "Return 2 substantially different responses")
		require.Contains(t, resolved.InstructionText, "below 0.37")
		vsOut, err := s.Generate(ctx, GenerateRequest{ProfileKey: "vs-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, vsOut.Candidates, 2)
		require.Equal(t, "vs_standard", gw.calls[1].Strategy)
		require.Equal(t, 2, gw.calls[1].K)
		require.InDelta(t, 0.37, gw.calls[1].Tau, 1e-9)
		require.Equal(t, "0.7", gw.calls[1].TemperatureStance)
	})
}

func TestCandidateProvenance(t *testing.T) {
	t.Run("records every candidate provenance field [REQ:PS-P0-007]", func(t *testing.T) {
		gw := &reqstyleGateway{responses: []GatewayCandidate{{
			Text: "A concrete draft.", Provider: "provider-x", Model: "resolved-model",
			Temperature: 0.42, TemperatureSupport: "supported", InputTokens: 13, OutputTokens: 7,
			CostMicros: 55, MaxOutputTokensEffective: 256, MaxOutputTokensSource: "role_policy", ContextWindow: 32768,
		}}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "prov-voice", Directives: []string{"plain"}})
		require.NoError(t, err)
		_, err = s.CreateStyle(ctx, Style{Key: "prov-voice", Version: 2, Directives: []string{"plain"}})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{
			Key: "prov-profile", StyleRefs: []string{"prov-voice"}, GatewayRole: "write.diverse",
			Mode: "agent", SelectionPolicy: "threshold_then_rarest",
			Sampler: Sampler{Kind: "direct", K: 1, TemperatureStance: "0.42"},
			Budget:  Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "prov-profile", Query: "write", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 1)
		prov := out.Candidates[0].Provenance
		require.Equal(t, "prov-profile@1", prov.ProfileVersion)
		require.Equal(t, []string{"prov-voice@2"}, prov.StyleVersions)
		require.Equal(t, "direct", prov.Strategy)
		require.Equal(t, "direct", prov.StrategyParameters.Kind)
		require.Equal(t, 1, prov.StrategyParameters.K)
		require.Equal(t, "provider-x", prov.Provider)
		require.Equal(t, "resolved-model", prov.ResolvedModelRef)
		require.Equal(t, 32768, prov.DeclaredContextWindow)
		require.Equal(t, "write.diverse", prov.GatewayRole)
		require.InDelta(t, 0.42, prov.TemperatureSent, 1e-9)
		require.Equal(t, "supported", prov.TemperatureSupport)
		require.Equal(t, 256, prov.MaxOutputTokensEffective)
		require.Equal(t, "role_policy", prov.MaxOutputTokensSource)
		require.Equal(t, 13, prov.InputTokens)
		require.Equal(t, 7, prov.OutputTokens)
		require.Equal(t, int64(55), prov.CostMicros)
		require.True(t, prov.MachineGenerated)
		require.Equal(t, "machine_generated", prov.Disclosure)
	})
}
