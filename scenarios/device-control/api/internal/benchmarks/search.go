package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// A SearchSpace declares candidate controller configurations as data. The
// optimizer expands it into ordinary ControllerSpec arms and hands the matrix
// to the same experiment engine used by a hand-written experiment, so early
// stopping, budgets, Pareto reporting and recommendation aggregation apply
// unchanged. No search strategy is hardcoded into a benchmark or controller.

const (
	SamplerGrid   = "grid"
	SamplerRandom = "random"

	defaultMaxCandidates = 32
	maxCandidatesLimit   = 256
	maxDimensions        = 16
	maxDimensionValues   = 64
	maxVariants          = 16
	maxVariantOperations = 16
)

// SearchDimension varies one controller option across the declared values.
// Option names the option/label. Path optionally targets a nested location in
// base.options instead of a flat option, using dot-separated map keys and
// either numeric indexes or `id` fields inside arrays, for example
// `graph.nodes.slow.config.prompt_style` or `graph.nodes.route.config.default`.
type SearchDimension struct {
	Option string `json:"option" yaml:"option"`
	Path   string `json:"path,omitempty" yaml:"path,omitempty"`
	Values []any  `json:"values" yaml:"values"`
}

// GraphMutation is one structural edit applied to a deep copy of the graph
// document in base.options. It lets a search space add, remove, rewire or
// re-output nodes while keeping the same experiment engine and gates.
type GraphMutation struct {
	Op     string         `json:"op" yaml:"op"`
	ID     string         `json:"id,omitempty" yaml:"id,omitempty"`
	Node   map[string]any `json:"node,omitempty" yaml:"node,omitempty"`
	Inputs []string       `json:"inputs,omitempty" yaml:"inputs,omitempty"`
	Output string         `json:"output,omitempty" yaml:"output,omitempty"`
}

// GraphVariant is one named topology alternative. Path names the graph
// document inside base.options (default "graph"). Operations apply in order
// before scalar search dimensions are overlaid.
type GraphVariant struct {
	Option      string          `json:"option" yaml:"option"`
	Description string          `json:"description,omitempty" yaml:"description,omitempty"`
	Path        string          `json:"path,omitempty" yaml:"path,omitempty"`
	Operations  []GraphMutation `json:"operations" yaml:"operations"`
}

// SearchSpace is a bounded, versionable description of a controller search.
type SearchSpace struct {
	ID            string            `json:"id" yaml:"id"`
	Description   string            `json:"description,omitempty" yaml:"description,omitempty"`
	Base          ControllerSpec    `json:"base" yaml:"base"`
	Dimensions    []SearchDimension `json:"dimensions,omitempty" yaml:"dimensions,omitempty"`
	Variants      []GraphVariant    `json:"variants,omitempty" yaml:"variants,omitempty"`
	Sampler       string            `json:"sampler,omitempty" yaml:"sampler,omitempty"`
	MaxCandidates int               `json:"max_candidates,omitempty" yaml:"max_candidates,omitempty"`
	Seed          int64             `json:"seed,omitempty" yaml:"seed,omitempty"`
}

// OptimizationSummary records exactly which candidate space produced an
// experiment so the result is reproducible from the stored experiment record.
type OptimizationSummary struct {
	SearchSpaceID  string            `json:"search_space_id"`
	Description    string            `json:"description,omitempty"`
	Base           ControllerSpec    `json:"base"`
	Dimensions     []SearchDimension `json:"dimensions,omitempty"`
	Variants       []GraphVariant    `json:"variants,omitempty"`
	Sampler        string            `json:"sampler"`
	Seed           int64             `json:"seed"`
	SpaceSize      int64             `json:"space_size"`
	MaxCandidates  int               `json:"max_candidates"`
	CandidateCount int               `json:"candidate_count"`
	Truncated      bool              `json:"truncated"`
}

// OptimizationRequest asks the optimizer to generate candidates for one or
// more benchmarks, then screen them with the given early-stop policy.
type OptimizationRequest struct {
	Benchmarks []string          `json:"benchmarks"`
	Space      SearchSpace       `json:"space"`
	Policy     EarlyStopPolicy   `json:"policy,omitempty"`
	Seed       int64             `json:"seed,omitempty"`
	Context    map[string]string `json:"context,omitempty"`
	Workers    int               `json:"workers,omitempty"`
}

func scalarDimensionValue(value any) (any, bool) {
	switch typed := value.(type) {
	case string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return typed, true
	default:
		return nil, false
	}
}

func normalizeNestedOptionPath(raw string) ([]string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", nil
	}
	segments := strings.Split(trimmed, ".")
	for index, segment := range segments {
		if strings.TrimSpace(segment) == "" {
			return nil, "", fmt.Errorf("path segment %d must not be empty", index+1)
		}
		if strings.TrimSpace(segment) != segment {
			return nil, "", fmt.Errorf("path segment %d must not have surrounding whitespace", index+1)
		}
		segments[index] = segment
	}
	return segments, strings.Join(segments, "."), nil
}

func cloneOptionMap(source map[string]any) (map[string]any, error) {
	if len(source) == 0 {
		return map[string]any{}, nil
	}
	raw, err := json.Marshal(source)
	if err != nil {
		return nil, fmt.Errorf("encode controller options: %w", err)
	}
	var cloned map[string]any
	if err := json.Unmarshal(raw, &cloned); err != nil {
		return nil, fmt.Errorf("decode controller options: %w", err)
	}
	if cloned == nil {
		cloned = map[string]any{}
	}
	return cloned, nil
}

func nestedPathStep(current any, segment string) (any, error) {
	switch container := current.(type) {
	case map[string]any:
		value, ok := container[segment]
		if !ok {
			return nil, fmt.Errorf("path segment %q was not found", segment)
		}
		return value, nil
	case []any:
		if index, err := strconv.Atoi(segment); err == nil {
			if index < 0 || index >= len(container) {
				return nil, fmt.Errorf("path index %q is out of range", segment)
			}
			return container[index], nil
		}
		for _, element := range container {
			mapped, ok := element.(map[string]any)
			if !ok {
				continue
			}
			if id, ok := mapped["id"].(string); ok && id == segment {
				return mapped, nil
			}
		}
		return nil, fmt.Errorf("path segment %q matches no array index or id", segment)
	default:
		return nil, fmt.Errorf("path segment %q cannot traverse a scalar or null value", segment)
	}
}

func validateNestedOptionPath(options map[string]any, segments []string) error {
	if len(segments) == 0 {
		return nil
	}
	if len(options) == 0 {
		return fmt.Errorf("base.options must not be empty when a dimension path is set")
	}
	var current any = options
	for index, segment := range segments {
		if index == len(segments)-1 {
			if _, ok := current.(map[string]any); !ok {
				return fmt.Errorf("path parent for %q must be an object", segment)
			}
			return nil
		}
		next, err := nestedPathStep(current, segment)
		if err != nil {
			return err
		}
		current = next
	}
	return nil
}

func nestedOptionValue(options map[string]any, segments []string) (any, error) {
	var current any = options
	for index, segment := range segments {
		next, err := nestedPathStep(current, segment)
		if err != nil {
			return nil, fmt.Errorf("segment %d: %w", index+1, err)
		}
		current = next
	}
	return current, nil
}

func cloneAnyMap(source map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	var cloned map[string]any
	if err := json.Unmarshal(raw, &cloned); err != nil {
		return nil, err
	}
	if cloned == nil {
		cloned = map[string]any{}
	}
	return cloned, nil
}

func applyGraphVariant(options map[string]any, variant GraphVariant) error {
	segments := strings.Split(variant.Path, ".")
	value, err := nestedOptionValue(options, segments)
	if err != nil {
		return fmt.Errorf("variant %q graph path %q: %w", variant.Option, variant.Path, err)
	}
	graph, ok := value.(map[string]any)
	if !ok || graph == nil {
		return fmt.Errorf("variant %q graph path %q must reference a graph document", variant.Option, variant.Path)
	}
	nodes, ok := graph["nodes"].([]any)
	if !ok {
		return fmt.Errorf("variant %q graph path %q has no nodes array", variant.Option, variant.Path)
	}
	findNode := func(id string) (int, map[string]any, error) {
		for index, raw := range nodes {
			node, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if node["id"] == id {
				return index, node, nil
			}
		}
		return -1, nil, fmt.Errorf("node %q was not found", id)
	}
	for index, operation := range variant.Operations {
		switch operation.Op {
		case "add_node":
			node, err := cloneAnyMap(operation.Node)
			if err != nil {
				return fmt.Errorf("variant %q operation %d: %w", variant.Option, index+1, err)
			}
			id, _ := node["id"].(string)
			if strings.TrimSpace(id) == "" {
				return fmt.Errorf("variant %q operation %d add_node requires node.id", variant.Option, index+1)
			}
			if _, _, err := findNode(id); err == nil {
				return fmt.Errorf("variant %q operation %d adds duplicate node %q", variant.Option, index+1, id)
			}
			nodes = append(nodes, node)
		case "remove_node":
			position, _, err := findNode(operation.ID)
			if err != nil {
				return fmt.Errorf("variant %q operation %d: %w", variant.Option, index+1, err)
			}
			nodes = append(nodes[:position], nodes[position+1:]...)
		case "set_inputs":
			_, node, err := findNode(operation.ID)
			if err != nil {
				return fmt.Errorf("variant %q operation %d: %w", variant.Option, index+1, err)
			}
			inputs := make([]any, len(operation.Inputs))
			for inputIndex, input := range operation.Inputs {
				inputs[inputIndex] = input
			}
			node["inputs"] = inputs
		case "set_output":
			graph["output"] = operation.Output
		default:
			return fmt.Errorf("variant %q operation %d has unsupported op %q", variant.Option, index+1, operation.Op)
		}
	}
	graph["nodes"] = nodes
	return nil
}

func validateVariantGraph(options map[string]any, variant GraphVariant) error {
	segments := strings.Split(variant.Path, ".")
	value, err := nestedOptionValue(options, segments)
	if err != nil {
		return err
	}
	graph, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("graph path %q must reference a graph document", variant.Path)
	}
	spec, err := decodeGraphSpec(graph)
	if err != nil {
		return err
	}
	if _, err := validateGraphSpec(spec); err != nil {
		return err
	}
	return nil
}

func setNestedOptionValue(options map[string]any, segments []string, value any) error {
	if len(segments) == 0 {
		return fmt.Errorf("path must not be empty")
	}
	var current any = options
	for index, segment := range segments[:len(segments)-1] {
		next, err := nestedPathStep(current, segment)
		if err != nil {
			return fmt.Errorf("segment %d: %w", index+1, err)
		}
		current = next
	}
	parent, ok := current.(map[string]any)
	if !ok {
		return fmt.Errorf("final path parent must be an object")
	}
	parent[segments[len(segments)-1]] = value
	return nil
}

func normalizedSearchSpace(space SearchSpace) (SearchSpace, error) {
	if space.Base.Kind == "" {
		return SearchSpace{}, fmt.Errorf("search space requires base.kind")
	}
	if _, ok := Controller(space.Base.Kind); !ok {
		return SearchSpace{}, fmt.Errorf("search space base.kind %q is not a declared controller", space.Base.Kind)
	}
	if strings.TrimSpace(space.ID) == "" {
		space.ID = space.Base.EffectiveID()
	}
	space.Sampler = strings.ToLower(strings.TrimSpace(space.Sampler))
	if space.Sampler == "" {
		space.Sampler = SamplerGrid
	}
	if space.Sampler != SamplerGrid && space.Sampler != SamplerRandom {
		return SearchSpace{}, fmt.Errorf("search space sampler must be %s or %s, got %q", SamplerGrid, SamplerRandom, space.Sampler)
	}
	if space.MaxCandidates == 0 {
		space.MaxCandidates = defaultMaxCandidates
	}
	if space.MaxCandidates < 1 || space.MaxCandidates > maxCandidatesLimit {
		return SearchSpace{}, fmt.Errorf("search space max_candidates must be between 1 and %d", maxCandidatesLimit)
	}
	if len(space.Dimensions) > maxDimensions {
		return SearchSpace{}, fmt.Errorf("search space has %d dimensions; the bound is %d", len(space.Dimensions), maxDimensions)
	}
	seen := map[string]bool{}
	seenDestinations := map[string]string{}
	var canonicalOptions map[string]any
	ensureCanonicalOptions := func() error {
		if canonicalOptions != nil {
			return nil
		}
		cloned, err := cloneOptionMap(space.Base.Options)
		if err != nil {
			return fmt.Errorf("search space base.options: %w", err)
		}
		canonicalOptions = cloned
		return nil
	}
	for index, dimension := range space.Dimensions {
		option := strings.TrimSpace(dimension.Option)
		if option == "" {
			return SearchSpace{}, fmt.Errorf("search dimension %d requires an option name", index+1)
		}
		if seen[option] {
			return SearchSpace{}, fmt.Errorf("search dimension option %q is repeated", option)
		}
		seen[option] = true
		if len(dimension.Values) == 0 {
			return SearchSpace{}, fmt.Errorf("search dimension %q requires at least one value", option)
		}
		if len(dimension.Values) > maxDimensionValues {
			return SearchSpace{}, fmt.Errorf("search dimension %q has %d values; the bound is %d", option, len(dimension.Values), maxDimensionValues)
		}
		for valueIndex, value := range dimension.Values {
			typed, ok := scalarDimensionValue(value)
			if !ok {
				return SearchSpace{}, fmt.Errorf("search dimension %q value %d must be a scalar string, number or boolean", option, valueIndex+1)
			}
			if number, isFloat := typed.(float64); isFloat && (math.IsNaN(number) || math.IsInf(number, 0)) {
				return SearchSpace{}, fmt.Errorf("search dimension %q value %d must be finite", option, valueIndex+1)
			}
		}
		path := strings.TrimSpace(dimension.Path)
		destination := "option:" + option
		if path != "" {
			segments, normalizedPath, err := normalizeNestedOptionPath(path)
			if err != nil {
				return SearchSpace{}, fmt.Errorf("search dimension %q path: %w", option, err)
			}
			if err := ensureCanonicalOptions(); err != nil {
				return SearchSpace{}, err
			}
			if err := validateNestedOptionPath(canonicalOptions, segments); err != nil {
				return SearchSpace{}, fmt.Errorf("search dimension %q path %q: %w", option, normalizedPath, err)
			}
			path = normalizedPath
			destination = "path:" + path
		}
		if previous, exists := seenDestinations[destination]; exists {
			return SearchSpace{}, fmt.Errorf("search dimension %q repeats destination of dimension %q", option, previous)
		}
		seenDestinations[destination] = option
		space.Dimensions[index].Option = option
		space.Dimensions[index].Path = path
	}
	if len(space.Variants) > maxVariants {
		return SearchSpace{}, fmt.Errorf("search space has %d variants; the bound is %d", len(space.Variants), maxVariants)
	}
	for index := range space.Variants {
		variant := &space.Variants[index]
		option := strings.TrimSpace(variant.Option)
		if option == "" {
			return SearchSpace{}, fmt.Errorf("search variant %d requires an option name", index+1)
		}
		if seen[option] {
			return SearchSpace{}, fmt.Errorf("search variant option %q is repeated", option)
		}
		seen[option] = true
		variant.Option = option
		if len(variant.Operations) == 0 {
			return SearchSpace{}, fmt.Errorf("search variant %q requires at least one operation", option)
		}
		if len(variant.Operations) > maxVariantOperations {
			return SearchSpace{}, fmt.Errorf("search variant %q has %d operations; the bound is %d", option, len(variant.Operations), maxVariantOperations)
		}
		if err := ensureCanonicalOptions(); err != nil {
			return SearchSpace{}, err
		}
		path := strings.TrimSpace(variant.Path)
		if path == "" {
			path = "graph"
		}
		segments, normalizedPath, err := normalizeNestedOptionPath(path)
		if err != nil {
			return SearchSpace{}, fmt.Errorf("search variant %q path: %w", option, err)
		}
		if err := validateNestedOptionPath(canonicalOptions, segments); err != nil {
			return SearchSpace{}, fmt.Errorf("search variant %q path %q: %w", option, normalizedPath, err)
		}
		value, err := nestedOptionValue(canonicalOptions, segments)
		if err != nil {
			return SearchSpace{}, fmt.Errorf("search variant %q path %q: %w", option, normalizedPath, err)
		}
		graph, ok := value.(map[string]any)
		if !ok || graph == nil {
			return SearchSpace{}, fmt.Errorf("search variant %q path %q must reference a graph document", option, normalizedPath)
		}
		if _, ok := graph["nodes"].([]any); !ok {
			return SearchSpace{}, fmt.Errorf("search variant %q path %q has no nodes array", option, normalizedPath)
		}
		variant.Path = normalizedPath
		for opIndex := range variant.Operations {
			op := &variant.Operations[opIndex]
			op.Op = strings.ToLower(strings.TrimSpace(op.Op))
			op.ID = strings.TrimSpace(op.ID)
			switch op.Op {
			case "add_node":
				if len(op.Node) == 0 {
					return SearchSpace{}, fmt.Errorf("search variant %q operation %d add_node requires node", option, opIndex+1)
				}
				if id, _ := op.Node["id"].(string); strings.TrimSpace(id) == "" {
					return SearchSpace{}, fmt.Errorf("search variant %q operation %d add_node requires node.id", option, opIndex+1)
				}
				if nodeType, _ := op.Node["type"].(string); strings.TrimSpace(nodeType) == "" {
					return SearchSpace{}, fmt.Errorf("search variant %q operation %d add_node requires node.type", option, opIndex+1)
				}
			case "remove_node":
				if op.ID == "" {
					return SearchSpace{}, fmt.Errorf("search variant %q operation %d remove_node requires id", option, opIndex+1)
				}
			case "set_inputs":
				if op.ID == "" {
					return SearchSpace{}, fmt.Errorf("search variant %q operation %d set_inputs requires id", option, opIndex+1)
				}
			case "set_output":
				op.Output = strings.TrimSpace(op.Output)
				if op.Output == "" {
					return SearchSpace{}, fmt.Errorf("search variant %q operation %d set_output requires output", option, opIndex+1)
				}
			default:
				return SearchSpace{}, fmt.Errorf("search variant %q operation %d has unsupported op %q", option, opIndex+1, op.Op)
			}
		}
	}
	return space, nil
}

func searchSpaceSize(space SearchSpace) (int64, bool) {
	size := int64(1)
	for _, dimension := range space.Dimensions {
		count := int64(len(dimension.Values))
		if count == 0 {
			return 0, false
		}
		if size > math.MaxInt64/count {
			return 0, true
		}
		size *= count
	}
	return size, false
}

func decodeCombination(space SearchSpace, index int64) []int {
	digits := make([]int, len(space.Dimensions))
	for position := len(digits) - 1; position >= 0; position-- {
		count := int64(len(space.Dimensions[position].Values))
		digits[position] = int(index % count)
		index /= count
	}
	return digits
}

func candidateForCombination(space SearchSpace, digits []int, variant *GraphVariant, ordinal int) (ControllerSpec, error) {
	baseID := strings.TrimSpace(space.Base.ID)
	if baseID == "" {
		baseID = space.Base.Kind
	}
	options, err := cloneOptionMap(space.Base.Options)
	if err != nil {
		return ControllerSpec{}, fmt.Errorf("search candidate %d: %w", ordinal+1, err)
	}
	labels := make(map[string]string, len(space.Base.Labels)+len(space.Dimensions)+len(space.Variants)+3)
	for key, value := range space.Base.Labels {
		labels[key] = value
	}
	labels["space"] = space.ID
	labels["candidate"] = fmt.Sprintf("%d", ordinal+1)
	if variant != nil {
		if err := applyGraphVariant(options, *variant); err != nil {
			return ControllerSpec{}, fmt.Errorf("search candidate %d: %w", ordinal+1, err)
		}
		labels["variant"] = variant.Option
	}
	for position, dimension := range space.Dimensions {
		value := dimension.Values[digits[position]]
		if dimension.Path != "" {
			if err := setNestedOptionValue(options, strings.Split(dimension.Path, "."), value); err != nil {
				return ControllerSpec{}, fmt.Errorf("search candidate %d dimension %q path %q: %w", ordinal+1, dimension.Option, dimension.Path, err)
			}
		} else {
			options[dimension.Option] = value
		}
		labels[dimension.Option] = fmt.Sprint(value)
	}
	candidate := space.Base
	candidate.ID = fmt.Sprintf("%s-%03d", baseID, ordinal+1)
	candidate.Name = candidate.ID
	candidate.Options = options
	candidate.Labels = labels
	if variant != nil {
		if err := validateVariantGraph(options, *variant); err != nil {
			return ControllerSpec{}, fmt.Errorf("search candidate %d variant %q produced an invalid graph: %w", ordinal+1, variant.Option, err)
		}
	}
	return candidate, nil
}

// GenerateCandidates expands a validated search space deterministically.
// Grid sampling takes the first max_candidates combinations in declaration
// order. Random sampling uses the declared seed and never repeats a
// combination. The summary records the full space size and whether the
// candidate cap truncated it.
func GenerateCandidates(space SearchSpace) ([]ControllerSpec, OptimizationSummary, error) {
	space, err := normalizedSearchSpace(space)
	if err != nil {
		return nil, OptimizationSummary{}, err
	}
	if space.Seed == 0 {
		// Keep the zero seed stable for callers that do not care about random
		// ordering: a fixed non-zero default makes repeated runs identical.
		space.Seed = 1
	}
	dimensionSize, overflow := searchSpaceSize(space)
	if overflow {
		return nil, OptimizationSummary{}, fmt.Errorf("search space size overflows the bounded combination space")
	}
	if dimensionSize <= 0 {
		return nil, OptimizationSummary{}, fmt.Errorf("search space produces no candidates")
	}
	variantCount := len(space.Variants)
	if variantCount == 0 {
		variantCount = 1
	}
	if dimensionSize > math.MaxInt64/int64(variantCount) {
		return nil, OptimizationSummary{}, fmt.Errorf("search space size overflows the bounded combination space")
	}
	size := dimensionSize * int64(variantCount)
	count := space.MaxCandidates
	truncated := false
	if size <= int64(space.MaxCandidates) {
		count = int(size)
	} else {
		truncated = true
	}
	indices := make([]int64, 0, count)
	switch space.Sampler {
	case SamplerGrid:
		for i := 0; i < count; i++ {
			indices = append(indices, int64(i))
		}
	case SamplerRandom:
		rng := rand.New(rand.NewSource(space.Seed))
		if size <= int64(space.MaxCandidates) {
			for i := 0; i < count; i++ {
				indices = append(indices, int64(i))
			}
			rng.Shuffle(len(indices), func(i, j int) { indices[i], indices[j] = indices[j], indices[i] })
		} else {
			seen := make(map[int64]bool, count)
			for len(indices) < count {
				index := rng.Int63n(size)
				if seen[index] {
					continue
				}
				seen[index] = true
				indices = append(indices, index)
			}
		}
	}
	candidates := make([]ControllerSpec, 0, len(indices))
	for ordinal, index := range indices {
		var variant *GraphVariant
		combinationIndex := index
		if len(space.Variants) > 0 {
			variantIndex := int(index % int64(len(space.Variants)))
			variant = &space.Variants[variantIndex]
			combinationIndex = index / int64(len(space.Variants))
		}
		digits := decodeCombination(space, combinationIndex)
		candidate, err := candidateForCombination(space, digits, variant, ordinal)
		if err != nil {
			return nil, OptimizationSummary{}, err
		}
		candidates = append(candidates, candidate)
	}
	summary := OptimizationSummary{
		SearchSpaceID: space.ID, Description: space.Description, Base: space.Base,
		Dimensions: space.Dimensions, Variants: space.Variants, Sampler: space.Sampler, Seed: space.Seed,
		SpaceSize: size, MaxCandidates: space.MaxCandidates,
		CandidateCount: len(candidates), Truncated: truncated,
	}
	return candidates, summary, nil
}

// ParseOptimizationRequest reads an optimization request from JSON or YAML.
func ParseOptimizationRequest(raw []byte) (OptimizationRequest, error) {
	var request OptimizationRequest
	if err := yaml.Unmarshal(raw, &request); err != nil {
		return OptimizationRequest{}, fmt.Errorf("parse optimization request: %w", err)
	}
	return request, nil
}

// BuildOptimizationExperiment converts an optimization request into the
// ordinary experiment request the runner owns.
func BuildOptimizationExperiment(request OptimizationRequest) (ExperimentRequest, OptimizationSummary, error) {
	candidates, summary, err := GenerateCandidates(request.Space)
	if err != nil {
		return ExperimentRequest{}, OptimizationSummary{}, err
	}
	seed := request.Seed
	if seed == 0 {
		seed = summary.Seed
	}
	return ExperimentRequest{
		Benchmarks:  append([]string(nil), request.Benchmarks...),
		Controllers: candidates,
		Policy:      request.Policy,
		Seed:        seed,
		Context:     copyStringMap(request.Context),
		Workers:     request.Workers,
	}, summary, nil
}

// CreateOptimization expands a search space and starts the resulting
// experiment asynchronously. The returned experiment carries the optimization
// summary so every result can be traced back to its declared search space.
func (s *Service) CreateOptimization(ctx context.Context, owner, baseURL string, request OptimizationRequest) (Experiment, error) {
	experimentRequest, summary, err := BuildOptimizationExperiment(request)
	if err != nil {
		return Experiment{}, err
	}
	return s.createExperiment(ctx, owner, baseURL, experimentRequest, &summary)
}

// MarshalOptimizationRequest is a small canonical helper used by CLI tests
// and callers that need to send a typed request through JSON.
func MarshalOptimizationRequest(request OptimizationRequest) ([]byte, error) {
	return json.Marshal(request)
}
