package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStageArtifactDirectorySwapsWithoutMutatingCurrentTree(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "dist")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "index.html"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, staged, cleanup, err := stageArtifact(target, true)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if err := os.WriteFile(filepath.Join(staged, "index.html"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := swapArtifact(staged, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("target = %q, want new", got)
	}
}

func TestArtifactBundleRestoresEveryPriorMemberWhenSwapFails(t *testing.T) {
	root := t.TempDir()
	artifact := filepath.Join(root, "app")
	receipt := artifact + ".freshness.json"
	for path, contents := range map[string]string{artifact: "old artifact", receipt: "old receipt"} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := stageArtifactBundle([]artifactStageTarget{{Path: artifact}, {Path: receipt}})
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	stagedArtifact, _ := bundle.StagedPath(artifact)
	stagedReceipt, _ := bundle.StagedPath(receipt)
	if err := os.WriteFile(stagedArtifact, []byte("new artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedReceipt, []byte("new receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	previousReplace := artifactAtomicReplace
	artifactAtomicReplace = func(source, target string) error {
		if target == receipt {
			return errors.New("injected receipt publication failure")
		}
		return previousReplace(source, target)
	}
	t.Cleanup(func() { artifactAtomicReplace = previousReplace })
	if err := bundle.Commit([]artifactPublication{{Staged: stagedArtifact, Target: artifact}, {Staged: stagedReceipt, Target: receipt}}); err == nil {
		t.Fatal("Commit succeeded with injected second-member failure")
	}
	assertFileContents(t, artifact, "old artifact")
	assertFileContents(t, receipt, "old receipt")
}

func TestArtifactBundleReaperRollsBackInterruptedPublication(t *testing.T) {
	root := t.TempDir()
	artifact := filepath.Join(root, "app")
	receipt := artifact + ".freshness.json"
	if err := os.WriteFile(artifact, []byte("old artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receipt, []byte("old receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	bundle, err := stageArtifactBundle([]artifactStageTarget{{Path: artifact}, {Path: receipt}})
	if err != nil {
		t.Fatal(err)
	}
	stageArtifactPath, _ := bundle.StagedPath(artifact)
	stageReceiptPath, _ := bundle.StagedPath(receipt)
	if err := os.WriteFile(stageArtifactPath, []byte("new artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stageReceiptPath, []byte("new receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(artifact)
	stageRoot := bundle.roots[parent]
	backup := filepath.Join(stageRoot, "rollback", "member-0000")
	if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(artifact, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stageArtifactPath, artifact); err != nil {
		t.Fatal(err)
	}
	journal := artifactBundleJournal{
		Version: 1,
		Phase:   "publishing",
		Roots:   []string{stageRoot},
		Members: []artifactBundleMember{
			{Target: artifact, Staged: stageArtifactPath, Backup: backup, HadPrior: true, State: "published"},
			{Target: receipt, Staged: stageReceiptPath, Backup: filepath.Join(stageRoot, "rollback", "member-0001"), HadPrior: true, State: "planned"},
		},
	}
	if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
		t.Fatal(err)
	}
	for _, stage := range bundle.roots {
		preservedArtifactStageRoots.Store(filepath.Clean(stage), struct{}{})
	}
	bundle.Close() // Simulates process loss after the first canonical member swap.
	if err := reapArtifactStages(parent); err != nil {
		t.Fatal(err)
	}
	assertFileContents(t, artifact, "old artifact")
	assertFileContents(t, receipt, "old receipt")
	if _, err := os.Stat(stageRoot); !os.IsNotExist(err) {
		t.Fatalf("recovered stage remains: %v", err)
	}
}

func TestArtifactBundleRejectsCraftedJournalTargetBeforeMutation(t *testing.T) {
	root := t.TempDir()
	approved := filepath.Join(root, "app")
	victim := filepath.Join(root, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	bundle, err := stageArtifactBundle([]artifactStageTarget{{Path: approved}})
	if err != nil {
		t.Fatal(err)
	}
	stageRoot := bundle.roots[root]
	staged, _ := bundle.StagedPath(approved)
	journal := artifactBundleJournal{
		Version: 1,
		Phase:   "publishing",
		Roots:   []string{stageRoot},
		Members: []artifactBundleMember{{
			Target: victim, Staged: staged, Backup: filepath.Join(stageRoot, "rollback", "member-0000"),
			HadPrior: false, State: "published",
		}},
	}
	if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
		t.Fatal(err)
	}
	preservedArtifactStageRoots.Store(filepath.Clean(stageRoot), struct{}{})
	bundle.Close()
	if err := reapArtifactStages(root); err == nil {
		t.Fatal("reaper accepted crafted target outside the approved publication manifest")
	}
	assertFileContents(t, victim, "keep me")
	if _, err := os.Stat(stageRoot); err != nil {
		t.Fatalf("invalid journal evidence was not preserved: %v", err)
	}
}

func assertFileContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func TestStageArtifactReapsOnlyAbandonedLifecycleStages(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(root, ".vrooli-artifact-stage-abandoned")
	ordinary := filepath.Join(root, "ordinary-directory")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ordinary, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, cleanup, err := stageArtifact(filepath.Join(root, "dist"), true); err != nil {
		t.Fatal(err)
	} else {
		cleanup()
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("abandoned stage still exists: %v", err)
	}
	if _, err := os.Stat(ordinary); err != nil {
		t.Fatalf("ordinary sibling was changed: %v", err)
	}
}

func TestStageArtifactFileLeavesCurrentArtifactWhenBuildDoesNotPublish(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "app")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, staged, cleanup, err := stageArtifact(target, false)
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("staged path still exists after cleanup: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old" {
		t.Fatalf("target changed before publish: %q", got)
	}
}

func TestComponentPublishTargetUsesArtifactDirectoryForDirectoryBuilders(t *testing.T) {
	if got, want := componentPublishTarget("ui/dist/index.html", true), "ui/dist"; got != want {
		t.Fatalf("directory publish target = %q, want %q", got, want)
	}
	if got, want := componentPublishTarget("api/demo-api", false), "api/demo-api"; got != want {
		t.Fatalf("file publish target = %q, want %q", got, want)
	}
}
