# Voice qualification

Run the following commands from the Audio Tools scenario directory. The first group uses synthetic audio and loopback servers. It needs no microphone, consented personal recordings, live model or paid account.

```sh
python3 -m unittest scripts.test_timed_speech
(cd cli && go test ./domains/tts .)
(cd api && go test -short -race ./handlers/duplex ./internal/duplex ./internal/ai/ttschain ./handlers/voiceclone ./internal/voiceclone ./internal/evidence ./testsupport/duplexfixture ./cmd/duplex-realbench/qual ./cmd/duplex-suite/qual)
(cd ui && pnpm exec vitest run src/features/conversation)
```

## Timed speech

With a running local speech engine, FFmpeg and a current CLI, copy [the two-voice script](../../scripts/testdata/timed-dialogue.json) to vary the dialogue. For a local measurement with the shared speech sensors, run

```sh
run=$(mktemp -d)
(cd api && go build -o "$run/evidence" ./cmd/evidence)
python3 scripts/timed_speech.py scripts/testdata/timed-dialogue.json "$run/speech" --evidence "$run/evidence"
```

Every synthesis request uses `audio-tools tts synthesize --local-only`. Specify `expect.provider_id`, `expect.model_id` and `expect.voice_used` on each line to lock a comparison. The runner also checks that every attempt for a given voice keeps its route. A new output directory isolates each run. Treat each directory as sensitive because it contains the spoken clips.

The receipt records each speed, duration, route, hash, line placement and sensor result. The runner fits each line in whole samples, requiring 82% fill by default. It only publishes `timeline.wav` when every window and requested check passes. Omitting `--evidence` leaves `defect_floor_passed` null. Meeting timing and waveform thresholds leaves intelligibility, style and listening preference unmeasured.

## Consented voice use

To measure a clone through its normal guard, submit the existing multipart `POST /v1/voiceclone/synthesize` with `qualify=true`, `source`, a signed `consent` bound to that exact source, and `text`. The usual language and `x_vector_only` controls apply. This operation runs the local engine. The service rechecks consent before scoring and before releasing the result.

The uncached JSON includes route, model revision, mode, source duration and active time plus the sensor readings under `result`. Check `result.passed` separately from the HTTP status. The response excludes generated audio, source hash, consent identifier and transcript. Spectral similarity across common frequency bands provides one signal for review. It cannot establish speaker identity, permission or naturalness.

## Conversation

```sh
run=$(mktemp -d)
(cd api && go run -race ./cmd/duplex-suite --out "$run/calls.json")
```

The suite runs the production turn loop with synthetic tones and hosted wire protocols against loopback servers. It covers pauses, interruptions, concurrency, recovery, consent and spending controls. It records the route and turn timings. An incomplete run fails. The browser transport tests also cover 24 kHz capture and playback, local zero-cost admission and owner checks on resume.

With local streaming Sherpa and Kokoro endpoints available, run `go run ./cmd/duplex-realbench --help` in `api` for the separate engine benchmark. Set `--out` to a new report path for each run. Select the dialog responder, Ollama or deadline-bounded Ollama with `--responder`. Compare `responder_fallbacks` alongside timing whenever the bounded mode is used. The shared conversation sensor defines latency budgets. First-turn measurements follow caller synthesis, so they exclude the initial load of the caller engine.
