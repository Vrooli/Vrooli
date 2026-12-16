package source

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAnalyzeClosureExcludesPrivateAndHistoryFiles(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git", "objects"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".git", "objects", "secret"), []byte("history"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("TOKEN=private"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("public"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	require.Len(t, closure.Files, 1)
	require.Equal(t, "README.md", closure.Files[0].ExportPath)
	require.NotEmpty(t, closure.ClosureDigest)
}

func TestAnalyzeClosureRefusesEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "private"), []byte("no"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(outside, "private"), filepath.Join(root, "link")))
	_, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.ErrorContains(t, err, "escapes source root")
}

func TestAssembleIsByteDeterministic(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o755))
	closure, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	recipe := Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true}
	a, err := Assemble(root, filepath.Join(t.TempDir(), "one.tar.gz"), closure, recipe)
	require.NoError(t, err)
	b, err := Assemble(root, filepath.Join(t.TempDir(), "two.tar.gz"), closure, recipe)
	require.NoError(t, err)
	require.Equal(t, a.ArchiveDigest, b.ArchiveDigest)
	require.Equal(t, a.ManifestDigest, b.ManifestDigest)
}

func TestAssembleRefusesSourceChangedAfterClosureCapture(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "main.go")
	require.NoError(t, os.WriteFile(sourcePath, []byte("package main\n"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(sourcePath, []byte("package main // changed\n"), 0o644))

	_, err = Assemble(root, filepath.Join(t.TempDir(), "export.tar.gz"), closure, Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true})
	require.ErrorContains(t, err, "source changed after closure capture")
}

func TestAssembleRefusesReservedManifestPathCollision(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SOURCE-MANIFEST.json"), []byte("source file"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "")
	require.NoError(t, err)

	_, err = Assemble(root, filepath.Join(t.TempDir(), "export.tar.gz"), closure, Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true})
	require.ErrorContains(t, err, "reserved manifest name")
}

func TestVerifyArchiveChecksFileBytesAgainstManifest(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("captured content"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "")
	require.NoError(t, err)
	artifact, err := Assemble(root, filepath.Join(t.TempDir(), "export.tar.gz"), closure, Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true})
	require.NoError(t, err)

	rewriteArchiveFile(t, &artifact, "README.md", []byte("different bytes"))
	verification, err := VerifyArchive(artifact)
	require.NoError(t, err)
	require.Equal(t, "failed", verification.Status)
	require.Contains(t, verification.Failures, "archived file content does not match manifest: README.md")
}

func rewriteArchiveFile(t *testing.T, artifact *Artifact, target string, replacement []byte) {
	t.Helper()
	archive, err := os.ReadFile(artifact.ArchivePath)
	require.NoError(t, err)
	reader, err := gzip.NewReader(bytes.NewReader(archive))
	require.NoError(t, err)
	defer reader.Close()
	input := tar.NewReader(reader)

	var rewritten bytes.Buffer
	writer := gzip.NewWriter(&rewritten)
	writer.Header.ModTime = time.Unix(0, 0)
	writer.Header.OS = 255
	output := tar.NewWriter(writer)
	for {
		header, nextErr := input.Next()
		if nextErr == io.EOF {
			break
		}
		require.NoError(t, nextErr)
		content, readErr := io.ReadAll(input)
		require.NoError(t, readErr)
		if header.Name == target {
			content = replacement
		}
		copyHeader := *header
		copyHeader.Size = int64(len(content))
		require.NoError(t, output.WriteHeader(&copyHeader))
		_, writeErr := output.Write(content)
		require.NoError(t, writeErr)
	}
	require.NoError(t, output.Close())
	require.NoError(t, writer.Close())
	require.NoError(t, os.WriteFile(artifact.ArchivePath, rewritten.Bytes(), 0o600))
	digest := sha256.Sum256(rewritten.Bytes())
	artifact.ArchiveDigest = "sha256:" + hex.EncodeToString(digest[:])
}

func TestPublishabilityRefusesSecretLikeGeneratedContent(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("api_key = '"+strings.Repeat("1", 16)+"'"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	decision, err := CheckPublishability(root, closure)
	require.NoError(t, err)
	require.False(t, decision.Allowed)
	require.Contains(t, decision.Violations[0], "secret-like")
}

func TestPublishPolicyRejectsUnlicensedBinaryAssetAndUnboundedLimits(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "assets"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "assets", "logo.png"), []byte("image"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	decision, err := CheckPublishabilityWithPolicy(root, closure, PublishPolicy{Version: 1, Limits: ScanLimits{MaxFiles: 1, MaxBytes: 2}, RequireAssetLicense: true})
	require.NoError(t, err)
	require.False(t, decision.Allowed)
	require.Contains(t, decision.Violations, "unknown asset license: assets/logo.png")
	require.Contains(t, decision.Violations, "source bytes exceed scan budget")
}

func TestVerifyArchiveDetectsChangedArtifact(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("public"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	artifact, err := Assemble(root, filepath.Join(t.TempDir(), "one.tar.gz"), closure, Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(artifact.ArchivePath, []byte("changed"), 0o644))
	verification, err := VerifyArchive(artifact)
	require.NoError(t, err)
	require.Equal(t, "failed", verification.Status)
	require.Contains(t, verification.Failures, "archive digest mismatch")
}

func TestParseRecipeRequiresVersionedDeterministicMode(t *testing.T) {
	recipe, digest, err := ParseRecipe([]byte("schema_version: 1\nscenario: demo\nmode: buildable_source\narchive: tar_gzip\ndeterministic: true\n"))
	require.NoError(t, err)
	require.Equal(t, "demo", recipe.Scenario)
	require.True(t, len(digest) > len("sha256:"))
	_, _, err = ParseRecipe([]byte("schema_version: 1\nscenario: demo\nmode: mirror\narchive: tar_gzip\ndeterministic: true\n"))
	require.ErrorContains(t, err, "unsupported recipe mode")
	_, _, err = ParseRecipe([]byte("schema_version: 1\nscenario: demo\nmode: buildable_source\narchive: tar_gzip\ndeterministic: true\nlayout_profile: standalone_go_module_v1\n"))
	require.ErrorContains(t, err, "unsupported source layout profile")
}

func TestLayoutProfileIsBoundToRecipeAndArchiveManifest(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("slice"), 0o644))
	closure, err := AnalyzeClosure(root, "demo", "sha256:source")
	require.NoError(t, err)
	artifact, err := Assemble(root, filepath.Join(t.TempDir(), "slice.tar.gz"), closure, Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true, LayoutProfile: LayoutProfileVrooliWorkspaceSlice})
	require.NoError(t, err)
	require.Equal(t, LayoutProfileVrooliWorkspaceSlice, artifact.LayoutProfile)
	verified, err := VerifyArchive(artifact)
	require.NoError(t, err)
	require.Equal(t, "passed", verified.Status)

	legacy := Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true}
	profiled := legacy
	profiled.LayoutProfile = LayoutProfileVrooliWorkspaceSlice
	legacyDigest, err := recipeDigestCanonical(legacy)
	require.NoError(t, err)
	profiledDigest, err := recipeDigestCanonical(profiled)
	require.NoError(t, err)
	require.Equal(t, legacyDigest, profiledDigest)
}

func TestRecipeDigestCanonicalizesLegacyScenarioTargetAndSeparatesResourceTarget(t *testing.T) {
	legacy := Recipe{SchemaVersion: 1, Scenario: "demo", Mode: "buildable_source", ArchiveFormat: "tar_gzip", Deterministic: true}
	explicit := legacy
	explicit.Scenario = ""
	explicit.TargetKind, explicit.TargetID = "scenario", "demo"
	legacyDigest, err := recipeDigestCanonical(legacy)
	require.NoError(t, err)
	explicitDigest, err := recipeDigestCanonical(explicit)
	require.NoError(t, err)
	require.Equal(t, legacyDigest, explicitDigest)
	resource := legacy
	resource.Scenario = ""
	resource.TargetKind, resource.TargetID = "resource", "demo"
	resourceDigest, err := recipeDigestCanonical(resource)
	require.NoError(t, err)
	require.NotEqual(t, legacyDigest, resourceDigest)
}

func TestCaptureSnapshotHasStableSourceDigest(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main"), 0o644))
	snapshot, err := CaptureSnapshot(root, "demo")
	require.NoError(t, err)
	require.Equal(t, "demo", snapshot.Scenario)
	require.NotEmpty(t, snapshot.SourceDigest)
	require.NotEmpty(t, snapshot.Closure.ClosureDigest)
}

func TestVerifyCleanInputsRequiresDeclaredIndependentInputs(t *testing.T) {
	closure := Closure{Files: []File{{ExportPath: "main.go"}}, Nodes: []Node{{ID: "postgres", Kind: "runtime_requirement"}}}
	report, err := VerifyCleanInputs(t.TempDir(), closure)
	require.NoError(t, err)
	require.Equal(t, "passed", report.Status)
	require.Contains(t, report.GatesPassed, "no-git-mutation")
	require.Equal(t, []string{"postgres"}, report.ExternalRequirements)
}

func TestVerifyCleanInputsRejectsPrivateEnvironmentInputs(t *testing.T) {
	report, err := VerifyCleanInputs(t.TempDir(), Closure{Files: []File{{ExportPath: ".git/config"}}})
	require.NoError(t, err)
	require.Equal(t, "failed", report.Status)
	require.Contains(t, report.Failures[0], "private environment input")
}

func TestCompareUpdateSeparatesSourceAndDestinationDrift(t *testing.T) {
	preview := CompareUpdate("source-new", "source-old", "recipe-new", "recipe-old", "policy-v1", "policy-v1", "archive-new", "archive-old", "archive-old", "manifest-new")
	require.True(t, preview.SourceChanged)
	require.True(t, preview.RecipeChanged)
	require.True(t, preview.DestinationDrift)
	require.Equal(t, "review_required", preview.Disposition)
	require.Contains(t, preview.Actions, "require a new human publication decision")
}
