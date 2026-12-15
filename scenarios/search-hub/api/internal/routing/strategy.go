package routing

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	aisearch "github.com/vrooli/ai-go/search"
)

// StageKind is deliberately closed. A strategy is a small, reviewable
// pipeline description, not a plug-in runtime. Adding a stage requires code,
// tests, and a taxonomy decision.
type StageKind string

const (
	StageLexical      StageKind = "lexical"
	StageEmbedding    StageKind = "embedding"
	StageCrossEncoder StageKind = "cross_encoder"
	StageLLM          StageKind = "llm"
)

// RetrievalStage preserves the JSON vocabulary for status and evaluation.
// Only the compiler below interprets parameters.
type RetrievalStage struct {
	Kind   StageKind              `json:"kind"`
	Params map[string]interface{} `json:"params,omitempty"`
}

// RetrievalStrategy records a comparable pipeline for inspection and evaluation.
type RetrievalStrategy struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Stages      []RetrievalStage `json:"stages"`
}

// RouterFactorValues is the typed runtime projection of the router factor
// rows. It is loaded once at startup and passed through Deps, so the hot query
// path never consults environment variables or scattered constants.
type RouterFactorValues struct {
	MaxFanoutWidth         int
	AutoExternalThreshold  float64
	PerProviderTimeout     time.Duration
	Concurrency            int
	QueryBudget            time.Duration
	ZeroYieldMinimumRoutes int64
	DemotionWindow         time.Duration
}

func defaultRouterFactorValues() RouterFactorValues { return embeddedFactors }

// strategyDocument is the on-disk data contract. Router factors are shared by
// all named strategies in this phase so a benchmark compares pipeline shape
// without silently changing the runtime budget between arms.
type strategyDocument struct {
	ActiveStrategy string              `json:"active_strategy"`
	RouterFactors  routerFactorsData   `json:"router_factors"`
	Strategies     []RetrievalStrategy `json:"strategies"`
}

type routerFactorsData struct {
	MaxFanoutWidth         int      `json:"max_fanout_width"`
	AutoExternalThreshold  *float64 `json:"auto_external_threshold"`
	PerProviderTimeout     string   `json:"per_provider_timeout"`
	Concurrency            int      `json:"concurrency"`
	QueryBudget            string   `json:"query_budget"`
	ZeroYieldMinimumRoutes int64    `json:"zero_yield_minimum_routes"`
	DemotionWindow         string   `json:"demotion_window"`
}

func (d routerFactorsData) values() (RouterFactorValues, error) {
	var values RouterFactorValues
	values.MaxFanoutWidth = d.MaxFanoutWidth
	if d.AutoExternalThreshold == nil {
		return values, fmt.Errorf("router factor auto_external_threshold is required")
	}
	values.AutoExternalThreshold = *d.AutoExternalThreshold
	values.Concurrency = d.Concurrency
	values.ZeroYieldMinimumRoutes = d.ZeroYieldMinimumRoutes
	var err error
	if values.PerProviderTimeout, err = parseFactorDuration("per_provider_timeout", d.PerProviderTimeout); err != nil {
		return RouterFactorValues{}, err
	}
	if values.QueryBudget, err = parseFactorDuration("query_budget", d.QueryBudget); err != nil {
		return RouterFactorValues{}, err
	}
	if values.DemotionWindow, err = parseFactorDuration("demotion_window", d.DemotionWindow); err != nil {
		return RouterFactorValues{}, err
	}
	for _, factor := range []struct {
		key   string
		value float64
	}{
		{"max_fanout_width", float64(values.MaxFanoutWidth)},
		{"auto_external_threshold", values.AutoExternalThreshold},
		{"concurrency", float64(values.Concurrency)},
		{"zero_yield_minimum_routes", float64(values.ZeroYieldMinimumRoutes)},
	} {
		if err := validateRouterNumber(factor.key, factor.value); err != nil {
			return RouterFactorValues{}, err
		}
	}
	return values, nil
}

func validateRouterNumber(key string, value float64) error {
	factor, ok := aisearch.FactorByKey(key)
	if !ok || factor.Tier != aisearch.Router {
		return fmt.Errorf("unknown router factor %q", key)
	}
	if !(value >= factor.Min && value <= factor.Max) {
		return fmt.Errorf("router factor %s=%g is outside [%g,%g]", key, value, factor.Min, factor.Max)
	}
	return nil
}

func parseFactorDuration(key, raw string) (time.Duration, error) {
	value, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("router factor %s must be a positive duration, got %q", key, raw)
	}
	return value, nil
}

// selectionPolicy is compiled before serving. A zero selectionWidth leaves
// the fused list intact. Candidate and evidence widths default to max fanout.
type selectionPolicy struct {
	lexicalWidth, candidateWidth, evidenceWidth, selectionWidth, fanoutWidth int
	embedding, crossEncoder, allCandidates, allEvidence, lexicalGuard        bool
	typoPolicy                                                               string
}

func (s RetrievalStrategy) Validate() error {
	_, err := s.compile(128)
	return err
}

func (s RetrievalStrategy) compile(maxFanout int) (selectionPolicy, error) {
	p := selectionPolicy{lexicalWidth: maxFanout, candidateWidth: maxFanout, evidenceWidth: maxFanout, fanoutWidth: maxFanout}
	if strings.TrimSpace(s.Name) == "" || strings.TrimSpace(s.Name) != s.Name || len(s.Stages) == 0 {
		return p, fmt.Errorf("retrieval strategy %q needs a name without surrounding spaces and at least one stage", s.Name)
	}
	for i, stage := range s.Stages {
		switch stage.Kind {
		case StageLexical:
			if i != 0 {
				return p, fmt.Errorf("retrieval strategy %q: lexical must be first", s.Name)
			}
		case StageEmbedding:
			if p.embedding || p.crossEncoder {
				return p, fmt.Errorf("retrieval strategy %q: embedding may occur once before selection", s.Name)
			}
			p.embedding = true
		case StageCrossEncoder:
			if i == 0 || p.crossEncoder {
				return p, fmt.Errorf("retrieval strategy %q: cross_encoder needs a preceding shortlist and may occur only once", s.Name)
			}
			p.crossEncoder = true
		case StageLLM:
			return p, fmt.Errorf("retrieval strategy %q: llm is retired", s.Name)
		default:
			return p, fmt.Errorf("retrieval strategy %q: unknown stage kind %q", s.Name, stage.Kind)
		}
		for key, raw := range stage.Params {
			if err := p.set(stage.Kind, key, raw, maxFanout); err != nil {
				return p, fmt.Errorf("retrieval strategy %q stage %d (%s): %w", s.Name, i, stage.Kind, err)
			}
		}
		if stage.Kind == StageEmbedding {
			_, candidates := stage.Params["shortlist_width"]
			_, evidence := stage.Params["evidence_width"]
			if p.allCandidates && candidates || p.allEvidence && evidence {
				return p, fmt.Errorf("retrieval strategy %q: an all scope cannot also specify its width", s.Name)
			}
			if _, ok := stage.Params["selection_policy"]; (ok || p.selectionWidth > 0) && i == len(s.Stages)-1 {
				return p, fmt.Errorf("retrieval strategy %q: selection options require cross_encoder", s.Name)
			}
		}
	}
	return p, nil
}

func (p *selectionPolicy) set(kind StageKind, key string, raw any, maxFanout int) error {
	var width *int
	limit := 128
	switch string(kind) + "." + key {
	case "lexical.shortlist_width":
		width = &p.lexicalWidth
	case "embedding.shortlist_width":
		width = &p.candidateWidth
	case "embedding.evidence_width":
		width = &p.evidenceWidth
	case "embedding.selection_width":
		width = &p.selectionWidth
	case "cross_encoder.fanout_width":
		width = &p.fanoutWidth
		limit = maxFanout
	case "lexical.role":
		if raw == "provider_description_fallback" {
			return nil
		}
	case "embedding.role":
		if raw == "provider_description_shortlist" {
			return nil
		}
	case "embedding.fusion":
		if raw == "reciprocal_rank" {
			return nil
		}
	case "cross_encoder.selection":
		if raw == "provider_pick" {
			return nil
		}
	case "lexical.typo_policy":
		if raw == routeTypoPolicyOneEditUnique {
			p.typoPolicy = routeTypoPolicyOneEditUnique
			return nil
		}
	case "embedding.candidate_scope":
		if raw == "all" {
			p.allCandidates = true
			return nil
		}
	case "embedding.evidence_scope":
		if raw == "all" {
			p.allEvidence = true
			return nil
		}
	case "embedding.selection_policy":
		if raw == "lexical_guarded" || raw == "fused" {
			p.lexicalGuard = raw == "lexical_guarded"
			return nil
		}
	default:
		return fmt.Errorf("unknown parameter %q", key)
	}
	if width == nil {
		return fmt.Errorf("unsupported %s=%v", key, raw)
	}
	var value int64
	switch n := raw.(type) {
	case int:
		value = int64(n)
	case json.Number:
		value, _ = n.Int64()
	case float64:
		if n == float64(int64(n)) {
			value = int64(n)
		}
	}
	if value < 1 || value > int64(limit) {
		return fmt.Errorf("%s must be an integer in [1,%d], got %v", key, limit, raw)
	}
	*width = int(value)
	return nil
}

// Only a compiled strategy can enter the selector. The loader rejects bad
// documents at startup. For injected records NewRouter retains compilation
// failures to reject the affected query before starting any provider work.
type compiledStrategy struct {
	RetrievalStrategy
	policy    selectionPolicy
	policyErr error
}

func (s RetrievalStrategy) clone() RetrievalStrategy {
	s.Stages = append([]RetrievalStage(nil), s.Stages...)
	for i := range s.Stages {
		s.Stages[i].Params = maps.Clone(s.Stages[i].Params)
	}
	return s
}

func (s RetrievalStrategy) snapshot(maxFanout int) compiledStrategy {
	s = s.clone()
	policy, err := s.compile(maxFanout)
	return compiledStrategy{RetrievalStrategy: s, policy: policy, policyErr: err}
}

// encoding/json merges duplicate members and matches struct fields without
// regard to case. Inspect decoded keys before either behavior can erase an
// invalid setting. The typed decoder remains the owner of the allowed fields.
func checkStrategyValue(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	switch token {
	case nil:
		return fmt.Errorf("null strategy value")
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			raw, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := raw.(string)
			if !ok || key == "" || strings.Trim(key, "abcdefghijklmnopqrstuvwxyz_") != "" {
				return fmt.Errorf("invalid strategy field %q", raw)
			}
			if seen[key] {
				return fmt.Errorf("duplicate strategy field %q", key)
			}
			seen[key] = true
			if err := checkStrategyValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
	case json.Delim('['):
		for dec.More() {
			if err := checkStrategyValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
	}
	return err
}

// ValidateStrategies parses and validates the full strategy document. It is
// exported for focused tests and for future strategy inspection commands.
func ValidateStrategies(raw []byte) (RetrievalStrategy, RouterFactorValues, []RetrievalStrategy, error) {
	if !utf8.Valid(raw) {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("invalid strategy UTF-8")
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if err := checkStrategyValue(check); err != nil {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("decode retrieval strategies: %w", err)
	}
	var doc strategyDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("decode retrieval strategies: %w", err)
	}
	if len(bytes.TrimSpace(raw[decoder.InputOffset():])) != 0 {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("trailing data after retrieval strategies")
	}
	factors, err := doc.RouterFactors.values()
	if err != nil {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, err
	}
	byName := make(map[string]RetrievalStrategy, len(doc.Strategies))
	for _, strategy := range doc.Strategies {
		if _, err := strategy.compile(factors.MaxFanoutWidth); err != nil {
			return RetrievalStrategy{}, RouterFactorValues{}, nil, err
		}
		if _, exists := byName[strategy.Name]; exists {
			return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("duplicate retrieval strategy %q", strategy.Name)
		}
		byName[strategy.Name] = strategy
	}
	activeName := doc.ActiveStrategy
	active, ok := byName[activeName]
	if !ok {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("active retrieval strategy %q is not defined", activeName)
	}
	strategies := make([]RetrievalStrategy, 0, len(byName))
	for _, strategy := range byName {
		strategies = append(strategies, strategy)
	}
	sort.Slice(strategies, func(i, j int) bool { return strategies[i].Name < strategies[j].Name })
	return active.clone(), factors, strategies, nil
}

//go:embed strategies.json
var embeddedStrategies []byte

var embeddedStrategy, embeddedFactors = func() (RetrievalStrategy, RouterFactorValues) {
	active, factors, _, err := ValidateStrategies(embeddedStrategies)
	if err != nil {
		panic(err)
	}
	return active, factors
}()

// LoadActiveStrategy loads the scenario-owned strategy record. An explicit
// path is supported for controlled experiments; normal operation uses the
// embedded, reviewable data file and has no working-directory dependency.
func LoadActiveStrategy() (RetrievalStrategy, RouterFactorValues, error) {
	active, factors, _, err := LoadStrategySnapshot()
	return active, factors, err
}

// LoadStrategySnapshot reads and validates the scenario-owned strategy data
// once, returning the active row, router factors and full catalog together.
func LoadStrategySnapshot() (RetrievalStrategy, RouterFactorValues, []RetrievalStrategy, error) {
	raw, err := readStrategyData()
	if err != nil {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("read retrieval strategy data: %w", err)
	}
	active, factors, strategies, err := ValidateStrategies(raw)
	if err != nil {
		return RetrievalStrategy{}, RouterFactorValues{}, nil, err
	}
	const envKey = "SEARCH_HUB_AUTO_EXTERNAL_THRESHOLD"
	if raw := strings.TrimSpace(os.Getenv(envKey)); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || validateRouterNumber("auto_external_threshold", value) != nil {
			return RetrievalStrategy{}, RouterFactorValues{}, nil, fmt.Errorf("%s must be a finite score between 0 and 1", envKey)
		}
		factors.AutoExternalThreshold = value
	}
	return active, factors, strategies, nil
}

// LoadStrategyCatalog returns every validated strategy row from the same data
// source as LoadActiveStrategy. Keeping this read beside the active-row loader
// prevents compare from silently evaluating a different document than runtime.
func LoadStrategyCatalog() ([]RetrievalStrategy, error) {
	_, _, strategies, err := LoadStrategySnapshot()
	return strategies, err
}

func readStrategyData() ([]byte, error) {
	if path := strings.TrimSpace(os.Getenv("SEARCH_HUB_RETRIEVAL_STRATEGY_PATH")); path != "" {
		return os.ReadFile(path)
	}
	return embeddedStrategies, nil
}

// StrategiesFromData returns all validated rows for inspection and benchmark
// tooling without exposing the mutable document representation.
func StrategiesFromData(raw []byte) ([]RetrievalStrategy, error) {
	_, _, strategies, err := ValidateStrategies(raw)
	return strategies, err
}
