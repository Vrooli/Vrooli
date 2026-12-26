package stagedmessages

import (
	"fmt"
	"slices"

	"git-control-tower/internal/reviewjobs"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

// CapturedStageFile describes the exact index transition for a selected path.
// Missing index entries have an empty mode and object ID.
type CapturedStageFile struct {
	Path                  string
	BeforeMode, AfterMode string
	BeforeOID, AfterOID   string
	After                 []byte
}

// CapturedStageSnapshot reconstructs an exact index operation from a durable
// worktree capture. Callers independently authorize applying this snapshot.
func CapturedStageSnapshot(entry reviewjobs.WorktreeQueueEntry, objectFormat string) ([]CapturedStageFile, error) {
	if objectFormat != "sha1" && objectFormat != "sha256" {
		return nil, fmt.Errorf("unsupported staging object format")
	}
	if entry.SelectionID == "" || len(entry.SelectionPayload) > MaxDraftInputBytes ||
		entry.SelectionSource != int32(v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE) {
		return nil, fmt.Errorf("stage requires a captured worktree selection")
	}
	input, err := decodeDraftInput([]byte(entry.SelectionPayload))
	if err != nil {
		return nil, err
	}
	snapshot := input.Snapshot
	digest, err := queuedSnapshotDigest(snapshot)
	if err != nil {
		return nil, err
	}
	if !input.QueuedSelection || !input.WorktreeCapture || int32(input.QueuedSource) != entry.SelectionSource ||
		snapshot.GetRepositoryId() != entry.RepositoryID || digest != entry.SnapshotDigest || digest != snapshot.GetDigest() {
		return nil, fmt.Errorf("stage capture does not match the queued identity")
	}
	paths, err := normalizeWorktreePaths(entry.Paths)
	if err != nil {
		return nil, err
	}
	files := snapshot.GetFiles()
	if !slices.EqualFunc(paths, files, func(path string, file *v1.StagedMessageFile) bool { return path == file.GetPath() }) ||
		len(input.CapturedWorktree) != len(paths) {
		return nil, fmt.Errorf("stage capture does not cover the exact queued paths")
	}
	edits := make([]CapturedStageFile, 0, len(paths))
	for _, file := range files {
		content, found := input.CapturedWorktree[file.Path]
		if !found {
			return nil, fmt.Errorf("stage capture is missing selected content")
		}
		if file.NewBlobId == "" {
			if file.NewMode != "" || file.OldBlobId == "" || len(content.After) != 0 {
				return nil, fmt.Errorf("stage capture has an invalid deletion")
			}
		} else {
			oid, err := gitBlobID(objectFormat, content.After)
			if err != nil {
				return nil, err
			}
			if oid != file.NewBlobId || (file.NewMode != "100644" && file.NewMode != "100755") {
				return nil, fmt.Errorf("stage capture content or mode does not match the selected file")
			}
		}
		edits = append(edits, CapturedStageFile{
			Path: file.Path, BeforeMode: file.OldMode, AfterMode: file.NewMode,
			BeforeOID: file.OldBlobId, AfterOID: file.NewBlobId, After: content.After,
		})
	}
	return edits, nil
}
