package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	stampedByOwner = "/** @vrooliComponentSource components.settings-list */\nexport const SettingsList = 1;\n"
	stampedWrong   = "/** @vrooliComponentSource settings.settings-list */\nexport const SettingsList = 1;\n"
)

func provenanceRoot(t *testing.T, released, latest, draft string) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "scenarios", "react-component-library", "ui"), 0o700))
	pointers := `"latest":"1.1.0","draft":"1.1.1-draft.1"`
	writeStoryVersion(t, root, "SettingsList", "1.0.0", pointers, map[string]string{"SettingsList.tsx": released})
	writeStoryVersion(t, root, "SettingsList", "1.1.0", pointers, map[string]string{"SettingsList.tsx": latest})
	writeStoryVersion(t, root, "SettingsList", "1.1.1-draft.1", pointers, map[string]string{"SettingsList.tsx": draft})
	return root
}

func provenanceVersions(result Result) []string {
	var versions []string
	for _, finding := range result.Findings {
		for _, version := range []string{"/1.0.0/", "/1.1.0/", "/1.1.1-draft.1/"} {
			if strings.Contains(finding.File, version) {
				versions = append(versions, strings.Trim(version, "/"))
			}
		}
	}
	return versions
}

func TestProvenanceStampNeverJudgesAnImmutableEarlierRelease(t *testing.T) {
	root := provenanceRoot(t, stampedWrong, stampedByOwner, stampedByOwner)
	result, err := ValidateProvenanceStamp(Scope{Root: root})
	require.NoError(t, err)
	require.Empty(t, result.Findings, "a stamp defect in release 1.0.0 cannot be fixed and must not block the asset")
	require.Equal(t, 2, result.Inspected, "only the latest release and the open draft are read")
}

func TestProvenanceStampJudgesTheLatestReleaseAndTheOpenDraft(t *testing.T) {
	root := provenanceRoot(t, stampedWrong, stampedWrong, stampedWrong)
	result, err := ValidateProvenanceStamp(Scope{Root: root})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"1.1.0", "1.1.1-draft.1"}, provenanceVersions(result))

	pinned, err := ValidateProvenanceStamp(Scope{Root: root, Version: "1.1.1-draft.1"})
	require.NoError(t, err)
	require.Equal(t, []string{"1.1.1-draft.1"}, provenanceVersions(pinned), "a check of the draft judges the draft alone")
}
