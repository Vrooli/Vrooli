# Datasets

Model Forge builds an immutable dataset from a spec, not from an ad-hoc folder.
The output is a `dataset.json` manifest with rights, scrub facts, split hashes,
and exact byte/digest pins that a plan can bind.

Rights uses are purpose-specific. Add `model_training` when the source permits
training; `local_inference`, monetized/hosted inference, and redistribution each
remain separate permissions. A training grant does not imply rights to serve
or redistribute the resulting weights or source media.

## Ingestion

`datasets ingest` normalizes real sources into canonical JSONL rows before a
build. It is the adapter layer: each source is typed, path-pinned, and recorded
in an ingestion report. The builder still owns deduplication, scrubbing, and
splits.

```json
{
  "schema": "model-variant-ingest-spec/v1",
  "id": "coding-traces",
  "revision": "0123456789abcdef0123456789abcdef01234567",
  "source": "operator-owned repository history and agent runs",
  "license": "Apache-2.0",
  "rights": {
    "ref": "/abs/path/dataset-rights.json",
    "sha256": "<64 hex>",
    "license": "Apache-2.0",
    "classification": "unrestricted",
    "uses": ["model_training"]
  },
  "output_dir": "/abs/path/ingest/coding-traces",
  "sources": [
    {
      "kind": "git",
      "path": "/abs/path/repo",
      "since": "12 months ago",
      "mode": "commit_message",
      "max_commits": 500
    },
    {
      "kind": "agent_manager",
      "path": "/abs/path/scenarios/agent-manager/data",
      "runner_types": ["claude-code"],
      "split_turns": true
    },
    {
      "kind": "text",
      "path": "/abs/path/docs",
      "extensions": [".md", ".mdx"]
    },
    {
      "kind": "command",
      "path": "/abs/path/repo",
      "command": ["/abs/path/pinned-exporter", "--jsonl"]
    }
  ],
  "build": {
    "split": {"train": 0.8, "dev": 0.1, "heldout": 0.1},
    "scrub_mode": "reject",
    "license_reviewed": true,
    "reviewer": "operator"
  },
  "provenance": {
    "source_kind": "operator",
    "source": "repository and run harvest",
    "confidence": "high",
    "observed_at": "2026-12-04"
  }
}
```

```bash
resource-model-forge datasets ingest --spec ingest-spec.json --build
```

Outputs:

- `rows.jsonl` — canonical, deduplicated rows sorted by id
- `ingest-report.json` — per-source counts, pages, events, skipped rows, duplicates, row digest
- `events-cursor.json` — per-run event cursors, when `agent_manager_events` is used
- `dataset-spec.json` — the exact builder input, retained for reproducibility
- `dataset/` — the built manifest and split files, when `--build` is used

### Adapters

| Kind | Reads | Produces |
|---|---|---|
| `git` | a git work tree, optionally since a date | commit-message examples (`prompt` = repository + changed files, `response` = subject/body) or capped diff examples (`mode: diff`) |

The git adapter records the commit SHA, date, and changed files. It never records
author email; `include_author: true` adds the author name for attribution. This
keeps an otherwise clean commit corpus from tripping the PII gate on every row.
| `agent_manager` | the documented durable run state under `runs/<id>/{meta.json,transcript.ndjson}` | user/assistant turns from Claude-style and Codex-style transcripts; tool results and thinking blocks are excluded |
| `agent_manager_events` | enumerated runs plus `agent-manager run events <id> --json` | the owner's actual message events, including operator prompts; tool output and evidence-only rows are excluded |
| `text` | files under a directory | one `text` row per valid UTF-8 document |
| `prompt_manager` | `prompt-manager skill list --json`, then each skill's inline content or `contentPath` | one `text` row per skill, grouped by skill or a chosen metadata field |
| `command` | a pinned argv, run with the source path as cwd | arbitrary JSONL rows; the extension seam for a source-specific exporter |

The durable transcript is a runner stdout capture. It is useful for assistant
behavior and tool evidence, but it often lacks the operator's prompt. Use
`agent_manager_events` when the Agent Manager API is available; it asks the
owner for the message events instead of guessing from stdout. Its command is a
template: `{run_id}` and `{after_sequence}` are replaced in every argv element,
and the default is `agent-manager run events <id> --json --limit 1000`.

```json
{
  "kind": "agent_manager_events",
  "path": "/abs/path/scenarios/agent-manager/data",
  "runner_types": ["claude-code"],
  "max_runs": 200,
  "run_ids": ["optional-explicit-run-id"],
  "command": ["agent-manager", "run", "events", "{run_id}", "--json", "--limit", "5000"],
  "page_limit": 5000,
  "max_pages": 50,
  "resume": true,
  "timeout_seconds": 120
}
```

Use `run_ids` when the API has runs that no longer have a durable run directory.
Otherwise the adapter enumerates `runs/*/meta.json` and respects `max_runs`.

Pagination is sequence-based. When `{after_sequence}` is absent, a non-zero
cursor is appended as `--after-sequence N`. `page_limit` defaults to the
command's `--limit`; the adapter continues while a page is full and stops on an
empty page, a short page, no sequence progress, or `max_pages`.

The adapter writes `events-cursor.json` under the ingest output directory. Set
`"resume": true` to continue each run after its recorded sequence; set
`after_sequence` to apply one explicit floor to every run. The report records
`pages`, `events`, and `last_sequence` per source, and a page-limit warning when
`max_pages` was reached before the run ended.

An incremental run (resume, after_sequence, or `allow_empty: true`) merges new
rows into the existing `rows.jsonl` instead of replacing it. `rows_added` and
`rows_retained` report the delta and the preserved set; an identical rerun is
byte-stable. `datasets ingest --build` skips the build when a run adds no rows,
so a scheduled resume never rewrites a dataset with zero cases.

Set `allow_empty: true` for a scheduled run that may legitimately find nothing.
Without it, zero rows is an error that catches a bad path or filter.

### Verify before a run

`datasets validate` is a schema check. `datasets verify` also checks the bytes:

```bash
resource-model-forge datasets verify --file /path/to/dataset.json
resource-model-forge datasets verify --file /path/to/dataset.json --fast
```

It requires every split file to be a regular non-symlink file with the exact
pinned length, re-hashes each file and the rights receipt, and prints the
manifest digest. `--fast` skips content hashes for a quick shape/size check.
Use the default before a training run; a same-size file edit is still drift.

### Prompt Manager skills

The `prompt_manager` adapter reads the operator-authored skill library through
the supported CLI. It is a text corpus, not a prompt/response pair set:

```json
{
  "kind": "prompt_manager",
  "path": "/abs/path/scenarios/prompt-manager",
  "max_skills": 200,
  "include_drafts": false,
  "folders": ["core", "local"],
  "tags": ["writing"],
  "group_fields": ["metadata.folder"],
  "timeout_seconds": 120
}
```

The default list command is `prompt-manager skill list --json`. Override
`command` with another argv that prints the same JSON array. A skill's inline
`content` is used when present; otherwise its `contentPath` must be a regular
non-symlink file inside the declared `path`. Content is capped at 4 MiB.

Each row carries `skill_id`, name, description, folder, tags, usage count, and a
relative content path. Skill text can contain examples with real addresses; the
builder's scrub gate handles them like any other corpus (`reject` by default,
`redact` only when explicitly chosen).

Every adapter sets a stable `group` value: one git repository, one agent run, one
text directory, one Prompt Manager skill, or one command source stays together.
The generated `dataset-spec.json` groups by `["group"]`, so a run or repository
cannot leak across train and held-out.

`group_fields` accepts dotted paths into the row, such as `metadata.commit` or
`metadata.run_id`. Use that only when those units are genuinely independent; a
finer group increases the number of training examples but weakens the guarantee
that near-duplicates stay in one split.

`agent_manager` and `agent_manager_events` require at least one user turn and one
assistant turn per row; a run with only assistant output is skipped rather than
trained as an orphan answer.

Ingestion never claims to scrub. It records what it read; the builder rejects or
redacts contaminated rows next.

## Spec

```json
{
  "schema": "model-variant-dataset-spec/v1",
  "id": "coding-traces",
  "revision": "0123456789abcdef0123456789abcdef01234567",
  "source": "operator-owned repository traces",
  "license": "Apache-2.0",
  "rights": {
    "ref": "/abs/path/dataset-rights.json",
    "sha256": "<64 hex>",
    "license": "Apache-2.0",
    "classification": "unrestricted",
    "evidence_url": "https://example.invalid/license",
    "uses": ["model_training"]
  },
  "output_dir": "/abs/path/datasets/coding-traces",
  "sources": [
    {
      "path": "/abs/path/raw/traces",
      "include": ["*.jsonl"],
      "exclude": ["*.holdout.jsonl"],
      "format": "jsonl",
      "group_fields": ["repo", "task_family"]
    }
  ],
  "pin_fields": ["image"],
  "split": {
    "strategy": "group_hash",
    "ratios": {"train": 0.8, "dev": 0.1, "heldout": 0.1},
    "salt": "coding-traces-v1"
  },
  "scrub": {
    "mode": "reject",
    "license_reviewed": true,
    "reviewer": "operator"
  },
  "provenance": {
    "source_kind": "operator",
    "source": "repository harvest",
    "confidence": "high",
    "observed_at": "2026-12-04"
  }
}
```

## Splits

`group_hash` (default) hashes the values of `group_fields`, so every row from one
repository/task family lands in exactly one split. This is the safe default: it
prevents a near-duplicate task from appearing in both train and held-out.

Include/exclude patterns accept `*`, `?`, and `**` for multi-segment matches.
Vendor/cache directories such as `.git`, `node_modules`, `__pycache__`, and
`.venv` are skipped during directory walks.

`row_hash` hashes each row ID. It is useful for synthetic or already-independent
rows, but it does not prevent group leakage.

For a pre-partitioned dataset, set `split.field` to a row field that already
contains `train`, `dev`, or `heldout`. The builder then honors that column and
skips hash assignment, so the caller cannot accidentally re-shuffle a curated
media split. Every row must carry a valid field value and that split must have a
positive ratio.

`pin_fields` names row fields whose string values are local files that must be
pinned into the split. This is how image and audio datasets bind the media they
reference: the split contains the JSONL manifest and every referenced file with
its own SHA-256 and byte length. Pinned media also participates in duplicate
detection, so two rows with the same caption but different images are distinct
samples while two rows pointing at the same image are duplicates.

For row-level tasks derived from commits, group by the commit id rather than by
repository area. The commit-file-risk builder emits a `commit` field and the
spec uses `"group_fields": ["commit"]`; every file row from one commit then
lands in exactly one split. Grouping only by area can put sibling files from the
same commit in both train and held-out, which leaks the answer.

Ratios must sum to 1. `train` and `heldout` must be positive. If a tiny dataset
leaves a requested split empty, the builder deterministically moves one group
from the largest split and records the rebalance in the report. If there are
fewer groups than requested splits, the build fails rather than leaking.

## Scrubbing

The builder detects:

- email, US SSN, phone
- credit-card-like numbers validated with Luhn
- JWT, private-key headers
- AWS access keys, GitHub tokens, Slack tokens, OpenAI-style keys
- assignment-shaped generic secrets (`api_key=...`, `token: ...`)

Modes:

| Mode | Behavior |
|---|---|
| `reject` (default) | Fail the build if any span is found; write nothing. |
| `redact` | Replace each span with `[REDACTED:<kind>]` and record counts. |

`allow_kinds` suppresses specific kinds. That is an explicit operator decision,
not a default.

A training dataset requires `license_reviewed: true`. The builder will not emit a
manifest that fails `modelvariant.ValidateDataset`.

Use the read-only scanner to inspect data before a build:

```bash
resource-model-forge datasets scan --json raw/rows.jsonl
resource-model-forge datasets scan --show-values raw/rows.jsonl
```

The default output omits matched values.

## Outputs

- `<split>.jsonl` — normalized, scrubbed, sorted rows
- `dataset.json` — the manifest a plan binds
- `build-report.json` — counts, duplicates, redactions, split sizes, rebalances

The build is deterministic: the same spec and sources produce the same rows,
split assignment, and content digest. `created_at` records when the build ran
and is excluded from the digest, so a later rebuild has the same identity. Row
order is sorted by ID and then source path.

## Commands

```bash
resource-model-forge datasets ingest --spec ingest-spec.json --build
resource-model-forge datasets build --spec dataset-spec.json
resource-model-forge datasets validate --file dataset.json
resource-model-forge datasets inspect --file dataset.json
resource-model-forge datasets pin --file dataset.json --split train
resource-model-forge datasets scan --json raw/rows.jsonl
```

## Task-quality commit datasets

A commit-subject dataset is only as meaningful as its labels. The repository's
history contains many low-information `area pN` subjects; training and grading
against those measures the ability to imitate a placeholder, not to write a
useful subject.

`build_commit_dataset.py --imperative-only` keeps subjects that:

- start with a known imperative verb (`add`, `fix`, `improve`, `harden`,
  `refactor`, `remove`, `document`, `test`, and similar);
- are 10–100 characters;
- do not contain a `pN` progress suffix.

The build is still grouped by top-level area so a held-out area never appears in
training. The measured `vrooli-commit-quality` dataset used 524 rows across 79
areas, with 433 train and 91 held-out rows. `--max-per-verb` prevents one verb
from dominating the split.

`--classification` turns the same rows into a closed-vocabulary task: the
response becomes one of `add`, `fix`, `update`, `refactor`, or `remove`, and the
prompt asks for exactly one label. `--max-per-label` keeps the class balance from
collapsing into `update`. The measured `vrooli-commit-type` dataset used 340
rows, 303 train / 37 held-out, with labels capped at 120. This is a useful
classifier target, but the label derives from the author's verb choice, so even a
good adapter has a subjective ceiling.

## Limits and non-goals

- A single source file is capped at 2 GiB.
- Ingestion caps are per adapter: `max_commits` for git, 1 MiB per text file by
  default, 64 MiB of command output, 32 MiB of events output per run, and 4 MiB
  per Prompt Manager skill.
- The builder does not call a PII model. It is deterministic pattern/checksum
  detection. `pii-detector` can be used as a stronger upstream scan by the
  operator, but its result is not silently substituted.
- The builder does not acquire data, assess copyright ownership, or decide
  whether a license permits monetized use. It records the operator's rights
  receipt and refuses to train without the attestation.
- It does not train. The output is the exact input a plan uses.

## Sequential speech experiments

Use `tools/audio_experiment.py` for local development only. Build a separate experiment dataset with `resource-model-forge datasets build --spec SPEC --json`. Set `group_mode` to `overlap` and include speaker, session, source, device, environment and text family in the grouping fields. Pin the resulting `dataset.json` and every audio file. The two explicit splits are `train` and `dev`. Feed only material authorized for local ASR training, transformation and test enrollment. The loader checks reviewed dataset rights, the evidence file's `local_model_training` grant and attribution, split identities, audio pins, similar transcripts and near-identical gain-scaled recordings. Keep other licenses and release sets outside this workflow. Similarity checks cannot prove independent collection or prior model exposure.

Each split's UTF-8 JSONL contains rows with `audio` (16 kHz mono PCM16 WAV), `text`, `source_id`, `speaker_id`, `environment_id` and `role`. Include at least two query speakers, each with at least three independent `enrollment` takes and one `query`. Speaker matching uses only that requested profile and the same prefix supplied to ASR. An absent request uses a different profile within its own split.

Supply these fields in the plan.

| Plan key | Value |
|---|---|
| `schema` | `model-forge.audio-experiment/v1` |
| `dataset` | A file pin with `path` and lowercase `sha256`, resolved relative to the plan |
| `models` | `asr` maps each filename in the local Parakeet ONNX INT8 folder to a file pin. Include exactly `encoder-model.int8.onnx`, `decoder_joint-model.int8.onnx`, `nemo128.onnx`, `vocab.txt`, `config.json` and `README.md`. Set `speaker` and `speaker_card` to the WeSpeaker ResNet34 ONNX and README pins. Both model cards must declare CC BY 4.0. Retain the original cards. |
| `seed`, `training_seeds` | One integer for scene generation and at least three different unsigned 32-bit integers for fitting |
| `profile` | `{"prefix_ms":800,"budget_ms":1200,"verification_floor":0.4,"min_coverage":0.9,"preview_holdback":1}` |
| `conditions` | Map from name to acoustic controls. For example `{"recorded":{},"absent":{"reflection":0.35,"expected_abstain":true},"overlap":{"reflection":0.35,"sir_db":3,"snr_db":16},"facing":{"paired_with":"overlap","cardioid":[-1,0,0]},"away":{"paired_with":"overlap","cardioid":[1,0,0]}}`. Keep a recorded control and an absent case. Physical scenes accept the renderer’s reflection, interference, noise, excitation, gait, impact and wind settings. |

Run each command with a fresh output directory. Rendering uses NumPy and SciPy. Measurement additionally requires `onnx-asr`, `onnxruntime` and `kaldi-native-fbank`. Training uses PyTorch on one CPU thread. All weights and data are local.

```sh
python3 resources/model-forge/tools/audio_experiment.py plan.json rendered --render-only
python3 resources/model-forge/tools/audio_experiment.py plan.json measured
python3 resources/model-forge/tools/audio_experiment.py larger-plan.json expanded --extend measured
python3 resources/model-forge/tools/audio_experiment.py larger-plan.json replay --replay expanded
```

`episodes.jsonl` binds the source and requested identity, calibration, paths, stem hashes and reference to a case. Only the captured mixture and authorized enrollment are candidate inputs. `traces.jsonl` records independently decoded prefixes, an alternate 160 Hz high-pass final pass, verification, decoder confidence and measured call costs. `--extend` keeps prior conditions and costs unchanged, then measures added conditions. `--replay` regenerates every scene and checks the previous receipt, hashes and prefix coverage before refitting. Costs include ASR, matching and any high-pass filtering. Initialization, enrollment, policy overhead, UI and insertion are outside this budget.

The recurrent controller sees causal observations and legal actions from `audio_episode.Episode`. Train-only demonstrations initialize clipped PPO. All policies share one measured trace per case, verification and budget. See `report.json` for matched fast, filtered, threshold, preview, contextual bandit, imitation and PPO outcomes, subgroup vetoes and an optimistic oracle bound. To ingest one policy, verify `policy_runs[name].file` against its `sha256` and join by `case_id` to exactly the `dev` rows in `episodes.jsonl`. Preserve zero compute on immediate abstentions.

Results include missed speech as word deletions. A false release on absence, rival phrase, incorrect preview, negation error, timeout or positive coverage below the floor in any condition rejects that policy. These checks do not establish general semantic safety. JSON model files, per-policy action logs and attribution stay private with the run. No result changes serving.

### Running acoustics and wrong-profile controls

Use a distance appropriate to the duration of the clips. This `conditions` example models a carried microphone over a 7.5 m path. It preserves the source articulation and breathing. Speech recorded at rest remains a proxy for speech during exertion.

```json
{
  "recorded": {},
  "recorded_wrong": {"paired_with": "recorded", "expected_abstain": true},
  "run": {
    "travel_m": 7.5, "reflection": 0.25, "snr_db": 17,
    "gait": {"step_hz": 3, "mouth_amplitude_m": 0.055, "mic_amplitude_m": 0.11, "mic_phase_rad": 2.2},
    "wind": {"velocity_mps": [-1.8, 0.5, 0], "cutoff_hz": 95, "snr_db": -14},
    "impact": {"frequency_hz": 110, "decay_ms": 45, "snr_db": -6}
  },
  "run_wrong": {"paired_with": "run", "expected_abstain": true}
}
```

`travel_m` requires `gait` and accepts 0–92 m. The experiment extends the room along the path and records horizontal speed in `scene.speed_mps`, including the propagation tail. The renderer still enforces its speed and geometry bounds. Omitting distance preserves the original 1.2 m gait path.

Pair at most one absent profile with each single-speaker condition. Both requests share one waveform, transcript candidate and voice embedding per measured prefix. Each comparison uses its own enrollment and charges the measured audio cost. For these plans, `report.json.calibration` and `calibrated.jsonl` also compare a final pass that selects the 160 Hz high-pass when at least 75% of whole-clip spectral power lies below 160 Hz. Each route fits its own threshold between the strongest training negative and the next higher positive. The configured verification floor always applies. A route without a usable pair abstains. This exploratory diagnostic excludes routing overhead. To check transfer without refitting, pass its `floors` as `frozen` to `audio_experiment.calibrated_release(output, profile, frozen=floors)` on a checked capture.

### Fitting a two-channel interference filter

Add `"spatial":{"max_yaw_deg":40}` to a fresh speech plan to run the final-pass extraction comparison. Use `"conditions":{"recorded":{},"absent":{"expected_abstain":true},"overlap":{"reflection":0.4,"snr_db":16,"sir_db":1}}`. Include at least three development speakers. Each competing mixture gets two opposed, co-located cardioid receivers, a seeded mounting angle and independent electronics noise. Keep the omnidirectional mix for a separate control. The room, voices, source gains, reflections and arrival times stay matched. The simulation assumes synchronized receivers with ideal directivity. This is an offline, whole-turn comparison. Single-channel requests retain the same filtered mono decoder across all arms.

Only training stems supervise the filter. At each frequency a regularized least-squares fit estimates interference from the other channel, a bounded cross-spectrum canceller and a power-ratio mask. The fit exports and reloads `mask-float32.bin` and `mask-int8.bin`. Their SHA-256 digests and sizes live in `report.json.masks`. Load one with `audio_spatial.load(path, expected_sha256)`. The signed 8-bit file stores 257 rows of three coefficients and uses a fixed scale of 1/127. `audio_spatial.enhance(first, second, weights)` receives only the two aligned 16 kHz mono float channels, ordered by the requested enrollment match. Quantization compresses the weights. Signal processing uses floating-point arithmetic.

At evaluation both speaking profiles and a third, absent profile query each mixture. The stronger enrollment cosine selects the channel. The selection must reach 0.25 and the filtered candidate must independently pass the same speaker and activity checks as in mono. The budget includes selection, enhancement, recognition and final verification. Compare against mono, selected channel, fixed ratio, 35% ratio and bounded cancellation controls. Check both word errors and safety flags. Median scale-invariant signal-to-distortion ratio compares the enhanced estimate with the same isolated reference at the omnidirectional receiver. The filter can improve that signal metric while worsening recognition.

The `two_pass` map lists exploratory comparisons of two receiver filters for the same turn. Both decoders run. The nonempty verified draft with higher decoder confidence wins. Charge both measured attempts and count their shared microphone selection once. An exhausted budget times out even if a first pass produced a draft. Compare these policies against two fixed filters at the same budget and reserve fresh cases for confirmation.

Use the same command with `--replay` to rebuild the exact training inputs and weights, regenerate enhanced signals and verify each PCM digest before scoring cached costs. Changing a training condition requires a fresh fit.

## Offline speech scenes

For single-speaker verification experiments use `audio_speaker_matrix.compare` with the planned lists of enrolled profiles, outside voices, scripts, speech styles and decision rules. Each clip row carries `voice`, `script`, `style`, a distinct `sha256` and `decisions[arm][profile]` booleans. Supply all combinations and verify audio hashes against the actual clips before calling. Keep the script and acoustic treatment matched across identities, including outside voices. Compare exclusive matches and newly accepted wrong profiles in each style. An intended match can coincide with another profile passing. The helper checks coverage and counts decisions. It cannot verify the simulation labels or qualify a model for serving.

Use `audio_tracking.steer_pair(samples, distance_m=.35, tracking=True)` for an offline moving-pair comparison. It estimates direction in two-second windows, assumes a mouth distance for gain correction and crossfades at one-second intervals. Set `tracking=False` for one estimate over the recording. Both modes assume the target is near the center and the competitor is outside the central sector. Test nearby speakers and absent targets separately. Either mode can return a bystander alone.

For offline two-microphone diagnostics, `audio_array.cancel_off_axis(samples)` takes synchronized channels shaped (2, frames) and returns one waveform. Align the desired direct path in time and gain first. The filter uses the full recording and may suppress a misaligned target. For a static 6 cm pair at 16 kHz, `audio_array.near_center_lag(samples)` estimates the shift to apply to the second channel when the target is within 30 degrees of broadside and competing speech is outside. A positive shift delays that channel. No usable peak returns `None`. Neither helper verifies identity or authorizes text release.

The two points in `mic_m` are the start and end of one receiver trajectory. For a synchronized pair, pass the acoustic spec without `capture_origins` to `audio_array.render_pair(spec, root, [.04, 0, 0])` in the tools directory. This returns two stem dictionaries and a geometry report. The second receiver follows the same translation four centimeters along the x axis from the first. Both receivers share source gains and have independent white sensor noise. With gait enabled, the rigid pair shares the impact waveform. Wind uses the relative airflow at each sample to estimate transit delay. A positive delay means the second microphone is downstream. The model blends in independent filtered turbulence with a Gaussian coherence length equal to relative speed divided by twice pi times the cutoff frequency. Outside the reference interval it uses only independent turbulence. The report includes delay extrema in samples and mean modeled coherence under `wind`. These approximations omit mount flex and rapid flow changes during transit. A single recorded background cannot specify a second receiver and remains unsupported. Preserve int32 headroom when stacking the two mix arrays, then divide by 32768 before calling `audio_array.separate_pair(samples)`. Clip explicitly to simulate a 16-bit input. Blind separation uses both full recordings and leaves speaker order unknown. Verify identity before using a draft.

For a matched microphone comparison call `audio_array.render_cardioid(spec, root, [-1, 0, .5])`. The initial forward vector uses room coordinates. The function returns the reference omnidirectional stems, directional stems at the same position and a report with the normalized axis and pressure ranges. Each direct or reflected arrival receives pressure gain `(1 + cos(angle)) / 2` at its receiver time. Source levels and capture gain come from the reference. Requested SNR and speech ratios describe only that reference. Keep the shared receiver noise, impact and wind stems unchanged and inspect int32 peaks before PCM16 conversion. This ideal broadband pattern omits hardware frequency response, frequency-dependent steering and directional ambient noise. Keep both variants of a recording in the same data split.

To rotate the cardioid, pass `turn={"axis": [0, 0, 1], "radians": 3.141592653589793, "start_sample": 8000, "end_sample": 16000}` as a keyword argument to `render_cardioid`. The receiver turns at constant angular speed about the indicated room axis using the right-hand rule. It holds its initial and final poses outside this interval. Both endpoints must fall within the receiver recording at 16 kHz. Report exact rotation timing as simulator information and keep it out of any policy that lacks orientation measurements at inference.

For an experimental noise vocoder, add `"excitation": "noise-v1"` inside either `target` or `interferer`. Omission uses the original waveform. The renderer shapes seeded noise with the speech spectral envelope, emphasizes higher frequencies and restores source RMS before onset padding and room propagation. Each speaker draws from a separate stream shared across receiver paths. Record the variant in `environment_id` and group variants of the same recording together when splitting data. This proxy tests reduced periodicity. It does not reproduce a reader's whispered articulation, breath or identity. Keep real whispered evaluation separate and check label intelligibility before training.

Use the reference renderer for controlled mono speech experiments with NumPy and SciPy installed. It takes a local JSON spec and creates a **new** output directory. Keep the original spec alongside the pinned input WAVs. Resolve source paths relative to that spec when rebuilding.

```sh
python3 resources/model-forge/tools/audio_scene.py room.json rendered
```

```json
{
  "schema": "model-forge.audio-scene/v1",
  "environment_id": "office-01",
  "seed": 42,
  "room_m": [6, 5, 3],
  "mic_m": [[2, 2, 1.5], [3, 2.5, 1.5]],
  "reflection": 0.55,
  "snr_db": 10,
  "sir_db": 3,
  "target": {
    "path": "target.wav",
    "sha256": "<SHA-256 of target.wav>",
    "speaker_id": "voice-a",
    "text": "The train leaves at noon.",
    "position_m": [1, 2, 1.5]
  },
  "interferer": {
    "path": "other.wav",
    "sha256": "<SHA-256 of other.wav>",
    "speaker_id": "voice-b",
    "position_m": [4, 2.5, 1.7]
  }
}
```

To measure sensitivity to recording boundaries, optionally set `"capture_origins": [0, 71, 171, 320]` and provide enough lead time with `start_sample` on each source. The builder renders once. Each capture starts at its specified sample on the shared receiver clock and contains the full frame count minus the largest origin. The overlapping waveform, including receiver noise, is identical. Origins must be 2–64 strictly increasing integers starting at zero and ending within one second. The builder rejects any crop that removes nonzero target or interfering speech from the quantized stems.

Use `captures.jsonl` for these grouped comparisons. The ordinary `samples.jsonl` retains only the full mix. Keep all captures of an environment together in the same partition and report stability per environment. The receipt records `capture_frames` and hashes each file. The acoustic metrics and path timing describe the original scene.

By default each source has a fixed position and an optional integer `start_sample` from 0 through 960000. This sets emission time on the 16 kHz scene clock after resampling and before propagation. Zero starts both clips together by default. The renderer keeps the delayed tail. An interferer requires exactly one level setting. Use `sir_db` to measure both signals during active target frames. That mode requires interfering energy during the target speech. Use `speaker_level_db` to compare each speaker’s own active-frame RMS after propagation. For example, 3 means the target is 3 dB louder during its own speech than the other person during theirs. This works for sequential turns with no overlap. The `overlap` metric still measures the fraction of active target samples where the second voice is active. Background noise levels remain relative to the active target. Changing the offset can change the calibrated gain and the receiver speed because the path spans the entire recording.

By default the receiver follows a straight line between the two positions over the output duration. Repeat its starting position for a stationary microphone. Positions are meters from a corner of the rectangular room. Each path uses a 343 m/s propagation speed, inverse-distance pressure and linear fractional delay. The reflection coefficient scales each of six first-order image paths. Set it to zero for direct sound. There is no diffuse tail or calibrated reverberation time.

For a carried microphone, add a top-level `gait` object. For example, place the mouth at `[2, 2, 1.6]` and use `"mic_m": [[2.18, 2, 1.48], [4.18, 2, 1.48]]` in a room large enough for both tracks.

```json
"gait": {
  "step_hz": 2.8,
  "mouth_amplitude_m": 0.04,
  "mic_amplitude_m": 0.14,
  "mic_phase_rad": 3.141592653589793
}
```

The target travels the microphone's full displacement from its own starting center. The interferer stays fixed. Vertical motion adds a sine wave to each moving center, with the microphone phase measured relative to the mouth. Equal amplitudes and zero phase approximate a rigid mount. Zero amplitudes give shared linear translation. The clock includes leading silence and the propagation tail. The renderer solves for the source position at emission time on each direct and reflected path. Receipts include the range of delays in samples. Gait by itself changes only geometry. It does not simulate exerted speech or body shielding.

Use a positive cadence up to 6 Hz, amplitudes from 0 to 0.5 m and phase within one turn of zero. Each trajectory envelope must fit inside the room. Linear speed plus peak oscillation speed must stay at or below 12 m/s. Keep the microphone at least 5 cm from each source.

With `gait` present, add either or both optional top-level microphone effects.

```json
"impact": { "frequency_hz": 95, "decay_ms": 60, "snr_db": 0 },
"wind": { "velocity_mps": [0, 0, 0], "cutoff_hz": 135, "snr_db": 0 }
```

- `impact.wav` approximates contact vibration transmitted into the microphone. Each step excites a damped sinusoid at the minimum of the nominal mouth trajectory, starting three quarters of a step after time zero. Frequency is 20–1000 Hz and the amplitude time constant is 5–500 ms. The response stops after sixteen time constants or at the scene boundary. `impact_samples` records each impulse on the receiver clock. This models one resonance without airborne footstep sound.
- `wind.wav` approximates turbulent pressure with a seeded second-order low-pass noise process multiplied by squared instantaneous air speed relative to the microphone. Supply ambient velocity along the room axes up to 40 m/s in magnitude and a cutoff of 20–2000 Hz. A moving receiver encounters airflow even in still air. The receipt records the minimum and maximum relative speeds in `air_speed_mps`. Zero relative airflow throughout the scene is invalid.

Both are controllable proxies. Each stem has its own requested target-to-stem level in active target frames. The final measured values are `impact_snr_db` and `wind_snr_db`. Combining stems changes total noise power. Level calibration preserves variation within a scene but removes absolute differences between scenes. Keep separate unfiltered and filtered controls, check clipping after processing and track competing words as well as recognition errors.

For a recorded background instead of white noise, set `snr_db` and add
`"background": {"path": "cafe.wav", "sha256": "<whole-file SHA-256>", "start_sample": 16000}`.
Supply mono PCM16 at 16 kHz. The offset here starts one second into the recording.
The renderer takes a contiguous window long enough for the entire scene including the
propagation tail. It rejects short windows. The recording already contains its own
acoustics, so the renderer adds it at the receiver without another reflection pass.
The calibrated window becomes `noise.wav`. Keep the same offset across paired levels,
track the parent recording across data splits and use disjoint windows for independent
trials. A single channel cannot establish spatial coherence for the two-receiver model,
which rejects this option.

For one voice omit `interferer`, `sir_db` and `speaker_level_db`. Omit `snr_db` for no additive white noise. Activity uses 20 ms frames above −35 dB relative to each received signal’s peak frame power. Both `snr_db` and `sir_db` use the target’s activity mask. With `sir_db`, the interferer is calibrated over those frames including its pauses. Its gain therefore changes with receiver geometry. Do not interpret a fixed-ratio comparison as a measurement of physical microphone advantage.

`scene.json` records the spec, paths, gains, measured levels and hashes. The PCM16 stems sum exactly to `mix.wav`. `samples.jsonl` uses the audio CTC adapter's relative path contract. Pin the manifest and mix together. Retain the scene receipt, stems and original sources for audit. Before any training build, assign non-overlapping source families, voices and environments, check permitted uses and bind the normal dataset rights evidence. Rendering confers no training rights. Synthetic room tests alone cannot qualify real speech performance.

### Testing which interval affects recognition

Use `audio_interval_replay.displaced_interval(signal, start, end)` before attributing a transcript change to a particular word. Pass mono PCM16 and sample offsets at 16 kHz. The function searches a 10 ms grid for an equally long window with the closest unpadded energy. Both windows must fit including padding and fades, without overlap. A return value of `None` means no matched comparison is available.

Call `swap_interval` on both windows with the same signals, padding and fade. Check that the returned original controls match, then compare each edit with its control. Count recoveries unique to each location and losses on previously correct speech. An edit elsewhere can also change the decoder's interpretation. Approximate timestamps, unequal energy and separator errors limit claims about ownership.

### Reusing separated training audio

For a lazy two-decoder trial, use `audio_corroboration.compare` with decisions for one requested profile and two aligned waveforms from the original selected channel. It skips recognition on held requests and calls the second decoder only on an eligible lexical difference. Keep call order and timings with the replay. An unverified alternative leaves the original intact, including possible mistakes. Report absent admissions independently of revision accuracy.

Use `audio_corroboration.consensus` to test withholding when two verified views disagree. Supply the same recording and requested profile, rank the channels separately in each view, and pass the two selected waveform pins in decision order. The selected channel indices may differ because blind separation can permute outputs. Reusing a pin or losing verification prevents decoding. The comparison preserves signs and internal punctuation. Two views of the same recording can share recognition errors. Measure correct drafts withheld, absent releases, and critical changes separately.

For offline refinement experiments, `audio_refinement.choose` compares the blind, ratio and learned drafts in that order. Supply aligned channel pairs with the same microphone inputs and profile. It returns a whole route index or None when the original fails verification. To test acoustic corroboration separately, verify both versions on the same channel first and use `audio_refinement.acoustic_support` with two distinct waveform hashes and matching CTC frame scores. A preference is relative evidence only. Report any newly introduced competing words, lost correct drafts and remaining errors on paired cases.

For a pre-verification leakage audit, use `audio_profile_leakage.measure(profiles, references, drafts, aliases)` on each recording. Supply a fixed bank of requested profile IDs, reference text keyed by every audible speaker including strangers, and raw decoder strings keyed by the full bank. Count `swap_exact` over `swap_pairs` to measure how often an absent profile reproduces an enrolled speaker’s words. Count `exposed_present` once per enrolled speaker whose words appear under any absent profile. `absent_exact_any` also includes unfamiliar speakers. These diagnostics measure raw output. Check actual speaker admission separately.

For a closed set of enrolled voices, train `audio_personal_mask.build_model(len(profiles))` on mono 16 kHz mixtures. Use a 512-sample Hann STFT, 128-sample hop, centered constant padding and a profile index per recording. The model predicts a magnitude mask from the whole recording using a bidirectional GRU. Train on independent utterances and include requests for absent speakers. Reserve different sentences, room paths and unseen voices for evaluation.

Call `audio_personal_mask.export(path, model, profiles)` with the exact training order and store its returned digest alongside the experiment. Load the artifact with `audio_personal_mask.Separator(path, digest)` and call `separate(pcm, profile, sample_rate=16000)` on a normalized one-dimensional CPU float32 tensor. This returns an aligned waveform at the original gain. Keep the verifier independent. An unfamiliar voice can produce strong output even for a profile absent from the recording. Time this offline separator separately from transcription and speaker verification.

For an offline second speaker check, fit `audio_speaker_enrollment.calibrate_profile` per identity. Use `shared_veto_floors(profiles, outsiders, separated=conditioned)` to test a conservative cutoff across the roster. Supply raw outsider embeddings once. Group estimates from absent requests by the profile that conditioned the separator. Keep a previously verified candidate only if its `profile_score` exceeds the returned floor for that profile. An equal score fails. Compare against the unmodified verifier on disjoint outsider identities and new sentences. Report lost exact transcripts alongside rejected strangers. Speaker checks cannot establish wording accuracy.

For transcript supervision, call `audio_mask_torch.reconstruct(mixture, mask)` before the frozen recognizer. Pass mono float32 or float64 audio and same-device, same-dtype mask probabilities. It follows `audio_mask.reconstruct` through the last partial hop and preserves mask gradients. Use the same evaluation decoder and admission rules across candidates. Compare a matched zero-weight control and report swapped-profile drafts separately from admitted text.

When a decoder or speaker verifier needs WAV, use `audio_pcm.model_wav(samples)` for each normalized floating-point 16 kHz mono channel. It clips to unit amplitude and rounds once at the symmetric PCM16 scale. Keep simulated microphone gain and low-bit quantization in the capture stage. Applying a 32× gain after rounding model output can wrap a positive peak to −32768 and discard quiet details. Feed every refinement arm the same decoded samples and verify that the saved waveform agrees with a fresh reconstruction within one PCM unit.

For offline shift averaging, crop each prediction back to the capture timeline before calling `audio_mask.combine_views`. The first pair fixes order and polarity. The helper aligns unit-energy estimates by absolute correlation and returns peak-normalized channels. Keep the original capture and each offset with the experiment so the average can be replayed without clean stems.

After capture simulation, pass the exact mono 16 kHz little-endian PCM16 observation to the separator and record its raw sample SHA-256 before resampling. Save both aligned floating-point output channels in one NPY file and record the file SHA-256. Keep these hashes in the run evidence alongside the separator recipe and weights. When loading a cached pair, use the hashes from that evidence.

```python
from audio_mask import load_separated

channels = load_separated(observed_pcm, path.read_bytes(),
                          input_sha256=receipt["input"], output_sha256=receipt["output"])
```

A change in attenuation, quantization, gain or any other capture step that alters samples requires regenerating the channels. A scene ID or matching length alone cannot establish alignment. The loader checks the samples and payload against supplied hashes. The experiment still owns rate, model identity and provenance.

### Paired writing replay

Capture each Pan version with the [same writing plan and settings](../../../scenarios/audio-tools/ui/scripts/replay-writing.md).
Keep each version's private `plan.json` and `records.jsonl` together. From the checkout run

```bash
python3 resources/model-forge/tools/audio_replay_delta.py --writing previous current
```

The command recomputes [writing scores](../tools/README.md#writing-replay) for both
versions. It pairs complete observations by ID and reports zero-based positions
in the full plan. The plan bytes, locale, mode, automatic formatting and snippet
settings must match. Each run's hashes cover the plan then the records.

* Exit 0 requires a new pass, no lost passes or unassisted edits, and no new
  failed writes. A different wrong assignment still counts as a new mistake.
  All required reviews must pass. A deferred insertion must preserve a visible
  draft, field and selection. It earns no insertion credit.
* Exit 1 reports a tie or a rejected comparison. Inspect `changes` for the
  affected positions. Exit 2 means the evidence is incomplete or incompatible.

This measures progress. Unchanged failures can remain. Run
`audio_replay.py --check-writing current/plan.json current/records.jsonl`
to require every case to pass. Keep the build and capture receipts alongside
the reports. The comparison cannot authenticate how the records were produced.

### Paired speaker replay

Run the offline comparison after rendering and decoding. Keep the plan independent of completed results. Freeze the source, enrollment, route and threshold choices before scoring. Include clean speech, speech with a competing voice and absent-speaker requests in every group.

```bash
python3 resources/model-forge/tools/audio_replay.py plan.json records.jsonl >report.json
```

Use schema `model-forge.speaker-replay/v1`. The plan contains `arms` with distinct `baseline` and `candidate` route SHA-256 fingerprints, `thresholds` with `selection_floor`, `verification_floor` and `min_seconds`, and a list of `cases`. Historical experiments used 0.25, 0.4 and 1 respectively. An optional `aliases` map groups approved spellings for annotated values. For a runnable miniature, see `test_audio_replay.py`.

Each case identifies a single requested voice with `id`, `group`, `voice`, `enrollment_sha256`, `mix_sha256` and `channels`. Use a positive integer for equal channel counts or a map such as `{"baseline": 2, "candidate": 1}` when comparing a separator with direct extraction. Declare both counts in advance. Replay requires every declared output, including rejected channels. Set `reference` to the requested words or null for an absent speaker. Set `other` to the competing transcript or null for clean speech. Use opaque IDs without personal data. Keep the same encoding when hashing a signal across producers.

Emit one JSONL record per case and arm. Repeat `id`, `voice`, `enrollment_sha256` and `mix_sha256`. Add `arm`, `route_sha256` and an ordered `channels` list. Each channel carries its zero-based `index`, selection cosine `selection`, verified speech `duration` in seconds, `score` mapping requested voice to trimmed cosine, transcript `text`, and matching `decoded_sha256` and `verified_sha256` pins. Compute the two hashes at the actual decoder and verification inputs. Replay checks the declarations for consistency. Retain source bytes and receipts separately for integrity checks.

Compare two candidate runs with `python3 resources/model-forge/tools/audio_replay_delta.py previous current`. Each directory must contain an annotated `plan.json` and `records.jsonl`. The command replays both runs and requires identical control records, source and enrollment pins, references, annotations, groups and thresholds. Channel counts can differ across candidates. In the resulting comparison, baseline means the previous candidate. Each case lists flag types introduced and resolved independently. A transcript that already lost a value can also acquire a competing phrase. Check `flag_changes.introduced` even when the total flagged count falls. Input hashes for each run are ordered plan then records. This is an offline diagnostic only.

A successful command means the report was computed. Inspect each group's `rejections` and all flagged cases. Speech omitted by an identity or duration check cannot earn an exact match. The report separates exact recognition before verification, verified releases, paired gains and losses, and clean releases dropped by the candidate. The English lexical checks flag competing speech, negation and annotated value changes. Even punctuation on an absent request counts as a release. No diagnostic report can promote a model or establish speaker identity, privacy, latency or human usability.

### Dual enrollment

Use the same mixture twice, once per requested voice. The two cases must have separate enrollments, belong to the same group and exchange reference and competing texts. Keep the clean and absent requests. Use the annotated replay schema above. These two commands take the records as one JSON array.

Before comparing challengers, use `audio_enrollment_gate.control_digest(plan, records)` on the frozen baseline to bind its recordings, labels, annotations, thresholds and results. Keep that digest fixed across candidates. Store it as `control_sha256` in a separate contract file alongside `pairs`, a map from group name to the expected number of dual-enrollment mixtures. For example, `{"desk":24,"moving":24}` requires 48 pairs. A digest checks consistency with the supplied contract. It does not authenticate the producer.

```bash
python3 resources/model-forge/tools/audio_enrollment_gate.py contract.json replay.json records.json >decision.json
python3 resources/model-forge/tools/audio_enrollment_audit.py contract.json replay.json records.json >audit.json
```

The audit's `delivery` table groups requests by experiment group and kind. Read the next two keys as baseline outcome followed by candidate outcome. For example, `delivery.noisy.overlap.exact.withheld` counts lost correct drafts, while `delivery.noisy.overlap.incorrect.withheld` counts prevented wording errors. Each request contributes once. A released transcript for an absent speaker counts as `absent_release` even if its words match a script. Use the gate for identity decisions, including verified recordings that produced no text.

Use `--stages` to account for each request exactly once per arm and cohort. The first key shows where the annotated words matched. `selected` means the highest-ranked channel matched, `other_channel` means only an alternative matched, and `no_match` means none matched. Requests with no enrolled speaker use `absent`. The second key distinguishes rejection at selection, duration or identity from verified empty text and a release. A match on a rejected channel does not authorize release. Compare counts against each cohort’s request count. This diagnostic does not alter the gate.

Add `--agreement` to the audit command to measure shared errors. For each cohort, `withheld` means at least one route withheld text. When both released text, the audit distinguishes disagreement, correct agreement and wrong agreement using the replay’s annotated values and word normalization. Shared errors include request IDs and flags without transcript text. This diagnostic leaves the gate unchanged.

To keep specific past failures in scope, add an optional nonempty list of unique case IDs to the fixed contract, for example `"required_cases": ["lost-command", "wrong-speaker"]`. Each positive case must release its correct annotated transcript, even if the control missed it. An absent request must fail admission before text release. A verified channel with empty text fails that check. Unknown or repeated IDs invalidate the contract. Inspect `required_failures` in the gate report for case IDs and reasons. Keep the contract hash with the experiment, since the control digest alone does not pin these requirements.

For a fixed set of speakers, add `profile_matrix` to the contract as a map from voice ID to distinct enrollment SHA-256. Every recording must be queried with every listed profile and include at least one absent speaker. Missing profiles, extra profiles and enrollment changes invalidate the replay. All absent requests automatically become required, including when the decoder returns empty text. Pin a new control digest when adding cases.

The gate exits 3 for a valid rejection and 0 for an offline pass. Other failures indicate unusable evidence. A pass requires more pairs with both correct transcripts released, no lost exact releases, no residual flags and no competing transcript released under annotated value equivalence. This comparison does not authorize deployment. The audit exits successfully when it computes the diagnosis. Check `gate.passed` separately. Inspect `transitions` for a verifier admitting unchanged wrong text, `distinct_text` for whether switching profiles changed the words, and `counts` for correct transcripts withheld. Different waveform hashes alone cannot demonstrate useful personalization.

To choose a training checkpoint, freeze the incumbent run and contract before training. Record each checkpoint as an enrollment replay directory containing `replay.json` and `records.json`. Each candidate route digest should bind the exact weights, inference recipe and decoder. Keep model selection data separate from final evaluation. Run the comparison on a development cohort.

```bash
python3 resources/model-forge/tools/audio_checkpoint.py contract.json incumbent step-100 step-350 step-700 >selection.json
```

Checkpoint selection rejects a rewrite that drops reference words or annotated values retained by the incumbent, even when both drafts are imperfect. With `--baseline`, the original recording supplies the protected draft. The optional `coverage_losses` map reports counts by request ID without transcript text. This check compares occurrence counts on released drafts. It cannot detect reordered words or guarantee equivalent meaning. Withheld drafts remain subject to the existing exact-release and required-case checks.

For paired replay directories containing `plan.json` and `records.jsonl`, run `python3 resources/model-forge/tools/audio_replay_coverage.py RUN` to inspect lost content and newly introduced flags. The diagnostic exits successfully when the report is computed. Inspect each group's `rejections` before advancing a candidate.

Freeze a recorded decision before changing the evaluator. Pass the same contract and run directories in the same order, including `--baseline` if used for selection. The archive command checks the isolated replay against the original output bytes and exit status before creating a new file. Keep the printed digest with the trusted run receipts.

```bash
python3 resources/model-forge/tools/audio_checkpoint_archive.py selection.pyz selection.json contract.json incumbent step-100 step-350 step-700 >selection.sha256
sha256sum -c selection.sha256
python3 -I -S selection.pyz
```

Only execute trusted archives. The zipapp contains Python source and sensitive replay records, including transcripts. Keep it private. Replay requires a compatible Python interpreter and returns the original selector status, including 3 for a valid rejection. It repeats the checkpoint decision from recorded evidence. It does not include raw audio, model inference or the Python runtime.

For an offline speaker attribution check, supply independent transcripts for both separated channels. The baseline must contain the original mono WAV. Each candidate channel must carry matching verified and decoded audio digests. Use a JSON object keyed by each WAV's SHA-256 with values of the form `{"pin": "<same digest>", "text": "<second decoder transcript>"}`. Keep model and audio provenance with the run. The audit checks the supplied digest links and cannot establish which decoder actually ran.

```bash
python3 resources/model-forge/tools/audio_enrollment_audit.py contract.json replay.json records.json --readings readings.json >audit.json
```

The optional `warnings` section counts alerts on released baseline transcripts. Compare `overlap.opposite` against `clean.correct` and `overlap.correct` to see false alarms. Opposite commands use annotated value equivalence. The lexical `rival_span` count can overlap with opposite commands. `total` gives the denominator for each group. The warnings leave the gate unchanged.

All four checks require a verified selected channel and a second channel below the identity floor. The default `disjoint` requires a consecutive word pair shared only with the competing channel and none with the selected channel. `exclusive` ignores phrases common to both. `corroborated` additionally requires two distinct disputed word pairs supported only by the competing channel in both decoders. `unanimous` requires both decoders to agree on the complete command on each channel and only the competitor to match the mono transcript. It compares individual English cardinal words for zero through nineteen and multiples of ten through ninety with digits. Short, ambiguous or unverified speech can leave every check inconclusive. Never treat a lack of warnings as proof of identity.

#### Independent acoustic comparison

The Python audit accepts `audit(plan, records, contract, readings=readings, ctc=(labels, load))` for an optional English acoustic warning. Provide the character alphabet in model order with `-` for blank at index zero and `|` for the word boundary. The loader receives a verified audio SHA-256 and returns a two-dimensional NumPy matrix of normalized log probabilities with one row per frame. Check the recording, model and score-file digests before returning data. Never use a reference transcript to generate the candidate pair.

The `ctc` warning requires the transcript of the competing channel to match the original mono command. Each separated channel must favor its own command under CTC scoring. Both hypotheses must come from the same decoder. The check tries the primary and independent decoder separately, preserving speaker ranking. It cannot detect arbitrary omissions, prove identity or authorize a replacement.

Use `audio_ctc_alignment.transcript_margin(frames, labels, first, second)` to compare two complete English hypotheses against the same waveform. The result is the first CTC log likelihood minus the second. Positive favors the first, zero means a tie and `None` means the alphabet or frames cannot support both transcripts. Supply normalized frame log probabilities and expand number spellings before scoring. A preference alone provides no speaker identity or spelling guarantee.

`audio_ctc_alignment.align` sums all valid CTC paths and reports half-open label spans on the best path. Unsupported or unreachable comparisons provide no positive evidence. Emission times are model frame positions. Estimate timing differences against an independently recorded or simulated control. Do not treat matching emissions as physical word boundaries or evaluate recognition accuracy using a forced choice between reference texts.

For the first comparison against the original recording, use `python3 resources/model-forge/tools/audio_checkpoint.py --baseline contract.json split guarded`. The tool takes the baseline from the first validated run and checks its digest against the contract on every run. The baseline has no challenger gate verdict. Inspect `new_wrong` even if no new keyword flags appeared. A changed verb can pass a noun-only annotation check.

The incumbent is the previous model's candidate arm. Every run must include the same fixed baseline and pass input validation. A challenger must pass the enrollment gate, improve the incumbent's count of fully correct pairs, preserve every verified exact answer and avoid incorrect responses on previously withheld requests. An accepted absent speaker disqualifies it even if the decoder returned empty text. Among eligible candidates the selector prefers more correct pairs, then more exact transcripts, then fewer wrong outputs. It exits 0 for a unique selection or 3 for no winner, including ties. Other errors indicate invalid evidence. A null selection leaves the prior checkpoint unchanged. It confers no approval on the incumbent.

For contracts with `profile_matrix`, inspect each candidate's `profile_changes`. The selector compares against the incumbent, or against the pinned baseline with `--baseline`. Each profile lists recording hashes for exact answers gained or lost and absent speakers newly admitted or removed. `retained` counts all candidate exact answers. A verified absent request counts even when its transcript is empty. A profile used only as an absent control has zero targets. `no_regressions` can coexist with a previous false acceptance, so check `zero_false_accepts` separately. The selector still checks wrong answers, coverage and pair gains before choosing a checkpoint.

The report identifies each route, hashes the input files and lists request IDs for gains, losses, new errors and absent admissions. `exact` and `wrong` count released positive requests, including solo speech. A withheld request earns no credit. Scores use annotated values, so accepted numeral spellings compare equally. Keep the raw evidence with the report. The selector does not load weights, verify inference provenance or change serving configuration.

To test whether choosing among existing routes could recover missing words, run `python3 resources/model-forge/tools/audio_enrollment_coverage.py contract.json RUN_A RUN_B`. Each directory supplies `replay.json` and `records.json` with a distinct candidate and the same pinned control. The control also counts as an available route. Only complete overlap pairs enter the totals.

This calculation uses reference labels to choose perfectly. Compare `selected` before verification with `released` after each route’s own verification. The `same_route_pairs` count requires one route to get both speakers right on that mixture. The `independent_pairs` count allows a different choice per speaker. Inspect `never_exact` for requests where no selected transcript was right and `only_withheld` for correct transcripts always withheld. When the contract includes required cases, `required.unreachable` lists requests that no route satisfied and `required.common_routes` lists routes satisfying all of them together, including the control if eligible. These are upper bounds for choosing whole selected transcripts. They give no estimate of a learned selector’s accuracy.

#### Repeating separated-audio comparisons

Record the digest of each exact PCM payload consumed by recognition and verification. Repeat inference on those bytes separately from reconstructing waveforms. For CPU PyTorch reconstruction, enable deterministic algorithms before the first least-squares fit and verify the output digest across fresh processes on the pinned host. Preserve both original and regenerated observations if inputs change. A small floating-point difference can change quantized recognition, so waveform tolerance alone cannot establish an identical transcript. Compare decoded text, exactness, release decisions and the final gate independently. Keep the original measurement linked to its own audio.

### Original-mix speaker support

Run `python3 resources/model-forge/tools/audio_replay_support.py RUN observations.jsonl` on a pinned speaker replay directory. Supply one row per mixture and gain containing the original PCM digest in `mix_sha256`, positive linear `gain`, voiced `duration` in seconds, and two maps keyed by requested identity. The `enrollment` map contains enrollment SHA-256 digests and `score` contains voiced cosine similarities. Every gain must cover exactly the planned mixture and voice pairs. Preserve the producer and raw observations alongside the results.

This counterfactual veto reuses the plan's duration and identity floors. It counts withheld releases, lost exact transcripts and residual flags. With `--baseline-fallback`, a verified baseline channel can also support a candidate even when its decoder returns no words. Only use this interpretation when the baseline separator is independent of the candidate. Neither check proves ownership of individual words. These diagnostics cannot authorize serving.

### Timing overlap alerts

Use `audio_overlap.endpoints(length, window, stride)` with integer sample counts. A stream emits the first trailing window once it fills, then advances by the stride. On release it also scores the final complete window if the last stride was partial. Shorter recordings have no observation. Record those separately from a negative classification.

Pass exactly one probability per endpoint to `audio_overlap.alerts`. The hold interval starts at the first qualifying endpoint. The alert fires once per uninterrupted above-threshold run when the required number of samples has elapsed. A short final step contributes only its actual duration. Endpoints are exclusive sample positions. Use the same clock for onset labels. Report misses alongside delay and report false alert events per minute as well as affected recordings. These are input-audio times and exclude processing delay.

### Acoustic recurrence in dictation

`audio_periodicity.recurrence(pcm)` accepts one channel of 16 kHz signed PCM16
sample values. Preserve the integer scale. It measures the strongest positive
lag from 0.5 to 4 seconds with at least two periods of frame coverage.
`lag_samples` uses the original audio clock. `similarity` is the fraction of
centered log-band energy matched at that lag. A zero score and lag indicate
no positive peak. Short clips and constant spectra return `None`, which must
be counted separately.

Use this offline to investigate possible missing or invented repetition in
paired transcript reports. Compare clips of similar duration. Preserve
repeated instructions, names, structured lists, periodic background noise
and ordinary speech as separate controls. Rhythm alone cannot establish that
a phrase was repeated, identify a speaker or justify removing words. For
controlled variants, use the mixed signal from `audio_scene.render` and
group results by original recording.
