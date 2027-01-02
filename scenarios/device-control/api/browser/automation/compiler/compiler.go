package compiler

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/uiselectors"
	"github.com/vrooli/api-core/workflows"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/scenarioport"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Options carries execution identity and the authored source location.
type Options struct {
	ExecutionID uuid.UUID
	// ProjectRoot is the directory containing the workflow's selector and
	// media references. A scenario's bas/ root also identifies its physical
	// scenario directory when resolving @scenario/self.
	ProjectRoot string
	// An admitted renderer supplies its own origin after session attachment.
	DeferScenarioURLResolution bool
}

// Compile builds the executor graph directly. The top-level instruction list
// supplies engine and evidence consumers with the same typed actions.
func Compile(ctx context.Context, workflow *basapi.WorkflowSummary, opts Options) (contracts.ExecutionPlan, error) {
	if err := ctx.Err(); err != nil {
		return contracts.ExecutionPlan{}, err
	}
	if workflow == nil {
		return contracts.ExecutionPlan{}, errors.New("workflow is nil")
	}

	workflowID, err := uuid.Parse(workflow.GetId())
	if err != nil {
		return contracts.ExecutionPlan{}, fmt.Errorf("invalid workflow ID: %w", err)
	}

	raw, err := validatedGraph(workflow.GetFlowDefinition())
	if err != nil {
		return contracts.ExecutionPlan{}, err
	}

	pageID := uuid.New()
	target := compileTarget{
		pageID:            &pageID,
		selectorRoot:      strings.TrimSpace(opts.ProjectRoot),
		deferScenarioURLs: opts.DeferScenarioURLResolution,
	}
	if filepath.Base(filepath.Clean(target.selectorRoot)) == "bas" {
		target.scenarioRoot = filepath.Dir(filepath.Clean(target.selectorRoot))
	}
	graph, err := target.compileFlow(ctx, flowFragment{definition: raw})
	if err != nil {
		return contracts.ExecutionPlan{}, err
	}
	page := contracts.PageDefinition{ID: pageID, IsInitial: true}
	instructions := make([]contracts.CompiledInstruction, len(graph.Steps))
	for idx, step := range graph.Steps {
		instructions[idx] = contracts.CompiledInstruction{
			Index:    step.Index,
			NodeID:   step.NodeID,
			Action:   step.Action,
			PageID:   step.PageID,
			Metadata: map[string]string{},
			Context:  maps.Clone(step.Context),
		}
		if page.StartURL == "" {
			page.StartURL = step.Action.GetNavigate().GetUrl()
		}
	}
	plan := contracts.ExecutionPlan{
		ExecutionID:    opts.ExecutionID,
		SchemaVersion:  contracts.ExecutionPlanSchemaVersion,
		PayloadVersion: contracts.PayloadVersion,
		WorkflowID:     workflowID,
		Graph:          graph,
		Instructions:   instructions,
		Pages:          []contracts.PageDefinition{page},
		CreatedAt:      time.Now().UTC(),
	}
	metadata := map[string]any{}
	if name := strings.TrimSpace(workflow.GetName()); name != "" {
		metadata["workflowName"] = name
	}
	if len(raw.Nodes) > 0 {
		settings := workflow.GetFlowDefinition().GetSettings()
		if width, height := settings.GetViewportWidth(), settings.GetViewportHeight(); width > 0 && height > 0 {
			metadata["executionViewport"] = map[string]any{"width": int(width), "height": int(height)}
		}
		wav, err := resolveFakeMediaMicrophone(settings.GetFakeMedia().GetMicrophoneWav(), target.selectorRoot)
		if err != nil {
			return contracts.ExecutionPlan{}, err
		}
		if wav != "" {
			metadata["fakeMediaMicrophoneWav"] = wav
		}
		if selector := strings.TrimSpace(settings.GetEntrySelector()); selector != "" {
			metadata["entrySelector"] = selector
		}
		if timeout := settings.GetEntrySelectorTimeoutMs(); timeout > 0 {
			metadata["entrySelectorTimeoutMs"] = int(timeout)
		}
		if timeout := settings.GetTimeoutMs(); timeout > 0 {
			metadata["executionTimeoutMs"] = int(timeout)
		}
		if mode := strings.TrimSpace(workflow.GetFlowDefinition().GetMetadata().GetLabels()["session_reuse_mode"]); mode != "" {
			metadata["sessionReuseMode"] = mode
		}
	}
	if len(metadata) > 0 {
		plan.Metadata = metadata
	}
	return plan, nil
}

// Graph validation happens before planning or resolving any action. A typed
// message cannot distinguish absent edges from explicitly empty ones. Only
// the authored document reader can identify an implicit sequence.
func validatedGraph(flow *basworkflows.WorkflowDefinitionV2) (flowDefinition, error) {
	if flow == nil {
		return flowDefinition{}, errors.New("workflow has no flow_definition")
	}
	if err := workflows.CheckGraph(flow); err != nil {
		return flowDefinition{}, err
	}
	return flowDefinition{Nodes: flow.Nodes, Edges: flow.Edges}, nil
}

// WorkflowBoundaries returns the unique outer entry and all outer terminal nodes.
// Loop body nodes belong to their loop's nested plan, never the caller's postlude.
// Disconnected or malformed graphs cannot be composed without dropping actions.
func WorkflowBoundaries(flow *basworkflows.WorkflowDefinitionV2) (string, []string, error) {
	raw, err := validatedGraph(flow)
	if err != nil {
		return "", nil, err
	}
	p := newPlanner(raw)
	if len(raw.Nodes) == 0 {
		return "", nil, errors.New("workflow has no entry node")
	}
	if _, err := p.extractLoopBodies(); err != nil {
		return "", nil, err
	}
	order := p.topologicalOrder()
	if len(order) != len(p.definition.Nodes) {
		return "", nil, errors.New("workflow contains a cycle")
	}
	var entry string
	var terminals []string
	for _, id := range order {
		if p.incomingCount[id] == 0 {
			if entry != "" {
				return "", nil, errors.New("workflow has multiple disconnected entry nodes")
			}
			entry = id
		}
		if len(p.outgoing[id]) == 0 {
			terminals = append(terminals, id)
		}
	}
	return entry, terminals, nil
}

// Each compilation owns a lazy snapshot of the target selector manifest.
// This also keeps loop bodies on the same selector revision as their parent.
type compileTarget struct {
	pageID            *uuid.UUID
	selectorRoot      string
	manifest          map[string]any
	manifestPath      string
	scenarioRoot      string
	deferScenarioURLs bool
}

func (target *compileTarget) compileFlow(ctx context.Context, fragment flowFragment) (*contracts.PlanGraph, error) {
	planner := newPlanner(fragment.definition)

	loopFragments, err := planner.extractLoopBodies()
	if err != nil {
		return nil, err
	}

	steps, err := planner.buildSteps(ctx, target)
	if err != nil {
		return nil, err
	}

	for idx := range steps {
		if edges := fragment.specialEdges[steps[idx].NodeID]; len(edges) > 0 {
			steps[idx].Outgoing = append(steps[idx].Outgoing, edges...)
		}
		if steps[idx].Action.GetType() != basactions.ActionType_ACTION_TYPE_LOOP {
			continue
		}

		bodyFragment, ok := loopFragments[steps[idx].NodeID]
		if !ok {
			return nil, fmt.Errorf("loop node %s has no body definition", steps[idx].NodeID)
		}
		childPlan, err := target.compileFlow(ctx, bodyFragment)
		if err != nil {
			return nil, err
		}
		steps[idx].Loop = childPlan
	}

	return &contracts.PlanGraph{Steps: steps}, nil
}

// A graph is a read-only view into its original typed definition. Loop
// extraction creates separate slices, while action resolution clones only the
// actions it needs. The caller can reuse an immutable workflow after compile.
type flowDefinition struct {
	Nodes []*basworkflows.WorkflowNodeV2
	Edges []*basworkflows.WorkflowEdgeV2
}

type flowFragment struct {
	definition   flowDefinition
	specialEdges map[string][]contracts.PlanEdge
}

// resolveFakeMediaMicrophone extracts settings.fake_media.microphone_wav and
// resolves it to an absolute WAV path. Relative paths resolve against the
// execution's project root (and, mirroring the selector-manifest contract,
// its parent when the root is a scenario's bas/ folder) and must stay within
// that root so committed workflows can only reference repo fixtures.
func resolveFakeMediaMicrophone(wav, projectRoot string) (string, error) {
	wav = strings.TrimSpace(wav)
	if wav == "" {
		return "", nil
	}

	if filepath.IsAbs(wav) {
		if _, err := os.Stat(wav); err != nil {
			return "", fmt.Errorf("fake_media.microphone_wav %q not readable: %w", wav, err)
		}
		return filepath.Clean(wav), nil
	}

	if projectRoot == "" {
		return "", fmt.Errorf("fake_media.microphone_wav %q is relative but no project_root was provided to resolve it against", wav)
	}

	roots := []string{filepath.Clean(projectRoot)}
	if filepath.Base(roots[0]) == "bas" {
		roots = append(roots, filepath.Dir(roots[0]))
	}
	tried := make([]string, 0, len(roots))
	for _, root := range roots {
		candidate := filepath.Clean(filepath.Join(root, wav))
		if !strings.HasPrefix(candidate, root+string(filepath.Separator)) {
			return "", fmt.Errorf("fake_media.microphone_wav %q escapes project root %q", wav, root)
		}
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		tried = append(tried, candidate)
	}
	return "", fmt.Errorf("fake_media.microphone_wav %q not found under project root (tried: %v)", wav, tried)
}

type planner struct {
	definition    flowDefinition
	nodesByID     map[string]*basworkflows.WorkflowNodeV2
	order         map[string]int
	outgoing      map[string][]*basworkflows.WorkflowEdgeV2
	incomingCount map[string]int
}

func newPlanner(def flowDefinition) *planner {
	p := &planner{
		definition:    def,
		nodesByID:     make(map[string]*basworkflows.WorkflowNodeV2, len(def.Nodes)),
		order:         make(map[string]int, len(def.Nodes)),
		outgoing:      make(map[string][]*basworkflows.WorkflowEdgeV2, len(def.Nodes)),
		incomingCount: make(map[string]int, len(def.Nodes)),
	}
	for idx, node := range def.Nodes {
		p.nodesByID[node.Id] = node
		p.order[node.Id] = idx
		p.incomingCount[node.Id] = 0
	}
	for _, edge := range def.Edges {
		p.outgoing[edge.Source] = append(p.outgoing[edge.Source], edge)
		p.incomingCount[edge.Target]++
	}
	return p
}

func (p *planner) extractLoopBodies() (map[string]flowFragment, error) {
	loopFragments := make(map[string]flowFragment)
	assigned := make(map[string]string)

	for _, node := range p.definition.Nodes {
		if err := actions.ValidateDefinition(node.Action); err != nil {
			return nil, fmt.Errorf("workflow node %s: %w", node.Id, err)
		}
		actionType := node.Action.GetType()
		if actionType != basactions.ActionType_ACTION_TYPE_LOOP {
			continue
		}
		entries := p.loopEntryTargets(node.Id)
		if len(entries) == 0 {
			return nil, fmt.Errorf("loop node %s requires at least one body connection", node.Id)
		}
		bodyNodes, bodyEdges, specialEdges, err := p.collectLoopBody(node.Id, entries, assigned)
		if err != nil {
			return nil, err
		}
		fragment := flowFragment{
			definition: flowDefinition{
				Nodes: p.orderedNodes(bodyNodes),
				Edges: bodyEdges,
			},
			specialEdges: specialEdges,
		}
		loopFragments[node.Id] = fragment
	}

	if len(assigned) == 0 {
		return loopFragments, nil
	}

	if err := p.pruneLoopBodies(assigned); err != nil {
		return nil, err
	}

	return loopFragments, nil
}

func (p *planner) loopEntryTargets(loopNodeID string) []string {
	edges := p.outgoing[loopNodeID]
	targets := make([]string, 0)
	for _, edge := range edges {
		if isLoopBodyEdge(edge) {
			targets = append(targets, edge.Target)
		}
	}
	return uniqueStrings(targets)
}

func (p *planner) collectLoopBody(loopNodeID string, entryTargets []string, assigned map[string]string) (map[string]*basworkflows.WorkflowNodeV2, []*basworkflows.WorkflowEdgeV2, map[string][]contracts.PlanEdge, error) {
	bodyNodes := make(map[string]*basworkflows.WorkflowNodeV2)
	specialEdges := make(map[string][]contracts.PlanEdge)
	queue := append([]string{}, entryTargets...)

	for len(queue) > 0 {
		nodeID := queue[0]
		queue = queue[1:]
		nodeID = strings.TrimSpace(nodeID)
		if nodeID == "" {
			continue
		}
		if nodeID == loopNodeID {
			return nil, nil, nil, fmt.Errorf("loop node %s cannot include itself as part of the body", loopNodeID)
		}
		if owner, taken := assigned[nodeID]; taken && owner != loopNodeID {
			return nil, nil, nil, fmt.Errorf("node %s already belongs to loop %s", nodeID, owner)
		}
		if _, exists := bodyNodes[nodeID]; exists {
			continue
		}
		bodyNode, ok := p.nodesByID[nodeID]
		if !ok {
			return nil, nil, nil, fmt.Errorf("loop node %s references missing node %s", loopNodeID, nodeID)
		}
		bodyNodes[nodeID] = bodyNode
		assigned[nodeID] = loopNodeID

		for _, edge := range p.outgoing[nodeID] {
			if edge.Target == loopNodeID {
				directive, ok := loopDirectiveFromEdge(edge)
				if !ok {
					return nil, nil, nil, fmt.Errorf("loop node %s has invalid return edge from %s; use loopContinue/loopBreak handles", loopNodeID, nodeID)
				}
				specialEdges[nodeID] = append(specialEdges[nodeID], directive)
				continue
			}
			if owner, taken := assigned[edge.Target]; taken && owner != loopNodeID {
				return nil, nil, nil, fmt.Errorf("node %s cannot be shared across loops (already assigned to %s)", edge.Target, owner)
			}
			queue = append(queue, edge.Target)
		}
	}

	bodyEdges := make([]*basworkflows.WorkflowEdgeV2, 0)
	for source := range bodyNodes {
		for _, edge := range p.outgoing[source] {
			if _, ok := bodyNodes[edge.Target]; ok {
				bodyEdges = append(bodyEdges, edge)
			}
		}
	}

	return bodyNodes, bodyEdges, specialEdges, nil
}

func (p *planner) pruneLoopBodies(assigned map[string]string) error {
	// The loop entry is the only way into its body. Inspect each original
	// edge once, including cross-loop links, before removing nested steps.
	for _, edge := range p.definition.Edges {
		owner, inBody := assigned[edge.Target]
		if !inBody || assigned[edge.Source] == owner || (edge.Source == owner && isLoopBodyEdge(edge)) {
			continue
		}
		return fmt.Errorf("node %s inside loop %s receives edges from outside the loop body", edge.Target, owner)
	}
	for nodeID := range assigned {
		delete(p.nodesByID, nodeID)
		delete(p.outgoing, nodeID)
		delete(p.incomingCount, nodeID)
	}
	p.definition.Nodes = p.orderedNodes(p.nodesByID)
	p.definition.Edges = nil
	for id := range p.nodesByID {
		p.incomingCount[id] = 0
	}
	for source, edges := range p.outgoing {
		kept := edges[:0]
		for _, edge := range edges {
			if _, removed := assigned[edge.Target]; !removed {
				kept = append(kept, edge)
				p.incomingCount[edge.Target]++
			}
		}
		p.outgoing[source] = kept
	}
	return nil
}

func (p *planner) buildSteps(ctx context.Context, target *compileTarget) ([]contracts.PlanStep, error) {
	entryCount := 0
	for _, count := range p.incomingCount {
		if count == 0 {
			entryCount++
		}
	}
	if entryCount > 1 {
		return nil, errors.New("workflow or loop body contains disconnected entry nodes")
	}
	order := p.topologicalOrder()
	if len(order) != len(p.definition.Nodes) {
		return nil, errors.New("workflow contains a cycle or disconnected nodes")
	}

	steps := make([]contracts.PlanStep, 0, len(order))
	for idx, nodeID := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		node := p.nodesByID[nodeID]
		action := proto.CloneOf(node.Action)
		step := contracts.PlanStep{Index: idx, PageID: target.pageID, Metadata: map[string]string{}, NodeID: node.Id, Action: action, Context: executionSettingsToContext(node.ExecutionSettings)}
		if pos := node.Position; pos != nil && (pos.X > 0 || pos.Y > 0) {
			step.SourcePos = map[string]any{"x": max(0, pos.X), "y": max(0, pos.Y)}
		}

		// Resolve navigate node URLs from destinationType: "scenario" format
		if action.GetType() == basactions.ActionType_ACTION_TYPE_NAVIGATE {
			deferResolution := target.deferScenarioURLs && hasTypedScenarioDestination(action)
			if !deferResolution {
				if err := resolveNavigateURL(ctx, &step, target.scenarioRoot); err != nil {
					return nil, fmt.Errorf("failed to resolve navigate URL for node %s: %w", nodeID, err)
				}
			}
		}

		// Resolve @selector/ references in all steps that have selector parameters
		if err := target.resolveSelectors(&step); err != nil {
			return nil, fmt.Errorf("failed to resolve selectors for node %s: %w", nodeID, err)
		}

		for _, edge := range p.outgoing[nodeID] {
			step.Outgoing = append(step.Outgoing, contracts.PlanEdge{
				ID:         edge.Id,
				Target:     edge.Target,
				Condition:  strings.TrimSpace(edge.GetLabel()),
				SourcePort: strings.TrimSpace(edge.GetSourceHandle()),
				TargetPort: strings.TrimSpace(edge.GetTargetHandle()),
			})
		}
		steps = append(steps, step)
	}

	return steps, nil
}

func hasTypedScenarioDestination(action *basactions.ActionDefinition) bool {
	if action == nil || action.GetType() != basactions.ActionType_ACTION_TYPE_NAVIGATE {
		return false
	}
	navigate := action.GetNavigate()
	if navigate == nil || strings.TrimSpace(navigate.GetUrl()) != "" {
		return false
	}
	return navigate.GetDestinationType() == basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO ||
		strings.TrimSpace(navigate.GetScenario()) != ""
}

func (p *planner) topologicalOrder() []string {
	incoming := make(map[string]int, len(p.incomingCount))
	for k, v := range p.incomingCount {
		incoming[k] = v
	}

	queue := make([]string, 0)
	for nodeID, count := range incoming {
		if count == 0 {
			queue = append(queue, nodeID)
		}
	}
	sort.Slice(queue, func(i, j int) bool {
		return p.order[queue[i]] < p.order[queue[j]]
	})

	order := make([]string, 0, len(p.definition.Nodes))
	for len(queue) > 0 {
		nodeID := queue[0]
		queue = queue[1:]
		order = append(order, nodeID)

		for _, edge := range p.outgoing[nodeID] {
			incoming[edge.Target]--
			if incoming[edge.Target] == 0 {
				queue = append(queue, edge.Target)
			}
		}
		if len(queue) > 1 {
			sort.Slice(queue, func(i, j int) bool {
				return p.order[queue[i]] < p.order[queue[j]]
			})
		}
	}

	return order
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func (p *planner) orderedNodes(nodes map[string]*basworkflows.WorkflowNodeV2) []*basworkflows.WorkflowNodeV2 {
	ordered := make([]*basworkflows.WorkflowNodeV2, 0, len(nodes))
	for _, node := range p.definition.Nodes {
		if _, ok := nodes[node.Id]; ok {
			ordered = append(ordered, node)
		}
	}
	return ordered
}

func isLoopBodyEdge(edge *basworkflows.WorkflowEdgeV2) bool {
	return workflows.LoopHandle(edge.GetSourceHandle()) == "body" || workflows.LoopHandle(edge.GetTargetHandle()) == "body"
}

// A port chooses where a return goes. The edge label still decides whether
// to take it. In particular, a true conditional exit must stop this loop.
func loopDirectiveFromEdge(edge *basworkflows.WorkflowEdgeV2) (contracts.PlanEdge, bool) {
	ref := contracts.PlanEdge{
		ID:         edge.Id,
		Condition:  strings.TrimSpace(edge.GetLabel()),
		SourcePort: strings.TrimSpace(edge.GetSourceHandle()),
		TargetPort: strings.TrimSpace(edge.GetTargetHandle()),
	}
	switch workflows.LoopHandle(ref.TargetPort) {
	case "continue":
		ref.Target = actions.LoopContinueTarget
	case "break", "after":
		ref.Target = actions.LoopBreakTarget
	default:
		return contracts.PlanEdge{}, false
	}
	return ref, true
}

// resolveNavigateURL resolves a typed navigate action whose destination is a scenario.
func resolveNavigateURL(ctx context.Context, step *contracts.PlanStep, scenarioRoot string) error {
	if step == nil || step.Action == nil || step.Action.GetType() != basactions.ActionType_ACTION_TYPE_NAVIGATE {
		return nil
	}
	navigate := step.Action.GetNavigate()
	if navigate == nil {
		return fmt.Errorf("navigate action missing navigate parameters")
	}

	// If URL is already set, no resolution needed
	if strings.TrimSpace(navigate.GetUrl()) != "" {
		return nil
	}

	scenarioName := strings.TrimSpace(navigate.GetScenario())
	scenarioPath := strings.TrimSpace(navigate.GetScenarioPath())
	isScenario := navigate.GetDestinationType() == basactions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO || scenarioName != ""

	if !isScenario {
		// Not a scenario destination, no resolution needed
		return nil
	}

	if scenarioName == "" {
		return fmt.Errorf("navigate node with destinationType 'scenario' missing scenario name")
	}
	// Authored scenario assets use @scenario/self for a route back to the scenario
	// whose project root was supplied for this compilation. Resolve that alias
	// through the already-admitted physical root instead of sending the token to
	// lifecycle discovery as if it were a real scenario slug.
	if scenarioName == "@scenario/self" && strings.TrimSpace(scenarioRoot) != "" {
		scenarioName = filepath.Base(filepath.Clean(scenarioRoot))
		if scenarioName == "." || scenarioName == string(filepath.Separator) || scenarioName == "" {
			return fmt.Errorf("navigate node @scenario/self has an invalid scenario root %q", scenarioRoot)
		}
	}

	// Resolve URL via scenarioport package with a timeout to prevent hanging
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var (
		resolvedURL string
		err         error
	)
	if strings.TrimSpace(scenarioRoot) != "" && filepath.Base(filepath.Clean(scenarioRoot)) == scenarioName {
		resolvedURL, _, err = scenarioport.ResolveURLAtPath(ctx, scenarioName, scenarioRoot, scenarioPath)
	} else {
		resolvedURL, _, err = scenarioport.ResolveURL(ctx, scenarioName, scenarioPath)
	}
	if err != nil {
		return fmt.Errorf("failed to resolve URL for scenario %s: %w", scenarioName, err)
	}

	// The resolved target remains in the canonical typed action.
	navigate.Url = resolvedURL

	return nil
}

// loadSelectorManifest loads the selector manifest from ui/src/consts/selectors.manifest.json,
// scoped by the provided manifestRoot (typically a scenario root or bas/ folder).
// It returns the parsed manifest and the path it was read from so callers can
// surface which manifest actually served a resolution.
// Each new compilation sees edits without a service restart.
func loadSelectorManifest(root string) (map[string]interface{}, string, error) {
	manifest, path, err := uiselectors.Load(root)
	if err != nil {
		return nil, path, err
	}
	return normalizeSelectorManifest(manifest), path, nil
}

// normalizeSelectorManifest keeps the execution boundary compatible with
// older scenario manifests that stored selector namespaces at the JSON root.
// The canonical contract is {"selectors":{"namespace.key":{...}}}; legacy
// manifests are flattened here so every caller sees the same namespace.
func normalizeSelectorManifest(manifest map[string]interface{}) map[string]interface{} {
	if manifest == nil {
		return map[string]interface{}{"selectors": map[string]interface{}{}}
	}
	if _, ok := manifest["selectors"].(map[string]interface{}); ok {
		return manifest
	}

	selectors := make(map[string]interface{})
	var flatten func(prefix string, value interface{})
	flatten = func(prefix string, value interface{}) {
		object, ok := value.(map[string]interface{})
		if !ok {
			return
		}
		if _, hasSelector := object["selector"]; hasSelector {
			selectors[prefix] = object
			return
		}
		for key, child := range object {
			if key == "testId" || key == "selector" || key == "description" {
				continue
			}
			childPrefix := key
			if prefix != "" {
				childPrefix = prefix + "." + key
			}
			flatten(childPrefix, child)
		}
	}
	for key, value := range manifest {
		if key == "schemaVersion" || key == "generatedAt" || key == "dynamicSelectors" || key == "_note" {
			continue
		}
		flatten(key, value)
	}

	normalized := make(map[string]interface{}, len(manifest)+1)
	for key, value := range manifest {
		normalized[key] = value
	}
	normalized["selectors"] = selectors
	return normalized
}

// resolveSelectors resolves @selector/ references in selector-bearing typed action
// fields. Expressions are included because evaluate actions may safely embed a
// symbolic selector inside document.querySelector* calls; leaving such a token
// literal reaches the browser as invalid CSS.
func (target *compileTarget) resolveSelectors(step *contracts.PlanStep) error {
	// Leave symbolic selectors intact when a caller deferred target selection.
	if target.selectorRoot == "" || !messageHasSelectorReference(step.Action.ProtoReflect()) {
		return nil
	}
	if target.manifest == nil {
		manifest, path, err := loadSelectorManifest(target.selectorRoot)
		if err != nil {
			return err
		}
		target.manifest = manifest
		target.manifestPath = path
	}
	return resolveMessageSelectors(step.Action.ProtoReflect(), target.manifest, target.selectorRoot, target.manifestPath)
}

func messageHasSelectorReference(message protoreflect.Message) bool {
	found := false
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.IsList() {
			list := value.List()
			for i := 0; i < list.Len(); i++ {
				if field.Kind() == protoreflect.MessageKind && messageHasSelectorReference(list.Get(i).Message()) {
					found = true
					return false
				}
			}
			return !found
		}
		if field.IsMap() {
			return true
		}
		if field.Kind() == protoreflect.MessageKind {
			found = messageHasSelectorReference(value.Message())
			return !found
		}
		if isSelectorField(field) && strings.Contains(value.String(), "@selector/") {
			found = true
			return false
		}
		return true
	})
	return found
}

func resolveMessageSelectors(message protoreflect.Message, manifest map[string]interface{}, manifestRoot, manifestPath string) error {
	var resolveErr error
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.IsList() {
			list := value.List()
			for i := 0; i < list.Len(); i++ {
				if field.Kind() == protoreflect.MessageKind {
					if err := resolveMessageSelectors(list.Get(i).Message(), manifest, manifestRoot, manifestPath); err != nil {
						resolveErr = err
						return false
					}
				}
			}
			return true
		}
		if field.IsMap() {
			return true
		}
		if field.Kind() == protoreflect.MessageKind {
			if err := resolveMessageSelectors(value.Message(), manifest, manifestRoot, manifestPath); err != nil {
				resolveErr = err
				return false
			}
			return true
		}
		if !isSelectorField(field) || field.Kind() != protoreflect.StringKind {
			return true
		}
		original := value.String()
		cleaned := strings.Split(original, " /*dup-")[0]
		resolved, err := resolveSelectorTokens(cleaned, manifest, manifestRoot, manifestPath, field.Name() == "expression")
		if err != nil {
			resolveErr = fmt.Errorf("field %s: %w", field.FullName(), err)
			return false
		}
		if resolved != cleaned {
			message.Set(field, protoreflect.ValueOfString(resolved))
		} else if cleaned != original {
			message.Set(field, protoreflect.ValueOfString(cleaned))
		}
		return true
	})
	return resolveErr
}

func isSelectorField(field protoreflect.FieldDescriptor) bool {
	name := string(field.Name())
	return name == "selector" || strings.HasSuffix(name, "_selector") || name == "expression"
}

// resolveSelectorTokens replaces any @selector/ references embedded in a selector string.
// An unresolved reference is a hard error: forwarding the literal token would only
// surface later as an opaque runtime selector failure inside the browser driver.
func resolveSelectorTokens(selectorRef string, manifest map[string]interface{}, manifestRoot, manifestPath string, expression ...bool) (string, error) {
	resolved := selectorRef
	searchStart := 0
	for {
		idx := strings.Index(resolved[searchStart:], "@selector/")
		if idx == -1 {
			return resolved, nil
		}
		idx += searchStart // Adjust to absolute position
		end := idx + len("@selector/")
		parenDepth := 0
		var quote byte
		for end < len(resolved) {
			ch := resolved[end]
			if quote != 0 {
				if ch == '\\' && end+1 < len(resolved) {
					end += 2
					continue
				}
				if ch == quote {
					quote = 0
				}
				end++
				continue
			}
			switch ch {
			case '\'', '"', '`':
				if parenDepth == 0 {
					goto tokenComplete
				}
				quote = ch
			case '(':
				parenDepth++
			case ')':
				if parenDepth == 0 {
					goto tokenComplete
				}
				parenDepth--
			case ' ', ',':
				if parenDepth == 0 {
					goto tokenComplete
				}
			}
			if parenDepth == 0 && (ch == ';' || ch == '!') {
				break
			}
			end++
		}
	tokenComplete:
		token := resolved[idx:end]
		replacement := uiselectors.ResolveReference(token, manifest)
		if replacement == "" {
			selectorCount := 0
			if selectors, ok := manifest["selectors"].(map[string]interface{}); ok {
				selectorCount = len(selectors)
			}
			logrus.WithFields(logrus.Fields{
				"token":          token,
				"manifest_root":  manifestRoot,
				"manifest_path":  manifestPath,
				"selector_count": selectorCount,
			}).Warn("resolveSelectorTokens: unresolved @selector/ reference")
			return "", fmt.Errorf(
				"unresolved selector reference %q: not present in manifest %s (%d selectors, manifest root %q); "+
					"check that the selector key exists in the target scenario's ui/src/consts/selectors.manifest.json "+
					"and that execution parameter project_root is an absolute path to that scenario",
				token, manifestPath, selectorCount, manifestRoot)
		}
		if len(expression) > 0 && expression[0] {
			if idx == 0 || end >= len(resolved) || (resolved[idx-1] != '\'' && resolved[idx-1] != '"' && resolved[idx-1] != '`') || resolved[end] != resolved[idx-1] {
				return "", fmt.Errorf("selector references in expressions must occupy a complete quoted string")
			}
			replacement = uiselectors.EscapeExpressionSelector(replacement, resolved[idx-1])
		}
		resolved = resolved[:idx] + replacement + resolved[end:]
		// Adjust search position to account for replacement length difference
		searchStart = idx + len(replacement)
	}
}
