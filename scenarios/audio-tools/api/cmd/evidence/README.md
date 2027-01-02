# Paired dictation diagnostics

From the Audio Tools API directory, run

```sh
go run ./cmd/evidence compare-dictation --plan cohort.json --records producers.jsonl
```

Pass raw decoder records with `--text-policy` to compare recognition and
filtering in the same run. The top level keeps the original scores.
`after_default_unary_text_policy` scores the same pairs after Audio Tools
normalizes each hypothesis and applies its default unary text policy.
Both reports use the producer fingerprints from the plan. The nested
report recomputes differences against the filtered baseline and omits
latency because the run did not measure delivery time.

To filter archived drafts before making a routing decision, send
`{"text_policy":true,"texts":["Meet me tomorrow.","Thanks for watching."]}`
on standard input to `evidence apply-dictation`. This runs the same default
unary text policy without passing any labels or scores. Suppression leaves
an empty string in place. The request takes either `text_policy` or a serving
`contract`. [Offline retry plans](../../../docs/reference/dictation-trials.md#replay-a-second-decoder-on-weakly-voiced-speech)
use this batch operation on both drafts.

For each route and condition, the nested report groups nonblank drops
under `suppression` by rule. `speech_dropped` counts speech cases and
`exact_lost` counts those that previously matched the normalized reference.
Read `edits_added` and `edits_removed` separately so improvements cannot
hide regressions. `false_insertions_prevented` counts no-target events.
With `--paired-cases`, each dropped case includes `suppression_rule` and
`policy_error_delta`. This delta compares the same decoder after and before
filtering, in word edits for speech or false insertions for controls.
The existing `error_delta` still compares routes against the baseline.

This diagnostic uses the default stages with no engine override, confidence
signals, speaker isolation or audio. It models neither upstream silence
detection nor streaming review and insertion. Compare speech omissions
and background false insertions together. Use `--paired-cases` to identify
individual transcripts lost to suppression without printing their text.

Add `--paired-cases` to include each condition and route’s results in cohort
order. Positive deltas indicate more errors or longer latency than the baseline.
Speech errors count word edits. Each speech row includes nonzero
`substitutions`, `word_insertions` and `deletions` from the same alignment.
Subtract deletions and substitutions from `words` to count matches. Add
substitutions and insertions to count unmatched output words. A retry can
replace every deletion with a substitution and leave the error delta at zero.
These counts alone cannot identify who spoke or where wrong words came from. No-target controls count false insertions
separately. Missing timings omit the delta. The optional rows include case keys
and counts without audio or transcripts. Keep case keys free of private text.

For a known competing speaker, optionally set `background_text` in each
annotated plan case. Keep this text private and independent of model outputs.
With `--paired-cases`, `background_overlap` counts distinct normalized
three-word sequences in that transcript absent from the target reference
(`eligible_triples`), how many appear in output (`matched_triples`), and
the number of output positions they cover (`covered_output_words`).
Overlapping hits count each position once. Repeated occurrences cover new
positions. A zero eligible count gives no usable comparison. Short phrases,
paraphrases and recognition errors can escape detection. Coincidences are
possible. Use mismatched transcripts as controls. These counts cannot prove
speaker identity or authorize insertion. They do not change word error rate.

Use `--phrase-deltas` to include paired cases with `max_extra_copies` and
`max_missing_copies`. Each compares the same normalized three-word sequence
across both texts and reports the largest change in copies beyond the first.
Zero values are omitted. Equal peaks can hide a substitution. These counts
need references and cannot establish that a live decoder is looping.

Add `--filter-bound` to report `filter_floor` for each speech group and,
with `--paired-cases`, each speech case. This is the smallest possible edit
count after deleting any subset of recognized words with knowledge of the
reference. It equals the reference length minus the longest common subsequence
length under the usual word normalization. A floor near the observed edit
count means filtering alone offers little improvement. Shared words can
match by chance, so this diagnostic cannot establish speaker identity.
Controls retain their separate false-insertion score.

For speech where either side repeats a three-word sequence, paired cases
include `repetition`. The two peaks are the maximum occurrence counts
of any triple on each side. For each distinct triple, the first occurrence
is free. Comparing the remaining copies yields `missing_copies` and
`extra_copies`. Matching uses the default word-error normalization and
includes overlapping windows. A single changed word can affect several
windows. These diagnostics do not affect word error rate or trigger a retry.
They require the reference text and are for offline analysis only.

When several conditions derive from one recording, set the same optional
`source_id` on those plan cases. Use an opaque recording ID, distinct from
speaker identity or a shared script. The report groups tagged variants under
`by_source[source_id][route_id]` and counts improvements and regressions
separately, even if their total error delta cancels. Untagged cases still
contribute to condition scores. The tool checks that a source has one reference
and target status. The producer must establish shared recording provenance.
Variants are correlated observations.

With `--paired-cases`, each tagged source and route also reports
`regression_cost.total`, the sum of positive error deltas, and
`regression_cost.worst_variant`, the largest positive delta or zero.
A gain of five edits and a loss of five yield zero net change and five
additional errors on the harmed variant. For no-target sources these
counts use binary false insertions per variant. Compare like-sized
variant sets and keep speech and control costs separate.

Use `--text-drift` when changing runtimes or comparing formatting. Each
condition reports how many case outputs differ from the baseline verbatim,
how many differ after WER normalization, and how many changed verbatim at
the same error count. The last two counts can overlap. With `--paired-cases`,
`text_change` distinguishes `unchanged`, `same_normalized_text` and
`normalized_text_changed`. Controls are included. Normalization can hide
changes to amounts and punctuation. The report exposes neither text nor
text hashes. It cannot detect changes to token boundaries or timestamps.

Use `--word-overlap` to compare two recognizers at the same normalized
reference positions. For each condition and route, `word_overlap` splits
speech words into four counts. Both routes matched the word, only the
baseline matched, only the other route matched, or neither matched.
These counts sum to `words`. Insertions have no reference position and
remain separate in `word_insertions`. No-target controls are excluded.

The same block counts maximal runs of at least three consecutive words
deleted by the baseline. A run touching the beginning or end is counted
once under `edge_omissions`. All others go under `interior_omissions`.
Each group reports runs, words and the number of those words matched
by the compared route. Use the recognizer with suspected omissions as
`baseline`. Repeated words follow the evaluator's deterministic edit path.
These are text alignments. They cannot locate a microphone dropout or
establish that a replacement preserves meaning. The report contains no
additional transcript content. The option also applies to the separately
scored `--text-policy` output.

Use `--source-influence` to see how much each route depends on one source.
Give every speech case a `source_id` and include at least two speech sources.
Keep identical speech audio under one source. The report excludes no-target
controls from `speech_source_influence`. For each route, `edit_delta` sums
speech edits relative to baseline. The tool removes each source with all its
variants in turn and reports the smallest and largest remaining deltas.
A negative total with a positive `max_remaining_delta` means removing one
source reverses the aggregate gain. This check uses edit counts and makes
no claim about statistical significance or independent speakers.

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

To compare vocabulary alone, give both arms the same window and history.
Set the optional `initial_prompt` on one or both arms to the exact decoder
hint, for example `"docs slash note dot md, docs slash notes dot md."`.
Use a single trimmed line of up to 4096 UTF-8 bytes. The private plan and
its saved copy contain the hint. Use synthetic terms and keep artifacts
private. The ASR endpoint must accept multipart `initial_prompt` for both
vocabulary and rolling history. This transport change versions all route
fingerprints, including runs with no initial hint.

Producer metadata includes `provider_calls` after segmentation and
`prompt_prefix_matches` for requests starting with the configured nonempty
hint, alone or followed by history. Short segments can withhold vocabulary.
Identical history can also match. These counts exclude internal retries and
do not attest that the model used the hint. The report scores spoken text
before any editor formatting or user choice.

To test the effect of long quiet intervals, compare the same arm with
and without `"decode_pause_ms": 800`. Zero or omission keeps all audio.
The experimental setting accepts multiples of 20 from 400 through 1180.
Only the decoder copy changes. A completed internal gap of at least 1200 ms
below RMS 8 in signed PCM16 units keeps equal padding on both sides. The
segment and original WAV retain their original duration. Word timestamps
map back to that duration. An interval crossing a removed gap invalidates
the timing sequence. `metadata.decoder_samples` counts samples submitted
across provider calls, including overlap and excluding internal retries.
Compare word deletions and substitutions separately and check that the
decoder sample count actually changed. A steady background above the
energy threshold can prevent shortening. This option leaves serving
defaults unchanged.

For synthetic or aligned recordings, add a top-level `required_speech`
map to the replay plan. Each key is the SHA-256 of a positive case WAV.
Supply nonempty half-open sample intervals on the original 16 kHz clock.

```json
{
  "required_speech": {
    "<audio_sha256>": [{"start_sample": 16000, "end_sample": 20800}]
  }
}
```

Replay stores source ranges skipped by segmentation (including leading and
trailing samples) in `metadata.segmenter_omissions` and pause cuts in `metadata.decoder_omissions` with the
one-based provider call, inclusive start and exclusive end. Even a single
required sample skipped by segmentation or cut on any call marks the attempt incomplete with
`required_speech_omitted` and prevents scoring. Subsequent cases still
run. This checks audio sent to the provider. It cannot detect filtering or
missed words inside the recognizer.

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

## Recorded speech transfer metrics

Use the SHA-256 of the **exact cohort file** pinned by the evaluation plan.
Obtain it independently of the producer records. Run the following from
the API directory.

```sh
go run ./cmd/evidence compare-dictation --plan cohort.json \
  --records producers.jsonl --transfer-sha256 "$CASE_MANIFEST_SHA256"
```

In the cohort file, include a top-level `transfer_cohorts` mapping from
every condition name to one of four roles. For example,

```json
{
  "transfer_cohorts": {
    "simulated": "primary",
    "quiet_whisper": "whisper",
    "whisper_cafe": "whisper",
    "read_speech": "ordinary",
    "empty_room": "background"
  }
}
```

All four roles require observations. Give each case an opaque `source_id`
for its original recording. Give variants of that recording the same ID
and keep them in one role. The comparator rejects duplicate audio hashes,
source overlap across roles, incomplete route pairs and mismatched files.
Only background cases use `no_target`. It cannot determine the speaker or
recording conditions from a digest. Audit those labels before pinning.

The transfer report gives source counts and full-precision metrics for each
route. Pool edits and reference words within each speech role. The primary
role supplies `word_error_rate`. The other roles supply
`word_error_rate.whisper`, `word_error_rate.ordinary` and
`false_insertion_rate.background` for the Model Forge evaluation pin.
The last rate counts nonempty responses divided by background attempts.
Use the baseline and candidate route maps at the same processing stage.
Raw decoder outputs measure decoder behavior only. A relative tie can still
mean every control failed. This report alone does not authorize promotion.

## Qualifying a dictation route on an isolated Linux CPU

Use the existing [experiment runner](../../../scripts/audio_tools_improve.py)
for a matched comparison. The Linux host needs RootlessKit with user and PID
namespaces, the installed `resource-whisper` bridge, and the installed native
runtime and model declared in [the Whisper resource](../../../../../resources/whisper/resource.json).
The operation checks both digests, uses the declared CPU arguments and
verifies the running worker's command line and listener. It acquires the
runner's local inference lock. A busy slot, unavailable namespace, missing
artifact or digest mismatch stops the capture. It never installs, contacts
or changes the shared service.

1. Freeze a `software_regression` cohort before recognition. Each entry in
   `cases` needs an opaque `case_key`, `source_kind` set to
   `first_party_control`, a nonempty `reference`, an absolute `audio_path`
   to a PCM16 WAV and the lowercase SHA-256 of the WAV in `audio_sha256`.
   Keep all intended attempts. Require at least four unique recordings and
   a distinct case key per recording. Hold no-target tests separately.
2. Pin a tier and critic fixtures. Use the same decoder for every transform
   of one model so all candidates receive the same unedited transcripts.
   A local plan using the checked-in cleanup contract looks like this.

```json
{
  "schema": "audio-tools.experiment/v1",
  "cohort": "frozen.json",
  "tier": "tier.json",
  "fixtures": "writing-controls.json",
  "baseline": "whisper-small",
  "decoders": {"local": {"model": "whisper-small", "isolated_cpu": true}},
  "routes": {
    "whisper-small": {"id": "whisper-small@v1", "decoder": "local"},
    "dictation-cleanup-v1": {
      "id": "dictation-cleanup@v1", "decoder": "local", "transforms": ["cleanup"]
    }
  }
}
```

3. From the API directory run the plan with a new output directory. A
   capture budget smaller than the cohort pauses before launch. Resume
   with the same plan, source and output directory and a sufficient budget.

```sh
python3 ../scripts/audio_tools_improve.py run --plan plan.json --out-dir trial
python3 ../scripts/audio_tools_improve.py status --out-dir trial
```

The runner invokes `evidence capture-cpu --cohort frozen.json --model
whisper-small --out NEW_DIR`. The entire generation runs in a new PID
namespace with only loopback networking. Readiness checks the authenticated
listener without submitting audio. The first uncontested request is cold
and subsequent requests are warm. Production health probes can consume
ordinal 1, so an arbitrary first client request cannot substitute for it.
The operation uses the Audio Tools Connect handler with default settings.
The worker, bridge and edge launch plus listener readiness contribute to
`startup_ms`. Each `latency_ms` measures local provider inference and
`handler_ms` measures the handler call. These exclude end-user delivery.

A complete generation publishes `receipt.json`, one `<case_key>.stt.json`
per case and `cases.json` for diagnostic replay. Interrupted generations
remain in a sibling `.partial-` directory. Retry with a fresh generation.
The runner locks the original cohort, captures, receipt, calibration,
source evidence database and input files. Keep the lock independent of
candidate reports. It checks local integrity without attesting who wrote the files.

4. Review the fixed-reference decisions. A passing result still needs an
   explicit import. Use a separate disposable destination for software
   verification. The following example assumes both reports qualified.

```sh
db=$(mktemp -d)/software.db
ev=trial/evidence
"$ev" qualify --db "$db" --lock trial/lock.json --result trial/whisper-small/result.json
"$ev" qualify --db "$db" --lock trial/lock.json --result trial/dictation-cleanup-v1/result.json
"$ev" explain --db "$db" --job dictate --platform linux/amd64 --condition cpu
"$ev" snapshot --db "$db"
```

Every take must be present, local, recent and exactly correct after the
declared Go transform. Any rejection, critical defect, review, failed
sensor, missing phase, worker substitution or changed input blocks admission.
The verifier checks the locked cohort order, generation, sequence numbers,
audio and capture hashes, model, backend and timings. Archived, prompted,
denoised and unidentified-speaker experiments cannot qualify the standard
route. The current rule expires measurements after 30 days. The selector
checks matched cohorts, corpus WER, exact fraction and latency. A tie can
select a different route by ID alone. Inspect the decision before making
any claim of improvement.

5. To withdraw a qualification, use the exact `result_sha256` from the
   import or snapshot. A verified failed report can also veto its route.

```sh
"$ev" rollback --db "$db" --result-sha256 "$RESULT_SHA256" --reason "canary failed"
"$ev" ingest-rejection --db "$db" --lock failed/lock.json --result failed/whisper-small/result.json
"$ev" explain --db "$db" --job dictate --platform linux/amd64 --condition cpu
```

The next selection uses a remaining qualified local route if available.
A changed worker can also revoke a qualification during service. A
rejected base cannot return through a transform. Software regression
results grant no formal release or deployment approval.
