package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTimedScriptPromptSuppliesExplicitBeatPlanAndBudgets(t *testing.T) {
	message := "Write a 20-second vertical creator-style script with a synthetic host and on-screen captions. The host must speak within 2.7 words per second overall (at most 54 spoken words) and within each timed beat. Keep the whole script within 160 total words."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	require.True(t, timing.RequiresSpeech)
	require.Equal(t, 160, timing.TotalMax)
	require.Equal(t, 51, timing.SpokenMax, "production pace stays stricter than the brief ceiling")
	require.Less(t, timing.SpokenMax, 54)

	r := Run{Request: Brief{Message: message}, Situation: &Situation{ID: "ai-ugc", TimedScript: true}, ScriptTiming: timing}
	instructions := r.scriptInstructions()
	require.Contains(t, instructions, "[0:00-0:05], [0:05-0:10], [0:10-0:15], [0:15-0:20]")
	require.Contains(t, instructions, "[0:00-0:05] at most 13 spoken words")
	require.Contains(t, instructions, "[0:15-0:20] at most 13 spoken words")
	require.Contains(t, instructions, "43 to 51 words")
	require.Contains(t, instructions, "at most 160 words total")
	require.Contains(t, instructions, "caption-only caveats")
	require.Contains(t, instructions, "never inside square brackets like [Speech]:")
	require.Contains(t, instructions, "04:00 is four minutes, not four seconds")
	require.Equal(t, "[0:00-0:05] at most 13 spoken words; [0:05-0:10] at most 13 spoken words; [0:10-0:15] at most 13 spoken words; [0:15-0:20] at most 13 spoken words", strings.Join(scriptBeatPromptListForTest(timing), "; "))
}

func scriptBeatPromptListForTest(timing *ScriptTiming) []string {
	_, budgets := scriptBeatPromptLists(timing, scriptBeatsFor(timing.DurationSeconds))
	return budgets
}

func TestTimedScriptHonorsExplicitTotalBudgetAndLeavesRoomForCaveats(t *testing.T) {
	message := "Write a 15-second vertical creator-style script with a synthetic host and on-screen captions. The host must speak: keep spoken words within 2.7 words per second overall (at most 41 spoken words) and within each timed beat. Keep the whole script within 150 total words."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	require.Equal(t, 150, timing.TotalMax, "explicit brief total budget is honored")
	require.Equal(t, 38, timing.SpokenMax)
	require.Equal(t, 112, timing.TotalMax-timing.SpokenMax, "spoken budget leaves space for caption-only caveats")

	r := Run{Request: Brief{Message: message}, Situation: &Situation{ID: "ai-ugc", TimedScript: true}, ScriptTiming: timing}
	instructions := r.scriptInstructions()
	require.Contains(t, instructions, "32 to 38 words")
	require.Contains(t, instructions, "at most 150 words total")
	require.Contains(t, instructions, "identity disclosure and consent or privacy boundary")
	require.NotContains(t, instructions, "Web Console")
	require.NotContains(t, instructions, "Prose Studio")
}

func TestTimedScriptClockTimestampsDoNotTreat0400AsFourSeconds(t *testing.T) {
	markers, malformed := scriptBeatMarkers("[00:00-04:00] Action: Open.\n[04:00-08:00] Action: Save.")
	require.Empty(t, malformed)
	require.Len(t, markers, 2)
	require.Equal(t, scriptBeat{Start: 0, End: 240}, markers[0].Beat)
	require.Equal(t, scriptBeat{Start: 240, End: 480}, markers[1].Beat)

	timing := scriptTiming("Write a 20-second product film script with visual beats.", 0)
	require.NotNil(t, timing)
	reasons := strings.Join(timing.reviewIssues([]string{"[00:00-04:00] Action: Open.\n[04:00-08:00] Action: Save."}), "; ")
	require.Contains(t, reasons, "timed beat exceeds 20-second duration: ends at 240 seconds")
}

func TestTimedScriptReviewDetectsMalformedAndNoncontiguousBeats(t *testing.T) {
	timing := scriptTiming("Write a 15-second vertical script with a synthetic host.", 0)
	require.NotNil(t, timing)

	malformed := "[0:00-0:75] Host: Opening.\n[0:75-0:15] Host: Closing."
	require.Contains(t, strings.Join(timing.reviewIssues([]string{malformed}), "; "), "malformed timestamp")

	badStart := "[0:01-0:05] Host: Opening.\n[0:05-0:15] Host: Closing."
	require.Contains(t, strings.Join(timing.reviewIssues([]string{badStart}), "; "), "must start at 0:00")

	gap := "[0:00-0:05] Host: Opening.\n[0:06-0:15] Host: Closing."
	require.Contains(t, strings.Join(timing.reviewIssues([]string{gap}), "; "), "must be contiguous")

	short := "[0:00-0:05] Host: Opening.\n[0:05-0:10] Host: Closing."
	require.Contains(t, strings.Join(timing.reviewIssues([]string{short}), "; "), "do not cover the declared 15-second duration")
}

func TestTimedScriptReviewCountsOnlyLabeledSpeech(t *testing.T) {
	timing := scriptTiming("Write a 15-second vertical script with a synthetic host.", 0)
	require.NotNil(t, timing)

	noSpeech := "[0:00-0:05] Visual: Show the editor.\nCaption: Open Web Console.\nOn-Screen Text: Loop forever.\n[0:05-0:15] Visual: Show the result."
	require.Contains(t, strings.Join(timing.reviewIssues([]string{noSpeech}), "; "), "missing spoken track")

	visualOnly := scriptTiming("Write a 20-second product film script with timed visual beats.", 0)
	require.NotNil(t, visualOnly)
	require.False(t, visualOnly.RequiresSpeech)
	require.Empty(t, visualOnly.reviewIssues([]string{"[0:00-0:05] Visual: Show the editor.\n[0:05-0:10] On-Screen Text: Open the file.\n[0:10-0:20] Visual: Save."}))

	vo := "[0:00-0:05] VO: " + strings.Repeat("word ", 8) + "\nCaption: " + strings.Repeat("caption ", 60) + "\n[0:05-0:15] Voiceover: " + strings.Repeat("word ", 20)
	require.Empty(t, timing.reviewIssues([]string{vo}), "VO lines count as speech and captions do not")

	bracketed := "[0:00-0:05] [Speech]: " + strings.Repeat("word ", 14) + "\n[0:05-0:15] Speech: " + strings.Repeat("word ", 20)
	reasons := strings.Join(timing.reviewIssues([]string{bracketed}), "; ")
	require.NotContains(t, reasons, "missing spoken track")
	require.Contains(t, reasons, "not bracketed [Speech]")
	require.Contains(t, reasons, "timed beat 0-5s has 14 spoken words, maximum 13")
}

func TestTimedScriptReviewRejectsTooManySpokenWordsInBeat(t *testing.T) {
	timing := scriptTiming("Write a 20-second vertical script with a synthetic host. Keep spoken words within 2.7 words per second overall (at most 54 spoken words) and within each timed beat.", 0)
	require.NotNil(t, timing)

	over := "[0:00-0:05] Speech: Short opener here.\n[0:05-0:10] Speech: Another short line here.\n[0:10-0:17] Speech: A clear closing line.\n[0:17-0:20] Speech: " + strings.Repeat("word ", 11)
	reasons := strings.Join(timing.reviewIssues([]string{over}), "; ")
	require.Contains(t, reasons, "timed beat 17-20s has 11 spoken words, maximum 8")
	require.True(t, timing.outside([]string{over}), "review hook triggers a revision")

	within := "[0:00-0:05] Speech: Short opener here.\n[0:05-0:10] Speech: Another short line here.\n[0:10-0:17] Speech: A clear closing line.\n[0:17-0:20] Speech: " + strings.Repeat("word ", 8)
	require.Empty(t, timing.reviewIssues([]string{within}))
}

func TestTimedScriptFinalEnforcementRejectsPerBeatOverrun(t *testing.T) {
	message := "Write a 20-second product film script for Web Console's file editor. Keep the whole script within 160 total words. Keep any spoken narration within 2.7 words per second overall (at most 54 spoken words) and within each timed beat (round partial seconds up)."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	draft := "[0:00-0:05]\nSpeech: Host: Edit writable UTF-8 files.\n[0:05-0:10]\nVisual: Save the file.\n[0:10-0:15]\nVisual: Reload from disk.\n[0:15-0:20]\nSpeech: Host: The editor stays hidden for read-only files, archive members, SVGs, binary formats, and oversized files."
	r := Run{
		Request:      Brief{Message: message},
		Situation:    &Situation{ID: "launch-video", TimedScript: true},
		ScriptTiming: timing,
		Drafts:       []string{draft},
	}
	err := r.enforceScriptTiming()
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed beat 15-20s has 15 spoken words, maximum 14")
	require.NotContains(t, r.Drafts[0], "Speech: Host:", "final output avoids nested speech labels")
	require.Contains(t, r.Drafts[0], "Speech: The editor stays hidden", "spoken facts remain intact")
}

func TestTimedScriptFinalEnforcementCleansLabelsAndAcceptsWithinBudget(t *testing.T) {
	message := "Write a 20-second vertical creator-style script with a synthetic host and on-screen captions."
	timing := scriptTiming(message, 0)
	require.NotNil(t, timing)
	draft := "[0:00-0:05]\nSpeech: Host: Open writable files.\n[0:05-0:10]\nVisual: Save the file.\n[0:10-0:15]\n[Speech]: Cancel keeps the draft open.\n[0:15-0:20]\nHost: Reload from disk when content changes."
	r := Run{Request: Brief{Message: message}, Situation: &Situation{ID: "ai-ugc", TimedScript: true}, ScriptTiming: timing, Drafts: []string{draft}}
	require.NoError(t, r.enforceScriptTiming())
	require.Contains(t, r.Drafts[0], "Speech: Open writable files.")
	require.Contains(t, r.Drafts[0], "Speech: Cancel keeps the draft open.")
	require.NotContains(t, r.Drafts[0], "[Speech]:")
}

func TestTimedScriptProductionNeverLooserThanAcceptancePace(t *testing.T) {
	message := "Write a 15-second vertical creator-style script with a synthetic host. Keep any spoken narration within 2.7 words per second overall and within each timed beat."
	timing := scriptTiming(message, 300)
	require.NotNil(t, timing)
	require.LessOrEqual(t, timing.SpokenMax, 41, "overall spoken budget matches the 2.7 words/second ceiling")
	require.LessOrEqual(t, timing.beatSpokenLimit(5), 14, "per-beat spoken budget matches the rounded-up ceiling")
	require.Equal(t, 14, timing.beatSpokenLimit(5))
}

func TestTimedScriptPreservesUntimedAndAudioOnlyFlows(t *testing.T) {
	require.Nil(t, scriptTiming("Write a vertical creator-style script with captions.", 0))
	untimed := Run{Request: Brief{Message: "Write a vertical creator-style script with captions."}}
	require.Empty(t, untimed.scriptInstructions())

	audioTiming := scriptTiming("Write a 15-second audio-only radio script with a narrator.", 0)
	require.NotNil(t, audioTiming)
	require.True(t, audioTiming.AudioOnly)
	require.True(t, audioTiming.RequiresSpeech)
	r := Run{Request: Brief{Message: "Write a 15-second audio-only radio script with a narrator."}, Situation: &Situation{ID: "ai-ugc", TimedScript: true}, ScriptTiming: audioTiming}
	instructions := r.scriptInstructions()
	require.Contains(t, instructions, "timed audio script")
	require.Contains(t, instructions, "do not add visual directions or on-screen captions unless asked")
	require.Contains(t, instructions, "[0:00-0:05], [0:05-0:10], [0:10-0:15]")
	require.Contains(t, strings.Join(audioTiming.reviewIssues([]string{"[0:00-0:05]\nCaption: No speech."}), "; "), "missing spoken track")
}
