package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"workspace-sandbox/internal/types"
)

func TestDeleteDisposesEphemeralScratchAndKeepsNormalDiff(t *testing.T) {
	env := newArchiveTestEnv(t)
	sb := env.makeSandbox(types.StatusActive, map[string]string{"normal.txt": "normal\n"}, nil)
	sb.Behavior.EphemeralPaths = []string{".vrooli-test-cache", ".vrooli-test-tmp"}
	if err := env.repo.Update(t.Context(), sb); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(sb.UpperDir, ".vrooli-test-cache", "58")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cacheFile := filepath.Join(cacheDir, "binary-d")
	if err := os.WriteFile(cacheFile, []byte{'b', 0x00, 'i', 'n'}, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sb.UpperDir, ".vrooli-test-tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	env.drv.ChangedFiles = append(env.drv.ChangedFiles, &types.FileChange{
		ID: uuid.New(), SandboxID: sb.ID, FilePath: ".vrooli-test-cache/58/binary-d",
		ChangeType: types.ChangeTypeAdded, FileSize: 4,
	})

	if err := env.svc.Delete(t.Context(), sb.ID); err != nil {
		t.Fatalf("Delete with ephemeral scratch: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(sb.UpperDir, ".vrooli-test-cache")); !os.IsNotExist(err) {
		t.Fatalf("ephemeral cache was not disposed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(sb.UpperDir, ".vrooli-test-tmp")); !os.IsNotExist(err) {
		t.Fatalf("ephemeral tmp was not disposed: %v", err)
	}
	archive, err := env.archiveRepo.Get(t.Context(), sb.ID)
	if err != nil || archive == nil || archive.ArchiveState != types.ArchiveStateComplete {
		t.Fatalf("archive = %+v, err=%v", archive, err)
	}
	if len(archive.Files) != 1 || archive.Files[0].Path != "normal.txt" {
		t.Fatalf("archive files = %+v, want only normal.txt", archive.Files)
	}
	diffResult, err := env.svc.GetDiff(t.Context(), sb.ID)
	if err != nil {
		t.Fatalf("GetDiff archived: %v", err)
	}
	if !strings.Contains(diffResult.UnifiedDiff, "normal.txt") || strings.Contains(diffResult.UnifiedDiff, ".vrooli-test-") {
		t.Fatalf("archived diff did not preserve normal diff cleanly: %q", diffResult.UnifiedDiff)
	}
}

func TestDisposeEphemeralScratchNeverFollowsSymlinks(t *testing.T) {
	env := newArchiveTestEnv(t)
	sb := env.makeSandbox(types.StatusActive, nil, nil)
	sb.Behavior.EphemeralPaths = []string{".vrooli-test-cache"}
	if err := env.repo.Update(t.Context(), sb); err != nil {
		t.Fatal(err)
	}
	external := t.TempDir()
	sentinel := filepath.Join(external, "owner-data.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(sb.UpperDir, ".vrooli-test-cache")
	if err := os.Symlink(external, link); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.Delete(t.Context(), sb.ID); err != nil {
		t.Fatalf("Delete with symlinked scratch: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("symlink itself was not removed: %v", err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "keep" {
		t.Fatalf("symlink target data changed: %q, %v", got, err)
	}
}

func TestDeleteRefusesEphemeralPathPresentInOwnerSource(t *testing.T) {
	env := newArchiveTestEnv(t)
	sb := env.makeSandbox(types.StatusActive, nil, nil)
	sb.Behavior.EphemeralPaths = []string{".vrooli-test-cache"}
	if err := env.repo.Update(t.Context(), sb); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{sb.UpperDir, sb.LowerDir} {
		if err := os.MkdirAll(filepath.Join(root, ".vrooli-test-cache"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".vrooli-test-cache", "owner.txt"), []byte("owner"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.svc.Delete(t.Context(), sb.ID); err == nil || !strings.Contains(err.Error(), "lower layer") {
		t.Fatalf("Delete err = %v, want lower-layer protection refusal", err)
	}
	if _, err := os.Stat(filepath.Join(sb.UpperDir, ".vrooli-test-cache", "owner.txt")); err != nil {
		t.Fatalf("owner source path in upper was touched: %v", err)
	}
	stored, err := env.repo.Get(t.Context(), sb.ID)
	if err != nil || stored.Status != types.StatusActive {
		t.Fatalf("refused delete changed status: %+v, %v", stored, err)
	}
}
