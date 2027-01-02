# Composition fidelity and timed scripts

Prose Studio's compose path keeps generated deliverables faithful to the brief
and supplied material. The checks below are general rules; they do not depend
on a specific audience case or a fixed template.

## Timed scripts

`ai-ugc` and `launch-video` situations carry `timedScript: true` in the
situation library. For a request with a duration such as `15-second` or
`20-second`, the compose path records a separate `ScriptTiming` budget:

- spoken words are budgeted at a default 140 words per minute (or the
  situation's configured pace),
- the complete script, including picture/action directions and on-screen
  text, gets a bounded total word budget,
- the prompt asks for a short header naming the requested format and runtime,
  contiguous time ranges that cover the duration, and separate spoken and
  on-screen content.

A timed script is not a narration-only deliverable. It does not set the
narration `Timing` field, so the spoken-only prompt and narration checks stay
with narration situations (`educational-video`, `minecraft`, `in-this-town`).
When a timed script exceeds its total budget or omits the requested format,
runtime or timed beats, the review pass shortens or repairs only those points
and preserves every requested fact, privacy boundary and closing line.

## Email fidelity and word limits

Evidence-backed email drafts keep each requested event meaning, effect,
condition, consequence and action within an explicit word limit such as
`at most 115 words`. The prompt and review pass tell the writer to shorten
greetings, framing, repetition and background before dropping a requested
point. Selected source statements are carried as a checklist for the review,
and a missing point or over-limit draft produces a precise review issue. Local
runs receive at most one bounded follow-up review, matching the existing
fidelity path; no extra generation strategy is added. The same findings surface
as length checks on the exact candidate.

## Literal and structural fidelity

Longer evidence-backed completion requests get a fidelity audit. The review
pass checks the candidate against the brief and supplied material for:

- exact literal strings copied from the brief or material: commands, flags,
  product and feature names, code spans, quoted lines and required closing
  lines,
- explicit trigger conditions, privacy boundaries and limitations, which must
  not be weakened into looser paraphrases or dropped,
- requested structure, such as a Markdown heading plus one list item per entry
  when a heading and scannable list are requested,
- escaped newline cleanup outside fenced code blocks.

Local runs receive one bounded follow-up review if a required literal or the
timed-script budget is still unmet. Short requests, manual material jobs and
revisions keep their existing single pass so ordinary writing is not slowed or
over-edited. The audit never adds facts beyond the request and supplied
material, never exposes hidden metadata, and never invents missing details.

## Related code and tests

- `api/internal/prose/compose_script.go`: timed-script budget and guidance.
- `api/internal/prose/compose_fidelity.go`: literal, structure and audit checks.
- `api/internal/prose/compose_fidelity_test.go`: focused regression tests.

Run focused tests from `scenarios/prose-studio/api`:

```sh
go test -count=1 ./internal/prose -run 'TestTimedScript|TestFidelity|TestTechnicalArticleUnescapes|TestAudienceFormats|TestStudioDraftLifecycle'
```
