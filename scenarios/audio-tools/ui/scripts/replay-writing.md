# Replay saved speech in Pan

From the repository root, use a local case plan with the recognizer output in each writing row's `input.spoken`. Keep the plan and field observations private.

```sh
plan="$HOME/.vrooli/research/topics/audio-tools/work/AU6/cases.json"
run=$(mktemp -d)
node scenarios/audio-tools/ui/scripts/replay-writing.mjs "$plan" "$run/default.jsonl"
node scenarios/audio-tools/ui/scripts/replay-writing.mjs "$plan" "$run/auto.jsonl" --auto-format
python3 resources/model-forge/tools/audio_replay.py --check-writing "$plan" "$run/default.jsonl"
python3 resources/model-forge/tools/audio_replay.py --check-writing "$plan" "$run/auto.jsonl"
```

For saved Small output, use the prepared plan at `~/.vrooli/research/topics/audio-tools/runs/au6-spoken-writing/small.json`. The adjacent raw recognizer JSONL lacks the editor inputs. Pin the plan and source versions before comparing two runs. Model Forge reports SHA-256 digests of both input files. Its exit status is 0 for acceptance, 1 for a writing failure and 2 for invalid evidence.

## Case plan

The runner reads only the inputs for rows with `stage: "writing"`. Each needs a unique `id` and a string `input.spoken`. Keep an empty transcript as an attempt. The [independent scorer](../../../../resources/model-forge/tools/audio_writing.py) reads `expect.field` and `expect.insertions`.

```json
{
  "defaults": { "before": "", "locale": "en-US" },
  "cases": [{
    "stage": "writing", "id": "selection",
    "input": { "before": "Ship red boxes.", "selection": [5, 8], "mode": "command", "spoken": "Change red to blue." },
    "expect": { "field": "Ship blue boxes.", "insertions": 1 }
  }]
}
```

- Each row starts with fresh local storage and a mounted Studio dictation page in jsdom. The recorder supplies a manual turn start and the saved transcript. No model, microphone, speaker verification, live installation or external delivery is exercised.
- Supply `defaults.before` and optionally override it per row. Selections use textarea UTF-16 offsets with an exclusive end. The default caret is at the end. `locale` selects the editor language. `languages` and `target: "chat"` describe the fixture. The destination remains an isolated local field. `nearby_text` renders separately.
- Choose a Pan `mode` explicitly, including `literal` or `command`. Plain is the default. `style: "email"` selects email. `code` uses plain mode with dictionary paths. `vocabulary` and `allowed_paths` are arrays of terms for the selected `project`. `snippets` maps phrases to text. Only `mode: "expand"` arms the snippet control. `--auto-format` enables the editor setting when available and fails if unavailable.

## Replay a revised final

Supply ordered, accepted segment finals in `input.segment_texts` and the
whole-turn result in `input.spoken`. Use the two readings of the same
turn. Leave out interim guesses and rejected speech. The shared transcript
buffer makes the same comparison as the Pan recorder. A disagreement about
an English negative phrase or a number can put the final draft in review.
The replay leaves it there, even with formatting or snippet expansion enabled.

```json
{
  "defaults": { "before": "Move this." },
  "cases": [{
    "stage": "writing", "id": "quantity-change",
    "input": { "selection": [5, 9], "segment_texts": ["Send 16."], "spoken": "Send 60." },
    "expect": { "field": "Move this.", "insertions": 0, "review": "Send 60." }
  }]
}
```

Model Forge checks the exact editable draft, zero writes and the original
field and selection. A silent drop fails. A correct hold counts separately
from unassisted insertion. This exercise starts from saved text and assumes
speaker checks already ran. It cannot detect a consistent recognition error
or measure microphone, speaker or transport behavior.

## Check a file choice

An English request can run into a filename. With a saved dictionary entry
of `source/index.js`, “open-source-index.js” could mean either a single
file or a file inside a folder. Pan leaves the original available and shows
both spellings. The replay records them without clicking either one.

```json
{
  "defaults": { "before": "" },
  "cases": [{
    "stage": "writing", "id": "ambiguous-file",
    "input": { "spoken": "open-source-index.js", "allowed_paths": ["source/index.js"] },
    "expect": {
      "field": "", "insertions": 0, "review": "open-source-index.js",
      "choices": ["Open source-index.js", "Open source/index.js"]
    }
  }]
}
```

The unchanged field and its selection must survive until the writer chooses.
Run this plan both with and without `--auto-format`. Keep one-insertion
benchmarks separate so the availability of an option earns no credit for
finishing the sentence.

## Observations

Each new JSONL file is published with owner-only access after all rows run. Existing files are preserved. A successful capture only establishes that the observations were collected.

- `first` follows delivery. `final` follows at most one scripted click on an offered edit or replacement. `approval` records that click. Unresolved choices and held reviews remain pending. Literal and armed snippet turns receive no scripted approval.
- `writes` counts assignments to the primary field through that click. `trace` lists them in order. Setup, secondary review fields and recovery actions are outside the count.
- `pending` records an open proposal or review. The `review` field contains the editable draft or the original words beside a set of file choices. Each entry in `choices` is a complete alternative. Keep both fields private.
- `undoFormat` and `restoredWords` record intermediate recovery when available. `undo` requires clicking insertion undo and observing the original field and selection. `afterUndo` is null if the control was unavailable.

To require explicit review of a sensitive edit, set `expect.approval` to
`true` and `expect.restored_words` to the full field expected after restoring
the spoken words. Set `expect.approval` to `false` for unchanged speech
that should be inserted directly. The scorer verifies the trace and undo
snapshots. For microphone playback with exact before and after references,
see [Pan Notes delivery](../../docs/internal/TESTING.md#pan-notes-delivery).

The [Vitest controls](../src/features/studio/WritingReplay.test.tsx) run in the normal UI suite. Only the replay command supplies private file paths.
