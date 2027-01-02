package inspection

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFirstReaderOpeningDiagnostic(t *testing.T) {
	for _, tc := range []struct {
		text string
		flag bool
	}{
		{"\nThis changed everything for our customers.", true},
		{"As discussed earlier, the rollout failed.", true},
		{"This release adds offline access for field workers.", false},
		{"The team tested offline access. This worked on three devices.", false},
		{"It is raining today.", true}, // a possible false positive is a suggestion, not a verdict
	} {
		t.Run(tc.text, func(t *testing.T) {
			var found []Finding
			for _, f := range Analyze(tc.text, "post").Findings {
				if f.Label == "Possible missing opening context" {
					found = append(found, f)
				}
			}
			if tc.flag {
				require.Len(t, found, 1)
				require.NotEmpty(t, found[0].Evidence)
				require.Equal(t, "suggestion", found[0].Severity)
			} else {
				require.Empty(t, found)
			}
		})
	}
}

func TestPersonalClaimReminderForSocialPosts(t *testing.T) {
	// The failed live replay joined a true detail to an invented activity in
	// one line. Show the whole claim for a person to check, without deciding it
	// is false or claiming to find every unsupported statement.
	text := "I’m building Vrooli, and it led me to spend a lot of time auditing AI product pages."
	var got []Finding
	for _, f := range Analyze(text, "social-post").Findings {
		if f.ID == "personal-claim-1" {
			got = append(got, f)
		}
	}
	require.Len(t, got, 1)
	require.Equal(t, text, got[0].Evidence)
	require.Equal(t, "suggestion", got[0].Severity)
	require.Contains(t, got[0].Detail, "not a determination")
	require.Empty(t, personalClaimFindings("A screenshot does not show whether a workflow works."))
}
