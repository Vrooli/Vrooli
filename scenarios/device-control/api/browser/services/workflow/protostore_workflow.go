package workflow

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/workflows"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	recorded "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/encoding/protojson"
)

// ReadWorkflowSummaryFile resolves a project file without modifying its bytes.
func ReadWorkflowSummaryFile(ctx context.Context, project *database.ProjectIndex, absPath string) (*basapi.WorkflowSummary, error) {
	if project == nil {
		return nil, errors.New("project is nil")
	}
	rel, err := filepath.Rel(project.FolderPath, absPath)
	if err != nil {
		return nil, err
	}
	return readWorkflowAt(ctx, project.FolderPath, rel, project.ID, uuid.Nil)
}

// An index owns the identity of a persisted invocation. For path-only children
// without an ID, derive a stable one for recursion checks within that root.
func readWorkflowAt(ctx context.Context, root, rel string, projectID, indexedID uuid.UUID) (*basapi.WorkflowSummary, error) {
	raw, err := readSourceFile(ctx, root, rel)
	if err != nil {
		return nil, err
	}
	summary, err := decodeWorkflowSummary(raw, rel, projectID)
	if err != nil {
		return nil, err
	}
	if indexedID != uuid.Nil {
		if summary.Id != "" {
			sourceID, err := uuid.Parse(summary.Id)
			if err != nil || sourceID != indexedID {
				return nil, fmt.Errorf("workflow file %s does not match indexed workflow %s", rel, indexedID)
			}
		}
		summary.Id = indexedID.String()
	} else if summary.Id == "" {
		path := filepath.Clean(rel)
		if projectID == uuid.Nil {
			path = filepath.Join(root, path)
		}
		summary.Id = uuid.NewSHA1(projectID, []byte(filepath.ToSlash(path))).String()
	}
	return summary, nil
}

// Limit individual documents to the catalog's maximum input size.
func readSourceFile(ctx context.Context, root, rel string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(root) {
		return nil, errors.New("project_root must be absolute path")
	}
	if !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("invalid document path: %q", rel)
	}
	files, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open document root: %w", err)
	}
	defer files.Close()
	info, err := files.Lstat(rel)
	if err != nil {
		return nil, fmt.Errorf("stat document: %w", err)
	}
	const maxDocumentBytes = 32 << 20
	if !info.Mode().IsRegular() || info.Size() > maxDocumentBytes {
		return nil, errors.New("document must be a regular file within the catalog size limit")
	}
	f, err := files.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("open document: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxDocumentBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	if len(raw) > maxDocumentBytes {
		return nil, errors.New("document exceeds catalog size limit")
	}
	return raw, nil
}

func decodeWorkflowSummary(raw []byte, rel string, projectID uuid.UUID) (*basapi.WorkflowSummary, error) {
	var err error
	// Preferred: protojson WorkflowSummary.
	var pb basapi.WorkflowSummary
	if err := protojson.Unmarshal(raw, &pb); err == nil && pb.Id != "" {
		if def := pb.GetFlowDefinition(); len(def.GetNodes()) > 1 && len(def.GetEdges()) == 0 {
			// A repeated field loses presence information in typed form.
			// Only a source which omits edges can declare an ordered list.
			pb.FlowDefinition, err = workflows.DecodeDefinitionJSON(raw)
			if err != nil {
				return nil, err
			}
		} else if err := workflows.CheckGraph(def); err != nil {
			return nil, err
		}
		return &pb, nil
	}

	// Fallback: parse flexible JSON and convert to proto (handles non-protojson files).
	document, err := workflows.ResolveDocumentJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid workflow JSON in %s: %w", rel, err)
	}

	converted, err := authoredWorkflowSummary(projectID, document)
	if err != nil {
		return nil, fmt.Errorf("workflow file %s: %w", rel, err)
	}

	return converted, nil
}

// authoredWorkflowSummary accepts a bare V2 graph or an authored envelope.
func authoredWorkflowSummary(projectID uuid.UUID, document workflows.Document) (*basapi.WorkflowSummary, error) {
	payload := document.Catalog
	idStr, _ := payload["id"].(string)
	idStr = strings.TrimSpace(idStr)
	if idStr != "" {
		parsed, err := uuid.Parse(idStr)
		if err != nil {
			return nil, fmt.Errorf("invalid workflow id: %w", err)
		}
		idStr = parsed.String()
	}

	name := strings.TrimSpace(anyToString(payload["name"]))
	if name == "" {
		name = "workflow"
	}
	folderPath := normalizeFolderPath(cmp.Or(anyToString(payload["folder_path"]), anyToString(payload["folderPath"])))
	description := strings.TrimSpace(anyToString(payload["description"]))
	tags := stringSliceFromAny(payload["tags"])
	version := int32(parseFlexibleInt(payload["version"]))
	if version <= 0 {
		version = 1
	}

	def, err := buildFlowDefinition(document)
	if err != nil {
		return nil, fmt.Errorf("build flow definition: %w", err)
	}

	now := autocontracts.NowTimestamp()
	createdAt := now
	updatedAt := now
	if ts := cmp.Or(anyToString(payload["created_at"]), anyToString(payload["createdAt"])); ts != "" {
		if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
			createdAt = autocontracts.TimeToTimestamp(parsed)
		}
	}
	if ts := cmp.Or(anyToString(payload["updated_at"]), anyToString(payload["updatedAt"])); ts != "" {
		if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
			updatedAt = autocontracts.TimeToTimestamp(parsed)
		}
	}

	var projectKey string
	if projectID != uuid.Nil {
		projectKey = projectID.String()
	}
	return &basapi.WorkflowSummary{
		Id:             idStr,
		ProjectId:      projectKey,
		Name:           name,
		FolderPath:     folderPath,
		Description:    description,
		Tags:           tags,
		Version:        version,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		FlowDefinition: def,
	}, nil
}

// WriteWorkflowSummaryFile persists a WorkflowSummary as a .workflow.json
// file under the project root. preferredRel, when non-empty, is treated
// as a project-root-relative path (matching WorkflowIndex.FilePath and
// the relPath produced by sync). Returning to ProjectWorkflowsDir-relative
// here causes path doubling on every round-trip (workflows/workflows/...
// recursion), so the two relativity spaces are kept aligned in this
// function and in desiredWorkflowSummaryFilePath.
func WriteWorkflowSummaryFile(project *database.ProjectIndex, wf *basapi.WorkflowSummary, preferredRel string) (absPath string, relPath string, err error) {
	if project == nil {
		return "", "", errors.New("project is nil")
	}
	if wf == nil {
		return "", "", errors.New("workflow is nil")
	}

	if _, err := recorded.RecordedInputs(wf.GetFlowDefinition()); err != nil {
		return "", "", err
	}
	abs, rel := desiredWorkflowSummaryFilePath(project, wf)
	targetAbs := abs
	targetRel := rel
	if trimmed := strings.TrimSpace(preferredRel); trimmed != "" {
		// preferredRel is project-root-relative; honor it verbatim.
		cleanRel := filepath.ToSlash(filepath.Clean(trimmed))
		targetAbs = filepath.Join(project.FolderPath, filepath.FromSlash(cleanRel))
		targetRel = cleanRel
	}

	if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
		return "", "", fmt.Errorf("failed to create workflow directory: %w", err)
	}

	if err := WriteWorkflowInPlace(targetAbs, wf); err != nil {
		return "", "", err
	}
	return targetAbs, filepath.ToSlash(targetRel), nil
}

// desiredWorkflowSummaryFilePath returns the canonical absolute path and
// project-root-relative path for a workflow summary. The relative path
// always includes the leading "workflows/" segment so it round-trips
// cleanly through WorkflowIndex.FilePath, which is project-root-relative
// per sync.go's filepath.Rel(projectRoot, path) contract.
func desiredWorkflowSummaryFilePath(project *database.ProjectIndex, wf *basapi.WorkflowSummary) (absPath string, relPath string) {
	folder := normalizeFolderPath(wf.FolderPath)
	subdir := workflowsSubdir(folder)
	slug := sanitizeWorkflowSlug(wf.Name)
	id, _ := uuid.Parse(wf.Id)
	fileName := fmt.Sprintf("%s--%s%s", slug, shortID(id), workflowFileExt)
	baseDir := ProjectWorkflowsDir(project)
	rootRelDir := workflowDirectoryName // "workflows"
	if subdir != "" {
		return filepath.Join(baseDir, subdir, fileName), filepath.ToSlash(filepath.Join(rootRelDir, subdir, fileName))
	}
	return filepath.Join(baseDir, fileName), filepath.ToSlash(filepath.Join(rootRelDir, fileName))
}
