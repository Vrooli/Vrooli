package workspaces

import (
	"fmt"
	"path/filepath"

	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	"google.golang.org/protobuf/encoding/protojson"
)

const regionExportReceiptSchema = "rcl.region-source-export-receipt/v1"

type regionExportReceipt struct {
	Schema         string                      `json:"schema"`
	Workspace      regionExportWorkspace       `json:"workspace"`
	Selection      regionExportSelection       `json:"selection"`
	Region         regionExportRegion          `json:"region"`
	Source         regionExportSource          `json:"source"`
	SourceIdentity *regionExportSourceIdentity `json:"source_identity,omitempty"`
	Snapshot       regionExportSnapshotRef     `json:"workspace_snapshot"`
	Theme          regionExportTheme           `json:"theme"`
	SnapshotSHA    string                      `json:"snapshot_sha256"`
}

type regionExportWorkspace struct {
	ID                string `json:"id"`
	Revision          int32  `json:"revision"`
	Provenance        string `json:"provenance"`
	OriginWorkspaceID string `json:"origin_workspace_id,omitempty"`
}

type regionExportSelection struct {
	PageID    string `json:"page_id"`
	DisplayID string `json:"display_id"`
	StateID   string `json:"state_id"`
}

type regionExportRegion struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

type regionExportSource struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	ByteLength int    `json:"byte_length"`
}

type regionExportSourceIdentity struct {
	SchemaVersion          string `json:"schema_version"`
	Kind                   string `json:"kind"`
	SourceURI              string `json:"source_uri"`
	SourceRevision         string `json:"source_revision,omitempty"`
	SourceDigestSHA256     string `json:"source_digest_sha256"`
	MappedPageDigestSHA256 string `json:"mapped_page_digest_sha256,omitempty"`
	CaptureID              string `json:"capture_id"`
	CaptureManifestSHA256  string `json:"capture_manifest_sha256"`
	CapturedAt             string `json:"captured_at"`
	SourceBuildID          string `json:"source_build_id,omitempty"`
}

type regionExportSnapshotRef struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	ByteLength int    `json:"byte_length"`
}

type regionExportTheme struct {
	SHA256 string `json:"sha256,omitempty"`
	Status string `json:"status"`
}

func newRegionExportReceipt(workspace *workspacev1.Workspace, page *workspacev1.WorkspacePage, state *workspacev1.WorkspaceState, displayID, regionID, sourcePath, snapshotPath string, source, snapshotBytes []byte) (regionExportReceipt, error) {
	if workspace == nil || page == nil || state == nil {
		return regionExportReceipt{}, fmt.Errorf("cannot create export receipt without selected workspace, page, and state")
	}
	var display *workspacev1.WorkspaceDisplay
	for _, candidate := range page.GetDisplays() {
		if candidate != nil && candidate.GetId() == displayID {
			display = candidate
			break
		}
	}
	if display == nil {
		return regionExportReceipt{}, fmt.Errorf("cannot create export receipt: selected display %q is missing", displayID)
	}
	provenance := workspace.GetProvenance().String()
	absolute, err := filepath.Abs(sourcePath)
	if err != nil {
		return regionExportReceipt{}, fmt.Errorf("resolve generated source path for receipt: %w", err)
	}
	snapshotAbsolute, err := filepath.Abs(snapshotPath)
	if err != nil {
		return regionExportReceipt{}, fmt.Errorf("resolve workspace snapshot path for receipt: %w", err)
	}
	theme := regionExportTheme{Status: "unavailable"}
	if workspace.GetThemeJson() != "" {
		theme.Status = "present"
		theme.SHA256 = digestHex([]byte(workspace.GetThemeJson()))
	}
	var sourceIdentity *regionExportSourceIdentity
	if imported := page.GetSourceIdentity(); imported != nil {
		kind := "unknown"
		if imported.GetKind() == workspacev1.WorkspacePageSourceKind_WORKSPACE_PAGE_SOURCE_KIND_EXTERNAL_URL {
			kind = "external_url"
		}
		sourceIdentity = &regionExportSourceIdentity{
			SchemaVersion:          imported.GetSchemaVersion(),
			Kind:                   kind,
			SourceURI:              imported.GetSourceUri(),
			SourceRevision:         imported.GetSourceRevision(),
			SourceDigestSHA256:     imported.GetSourceDigestSha256(),
			MappedPageDigestSHA256: imported.GetMappedPageDigestSha256(),
			CaptureID:              imported.GetCaptureId(),
			CaptureManifestSHA256:  imported.GetCaptureManifestSha256(),
			CapturedAt:             imported.GetCapturedAt(),
			SourceBuildID:          imported.GetSourceBuildId(),
		}
	}
	return regionExportReceipt{
		Schema:         regionExportReceiptSchema,
		Workspace:      regionExportWorkspace{ID: workspace.GetId(), Revision: workspace.GetRevision(), Provenance: provenance, OriginWorkspaceID: workspace.GetOriginWorkspaceId()},
		Selection:      regionExportSelection{PageID: page.GetId(), DisplayID: displayID, StateID: state.GetId()},
		Region:         regionExportRegion{ID: regionID, Version: 1},
		Source:         regionExportSource{Path: filepath.Clean(absolute), SHA256: digestHex(source), ByteLength: len(source)},
		SourceIdentity: sourceIdentity,
		Snapshot:       regionExportSnapshotRef{Path: filepath.Clean(snapshotAbsolute), SHA256: digestHex(snapshotBytes), ByteLength: len(snapshotBytes)},
		Theme:          theme, SnapshotSHA: digestHex(snapshotBytes),
	}, nil
}

func marshalWorkspaceSnapshot(workspace *workspacev1.Workspace) ([]byte, error) {
	encoded, err := (protojson.MarshalOptions{Multiline: true, Indent: "  "}).Marshal(workspace)
	if err != nil {
		return nil, fmt.Errorf("encode received workspace snapshot: %w", err)
	}
	return append(encoded, '\n'), nil
}
