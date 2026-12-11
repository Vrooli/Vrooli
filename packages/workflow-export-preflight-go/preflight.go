// Package workflowpreflight checks the structure of an exported workflow without
// loading the rehearsal executor or connecting to a target.
package workflowpreflight

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

type Catalog struct {
	Reference string               `json:"reference"`
	Versions  map[string][]float64 `json:"versions"`
}

type Finding struct {
	Path       string `json:"path"`
	Message    string `json:"message"`
	NextAction string `json:"next_action"`
}

type Report struct {
	Reference        string    `json:"catalog_reference"`
	StructureOK      bool      `json:"structure_ok"`
	TargetStatus     string    `json:"target_status"`
	TargetNextAction string    `json:"target_next_action"`
	Findings         []Finding `json:"findings"`
}

type Document struct {
	JSON    map[string]any
	Pointer string
}

// Documents resolves the export envelopes supported by the rehearsal owner.
func Documents(root map[string]any, prefix string) ([]Document, error) {
	if bundle, ok := root["workflows"].([]any); ok {
		if len(bundle) == 0 || len(bundle) > 64 {
			return nil, fmt.Errorf("bundle must contain 1 to 64 workflows")
		}
		docs := make([]Document, 0, len(bundle))
		for index, row := range bundle {
			doc, ok := row.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("each workflow must be an object")
			}
			docs = append(docs, Document{doc, fmt.Sprintf("%s/workflows/%d", prefix, index)})
		}
		return docs, nil
	}
	return []Document{{root, prefix}}, nil
}

func Root(document map[string]any) (map[string]any, string) {
	if nested, ok := document["workflow"].(map[string]any); ok {
		return nested, "/workflow"
	}
	return document, ""
}

func pointerToken(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "~", "~0"), "/", "~1")
}

// FirstDanglingConnection is shared by local preflight and simulator import.
func FirstDanglingConnection(raw any, prefix string, known func(string) bool) *Finding {
	connections, _ := raw.(map[string]any)
	lookup := func(keys map[string]any) []string {
		names := make([]string, 0, len(keys))
		for name := range keys {
			names = append(names, name)
		}
		sort.Strings(names)
		return names
	}
	finding := func(path, endpoint, role string) *Finding {
		return &Finding{Path: path, Message: fmt.Sprintf("connection %s %q does not name a node", role, endpoint),
			NextAction: "Compare the connection endpoints with the exported node names. Retarget the reference only after confirming the intended node."}
	}
	for _, source := range lookup(connections) {
		path := prefix + "/connections/" + pointerToken(source)
		if !known(source) {
			return finding(path, source, "source")
		}
		entry, _ := connections[source].(map[string]any)
		for _, kind := range lookup(entry) {
			outputs, _ := entry[kind].([]any)
			for port, rawTargets := range outputs {
				targets, _ := rawTargets.([]any)
				for index, rawLink := range targets {
					link, _ := rawLink.(map[string]any)
					destination, _ := link["node"].(string)
					if !known(destination) {
						return finding(fmt.Sprintf("%s/%s/%d/%d/node", path, pointerToken(kind), port, index), destination, "destination")
					}
				}
			}
		}
	}
	return nil
}

func Inspect(exportJSON string, catalog Catalog) Report {
	result := Report{
		Reference: catalog.Reference, TargetStatus: "unknown", Findings: []Finding{},
		TargetNextAction: "Review the target version, installed node inventory and project dependencies from an authorized read-only inventory before import.",
	}
	invalid := func(path, message string) Report {
		result.Findings = append(result.Findings, Finding{
			Path: path, Message: message, NextAction: "Review the cited field in the export before attempting import.",
		})
		return result
	}
	var document map[string]any
	if len(exportJSON) == 0 || len(exportJSON) > 512*1024 ||
		json.Unmarshal([]byte(exportJSON), &document) != nil || document == nil {
		return invalid("workflow_json", "the export must be a JSON object of at most 512 KiB")
	}
	root, prefix := Root(document)
	workflows, err := Documents(root, prefix)
	if err != nil {
		return invalid(prefix+"/workflows", err.Error())
	}
	for _, workflow := range workflows {
		nodes, ok := workflow.JSON["nodes"].([]any)
		if !ok || len(nodes) == 0 || len(nodes) > 256 {
			return invalid(workflow.Pointer+"/nodes", "n8n workflow must contain 1 to 256 nodes")
		}
		names := make(map[string]bool, len(nodes))
		for i, row := range nodes {
			node, _ := row.(map[string]any)
			name, _ := node["name"].(string)
			kind, _ := node["type"].(string)
			if kind == "n8n-nodes-base.stickyNote" {
				continue
			}
			path := fmt.Sprintf("%s/nodes/%d", workflow.Pointer, i)
			if name == "" || kind == "" || names[name] {
				return invalid(path, "executable nodes require a type and unique name")
			}
			names[name] = true
			id, _ := node["id"].(string)
			if strings.TrimSpace(id) == "" {
				id = fmt.Sprintf("node-%d", i+1)
			}
			if names["id:"+id] {
				return invalid(path+"/id", "node IDs must be unique")
			}
			names["id:"+id] = true
			versions := catalog.Versions[kind]
			version, numeric := node["typeVersion"].(float64)
			if len(versions) == 0 {
				result.Findings = append(result.Findings, Finding{path + "/typeVersion", "node type is outside the supplied reference catalog",
					"Check the node against a versioned catalog covering that type."})
			} else if !numeric || !slices.Contains(versions, version) {
				result.Findings = append(result.Findings, Finding{path + "/typeVersion",
					fmt.Sprintf("node version %v is unsupported by supplied reference %s for %s", node["typeVersion"], catalog.Reference, kind),
					"Check which version the intended node requires and review its migration or re-export path before changing the export."})
			}
		}
		if unresolved := FirstDanglingConnection(workflow.JSON["connections"], workflow.Pointer, func(name string) bool { return names[name] }); unresolved != nil {
			result.Findings = append(result.Findings, *unresolved)
			return result
		}
	}
	result.StructureOK = true
	return result
}
