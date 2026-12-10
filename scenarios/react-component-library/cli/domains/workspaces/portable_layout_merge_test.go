package workspaces

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestPreviewRegionSourceMergePreservesIndependentReceiverAndRCLChanges(t *testing.T) {
	base := sourceArtifact(1, "<div className=\"default\">\n<p>RCL label</p>")
	receiver := sourceArtifact(1, "<div className=\"planner-region\">\n<p>RCL label</p>")
	proposed := sourceArtifact(2, "<div className=\"default\">\n<p>Updated RCL label</p>")

	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	require.NoError(t, err)
	require.NoError(t, validateSourceMergePlan(plan))
	require.Equal(t, "clean", plan.Status)
	require.Empty(t, plan.Conflicts)
	require.Contains(t, plan.MergedSource, `className="planner-region"`)
	require.Contains(t, plan.MergedSource, "Updated RCL label")
	require.NotEmpty(t, plan.MergedSHA256)
	encoded, err := json.Marshal(plan)
	require.NoError(t, err)
	var report map[string]any
	require.NoError(t, json.Unmarshal(encoded, &report))
	_, conflictsAreArray := report["conflicts"].([]any)
	require.True(t, conflictsAreArray, "clean reports must serialize conflicts as an empty JSON array")
}

func TestPreviewRegionSourceMergeReportsOverlappingEditsWithoutMergedSource(t *testing.T) {
	base := sourceArtifact(1, "<p>shared line</p>")
	receiver := sourceArtifact(1, "<p>receiver edit</p>")
	proposed := sourceArtifact(2, "<p>RCL edit</p>")

	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	require.NoError(t, err)
	require.NoError(t, validateSourceMergePlan(plan))
	require.Equal(t, "conflict", plan.Status)
	require.Empty(t, plan.MergedSource)
	require.Len(t, plan.Conflicts, 1)
	require.Equal(t, 8, plan.Conflicts[0].BaseStartLine)
	require.Equal(t, 8, plan.Conflicts[0].BaseEndLine)
	require.Equal(t, []string{"      <p>receiver edit</p>\n"}, plan.Conflicts[0].Receiver)
	require.Equal(t, []string{"      <p>RCL edit</p>\n"}, plan.Conflicts[0].Proposed)
}

func TestPreviewRegionSourceMergeTreatsSameEditAsAlreadyApplied(t *testing.T) {
	base := sourceArtifact(1, "<p>old</p>")
	receiver := sourceArtifact(1, "<p>new</p>")
	proposed := sourceArtifact(2, "<p>new</p>")
	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	require.NoError(t, err)
	require.Equal(t, "clean", plan.Status)
	require.Equal(t, string(proposed), plan.MergedSource)
}

func TestPreviewRegionSourceMergeCombinesReceiverAttributeWithExpandedRCLStyleUpdate(t *testing.T) {
	base := sourceArtifact(2, "<p>old content</p>")
	base = []byte(strings.Replace(string(base), `<section data-rcl-region="schedule-range" data-rcl-region-version="1">`, `<section data-rcl-region="schedule-range" data-rcl-region-version="1" className="rcl-workspace-region" style={{ display: 'grid', gap: 12 }}>`, 1))
	receiver := []byte(strings.Replace(string(base), `className="rcl-workspace-region"`, `aria-label="Schedule placement controls" className="rcl-workspace-region"`, 1))
	proposed := []byte(strings.Replace(string(base), `gap: 12`, `gap: "var(--space-sm, 16px)"`, 1))
	proposed = []byte(strings.Replace(string(proposed), `<p>old content</p>`, `<p>new content</p>`, 1))
	proposed = []byte(strings.Replace(string(proposed), `revision 2.`, `revision 3.`, 1))

	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	require.NoError(t, err)
	require.Equal(t, "clean", plan.Status)
	require.Empty(t, plan.Conflicts)
	require.Contains(t, plan.MergedSource, `aria-label="Schedule placement controls"`)
	require.Contains(t, plan.MergedSource, `gap: "var(--space-sm, 16px)"`)
	require.Contains(t, plan.MergedSource, "new content")
}

func TestMergeDisjointTextEditsUsesUnicodeCharacterBoundaries(t *testing.T) {
	base := `<section aria-label="Schedule" style={{ gap: 12 }}>`
	receiver := `<section aria-label="排程" style={{ gap: 12 }}>`
	proposed := `<section aria-label="Schedule" style={{ gap: 16 }}>`

	merged, ok := mergeDisjointTextEdits(base, receiver, proposed)
	require.True(t, ok)
	require.Equal(t, `<section aria-label="排程" style={{ gap: 16 }}>`, merged)
}

func TestParseSourceArtifactIdentityAllowsInterleavedReceiverAttribute(t *testing.T) {
	for _, test := range []struct {
		name string
		root string
		want string
	}{
		{
			name: "receiver attribute between markers",
			root: `<section data-rcl-region="schedule-range" aria-label="Planner schedule > ranges" data-rcl-region-version="1">`,
		},
		{
			name: "markers reordered by formatter",
			root: `<section data-rcl-region-version="1" aria-label="Planner schedule" data-rcl-region="schedule-range">`,
		},
		{
			name: "markers on different elements",
			root: `<section data-rcl-region="schedule-range"></section><div data-rcl-region-version="1">`,
			want: "missing or ambiguous",
		},
		{
			name: "duplicate marker pair",
			root: `<section data-rcl-region="schedule-range" data-rcl-region-version="1"><div data-rcl-region="schedule-range" data-rcl-region-version="1"></div>`,
			want: "missing or ambiguous",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := strings.Replace(string(sourceArtifact(1, "<p>base</p>")), `<section data-rcl-region="schedule-range" data-rcl-region-version="1">`, test.root, 1)
			identity, err := parseSourceArtifactIdentity([]byte(source))
			if test.want != "" {
				require.ErrorContains(t, err, test.want)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "schedule-range", identity.RegionID)
			require.Equal(t, 1, identity.RegionVer)
		})
	}
}

func TestPreviewRegionSourceMergePreservesAttributeBetweenIdentityMarkers(t *testing.T) {
	base := sourceArtifact(1, "<p>old</p>")
	receiver := []byte(strings.Replace(
		string(base),
		`data-rcl-region="schedule-range" data-rcl-region-version="1"`,
		`data-rcl-region="schedule-range" aria-label="Planner schedule > ranges" data-rcl-region-version="1"`,
		1,
	))
	proposed := sourceArtifact(2, "<p>new</p>")

	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	require.NoError(t, err)
	require.Equal(t, "clean", plan.Status)
	require.Empty(t, plan.Conflicts)
	require.Contains(t, plan.MergedSource, `aria-label="Planner schedule > ranges"`)
	require.Contains(t, plan.MergedSource, "<p>new</p>")
}

func TestPreviewRegionSourceMergeCombinesSeparatedInsertionsAndEdits(t *testing.T) {
	base := sourceArtifact(1, "<p>alpha</p>\n<p>beta</p>\n<p>gamma</p>\n<p>delta</p>")
	receiver := sourceArtifact(1, "<p>alpha</p>\n<p>beta</p>\n<p>receiver note</p>\n<p>gamma</p>\n<p>delta</p>")
	proposed := sourceArtifact(2, "<p>alpha</p>\n<p>beta</p>\n<p>gamma</p>\n<p>delta updated</p>")
	plan, err := previewRegionSourceMerge(base, receiver, proposed)
	require.NoError(t, err)
	require.Equal(t, "clean", plan.Status)
	require.Contains(t, plan.MergedSource, "<p>receiver note</p>")
	require.Contains(t, plan.MergedSource, "<p>delta updated</p>")
}

func TestPreviewRegionSourceMergeRefusesUnboundedOrEmptyInputs(t *testing.T) {
	_, err := previewRegionSourceMerge(nil, []byte("receiver"), []byte("proposal"))
	require.ErrorContains(t, err, "must all be non-empty")

	large := []byte(strings.Repeat("line\n", 2<<20))
	_, err = previewRegionSourceMerge(large, []byte("receiver\n"), []byte("proposal\n"))
	require.ErrorContains(t, err, "must not exceed 2 MiB")
}

func TestPreviewRegionSourceMergeRejectsDifferentWorkspaceOrRegionLineage(t *testing.T) {
	base := sourceArtifact(1, "<p>base</p>")
	receiver := sourceArtifact(1, "<p>receiver</p>")
	proposed := sourceArtifact(2, "<p>proposal</p>")

	differentWorkspace := strings.Replace(string(proposed), "ws-range", "ws-other", 1)
	_, err := previewRegionSourceMerge(base, receiver, []byte(differentWorkspace))
	require.ErrorContains(t, err, "workspace, page, display, or state identity changed")

	differentRegion := strings.Replace(string(proposed), "schedule-range", "other-region", 1)
	_, err = previewRegionSourceMerge(base, receiver, []byte(differentRegion))
	require.ErrorContains(t, err, "region identity or version changed")

	differentPage := strings.Replace(string(proposed), "page-plan", "page-other", 1)
	_, err = previewRegionSourceMerge(base, receiver, []byte(differentPage))
	require.ErrorContains(t, err, "workspace, page, display, or state identity changed")

	staleReceiver := sourceArtifact(2, "<p>receiver</p>")
	_, err = previewRegionSourceMerge(base, staleReceiver, proposed)
	require.ErrorContains(t, err, "receiver source origin revision")
}

func TestPreviewRegionUpdateCommandWritesReportAndNeverReplacesReceiverSource(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "base.tsx")
	receiverPath := filepath.Join(dir, "receiver.tsx")
	proposedPath := filepath.Join(dir, "proposed.tsx")
	reportPath := filepath.Join(dir, "update-report.json")
	base := string(sourceArtifact(1, "<p>old label</p>"))
	receiver := string(sourceArtifact(1, "<p>receiver label edit</p>"))
	proposed := string(sourceArtifact(2, "<p>new RCL label</p>"))
	for path, content := range map[string]string{basePath: base, receiverPath: receiver, proposedPath: proposed} {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}

	core := cliapptest.NewTestApp(t, http.NewServeMux())
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "preview-region-update")
	args := []string{"--base=" + basePath, "--receiver=" + receiverPath, "--proposed=" + proposedPath, "--report=" + reportPath}
	output, err := cliapptest.RunCommand(t, command, core, args...)
	require.NoError(t, err)
	require.Contains(t, output, "Region source update preview: conflict")
	current, err := os.ReadFile(receiverPath)
	require.NoError(t, err)
	require.Equal(t, receiver, string(current), "preview must not edit receiver source")
	report, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var plan sourceMergePlan
	require.NoError(t, json.Unmarshal(report, &plan))
	require.Equal(t, "conflict", plan.Status)
	require.Equal(t, "ws-range", plan.WorkspaceID)
	require.Equal(t, "page-plan", plan.PageID)
	require.Equal(t, "display-phone", plan.DisplayID)
	require.Equal(t, "state-default", plan.StateID)
	require.Equal(t, "schedule-range", plan.RegionID)
	require.Equal(t, 1, plan.BaseRevision)
	require.Equal(t, 2, plan.ProposedRevision)
	require.Len(t, plan.Conflicts, 1)
	_, err = cliapptest.RunCommand(t, command, core, args...)
	require.ErrorContains(t, err, "without replacing existing files")
}

func sourceArtifact(revision int, body string) []byte {
	return []byte(fmt.Sprintf("/**\n * Generated from RCL workspace \"ws-range\" page \"page-plan\" display \"display-phone\" state \"state-default\" revision %d.\n */\ntype RegionSlots = { composer?: ReactNode; };\nexport function Region() {\n  return (\n    <section data-rcl-region=\"schedule-range\" data-rcl-region-version=\"1\">\n%s\n      <slot />\n    </section>\n  );\n}\n", revision, indentMergeFixture(body)))
}

func indentMergeFixture(body string) string {
	if body == "" {
		return ""
	}
	return "      " + strings.ReplaceAll(body, "\n", "\n      ")
}

func TestPreviewRegionUpdateCommandRequiresSafeInputFiles(t *testing.T) {
	dir := t.TempDir()
	notAFile := filepath.Join(dir, "directory")
	require.NoError(t, os.Mkdir(notAFile, 0o700))
	_, err := readRegionMergeSource(notAFile)
	require.ErrorContains(t, err, "regular file")
}

func TestRegionSourceLineageInstallUpdateTwiceAndUndo(t *testing.T) {
	_, commands := regionLineageTestCommands(t)
	root := t.TempDir()
	target := filepath.Join(root, "src", "ScheduleRangeRegion.tsx")
	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o700))
	lineageRel := ".vrooli/rcl-region-sync/schedule-range.json"
	source1 := writeRegionArtifact(t, root, "rcl-1.tsx", sourceArtifact(1, "<p>RCL label</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>Stable</p>"))

	_, err := commands["install-region-source"](
		"--root="+root, "--source="+source1, "--target=src/ScheduleRangeRegion.tsx")
	require.NoError(t, err)
	installed, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, string(sourceArtifact(1, "<p>RCL label</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>Stable</p>")), string(installed))
	receiptPath := filepath.Join(root, filepath.FromSlash(lineageRel))
	_, err = os.Stat(receiptPath)
	require.NoError(t, err)

	// A receiver-owned edit on one line survives a disjoint RCL label change.
	local1 := strings.Replace(string(installed), "<p>Stable</p>", "<p>Planner note</p>", 1)
	require.NoError(t, os.WriteFile(target, []byte(local1), 0o600))
	source2 := writeRegionArtifact(t, root, "rcl-2.tsx", sourceArtifact(2, "<p>Updated RCL label</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>Stable</p>"))
	require.NoError(t, os.Mkdir(filepath.Join(root, "reports"), 0o700))
	beforePreview, err := os.ReadFile(target)
	require.NoError(t, err)
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source2, "--report=reports/update-preview.json")
	require.NoError(t, err)
	afterPreview, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, beforePreview, afterPreview, "update preview must not mutate receiver source")
	report2 := "reports/update-2.json"
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source2, "--report="+report2, "--apply")
	require.NoError(t, err)
	mergeReport, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(report2)))
	require.NoError(t, err)
	var mergePlan sourceMergePlan
	require.NoError(t, json.Unmarshal(mergeReport, &mergePlan))
	require.Equal(t, "clean", mergePlan.Status)
	require.True(t, mergePlan.Applied)
	updated2, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Contains(t, string(updated2), "Updated RCL label")
	require.Contains(t, string(updated2), "Planner note")

	// A second update proves the receipt advanced to revision 2.
	local2 := strings.Replace(string(updated2), "Planner note", "Planner note revised", 1)
	require.NoError(t, os.WriteFile(target, []byte(local2), 0o600))
	source3 := writeRegionArtifact(t, root, "rcl-3.tsx", sourceArtifact(3, "<p>Newest RCL label</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>Stable</p>"))
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source3, "--report=reports/update-3.json", "--apply")
	require.NoError(t, err)
	updated3, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Contains(t, string(updated3), "Newest RCL label")
	require.Contains(t, string(updated3), "Planner note revised")
	var lineage regionSourceLineage
	receipt, err := os.ReadFile(receiptPath)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(receipt, &lineage))
	require.Equal(t, 3, lineage.BaseRevision)

	// Replaying the exact applied RCL baseline is a true no-op. In particular,
	// it must not advance the one-step undo snapshot in the lineage receipt.
	beforeReplayTarget, err := os.ReadFile(target)
	require.NoError(t, err)
	beforeReplayLineage, err := os.ReadFile(receiptPath)
	require.NoError(t, err)
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source3, "--report=reports/update-3-replay.json", "--apply")
	require.NoError(t, err)
	replayReport, err := os.ReadFile(filepath.Join(root, "reports", "update-3-replay.json"))
	require.NoError(t, err)
	var replayPlan sourceMergePlan
	require.NoError(t, json.Unmarshal(replayReport, &replayPlan))
	require.Equal(t, "clean", replayPlan.Status)
	require.False(t, replayPlan.Applied, "an exact replay must not be reported as a new apply")
	afterReplayTarget, err := os.ReadFile(target)
	require.NoError(t, err)
	afterReplayLineage, err := os.ReadFile(receiptPath)
	require.NoError(t, err)
	require.Equal(t, beforeReplayTarget, afterReplayTarget, "exact replay must leave receiver bytes unchanged")
	require.Equal(t, beforeReplayLineage, afterReplayLineage, "exact replay must leave lineage and undo snapshot unchanged")

	_, err = commands["undo-region-source"]("--root="+root, "--lineage="+lineageRel)
	require.NoError(t, err)
	undone, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, local2, string(undone), "undo restores the exact receiver source from before the last update")
	receipt, err = os.ReadFile(receiptPath)
	require.NoError(t, err)
	lineage = regionSourceLineage{}
	require.NoError(t, json.Unmarshal(receipt, &lineage))
	require.Equal(t, 2, lineage.BaseRevision)
	require.Nil(t, lineage.Previous)
}

func TestRegionSourceLineageConflictAndStaleUndoDoNotReplaceReceiver(t *testing.T) {
	_, commands := regionLineageTestCommands(t)
	root := t.TempDir()
	target := filepath.Join(root, "region.tsx")
	source1 := writeRegionArtifact(t, root, "rcl-1.tsx", sourceArtifact(1, "<p>base</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>stable</p>"))
	_, err := commands["install-region-source"]("--root="+root, "--source="+source1, "--target=region.tsx", "--lineage=receipt.json")
	require.NoError(t, err)
	receiverConflict := sourceArtifact(1, "<p>receiver edit</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>stable</p>")
	require.NoError(t, os.WriteFile(target, receiverConflict, 0o600))
	source2 := writeRegionArtifact(t, root, "rcl-2.tsx", sourceArtifact(2, "<p>proposal edit</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>stable</p>"))
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage=receipt.json", "--proposed="+source2, "--report=conflict.json", "--apply")
	require.NoError(t, err, "conflicts are reported as a successful review")
	afterConflict, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, receiverConflict, afterConflict)

	// Resolve the conflict, apply, then prove undo refuses a newer receiver edit.
	cleanReceiver := sourceArtifact(1, "<p>base</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>receiver note</p>")
	require.NoError(t, os.WriteFile(target, cleanReceiver, 0o600))
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage=receipt.json", "--proposed="+source2, "--report=clean.json", "--apply")
	require.NoError(t, err)
	newerEdit := append([]byte("// changed after apply\n"), sourceArtifact(2, "<p>proposal edit</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>receiver note</p>")...)
	require.NoError(t, os.WriteFile(target, newerEdit, 0o600))
	_, err = commands["undo-region-source"]("--root="+root, "--lineage=receipt.json")
	require.ErrorContains(t, err, "undo refused")
	stillNewer, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, newerEdit, stillNewer)
}

func TestRegionSourceLineageInterruptedReportWriteRollsBackAndCanRetry(t *testing.T) {
	_, commands := regionLineageTestCommands(t)
	root := t.TempDir()
	target := filepath.Join(root, "region.tsx")
	lineageRel := "receipt.json"
	source1 := writeRegionArtifact(t, root, "rcl-1.tsx", sourceArtifact(1, "<p>base</p>\n<p>stable</p>"))
	_, err := commands["install-region-source"]("--root="+root, "--source="+source1, "--target=region.tsx", "--lineage="+lineageRel)
	require.NoError(t, err)
	source2 := writeRegionArtifact(t, root, "rcl-2.tsx", sourceArtifact(2, "<p>updated</p>\n<p>stable</p>"))
	reportDir := filepath.Join(root, "reports")
	require.NoError(t, os.Mkdir(reportDir, 0o700))
	require.NoError(t, os.Chmod(reportDir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(reportDir, 0o700) })

	beforeTarget, err := os.ReadFile(target)
	require.NoError(t, err)
	beforeLineage, err := os.ReadFile(filepath.Join(root, lineageRel))
	require.NoError(t, err)
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source2, "--report=reports/update.json", "--apply")
	require.ErrorContains(t, err, "write update report")
	require.ErrorContains(t, err, "applied files were restored")
	afterTarget, err := os.ReadFile(target)
	require.NoError(t, err)
	afterLineage, err := os.ReadFile(filepath.Join(root, lineageRel))
	require.NoError(t, err)
	require.Equal(t, beforeTarget, afterTarget, "an interrupted apply must restore the receiver byte-for-byte")
	require.Equal(t, beforeLineage, afterLineage, "an interrupted apply must restore lineage and undo history byte-for-byte")

	require.NoError(t, os.Chmod(reportDir, 0o700))
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source2, "--report=reports/retry.json", "--apply")
	require.NoError(t, err, "the exact proposal must remain retryable after rollback")
	retried, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Contains(t, string(retried), "updated")
}

func TestRegionSourceLineagePreflightsReportAndRejectsUnsafeTarget(t *testing.T) {
	_, commands := regionLineageTestCommands(t)
	root := t.TempDir()
	source1 := writeRegionArtifact(t, root, "rcl-1.tsx", sourceArtifact(1, "<p>base</p>\n<p>gap one</p>\n<p>gap two</p>\n<p>stable</p>"))
	_, err := commands["install-region-source"](
		"--root="+root, "--source="+source1, "--target=../escape.tsx", "--lineage=receipt.json")
	require.Error(t, err)
	_, err = os.Stat(filepath.Join(root, "escape.tsx"))
	require.ErrorIs(t, err, os.ErrNotExist)
	outside := t.TempDir()
	linkPath := filepath.Join(root, "linked")
	require.NoError(t, os.Symlink(outside, linkPath))
	_, err = commands["install-region-source"](
		"--root="+root, "--source="+source1, "--target=linked/region.tsx", "--lineage=receipt.json")
	require.ErrorContains(t, err, "symlink")
	_, err = os.Stat(filepath.Join(outside, "region.tsx"))
	require.ErrorIs(t, err, os.ErrNotExist)

	target := filepath.Join(root, "region.tsx")
	_, err = commands["install-region-source"](
		"--root="+root, "--source="+source1, "--target=region.tsx", "--lineage=receipt.json")
	require.NoError(t, err)
	source2 := writeRegionArtifact(t, root, "rcl-2.tsx", sourceArtifact(2, "<p>new</p>"))
	report := filepath.Join(root, "existing-report.json")
	require.NoError(t, os.WriteFile(report, []byte("keep"), 0o600))
	before, err := os.ReadFile(target)
	require.NoError(t, err)
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage=receipt.json", "--proposed="+source2, "--report=existing-report.json", "--apply")
	require.ErrorContains(t, err, "already exists")
	after, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, before, after, "existing review report must be rejected before mutation")
}

func TestRegionSourceLineageUpdateTargetsStableFileAfterParentSiblingInsertion(t *testing.T) {
	_, commands := regionLineageTestCommands(t)
	root := t.TempDir()
	sourceDir := filepath.Join(root, "src")
	require.NoError(t, os.Mkdir(sourceDir, 0o700))
	target := filepath.Join(sourceDir, "ScheduleRangeRegion.tsx")
	lineageRel := ".vrooli/rcl-region-sync/schedule-range.json"
	source1 := writeRegionArtifact(t, root, "rcl-1.tsx", sourceArtifact(1, "<p>base label</p>"))
	_, err := commands["install-region-source"](
		"--root="+root, "--source="+source1, "--target=src/ScheduleRangeRegion.tsx", "--lineage="+lineageRel)
	require.NoError(t, err)

	parent := filepath.Join(sourceDir, "PlanPage.tsx")
	parentWithTarget := "export function PlanPage() {\n  return (\n    <>\n      <ScheduleRangeRegion slots={slots} />\n    </>\n  );\n}\n"
	require.NoError(t, os.WriteFile(parent, []byte(parentWithTarget), 0o600))
	// A receiver inserts a sibling before the generated region invocation.
	parentWithSibling := strings.Replace(parentWithTarget,
		"      <ScheduleRangeRegion slots={slots} />",
		"      <aside data-receiver-sibling=\"before-region\">Receiver work</aside>\n      <ScheduleRangeRegion slots={slots} />", 1)
	require.NoError(t, os.WriteFile(parent, []byte(parentWithSibling), 0o600))
	siblingBaseline, err := os.ReadFile(parent)
	require.NoError(t, err)

	source2 := writeRegionArtifact(t, root, "rcl-2.tsx", sourceArtifact(2, "<p>updated RCL label</p>"))
	require.NoError(t, os.Mkdir(filepath.Join(root, "reports"), 0o700))
	_, err = commands["update-region-source"](
		"--root="+root, "--lineage="+lineageRel, "--proposed="+source2, "--report=reports/sibling-update.json", "--apply")
	require.NoError(t, err)
	updatedRegion, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Contains(t, string(updatedRegion), "updated RCL label")
	parentAfter, err := os.ReadFile(parent)
	require.NoError(t, err)
	require.Equal(t, siblingBaseline, parentAfter, "the receiver's inserted sibling and target invocation must remain byte-identical")
	var lineage regionSourceLineage
	lineageBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(lineageRel)))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(lineageBytes, &lineage))
	require.Equal(t, "src/ScheduleRangeRegion.tsx", lineage.TargetPath, "update identity is the pinned source path, not the sibling's ordinal position")
}

func regionLineageTestCommands(t *testing.T) (*cliapp.ScenarioApp, map[string]func(...string) (string, error)) {
	t.Helper()
	core := cliapptest.NewTestApp(t, http.NewServeMux())
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	commands := map[string]func(...string) (string, error){}
	for _, name := range []string{"install-region-source", "update-region-source", "undo-region-source"} {
		command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, name)
		commands[name] = func(args ...string) (string, error) {
			return cliapptest.RunCommand(t, command, core, args...)
		}
	}
	return core, commands
}

func writeRegionArtifact(t *testing.T, dir, name string, source []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, source, 0o600))
	return path
}
