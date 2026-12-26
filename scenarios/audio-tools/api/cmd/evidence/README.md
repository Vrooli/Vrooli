# Paired dictation diagnostics

From the Audio Tools API directory, run

```sh
go run ./cmd/evidence compare-dictation --plan cohort.json --records producers.jsonl
```

Add `--paired-cases` to include each condition and route’s results in cohort
order. Positive deltas indicate more errors or longer latency than the baseline.
Speech errors count word edits. No-target controls count false insertions
separately. Missing timings omit the delta. The optional rows include case keys
and counts without audio or transcripts. Keep case keys free of private text.

When several conditions derive from one recording, set the same optional
`source_id` on those plan cases. Use an opaque recording ID, distinct from
speaker identity or a shared script. The report groups tagged variants under
`by_source[source_id][route_id]` and counts improvements and regressions
separately, even if their total error delta cancels. Untagged cases still
contribute to condition scores. The tool checks that a source has one reference
and target status. The producer must establish shared recording provenance.
Variants are correlated observations.

For an accuracy diagnostic across backends, replace `platform` with
`route_platforms`, a map from every route ID to its required platform.
The report retains these pins under scope `cross_platform_accuracy` and
omits latency comparisons. Use this only for offline comparison, outside
replay plan generation and promotion.

Define the cohort independently of producer successes. Pin a platform and
a baseline route. Map each route ID to a distinct fingerprint covering
the model and settings. A minimal plan looks like this (replace the digest).

```json
{
  "platform": "linux/amd64-vulkan",
  "baseline": "a",
  "routes": {"a": "model-a", "b": "model-b"},
  "cases": [
    {"condition": "quiet", "case_key": "1", "audio_sha256": "<sha256 of WAV bytes>", "reference_text": "go"}
  ]
}
```

Supply one [ProducerRecord](ops/ingest.go) JSON object per route per case.
Use job `dictate`, `completed: true`, a unique (producer, record_id),
route_id, fingerprint, platform, audio_path and the exact case fields.
Include hypothesis_text even when empty. A completed empty response
on speech counts as deletions. For an absent target set no_target true
and leave reference_text empty on both inputs. Any non-whitespace
output counts as a false insertion. A producer must preserve failed
attempts as incomplete. The command verifies audio bytes and pairing.
Runtime identity and completion are producer attestations.

Each condition reports total edits divided by total reference words,
the substitution, insertion and deletion counts, normalized exact matches,
speech cases with no recognized words, separate controls and changes in error counts
against baseline. Nearest-rank p95 appears only with positive latency_ms
on every record of the group. Measure the same interval across producers.
Do not average group percentiles. The report includes case keys, so use
opaque IDs. Keep producer records and plans private.

The command reads files without ingesting observations or changing serving.
Use an independent holdout and product checks before considering promotion.

## Replaying local Whisper streams

Run the VAD streaming implementation directly against an existing local Whisper
server. Use a fresh output directory. The port defaults to 8090. The HTTP client
uses IPv4 loopback without environment proxies or redirects.

```sh
go run ./cmd/evidence replay-dictation --plan replay.json --inputs wavs --out run-001
```

Use the same cases as compare-dictation. Place each canonical mono 16 kHz PCM16
WAV under its lowercase SHA-256 digest with the extension .wav. Supply a
runtime label identifying the expected local engine and model. It is a
declaration and does not verify the loaded artifact. Replay derives its own
diagnostic platform and fingerprints from the recipe version, runtime label
and settings. Two arms with identical settings are rejected.

```json
{
  "runtime_label": "local-whisper-small-configured",
  "baseline": "current",
  "arms": {
    "current": {"max_segment_ms": 15000, "history_words": 20},
    "long": {"max_segment_ms": 30000, "history_words": 20}
  },
  "cases": [
    {"condition": "quiet", "case_key": "1", "audio_sha256": "<sha256 of WAV bytes>", "reference_text": "go"}
  ]
}
```

The English recipe feeds 50 ms chunks as fast as possible. It uses energy
detection, 1200 ms silence, 800 ms pre-roll and 200 ms trailing padding.
It requests server VAD. It excludes previews, speaker checks, writing, UI and
insertion. The per-attempt replay_elapsed_ms metadata includes processing
time. User-facing latency is unknown and excluded from comparisons.

The new directory contains the original replay.json, derived cohort.json
and private producers.jsonl. A streaming error preserves the partial result
for diagnosis with metadata.stream_failed set. The command continues across
the remaining cases, then exits unsuccessfully without a comparison.
Cancellation, invalid files and I/O errors stop the run. Recheck complete
runs with compare-dictation using cohort.json and producers.jsonl.
