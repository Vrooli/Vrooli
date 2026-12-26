package benchmarks

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	RoutePolicyGlobal         = "global"
	RoutePolicyContextExact   = "context-exact"
	RoutePolicyContextNearest = "context-nearest"
	RoutePolicyContextTree    = "context-tree"
	RoutePolicyContextLinUCB  = "context-linucb"
	RoutePolicyRules          = "rules"
	RoutePolicyOracle         = "oracle"
)

// RoutePolicyInfo describes a declared router policy vocabulary entry.
type RoutePolicyInfo struct {
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	Deployable  bool     `json:"deployable"`
	Description string   `json:"description"`
	Options     []Option `json:"options,omitempty"`
}

// RoutePolicies is the declared router policy vocabulary returned with the
// catalog so callers can evaluate policies without reading source.
func RoutePolicies() []RoutePolicyInfo {
	return []RoutePolicyInfo{
		{
			Kind: RoutePolicyGlobal, Status: StatusAvailable, Deployable: true,
			Description: "Choose the best eligible configuration for each benchmark from all training evidence, ignoring context.",
		},
		{
			Kind: RoutePolicyContextExact, Status: StatusAvailable, Deployable: true,
			Description: "Choose the best eligible configuration measured for the exact task context in training evidence, falling back to the global training winner when no exact context is seen.",
		},
		{
			Kind: RoutePolicyContextNearest, Status: StatusAvailable, Deployable: true,
			Description: "Choose the configuration with the best similarity-weighted metric across training tasks for the same benchmark, where similarity is the Jaccard overlap of context key=value pairs; falls back to the global training winner when no training task shares context evidence.",
		},
		{
			Kind: RoutePolicyContextTree, Status: StatusAvailable, Deployable: true,
			Description: "Learn a deterministic decision tree over context key=value splits from training tasks, choosing the configuration with the best mean normalized metric reward at each leaf (missing or ineligible measurements count as zero); falls back to the global training winner when no training task has eligible measurements.",
			Options: []Option{
				{Name: "max_depth", Description: "Maximum tree depth (0-8, default 3).", Default: "3"},
				{Name: "min_samples", Description: "Minimum tasks in a node before a split is considered (1-64, default 2).", Default: "2"},
			},
		},
		{
			Kind: RoutePolicyContextLinUCB, Status: StatusAvailable, Deployable: true,
			Description: "Fit a ridge linear contextual bandit (LinUCB) per configuration over binary context key=value features and choose the highest predicted normalized reward plus an exploration bonus; falls back to the global training winner when no training task has eligible measurements.",
			Options: []Option{
				{Name: "alpha", Description: "LinUCB exploration bonus weight (0-10, default 0.2).", Default: "0.2"},
				{Name: "ridge", Description: "Ridge regularization for each configuration model (default 1.0).", Default: "1.0"},
				{Name: "max_features", Description: "Maximum context key=value features (1-256, default 64).", Default: "64"},
			},
		},
		{
			Kind: RoutePolicyRules, Status: StatusAvailable, Deployable: true,
			Description: "Evaluate declared ordered rules: the first rule whose when key=value pairs all match the task context selects its config_key if that configuration is measured and eligible in training evidence; unmatched tasks fall back to the global training winner.",
			Options: []Option{
				{Name: "rules", Description: "Ordered [{when:{key:value,...}, config_key:\"<kind:hash>\"}] rules; config_key values come from measured recommendations."},
			},
		},
		{
			Kind: RoutePolicyOracle, Status: StatusAvailable, Deployable: false,
			Description: "Upper-bound baseline that selects the best eligible configuration measured on the held-out task itself (gap is zero by construction); not deployable because it sees held-out outcomes.",
		},
	}
}

func routePolicyInfo(kind string) (RoutePolicyInfo, bool) {
	for _, item := range RoutePolicies() {
		if item.Kind == kind {
			return item, true
		}
	}
	return RoutePolicyInfo{}, false
}

func routePolicyDeployable(kind string) bool {
	info, ok := routePolicyInfo(kind)
	return ok && info.Deployable
}

// RouteRule is one ordered rule in a declarative rules policy.
type RouteRule struct {
	When      map[string]string `json:"when"`
	ConfigKey string            `json:"config_key"`
}

// RoutePolicySpec selects a router policy implementation and its declared
// configuration. ID distinguishes multiple rules policies in one evaluation;
// it defaults to Kind.
type RoutePolicySpec struct {
	ID      string         `json:"id,omitempty"`
	Kind    string         `json:"kind"`
	Rules   []RouteRule    `json:"rules,omitempty"`
	Options map[string]any `json:"options,omitempty"`
}

func (p RoutePolicySpec) EffectiveID() string {
	if id := strings.TrimSpace(p.ID); id != "" {
		return id
	}
	return strings.TrimSpace(p.Kind)
}

// RouteEvaluationRequest declares a held-out router evaluation. Either
// task_set_id references a catalog task set, or holdout/train selectors are
// supplied inline. Policies default to the deployable comparison set plus the
// oracle upper bound.
type RouteEvaluationRequest struct {
	TaskSetID        string            `json:"task_set_id,omitempty"`
	Benchmarks       []string          `json:"benchmarks,omitempty"`
	Holdout          map[string]string `json:"holdout,omitempty"`
	Train            map[string]string `json:"train,omitempty"`
	StripContextKeys []string          `json:"strip_context_keys,omitempty"`
	Policies         []RoutePolicySpec `json:"policies,omitempty"`
	Constraints      RouteConstraints  `json:"constraints,omitempty"`
}

// RouteTaskEvaluation is one held-out task's router outcome. A task is one
// distinct (benchmark, context) pair observed in held-out experiments.
type RouteTaskEvaluation struct {
	TaskID             string                `json:"task_id"`
	BenchmarkID        string                `json:"benchmark_id"`
	Context            map[string]string     `json:"context,omitempty"`
	SelectionSource    string                `json:"selection_source,omitempty"`
	RuleIndex          *int                  `json:"rule_index,omitempty"`
	ChosenConfigKey    string                `json:"chosen_config_key,omitempty"`
	Chosen             *ControllerSpec       `json:"chosen_controller,omitempty"`
	Selected           *ConfigRecommendation `json:"selected,omitempty"`
	ChosenEligible     *bool                 `json:"chosen_eligible,omitempty"`
	BestKnown          *ConfigRecommendation `json:"best_known,omitempty"`
	BestKnownConfigKey string                `json:"best_known_config_key,omitempty"`
	MetricGap          *float64              `json:"metric_gap,omitempty"`
	RelativeGap        *float64              `json:"relative_gap,omitempty"`
	Optimal            bool                  `json:"optimal"`
	Reason             string                `json:"reason,omitempty"`
}

// RouteEvaluationSummary aggregates router performance on the held-out tasks.
// Gap metrics are computed over scored tasks (chosen configuration measured
// and eligible under the constraints, with an eligible best-known config).
type RouteEvaluationSummary struct {
	Tasks                int      `json:"tasks"`
	Routed               int      `json:"routed"`
	Covered              int      `json:"covered"`
	Uncovered            int      `json:"uncovered"`
	Unrouted             int      `json:"unrouted"`
	Scored               int      `json:"scored"`
	OptimalSelections    int      `json:"optimal_selections"`
	OptimalRate          *float64 `json:"optimal_rate,omitempty"`
	CoverageRate         *float64 `json:"coverage_rate,omitempty"`
	ConstraintViolations int      `json:"constraint_violations"`
	MeanMetricGap        *float64 `json:"mean_metric_gap,omitempty"`
	MeanRelativeGap      *float64 `json:"mean_relative_gap,omitempty"`
	MaxRelativeGap       *float64 `json:"max_relative_gap,omitempty"`
}

// RoutePolicyEvaluation is one policy's scored held-out task set.
type RoutePolicyEvaluation struct {
	Policy     RoutePolicySpec         `json:"policy"`
	PolicyID   string                  `json:"policy_id"`
	Deployable bool                    `json:"deployable"`
	Summary    RouteEvaluationSummary  `json:"summary"`
	Models     map[string]*RouterModel `json:"models,omitempty"`
	Tasks      []RouteTaskEvaluation   `json:"tasks"`
}

// RouteEvaluation is the durable result of evaluating declared router policies
// against held-out evidence. Held-out experiments never enter training.
type RouteEvaluation struct {
	ID                  string                  `json:"id"`
	TaskSetID           string                  `json:"task_set_id,omitempty"`
	Source              string                  `json:"source"`
	Benchmarks          []string                `json:"benchmarks,omitempty"`
	Holdout             map[string]string       `json:"holdout"`
	Train               map[string]string       `json:"train,omitempty"`
	StripContextKeys    []string                `json:"strip_context_keys,omitempty"`
	Constraints         RouteConstraints        `json:"constraints,omitempty"`
	TrainingExperiments int                     `json:"training_experiments"`
	HoldoutExperiments  int                     `json:"holdout_experiments"`
	Tasks               int                     `json:"tasks"`
	Policies            []RoutePolicyEvaluation `json:"policies"`
	EvaluatedAt         time.Time               `json:"evaluated_at"`
}

type routeEvalScope struct {
	taskSetID   string
	source      string
	benchmarks  []string
	holdout     map[string]string
	train       map[string]string
	stripKeys   []string
	constraints RouteConstraints
	policies    []RoutePolicySpec
}

func normalizeStripContextKeys(keys []string) ([]string, error) {
	if len(keys) > maxContextEntries {
		return nil, fmt.Errorf("strip_context_keys has %d entries; the bound is %d", len(keys), maxContextEntries)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(keys))
	for _, raw := range keys {
		key := strings.TrimSpace(raw)
		if key == "" {
			return nil, fmt.Errorf("strip_context_keys entries must not be empty")
		}
		if len(key) > maxContextKey {
			return nil, fmt.Errorf("strip_context_keys entry %q exceeds %d bytes", key, maxContextKey)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	sort.Strings(out)
	return out, nil
}

func defaultRoutePolicies() []RoutePolicySpec {
	return []RoutePolicySpec{
		{Kind: RoutePolicyGlobal},
		{Kind: RoutePolicyContextExact},
		{Kind: RoutePolicyContextNearest},
		{Kind: RoutePolicyContextTree},
		{Kind: RoutePolicyContextLinUCB},
		{Kind: RoutePolicyOracle},
	}
}

func normalizeRoutePolicySpec(spec RoutePolicySpec) (RoutePolicySpec, error) {
	spec.ID = strings.TrimSpace(spec.ID)
	spec.Kind = strings.TrimSpace(spec.Kind)
	if spec.Kind == "" {
		return spec, fmt.Errorf("route policy kind is required")
	}
	if _, ok := routePolicyInfo(spec.Kind); !ok {
		return spec, fmt.Errorf("unknown route policy kind %q", spec.Kind)
	}
	if spec.ID == "" {
		spec.ID = spec.Kind
	}
	if spec.Kind == RoutePolicyRules {
		if len(spec.Rules) == 0 {
			return spec, fmt.Errorf("route policy %q requires at least one rule", spec.ID)
		}
		rules := make([]RouteRule, 0, len(spec.Rules))
		for index, rule := range spec.Rules {
			when, err := normalizeContextMap(rule.When)
			if err != nil {
				return spec, fmt.Errorf("route policy %q rule %d when: %w", spec.ID, index, err)
			}
			if len(when) == 0 {
				return spec, fmt.Errorf("route policy %q rule %d requires a non-empty when map", spec.ID, index)
			}
			configKey := strings.TrimSpace(rule.ConfigKey)
			if configKey == "" {
				return spec, fmt.Errorf("route policy %q rule %d requires config_key", spec.ID, index)
			}
			rules = append(rules, RouteRule{When: when, ConfigKey: configKey})
		}
		spec.Rules = rules
	} else if len(spec.Rules) > 0 {
		return spec, fmt.Errorf("route policy %q of kind %s must not declare rules", spec.ID, spec.Kind)
	}
	options, err := normalizeRoutePolicyOptions(spec.Kind, spec.Options)
	if err != nil {
		return spec, fmt.Errorf("route policy %q: %w", spec.ID, err)
	}
	spec.Options = options
	return spec, nil
}

func normalizeBenchmarkList(catalog Catalog, ids []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, fmt.Errorf("benchmark id must not be empty")
		}
		if _, ok := catalog.Benchmark(id); !ok {
			return nil, fmt.Errorf("unknown benchmark %q", id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func resolveRouteEvaluationScope(catalog Catalog, request RouteEvaluationRequest) (routeEvalScope, error) {
	scope := routeEvalScope{
		taskSetID: strings.TrimSpace(request.TaskSetID),
		source:    "inline",
	}
	requested, err := normalizeBenchmarkList(catalog, request.Benchmarks)
	if err != nil {
		return scope, err
	}
	if scope.taskSetID != "" {
		if len(request.Holdout) > 0 || len(request.Train) > 0 || len(request.StripContextKeys) > 0 {
			return scope, fmt.Errorf("task_set_id cannot be combined with inline holdout, train or strip_context_keys fields")
		}
		taskSet, ok := catalog.TaskSet(scope.taskSetID)
		if !ok {
			return scope, fmt.Errorf("unknown task set %q", scope.taskSetID)
		}
		scope.source = "catalog"
		scope.holdout, err = normalizeContextMap(taskSet.Holdout)
		if err != nil {
			return scope, fmt.Errorf("task set %q holdout selector: %w", scope.taskSetID, err)
		}
		scope.train, err = normalizeContextMap(taskSet.Train)
		if err != nil {
			return scope, fmt.Errorf("task set %q train selector: %w", scope.taskSetID, err)
		}
		scope.stripKeys, err = normalizeStripContextKeys(taskSet.StripContextKeys)
		if err != nil {
			return scope, fmt.Errorf("task set %q strip_context_keys: %w", scope.taskSetID, err)
		}
		declared, err := normalizeBenchmarkList(catalog, taskSet.Benchmarks)
		if err != nil {
			return scope, fmt.Errorf("task set %q: %w", scope.taskSetID, err)
		}
		if len(requested) > 0 && len(declared) > 0 {
			allowed := stringSet(declared)
			for _, id := range requested {
				if !allowed[id] {
					return scope, fmt.Errorf("benchmark %q is not part of task set %q", id, scope.taskSetID)
				}
			}
			scope.benchmarks = requested
		} else if len(requested) > 0 {
			scope.benchmarks = requested
		} else {
			scope.benchmarks = declared
		}
	} else {
		if len(request.Holdout) == 0 {
			return scope, fmt.Errorf("task_set_id or a holdout context selector is required")
		}
		scope.holdout, err = normalizeContextMap(request.Holdout)
		if err != nil {
			return scope, fmt.Errorf("holdout selector: %w", err)
		}
		scope.train, err = normalizeContextMap(request.Train)
		if err != nil {
			return scope, fmt.Errorf("train selector: %w", err)
		}
		scope.stripKeys, err = normalizeStripContextKeys(request.StripContextKeys)
		if err != nil {
			return scope, fmt.Errorf("strip_context_keys: %w", err)
		}
		scope.benchmarks = requested
	}
	if len(scope.holdout) == 0 {
		return scope, fmt.Errorf("holdout selector must not be empty")
	}
	for key, value := range scope.train {
		if scope.holdout[key] == value {
			return scope, fmt.Errorf("train and holdout selectors overlap at %s=%s", key, value)
		}
	}
	if err := ValidateRouteConstraints(request.Constraints); err != nil {
		return scope, err
	}
	if len(request.Constraints.Context) > 0 {
		return scope, fmt.Errorf("route evaluation constraints must not include context; use holdout/train selectors")
	}
	scope.constraints = request.Constraints
	scope.constraints.Context = nil
	policies := request.Policies
	if len(policies) == 0 {
		policies = defaultRoutePolicies()
	}
	seenPolicy := map[string]bool{}
	scope.policies = make([]RoutePolicySpec, 0, len(policies))
	for _, raw := range policies {
		policy, err := normalizeRoutePolicySpec(raw)
		if err != nil {
			return scope, err
		}
		id := policy.EffectiveID()
		if seenPolicy[id] {
			return scope, fmt.Errorf("route policy id %q is repeated", id)
		}
		seenPolicy[id] = true
		scope.policies = append(scope.policies, policy)
	}
	return scope, nil
}

type routeEvalTask struct {
	ID             string
	BenchmarkID    string
	Context        map[string]string
	Sig            string
	Recommendation Recommendation
}

type routeTrainingTask struct {
	Context        map[string]string
	Recommendation Recommendation
}

type routeTrainingEvidence struct {
	Global map[string]Recommendation
	Tasks  map[string]map[string]routeTrainingTask
}

type routeTrainingScope struct {
	train     map[string]string
	holdout   map[string]string
	stripKeys []string
}

// buildRouteTrainingEvidence fits router evidence on experiments that match
// the optional train selector and never match the holdout selector. The same
// builder serves held-out evaluation and runtime policy routing so the two
// paths cannot drift in isolation rules.
func buildRouteTrainingEvidence(catalog Catalog, experiments []Experiment, needed map[string]bool, scope routeTrainingScope) (*routeTrainingEvidence, int, error) {
	trainingExperiments := []Experiment{}
	trainingSeen := map[string]bool{}
	for _, exp := range experiments {
		if len(scope.holdout) > 0 && experimentMatchesContext(exp, scope.holdout) {
			continue
		}
		if len(scope.train) > 0 && !experimentMatchesContext(exp, scope.train) {
			continue
		}
		contributes := false
		for _, arm := range exp.Arms {
			if needed[arm.BenchmarkID] {
				contributes = true
				break
			}
		}
		if !contributes || trainingSeen[exp.ID] {
			continue
		}
		trainingSeen[exp.ID] = true
		trainingExperiments = append(trainingExperiments, exp)
	}
	if len(trainingExperiments) == 0 {
		return nil, 0, fmt.Errorf("no training experiments match train selector %s after excluding held-out evidence", formatContext(scope.train))
	}
	training := &routeTrainingEvidence{
		Global: computeRecommendationsForContext(catalog, trainingExperiments, nil),
		Tasks:  map[string]map[string]routeTrainingTask{},
	}
	trainGroups := map[string][]Experiment{}
	trainContexts := map[string]map[string]string{}
	trainKeys := []string{}
	for _, exp := range trainingExperiments {
		context := routeExperimentContext(exp, scope.stripKeys)
		signature := routeTaskSignature(context)
		seenBenchmark := map[string]bool{}
		for _, arm := range exp.Arms {
			if !needed[arm.BenchmarkID] || seenBenchmark[arm.BenchmarkID] {
				continue
			}
			seenBenchmark[arm.BenchmarkID] = true
			key := arm.BenchmarkID + "\x00" + signature
			if _, exists := trainGroups[key]; !exists {
				trainKeys = append(trainKeys, key)
				trainContexts[key] = context
			}
			trainGroups[key] = append(trainGroups[key], exp)
		}
	}
	sort.Strings(trainKeys)
	for _, key := range trainKeys {
		separator := strings.IndexByte(key, 0)
		if separator < 0 {
			continue
		}
		benchmarkID, signature := key[:separator], key[separator+1:]
		recs := computeRecommendationsForContext(catalog, trainGroups[key], nil)
		rec, ok := recs[benchmarkID]
		if !ok || len(rec.Ranked) == 0 {
			continue
		}
		if training.Tasks[benchmarkID] == nil {
			training.Tasks[benchmarkID] = map[string]routeTrainingTask{}
		}
		training.Tasks[benchmarkID][signature] = routeTrainingTask{
			Context: copyStringMap(trainContexts[key]), Recommendation: rec,
		}
	}
	return training, len(trainingExperiments), nil
}

type routeSelection struct {
	ConfigKey  string
	Controller ControllerSpec
	Source     string
	RuleIndex  *int
	Reason     string
}

func routeExperimentContext(exp Experiment, stripKeys []string) map[string]string {
	context := exp.Context
	if len(context) == 0 {
		context = exp.Request.Context
	}
	normalized, err := normalizeContextMap(context)
	if err != nil {
		normalized = copyStringMap(context)
	}
	if len(stripKeys) == 0 || len(normalized) == 0 {
		return normalized
	}
	for _, key := range stripKeys {
		delete(normalized, key)
	}
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

func routeTaskSignature(context map[string]string) string {
	if sig := formatContext(context); sig != "" {
		return sig
	}
	return "*"
}

func contextMatches(context, selector map[string]string) bool {
	for key, want := range selector {
		if got, ok := context[key]; !ok || got != want {
			return false
		}
	}
	return true
}

func routeContextSimilarity(left, right map[string]string) float64 {
	union := map[string]bool{}
	for key, value := range left {
		union[key+"="+value] = true
	}
	for key, value := range right {
		union[key+"="+value] = true
	}
	if len(union) == 0 {
		return 1
	}
	matches := 0
	for key, value := range left {
		if other, ok := right[key]; ok && other == value {
			matches++
		}
	}
	return float64(matches) / float64(len(union))
}

func bestEligibleRecommendation(rec Recommendation, constraints RouteConstraints) (ConfigRecommendation, bool) {
	for _, entry := range rec.Ranked {
		if entry.MetricMedian == nil {
			continue
		}
		if len(routeRejectionReasons(entry, constraints)) == 0 {
			return entry, true
		}
	}
	return ConfigRecommendation{}, false
}

func findRecommendationEntry(rec Recommendation, configKey string) (ConfigRecommendation, bool) {
	for _, entry := range rec.Ranked {
		if entry.ConfigKey == configKey {
			return entry, true
		}
	}
	return ConfigRecommendation{}, false
}

func findTrainingConfig(training *routeTrainingEvidence, benchmarkID, configKey string) (ConfigRecommendation, bool) {
	if rec, ok := training.Global[benchmarkID]; ok {
		if entry, found := findRecommendationEntry(rec, configKey); found {
			return entry, true
		}
	}
	tasks := training.Tasks[benchmarkID]
	signatures := make([]string, 0, len(tasks))
	for signature := range tasks {
		signatures = append(signatures, signature)
	}
	sort.Strings(signatures)
	for _, signature := range signatures {
		if entry, found := findRecommendationEntry(tasks[signature].Recommendation, configKey); found {
			return entry, true
		}
	}
	return ConfigRecommendation{}, false
}

func selectGlobalRoute(task routeEvalTask, training *routeTrainingEvidence, constraints RouteConstraints, source string) routeSelection {
	rec, ok := training.Global[task.BenchmarkID]
	if !ok {
		return routeSelection{Reason: "no training evidence for benchmark " + task.BenchmarkID}
	}
	entry, ok := bestEligibleRecommendation(rec, constraints)
	if !ok {
		return routeSelection{Reason: "no training configuration satisfies the constraints for benchmark " + task.BenchmarkID}
	}
	return routeSelection{ConfigKey: entry.ConfigKey, Controller: entry.Controller, Source: source}
}

func selectNearestRoute(task routeEvalTask, training *routeTrainingEvidence, constraints RouteConstraints) routeSelection {
	tasks := training.Tasks[task.BenchmarkID]
	if len(tasks) == 0 {
		return selectGlobalRoute(task, training, constraints, "global-fallback")
	}
	type aggregate struct {
		controller ControllerSpec
		weighted   float64
		weight     float64
		trials     int
	}
	aggregates := map[string]*aggregate{}
	signatures := make([]string, 0, len(tasks))
	for signature := range tasks {
		signatures = append(signatures, signature)
	}
	sort.Strings(signatures)
	for _, signature := range signatures {
		trainTask := tasks[signature]
		similarity := routeContextSimilarity(task.Context, trainTask.Context)
		if similarity <= 0 {
			continue
		}
		for _, entry := range trainTask.Recommendation.Ranked {
			if entry.MetricMedian == nil || len(routeRejectionReasons(entry, constraints)) > 0 {
				continue
			}
			item := aggregates[entry.ConfigKey]
			if item == nil {
				item = &aggregate{controller: entry.Controller}
				aggregates[entry.ConfigKey] = item
			}
			item.weighted += *entry.MetricMedian * similarity
			item.weight += similarity
			item.trials += entry.Trials
		}
	}
	if len(aggregates) == 0 {
		return selectGlobalRoute(task, training, constraints, "global-fallback")
	}
	direction := task.Recommendation.Metric.Direction
	keys := make([]string, 0, len(aggregates))
	for key := range aggregates {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	bestKey := ""
	var bestAverage float64
	var best *aggregate
	for _, key := range keys {
		item := aggregates[key]
		average := item.weighted / item.weight
		if best == nil {
			bestKey, bestAverage, best = key, average, item
			continue
		}
		if math.Abs(average-bestAverage) > 1e-12 {
			if better(average, bestAverage, direction) {
				bestKey, bestAverage, best = key, average, item
			}
			continue
		}
		if item.weight != best.weight {
			if item.weight > best.weight {
				bestKey, bestAverage, best = key, average, item
			}
			continue
		}
		if item.trials != best.trials {
			if item.trials > best.trials {
				bestKey, bestAverage, best = key, average, item
			}
			continue
		}
		if key < bestKey {
			bestKey, bestAverage, best = key, average, item
		}
	}
	return routeSelection{ConfigKey: bestKey, Controller: best.controller, Source: "context-nearest"}
}

type routePolicySelector struct {
	policy      RoutePolicySpec
	training    *routeTrainingEvidence
	constraints RouteConstraints
	learned     map[string]*learnedRouter
	models      map[string]*RouterModel
}

func newRoutePolicySelector(policy RoutePolicySpec, training *routeTrainingEvidence, constraints RouteConstraints) *routePolicySelector {
	selector := &routePolicySelector{
		policy: policy, training: training, constraints: constraints,
	}
	if routePolicyLearned(policy.Kind) {
		selector.learned = map[string]*learnedRouter{}
		selector.models = map[string]*RouterModel{}
	}
	return selector
}

func (s *routePolicySelector) selectForTask(task routeEvalTask) routeSelection {
	if !routePolicyLearned(s.policy.Kind) {
		return selectRoutePolicy(s.policy, task, s.training, s.constraints)
	}
	fitted, prepared := s.learned[task.BenchmarkID]
	if !prepared {
		var model *RouterModel
		fitted, model = fitLearnedRouter(s.policy, task.BenchmarkID, task.Recommendation.Metric.Direction, s.training, s.constraints)
		s.learned[task.BenchmarkID] = fitted
		if model != nil {
			s.models[task.BenchmarkID] = model
		}
	}
	if fitted == nil {
		return selectGlobalRoute(task, s.training, s.constraints, "global-fallback")
	}
	configKey, controller, ok := fitted.selectConfig(task.Context)
	if !ok {
		return selectGlobalRoute(task, s.training, s.constraints, "global-fallback")
	}
	return routeSelection{ConfigKey: configKey, Controller: controller, Source: s.policy.Kind}
}

func selectRoutePolicy(policy RoutePolicySpec, task routeEvalTask, training *routeTrainingEvidence, constraints RouteConstraints) routeSelection {
	switch policy.Kind {
	case RoutePolicyGlobal:
		return selectGlobalRoute(task, training, constraints, "global")
	case RoutePolicyContextExact:
		if taskEvidence, ok := training.Tasks[task.BenchmarkID][task.Sig]; ok {
			if entry, eligible := bestEligibleRecommendation(taskEvidence.Recommendation, constraints); eligible {
				return routeSelection{ConfigKey: entry.ConfigKey, Controller: entry.Controller, Source: "context-exact"}
			}
		}
		return selectGlobalRoute(task, training, constraints, "global-fallback")
	case RoutePolicyContextNearest:
		return selectNearestRoute(task, training, constraints)
	case RoutePolicyRules:
		for index, rule := range policy.Rules {
			if !contextMatches(task.Context, rule.When) {
				continue
			}
			entry, ok := findTrainingConfig(training, task.BenchmarkID, rule.ConfigKey)
			if !ok {
				return routeSelection{Reason: fmt.Sprintf("rule %d matched but config %s is not measured in training evidence for benchmark %s", index, rule.ConfigKey, task.BenchmarkID)}
			}
			if reasons := routeRejectionReasons(entry, constraints); len(reasons) > 0 {
				return routeSelection{Reason: fmt.Sprintf("rule %d config %s is ineligible in training evidence: %s", index, rule.ConfigKey, strings.Join(reasons, "; "))}
			}
			ruleIndex := index
			return routeSelection{ConfigKey: entry.ConfigKey, Controller: entry.Controller, Source: "rules", RuleIndex: &ruleIndex}
		}
		return selectGlobalRoute(task, training, constraints, "rules-fallback")
	case RoutePolicyOracle:
		best, ok := bestEligibleRecommendation(task.Recommendation, constraints)
		if !ok {
			return routeSelection{Reason: "no eligible configuration satisfies the constraints on this held-out task"}
		}
		return routeSelection{ConfigKey: best.ConfigKey, Controller: best.Controller, Source: "oracle"}
	default:
		return routeSelection{Reason: "unknown route policy kind " + policy.Kind}
	}
}

func routeMetricGap(selected, best float64, direction string) (float64, *float64) {
	var gap float64
	if direction == DirectionLower {
		gap = selected - best
	} else {
		gap = best - selected
	}
	if gap < 0 {
		gap = 0
	}
	denominator := math.Abs(best)
	if denominator > 1e-12 {
		relative := gap / denominator
		return gap, &relative
	}
	if gap == 0 {
		relative := 0.0
		return gap, &relative
	}
	return gap, nil
}

func summarizeRouteEvaluation(tasks []RouteTaskEvaluation) RouteEvaluationSummary {
	summary := RouteEvaluationSummary{Tasks: len(tasks)}
	var gapSum, relativeSum, maxRelative float64
	var gapCount, relativeCount int
	for _, task := range tasks {
		if task.Chosen == nil {
			summary.Unrouted++
		} else {
			summary.Routed++
			if task.Selected == nil {
				summary.Uncovered++
			} else {
				summary.Covered++
			}
		}
		if task.ChosenEligible != nil && !*task.ChosenEligible {
			summary.ConstraintViolations++
		}
		if task.MetricGap != nil {
			summary.Scored++
			gapSum += *task.MetricGap
			gapCount++
		}
		if task.RelativeGap != nil {
			relativeSum += *task.RelativeGap
			relativeCount++
			if *task.RelativeGap > maxRelative {
				maxRelative = *task.RelativeGap
			}
		}
		if task.Optimal {
			summary.OptimalSelections++
		}
	}
	if gapCount > 0 {
		mean := gapSum / float64(gapCount)
		summary.MeanMetricGap = &mean
	}
	if relativeCount > 0 {
		mean := relativeSum / float64(relativeCount)
		summary.MeanRelativeGap = &mean
		summary.MaxRelativeGap = &maxRelative
	}
	if summary.Tasks > 0 {
		optimalRate := float64(summary.OptimalSelections) / float64(summary.Tasks)
		coverageRate := float64(summary.Covered) / float64(summary.Tasks)
		summary.OptimalRate = &optimalRate
		summary.CoverageRate = &coverageRate
	}
	return summary
}

// EvaluateRoutes computes held-out router-gap evaluation over stored
// experiment snapshots. It is pure: the service assigns the id, timestamps and
// persistence. Held-out experiments are always excluded from training.
func EvaluateRoutes(catalog Catalog, experiments []Experiment, request RouteEvaluationRequest) (RouteEvaluation, error) {
	scope, err := resolveRouteEvaluationScope(catalog, request)
	if err != nil {
		return RouteEvaluation{}, err
	}
	evaluation := RouteEvaluation{
		TaskSetID: scope.taskSetID, Source: scope.source,
		Benchmarks: append([]string(nil), scope.benchmarks...),
		Holdout:    copyStringMap(scope.holdout), Train: copyStringMap(scope.train),
		StripContextKeys: append([]string(nil), scope.stripKeys...),
		Constraints:      scope.constraints,
	}
	allowed := stringSet(scope.benchmarks)

	type holdoutTaskGroup struct {
		benchmarkID string
		context     map[string]string
		signature   string
		experiments []Experiment
		seen        map[string]bool
	}
	groups := map[string]*holdoutTaskGroup{}
	keys := []string{}
	holdoutExperiments := map[string]bool{}
	for _, exp := range experiments {
		if !experimentMatchesContext(exp, scope.holdout) {
			continue
		}
		context := routeExperimentContext(exp, scope.stripKeys)
		signature := routeTaskSignature(context)
		for _, arm := range exp.Arms {
			if _, ok := catalog.Benchmark(arm.BenchmarkID); !ok {
				continue
			}
			if len(allowed) > 0 && !allowed[arm.BenchmarkID] {
				continue
			}
			key := arm.BenchmarkID + "\x00" + signature
			group := groups[key]
			if group == nil {
				group = &holdoutTaskGroup{
					benchmarkID: arm.BenchmarkID, context: context,
					signature: signature, seen: map[string]bool{},
				}
				groups[key] = group
				keys = append(keys, key)
			}
			if !group.seen[exp.ID] {
				group.seen[exp.ID] = true
				group.experiments = append(group.experiments, exp)
			}
			holdoutExperiments[exp.ID] = true
		}
	}
	sort.Strings(keys)
	tasks := make([]routeEvalTask, 0, len(keys))
	needed := map[string]bool{}
	for _, key := range keys {
		group := groups[key]
		recs := computeRecommendationsForContext(catalog, group.experiments, nil)
		rec, ok := recs[group.benchmarkID]
		if !ok || len(rec.Ranked) == 0 {
			continue
		}
		item, _ := catalog.Benchmark(group.benchmarkID)
		if scope.constraints.RequireTarget && item.Metric.Target == nil {
			return RouteEvaluation{}, fmt.Errorf("benchmark %q has no declared target; require_target cannot be satisfied", group.benchmarkID)
		}
		tasks = append(tasks, routeEvalTask{
			ID:          group.benchmarkID + "@" + group.signature,
			BenchmarkID: group.benchmarkID, Context: copyStringMap(group.context),
			Sig: group.signature, Recommendation: rec,
		})
		needed[group.benchmarkID] = true
	}
	if len(tasks) == 0 {
		return RouteEvaluation{}, fmt.Errorf("no held-out experiments with valid measurements match holdout selector %s", formatContext(scope.holdout))
	}

	training, trainingCount, err := buildRouteTrainingEvidence(catalog, experiments, needed, routeTrainingScope{
		train: scope.train, holdout: scope.holdout, stripKeys: scope.stripKeys,
	})
	if err != nil {
		return RouteEvaluation{}, err
	}

	evaluation.TrainingExperiments = trainingCount
	evaluation.HoldoutExperiments = len(holdoutExperiments)
	evaluation.Tasks = len(tasks)
	evaluation.Policies = make([]RoutePolicyEvaluation, 0, len(scope.policies))
	for _, policy := range scope.policies {
		selector := newRoutePolicySelector(policy, training, scope.constraints)
		policyEval := RoutePolicyEvaluation{
			Policy: policy, PolicyID: policy.EffectiveID(),
			Deployable: routePolicyDeployable(policy.Kind),
			Tasks:      make([]RouteTaskEvaluation, 0, len(tasks)),
		}
		for _, task := range tasks {
			result := RouteTaskEvaluation{
				TaskID: task.ID, BenchmarkID: task.BenchmarkID,
				Context: copyStringMap(task.Context),
			}
			if best, ok := bestEligibleRecommendation(task.Recommendation, scope.constraints); ok {
				bestCopy := best
				result.BestKnown = &bestCopy
				result.BestKnownConfigKey = best.ConfigKey
			}
			selection := selector.selectForTask(task)
			if selection.ConfigKey == "" {
				result.Reason = selection.Reason
				result.SelectionSource = selection.Source
				policyEval.Tasks = append(policyEval.Tasks, result)
				continue
			}
			selected, measured := findRecommendationEntry(task.Recommendation, selection.ConfigKey)
			controllerCopy := selection.Controller
			result.ChosenConfigKey = selection.ConfigKey
			result.Chosen = &controllerCopy
			result.SelectionSource = selection.Source
			result.RuleIndex = selection.RuleIndex
			if !measured || selected.MetricMedian == nil {
				result.Reason = "selected configuration was not measured on this held-out task"
				policyEval.Tasks = append(policyEval.Tasks, result)
				continue
			}
			selectedCopy := selected
			result.Selected = &selectedCopy
			reasons := routeRejectionReasons(selected, scope.constraints)
			eligible := len(reasons) == 0
			result.ChosenEligible = &eligible
			if !eligible {
				result.Reason = "selected configuration violates held-out constraints: " + strings.Join(reasons, "; ")
				policyEval.Tasks = append(policyEval.Tasks, result)
				continue
			}
			if result.BestKnown != nil && result.BestKnown.MetricMedian != nil {
				gap, relative := routeMetricGap(*selected.MetricMedian, *result.BestKnown.MetricMedian, task.Recommendation.Metric.Direction)
				result.MetricGap = &gap
				result.RelativeGap = relative
				if gap <= 1e-9 {
					result.Optimal = true
				}
			}
			policyEval.Tasks = append(policyEval.Tasks, result)
		}
		policyEval.Summary = summarizeRouteEvaluation(policyEval.Tasks)
		if len(selector.models) > 0 {
			policyEval.Models = selector.models
		}
		evaluation.Policies = append(evaluation.Policies, policyEval)
	}
	return evaluation, nil
}
