# Frozen F9 replay evaluators

Workspace Sandbox accepts frozen evaluator bundles through the private replay-test owner
operation. The entrypoint extension selects one owner-controlled execution path:

- `.cjs`, `.js`, and `.ts` run through the pinned owner Node/esbuild harness.
- `.py` runs through the pinned, read-only Python interpreter selected by Workspace Sandbox.

The caller cannot choose an executable or arguments. Both paths run in the protected,
network-denied process sandbox against only the sealed checkout. The Python path receives
the checkout root as its sole script argument. Python evaluators report qualification with
one final line of the form `RESULT passed/total qualification assertions passed`; a complete
all-pass result with exit code zero is green, and a nonzero result with at least one failed
assertion is red. Missing, malformed, duplicate, or inconsistent summaries are
infrastructure failures. This prevents syntax or interpreter failures from counting as an
expected preimage failure.

The content digest of the selected interpreter is included in the execution fingerprint
used by the immutable replay result. Python is optional for Node-only installations; a
Python bundle is refused when the owner cannot resolve and pin the interpreter.
