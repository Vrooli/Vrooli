# Speaker Verification Resource

Managed SpeechBrain ECAPA-TDNN speaker-embedding runtime for local speaker
enrollment and verification workflows.

## Intent

- Resource ID: `speaker-verification`
- Category: `ai`
- Driver: `managed-service`
- Portability tier: `native Linux amd64` (CPU and CUDA targets)

## Model

- Model: `speechbrain/spkrec-ecapa-voxceleb` (ECAPA-TDNN)
- Revision: `0f99f2d0ebe89ac095bcc5903c4dd8f72b367286` (pinned)
- Embedding dimension: **192**
- Input sample rate: **16000 Hz** mono
- Verification: cosine similarity vs a caller-supplied threshold
- Reported EER: 0.8% on VoxCeleb1-test (cleaned)
- CUDA inference requires admitted capacity. The [CPU placement](docs/OPERATIONS.md#gpu-vs-cpu) explicitly disables CUDA discovery.

Target-speaker extraction uses `speechbrain/sepformer-wsj02mix` revision
`3a2826343a10e2d2e8a75f79aeab5ff3a2473531`. Both immutable revisions are
declared in `resource.json`; model startup cannot silently advance with upstream
`main`.

## Use Cases

- Enroll a speaker once, then gate downstream actions on "is this the same
  voice?" (cosine similarity against the enrolled voiceprint).
- Pair with `whisper` to attribute or gate transcription by speaker identity.
- Provide a reusable speaker-recognition service for voice scenarios such as
  `audio-tools`.

## Architecture

This resource follows the native `managed-service` structure.

- `resource.json` is the declarative authority for lifecycle, native artifact
  acquisition, ports, exports, health, storage, and freshness metadata.
- `server/` holds the FastAPI contract and VAD implementation. The native
  artifact composes these sources with the checksum-pinned CPython runtime and
  the lock-bound CUDA wheel set.
- `requirements.lock` and `requirements-gpu.lock` are generated, hash-pinned
  Python inputs. The managed Linux amd64 artifact uses `requirements-gpu.lock`;
  no container image supplies the runtime.
- `cli/` is the thin binary entrypoint and delegated command wiring surface.
- `cli/internal/` is the home for Speaker Verification-specific Go logic when the
  manifest and shared control plane are not enough.

Internal package boundaries:

- `cli/internal/topology`: service dependency and readiness semantics
- `cli/internal/runtime`: runtime shaping helpers
- `cli/internal/health`: readiness helpers
- `cli/internal/env`: environment export helpers

## Usage

```bash
# Install the native artifact and start it
vrooli resource install speaker-verification

# Check status through the shared control plane
resource-speaker-verification status
```

Default endpoint:

- API: `http://localhost:11452`

Exported environment variable for consumers:

- `SPEAKER_VERIFICATION_URL` (e.g. `http://localhost:11452`) — audio-tools reads
  this to resolve the service.

## API

See [docs/API.md](docs/API.md) for the full endpoint contract (`/ready`,
`/v1/info`, `/v1/profiles` (enroll/list/detail/clips), `/v1/verify`,
`/v1/extract`, `DELETE /v1/profiles/{id}` and `DELETE /v1/profiles/{id}/clips/{clip_id}`)
and [docs/USAGE_EXAMPLES.md](docs/USAGE_EXAMPLES.md) for worked examples.

> A profile is **one identity holding N labeled enrollment clips** (different
> devices / speaking styles). Enroll *appends* a clip and recomputes the L2
> centroid; verify scores the test clip against the centroid and each clip and
> returns the best (hybrid aggregation). Both enroll and verify embed only the
> **voiced** span (Silero VAD by default) and enforce a minimum voiced duration —
> verify returns `sufficient:false` rather than a fabricated score below it.

> Target-speaker **extraction** (`/v1/extract`) is **implemented**: it isolates
> the enrolled speaker from a mixture via SepFormer source separation + ECAPA
> target-selection against the profile centroid, returning cleaned 16 kHz mono
> s16le PCM. See [docs/extraction.md](docs/extraction.md).

## Managed acquisition bounds

The managed artifact supports Linux amd64 with CPython 3.12.14. Its runtime
archive is pinned to the Python-build-standalone release asset and has an exact
109,169,709-byte download ceiling, 349,862,406 expanded-byte ceiling and 4,533
entry ceiling. The exact `requirements-gpu.lock` closure has 81 immutable wheel
URLs: PyTorch and torchaudio come from the official cu126 wheel index, and the
remaining wheels come from PyPI. Each URL's SHA-256 is a hash pinned to that
package and version in the lock. Catalog byte and entry ceilings were measured
from bounded ZIP central-directory ranges: 3,486,431,487 compressed bytes,
6,162,025,710 expanded bytes and 20,934 entries across all wheels. Acquisition
downloads only the cataloged wheels; it does not resolve packages through a
mutable index.

The composition is `module_only`: scripts are omitted, and the sole wheel
`.data` file outside Python module paths is SymPy's optional
`share/man/man1/isympy.1` manual. Other unsupported `.data` sections and archive
links fail closed. The two local Python source files have single-file byte
ceilings in `resource.json`. Regenerate and review the exact platform catalog
and per-wheel bounds whenever `requirements-gpu.lock` changes. CPU-only and
non-Linux artifacts are not covered by this catalog.

## Notes

- Keep `cli/main.go` thin. Do not treat it as the implementation surface.
- The HTTP contract in `server/server.py` is consumed byte-for-byte by
  audio-tools; do not let endpoint paths, multipart field names, or response
  JSON keys drift. See [docs/internal/SEAMS.md](docs/internal/SEAMS.md).
- Keep runtime state (enrolled profiles, model cache) in the declared resource
  data directory rather than repo-local mutable directories.
- Use [docs/OPERATIONS.md](docs/OPERATIONS.md) as the architecture boundary for
  future migrations.
## Maturity

M4 (2026-08-05): lifecycle, health, platform gates, and Go CLI test evidence are covered by the fleet contract.
