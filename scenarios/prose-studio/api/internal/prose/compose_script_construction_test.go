package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScriptConstructionStripsLeadingSituationArtifactAndIsolatesClosingAction(t *testing.T) {
	message := "Write a 20-second product film script with timed beats, short on-screen text and one closing CTA."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	draft := strings.Join([]string{
		"launch-video",
		"20-second",
		"",
		"[0:00-0:05]",
		"Visual: Show Edit, Save, and Cancel.",
		"[0:05-0:10]",
		"Visual: Show Reload from disk.",
		"[0:10-0:15]",
		"Visual: Show an atomic save.",
		"[0:15-0:20]",
		"On-screen text: Hidden for binaries/large files. | Try Web Console",
	}, "\n")
	r := Run{
		Request:      Brief{Message: message},
		Situation:    &Situation{ID: "launch-video", TimedScript: true},
		ScriptTiming: timing,
		Drafts:       []string{draft},
	}
	require.NoError(t, r.enforceScriptTiming())
	out := r.Drafts[0]
	require.False(t, strings.HasPrefix(out, "launch-video"))
	require.Contains(t, out, "On-screen text: Hidden for binaries/large files.\nClosing action: Try Web Console")
	require.True(t, strings.HasSuffix(out, "Closing action: Try Web Console"))
	require.Equal(t, 1, strings.Count(out, "Try Web Console"))

	mixedMessage := "Write a 15-second product film script with timed beats and one closing action."
	mixedTiming := scriptTiming(mixedMessage, 0)
	require.NotNil(t, mixedTiming)
	mixed := strings.Join([]string{
		"[0:00-0:05]",
		"Visual: Show the isolated browser.",
		"[0:05-0:10]",
		"Visual: Show Approve one tab or Decline.",
		"[0:10-0:15]",
		"On-screen text: Take control. Share only one tab.",
	}, "\n")
	mixedRun := Run{
		Request:      Brief{Message: mixedMessage},
		Situation:    &Situation{ID: "launch-video", TimedScript: true},
		ScriptTiming: mixedTiming,
		Drafts:       []string{mixed},
	}
	require.NoError(t, mixedRun.enforceScriptTiming())
	require.Contains(t, mixedRun.Drafts[0], "On-screen text: Take control.\nClosing action: Share only one tab.")
	require.True(t, strings.HasSuffix(mixedRun.Drafts[0], "Closing action: Share only one tab."))
}

func TestScriptConstructionDoesNotStripMentionOrAddUnrequestedCTA(t *testing.T) {
	r := Run{Situation: &Situation{ID: "launch-video"}}
	require.Equal(t, "launch-video", r.stripLeadingSituationID("launch-video"), "a draft with no other content is left alone")
	require.Equal(t, "20-second\nlaunch-video", r.stripLeadingSituationID("20-second\nlaunch-video"), "only a leading artifact line is removed")
	require.Equal(t, "20-second\nBody.", r.stripLeadingSituationID("\nlaunch-video\n\n20-second\nBody."))

	message := "Write a 15-second product film script with timed beats and short on-screen text."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	draft := strings.Join([]string{
		"[0:00-0:05]",
		"Visual: Show the isolated browser.",
		"[0:05-0:10]",
		"Visual: Show Approve one tab or Decline.",
		"[0:10-0:15]",
		"On-screen text: Take control. Share only one tab.",
	}, "\n")
	unrequested := Run{
		Request:      Brief{Message: message},
		Situation:    &Situation{ID: "launch-video", TimedScript: true},
		ScriptTiming: timing,
		Drafts:       []string{draft},
	}
	require.NoError(t, unrequested.enforceScriptTiming())
	require.Equal(t, draft, unrequested.Drafts[0], "no closing label or CTA is added when the brief does not request one")
}

func TestScriptInstructionsDistributeExplicitListsAndIsolateClosingAction(t *testing.T) {
	message := "Write a 20-second product film script with timed beats, short on-screen text and one closing CTA. Use only supplied UI states: Edit, Save, Cancel, Reload from disk, and the editor hidden for read-only files, archive members, directories, SVGs, binary formats and oversized files."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	r := Run{
		Request:      Brief{Message: message},
		Situation:    &Situation{ID: "launch-video", TimedScript: true},
		ScriptTiming: timing,
	}
	instructions := r.scriptInstructions()
	for _, want := range []string{
		"explicit list of items, controls, exclusions or conditions",
		"distribute every item across the beats' visual directions and on-screen text",
		"even when the spoken track is tight",
		"Closing action: ...",
		"never combine the closing action with another instruction or caption",
		"never start with or append the internal situation ID",
	} {
		require.Contains(t, instructions, want)
	}
}

func TestSourceEditorChecksExplicitItemsIndividually(t *testing.T) {
	for _, want := range []string{
		"check the draft item by item",
		"each named control, state, exclusion, condition, qualifier, list element",
		"every item in an explicit list",
		"visual directions and on-screen text when the spoken track is tight",
		"one requested closing action appears alone on the final text line",
		"no unrequested CTA or stray identifier",
	} {
		require.Contains(t, sourceEditorInstruction, want)
	}
}
