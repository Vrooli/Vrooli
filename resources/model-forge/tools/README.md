# Reference tools

These scripts are **reference adapters**, not bundled dependencies. The control
plane invokes an engine only when the corresponding `MODEL_FORGE_*` environment
variable points at an executable.

| Script | Engine | Env var | Status |
|---|---|---|---|
| `peft_train.py` | `peft-sft` | `MODEL_FORGE_PEFT_TRAINER` | Reference, tool-schema-aware |
| `audio_ctc_lora_train.py` | `audio-ctc-lora` | `MODEL_FORGE_AUDIO_CTC_TRAINER` | Pinned PCM-WAV Wav2Vec2 CTC route; no product serving integration |
| `audio_experiment.py` | [Sequential speech experiments](../docs/DATASETS.md#sequential-speech-experiments) | — | Render a Forge dataset, measure CPU prefixes, train a GRU and replay policies on identical traces. |
| `audio_scene.py` | [Offline speech scenes](../docs/DATASETS.md#offline-speech-scenes) | — | Pinned PCM sources, moving receiver, first-order reflections and aligned stems |
| `audio_speaker_windows.py` | Offline speaker matching | — | Compare timestamped words with a separate enrollment. Uses 3 s windows every 0.5 s by default. Set `width` in 16 kHz samples to change context without shifting the scoring clock. Rejects whole words when any token lacks support. `boundary_similarity` compares disjoint windows at sample offsets and reports missing evidence at edges or on silent sides. `final_sentence_cut` proposes a timestamp for a separate voice check on the last sentence. Similarity alone cannot isolate overlapping voices. |
| `audio_gap_replay.py` | Paired offline Parakeet CPU evaluation | — | Emits Audio Tools evidence from fingerprinted WAVs and local model files. |
| `audio_gap.py` | Offline token gaps | — | `token_gaps` checks normalized 16 kHz mono input against token starts in seconds. `recover_gaps` calls a timestamped decoder within a sample budget, skips full-file repeats and proposes whole-word joins for space-delimited transcripts. `pause_boundary` proposes one acoustic cut before decoding. Activity alone cannot establish speech or identity. |
| `audio_presence_calibration.py` | Offline presence comparison | — | Combine two embedding models on aligned windows. Calibrate a strict cutoff on separate negatives. Compare retrospective retention at fixed false-accept budgets with ties intact. Hide the audible speaker in solo intervals to measure dependence on a complete enrollment bank. |
| `audio_speaker_fusion.py` | Offline speaker comparison | — | Fit a small logistic model to named cosine scores and replay strict margins after JSON export. Use disjoint speakers for evaluation. |
| `audio_presence.py` | Offline presence audit | — | `audit` requires every profile on every recording and a decoded result even for silent false accepts. Reports speaker retention, leaked words and the retrospective limit of threshold tuning. |
| `audio_profile_changes.py` | Offline paired profile audit | [Run a comparison](#paired-profile-audit) | Lists changed recording IDs per profile and distinguishes new regressions from existing false accepts. |
| `audio_enrolled_mask.py` | Offline enrollment supervision | — | `enrollment_loss` compares three requests on one mixture. The two present speakers have fixed target masks and a third, absent speaker has a silence target. `channel_costs` separately scores wanted speech distortion and competing speech leakage for a two-receiver blend. Supply isolated simulator stems only during training or evaluation. `spatial_wiener` fits two-receiver weights using an estimated speaker mask. Compare outputs before peak normalization with `enrollment_contrast` on the same mixture, changing only the requested profile. |
| `audio_profile_bank.py` | Offline personalized mask training | — | `build(profiles)` predicts one mask and presence logit per fixed profile. Save the ordered profile IDs with the state dictionary. `extraction_loss` trains on paired stems with silence for all absent profiles. `load_bank` checks profile order. `spatial_extract` uses the masks to steer a synchronous receiver pair. Keep identity verification independent. |
| `audio_mask_torch.py` | Offline mask supervision | — | `paired_loss` scores a full-band mask and its complement against aligned source powers. Assignment is fixed for each utterance. Reference stems are for training and diagnostics only. |
| `audio_mask.py` | Offline separation labels | — | `ideal_mask(mix, target)` uses aligned 16 kHz stems for training only. `reconstruct(mix, mask)` applies predicted or reference weights. `score_swap` checks both enrollment directions. Keep reference stems out of inference. |
| `audio_conflict.py` | Offline competing commands | — | Check negation, competing text, missing details, invented values and absent speakers. Separate abstentions from emitted errors. `word_edit_bounds` reports total edits and the deletion range across optimal word alignments. |
| `audio_slots.py` | Offline dictation value checks | — | Count annotated spoken and written forms of the same value. Report missing, repeated and invented values separately from abstention. |
| `audio_selection.py` | Offline speaker comparisons | — | Choose a channel before duration and identity checks. Return the first rejection reason without seeing transcript or reference labels. |
| `audio_route_value.py` | Offline verified transcript ranking | — | Fit regularized action values from complete replay feedback. Pass eligible drafts only. Group all related views and queries in the same fold with `cross_fit`. Missing actions are unavailable and a nonpositive best value withholds the draft. No production deployment. |
| `audio_speaker_enrollment.py` | Offline profile calibration | — | Fit a centered profile with `calibrate_profile` using other identities and separate positive and absent scenes. Only retain previously verified candidates when `profile_score` strictly exceeds the saved floor. Keep evaluation rooms out of fitting. |
| `audio_replay.py` | [Paired speaker replay](../docs/DATASETS.md#paired-speaker-replay) | — | Compare two pinned routes across clean, competing and absent speaker requests. |
| `audio_enrollment_gate.py`, `audio_enrollment_audit.py` | [Dual enrollment](../docs/DATASETS.md#dual-enrollment) | — | Check both speakers on identical recordings and separate transcript changes from changes in release decisions. |
| `audio_enrollment_coverage.py` | [Dual enrollment](../docs/DATASETS.md#dual-enrollment) | — | Bound the benefit of choosing among already evaluated speaker routes. `channel_bound` uses paired Audio Tools error counts to measure the best possible choice among fixed channel transcripts. Check no-target leakage separately. |
| `audio_admission_bounds.py` | [Dual enrollment](../docs/DATASETS.md#dual-enrollment) | — | Identify mistakes that independent score cutoffs or monotone rules must retain to preserve every exact release. `retention_ceiling` bounds exact cases kept when all specified errors must be excluded. |
| `audio_overlap.py`, `audio_overlap_bounds.py` | Offline overlap detection | — | Replay trailing windows and rule out infeasible threshold and hold combinations. |
| `audio_array.py` | Offline two-receiver separation | — | `separate_pair(..., speech_weighting=True)` limits the frame norm to 300–4000 Hz while preserving full-band reconstruction. Compare against the default full-band norm. `audio_word_energy.speech_band_gap_db` measures imbalance in known two-speaker mixtures. It does not verify identity. |
| `audio_interval_replay.py`, `audio_word_energy.py` | Offline word diagnostics | — | Swap an isolated interval with a separated estimate or measure channel energy around aligned words. Neither operation establishes who spoke. |
| `audio_episode.py` | Offline sequential speech replay | — | `Episode.reset(frames, stronger)` accepts measured prefixes for one scene and profile. Pass only the resulting observation to the policy and keep labels in the evaluator. Set `Episode(preview_holdback=2)` to withhold the last two whitespace-separated words from provisional previews. The default is zero. Use the same `preview_holdback` in preflight. Measure incorrect prefixes, retractions, useful early words and final accuracy separately. |
| `audio_feasibility.py` | Replay preflight | — | Bound attainable coverage and exact answers before fitting a policy. Reject impossible training objectives. A feasible bound alone cannot qualify a model. |
| `build_opencode_tool_dataset.py` | dataset builder | — | Reference, OpenCode tool surface |
| `build_agent_manager_dataset.py` | dataset builder | — | Reference, Agent Manager event log |
| `eval_agent_tools.py` | behavior eval | — | Reference, held-out tool-use gate |
| `abliterate.py` | `heretic` | `MODEL_FORGE_HERETIC` | Reference, CPU self-test passes |
| `merge_adapter.py` | `merge-export` | `MODEL_FORGE_MERGE_TOOL` | Reference, unqualified |

`abliterate.py` is Vrooli's owned directional-ablation core, not a copy of the
archived heretic CLI. It turns contrast prompts into per-layer difference
directions, orthogonalizes `o_proj`/`down_proj` weights, and writes an
`abliteration_receipt.json` with the prompt digest, direction norms, module
list, and environment. Run `python3 abliterate.py --self-test` to prove the
projection math without torch; real execution requires torch and transformers
and the weights must already be local.

## Why they are not installed automatically

- They require PyTorch/Transformers/PEFT (and optionally bitsandbytes), which are
  large, GPU-sensitive dependencies.
- The repository's model governance expects a pinned, reviewed toolchain with a
  build/receipt story, not an unpinned `pip install` at job time.
- A production owner may prefer a container, a signed binary, or a different
  trainer. The argv contract is the stable seam.

## Using them

```bash
python3 -m venv .venv
. .venv/bin/activate
pip install torch transformers peft bitsandbytes

export MODEL_FORGE_PEFT_TRAINER="$PWD/resources/model-forge/tools/peft_train.py"
export MODEL_FORGE_AUDIO_CTC_TRAINER="$PWD/resources/model-forge/tools/audio_ctc_lora_train.py"
export MODEL_FORGE_HERETIC="$PWD/resources/model-forge/tools/abliterate.py"
export MODEL_FORGE_MERGE_TOOL="$PWD/resources/model-forge/tools/merge_adapter.py"

resource-model-forge plans explain --file plan.json --strict
```

The scripts set `HF_HUB_OFFLINE=1` and `TRANSFORMERS_OFFLINE=1`. The base model,
dataset, adapter, and any GGUF converter must already be locally present and
pinned. Acquisition belongs to the owning resource or storage policy.

`tools/provision_toolchain.py` also writes
`<data-root>/toolchain/toolchain.env`. `resource-model-forge` reads that file
when a `MODEL_FORGE_*` variable is not already in the process environment, so
`doctor` and plan qualification are ready immediately after provisioning
without a manual shell export. A process value still wins, which allows one
engine to be overridden for a single run.

## What the scripts record

- `peft_train.py` writes `<output>/training_receipt.json` with the recipe,
  base/dataset identity, parameters, row/token counts, tool rows, and package
  versions. It passes each row's `tools` into the chat template and masks every
  assistant span (including tool-call XML) for Granite, ChatML, and Llama 3
  templates.
- `audio_ctc_lora_train.py` accepts only local pinned PCM-WAV and JSONL files,
  validates exact audio FilePins and creates speaker/environment-disjoint train
  and dev groups. Before loading model weights it rejects identical decoded
  mono samples across those groups, even when WAV headers or labels differ.
  It writes a transcript-free CTC loss and lineage receipt.
  Provisioning creates a digest-checking wrapper in Model Forge's isolated
  environment. The resulting HF adapter is not served by Audio Tools today.
- `build_opencode_tool_dataset.py` writes JSONL rows with the exact OpenCode
  `shell`/`read`/`write`/`edit`/`glob`/`grep` schemas, multi-turn tool calls,
  tool results, image-tools commands, and contrast rows for empty results,
  unknown tools, wrong CLI shapes, command-not-found, timeouts, and false
  background claims. It normalizes the legacy `bash` alias to `shell`, skips
  unknown tools without poisoning a whole session, trims long sessions at a
  user boundary, and can append bounded successful trajectories from a
  read-only OpenCode session store.
- `build_agent_manager_dataset.py` reads the Agent Manager `run_events` SQLite
  log read-only, pairs `tool_call`/`tool_result` events, normalizes Codex `exec`
  scripts and `/bin/bash -lc` wrappers to the `shell` tool, and emits real
  project-CLI trajectories. The durable `runs/*/transcript.ndjson` files are
  empty on this host; the event table is the authoritative corpus.
- `abliterate.py` writes `<output>/abliteration_receipt.json` with the config,
  contrast-prompt digest, direction norms per layer, modified/skipped module
  counts, strength, seed, and package versions.
- `merge_adapter.py` writes `<output>.receipt.json` with the base/adapter
  identity, format, quantization, converter argv, and package versions.

Keep those receipts with the plan and job. They are the bridge between the
control plane's lineage and the engine's actual execution.

## Offline gap recovery

Use Python 3.11+, NumPy, onnx-asr, ONNX Runtime and an unpacked local
Parakeet int8 ONNX checkpoint with timestamps. Supply an Audio Tools
comparison plan with labeled `cases` and a directory containing each
`<audio_sha256>.wav` as mono PCM16 at 16 kHz. Use a new private output
directory name. Records include transcripts and absolute source paths.
The runner writes the plan last so interrupted runs have no complete plan.

```sh
python3 audio_gap_replay.py cohort.json inputs model run --budget-percent 25
evidence compare-dictation --plan run/plan.json --records run/records.jsonl --paired-cases
```

The two routes share one initial decode. Recovered latency includes that
decode and any retries, excluding model loading, WAV I/O and text delivery.
The budget limits extra samples per recording, including context. It does
not bound wall time. Check individual regressions and no-target controls
before considering any proposed insertions for product use.

For an optional offline speaker continuity experiment install
`kaldi-native-fbank` and supply both `--wespeaker voxceleb_resnet34_LM.onnx`
and `--context-floor FLOAT`. Set the cosine threshold on separate calibration
data. Each proposed insertion must exceed the threshold against every
usable adjacent window. A window must have at least two seconds and some
nonzero signal. With one usable neighbor only that side is checked. With
none, the proposal is rejected. Recalibrate any threshold chosen for the
old best-neighbor score before comparing acceptance rates. The comparison
can accept a persistent background speaker and leaves existing baseline
words untouched. It cannot establish who owns the dictation.

## Writing replay

Run `python3 audio_replay.py cases.json observations.jsonl --check-writing`
on the AU6 writing suite. Supply the full plan with `defaults.before` and a
`cases` array. Only cases with stage `writing` are scored. Each requires an
`id` and an `input` object optionally overriding `before`. For an insertion,
set `expect.field` to the new field and `expect.insertions` to one. An
unresolved review or proposal fails an insertion check.

For a turn that should stop for review, set `expect.insertions` to zero,
`expect.field` to the initial field and `expect.review` to the precise,
nonempty draft the editor should offer. Omit `expect.restored_words` and
leave approval off. The observation must contain the original `before`,
an empty `trace`, `pending: true`, the exact `review` text and identical
`selection.before`, `selection.first` and `selection.final` ranges. Any
write, approval or undo fails this check. A successful hold counts toward
`held_for_review` and `passed`. Only direct insertions can earn `unassisted`.

When review should offer multiple spellings, add `expect.choices` with
the complete text of each alternative. At least two distinct options are
required. The observed `choices` must match exactly in any order. Missing,
duplicate or extra options fail even if the original words were preserved.
Keep the original transcript in `expect.review`. The scorer never selects
an option and omits the text of the alternatives from its report.

Use `expect.approval` to require a scripted approval (`true`) or direct
delivery (`false`). For reversible edits, pin `expect.restored_words` to the
entire field expected after restoring the original words. This checks the
observation's `restoredWords` before insertion undo. The [Pan writing
runner](../../../scenarios/audio-tools/ui/scripts/replay-writing.md) records a
primary-field `trace` and recovery snapshots. When supplied, the trace must
agree with the observed writes, first and final values. The initial selection
must match `input.selection` or default to the end of the initial field in
UTF-16 units. After insertion, both `afterUndo` and `selection.afterUndo` must match the
initial state. Older observations with only an undo flag cannot verify
these snapshots.

Each observation supplies the same id, strings `first` (before any approval)
and `final`, integer `writes` before undo, and booleans `approval` and `undo`.
The producer observes writes, approvals and undo. Replay recomputes exact
field equality and checks consistency with the minimum observed transitions.
A changed field before approval, wrong first change, final mismatch, wrong
write count or failed undo rejects the run. A normalized collision means
speech tokenization would hide a field mismatch. Only immediate successful
edits without approval count as unassisted. Output includes file digests and
zero-based positions in the full plan. Exit 0 indicates the observed checks
passed, 1 indicates rejection and 2 indicates invalid evidence. This checks
editor behavior only. It cannot authenticate producer observations, establish
microphone accuracy or judge unconstrained prose.

## Paired edit replay

Run `python3 audio_replay.py plan.json results.jsonl` with plan schema
`model-forge.edit-replay/v1`. Use the speaker replay plan's two pinned
`arms` and `cases`. Each case contains `id`, `group`, `voice`, `mix_sha256`,
`enrollment_sha256`, `selection_sha256`, `reference` and `other`. Pin the
original audio and the captured editor value and selection offsets. Use
opaque group names. A null reference means the speaker requested no edit.
A null other means there is no competing replacement.

Each result repeats the case id, voice and three input pins, with `arm`,
`route_sha256` and the actual proposed `replacement` or null for withholding.
Use exact editor strings, including case and punctuation. The producer owns
artifact hashing and proposal generation. Replay checks identity and pair
coverage. It counts a changed mistake as both removed and newly introduced.
Reports separate competitor matches, other mistakes and unsolicited proposals
by group. They flag additional errors, remaining errors or no net exact
gain. These diagnostics confer no deployment authority.

For automated comparisons run
`python3 audio_replay.py plan.json results.jsonl --check-edits`.
A valid comparison writes a JSON report. Exit 0 means the offline checks
passed, exit 1 means rejection and exit 2 indicates invalid inputs. Check
the report and process status together. The check requires at least one
requested edit overall, net exact gains in each group with requests,
no lost exact replacements and no incorrect proposals. A control-only
group passes when the candidate withholds every edit. Each case points to
its zero-based position in the plan identified by `plan_sha256`. Its
`changed` flag distinguishes two different mistakes with the same label.
The two held counts separate a missed request from a correctly ignored
control. Omit the flag to reproduce historical summary reports.

## Tests

```bash
cd resources/model-forge/tools
python3 -m unittest test_peft_train test_build_opencode_tool_dataset test_build_agent_manager_dataset test_eval_agent_tools -v
```

## Paired profile audit

Run `python3 resources/model-forge/tools/audio_profile_changes.py plan.json margins.json` from the repository root. Freeze the recording inventory and profile labels before comparing speaker presence rules. A profile used only as a negative control must appear in `absent_only`. Every other profile must have both present and absent trials. Use opaque recording and profile identifiers.

List recordings with no enrolled speaker in the optional `unenrolled_recordings` array. Keep their IDs out of `present` and include all profile scores for each recording in both matrices. A missing label or an empty target list in `present` remains an error.

Example plan

```json
{"profiles":["a","b","c"],"absent_only":["c"],"present":{"one":["a"],"two":["b"]}}
```

Example margins

```json
{
  "baseline":{"one":{"a":0,"b":-1,"c":-1},"two":{"a":-1,"b":1,"c":-1}},
  "candidate":{"one":{"a":1,"b":-1,"c":-1},"two":{"a":-1,"b":1,"c":-1}}
}
```

Use the score minus its frozen cutoff for every recording and profile in each arm. A strictly positive margin admits a request. Zero withholds it. A missing score invalidates the comparison.

The report includes input digests and recording IDs for gains, losses, new wrong admissions and corrected wrong admissions. Exit 0 requires a gain, no lost targets and zero candidate false accepts. Exit 1 indicates rejection with a report. Exit 2 indicates invalid input. Verify the report and its digests before recording a decision. This offline check cannot establish transcript accuracy, verify the truth of labels or authorize deployment.
