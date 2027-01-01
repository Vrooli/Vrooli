package prose

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
)

func TestWholeSetCostAttribution(t *testing.T) {
	t.Run("attributes full round cost across the candidate set [REQ:PS-P0-008]", func(t *testing.T) {
		gw := &reqstyleGateway{responses: []GatewayCandidate{
			{Text: "First concrete draft.", Provider: "fixture", Model: "fixture-model", CostMicros: 100},
			{Text: "Second concrete draft.", Provider: "fixture", Model: "fixture-model", CostMicros: 200},
			{Text: "Third concrete draft.", Provider: "fixture", Model: "fixture-model", CostMicros: 300},
		}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "cost-profile", Mode: "agent", SelectionPolicy: "threshold_then_rarest",
			Sampler: Sampler{Kind: "direct", K: 3}, Budget: Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "cost-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 3)
		require.Equal(t, int64(600), out.Round.TotalCostMicros)
		var attributed int64
		for _, candidate := range out.Candidates {
			require.Greater(t, candidate.Provenance.CostMicros, int64(0))
			attributed += candidate.Provenance.CostMicros
		}
		require.Equal(t, out.Round.TotalCostMicros, attributed)
		require.Equal(t, int64(600), out.Session.BudgetUsed)
		require.NotNil(t, out.Selected)
		require.Less(t, out.Selected.Provenance.CostMicros, out.Round.TotalCostMicros)

		_, err = s.SessionAction(ctx, "commit", out.Session.ID, out.Selected.ID)
		require.NoError(t, err)
		require.Equal(t, int64(200), out.Selected.Provenance.CostMicros)
		require.Equal(t, int64(600), out.Round.TotalCostMicros)
	})
}

func TestUncalibratedHintContainment(t *testing.T) {
	t.Run("stores uncalibrated round-local ordinal only [REQ:PS-P0-009]", func(t *testing.T) {
		gw := &reqstyleGateway{responses: []GatewayCandidate{
			{Text: "First draft.", Provider: "fixture", Model: "fixture-model", HintOrdinal: 2},
			{Text: "Second draft.", Provider: "fixture", Model: "fixture-model", HintOrdinal: 1},
		}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "hint-profile", Mode: "agent", SelectionPolicy: "threshold_then_rarest",
			Sampler: Sampler{Kind: "vs_standard", K: 2, Tau: 0.2}, Budget: Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "hint-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 2)
		for i, wantOrdinal := range []int{2, 1} {
			hint := out.Candidates[i].VerbalizedHint
			require.NotNil(t, hint)
			require.False(t, hint.Calibrated)
			require.Equal(t, wantOrdinal, hint.Ordinal)
			require.Equal(t, out.Round.ID, out.Candidates[i].RoundID)
			raw, err := json.Marshal(hint)
			require.NoError(t, err)
			var fields map[string]any
			require.NoError(t, json.Unmarshal(raw, &fields))
			require.Len(t, fields, 2)
			require.Equal(t, false, fields["calibrated"])
			require.NotContains(t, fields, "probability")
		}

		_, err = s.CreateProfile(ctx, Profile{
			Key: "direct-hint-profile", Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 1}, Budget: Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		direct, err := s.Generate(ctx, GenerateRequest{ProfileKey: "direct-hint-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Nil(t, direct.Candidates[0].VerbalizedHint)
	})

	t.Run("static check keeps selection and queries from reading the hint [REQ:PS-P0-009]", func(t *testing.T) {
		allowed := map[string]bool{"types.go": true, "sampling.go": true, "generation.go": true, "gateway.go": true}
		entries, err := os.ReadDir(".")
		require.NoError(t, err)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") || allowed[entry.Name()] {
				continue
			}
			raw, err := os.ReadFile(entry.Name())
			require.NoError(t, err)
			for _, token := range []string{"VerbalizedHint", "HintOrdinal", "verbalized_hint"} {
				require.NotContains(t, string(raw), token, entry.Name())
			}
		}
	})
}

func TestDeterministicMeasurementAtBirth(t *testing.T) {
	t.Run("computes deterministic candidate and set metrics unconditionally [REQ:PS-P0-010]", func(t *testing.T) {
		texts := []string{"Proof builds trust. Proof builds trust.", "Concrete evidence clarifies the claim."}
		gw := &reqstyleGateway{responses: []GatewayCandidate{
			{Text: texts[0], Provider: "fixture", Model: "fixture-model"},
			{Text: texts[1], Provider: "fixture", Model: "fixture-model"},
		}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateStyle(ctx, Style{Key: "measure-voice", Lexicon: []string{"proof", "claim"}})
		require.NoError(t, err)
		_, err = s.CreateProfile(ctx, Profile{
			Key: "measure-profile", StyleRefs: []string{"measure-voice"},
			Mode: "agent", SelectionPolicy: "take_first",
			Sampler: Sampler{Kind: "direct", K: 2}, Budget: Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "measure-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 2)
		expectedMetrics, expectedSet := textmetrics.AnalyzeSet(texts, []string{"proof", "claim"})
		expectedSetRaw, err := json.Marshal(expectedSet)
		require.NoError(t, err)
		for i, candidate := range out.Candidates {
			raw, err := json.Marshal(candidate.Measurements)
			require.NoError(t, err)
			expectedRaw, err := json.Marshal(expectedMetrics[i])
			require.NoError(t, err)
			require.JSONEq(t, string(expectedRaw), string(raw))
			var measurements map[string]any
			require.NoError(t, json.Unmarshal(raw, &measurements))
			for _, key := range []string{
				"compression_ratio", "self_repetition", "rouge_l_homogenize", "distinct_n",
				"burstiness", "type_token_ratio", "readability", "lexicon_flags",
			} {
				require.Contains(t, measurements, key)
			}
			readability, ok := measurements["readability"].(map[string]any)
			require.True(t, ok)
			for _, grade := range []string{"flesch_kincaid", "dale_chall", "gunning_fog"} {
				require.Contains(t, readability, grade)
			}
			require.NotEmpty(t, measurements["lexicon_flags"])

			setRaw, err := json.Marshal(candidate.SetMeasurements)
			require.NoError(t, err)
			require.JSONEq(t, string(expectedSetRaw), string(setRaw))
			var set map[string]any
			require.NoError(t, json.Unmarshal(setRaw, &set))
			require.Equal(t, float64(2), set["candidate_count"])
			require.Equal(t, float64(1), set["pair_count"])
			require.NotEmpty(t, set["basis"])
		}
	})
}

func TestConstraintGatingRetainsViolatingCandidates(t *testing.T) {
	t.Run("marks ineligible with a named reason and retains it in the set [REQ:PS-P0-011]", func(t *testing.T) {
		gw := &reqstyleGateway{responses: []GatewayCandidate{
			{Text: "too short", Provider: "fixture", Model: "fixture-model"},
			{Text: "one two three four five six seven eight nine ten eleven twelve", Provider: "fixture", Model: "fixture-model"},
		}}
		s := newReqstyleService(t, gw)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "gate-profile", Mode: "agent", SelectionPolicy: "take_first",
			Constraints: Constraints{MinWords: 5}, Sampler: Sampler{Kind: "direct", K: 2},
			Budget: Budget{MaxOutputTokens: 256},
		})
		require.NoError(t, err)
		out, err := s.Generate(ctx, GenerateRequest{ProfileKey: "gate-profile", Query: "draft", IncludeCandidates: true})
		require.NoError(t, err)
		require.Len(t, out.Candidates, 2)
		require.False(t, out.Candidates[0].Eligibility.Eligible)
		require.Equal(t, "min_words:5", out.Candidates[0].Eligibility.Reason)
		require.True(t, out.Candidates[1].Eligibility.Eligible)
		require.NotNil(t, out.Selected)
		require.Equal(t, out.Candidates[1].ID, out.Selected.ID)
		require.Equal(t, []string{out.Candidates[0].ID, out.Candidates[1].ID}, out.Round.CandidateIDs)

		var stored int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM prose_candidates`).Scan(&stored))
		require.Equal(t, 2, stored)
		var ineligible Candidate
		require.NoError(t, s.loadJSON(ctx, "prose_candidates", out.Candidates[0].ID, &ineligible))
		require.False(t, ineligible.Eligibility.Eligible)
		require.Equal(t, "min_words:5", ineligible.Eligibility.Reason)
		require.Equal(t, out.Round.ID, ineligible.RoundID)
	})
}

func TestSelectionPoliciesAndDefaults(t *testing.T) {
	t.Run("ships six policies with agent and human defaults [REQ:PS-P0-012]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		policies := map[string]RegistryKind{}
		for _, kind := range s.Registry().Policies {
			policies[kind.Kind] = kind
		}
		for _, kind := range []string{"take_first", "sample_uniform", "threshold_then_rarest", "continuation_least_redundant", "coverage", "human_pick"} {
			require.Contains(t, policies, kind)
		}
		require.Contains(t, strings.ToLower(policies["take_first"].Description), "measurement control")
		agent, err := s.CreateProfile(ctx, Profile{Key: "agent-default", Mode: "agent", Sampler: Sampler{Kind: "direct", K: 2}})
		require.NoError(t, err)
		require.Equal(t, "threshold_then_rarest", agent.SelectionPolicy)
		human, err := s.CreateProfile(ctx, Profile{Key: "human-default", Mode: "human", Sampler: Sampler{Kind: "direct", K: 2}})
		require.NoError(t, err)
		require.Equal(t, "coverage", human.SelectionPolicy)
		fallback, err := s.CreateProfile(ctx, Profile{Key: "default-mode", Sampler: Sampler{Kind: "direct", K: 2}})
		require.NoError(t, err)
		require.Equal(t, "threshold_then_rarest", fallback.SelectionPolicy)
		require.NotEqual(t, "take_first", fallback.SelectionPolicy)
	})

	t.Run("first eligible selects the first eligible candidate [REQ:PS-P0-012]", func(t *testing.T) {
		candidates := []Candidate{
			{ID: "ineligible", Eligibility: Eligibility{Eligible: false, Reason: "min_words:5"}},
			{ID: "first-eligible", Eligibility: Eligibility{Eligible: true}},
			{ID: "later", Eligibility: Eligibility{Eligible: true}},
		}
		selected := choose(candidates, "take_first", nil, 1, nil)
		require.NotNil(t, selected)
		require.Equal(t, "first-eligible", selected.ID)
	})

	t.Run("uniform random is seeded and eligible-only [REQ:PS-P0-012]", func(t *testing.T) {
		candidates := []Candidate{
			{ID: "a", Eligibility: Eligibility{Eligible: true}},
			{ID: "b", Eligibility: Eligibility{Eligible: true}},
			{ID: "c", Eligibility: Eligibility{Eligible: true}},
			{ID: "d", Eligibility: Eligibility{Eligible: true}},
		}
		first := choose(candidates, "sample_uniform", nil, 7, nil)
		second := choose(candidates, "sample_uniform", nil, 7, nil)
		require.NotNil(t, first)
		require.NotNil(t, second)
		require.Equal(t, first.ID, second.ID)
		seen := map[string]bool{}
		for seed := int64(1); seed <= 8; seed++ {
			picked := choose(candidates, "sample_uniform", nil, seed, nil)
			require.NotNil(t, picked)
			require.True(t, picked.Eligibility.Eligible)
			seen[picked.ID] = true
		}
		require.Greater(t, len(seen), 1)
	})

	t.Run("rarest above threshold selects rarity and falls back [REQ:PS-P0-012]", func(t *testing.T) {
		set := textmetrics.SetMetrics{PairwiseSimilarity: [][]float64{{0, .9, .2}, {.9, 0, .1}, {.2, .1, 0}}}
		candidates := []Candidate{
			{ID: "first", SetIndex: 0, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}},
			{ID: "middle", SetIndex: 1, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}},
			{ID: "rare", SetIndex: 2, SetMeasurements: set, Eligibility: Eligibility{Eligible: true}},
		}
		rare := choose(candidates, "threshold_then_rarest", map[string]float64{"threshold": 0.5}, 1, nil)
		require.NotNil(t, rare)
		require.Equal(t, "rare", rare.ID)
		fallback := choose(candidates, "threshold_then_rarest", map[string]float64{"threshold": 0.99}, 1, nil)
		require.NotNil(t, fallback)
		require.Equal(t, "first", fallback.ID)
	})

	t.Run("continuation picks least redundant and nearest target [REQ:PS-P0-012]", func(t *testing.T) {
		prior := "Server owned runs survive the caller because the test runner takes ownership when the command returns."
		candidates := []Candidate{
			{ID: "echo", Text: prior, Measurements: textmetrics.Metrics{WordCount: 18}, Eligibility: Eligibility{Eligible: true}},
			{ID: "advance", Text: "Operators reconnect later and inspect the recorded identifier without repeating hours of work.", Measurements: textmetrics.Metrics{WordCount: 13}, Eligibility: Eligibility{Eligible: true}},
		}
		selected := choose(candidates, policyContinuation, nil, 1, &SelectionContext{PriorText: []string{prior}, TargetWords: 13})
		require.NotNil(t, selected)
		require.Equal(t, "advance", selected.ID)
	})

	t.Run("coverage spreads review and human pick returns full spread [REQ:PS-P0-012]", func(t *testing.T) {
		candidates := []Candidate{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
		spread := coverageCandidates(candidates, "coverage", map[string]float64{"bins": 2})
		require.Len(t, spread, 2)
		require.Equal(t, "a", spread[0].ID)
		require.Equal(t, "d", spread[1].ID)
		human := coverageCandidates(candidates, "human_pick", nil)
		require.Len(t, human, 4)
		require.Nil(t, choose(candidates, "coverage", nil, 1, nil))
		require.Nil(t, choose(candidates, "human_pick", nil, 1, nil))
	})
}

func TestNoTasteBasedRanking(t *testing.T) {
	t.Run("ships no judge-based ranker policy [REQ:PS-P0-013]", func(t *testing.T) {
		s := newReqstyleService(t, nil)
		ctx := context.Background()
		for _, policy := range s.Registry().Policies {
			lower := strings.ToLower(policy.Kind + " " + policy.Description)
			require.NotContains(t, lower, "judge")
			require.NotContains(t, lower, "ranker")
		}
		for _, policy := range []string{"judge", "judge_rank", "llm_rank", "taste"} {
			_, err := s.CreateProfile(ctx, Profile{
				Key: "bad-" + policy, Mode: "agent", SelectionPolicy: policy,
				Sampler: Sampler{Kind: "direct", K: 1},
			})
			require.Error(t, err)
		}
	})

	t.Run("inferential gates are pass or fail only [REQ:PS-P0-013]", func(t *testing.T) {
		text := "A very long sentence with many words that should produce a measurable reading grade for this constraint."
		measurement := textmetrics.Analyze(text, nil)
		result := gate(measurement, Constraints{MaxGrade: 1}, text, gateInputs{})
		require.False(t, result.Eligible)
		require.NotEmpty(t, result.Reason)
		raw, err := json.Marshal(result)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "score")
		require.NotContains(t, string(raw), "rank")
	})
}
