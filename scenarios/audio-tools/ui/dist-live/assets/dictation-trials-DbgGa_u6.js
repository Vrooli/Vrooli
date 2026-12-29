const e=`# Compare local dictation routes

Run from the Audio Tools scenario directory. A plan binds a frozen cohort to named
decoder configurations and versioned routes. Each decoder runs once per recording.
All routes using it share the capture. The evidence command applies the actual
Go serving transforms in order, then joins the references and scores the pairs.
The resulting database uses the same schema as the selector. Each run has its own
directory. Starting a different plan requires no settings change or API restart.

## Exercise qualification and withdrawal

The checked-in [plan](../../scripts/testdata/experiment.json) needs local Whisper
Small, Linux network namespace support and a first-party control file. The
[CPU guide](../../api/cmd/evidence/README.md#qualifying-a-dictation-route-on-an-isolated-linux-cpu)
describes their contracts. Provide a tier with an ID, a nonempty list of reference
items with IDs, and an optional protected lexicon. Keep the tier and controls
unchanged during a comparison. This example uses the local AU5 controls when the
research topic is installed.

\`\`\`sh
topic="$HOME/.vrooli/research/topics/audio-tools"
suite="$(mktemp -d)"
cp scripts/testdata/{experiment,writing-controls}.json "$suite/"
cp "$topic/work/AU5/evidence/reference-tier-dictation.json" "$suite/tier.json"
cp "$topic/runs/operational-20261228/selection/ordinary/cases.json" "$suite/"
python3 scripts/audio_tools_improve.py run --plan "$suite/experiment.json" --out-dir "$suite/run"
python3 scripts/audio_tools_improve.py status --out-dir "$suite/run"
\`\`\`

The isolated worker uses the installed local model and a private namespace. Its
first inference is cold. Later inferences on that generation are warm. Startup,
handler and transcription durations are separate. With \`canary: true\`, the command
opens a disposable selector database, imports each qualification or rejection,
queries the choice from another process, then rolls back each admission in reverse
order. Read \`selection.json\` for the transitions. The live selector never opens this
database. A change between tied routes is not evidence of better writing.

## Run on new data

* To compare a Studio export, run
  \`python3 scripts/audio_tools_improve.py import-corpus --source export.json --out-dir "$suite/clips"\`.
  Use its \`cases.json\` as the cohort. Remove \`canary\` and \`isolated_cpu\` from the
  example to use the local Audio Tools CLI. Speaker checks stay on. An excluded
  speaker is reported as an incomplete capture. Exporting or importing a clip
  grants no training permission.
* For licensed validation, [dictation_corpus.py](../../scripts/dictation_corpus.py)
  checks source pins and isolates connected recordings and speakers. Keep the
  qualification partition sealed. Set \`unidentified_speakers: true\` only for
  an attributed validation cohort or a Forge diagnostic with unrelated speakers.
  Count no-target releases separately. This mode cannot test enrolled-user safety.
* For Forge diagnostics set \`cohort\` to \`episodes.jsonl\` with an explicit \`train\`
  or \`dev\` split. Use \`{"forge_policy":"strong"}\` in place of a decoder to
  compare a recorded development policy from the adjacent Forge report. The
  runner verifies the plan, episodes, traces, weights and output hashes. For
  two-microphone runs it pins both the float32 and int8 masks. The same mix can
  be scored with different requested speakers. All its recordings and speakers
  must stay in one split. Reported compute cost excludes capture and delivery.
  Use \`audio_tools\` to compare routes. The training score in \`forge_reward\` can
  tokenize contractions and hyphens differently. Inspect \`score_difference_cases\`
  for the affected case IDs, even when aggregate error totals agree.
* For new local configurations add a decoder with a local catalog model ID and
  optional \`denoise\` or \`initial_prompt\`. For a writing change add a route with
  its own version, decoder and ordered transforms. A dictionary route specifies
  \`["cleanup","dictionary"]\` and a path to a JSON object of source and replacement
  strings. Declared routes must match the registered contract. A new diagnostic
  name cannot change production behavior.
* For offline rescoring use \`cohort: "run/captures/local/cases.json"\` with
  \`{"model":"whisper-small","captures":"run/captures/local"}\`. To reuse a
  partial run, start a new directory with \`--reuse-captures-from OLD\`. Only
  matching recording, request and capture hashes can be reused. All seeded
  and archived runs are diagnostic.

## Replay a second decoder on weakly voiced speech

The [Model Forge replay](../../../../resources/model-forge/tools/audio_voicing_replay.py)
uses existing observations only. With the December 28 diagnostic installed, run
the pinned Small versus Parakeet comparison from the scenario directory.

\`\`\`sh
trial="$HOME/.vrooli/research/topics/audio-tools/runs/operational-20261228/quiet/plan"
out="$(mktemp -d)"
python3 scripts/audio_tools_improve.py run --plan "$trial/experiment.json" \\
  --max-captures 0 --out-dir "$out"
python3 scripts/audio_tools_improve.py status --out-dir "$out"
\`\`\`

For another comparison, use the original archive's \`cases.json\` and **one**
decoder with \`model\` and \`captures\` as described above. Leave the baseline
unchanged. Give each challenger a version, the same decoder and a
\`voicing_retry\` object. Use a separate experiment for writing transforms.

\`\`\`json
{
  "id": "second-voice@v1",
  "decoder": "original",
  "voicing_retry": {
    "model": "parakeet-tdt-v3-int8",
    "threshold": 0.45,
    "files": { "observations.jsonl": "<sha256 of the complete file>" }
  }
}
\`\`\`

Each file path is relative to the plan. Get the file digest with
\`sha256sum observations.jsonl\`. Store one JSON object per line with \`sha\`
equal to the original WAV SHA-256 and \`text\` equal to the measured second
decoder output. Optional fields are \`filtered\` (boolean), \`seconds\` and
\`duration\`. Retain blank responses. Exclude reference text and condition
labels. Each requested waveform must have exactly one observation across
the listed files. Missing, duplicate or changed observations stop the run.

The replay requires NumPy and 16 kHz mono PCM16. It applies the Go default
unary text policy before selection on both sides. It requests a second draft
only for nonempty primary text with pitch periodicity below the threshold
in (0, 1]. Low periodicity also occurs in noise. Empty or filtered drafts
cannot replace an abstention. The rule retains near matches, likely
truncations and disagreements about the presence of English negation.

Inspect \`decisions\` for requested and switched counts, \`producers.jsonl\` for
individual choices and \`comparison.json\` for paired errors. These are
offline accuracy diagnostics. They cannot qualify a selector route or
measure live latency, speaker identity or the originating model's confidence.

## Measure stream startup and speaker rejection

Use [the CLI benchmark](../../scripts/dictation_benchmark.py) to measure how
long a particular stream takes to open. It uses the saved speaker policy.
Point \`manifest\` at a local \`audio-tools.dictation-benchmark/v1\` file with
\`sets\` containing \`id\`, \`kind\` and \`cases\`. Each case supplies \`id\`, \`audio\`
and \`reference\`. The runner checks any supplied \`sha256\` before launching
the first recording. Use a new private output directory for each run.

For a phrase that must survive recognition and editing, add a case field
such as \`"required": "do not approve"\`. The phrase must occur in the
reference. Each nonoverlapping occurrence must survive as consecutive
tokens in both the recognized and edited text. Even one miss blocks
\`meets_lane_bar\`. Compare \`required_phrase_misses_raw\` with
\`required_phrase_misses\` to locate the loss. Counts are per case.
An absent-speaker control may omit the field or leave it empty.

Scorer v3 applies Unicode NFKC normalization and lowercasing. It retains
letters, digits, combining marks and internal apostrophes. Punctuation
separates tokens. Speech references without scorable tokens are invalid.
This checks literal token sequences. An unspaced Japanese phrase can be a
single token, and “8” and “eight” are different. Rescore both sides of an
older comparison with the same scorer before using its results.

\`\`\`sh
run="$(mktemp -d)"
python3 scripts/dictation_benchmark.py --manifest "$manifest" \\
  --route stream --engine whisper-local --realtime --timeout 60 \\
  --max-attempts 1 --out "$run/stream.json"
python3 scripts/dictation_benchmark.py --manifest "$manifest" \\
  --rescore "$run/stream.json" --out "$run/rescore.json"
\`\`\`

The timeout covers a whole CLI attempt, including real-time playback.
Choose a duration longer than the recording and the allowed startup and
finalization time. \`admission_ms\` measures launch to the first accepted
session event. \`first_text_ms\` measures launch to nonblank partial, segment
or final text. Missing observations remain null. With retries enabled,
the main timings describe the last attempt. \`previous_attempts\` retains
earlier timings, failure categories and planned backoff.

To compare whole-segment separation against the first capture, run the same
manifest with the enrolled speaker, filtering and separation already enabled.

\`\`\`sh
python3 scripts/dictation_benchmark.py --manifest "$manifest" \\
  --route stream --engine whisper-local --segment-separation --realtime \\
  --timeout 60 --max-attempts 1 --out "$run/separated.json"
\`\`\`

Each \`tts\` attempt records \`segment_separation_requested\` and
\`segment_separation_acknowledged\`. Their totals count final attempts.
Missing confirmation on an opted-in stream counts as an error, even if
the CLI returned a successful terminal event. Older archives without a
request remain scorable. Admission confirms the mode only. Check each
speaker decision for degradation or rejection. The server separates final
VAD segments with up to six seconds per separation and verifies the speaker
independently. The CLI withholds degraded words. Expect no previews, so
compare first-text and total latency alongside word errors and exposures.
This diagnostic changes no saved settings and promotes no route.

For an absent speaker set \`"no_target": true\` and \`"reference": ""\`.
Read \`no_target_exposures\` for any returned words, including previews,
review offers and timed words across attempts. \`no_target_abstentions\`
counts completed controls that exposed none. When the CLI withholds a final
transcript, earlier segments still count as exposures but supply no final text.

Inspect \`speaker_rejections\` for explicit stream rejection events and unary
rejections. \`speaker_degraded_cases\` counts cases with a degraded policy or
an explicit fallback flag, even if no words reached the caller.
\`speaker_policy_unknown_cases\` counts missing or unrecognized decisions,
including older captures without policy evidence. A case can include several
decisions across segments and retries. Inspect \`tts.speaker_policies\` and
\`previous_attempts\` for details. Neither silence nor a passing recognition
score establishes speaker identity.

These controls stay out of word error rates and first-text percentiles.
An incomplete stream, exposed control or control-only run cannot pass the
speech quality threshold. A zero command exit code indicates execution
success. Check the reported quality and safety measures before selection.

## Operate long experiments

Use \`--max-captures N\` or \`--budget-seconds S\` to stop admitting new work.
Each invocation gets a new budget. An in-flight call can finish after the time
budget. An isolated generation needs enough capture slots for the full cohort.
The baseline runs first. Other decoders are ordered by optional positive
\`expected_gain / estimated_seconds\`, with order rotated per clip. This orders
work only. It never changes a quality score.

Run the same command in the same directory to resume. Each attempt yields a
receipt or a failure. The runner retries a transient error once within budget.
Use \`--retry-failed\` after diagnosing a persistent failure. Inference is serialized
across cooperating trials. An occupied slot returns a paused status. A second
writer cannot own the same run. Independent plans may score in parallel.

\`status\` verifies input and result locks and reports stale or interrupted runs.
A complete run exits zero even when all candidates failed the quality gates.
Paused or incomplete runs exit two. Invalid inputs fail before a decision.
When the runner or evidence build changes, preserve the old directory and seed a
new one. Use \`--evidence-bin\` for a trusted pinned build shared by multiple plans.

Live trials take a temporary private copy of the installed \`audio-tools\` CLI
once per invocation. Each invocation uses one copy of the model catalog
to check all live decoder declarations. The trial retains non-executable
copies of both inputs for verification (about 31 MiB on this host). Updating
the installed CLI or the catalog leaves the archived trial verifiable.
Resuming a paused run requires matching bytes from the trusted installation.
Never execute a tool recovered from an archive.
For older trials whose lock points at a replaced CLI or catalog, rescore their verified
captures in a new directory with \`--max-captures 0\`. The archive has separate
route fingerprints.

The top-level \`scripts/\` directory holds offline experiments and test drivers.
The service manifest keeps them outside the running app's build identity.
Their own input locks still govern each experiment. Runtime workers, API code,
the model catalog, UI, UI build scripts and CLI remain product inputs.

Inspect \`comparison.json\` for paired errors, omissions, false insertions and
text drift. \`producers.jsonl\` feeds both comparison and one atomic SQLite ingest.
The acoustic condition groups clips, while the device condition limits hardware
claims. Missing worker placement disables timing comparisons for the whole
route. Conflicting known devices or platforms still fail the run. Timing on a local
capture measures the transcriber. Use the [browser tests](../internal/TESTING.md#pan-notes-delivery)
for stop-to-review and insertion. Counts of normalized matches do not establish
ready-to-send prose. Check per-case \`result.json\` defects, floor failures and
review flags. Keep directories private because they contain references, audio
paths, local transcripts and recovery data.
`;export{e as default};
