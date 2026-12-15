package routing

import (
	"os"
	"strings"
	"testing"
	"time"

	aisearch "github.com/vrooli/ai-go/search"
)

func TestValidateStrategiesRejectsUnknownStageKindAtLoadTime(t *testing.T) {
	raw := []byte(`{
        "active_strategy":"bad",
        "router_factors":{"max_fanout_width":6,"auto_external_threshold":0.60,"per_provider_timeout":"4s","concurrency":8,"query_budget":"25s","zero_yield_minimum_routes":5,"demotion_window":"15m"},
        "strategies":[{"name":"bad","stages":[{"kind":"neural_magic"}]}]
    }`)
	if _, _, _, err := ValidateStrategies(raw); err == nil {
		t.Fatal("unknown stage kind was accepted")
	}
}

func TestLoadActiveStrategyRejectsUnknownStageKindBeforeServing(t *testing.T) {
	raw := []byte(`{"active_strategy":"bad","router_factors":{"max_fanout_width":6,"auto_external_threshold":0.60,"per_provider_timeout":"4s","concurrency":8,"query_budget":"25s","zero_yield_minimum_routes":5,"demotion_window":"15m"},"strategies":[{"name":"bad","stages":[{"kind":"not-a-stage"}]}]}`)
	path := t.TempDir() + "/strategies.json"
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write strategy fixture: %v", err)
	}
	t.Setenv("SEARCH_HUB_RETRIEVAL_STRATEGY_PATH", path)
	if _, _, err := LoadActiveStrategy(); err == nil {
		t.Fatal("LoadActiveStrategy accepted an unknown stage kind")
	}
}

func TestLoadActiveStrategyUsesEmbeddedData(t *testing.T) {
	strategy, factors, err := LoadActiveStrategy()
	if err != nil {
		t.Fatalf("LoadActiveStrategy() error = %v", err)
	}
	if strategy.Name != "lexical-cross-encoder" {
		t.Fatalf("active strategy = %q, want measured lexical-cross-encoder incumbent", strategy.Name)
	}
	if len(strategy.Stages) != 2 || strategy.Stages[0].Kind != StageLexical || strategy.Stages[1].Kind != StageCrossEncoder {
		t.Fatalf("active stages = %+v, want lexical then cross_encoder", strategy.Stages)
	}
	for _, stage := range strategy.Stages {
		if _, found := stage.Params["degraded_fallback"]; found {
			t.Fatalf("active stage %q still declares an unadmitted degraded fallback", stage.Kind)
		}
	}
	if got := strategy.snapshot(6).policy.fanoutWidth; got != 6 {
		t.Fatalf("active fanout width = %d, want 6", got)
	}
	catalog, err := LoadStrategyCatalog()
	if err != nil {
		t.Fatalf("LoadStrategyCatalog() error = %v", err)
	}
	var semantic RetrievalStrategy
	for _, candidate := range catalog {
		if candidate.Name == "semantic-cross-encoder" {
			semantic = candidate
			break
		}
	}
	if semantic.Name == "" || len(semantic.Stages) != 3 || semantic.Stages[1].Kind != StageEmbedding || !semantic.snapshot(6).policy.allCandidates {
		t.Fatalf("semantic candidate = %+v, want all-leaf embedding candidate", semantic)
	}
	if !semantic.snapshot(6).policy.allEvidence {
		t.Fatal("expected all semantic evidence")
	}
	var typoCandidate RetrievalStrategy
	for _, candidate := range catalog {
		if candidate.Name == "lexical-typo-fallback" {
			typoCandidate = candidate
		}
	}
	if typoCandidate.Name == "" || typoCandidate.snapshot(6).policy.typoPolicy != routeTypoPolicyOneEditUnique {
		t.Fatalf("typo candidate = %+v, want the bounded one-edit policy", typoCandidate)
	}
	if factors.MaxFanoutWidth != 6 || factors.Concurrency != 8 {
		t.Fatalf("router factors = %+v", factors)
	}
	if factors.PerProviderTimeout != 4*time.Second || factors.QueryBudget != 25*time.Second || factors.DemotionWindow != 15*time.Minute {
		t.Fatalf("duration factors = %+v", factors)
	}
}

func TestValidateStrategiesRejectsUnknownTypoPolicy(t *testing.T) {
	raw := []byte(`{"active_strategy":"bad","router_factors":{"max_fanout_width":6,"auto_external_threshold":0.60,"per_provider_timeout":"4s","concurrency":8,"query_budget":"25s","zero_yield_minimum_routes":5,"demotion_window":"15m"},"strategies":[{"name":"bad","stages":[{"kind":"lexical","params":{"typo_policy":"unbounded"}}]}]}`)
	if _, _, _, err := ValidateStrategies(raw); err == nil {
		t.Fatal("unsupported typo policy was accepted")
	}
}

func TestValidateStrategiesRejectsDuplicateAndMissingActiveRows(t *testing.T) {
	base := `"router_factors":{"max_fanout_width":6,"auto_external_threshold":0.60,"per_provider_timeout":"4s","concurrency":8,"query_budget":"25s","zero_yield_minimum_routes":5,"demotion_window":"15m"}`
	for name, raw := range map[string]string{
		"duplicate":      `{"active_strategy":"one",` + base + `,"strategies":[{"name":"one","stages":[{"kind":"lexical"}]},{"name":"one","stages":[{"kind":"llm"}]}]}`,
		"missing active": `{"active_strategy":"missing",` + base + `,"strategies":[{"name":"one","stages":[{"kind":"lexical"}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, _, err := ValidateStrategies([]byte(raw)); err == nil {
				t.Fatal("invalid strategy document was accepted")
			}
		})
	}
}

func TestRouterUsesInjectedStrategyFactors(t *testing.T) {
	strategy := RetrievalStrategy{Name: "test", Stages: []RetrievalStage{{Kind: StageLexical}}}
	factors := RouterFactorValues{
		MaxFanoutWidth: 2, AutoExternalThreshold: 0.75, PerProviderTimeout: time.Second,
		Concurrency: 2, QueryBudget: 3 * time.Second, ZeroYieldMinimumRoutes: 2,
		DemotionWindow: 2 * time.Minute,
	}
	router := NewRouter(Deps{Strategy: &strategy, RouterFactors: &factors})
	if router.RetrievalStrategy().Name != "test" {
		t.Fatalf("strategy = %+v", router.RetrievalStrategy())
	}
	if got := router.RouterFactors(); got != factors {
		t.Fatalf("router factors = %+v, want %+v", got, factors)
	}
}

func TestRejectInvalidStrategyBeforeCatalogPublication(t *testing.T) {
	const prefix = `{"active_strategy":"good","router_factors":{"max_fanout_width":6,"auto_external_threshold":0.60,"per_provider_timeout":"4s","concurrency":8,"query_budget":"25s","zero_yield_minimum_routes":5,"demotion_window":"15m"},"strategies":[{"name":"good","stages":[{"kind":"lexical"}]},{"name":"bad","stages":[`
	for name, stages := range map[string]string{
		"unknown parameter":         `{"kind":"lexical","params":{"shortlist_wdith":3}}`,
		"wrong stage":               `{"kind":"lexical","params":{"evidence_width":5}}`,
		"duplicate stage":           `{"kind":"lexical"},{"kind":"lexical"}`,
		"out of order":              `{"kind":"lexical"},{"kind":"cross_encoder"},{"kind":"embedding"}`,
		"no candidates":             `{"kind":"cross_encoder"}`,
		"retired":                   `{"kind":"llm"}`,
		"fractional":                `{"kind":"lexical","params":{"shortlist_width":1.2}}`,
		"string width":              `{"kind":"lexical","params":{"shortlist_width":"3"}}`,
		"zero":                      `{"kind":"lexical","params":{"shortlist_width":0}}`,
		"unbounded":                 `{"kind":"embedding","params":{"evidence_width":129}}`,
		"fanout exceeds global cap": `{"kind":"lexical"},{"kind":"cross_encoder","params":{"fanout_width":7}}`,
		"contradictory scope":       `{"kind":"embedding","params":{"evidence_scope":"all","evidence_width":2}}`,
		"unsupported fusion":        `{"kind":"embedding","params":{"fusion":"sum"}}`,
		"missing selector":          `{"kind":"embedding","params":{"selection_policy":"lexical_guarded"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			active, _, catalog, err := ValidateStrategies([]byte(prefix + stages + `] }]}`))
			if err == nil || active.Name != "" || catalog != nil {
				t.Fatalf("published invalid catalog: %+v, %v", catalog, err)
			}
		})
	}
}

func TestStrategySnapshotFreezesPolicyAndStatus(t *testing.T) {
	s := RetrievalStrategy{Name: "small", Stages: []RetrievalStage{{Kind: StageLexical, Params: map[string]any{"shortlist_width": 2}}}}
	r := NewRouter(Deps{Strategy: &s})
	s.Stages[0].Params["shortlist_width"] = 3
	r.RetrievalStrategy().Stages[0].Params["shortlist_width"] = 4
	if r.strategy.policy.lexicalWidth != 2 || r.RetrievalStrategy().Stages[0].Params["shortlist_width"] != 2 {
		t.Fatal("caller mutation changed the published strategy")
	}
}

func FuzzStrategyCatalogPublication(f *testing.F) {
	f.Add(embeddedStrategies)
	f.Add([]byte("{}"))
	f.Add(append(append([]byte{}, embeddedStrategies...), []byte("{}")...))
	f.Fuzz(func(t *testing.T, raw []byte) {
		active, factors, catalog, err := ValidateStrategies(raw)
		if err != nil {
			if active.Name != "" || len(catalog) != 0 || factors != (RouterFactorValues{}) {
				t.Fatal("rejected policy leaked a partial catalog")
			}
			return
		}
		found := false
		for i, strategy := range catalog {
			if i > 0 && catalog[i-1].Name >= strategy.Name {
				t.Fatal("catalog is not uniquely ordered")
			}
			found = found || strategy.Name == active.Name
			policy, err := strategy.compile(factors.MaxFanoutWidth)
			if err != nil || policy.fanoutWidth < 1 || policy.fanoutWidth > factors.MaxFanoutWidth {
				t.Fatalf("published strategy outside budget: %v", err)
			}
		}
		if !found {
			t.Fatal("active strategy missing")
		}
	})
}

func TestStrategyRejectsAmbiguousDocument(t *testing.T) {
	for name, replace := range map[string][2]string{
		"duplicate active":    {`"active_strategy":`, `"active_strategy":"unknown","active_strategy":`},
		"escaped duplicate":   {`"concurrency":`, `"concurrenc\u0079":0,"concurrency":`},
		"mixed case":          {`"query_budget":`, `"QUERY_BUDGET":`},
		"duplicate stage":     {`"kind": "lexical"`, `"kind":"llm","kind":"lexical"`},
		"duplicate parameter": {`"shortlist_width":`, `"shortlist_width":129,"shortlist_width":`},
		"null parameters":     {`"params":`, `"params":null,"params":`},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(string(embeddedStrategies), replace[0], replace[1], 1)
			if raw == string(embeddedStrategies) {
				t.Fatal("fixture not applied")
			}
			a, f, c, err := ValidateStrategies([]byte(raw))
			if err == nil || a.Name != "" || f != (RouterFactorValues{}) || c != nil {
				t.Fatalf("ambiguous catalog was published: %v", err)
			}
		})
	}
}

func TestStrategyThresholdDomainAndStartupOverride(t *testing.T) {
	t.Setenv("SEARCH_HUB_RETRIEVAL_STRATEGY_PATH", "")
	for _, bad := range []string{"-0.01", "1.001", "NaN", "+Inf", "invalid"} {
		t.Setenv("SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD", bad)
		active, factors, catalog, err := LoadStrategySnapshot()
		if err == nil || active.Name != "" || factors != (RouterFactorValues{}) || catalog != nil {
			t.Fatalf("invalid override %q published", bad)
		}
	}
	for _, replacement := range []string{"", `"widen_threshold":0.45,`, `"auto_external_threshold":null,`, `"auto_external_threshold":1.01,`} {
		raw := strings.Replace(string(embeddedStrategies), `"auto_external_threshold": 0.60,`, replacement, 1)
		if _, _, _, err := ValidateStrategies([]byte(raw)); err == nil {
			t.Fatalf("published invalid threshold %q", replacement)
		}
	}
	for _, valid := range []string{"0", "1"} {
		t.Setenv("SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD", valid)
		_, factors, _, err := LoadStrategySnapshot()
		if err != nil || factors.AutoExternalThreshold != float64(valid[0]-'0') {
			t.Fatalf("boundary %s: %+v %v", valid, factors, err)
		}
	}
}

func TestEmbeddedStrategyMatchesRouterTaxonomy(t *testing.T) {
	f := embeddedFactors
	defaults := map[string]any{
		"auto_external_threshold":   f.AutoExternalThreshold,
		"max_fanout_width":          f.MaxFanoutWidth,
		"concurrency":               f.Concurrency,
		"per_provider_timeout":      f.PerProviderTimeout,
		"query_budget":              f.QueryBudget,
		"zero_yield_minimum_routes": f.ZeroYieldMinimumRoutes,
		"demotion_window":           f.DemotionWindow,
	}
	if len(defaults) != len(aisearch.RouterFactorKeys) {
		t.Fatal("router factor taxonomy and strategy differ")
	}
	for _, key := range aisearch.RouterFactorKeys {
		factor, ok := aisearch.FactorByKey(key)
		if !ok || factor.Tier != aisearch.Router || defaults[key] != factor.Default {
			t.Errorf("%s strategy default %v, taxonomy %v", key, defaults[key], factor.Default)
		}
	}
}
