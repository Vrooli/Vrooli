package sandbox

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"workspace-sandbox/internal/types"
)

type undoFile struct {
	content string
	mode    os.FileMode
}

func (f undoFile) write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(f.content), f.mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, f.mode); err != nil {
		t.Fatal(err)
	}
}

func readTree(t *testing.T, root string) map[string]undoFile {
	t.Helper()
	tree := map[string]undoFile{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if rel != "." {
				tree[rel+"/"] = undoFile{}
			}
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		tree[rel] = undoFile{string(content), info.Mode().Perm()}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// keptChange approves a change that adds, edits, deletes and re-modes files, in
// a project whose live files are the sandbox's own baseline.
func keptChange(t *testing.T) (env *archiveTestEnv, sb *types.Sandbox, before, after map[string]undoFile) {
	t.Helper()
	env = newArchiveTestEnv(t)
	sb = env.makeSandbox(types.StatusActive, nil, nil)
	sb.LowerDir = sb.ScopePath
	project := map[string]undoFile{
		"code.txt":        {"one\ntwo\nthree\n", 0o640},
		"no newline.txt":  {"last line", 0o644},
		"tool.sh":         {"#!/bin/sh\necho hi\n", 0o644},
		"picture.bin":     {"old\x00bytes", 0o644},
		"gone/old.txt":    {"still wanted\r\n", 0o600},
		"untouched.txt":   {"mine\n", 0o644},
		"gone/beside.txt": {"stays\n", 0o644},
	}
	for path, file := range project {
		file.write(t, filepath.Join(sb.ScopePath, path))
	}
	change := func(path string, kind types.ChangeType, mode os.FileMode) {
		env.drv.ChangedFiles = append(env.drv.ChangedFiles, &types.FileChange{ID: uuid.New(), SandboxID: sb.ID, FilePath: path, ChangeType: kind, FileMode: int(mode)})
	}
	for path, file := range map[string]undoFile{
		"code.txt":       {"one\n2\nthree\nfour\n", 0o640},
		"no newline.txt": {"last line, edited", 0o644},
		"tool.sh":        {"#!/bin/sh\necho hello\n", 0o755},
		"picture.bin":    {"new\x00\x01bytes", 0o644},
	} {
		file.write(t, filepath.Join(sb.UpperDir, path))
		change(path, types.ChangeTypeModified, file.mode)
	}
	undoFile{"new\n", 0o600}.write(t, filepath.Join(sb.UpperDir, "brand/new/file.txt"))
	change("brand/new/file.txt", types.ChangeTypeAdded, 0o600)
	change("gone/old.txt", types.ChangeTypeDeleted, 0o600)
	if err := env.repo.Update(t.Context(), sb); err != nil {
		t.Fatal(err)
	}

	before = readTree(t, sb.ScopePath)
	result, err := env.svc.Approve(t.Context(), &types.ApprovalRequest{SandboxID: sb.ID, Mode: "all"})
	if err != nil || !result.Success {
		t.Fatalf("approve: %+v, %v", result, err)
	}
	after = readTree(t, sb.ScopePath)
	if reflect.DeepEqual(before, after) {
		t.Fatal("the fixture changed nothing")
	}
	return env, sb, before, after
}

func assertTree(t *testing.T, root string, want map[string]undoFile) {
	t.Helper()
	if got := readTree(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("files differ\n got %+v\nwant %+v", got, want)
	}
}

func pendingFiles(t *testing.T, env *archiveTestEnv) int {
	t.Helper()
	pending, err := env.repo.GetPendingChanges(t.Context(), env.tmp, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return pending.TotalFiles
}

func TestUndoPutsBackEverythingTheApprovalChanged(t *testing.T) {
	env, sb, before, _ := keptChange(t)
	if state, err := env.svc.CheckUndo(t.Context(), sb.ID); err != nil || !state.CanUndo {
		t.Fatalf("check: %+v, %v", state, err)
	}
	if pendingFiles(t, env) == 0 {
		t.Fatal("the kept change should be waiting for a commit")
	}
	result, err := env.svc.Undo(t.Context(), &types.UndoRequest{SandboxID: sb.ID, Actor: "sam"})
	if err != nil || len(result.Restored) != 6 {
		t.Fatalf("undo: %+v, %v", result, err)
	}
	assertTree(t, sb.ScopePath, before)
	if left := pendingFiles(t, env); left != 0 {
		t.Fatalf("%d undone files still wait for a commit", left)
	}

	// Asking again, even after new work on the same file, touches nothing.
	undoFile{"later work\n", 0o644}.write(t, filepath.Join(sb.ScopePath, "code.txt"))
	again, err := env.svc.Undo(t.Context(), &types.UndoRequest{SandboxID: sb.ID})
	if err != nil || len(again.Restored) != 0 || !again.UndoneAt.Equal(result.UndoneAt) {
		t.Fatalf("second undo: %+v, %v", again, err)
	}
	if got, _ := os.ReadFile(filepath.Join(sb.ScopePath, "code.txt")); string(got) != "later work\n" {
		t.Fatalf("second undo overwrote later work: %q", got)
	}
	state, err := env.svc.CheckUndo(t.Context(), sb.ID)
	if err != nil || state.CanUndo || state.UndoneAt == nil {
		t.Fatalf("check after undo: %+v, %v", state, err)
	}
}

// Also in a repository, where git writes a changed file anew from the umask.
func TestKeptFilesHaveThePermissionsOfTheirCopy(t *testing.T) {
	for name, repository := range map[string]bool{"a folder": false, "a repository": true} {
		t.Run(name, func(t *testing.T) {
			env := newArchiveTestEnv(t)
			sb := env.makeSandbox(types.StatusActive, nil, nil)
			sb.LowerDir = sb.ScopePath
			if repository {
				if out, err := exec.Command("git", "init", "--quiet", "--template=", sb.ProjectRoot).CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
			}
			want := map[string]os.FileMode{"secret": 0o600, "shared": 0o640, "mine.sh": 0o700, "all.sh": 0o755, "new secret": 0o600}
			for path, mode := range want {
				kind := types.ChangeTypeAdded
				if !strings.HasPrefix(path, "new") {
					kind = types.ChangeTypeModified
					undoFile{"old\n", mode}.write(t, filepath.Join(sb.ScopePath, path))
				}
				undoFile{"new\n", mode}.write(t, filepath.Join(sb.UpperDir, path))
				env.drv.ChangedFiles = append(env.drv.ChangedFiles, &types.FileChange{ID: uuid.New(), SandboxID: sb.ID, FilePath: path, ChangeType: kind, FileMode: int(mode)})
			}
			if err := env.repo.Update(t.Context(), sb); err != nil {
				t.Fatal(err)
			}
			if result, err := env.svc.Approve(t.Context(), &types.ApprovalRequest{SandboxID: sb.ID, Mode: "all"}); err != nil || !result.Success {
				t.Fatalf("approve: %+v, %v", result, err)
			}
			for path, mode := range want {
				info, err := os.Stat(filepath.Join(sb.ScopePath, path))
				if err != nil {
					t.Errorf("%v; there is %v", err, slices.Sorted(maps.Keys(readTree(t, sb.ScopePath))))
				} else if info.Mode().Perm() != mode {
					t.Errorf("%s: %v, want %v", path, info.Mode().Perm(), mode)
				}
			}
		})
	}
}

func TestUndoWorksAfterTheSandboxIsCleanedUp(t *testing.T) {
	env, sb, before, _ := keptChange(t)
	if err := env.svc.Delete(t.Context(), sb.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Undo(t.Context(), &types.UndoRequest{SandboxID: sb.ID}); err != nil {
		t.Fatal(err)
	}
	assertTree(t, sb.ScopePath, before)
}

func TestUndoRefusesAndNamesFilesChangedSince(t *testing.T) {
	for name, edit := range map[string]struct {
		do   func(t *testing.T, scope string)
		file string
	}{
		"edited": {func(t *testing.T, scope string) {
			undoFile{"my own edit\n", 0o640}.write(t, filepath.Join(scope, "code.txt"))
		}, "code.txt"},
		"removed": {func(t *testing.T, scope string) { _ = os.Remove(filepath.Join(scope, "picture.bin")) }, "picture.bin"},
		"mode":    {func(t *testing.T, scope string) { _ = os.Chmod(filepath.Join(scope, "tool.sh"), 0o600) }, "tool.sh"},
		"recreated": {func(t *testing.T, scope string) {
			undoFile{"another file\n", 0o644}.write(t, filepath.Join(scope, "gone/old.txt"))
		}, "gone/old.txt"},
		"swapped for a link": {func(t *testing.T, scope string) {
			path := filepath.Join(scope, "code.txt")
			_ = os.Rename(path, path+".real")
			_ = os.Symlink(path+".real", path)
		}, "code.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			env, sb, _, _ := keptChange(t)
			edit.do(t, sb.ScopePath)
			edited := readTree(t, sb.ScopePath)
			_, err := env.svc.Undo(t.Context(), &types.UndoRequest{SandboxID: sb.ID})
			var refused *types.UndoRefusedError
			if !errors.As(err, &refused) || !reflect.DeepEqual(refused.ChangedFiles, []string{edit.file}) {
				t.Fatalf("want a refusal naming %s, got %v", edit.file, err)
			}
			assertTree(t, sb.ScopePath, edited)
			state, err := env.svc.CheckUndo(t.Context(), sb.ID)
			if err != nil || state.CanUndo || !reflect.DeepEqual(state.ChangedFiles, []string{edit.file}) {
				t.Fatalf("check: %+v, %v", state, err)
			}
		})
	}
}

func TestUndoFinishesWhatWasInterrupted(t *testing.T) {
	env, sb, before, _ := keptChange(t)
	before["code.txt"].write(t, filepath.Join(sb.ScopePath, "code.txt"))
	result, err := env.svc.Undo(t.Context(), &types.UndoRequest{SandboxID: sb.ID})
	if err != nil || len(result.Restored) != 5 {
		t.Fatalf("undo: %+v, %v", result, err)
	}
	assertTree(t, sb.ScopePath, before)
}

func TestUndoReturnsToTheKeptStateWhenAWriteFails(t *testing.T) {
	env, sb, _, after := keptChange(t)
	plan, err := env.svc.planUndo(t.Context(), sb)
	if err != nil {
		t.Fatal(err)
	}
	// The last file changes between the check and its write.
	last := plan.steps[len(plan.steps)-1].after.path
	plan.steps[len(plan.steps)-1].after.content = []byte("not what is on disk")
	plan.steps[len(plan.steps)-1].after.present = true
	_, err = plan.run()
	var refused *types.UndoRefusedError
	if !errors.As(err, &refused) || refused.ChangedFiles[0] != last {
		t.Fatalf("want a refusal naming %s, got %v", last, err)
	}
	assertTree(t, sb.ScopePath, after)
}

func TestUndoNeedsAKeptWholeAndRetainedChange(t *testing.T) {
	refusal := func(t *testing.T, env *archiveTestEnv, id uuid.UUID) {
		t.Helper()
		_, err := env.svc.Undo(t.Context(), &types.UndoRequest{SandboxID: id})
		var refused *types.UndoRefusedError
		if !errors.As(err, &refused) || refused.Reason == "" {
			t.Fatalf("want a refusal, got %v", err)
		}
	}
	t.Run("never kept", func(t *testing.T) {
		env := newArchiveTestEnv(t)
		sb := env.makeSandbox(types.StatusActive, map[string]string{"a.txt": "a\n"}, nil)
		refusal(t, env, sb.ID)
		if _, err := env.svc.Reject(t.Context(), sb.ID, "sam"); err != nil {
			t.Fatal(err)
		}
		refusal(t, env, sb.ID)
	})
	t.Run("kept in parts", func(t *testing.T) {
		env, sb, _, after := keptChange(t)
		if err := env.repo.RecordAppliedChanges(t.Context(), []*types.AppliedChange{{
			SandboxID: sb.ID, FilePath: filepath.Join(sb.ScopePath, "earlier.txt"), ProjectRoot: sb.ProjectRoot,
			ChangeType: "added", ProvenanceState: string(types.ProvenanceFileStateApplied),
		}}); err != nil {
			t.Fatal(err)
		}
		refusal(t, env, sb.ID)
		assertTree(t, sb.ScopePath, after)
	})
	t.Run("saved copy expired", func(t *testing.T) {
		env, sb, _, after := keptChange(t)
		if err := env.archiveRepo.Delete(t.Context(), sb.ID); err != nil {
			t.Fatal(err)
		}
		refusal(t, env, sb.ID)
		assertTree(t, sb.ScopePath, after)
	})
}
