# CLI Commands — Audio Tools

> Plan: `~/.vrooli/plans/audio-tools-greenfield-scenario-web-console-adoption.md`

## Command map

| Command | Description | API method |
|---|---|---|
| `audio-tools status` | Health probe (provided by cli-core's StandardScenarioApp) | `GET /health` |
| `audio-tools stt transcribe --file PATH [--language EN] [--format FMT]` | Transcribe an audio file | `STTService.Transcribe` |
| `audio-tools stt transcribe-stream --file PATH [--engine ID] [--segment-separation] [--language EN] [--format pcm_s16le] [--chunk-bytes N]` | Stream-transcribe a file (one event per line) | `STTService.TranscribeStream` |
| `audio-tools stt recording-submit --file PATH --request-key UUID [--format FMT] [--language EN] [--model ID] [--diarize-speakers]` | Save a private audio file for local background transcription; optionally add anonymous speaker labels | `RecordingJobsService.SubmitRecordingJob`, with `RecordingUploadsService` for large files |
| `audio-tools stt recording-get ID` | Read status, saved progress, or the final transcript | `RecordingJobsService.GetRecordingJob` |
| `audio-tools stt recording-list` | List jobs for the authenticated account | `RecordingJobsService.ListRecordingJobs` |
| `audio-tools stt recording-cancel ID` | Cancel an active job | `RecordingJobsService.CancelRecordingJob` |
| `audio-tools stt recording-retry ID` | Retry a failed job while its source is available | `RecordingJobsService.RetryRecordingJob` |
| `audio-tools stt stream-config` | Show the resolved streaming STT levers | `STTService.GetStreamConfig` |
| `audio-tools stt stream-config-set [--streaming-mode auto\|off] [--strategy-preference …] [--vad-silence-ms N] [--overlap-window-ms N] [--overlap-commit-runs N] [--overlap-max-stall-rejects N]` | Mutate streaming STT levers (incl. the overlap stall-fallback; `0` disables it) | `STTService.UpdateStreamConfig` |
| `audio-tools tts synthesize --text TEXT [--voice ID] [--speed N] [--format FMT] [--out PATH]` | Synthesize speech audio | `TTSService.Synthesize` |
| `audio-tools tts synthesize-stream --text TEXT [--voice ID] [--speed N] [--format FMT] [--out PATH]` | Stream-synthesize speech (writes frames to --out as they arrive) | `TTSService.SynthesizeStream` |
| `audio-tools tts voices` | List canonical voices | `TTSService.ListVoices` |
| `audio-tools summarize text --text TEXT [--level light\|moderate\|heavy]` | Summarize text | `SummarizeService.Summarize` |
| `audio-tools audio transcode --input PATH --output PATH [--output-format wav\|mp3\|flac\|aac\|ogg\|webm\|opus] [--sample-rate N] [--channels N] [--bitrate N]` | Re-encode an audio file (WAV 16 kHz mono by default) | `AudioProcessingService.Transcode` |
| `audio-tools audio trim --input PATH --output PATH --start-seconds N [--end-seconds N] [--format FMT]` | Cut a time window | `AudioProcessingService.Trim` |
| `audio-tools audio merge --input PATH --input PATH … --output PATH [--format FMT] [--output-format FMT] [--crossfade-seconds N]` | Concatenate or crossfade several files | `AudioProcessingService.Merge` |
| `audio-tools audio split --input PATH --output DIR (--chunk-seconds N \| --boundaries-seconds a,b,c) [--format FMT] [--output-format FMT]` | Split into chunks written as `chunk-NNN.<ext>` | `AudioProcessingService.Split` |
| `audio-tools audio fade --input PATH --output PATH [--format FMT] [--fade-in-seconds N] [--fade-out-seconds N] [--output-format FMT]` | Apply fade-in/fade-out | `AudioProcessingService.Fade` |
| `audio-tools audio volume --input PATH --output PATH --gain-db N [--format FMT] [--output-format FMT]` | Apply gain | `AudioProcessingService.Volume` |
| `audio-tools audio normalize --input PATH --output PATH [--format FMT] [--method peak\|rms\|ebu_r128] [--target-lufs N] [--output-format FMT]` | Loudness/peak normalise | `AudioProcessingService.Normalize` |
| `audio-tools audio extract-metadata --input PATH --output PATH\|- [--format FMT]` | Emit container/codec/tag metadata as JSON (`-` = stdout) | `AudioProcessingService.ExtractMetadata` |
| `audio-tools model list [--capability stt\|tts\|summarize\|speaker] [--language en-US] [--commercial-only] [--only-ready]` | List the validated model/voice registry | `ModelRegistryService.ListModels` |
| `audio-tools model resolve --capability stt\|tts\|summarize\|speaker [--language en-US] [--commercial]` | Resolve the deterministic default and print the policy explanation | `ModelRegistryService.ResolveModel` |
| `audio-tools settings provider` | Show the current provider-routing config | `SettingsService.GetProviderConfig` |
| `audio-tools settings providers` | Provider routing + TTS-tier availability matrix (folded from former `diagnose providers` on 2026-05-17) | composite: `SettingsService.GetProviderConfig` + `TTSService.GetStatus` |
| `audio-tools settings byok-list` | List stored BYOK credentials (redacted) | `SettingsService.ListBYOKCredentials` |
| `audio-tools settings byok-upsert --provider ID --capability stt\|tts\|summarize --key-stdin < SECRET_FILE` | Add or replace a BYOK credential; secret is read from stdin and never accepted as a command-line value | `SettingsService.UpsertBYOKCredential` |
| `audio-tools settings byok-delete --provider ID --capability stt\|tts\|summarize` | Delete a BYOK credential | `SettingsService.DeleteBYOKCredential` |

Output defaults to human-readable rendering; pass `--json` for machine output (Connect-RPC wire shape).

See [Dictation Studio and local trials](eval-harness.md) for browser capture,
corpus export and the local runner.

When speaker filtering is active, `stt transcribe` and `stt transcribe-stream`
withhold unverified words in both human and JSON output. Pan can still offer
a draft for review when the saved policy permits fallback. A successful exit
means the request completed. Check the speaker decision before using the words.

* Uploads report `policy_details.speaker_policy`. Withheld uploads set
  `filtered` and omit both the transcript and word timestamps. When extraction
  is enabled, `speaker_extraction_disposition` distinguishes `separated`,
  `original` and `rejected`.
* Streams report `segment.speaker_policy`. An `applied` segment can carry
  words. A `degraded` segment keeps its timing and policy with the words
  removed. A `speaker_rejection` event records a rejection. After either
  outcome, the CLI clears the combined final and review text. Earlier
  verified segments may already have reached the caller.
* An absent decision can mean verification was off or the server predates
  this field. It supplies no identity proof. Once a stream reports a decision,
  the CLI withholds later segments that omit it.

`audio-tools stt transcribe-stream` uses Connect gRPC over HTTP/2. Against
the local scenario API it uses h2c, matching the production handler wrapper,
so the command can stream against the default cleartext development URL. It
sends 16 kHz mono signed 16-bit PCM so durable acknowledgement and terminal
sample counts describe the audio waveform. It extracts canonical WAV data
locally and uses Audio Tools Transcode for other encoded inputs. Raw
`.pcm` and `.s16le` files must already have that geometry. Use
`--format pcm_s16le` for raw input with another filename. Odd
`--chunk-bytes` values round down to a complete two-byte sample, with a
minimum of two bytes.

If a local worker is starting, the CLI allows up to six five-second
admission windows. Only a server-confirmed timeout before the first
event permits another attempt. The CLI waits for acceptance before
resending audio. A timeout during recognition ends the command.

To separate overlapping voices for one stream, use an enrolled speaker
with filtering and separation already enabled. The request leaves saved
settings unchanged.

```sh
audio-tools stt transcribe-stream --file turn.wav --engine whisper-local \
  --segment-separation --json
```

The CLI waits for an accepted `session_status` with `segment_separation: true`
before uploading audio, including for format conversion. Without that
confirmation the command fails. The server uses voice activity detection
(VAD) and separates each final segment with a six-second time limit per
separation. A timeout skips further separation on that turn and marks
affected speech as degraded. There are no partial previews. The speaker verifier checks each
result independently. The CLI withholds degraded or unverified text even
when the server accepted the request. See [stream trials](dictation-trials.md#measure-stream-startup-and-speaker-rejection)
for a paired comparison.

For files over 10 MiB and up to 256 MiB, `recording-submit` transfers
verified chunks and uses checkpointed local Whisper. If a transfer or
submission is interrupted, run the same command with the same file,
options, and request UUID. Checkpointed jobs save progress at pauses and
keep the saved prefix when no suitable pause occurs before the segment
limit. Checkpointed transcription accepts WAV, streaming-optimized M4A
or MP4, and supported single-track AAC or ALAC M4A with its index at the
end. If a job reports that its recording needs seeking, resubmit it as
WAV or as M4A optimized for streaming. Read the transcript payload with
`recording-get ID --json`.

The scenario CLI wraps the Go API clients and renders their results.
Staged recording submission hashes the file locally and transfers it
through the upload API before submitting the job. The API owns upload
state, authorization, and transcription policy.

`recording-submit --diarize-speakers` opts into local Nemotron speaker
diarization. Labels such as `speaker_1` are anonymous and scoped to one
recording; overlapping turns are preserved, while a word is left unattributed
when its timing does not identify one clear speaker. Diarization can add
processing time and does not recover speech that is absent from the source.
`recording-get ID` adds speaker prefixes when the returned word timings align
with the full transcript; use `recording-get ID --json` for source-time turns
and the complete typed result.

The CLI binary is built from `cli/`, installed by `make setup` to
`~/.vrooli/bin/audio-tools`, and rebuilt automatically when its
sources change (cli-core's stale-detection rebuilds before any command
that touches the API).

For environment-variable precedence and CLI config-file shape, see
[`configuration.md`](configuration.md).

## Domain layout convention

Every CLI domain directory under `cli/domains/<name>/` has exactly two files:

- `handlers.go` — `type handlers struct { core *cliapp.ScenarioApp; client <ServiceClient> }` plus a `newHandlers(core)` constructor that lazily builds the Connect client(s) once, plus one method per subcommand (`func (h *handlers) <subcommand>(ctx cliapp.RunContext) error`).
- `register.go` — `package <name>`, a `Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup` function that calls `newHandlers(core)` once, then declares the `SubcommandGroup` with `Name`, `Description`, `NeedsAPI`, and `Subcommands` (each `RunCtx: h.<subcommand>`).

This shape is the single source of truth — do not inline `RunCtx` closures inside `register.go`, do not rebuild the Connect client per command, and do not split a domain across more than two files. Any new domain (or any cleanup pass on an existing one) must match this layout.

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start audio-tools` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `audio-tools status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
audio-tools status
audio-tools status --json
```

### `audio-tools configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
audio-tools configure api_base http://localhost:15001/api/v1
audio-tools configure token "<token>"
```

Read values back without an argument:

```bash
audio-tools configure api_base
```

## Diagnostics — two-layer STT signal

`audio-tools diagnostics run` exercises STT/TTS/Summarize/Transcode against
bundled fixtures. The STT step reports **two** layers:

- **Readiness** — provider reachability (`diagnostic_scope=asr_readiness`).
- **Quality smoke** — no-speech safety + clean-speech WER against the shared
  egress policy. The human output shows `quality=<pass|warn|fail>` with a
  per-fixture breakdown; when a quality leak flips the step, the row also
  shows `readiness=pass` so reachability stays distinct from the fault.

```bash
# Run all capabilities; STT tile shows the quality breakdown.
audio-tools diagnostics run

# Machine-readable: quality fields live under steps[stt].details
#   quality_assessed / quality_status / quality_hallucination_detected /
#   quality_fixtures (JSON array of per-fixture verdicts).
audio-tools diagnostics run --capability stt --json
```

A `quality_smoke_failed` STT step means a no-speech fixture leaked a
surviving transcript — a hallucination-filter regression. Clean-speech WER
drift warns but keeps the step green. For diagnostic comparisons, see [Dictation
Studio and local trials](eval-harness.md).

## Output contracts

Every scenario command should render through one of three human
contracts. Proto-backed commands should use `cliapp.RenderProtoList`
or `cliapp.RenderProtoMutation`: human consumers see the report, while
`--json` consumers receive the proto JSON response shape.

| Contract | Used by | Structure |
|---|---|---|
| **Operational** | `status`, `health`, `audit`, `validate`, `doctor` | Status → Triage → Next Steps |
| **Data Retrieval** | `list`, `get`, `view`, `search` | Summary → Results → Retrieval Hints |
| **Mutation** | `create`, `update`, `delete`, `start`, `stop` | Result → What Changed → Next Command |

For commands that aggregate multiple API calls or produce a
non-proto report, use the `RunContext` render helpers directly
(`ctx.RenderList`, `ctx.RenderMutation`, or the operational report
helpers).

## Adding a new command

For a new command, add a manifest-bound RPC command or a documented
manifest exception when no single RPC can own the behavior.

For a command inside an existing domain:

1. If the command needs a new API endpoint, add it first per
   [`api-endpoints.md`](api-endpoints.md#adding-a-new-endpoint).
2. Add the command to `cli/domains/<domain>/register.go`.
3. Implement its handler in `cli/domains/<domain>/handlers.go` or a
   focused sibling file.
4. The handler should:
   - Declare flags and positionals in `cliapp.ArgSchema`; cli-core
     uses the schema for parsing and help output.
   - Implement `RunCtx func(ctx cliapp.RunContext) error`, then read
     values with `ctx.Flag(...)`, `ctx.Positional(...)`, and
     `ctx.JSON()`.
   - Construct generated Connect clients with
     `cliapp.NewConnectHTTPClient(core)` for proto-typed operations.
   - Use `cliapp.UploadFile` only for documented multipart REST
     exceptions.
   - Mark the command with `NeedsAPI: true` so stale-checking,
     token validation, and `--auto-start` preflight all stay
     connected automatically
   - Render proto-backed responses with `cliapp.RenderProtoList` or
     `cliapp.RenderProtoMutation`.
5. Add endpoint metadata in the API handler module and add a matching
   row to `api/cmd/gen-endpoints/cli_commands_seed.json`. Then run
   `make endpoints`; do not edit [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json)
   by hand.
6. Add a row to this document.
7. Add a handler test in
   `cli/domains/<domain>/handlers_test.go` using `clitest.NewTestApp`
   + `clitest.NewAPIServer` + `clitest.CaptureStdout` (see
   [`../internal/TESTING.md`](../internal/TESTING.md)).

## Command structure principles

- **Subcommand groups** (`stt transcribe`, `tts synthesize`) over flat
  verbs. Discoverability via `--help` is the goal.
- **Positionals for required identifiers, flags for optional inputs.**
- **One command per API endpoint.** If you find yourself making two
  endpoint calls, the API is missing a use-case.
- **Error messages must be actionable.** "API unreachable" is bad;
  "API unreachable at http://localhost:15001 — try `--auto-start` or
  `vrooli scenario start audio-tools`" is good.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture
