package validation

import (
	"os"
	"path/filepath"
	"testing"

	"brand-manager/internal/catalog"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage/storagetest"
	"github.com/vrooli/maturity-go/assessment"
)

func TestMain(m *testing.M) { os.Exit(storagetest.RunWithIsolatedStorage(m)) }

func TestScanDistinguishesUncheckedFailedAndVerified(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, ".vrooli"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".vrooli/service.json"), []byte(`{"service":{"displayName":"Tea Room"}}`), 0644))
	spec, err := assessment.LoadSpecFromScenario(scenarioDir)
	require.NoError(t, err)
	scan, err := ScanScenario("tea", root)
	require.NoError(t, err)
	require.True(t, scan.AllSkipped())
	got, err := BuildMaturityAssessment(scan, *spec)
	require.NoError(t, err)
	require.Empty(t, got.Findings)
	require.False(t, got.Local.Clean)
	require.False(t, got.Presentation.Clean)
	require.False(t, got.Presentation.AtMaximum)
	require.Equal(t, "Skipped", got.Presentation.CurrentLevelLabel)
	require.EqualValues(t, 5, got.Local.UnknownCount)
	require.NoError(t, assessment.RequireProviderContract("brand-manager", "branding", got))
	require.Equal(t, "L0", got.Local.CurrentLevel)
	for _, c := range got.Capabilities {
		require.Equal(t, "L0", c.CurrentLevel)
		require.NotEmpty(t, c.CurrentSummary)
	}
	require.NoError(t, os.Mkdir(filepath.Join(root, "ui"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ui/index.html"), []byte(`<head><title>Tea Room</title><meta name="application-name" content="Tea Room"></head>`), 0644))
	scan, err = ScanScenario("tea", root)
	require.NoError(t, err)
	require.False(t, scan.AllSkipped())
	got, err = BuildMaturityAssessment(scan, *spec)
	require.NoError(t, err)
	require.NoError(t, assessment.ValidatePhasePresentation(got))
	require.Len(t, got.Findings, 2)
	require.Equal(t, "icon", got.Findings[0].Code)
	require.Len(t, got.Findings[0].Evidence, 1)
	require.JSONEq(t, `{"external":false,"icon":"missing","targetIssues":null}`, string(got.Findings[0].Evidence[0].Payload))
	require.Equal(t, "manual", got.Findings[1].FixClass)
	levels := map[string]string{"icon": "L1", "tab": "L0", "name": "L2", "link": "L1", "ver": "L0"}
	require.Len(t, got.Capabilities, len(levels))
	for _, c := range got.Capabilities {
		require.Equal(t, levels[c.Id], c.CurrentLevel, c.Id)
		if reason, ok := scan.Skipped[c.Id]; ok {
			require.Equal(t, reason, c.CurrentSummary)
			require.False(t, c.Clean)
			require.EqualValues(t, 1, c.UnknownCount)
		}
	}
	require.Equal(t, "L1", got.Local.CurrentLevel)
	require.Equal(t, "L2", got.Local.NextLevel)
}

func TestMissingOrUnrecognizedAnswerCannotPass(t *testing.T) {
	for _, answers := range []map[string]catalog.Answer{nil, {"icon": {Kind: "unknown", Text: "unexpected"}}, {"icon": {}}} {
		_, err := findings(&catalog.App{Answers: answers})
		require.ErrorIs(t, err, ErrInspection)
	}
}

func TestRejectUnknownRuleBeforeApplyingValidEdits(t *testing.T) {
	root := t.TempDir()
	_, _, err := BuildFixCandidates("tea", root, []string{"name", "lnik"}, true, "")
	require.ErrorIs(t, err, ErrUnknownRule)
	_, err = ScanScenario("tea", root)
	require.ErrorIs(t, err, ErrInspection)
}
