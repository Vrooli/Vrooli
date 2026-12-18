package stagedmessages

import (
	"encoding/json"
	"strings"
	"testing"

	"git-control-tower/internal/reviewjobs"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestCapturedStageSnapshot(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			oldOID, err := gitBlobID(format, []byte("deleted"))
			if err != nil {
				t.Fatal(err)
			}
			emptyOID, err := gitBlobID(format, nil)
			if err != nil {
				t.Fatal(err)
			}
			source := v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE
			input := DraftInput{
				FormatVersion: 2, QueuedSelection: true, WorktreeCapture: true, QueuedSource: source,
				Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Files: []*v1.StagedMessageFile{
					{Path: "deleted", Status: "D", OldMode: "100644", OldBlobId: oldOID},
					{Path: "empty", Status: "A", NewMode: "100755", NewBlobId: emptyOID},
				}},
				CapturedWorktree: map[string]FileBytes{"deleted": {Before: []byte("deleted")}, "empty": {}},
			}
			input.Snapshot.Digest, err = queuedSnapshotDigest(input.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			entry := reviewjobs.WorktreeQueueEntry{
				SelectionID: "selection", RepositoryID: "repo", SelectionSource: int32(source),
				SnapshotDigest: input.Snapshot.Digest, Paths: []string{"deleted", "empty"},
			}
			pack := func() reviewjobs.WorktreeQueueEntry {
				t.Helper()
				raw, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				entry.SelectionPayload = string(raw)
				return entry
			}
			edits, err := CapturedStageSnapshot(pack(), format)
			if err != nil || len(edits) != 2 || edits[0].BeforeOID != oldOID || edits[0].AfterOID != "" ||
				edits[1].AfterOID != emptyOID || edits[1].AfterMode != "100755" {
				t.Fatalf("wrong stage edits: %+v, %v", edits, err)
			}
			wrongSubject := pack()
			wrongSubject.RepositoryID = "another-repo"
			if _, err := CapturedStageSnapshot(wrongSubject, format); err == nil {
				t.Fatal("accepted a capture from another repository")
			}
			input.CapturedWorktree["empty"] = FileBytes{After: []byte("different content")}
			if _, err := CapturedStageSnapshot(pack(), format); err == nil || !strings.Contains(err.Error(), "content or mode") {
				t.Fatalf("tampered bytes were not rejected: %v", err)
			}
		})
	}
}
