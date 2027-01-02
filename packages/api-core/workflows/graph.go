package workflows

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

// sequenceEdges interprets the ordered node list of an authored document
// which omits edges. An explicit graph, even an empty one, is never repaired.
// Branches and loops need authored transitions, so leave them for CheckGraph.
func sequenceEdges(nodes []any) []any {
	if len(nodes) < 2 {
		return nil
	}
	edges := make([]any, 0, len(nodes)-1)
	var previous string
	for _, raw := range nodes {
		node, _ := raw.(map[string]any)
		id, _ := node["id"].(string)
		action, _ := node["action"].(map[string]any)
		if id == "" || action == nil || action["conditional"] != nil || action["loop"] != nil {
			return nil
		}
		switch actionType(action["type"]) {
		case actions.ActionType_ACTION_TYPE_UNSPECIFIED, actions.ActionType_ACTION_TYPE_CONDITIONAL, actions.ActionType_ACTION_TYPE_LOOP:
			return nil
		}
		if previous != "" {
			edges = append(edges, map[string]any{"source": previous, "target": id})
		}
		previous = id
	}
	return edges
}

func actionType(value any) actions.ActionType {
	if name, ok := value.(string); ok {
		return actions.ActionType(actions.ActionType_value[name])
	}
	var n int64
	switch v := value.(type) {
	case json.Number:
		n, _ = strconv.ParseInt(string(v), 10, 32)
	case float64:
		n = int64(v)
	case int:
		n = int64(v)
	case int32:
		n = int64(v)
	case actions.ActionType:
		return v
	}
	return actions.ActionType(n)
}

// LoopHandle returns the semantic port of a loop edge in an authored graph.
// Use the same vocabulary for graph validation and loop body compilation.
func LoopHandle(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "loopbody", "loop_body", "body":
		return "body"
	case "loopcontinue", "loop_continue", "continue":
		return "continue"
	case "loopbreak", "loop_break", "break":
		return "break"
	case "loopafter", "loop_after", "loop_next", "after":
		return "after"
	default:
		return ""
	}
}

// Each executable outcome must have a single destination. The executor
// compares condition labels case-insensitively and uses any custom label on
// an ordinary action as the default forward branch.
func branchKey(kind actions.ActionType, edge *workflowv1.WorkflowEdgeV2) (string, error) {
	label := strings.ToLower(strings.TrimSpace(edge.GetLabel()))
	if kind == actions.ActionType_ACTION_TYPE_LOOP &&
		(LoopHandle(edge.GetSourceHandle()) == "body" || LoopHandle(edge.GetTargetHandle()) == "body") {
		return "body", nil
	}
	if kind == actions.ActionType_ACTION_TYPE_CONDITIONAL {
		switch label {
		case "true", "if true", "if_true", "yes", "success", "ok", "pass":
			return "true", nil
		case "false", "if false", "if_false", "no", "fail", "failure":
			return "false", nil
		case "error":
			return "failure", nil
		default:
			return "", fmt.Errorf("conditional node %q needs a true, false or error edge label", edge.GetSource())
		}
	}
	switch label {
	case "failure", "error", "fail":
		return "failure", nil
	}
	return "success", nil
}

// CheckGraph requires one entry and a complete traversal of the authored
// graph. Ignore explicit returns to loop owners when counting dependencies.
// Empty definitions are drafts. Execution owners separately require actions.
func CheckGraph(def *workflowv1.WorkflowDefinitionV2) error {
	_, err := checkGraph(def)
	return err
}

type workflowGraph struct {
	entry    string
	nodes    map[string]*workflowv1.WorkflowNodeV2
	branches map[[2]string]string
}

func checkGraph(def *workflowv1.WorkflowDefinitionV2) (*workflowGraph, error) {
	nodes := def.GetNodes()
	if len(nodes) == 0 && len(def.GetEdges()) == 0 {
		return nil, nil
	}
	byID := make(map[string]*workflowv1.WorkflowNodeV2, len(nodes))
	for _, node := range nodes {
		id := node.GetId()
		if strings.TrimSpace(id) == "" || id != strings.TrimSpace(id) {
			return nil, fmt.Errorf("workflow node requires an exact nonempty id")
		}
		if _, duplicate := byID[id]; duplicate {
			return nil, fmt.Errorf("duplicate workflow node %q", id)
		}
		byID[id] = node
	}
	incoming := make(map[string]int, len(nodes))
	next := make(map[string][]string, len(nodes))
	edgeIDs := make(map[string]bool, len(def.GetEdges()))
	branches := make(map[[2]string]string, len(def.GetEdges()))
	for _, edge := range def.GetEdges() {
		source, target := edge.GetSource(), edge.GetTarget()
		if byID[source] == nil || byID[target] == nil {
			return nil, fmt.Errorf("workflow edge %q references an unknown node (%q to %q)", edge.GetId(), source, target)
		}
		if id := edge.GetId(); id != "" {
			if edgeIDs[id] {
				return nil, fmt.Errorf("duplicate workflow edge %q", id)
			}
			edgeIDs[id] = true
		}
		branch, err := branchKey(byID[source].GetAction().GetType(), edge)
		if err != nil {
			return nil, err
		}
		key := [2]string{source, branch}
		if branches[key] != "" {
			return nil, fmt.Errorf("ambiguous %s branch from workflow node %q", branch, source)
		}
		branches[key] = target
		if byID[target].GetAction().GetType() == actions.ActionType_ACTION_TYPE_LOOP {
			switch LoopHandle(edge.GetTargetHandle()) {
			case "continue", "break", "after":
				continue
			}
		}
		next[source] = append(next[source], target)
		incoming[target]++
	}
	queue := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if incoming[node.Id] == 0 {
			queue = append(queue, node.Id)
		}
	}
	if len(queue) == 0 {
		return nil, fmt.Errorf("workflow contains a cycle and no entry")
	}
	if len(queue) != 1 {
		return nil, fmt.Errorf("workflow needs one connected entry, found %d. Define explicit edges for branches and loops", len(queue))
	}
	for i := 0; i < len(queue); i++ {
		for _, target := range next[queue[i]] {
			incoming[target]--
			if incoming[target] == 0 {
				queue = append(queue, target)
			}
		}
	}
	if len(queue) != len(nodes) {
		return nil, fmt.Errorf("workflow contains a cycle or disconnected actions")
	}
	return &workflowGraph{entry: queue[0], nodes: byID, branches: branches}, nil
}
