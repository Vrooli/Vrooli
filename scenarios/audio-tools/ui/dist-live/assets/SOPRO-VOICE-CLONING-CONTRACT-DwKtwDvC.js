const e=`# Sopro voice-cloning implementation contract

Status: Audio Tools has an isolated authorization and execution boundary and
a privately staged Voices-page audition.
The Sopro provider remains planned and its model remains a non-runnable
product candidate. This contract does not authorize downloading weights,
starting a deployed runtime, or exposing a product operation.

## Current evidence

The Audio Tools model seed pins \`samuel-vitorino/sopro-v2-turbo\` at revision
\`c12d0dc7c4a33b3cb6ea3d11ceb70bc60c7c6312\`. That snapshot is recorded as
120M parameters, Apache-2.0, four languages, and approximately 952 MB across
its full repository contents. The pinned model card says current artifacts
require \`sopro>=2.2.0\` (or the browser package \`@soprotts/onnx-web>=0.3.0\`),
and describes CPU inference and 5–20 second reference audio. These upstream
claims do not measure Audio Tools peak memory, latency, or output quality.
An isolated Linux CPU canary using \`sopro==2.2.0\`, PyTorch and TorchAudio
\`2.11.0+cpu\`, and two generated formant voices rendered all six held-out
English samples in both FP32 and autoregressive int8. FP32 prepared the
references and stream state in 567–584 ms and produced its first warm
non-silent chunk in 709–872 ms, with 1,305 MiB peak RSS. The int8
autoregressive stage reduced peak RSS to 1,169 MiB and took 1,115–1,187 ms
to first warm output. The same synthetic voice was closer by independent
MFCC distance for all six examples in each composition. Listener evaluation,
multilingual quality, and a transitive redistribution audit remain open.
The browser implementation remains outside this runtime contract.

Upstream references:

- [Pinned Sopro V2 Turbo model card](https://huggingface.co/samuel-vitorino/sopro-v2-turbo/tree/c12d0dc7c4a33b3cb6ea3d11ceb70bc60c7c6312)
- [Sopro runtime source](https://github.com/samuel-vitorino/sopro)

## Required operation boundary

Cloning must be a separately named, explicit operation such as
\`tts/voice-clone\`. Ordinary TTS requests must never infer cloning from a
provider, voice id, model id, or supplied audio field. The route must reject
unknown, planned, or unqualified provider/model pairs and must not appear in
provider actions or model resolution until the owning gates have passed.

The caller must submit an explicit clone intent and a fresh, human-authorized
consent receipt. Consent authority must validate the authenticated owner,
provider and operation purpose, and the exact reference source (a stable
source identifier plus a cryptographic digest of the received audio). The
receipt must be revocable and checked immediately before inference and again
before generated audio is returned. Missing authority, invalid or expired
receipts, revocation, or authority errors fail closed. Audio Tools must not
turn a receipt into a reusable local grant.

## Implemented internal boundary

The [voice-clone service](../../api/internal/voiceclone/service.go) handles one
explicit local audition for the declared Sopro model. The two-minute approval
is a separate decision by a verified, independent human over a stable source
ID and the SHA-256 of canonical PCM16 bytes. Approval is single-use. It is
checked immediately before inference and again before audio release.
Revocation cancels the worker and prevents egress if it wins the egress
decision. Expiry, retry, cancellation, inference failure and shutdown do not
create a reusable grant.

The reference is an owned 24 kHz, mono PCM16LE slice. No reference, derived
speaker state, bearer receipt or clone output goes through ordinary TTS
persistence or logging. The internal boundary clears its input and
discarded output, limits itself to one in-flight request and calls an injected
bounded engine. The Linux integration test uses a network-denied short-lived
Sopro process and generated speech. A production ingress still needs verified
source ownership and explicit self-voice consent presentation for the exact
source, bounded transport decoding, and a managed qualified engine before
exposure. Account authentication alone cannot establish who appears in a
recording.

The internal service also has a separate project-synthetic authority path for
an explicitly owner-allowlisted fictional character source. It binds the
project ID, character ID, source ID, provider/model and exact PCM digest; an
independently authenticated project maintainer separately approves one local
attempt. It does not claim that maintainer is the speaker. The self-voice
approval method rejects this purpose, and the project path has no default
grants, HTTP ingress, persistent reference store or reusable receipt. The
composition that supplies a grant must establish the source's Audio Tools
generation provenance and project authority before configuring it. This is an
internal boundary seam only; AV11 has not wired a production operation or
used it for model inference.

## Privately staged Voices audition

The \`audio_lab\` build accepts an explicitly injected audition service. Default
lab and product composition omit this route. On a configured stage, the
Voices page shows it only after the API verifies an independent human session.
The browser previews a user-selected canonical WAV. A separate self-voice
approval action sends that exact file to the local API, which mints an opaque
source ID tied to the session's verified principal and the canonical bytes.
Synthesis presents the same file and its one-use approval. The revoke-and-clear action withdraws the approval and clears playback. The file and returned audio stay in
browser memory, and private transport responses prohibit caching.

The staged browser exercised a real CPU Sopro process on synthetic speech.
Authentication and source ownership bind the submitter's session to the
accepted bytes. A speaker's identity and their right to authorize particular
media remain questions for a production source and consent owner.

## Reference-audio lifecycle and limits

- Accept only bounded decoded audio in the model's declared 5–20 second
  window. Cap encoded bytes, decoded samples, text length, synthesis duration,
  and wall-clock time independently. Reject before model work when any limit
  is exceeded.
- Keep the reference only in request-scoped memory or an isolated private
  temporary location with a strict quota and deadline. If a file is required,
  create it with restrictive permissions and remove it on success, refusal,
  timeout, cancellation, panic, and process shutdown. Cleanup failure must
  fail the operation and raise a non-sensitive operational signal.
- Do not persist reference audio, derived speaker embeddings, consent receipts,
  or generated clone artifacts in application databases, TTS caches, browser
  storage, crash dumps, traces, or logs. Redact request bodies and filenames.
  Do not include audio hashes in ordinary logs; the hash exists only for the
  consent-authority binding and short-lived operation audit record.
- Use an on-demand CPU-capable resource with one inference slot initially,
  explicit RAM/CPU ceilings, bounded startup/shutdown, and no auto-start on
  ordinary Audio Tools traffic. A request must not trigger an unbounded model
  download. Pin every runtime and model artifact by immutable version and
  digest, and publish the complete dependency license inventory before
  packaging.

## Qualification and promotion gates

Before an adapter or resource is wired into production catalogs, produce
reviewable receipts for: source-bound authorization and revocation; refusal
paths; deletion after success and all failure modes; no audio in logs/cache;
concurrency, byte, duration, time, CPU and peak-RAM limits; clean shutdown;
dependency and artifact licensing; and held-out multilingual intelligibility,
speaker similarity, latency and output-safety quality. Test on the target
host, report hardware/software details, and compare resource use with the
existing small ordinary-TTS route. Upstream benchmark claims are not substitutes
for these measurements.

Until those receipts are accepted, keep \`sopro-tts\` planned and its model
\`candidate\`, with no adapter, engine, runnable artifact, selectable route,
default role, or ordinary-TTS fallback. Keep every other voice-cloning
provider under the same boundary. No model/provider promotion is implied by
this contract.
`;export{e as default};
