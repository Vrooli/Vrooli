# Portability and Coordination Scope

This document records the deliberate boundary of the current qualification. It
is a decision, not a wish list: anything outside the qualified matrix is
declared but unproven, and the operator should treat it as such.

## Qualified platform

| Dimension | Qualified now | Declared, not qualified |
|---|---|---|
| OS / arch | Linux/amd64 | macOS (arm64), Windows (amd64/WSL) |
| Accelerator | CUDA on an RTX 4070 Ti SUPER (16 GB) | Apple Metal, CPU-only training/serving |
| Engine toolchain | Pinned Python venv + CUDA torch; `llama.cpp` converter | Metal/CPU builds of the same engines |
| Serving | Ollama (adapter-derived and merged), OpenAI-compatible chat | llama.cpp server on non-Linux hosts |

The measured evidence in `QUALIFICATION.md` was produced on Linux/amd64 with
CUDA. A claim of macOS, Windows, or CPU support requires the same recipe, base,
dataset, and held-out suite to be run and recorded on that host. Until then the
recipe catalog may list the platform, but the readiness report must not claim it
as qualified.

### Why the boundary is where it is

- The trainer pins a CUDA torch build and uses bitsandbytes for QLoRA; both have
  separate Metal/CPU paths that were not exercised.
- The GGUF converter is built from a pinned `llama.cpp` revision; only the
  Linux build was compiled and run.
- Serving proof is Ollama on this host. The same adapter projection may work on
  another host, but it has not been measured there.
- Portable path declarations use `$USER_DATA_DIR`, `$USER_CACHE_DIR`,
  `$USER_STATE_DIR`, and `$USER_CONFIG_DIR`, so the *layout* is portable even
  where the *engine* is not yet qualified.

### Revisit triggers

Qualify a new platform when any of these is true:

- an operator needs the transformation plane on that host for real work;
- a promoted role must be served there;
- a portability defect blocks an otherwise supported scenario.

The qualification run is the same shape as the Linux run: acquire the pinned
base, build or provision the pinned toolchain, train or convert, evaluate on the
held-out suite, and record the platform in the receipt.

## Coordination scope

The worker transport is intentionally a **single-owner coordinator with a
replayable outbox**, not a consensus system.

What is supported:

- authenticated worker registration with a TTL;
- capability scheduling (labels, GPU floor, platform, runtime-bundle digest,
  optional pinned worker, least-loaded match);
- remote claim, execute, upload by digest, and collect;
- a durable worker-side outbox so a coordinator outage does not lose a completed
  result; the worker replays on the next join and never persists the bearer
  token;
- operator-declared concurrency slots per worker; a slot is a scheduling promise,
  and local capacity admission still decides whether a job can start.

What is **not** supported:

- multi-writer coordinator failover or leader election;
- a consensus ledger across coordinators;
- exactly-once execution across a coordinator split-brain;
- cross-coordinator artifact replication beyond the content-addressed transfer
  store.

### Why this is the current boundary

The transformation plane's durable authority is the plan/job/result ledger on
one coordinator. Adding consensus would change the failure model, the credential
model, and the operator surface. It is not required for the current use: one
operator, a small set of workers, and replayable results.

### Revisit triggers

Move to a replicated coordinator when any of these is true:

- more than one writer must accept jobs for the same ledger;
- a coordinator outage must not pause new admissions;
- an operator requires automatic failover with a bounded recovery objective.

Until then, a coordinator outage pauses admission; completed remote work is
retained in the outbox and replayed, and the operator can restart the
coordinator without losing the ledger.

## Related documents

- `QUALIFICATION.md` — measured evidence and the exact host/engine used.
- `ARCHITECTURE.md` — worker placement, runtime bundles, and the single-owner
  ledger statement.
- `STORAGE.md` — portable path classes and the storage-root contract.
