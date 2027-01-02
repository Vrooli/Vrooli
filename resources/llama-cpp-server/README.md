# llama.cpp Server

This resource owns the local `llama-server` lifecycle, model identity/readiness,
capacity claim, observed process placement, and restart recovery. It builds the
server from an already LM7-staged, clean llama.cpp checkout and publishes a
runtime receipt containing the exact source tree, compiler/CMake versions,
server and quantizer tool paths, SHA-256/byte lengths, and shared capacity/DiskJob receipts. The generic managed
service supervises the resource CLI, which in turn owns and records the
`llama-server` child process incarnation.

`runtime build` emits `tools[]` entries for `llama-server` and
`llama-quantize`, each bound to source repository/commit and the exact build
options string. LM23 must hash the enclosing active-build receipt and the
selected executable before use; no host-PATH tool is an accepted substitute.
The build receipt change has fixture coverage only and has not been exercised
with a real compile pending fresh host/LM7 admission.

The first declared candidate is SenseNova Loop 9B Q4_K_M at the exact
Hugging Face revision and SHA-256 in `model-policy.json`. LM7 stages/downloads
the source under its own admission and acquisition record. The resource imports
only that exact staged file through a disk-admitted command; it never downloads
the model itself. Personal-local model ordering ignores license review state;
the license and source revision remain in the durable model record.

For LM23 derivatives, `models import-pinned-gguf` accepts the planned model ID,
artifact SHA/bytes, source model identity, SHA-pinned rights facts and final
transform receipt. It verifies the receipt's GGUF output digest/bytes, imports
under the same DiskJob (held to the host disk floor), and writes a per-model receipt without
changing the active model pointer or granting role eligibility. LM22's later
held-out evaluation/canary decision remains a separate input to role use.

An inactive derivative can be served for qualification with
`runtime serve-candidate --import-receipt <absolute receipt> --port <loopback port>`;
the command holds separate no-reclaim RAM/CPU claims and supervises its own
CPU-only child. `runtime candidate-identity --candidate-id <id> --json`
re-observes that child and endpoint and emits the candidate-scoped LM23 identity
only when the exact served model and fresh capacity claims still match. These
commands never rewrite the active model pointer or grant role eligibility.
They have only fixture verification; no candidate process has been started.

The initial contract is Linux amd64, CPU-only, one server slot and 4096 context.
The runtime source pin is the current head of official support PR #32588
(`590edd47dfdcbc4e1e3a0bfcfcc36ca32e653d19`); that PR remains draft and full
model parity is unverified. The runtime binary SHA is therefore resolved from
the successful admitted build receipt rather than assumed in advance. The
12 GiB RAM claim is an estimate, not a measurement. Runtime builds and model
imports require fresh host/disk admission. Managed service start and inference
also require granted bounded live scope. No build, import, server start or
inference has been run.
