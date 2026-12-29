# Audience acceptance fixtures and frozen replay

The audience acceptance checks verify source-backed briefs, media constraints
and draft failure reasons without contacting a model. Live execution stays
opt-in through `TestAudienceLive` and the local AI Gateway; see
[writing desk acceptance checks](../guides/writing-desk.md#audience-acceptance-checks).

## Fixture layout

All data lives under `api/internal/prose/testdata/audience/`:

| Path | Contents |
| --- | --- |
| `cases/NN-<id>.json` | One case per brief. Preserve the case `id`, `message`, `evidence`, audience and medium when editing checks. |
| `samples.json` | One realistic accepted variant for every case. |
| `frozen/aud8-<id>.json` | Frozen drafts from the first live audit. They record the expected decision and the reasons that must or must not appear. |

The Go tests stay modular: case loading in `audience_acceptance_test.go`,
validation in `audience_validate_test.go`, and timing/speech rules in
`audience_timing_test.go`. Every quoted evidence excerpt is checked against its
tracked public repository file before any live call.

## What is validated

- Character and total-word limits for prose and structured scripts. Video
  cases 03, 04, 07 and 08 keep overall word limits of 150, 160, 160 and 160.
- Timed beats such as `[0:00-0:03]`, `0:00-0:03` and `0-3s`: two or more beats,
  starting at zero, ordered and bounded by the declared duration, with text
  reaching the end. A bare "15-second" sentence is not a timed script.
- Spoken pacing of at most 2.7 spoken words per second, enforced both overall
  and per timed beat with partial seconds rounded up (15s allows 41, 20s
  allows 54, 3s allows 9). A brief that requires a host must include a spoken
  track; captions, on-screen text, visual directions, overlays and cues never
  count as speech.
- Spoken length for scripts that label `Host:`, `Speech:`, `Audio:`,
  `Narrator:`, `Voiceover:`, `VO:`, `V.O.:` and similar lines, including nested
  labels and parenthetical qualifiers. Video briefs state their total-word and
  spoken-pacing limits explicitly so generation receives the same contract.
- Required behavior with accepted wording variants, scannable directory
  entries including bold labels, and per-case forbidden invented claims.
- Rejection of invented UI button labels, wrong CLI command spellings,
  unsupported prices/links/deadlines/testimonials and omitted real facts such
  as a timeout leaving the server request running.

## Offline checks and frozen replay

Run the offline suite from the API directory:

```sh
cd scenarios/prose-studio/api
go test -count=1 -run '^TestAudienceAcceptance' ./internal/prose
```

Replay any saved live receipt, including the first audit, without making model
calls:

```sh
PROSE_AUDIENCE_REPLAY=/tmp/prose5/live/aud8/audience-acceptance-2026-12-29T20-08-00-732321909Z.json \
  go test -count=1 -run '^TestAudienceAcceptanceReplay$' ./internal/prose
```

Replay logs each previous and current decision and fails only when a previously
accepted draft regresses. `TestAudienceAcceptanceFrozenRegressions` separately
asserts the expected aud8 decisions, including that false-positive reasons are
gone while genuine failures stay rejected.

## Adding a regression

Add or edit a JSON fixture instead of embedding prose in Go. Give a new frozen
draft a unique `version`/`source` or a new file under `frozen/`; state whether
it must be accepted, required reason substrings, and any reason substrings that
must not appear. Keep existing case IDs, briefs and evidence text stable.
