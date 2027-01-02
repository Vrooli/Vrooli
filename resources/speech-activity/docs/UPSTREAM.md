# Upstream model and license evidence

- Repository: <https://github.com/snakers4/silero-vad>
- Immutable revision: `5cd7945676eb32225748052e2e6a0580e4686a08` (tag v6.2.3)
- Model: `src/silero_vad/data/silero_vad.onnx`
- Model SHA-256: `1a153a22f4509e292a94e67d6f9b85e8deb25b4988682b7e174c65279d8788e3`
- Model size: 2,327,524 bytes, from the GitHub Contents API at the pinned revision.
- Model license: MIT, confirmed by maintainer snakers4 in
  [Discussion #817](https://github.com/snakers4/silero-vad/discussions/817)
  on 2026-10-25 for this exact revision and digest. This confirmation resolves
  conflicting badge alt text in the upstream project.
- License text: [LICENSE at the pinned revision](https://github.com/snakers4/silero-vad/blob/5cd7945676eb32225748052e2e6a0580e4686a08/LICENSE)
- A copy of the upstream license is retained at [`licenses/SILERO-MIT.txt`](licenses/SILERO-MIT.txt).
- ONNX Runtime: `onnxruntime==1.22.0`, CPU wheel only, resolved through the
  Scenario Dependency Analyzer into the resource's hash-pinned wheel lock.
  The Python runtime is checksum-pinned in `resource.json`.

The official wrapper contract at this revision takes one 512-sample
float32 frame at 16 kHz, adds 64 samples of retained context, uses a recurrent
state shaped `[2, 1, 128]`, and returns a speech probability plus the next
state. This implementation follows that interface directly and does not
import PyTorch or the upstream Python package.

Model license/provenance does not imply speech-quality qualification. The
resource only exposes speech-likelihood scores; downstream decisions about
silence hysteresis, segmentation and speaker attribution remain with the
consumer.
