# Measure speaker decisions across a Silero frame

Use [the offline sweep](../test/measure_frame_stability.py) when changing the
verifier, VAD or speech-duration policy. It compares each unpadded clip with
eight versions containing the same 512 added zero samples. Leading silence
ranges from 0 through 28 ms in 4 ms steps. The rest goes at the end. Speech
samples remain identical.

## Pin the recordings

Use authorized local 16 kHz mono PCM16 WAVs. Supply one speaker's enrollment
clips, a separate recording by that speaker and at least one outside speaker.
Keep enrollment utterances out of every probe, including other channels.
The tool checks full WAV hashes and rejects reused enrollment files and
identical excerpts. It cannot infer utterance identity across recordings.

This example creates a private panel in the directory containing the WAVs.
Keep the manifest fixed across runs. Each row can select a zero-based
`start_sample` and a positive `samples` count. Defaults cover the whole file.

```bash
umask 077
panel="$PWD/panel.json"
python3 - <<'PY' > "$panel"
import hashlib, json
from pathlib import Path

def clip(path, **options):
    return dict(path=path, sha256=hashlib.sha256(Path(path).read_bytes()).hexdigest(), **options)

print(json.dumps({
    "enrollment": [clip("reference.wav")],
    "probes": [
        clip("held-out.wav", expected="target"),
        clip("other.wav", expected="outside"),
    ],
}))
PY
```

## Run from the resource directory

Use the verified runtime and existing Hugging Face cache. The script runs
the checkout's verification code on CPU with its default thresholds, using
temporary directories and in-memory enrollment. It blocks network access,
requires Silero and the cached ECAPA revision, and never calls the live
profile API. Relative WAV paths resolve from the manifest directory.

```bash
runtime=$(vrooli resource status speaker-verification --json |
    jq -er '.resource | select(.artifact_verification == "verified") | .raw.artifact_path')
PYTHONNOUSERSITE=1 PYTHONPATH="$runtime/wheels" "$runtime/runtime/bin/python" -B \
    test/measure_frame_stability.py "$panel" \
    --hf-home "$HOME/.local/share/vrooli/resources/speaker-verification/model-cache/hf"
```

To compare enrollment methods, include at least two independent reference
clips in the manifest. Run the same command again with `--centroid` to
compare each probe with the normalized sum of the complete clips' unit
embeddings. The default uses the best matching clip. To compare both methods
at another cutoff, repeat both runs with `--threshold 0.40`. The report
records `pins.enrollment_aggregation` and `pins.match_threshold`. These
options leave duration requirements and the live service unchanged.

Save stdout as JSON. Compare the input
hashes and check the reported code, model and package versions before
attributing changes. The report omits paths, audio, transcripts and embeddings.

| Exit | Meaning |
|---|---|
| 0 | All baseline and shifted targets matched and all outside probes were explicitly rejected. |
| 1 | Measurement completed with a wrong or insufficient decision. |
| 2 | Input, runtime, enrollment or inference failed. Inspect `failed_stage` or error counts. |

`changed_probes` counts clips with different decisions among the eight
placements. A clip can have both a sufficiency flip and a verified match
versus rejection flip. `agreements` compares each placement to the unpadded
decision, including agreements on wrong outcomes. `retained` counts correct
decisions preserved out of `correct_baseline_trials`. Check `wrong_accepts`
for shifted outside matches. `review_if_fallback` counts shifted matches
plus insufficient decisions if downstream policy admits those for review.
New and lost review counts show changes versus baseline. These correlated
trials measure the identity gate only. They cannot establish actual writes
or population error rates.

Run the tests without weights using
`python3 -B -m unittest discover -s test -p test_frame_stability.py`.
