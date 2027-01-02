package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestApplyCapturedWorktreeToIndexWithFakeGit(t *testing.T) {
	const emptyBlob = "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"
	source := v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE
	identity := fmt.Sprintf(`{"RepositoryID":"fixture","BaseHead":"","Files":[{"Path":"new","OldMode":"","NewMode":"100644","OldBlobID":"","NewBlobID":"%s","Status":"A"}]}`, emptyBlob)
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(identity)))
	input := stagedmessages.DraftInput{
		FormatVersion: 2, WorktreeCapture: true, QueuedSelection: true, QueuedSource: source,
		Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "fixture", Digest: digest, Files: []*v1.StagedMessageFile{
			{Path: "new", NewMode: "100644", NewBlobId: emptyBlob, Status: "A"},
		}},
		CapturedWorktree: map[string]stagedmessages.FileBytes{"new": {}},
	}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	entry := reviewjobs.WorktreeQueueEntry{RepositoryID: "fixture", SelectionID: "group", Paths: []string{"new"}, SelectionSource: int32(source), SnapshotDigest: digest, SelectionPayload: string(payload)}
	for _, scenario := range []string{"apply", "replay", "stale", "collateral"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			index := filepath.Join(dir, "index")
			var initial string
			switch scenario {
			case "replay":
				initial = "applied"
			case "stale":
				initial = "stale"
			default:
				initial = "before"
			}
			if err := os.WriteFile(index, []byte(initial), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("FIXTURE_STAGE_INDEX", index)
			t.Setenv("FIXTURE_STAGE_CASE", scenario)
			script := filepath.Join(dir, "fake-git")
			body := fmt.Sprintf(`#!/bin/sh
[ "$1" != --no-optional-locks ] || shift
shift 2
case "$1" in
rev-parse)
  if [ "$2" = --show-object-format ]; then echo sha1; else echo "$FIXTURE_STAGE_INDEX"; fi;;
ls-files)
  case "$(cat "$GIT_INDEX_FILE")" in
    applied) printf '100644 %s 0\tnew\000';;
    stale) printf '100755 %s 0\tnew\000';;
  esac
  if [ "$FIXTURE_STAGE_CASE" != collateral ] || [ "$(cat "$GIT_INDEX_FILE")" != applied ]; then
    printf '100644 %s 0\tother\000'
  fi;;
hash-object)
  [ "$FIXTURE_STAGE_CASE" != replay ] && [ "$3" = --stdin-paths ] && [ "$4" = --no-filters ] || exit 2
  IFS= read -r blob || exit 2
  [ -f "$blob" ] && [ ! -s "$blob" ] || exit 2
  echo %s;;
update-index)
  [ "$FIXTURE_STAGE_CASE" != replay ] || exit 2
  cat >/dev/null
  echo -n applied > "$GIT_INDEX_FILE";;
*) exit 3;;
esac
`, emptyBlob, emptyBlob, emptyBlob, emptyBlob)
			if err := os.WriteFile(script, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
			runner := &ExecGitRunner{GitPath: script}
			err := runner.applyCapturedWorktreeToIndex(t.Context(), dir, entry)
			want := initial
			if scenario == "stale" || scenario == "collateral" {
				if !errors.Is(err, stagedmessages.ErrConflict) {
					t.Fatalf("expected a conflict, got %v", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				want = "applied"
			}
			out, err := os.ReadFile(index)
			if err != nil || string(out) != want {
				t.Fatalf("shared index = %q, %v; want %q", out, err, want)
			}
		})
	}
}
