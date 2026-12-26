package workflow

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/workflows"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/encoding/protojson"
)

// workflowSource is the catalog and graph selected from one immutable read.
// Project sync must deduplicate the same document it converts.
type workflowSource struct {
	document                  workflows.Document
	name, folder, description string
	tags                      []string
	native                    bool
}

func inspectWorkflow(content []byte, rel string) (workflowSource, error) {
	doc, err := workflows.ResolveDocumentJSON(content)
	if err != nil {
		return workflowSource{}, err
	}
	if !hasNodesArray(doc.Definition) {
		return workflowSource{}, errors.New("workflow requires a nodes array")
	}
	id, _ := doc.Catalog["id"].(string)
	_, parseErr := uuid.Parse(id)
	source := workflowSource{document: doc, native: parseErr == nil, folder: inferFolderPath(rel)}
	source.name, source.description, source.tags = extractMetadata(doc.Catalog, rel)
	return source, nil
}

// hasNodesArray checks if a map contains a "nodes" key with an array value.
func hasNodesArray(content map[string]any) bool {
	if nodes, ok := content["nodes"]; ok {
		if _, isArray := nodes.([]any); isArray {
			return true
		}
	}
	return false
}

func (source workflowSource) summary(projectID uuid.UUID, known map[string]*database.WorkflowIndex) (*basapi.WorkflowSummary, error) {
	graph, err := buildFlowDefinition(source.document)
	if err != nil {
		return nil, fmt.Errorf("build flow definition: %w", err)
	}
	id := uuid.New()
	if previous := known[WorkflowNameKey(projectID, source.name, normalizeFolderPath(source.folder))]; previous != nil {
		id = previous.ID
	}
	now := autocontracts.NowTimestamp()
	return &basapi.WorkflowSummary{
		Id: id.String(), ProjectId: projectID.String(), Name: source.name, FolderPath: source.folder,
		Description: source.description, Tags: source.tags, Version: 1, CreatedAt: now, UpdatedAt: now, FlowDefinition: graph,
	}, nil
}

// extractMetadata extracts name, description, and tags from workflow JSON.
// Handles both external format (metadata object) and flat format.
func extractMetadata(raw map[string]any, fallbackPath string) (name, description string, tags []string) {
	// Try metadata object first (external format)
	if meta, ok := raw["metadata"].(map[string]any); ok {
		name = strings.TrimSpace(anyToString(meta["name"]))
		description = strings.TrimSpace(anyToString(meta["description"]))

		// Extract labels as tags
		if labels, ok := meta["labels"].(map[string]any); ok {
			for k, v := range labels {
				tag := fmt.Sprintf("%s:%s", k, anyToString(v))
				tags = append(tags, tag)
			}
			slices.Sort(tags)
		}
	}

	// Try flat fields (partial native format)
	if name == "" {
		name = strings.TrimSpace(anyToString(raw["name"]))
	}
	if description == "" {
		description = strings.TrimSpace(anyToString(raw["description"]))
	}
	if len(tags) == 0 {
		tags = stringSliceFromAny(raw["tags"])
	}

	// Fallback to filename if no name found
	if name == "" {
		base := filepath.Base(fallbackPath)
		name = strings.TrimSuffix(base, filepath.Ext(base))
		// Also remove typed suffixes like .action, .flow, .case
		name = strings.TrimSuffix(name, ".action")
		name = strings.TrimSuffix(name, ".flow")
		name = strings.TrimSuffix(name, ".case")
	}

	return name, description, tags
}

// External sources can carry summary attributes alongside a bare graph.
// Nested definitions are already separated from their summary by the reader.
func buildFlowDefinition(document workflows.Document) (*basworkflows.WorkflowDefinitionV2, error) {
	// Bare graphs and their catalog share the same source map. Strip summary
	// fields and normalize viewport settings only on the execution copy.
	graph := maps.Clone(document.Definition)
	if !document.Envelope {
		for _, key := range []string{"id", "project_id", "projectId", "name", "description", "folder_path", "folderPath", "tags", "version", "created_at", "updated_at", "createdAt", "updatedAt"} {
			delete(graph, key)
		}
	}
	if settings, ok := graph["settings"].(map[string]any); ok {
		graph["settings"] = maps.Clone(settings)
		NormalizeWorkflowSettings(graph)
	}
	return workflows.DecodeDefinition(graph)
}

// inferFolderPath derives a logical folder path from the source file's directory.
// For example: "actions/dismiss-tutorial.json" -> "/actions"
func inferFolderPath(sourceRelPath string) string {
	dir := filepath.Dir(sourceRelPath)
	if dir == "" || dir == "." {
		return defaultWorkflowFolder
	}

	// Normalize to forward slashes and ensure leading slash
	normalized := strings.ReplaceAll(dir, "\\", "/")
	if !strings.HasPrefix(normalized, "/") {
		normalized = "/" + normalized
	}

	return normalized
}

// WriteWorkflowInPlace writes a workflow to the exact path specified, overwriting the original file.
// This is used for in-place conversion of external workflow formats.
func WriteWorkflowInPlace(absPath string, workflow *basapi.WorkflowSummary) error {
	if workflow == nil {
		return errors.New("workflow is nil")
	}

	// ProtoJSON omits an empty repeated field. Never serialize a typed
	// disconnected graph as a new ordered sequence on the next read.
	if err := workflows.CheckGraph(workflow.GetFlowDefinition()); err != nil {
		return err
	}
	raw, err := protojson.MarshalOptions{UseProtoNames: true, Indent: "  "}.Marshal(workflow)
	if err != nil {
		return fmt.Errorf("marshal workflow: %w", err)
	}
	if err := corestorage.WriteFileAtomic(absPath, raw, 0o644); err != nil {
		return fmt.Errorf("write workflow in place: %w", err)
	}

	return nil
}
