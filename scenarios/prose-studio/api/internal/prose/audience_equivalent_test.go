package prose

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAudienceAcceptanceSemanticEquivalentPhrasings(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	need := func(caseID, name string) audienceTerm {
		c, ok := cases[caseID]
		require.True(t, ok, caseID)
		for _, candidate := range c.Needs {
			if candidate.Name == name {
				return candidate
			}
		}
		t.Fatalf("case %s has no requirement %q", caseID, name)
		return audienceTerm{}
	}
	check := func(caseID, name string, positives, negatives []string) {
		term := need(caseID, name)
		for _, phrase := range positives {
			matched, problems := audienceTermMatches(term, phrase)
			require.Empty(t, problems, "%s positive %q", name, phrase)
			require.True(t, matched, "%s should accept %q", name, phrase)
		}
		for _, phrase := range negatives {
			matched, problems := audienceTermMatches(term, phrase)
			require.Empty(t, problems, "%s negative %q", name, phrase)
			require.False(t, matched, "%s should reject %q", name, phrase)
		}
	}

	check("ai-ugc-web-console-browser-approval", "only that tab is shared",
		[]string{
			"In Chrome, choose Share this tab. Only it is visible.",
			"After approval, only the shared tab is visible.",
			"Choose Share this tab; only it remains visible.",
			"Only the approved tab is visible.",
			"Only that tab is shared.",
		},
		[]string{
			"The shared tab is visible.",
			"Only it is visible.",
			"Share this tab. The window is visible.",
			"A tab is shared.",
		})

	check("launch-video-web-console-editor", "atomic save preserves file mode",
		[]string{
			"Save atomically and preserve file mode.",
			"Save completes atomically; file mode is preserved.",
			"File mode is preserved by an atomic save.",
			"An atomic write preserves permissions.",
			"Atomic saves preserve your original file mode.",
		},
		[]string{
			"Save atomically.",
			"Preserve file mode.",
			"Saves are atomic. Keep the draft open.",
			"Save atomically and preserve content.",
			"File mode is preserved.",
		})

	check("technical-blog-resume-manuscript", "evidence checklist",
		[]string{
			"## Confirm the whole book before handoff\n\nTell the writer only when evidence demonstrates completion.\n\n- An assembled signal confirms the snapshot.\n- A checkpoint is not completion proof.",
			"## Evidence to confirm before handoff\n\n- The final event is assembled.\n- Any retry kept the original key and plan.",
			"Before handoff, check:\n\n- The final event is assembled.\n- The whole book was confirmed.",
			"## Proof before handoff\n\n* The snapshot is complete.\n* The retry used the original key.",
			"## Confirm before handoff\n\n• The final event is assembled.\n• The book is complete.",
		},
		[]string{
			"## Confirm the whole book before handoff\n\nTell the writer only when evidence demonstrates completion.",
			"## Next steps\n\n- Install the tool.\n- Run the command.",
			"## Confirm the whole book before handoff\n\n- Only one bullet.",
			"Confirm the whole book before handoff. Check the assembled signal.",
			"## Notes\n\n- Check the assembled signal.\n- Confirm the whole book.",
		})
}
