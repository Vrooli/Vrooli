const e=`# STT evaluation harness + corpus

## The two pieces

**Dictation Studio** records examples for local diagnosis. In Record, choose
a script or free-form speech. Stop recording, correct the reference and add
tags. **Save on this browser** commits the audio, first transcription, reference
and tags to IndexedDB for this browser profile and site. The Corpus tab
supports playback, corrections and confirmed deletion. Clearing site data
also removes the saved clips. An exported file must be managed separately.

**Experiment Lab** reads the host's automatic dictation decision with
\`STTService.GetRouteEvidence\`. It shows the selected route, eligible routes,
platform, condition, fallback state and rule digest. A replay is a separate
action. **Replay locally** resolves a ready English Whisper model and sends
one selected recording to the local STT provider. A failed model lookup or
provider mismatch stops the comparison. Speaker verification remains enabled.
A replay leaves settings and saved references unchanged.

For repeatable trials the corpus can be exported and imported into the
local runner. Store this data in a private directory outside the checkout.
An export contains the recordings, references and tags. Saving or
exporting a clip grants no training rights or independent review status.

## Metrics

The browser shows the original text and the replay result alongside the
reference. Each match compares the displayed text exactly. The replay time
covers local model resolution, reading the saved recording and receiving the
transcript. It is a single observation.

The [evidence store](../../README.md#evidence-store-and-selection-loop) owns
the paired measurements and qualification rules. Imported Studio examples
carry the scope \`local_diagnostic\`. They cannot qualify a product route or
substitute for independent speaker attribution review. See the
[historical speaker evaluation](speaker-diarization-evaluation.md) for the
limits of old reports.

## Workflow

From the scenario directory, import a deliberately exported \`pan-corpus.json\`
into a new directory. The runner verifies each complete mono PCM16 WAV
at 16 kHz against its SHA-256 digest and writes the cohort to \`cases.json\`.

\`\`\`bash
python3 scripts/audio_tools_improve.py import-corpus \\
  --source "$HOME/Downloads/pan-corpus.json" --out-dir "$HOME/pan-local-trial"
python3 scripts/audio_tools_improve.py run --help
python3 scripts/audio_tools_improve.py status --help
\`\`\`

The wire format is \`audio-tools.local-corpus/v1\`. Each item in \`cases\` has
a random \`case_key\`, corrected \`reference\`, string array \`tags\`, complete
\`audio_wav_base64\` and lowercase hexadecimal \`audio_sha256\`. First
transcriptions, browser details, timestamps and host paths stay out of
the export.

To verify the browser without a device, use a built UI, Python Playwright,
protobuf, Chrome and the checked-in descriptor image.

\`\`\`bash
python3 scripts/browser-pan-capture.py --dist ui/dist
python3 scripts/browser-pan-capture.py \\
  --url "http://127.0.0.1:$(vrooli scenario port audio-tools UI_PORT)"
\`\`\`

Both modes use synthetic Web Audio and scripted recognition responses in a
fresh browser profile. The loopback check also reads the host route. Add
\`--artifacts DIR\` to retain the synthetic export and screenshots. The check
covers capture, cancellation, motion handling, approval, undo, persistence,
playback, local comparison and deletion. It makes no recognition accuracy
or physical microphone claim.

For previous server-side reports, see the
[retired harness contract](../internal/history/EVAL-HARNESS.md).
`;export{e as default};
