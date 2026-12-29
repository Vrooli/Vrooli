# Timed script length and beat handling

Timed video and audio scripts (`ai-ugc`, `launch-video`, and any other
`timedScript: true` situation) get their timing contract from
`api/internal/prose/compose_script.go`; beat parsing and review live in
`api/internal/prose/compose_script_beats.go`. Untimed prose and narration-only
situations keep the existing `NarrationTiming` flow and are unaffected.

## Generation contract

When the request names a duration, `scriptTiming` builds a `ScriptTiming` from
the requested seconds and the situation speaking pace (default 140 words per
minute):

- Spoken words are budgeted against the runtime; explicit brief ceilings such as
  `at most 41 spoken words` or `within 150 total words` tighten or set the budget
  without raising the production pace.
- The complete script, including directions and captions, has a separate total
  word ceiling. An explicit total ceiling is honored so spoken lines leave room
  for caption-only caveats such as identity disclosures or consent boundaries.
- Beats are planned automatically as contiguous, positive-length ranges covering
  the requested runtime, with at most 12 beats (five seconds per beat by
  default, at least two beats when the runtime allows). Each range gets a
  spoken-word limit proportional to its duration.
- The writer prompt (`scriptInstructions`) lists the exact `M:SS` boundaries and
  per-beat spoken limits, asks for plain `Speech:`/`Host:` labels, states that
  only labeled speech counts, warns that `04:00` is four minutes rather than
  four seconds, and requires every supplied caveat to remain in speech or
  on-screen text. Audio-only requests omit visual/caption requirements.
- Revision prompts reuse the same writer instructions, so a revised draft gets
  the same boundaries and budgets.

## Review hooks

`ScriptTiming.outside` remains the existing review trigger, so a draft that
violates the timing contract triggers the normal fidelity revision pass.
`ScriptTiming.reviewIssues` (also exposed as `Run.scriptReviewIssues`) returns
the specific reasons for a draft:

- malformed clock timestamps (single-digit seconds, seconds at or above 60, or
  clock ranges outside the requested duration; `04:00` parses as 240 seconds),
- missing timed beats, non-zero starts, gaps, overlaps, unread ends and coverage
  short of the requested duration,
- required spoken lines missing when the brief asks for a host or audio-only
  narration,
- spoken lines over the overall or per-beat limit, and
- bracketed speech labels such as `[Speech]:` (speech is still counted, but the
  review asks for plain labels).

Only speech-labeled lines count as spoken words: `Speech:`, `Host:`, `Narrator:`,
`Voiceover:`, `VO:`, `V.O.` and nested labels are recognized, including
`[Speech]:`. Captions, visual directions, actions, overlays, on-screen text and
cues are excluded from the spoken count. Visual-only timed scripts that do not
request a host are allowed without a spoken track.

## Verification

From `scenarios/prose-studio/api`:

```sh
go test -count=1 ./internal/prose -run 'TestTimedScript|TestAudienceAcceptance|TestAudience'
```
