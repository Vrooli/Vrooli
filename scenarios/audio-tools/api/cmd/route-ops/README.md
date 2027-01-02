# Local route measurements

Run from the Audio Tools API directory. To inspect a staged Whisper model without updating the evidence database, use

```sh
go run ./cmd/route-ops measure --routes whisper-small --record=false
```

With recording enabled (the default), the full requested batch commits together. To isolate an experiment, pass `--db` with a temporary database path. Use the same path and condition with `catalog` to check which routes have cold, warm and peak coverage. The catalog also checks provider health and local artifact presence.
For Whisper, only the supervised worker at the requested local endpoint can
qualify. Its selected artifact name, launch checksum and observed CPU or GPU
placement must match the route and condition. A successful temporary trial
adds profile coverage without making its model live. An unmanaged endpoint
cannot prove this binding through a health response alone.

Omitting `--routes` for measurement or admission uses the required routes in `internal/catalog/register/portability-matrix.json`. This can include Ollama. Cold measurements request unloading a resident Ollama model and verify it has left the running list before timing generation. Use explicit route IDs on shared hosts.

Whisper measurement runs a temporary server on CPU by default. The control plane selects the runtime build, and the resource manifest identifies the model by the catalog artifact name. Use `--whisper-bin` for a custom executable with its own environment or `--whisper-models` for a different staged model directory. The command does not download weights. Cold timing includes startup. Warm timing measures a subsequent inference. Peak timing measures the slower of two concurrent requests. All four responses must pass the bundled diagnostics speech check to record timings. The normalized word error rate ceiling is 0.34, which permits one error on the five-word fixture. This screens for gross failures. Use the dictation corpus for accuracy comparisons.

For a custom clip, pass `--fixture sample.wav --reference transcript.txt` with a UTF-8 transcript. The command reads both once per batch. Phase sources carry hashes of the WAV bytes and normalized reference plus the threshold. Timing a custom clip without a reference requires `--record=false` and reports `smoke_ok: false` for unscored output. The CLI still prints the cold transcript, so keep private experiment output local.

### GPU trials

On a single GPU host with complete NVIDIA process inventory, run

```sh
go run ./cmd/route-ops measure --condition gpu --routes whisper-small,whisper-medium
go run ./cmd/route-ops catalog --condition gpu
```

Each Whisper trial reserves RAM, CPU and GPU capacity before launching its
worker. The GPU estimate includes the catalog weight size plus 1 GiB for
decoder workspace and respects the declared VRAM minimum. The renewable
lease covers the worker through exit. A fresh process sample after the
concurrent requests must show the same PID on the leased device with at
least the file size resident and within the reservation. Missing observations,
ambiguous devices and CPU fallback fail the batch. The GPU byte count is
one allocation sample. It cannot establish peak GPU memory or utilization.
The memory columns retain their process RSS meaning.

GPU profiles use a separate condition and leave CPU profiles intact.
A successful trial does not change the running service or its default model.

### Measurement identity

Cold, warm and peak profiles for each route, platform and condition must
share one run source. A partial refresh with a new source disables that
route until the remaining phases arrive. Prefer batch recording. For manual
`evidence record-profile` calls, supply the same unique `--source RUN_ID`
for all three phases and change it for each run. The old default
`measurement` cannot identify a run and needs remeasurement.

Whisper probes use the production temperature and word splitting options
and request verbose JSON. The CPU worker runs separately from the managed
service. A CPU admission result cannot establish GPU capacity.

Measurement hashes weights after timing to avoid warming the file cache.
Recording requires a single declared file checksum for the route and an
exact match with the measured weights. A mismatch prevents the entire batch
from being saved. Use `--record=false` to examine experimental weights.
Phase sources retain the observed digest and fixture information.
Historical run identifiers remain readable. Catalog evaluation does not
hash installed files.

## Check the running Studio route

From the API directory, run `go run ./cmd/route-ops verify-worker --condition gpu`
or select `cpu` for a CPU worker. The command resolves Studio's local batch
route, checks the supervised artifact, and sends only bundled fixtures to
the running Audio Tools API. It never changes speaker settings.

Speech and silence use the per-request diagnostic option to exclude speaker
matching. Speech must meet the existing smoke threshold and carry the
selected checksum and worker generation. Silence must emit no text. It can
finish before decoding, so an empty silence result alone proves no model
identity. A third request sends the speech clip with ordinary speaker
matching. Rejection of this unrelated voice is reported separately and
cannot count as a recognition pass. A successful check does not establish
recognition of the enrolled speaker or accuracy in noise.

Add `--require-speaker` to require an explicit verification decision without
fallback on the ordinary request. The bundled voice may be rejected. This
checks that verification ran, without assuming the fixture is enrolled.
The placement condition applies to Whisper only.
