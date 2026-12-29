# Lean runner

The one place Lean is run for proofs the repo and the portfolio steward certify: the toolchain pin (Lean 4.33.1), its version check, a kernel run in a temporary folder, and the axiom audit. Callers write their own proof text and receipt; none starts Lean itself. Today these are the steward's finance, planning and evidence verifiers (through `steward_runtime/repo_tools.py`) and Research Desk's `model_verify.py`.

```python
import lean_runner
version, audit = lean_runner.run(proof_bytes, audited, axioms, refused="Lean refused the certificate",
                                 timeout=30, retries=1, failing=None, proof_output=None)
```

- `audited` is the number of `#print axioms` lines the proof must produce; `axioms` the allowed set (default `CLASSICAL`: `propext`, `Classical.choice`, `Quot.sound`).
- A run that outlasts `timeout` seconds is tried again `retries` times, since host contention can outlast the first.
- `failing(stdout)` may name the rows Lean's own diagnostics call failing. They explain a refusal; Lean's exit status, the audit count and the axiom set decide it.
- `proof_output` receives the proof bytes only once they pass.
- `imports` accepts local Lean sources in dependency order. The runner compiles a copy of each before checking the proof and exposes the source digests as `result.imports`.
- No toolchain, a wrong version or a run that cannot finish is `VerificationUnavailable`. A proof Lean refuses, a wrong audit count or an axiom outside the allowed set is `VerificationError` (`reason`, `failing`, `diagnostics`; `str(error)` is the reason, then the end of Lean's output). `VerificationUnavailable` is a `VerificationError`; neither is ever a verified result.

### Reusing a fixed checker

Research Desk passes `checker=` with an exact prefix of the standalone proof.
This prefix must be a trusted, self-contained Lean module. Keep the witness,
decision and all audit commands in the suffix. For normal checks the runner
compiles the prefix as `Checker.lean` and imports it into the fresh snapshot.
It still compiles the supplied local imports from source every time.
Passing `proof_output` checks the complete standalone source directly.

The single build file at `~/.cache/vrooli-lean/Checker.build` belongs to the
same local trust boundary as the user-installed compiler. It contains a build
key, payload digest and compiled module. The key covers the reported compiler
version and executable identity, ordered import names and source digests, and
exact checker bytes. Atomic replacement lets concurrent readers use complete
builds. A damaged build is rebuilt. Unsafe directory ownership or permissions
disable reuse. The digest catches corruption and cannot authenticate a writer
with the same account. No verdicts, observations or witness bytes are cached.

The binary is `$VROOLI_LEAN` when set (a path to the pinned version), else `~/.elan/toolchains/leanprover--lean4---v4.33.1/bin/lean`, else `lean` on the path. A binary of another version is unavailable.

```sh
python3 -m unittest discover -s tools/lean-runner
```

The tests use fake toolchains for unavailable, wrong-version, timeout, bad-audit and stray-axiom runs, and run the pinned toolchain once when it is installed.
