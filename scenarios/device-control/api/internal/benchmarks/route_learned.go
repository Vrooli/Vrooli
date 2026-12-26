package benchmarks

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const maxLearnedRouterCandidates = 32

// RouterModel is the inspectable summary of a learned router fitted from
// training evidence. Tree policies include the full tree; contextual-bandit
// policies report their feature and hyperparameter summary.
type RouterModel struct {
	Kind        string          `json:"kind"`
	BenchmarkID string          `json:"benchmark_id,omitempty"`
	Samples     int             `json:"samples"`
	Candidates  int             `json:"candidates"`
	Objective   string          `json:"objective"`
	Parameters  map[string]any  `json:"parameters,omitempty"`
	Depth       *int            `json:"depth,omitempty"`
	Tree        *RouterTreeNode `json:"tree,omitempty"`
}

// RouterTreeNode is one node of a learned context decision tree. Leaves carry
// the selected configuration and its training reward score.
type RouterTreeNode struct {
	Samples    int             `json:"samples"`
	ConfigKey  string          `json:"config_key,omitempty"`
	Controller *ControllerSpec `json:"controller,omitempty"`
	Score      float64         `json:"score,omitempty"`
	Split      *RouterSplit    `json:"split,omitempty"`
	Left       *RouterTreeNode `json:"left,omitempty"`
	Right      *RouterTreeNode `json:"right,omitempty"`
}

// RouterSplit tests one context key/value equality; matching contexts follow
// Left and all others follow Right.
type RouterSplit struct {
	Key         string  `json:"key"`
	Value       string  `json:"value"`
	Improvement float64 `json:"improvement"`
}

type learnedTrainingData struct {
	benchmarkID string
	direction   string
	signatures  []string
	contexts    map[string]map[string]string
	rewards     map[string]map[string]float64
	candidates  []string
	controllers map[string]ControllerSpec
}

func numericRouterOption(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	default:
		return 0, false
	}
}

func routerIntOption(options map[string]any, name string, fallback, min, max int) (int, error) {
	raw, exists := options[name]
	if !exists {
		return fallback, nil
	}
	number, ok := numericRouterOption(raw)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number {
		return 0, fmt.Errorf("policy option %s must be an integer", name)
	}
	value := int(number)
	if value < min || value > max {
		return 0, fmt.Errorf("policy option %s must be between %d and %d", name, min, max)
	}
	return value, nil
}

func routerFloatOption(options map[string]any, name string, fallback, min, max float64) (float64, error) {
	raw, exists := options[name]
	if !exists {
		return fallback, nil
	}
	number, ok := numericRouterOption(raw)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("policy option %s must be a finite number", name)
	}
	if number < min || number > max {
		return 0, fmt.Errorf("policy option %s must be between %g and %g", name, min, max)
	}
	return number, nil
}

func normalizeRoutePolicyOptions(kind string, options map[string]any) (map[string]any, error) {
	if len(options) == 0 {
		switch kind {
		case RoutePolicyContextTree:
			return map[string]any{"max_depth": 3, "min_samples": 2}, nil
		case RoutePolicyContextLinUCB:
			return map[string]any{"alpha": 0.2, "ridge": 1.0, "max_features": 64}, nil
		default:
			return nil, nil
		}
	}
	for rawKey := range options {
		if strings.TrimSpace(rawKey) == "" {
			return nil, fmt.Errorf("route policy option keys must not be empty")
		}
		if strings.TrimSpace(rawKey) != rawKey {
			return nil, fmt.Errorf("route policy option key %q must not have surrounding whitespace", rawKey)
		}
	}
	normalized := map[string]any{}
	allowed := map[string]bool{}
	switch kind {
	case RoutePolicyContextTree:
		allowed["max_depth"], allowed["min_samples"] = true, true
		maxDepth, err := routerIntOption(options, "max_depth", 3, 0, 8)
		if err != nil {
			return nil, err
		}
		minSamples, err := routerIntOption(options, "min_samples", 2, 1, 64)
		if err != nil {
			return nil, err
		}
		normalized["max_depth"], normalized["min_samples"] = maxDepth, minSamples
	case RoutePolicyContextLinUCB:
		allowed["alpha"], allowed["ridge"], allowed["max_features"] = true, true, true
		alpha, err := routerFloatOption(options, "alpha", 0.2, 0, 10)
		if err != nil {
			return nil, err
		}
		ridge, err := routerFloatOption(options, "ridge", 1.0, 1e-6, 1000)
		if err != nil {
			return nil, err
		}
		maxFeatures, err := routerIntOption(options, "max_features", 64, 1, 256)
		if err != nil {
			return nil, err
		}
		normalized["alpha"], normalized["ridge"], normalized["max_features"] = alpha, ridge, maxFeatures
	default:
		return nil, fmt.Errorf("route policy kind %s does not accept options", kind)
	}
	for rawKey := range options {
		key := strings.TrimSpace(rawKey)
		if !allowed[key] {
			return nil, fmt.Errorf("route policy kind %s has unknown option %q", kind, rawKey)
		}
	}
	return normalized, nil
}

func learnedTreeParameters(spec RoutePolicySpec) (maxDepth, minSamples int, err error) {
	maxDepth, err = routerIntOption(spec.Options, "max_depth", 3, 0, 8)
	if err != nil {
		return 0, 0, err
	}
	minSamples, err = routerIntOption(spec.Options, "min_samples", 2, 1, 64)
	return maxDepth, minSamples, err
}

func learnedBanditParameters(spec RoutePolicySpec) (alpha, ridge float64, maxFeatures int, err error) {
	alpha, err = routerFloatOption(spec.Options, "alpha", 0.2, 0, 10)
	if err != nil {
		return 0, 0, 0, err
	}
	ridge, err = routerFloatOption(spec.Options, "ridge", 1.0, 1e-6, 1000)
	if err != nil {
		return 0, 0, 0, err
	}
	maxFeatures, err = routerIntOption(spec.Options, "max_features", 64, 1, 256)
	return alpha, ridge, maxFeatures, err
}

// buildLearnedTrainingData turns per-task training recommendations into a
// full task x configuration reward matrix. Reward is 1 for the best eligible
// measured configuration on a task and 0 for the worst (or missing/ineligible)
// configuration, normalized by the benchmark metric direction so a learned
// router optimizes a comparable target across contexts.
func buildLearnedTrainingData(benchmarkID string, direction string, tasks map[string]routeTrainingTask, constraints RouteConstraints) *learnedTrainingData {
	if len(tasks) == 0 {
		return nil
	}
	signatures := make([]string, 0, len(tasks))
	for signature := range tasks {
		signatures = append(signatures, signature)
	}
	sort.Strings(signatures)
	data := &learnedTrainingData{
		benchmarkID: benchmarkID, direction: direction,
		contexts: map[string]map[string]string{}, rewards: map[string]map[string]float64{},
		controllers: map[string]ControllerSpec{},
	}
	for _, signature := range signatures {
		task := tasks[signature]
		entries := map[string]ConfigRecommendation{}
		for _, entry := range task.Recommendation.Ranked {
			if entry.MetricMedian == nil || len(routeRejectionReasons(entry, constraints)) > 0 {
				continue
			}
			entries[entry.ConfigKey] = entry
			data.controllers[entry.ConfigKey] = entry.Controller
		}
		if len(entries) == 0 {
			continue
		}
		bestValue, worstValue := 0.0, 0.0
		first := true
		for _, entry := range entries {
			value := *entry.MetricMedian
			if first {
				bestValue, worstValue, first = value, value, false
				continue
			}
			if better(value, bestValue, direction) {
				bestValue = value
			}
			if better(worstValue, value, direction) {
				worstValue = value
			}
		}
		rewards := map[string]float64{}
		for _, entry := range entries {
			value := *entry.MetricMedian
			reward := 1.0
			if math.Abs(bestValue-worstValue) > 1e-12 {
				if direction == DirectionLower {
					reward = (worstValue - value) / (worstValue - bestValue)
				} else {
					reward = (value - worstValue) / (bestValue - worstValue)
				}
			}
			if reward < 0 {
				reward = 0
			}
			if reward > 1 {
				reward = 1
			}
			rewards[entry.ConfigKey] = reward
		}
		data.signatures = append(data.signatures, signature)
		data.contexts[signature] = copyStringMap(task.Context)
		data.rewards[signature] = rewards
	}
	if len(data.signatures) == 0 {
		return nil
	}
	// Rank candidates by mean reward across all tasks (missing = 0) and bound
	// the model size deterministically.
	type candidateScore struct {
		key   string
		score float64
	}
	scores := make([]candidateScore, 0, len(data.controllers))
	for key := range data.controllers {
		var total float64
		for _, signature := range data.signatures {
			total += data.rewards[signature][key]
		}
		scores = append(scores, candidateScore{key: key, score: total / float64(len(data.signatures))})
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if math.Abs(scores[i].score-scores[j].score) > 1e-12 {
			return scores[i].score > scores[j].score
		}
		return scores[i].key < scores[j].key
	})
	if len(scores) > maxLearnedRouterCandidates {
		scores = scores[:maxLearnedRouterCandidates]
	}
	allowed := map[string]bool{}
	for _, item := range scores {
		data.candidates = append(data.candidates, item.key)
		allowed[item.key] = true
	}
	sort.Strings(data.candidates)
	// Drop rewards for candidates outside the bounded model.
	for _, signature := range data.signatures {
		for key := range data.rewards[signature] {
			if !allowed[key] {
				delete(data.rewards[signature], key)
			}
		}
	}
	return data
}

func (d *learnedTrainingData) reward(signature, configKey string) float64 {
	if rewards := d.rewards[signature]; rewards != nil {
		return rewards[configKey]
	}
	return 0
}

func (d *learnedTrainingData) bestConfig(signatures []string) (string, float64) {
	bestKey := ""
	bestScore := 0.0
	for _, key := range d.candidates {
		var total float64
		for _, signature := range signatures {
			total += d.reward(signature, key)
		}
		score := total / float64(len(signatures))
		if bestKey == "" || score > bestScore+1e-12 || (math.Abs(score-bestScore) <= 1e-12 && key < bestKey) {
			bestKey, bestScore = key, score
		}
	}
	return bestKey, bestScore
}

func setRouterTreeLeaf(node *RouterTreeNode, key string, score float64, controllers map[string]ControllerSpec) {
	node.ConfigKey = key
	node.Score = score
	if controller, ok := controllers[key]; ok {
		copy := controller
		node.Controller = &copy
	}
}

func (d *learnedTrainingData) buildTree(signatures []string, depth, maxDepth, minSamples int) *RouterTreeNode {
	bestKey, bestScore := d.bestConfig(signatures)
	node := &RouterTreeNode{Samples: len(signatures)}
	if depth >= maxDepth || len(signatures) < minSamples || len(signatures) < 2 {
		setRouterTreeLeaf(node, bestKey, bestScore, d.controllers)
		return node
	}
	valueSets := map[string]map[string]bool{}
	for _, signature := range signatures {
		for key, value := range d.contexts[signature] {
			if valueSets[key] == nil {
				valueSets[key] = map[string]bool{}
			}
			valueSets[key][value] = true
		}
	}
	keys := make([]string, 0, len(valueSets))
	for key := range valueSets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	bestImprovement := 0.0
	splitKey, splitValue := "", ""
	var leftSignatures, rightSignatures []string
	for _, key := range keys {
		values := make([]string, 0, len(valueSets[key]))
		for value := range valueSets[key] {
			values = append(values, value)
		}
		sort.Strings(values)
		for _, value := range values {
			var left, right []string
			for _, signature := range signatures {
				if d.contexts[signature][key] == value {
					left = append(left, signature)
				} else {
					right = append(right, signature)
				}
			}
			if len(left) == 0 || len(right) == 0 {
				continue
			}
			_, leftScore := d.bestConfig(left)
			_, rightScore := d.bestConfig(right)
			improvement := (float64(len(left))/float64(len(signatures)))*leftScore +
				(float64(len(right))/float64(len(signatures)))*rightScore - bestScore
			if improvement <= 1e-12 {
				continue
			}
			betterSplit := improvement > bestImprovement+1e-12
			if math.Abs(improvement-bestImprovement) <= 1e-12 && splitKey != "" {
				betterSplit = key < splitKey || (key == splitKey && value < splitValue)
			}
			if betterSplit {
				bestImprovement = improvement
				splitKey, splitValue = key, value
				leftSignatures = append([]string(nil), left...)
				rightSignatures = append([]string(nil), right...)
			}
		}
	}
	if splitKey == "" || bestImprovement <= 1e-9 {
		setRouterTreeLeaf(node, bestKey, bestScore, d.controllers)
		return node
	}
	node.Split = &RouterSplit{Key: splitKey, Value: splitValue, Improvement: bestImprovement}
	node.Left = d.buildTree(leftSignatures, depth+1, maxDepth, minSamples)
	node.Right = d.buildTree(rightSignatures, depth+1, maxDepth, minSamples)
	return node
}

func routerTreeDepth(node *RouterTreeNode) int {
	if node == nil || node.Split == nil {
		return 0
	}
	left := routerTreeDepth(node.Left)
	right := routerTreeDepth(node.Right)
	if right > left {
		left = right
	}
	return left + 1
}

type learnedRouter struct {
	tree   *RouterTreeNode
	bandit *routerBandit
}

func (r *learnedRouter) selectConfig(context map[string]string) (string, ControllerSpec, bool) {
	if r == nil {
		return "", ControllerSpec{}, false
	}
	if r.tree != nil {
		node := r.tree
		for node != nil && node.Split != nil {
			if context[node.Split.Key] == node.Split.Value {
				node = node.Left
			} else {
				node = node.Right
			}
		}
		if node != nil && node.ConfigKey != "" && node.Controller != nil {
			return node.ConfigKey, *node.Controller, true
		}
	}
	if r.bandit != nil {
		return r.bandit.selectConfig(context)
	}
	return "", ControllerSpec{}, false
}

type routerBanditConfig struct {
	key        string
	controller ControllerSpec
	A          [][]float64
	theta      []float64
}

type routerBandit struct {
	features []string
	alpha    float64
	configs  []*routerBanditConfig
}

func contextFeaturePairs(context map[string]string) []string {
	if len(context) == 0 {
		return nil
	}
	keys := make([]string, 0, len(context))
	for key := range context {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+context[key])
	}
	return out
}

func banditFeatureVector(features []string, context map[string]string) []float64 {
	vector := make([]float64, len(features)+1)
	vector[0] = 1
	for index, feature := range features {
		key, value, found := strings.Cut(feature, "=")
		if found && context[key] == value {
			vector[index+1] = 1
		}
	}
	return vector
}

func solveLinearSystem(matrix [][]float64, rhs []float64) ([]float64, bool) {
	size := len(rhs)
	a := make([][]float64, size)
	for i := range a {
		a[i] = make([]float64, size+1)
		copy(a[i], matrix[i])
		a[i][size] = rhs[i]
	}
	for column := 0; column < size; column++ {
		pivot := column
		for row := column + 1; row < size; row++ {
			if math.Abs(a[row][column]) > math.Abs(a[pivot][column]) {
				pivot = row
			}
		}
		if math.Abs(a[pivot][column]) < 1e-12 {
			return nil, false
		}
		if pivot != column {
			a[column], a[pivot] = a[pivot], a[column]
		}
		divisor := a[column][column]
		for j := column; j <= size; j++ {
			a[column][j] /= divisor
		}
		for row := 0; row < size; row++ {
			if row == column {
				continue
			}
			factor := a[row][column]
			if factor == 0 {
				continue
			}
			for j := column; j <= size; j++ {
				a[row][j] -= factor * a[column][j]
			}
		}
	}
	solution := make([]float64, size)
	for i := range solution {
		solution[i] = a[i][size]
	}
	return solution, true
}

func dotProduct(left, right []float64) float64 {
	if len(left) != len(right) {
		return 0
	}
	var total float64
	for i := range left {
		total += left[i] * right[i]
	}
	return total
}

func (b *routerBandit) selectConfig(context map[string]string) (string, ControllerSpec, bool) {
	if b == nil || len(b.configs) == 0 {
		return "", ControllerSpec{}, false
	}
	x := banditFeatureVector(b.features, context)
	bestKey := ""
	bestScore := math.Inf(-1)
	for _, config := range b.configs {
		score := dotProduct(config.theta, x)
		if b.alpha > 0 {
			if adjusted, ok := solveLinearSystem(config.A, x); ok {
				bonus := dotProduct(x, adjusted)
				if bonus > 0 {
					score += b.alpha * math.Sqrt(bonus)
				}
			}
		}
		if bestKey == "" || score > bestScore+1e-12 || (math.Abs(score-bestScore) <= 1e-12 && config.key < bestKey) {
			bestKey, bestScore = config.key, score
		}
	}
	if bestKey == "" {
		return "", ControllerSpec{}, false
	}
	for _, config := range b.configs {
		if config.key == bestKey {
			return config.key, config.controller, true
		}
	}
	return "", ControllerSpec{}, false
}

func fitRouterBandit(data *learnedTrainingData, alpha, ridge float64, maxFeatures int) *routerBandit {
	if data == nil || len(data.candidates) == 0 {
		return nil
	}
	frequencies := map[string]int{}
	for _, signature := range data.signatures {
		for _, pair := range contextFeaturePairs(data.contexts[signature]) {
			frequencies[pair]++
		}
	}
	pairs := make([]string, 0, len(frequencies))
	for pair := range frequencies {
		pairs = append(pairs, pair)
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if frequencies[pairs[i]] != frequencies[pairs[j]] {
			return frequencies[pairs[i]] > frequencies[pairs[j]]
		}
		return pairs[i] < pairs[j]
	})
	if len(pairs) > maxFeatures {
		pairs = pairs[:maxFeatures]
	}
	sort.Strings(pairs)
	dimension := len(pairs) + 1
	bandit := &routerBandit{features: pairs, alpha: alpha}
	for _, key := range data.candidates {
		config := &routerBanditConfig{key: key, controller: data.controllers[key]}
		config.A = make([][]float64, dimension)
		for i := range config.A {
			config.A[i] = make([]float64, dimension)
			config.A[i][i] = ridge
		}
		b := make([]float64, dimension)
		for _, signature := range data.signatures {
			x := banditFeatureVector(pairs, data.contexts[signature])
			reward := data.reward(signature, key)
			for i := 0; i < dimension; i++ {
				b[i] += reward * x[i]
				for j := 0; j < dimension; j++ {
					config.A[i][j] += x[i] * x[j]
				}
			}
		}
		theta, ok := solveLinearSystem(config.A, b)
		if !ok {
			theta = make([]float64, dimension)
		}
		config.theta = theta
		bandit.configs = append(bandit.configs, config)
	}
	return bandit
}

func fitLearnedRouter(policy RoutePolicySpec, benchmarkID string, direction string, training *routeTrainingEvidence, constraints RouteConstraints) (*learnedRouter, *RouterModel) {
	if training == nil {
		return nil, nil
	}
	data := buildLearnedTrainingData(benchmarkID, direction, training.Tasks[benchmarkID], constraints)
	if data == nil {
		return nil, nil
	}
	switch policy.Kind {
	case RoutePolicyContextTree:
		maxDepth, minSamples, err := learnedTreeParameters(policy)
		if err != nil {
			return nil, nil
		}
		root := data.buildTree(data.signatures, 0, maxDepth, minSamples)
		depth := routerTreeDepth(root)
		model := &RouterModel{
			Kind: RoutePolicyContextTree, BenchmarkID: benchmarkID,
			Samples: len(data.signatures), Candidates: len(data.candidates),
			Objective:  "mean_normalized_metric_reward",
			Parameters: map[string]any{"max_depth": maxDepth, "min_samples": minSamples},
			Depth:      &depth, Tree: root,
		}
		return &learnedRouter{tree: root}, model
	case RoutePolicyContextLinUCB:
		alpha, ridge, maxFeatures, err := learnedBanditParameters(policy)
		if err != nil {
			return nil, nil
		}
		bandit := fitRouterBandit(data, alpha, ridge, maxFeatures)
		if bandit == nil {
			return nil, nil
		}
		features := append([]string(nil), bandit.features...)
		model := &RouterModel{
			Kind: RoutePolicyContextLinUCB, BenchmarkID: benchmarkID,
			Samples: len(data.signatures), Candidates: len(data.candidates),
			Objective: "linucb_normalized_metric_reward",
			Parameters: map[string]any{
				"alpha": alpha, "ridge": ridge, "max_features": maxFeatures,
				"features": len(features), "feature_pairs": features,
			},
		}
		return &learnedRouter{bandit: bandit}, model
	default:
		return nil, nil
	}
}

func routePolicyLearned(kind string) bool {
	return kind == RoutePolicyContextTree || kind == RoutePolicyContextLinUCB
}
