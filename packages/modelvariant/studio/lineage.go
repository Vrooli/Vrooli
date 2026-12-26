package studio

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
)

// Lineage is the derived provenance graph for the transformation plane. It is
// assembled from durable owner records; it is not a second registry.
type Lineage struct {
	Nodes []LineageNode `json:"nodes"`
	Edges []LineageEdge `json:"edges"`
}

// LineageNode is one artifact or decision in the graph.
type LineageNode struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	State  string `json:"state,omitempty"`
	Role   string `json:"role,omitempty"`
}

// LineageEdge is a directional provenance relationship.
type LineageEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label"`
}

var lineageKindOrder = map[string]int{
	"base": 0, "dataset": 1, "recipe": 2, "job": 3,
	"evaluation": 4, "adapter": 5, "variant": 6, "serving": 7,
}

// BuildLineage derives the graph from jobs, the variant catalog, text
// adapters, and serving plans. Inputs may be partial; an empty graph is valid.
func BuildLineage(jobs []modelvariant.JobRecord, index variantcatalog.Index, adapters []adaptercatalog.Adapter, serving []ServingItem) Lineage {
	nodes := map[string]LineageNode{}
	edges := map[string]LineageEdge{}
	addNode := func(node LineageNode) {
		if strings.TrimSpace(node.ID) == "" {
			return
		}
		if existing, ok := nodes[node.ID]; ok {
			if existing.Label == "" {
				existing.Label = node.Label
			}
			if existing.Detail == "" {
				existing.Detail = node.Detail
			}
			if existing.State == "" {
				existing.State = node.State
			}
			if existing.Role == "" {
				existing.Role = node.Role
			}
			nodes[node.ID] = existing
			return
		}
		nodes[node.ID] = node
	}
	addEdge := func(from, to, label string) {
		if from == "" || to == "" || from == to {
			return
		}
		key := from + "\x00" + to + "\x00" + label
		edges[key] = LineageEdge{From: from, To: to, Label: label}
	}
	baseNode := func(modelID, digest string) string {
		modelID = strings.TrimSpace(modelID)
		if modelID == "" {
			modelID = "unknown-base"
		}
		id := "base:" + modelID + "@" + short(digest)
		addNode(LineageNode{ID: id, Kind: "base", Label: modelID, Detail: short(digest)})
		return id
	}

	jobNodes := map[string]bool{}
	for _, job := range jobs {
		plan := job.Plan
		digest := plan.PrimaryInputSHA()
		if plan.BaseRuntimeIdentity != nil && plan.BaseRuntimeIdentity.ArtifactSHA != "" {
			digest = plan.BaseRuntimeIdentity.ArtifactSHA
		}
		baseID := baseNode(plan.Base.ModelID, digest)
		addNode(LineageNode{
			ID: "job:" + job.JobID, Kind: "job", Label: job.JobID, State: string(job.State),
			Role: plan.Role, Detail: plan.Recipe.ID + " · " + short(job.PlanSHA256),
		})
		jobNodes[job.JobID] = true
		addEdge(baseID, "job:"+job.JobID, "provides")

		if plan.Dataset != nil {
			datasetID := "dataset:" + plan.Dataset.ID + "@" + short(plan.Dataset.Revision)
			addNode(LineageNode{
				ID: datasetID, Kind: "dataset", Label: plan.Dataset.ID,
				Detail: plan.Dataset.Split + " · " + fmt.Sprintf("%d files", len(plan.Dataset.Files)),
			})
			addEdge(datasetID, "job:"+job.JobID, "trains on")
		}
		recipeID := "recipe:" + plan.Recipe.ID
		label := plan.Recipe.DisplayName
		if label == "" {
			label = plan.Recipe.ID
		}
		addNode(LineageNode{ID: recipeID, Kind: "recipe", Label: label, Detail: string(plan.Recipe.Kind) + " · " + plan.Recipe.Engine})
		addEdge(recipeID, "job:"+job.JobID, "runs")

		evaluationID := "evaluation:" + plan.Evaluation.SuiteID + "@" + short(plan.Evaluation.SuiteRevision)
		detail := plan.Evaluation.PrimaryMetric
		if job.Result != nil && job.Result.Evaluation != nil {
			eval := *job.Result.Evaluation
			if base, ok := eval.BaseMetrics[plan.Evaluation.PrimaryMetric]; ok {
				if candidate, ok := eval.CandidateMetrics[plan.Evaluation.PrimaryMetric]; ok {
					detail = fmt.Sprintf("%s %.4g → %.4g", plan.Evaluation.PrimaryMetric, base, candidate)
				}
			}
		}
		addNode(LineageNode{ID: evaluationID, Kind: "evaluation", Label: plan.Evaluation.SuiteID, Detail: detail})
		addEdge("job:"+job.JobID, evaluationID, "graded by")
	}

	variantNodes := map[string]bool{}
	for _, variant := range index.Variants {
		variantNodes[variant.ID] = true
		addNode(LineageNode{
			ID: "variant:" + variant.ID, Kind: "variant", Label: variant.ID, Role: variant.Role,
			State: variant.State, Detail: variant.Recipe,
		})
		if jobNodes[variant.JobID] {
			addEdge("job:"+variant.JobID, "variant:"+variant.ID, "promoted as")
		}
	}

	for _, adapter := range adapters {
		addNode(LineageNode{
			ID: "adapter:" + adapter.ID, Kind: "adapter", Label: adapter.ID,
			State: readyState(adapter.Ready), Detail: string(adapter.Kind) + " · " + adapter.Format,
		})
		if jobNodes[adapter.JobID] {
			addEdge("job:"+adapter.JobID, "adapter:"+adapter.ID, "emits")
		}
		if variantNodes[adapter.VariantID] {
			addEdge("variant:"+adapter.VariantID, "adapter:"+adapter.ID, "packages")
		}
		baseID := baseNode(adapter.BaseModelID, adapter.BaseDigest)
		addEdge(baseID, "adapter:"+adapter.ID, "binds")
	}

	for _, item := range serving {
		state := "planned"
		if item.RolledBack {
			state = "rolled back"
		} else if item.Applied {
			state = "applied"
		}
		id := "serving:" + item.Target + ":" + item.Role
		addNode(LineageNode{ID: id, Kind: "serving", Label: item.Role + " @ " + item.Target, Role: item.Role, State: state, Detail: item.Model})
		if variantNodes[item.VariantID] {
			addEdge("variant:"+item.VariantID, id, "applied as")
		}
	}

	lineage := Lineage{Nodes: make([]LineageNode, 0, len(nodes)), Edges: make([]LineageEdge, 0, len(edges))}
	for _, node := range nodes {
		lineage.Nodes = append(lineage.Nodes, node)
	}
	sort.Slice(lineage.Nodes, func(i, j int) bool {
		left, right := lineageKindOrder[lineage.Nodes[i].Kind], lineageKindOrder[lineage.Nodes[j].Kind]
		if left == right {
			return lineage.Nodes[i].ID < lineage.Nodes[j].ID
		}
		return left < right
	})
	for _, edge := range edges {
		lineage.Edges = append(lineage.Edges, edge)
	}
	sort.Slice(lineage.Edges, func(i, j int) bool {
		if lineage.Edges[i].From == lineage.Edges[j].From {
			return lineage.Edges[i].To < lineage.Edges[j].To
		}
		return lineage.Edges[i].From < lineage.Edges[j].From
	})
	return lineage
}

func readyState(ready bool) string {
	if ready {
		return "ready"
	}
	return "not ready"
}

func renderLineage(w io.Writer, lineage Lineage) error {
	if _, err := fmt.Fprintln(w, "\nLINEAGE"); err != nil {
		return err
	}
	if len(lineage.Nodes) == 0 {
		_, err := fmt.Fprintln(w, "  none")
		return err
	}
	byID := map[string]LineageNode{}
	incoming := map[string]bool{}
	children := map[string][]LineageEdge{}
	for _, node := range lineage.Nodes {
		byID[node.ID] = node
	}
	for _, edge := range lineage.Edges {
		children[edge.From] = append(children[edge.From], edge)
		incoming[edge.To] = true
	}
	for from := range children {
		sort.Slice(children[from], func(i, j int) bool { return children[from][i].To < children[from][j].To })
	}
	roots := make([]string, 0)
	for _, node := range lineage.Nodes {
		if !incoming[node.ID] {
			roots = append(roots, node.ID)
		}
	}
	visited := map[string]bool{}
	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		if depth > 6 || visited[id] {
			return
		}
		visited[id] = true
		node := byID[id]
		detail := ""
		if node.Detail != "" {
			detail = " · " + node.Detail
		}
		state := ""
		if node.State != "" {
			state = " [" + node.State + "]"
		}
		if _, err := fmt.Fprintf(w, "%s%s (%s)%s%s\n", strings.Repeat("  ", depth+1), node.Label, node.Kind, state, detail); err != nil {
			return
		}
		for _, edge := range children[id] {
			if _, err := fmt.Fprintf(w, "%s↳ %s\n", strings.Repeat("  ", depth+2), edge.Label); err != nil {
				return
			}
			walk(edge.To, depth+2)
		}
	}
	for _, id := range roots {
		walk(id, 0)
	}
	// A cycle or an orphaned component should still be visible.
	for _, node := range lineage.Nodes {
		if !visited[node.ID] {
			walk(node.ID, 0)
		}
	}
	return nil
}
