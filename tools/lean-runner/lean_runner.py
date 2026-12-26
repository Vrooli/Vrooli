"""The one Lean runner: the pinned toolchain, its version check, a kernel run on exact proof text, the axiom audit.

Callers (the steward's finance, planning and evidence verifiers; Research Desk's `model_verify.py`) write their own
proof text and receipt. None starts Lean itself. A missing or wrong toolchain is `VerificationUnavailable`; a proof
Lean refuses, a wrong number of audited theorems or an axiom outside the allowed set is `VerificationError`. Neither
is ever reported as verified.
"""
from __future__ import annotations

import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

TOOLCHAIN = "leanprover--lean4---v4.33.1"
VERSION = "4.33.1"
ENV = "VROOLI_LEAN"  # the one override: a path to a Lean binary of the pinned version
CLASSICAL = frozenset({"propext", "Classical.choice", "Quot.sound"})
TAIL = 1500  # characters of Lean's output kept on a refusal
VERSION_TIMEOUT = 20


class VerificationError(ValueError):
    """A payload or certificate fails its verifier's contract, or Lean refused its witness.

    `reason` is the short message; `failing` the rows Lean's own diagnostics named; `diagnostics` the end of Lean's
    output. `str(error)` is the reason followed by the diagnostics."""

    def __init__(self, reason, *, failing=(), diagnostics=""):
        super().__init__(reason + ("\n" + diagnostics if diagnostics else ""))
        self.reason, self.failing, self.diagnostics = reason, list(failing), diagnostics


class VerificationUnavailable(VerificationError):
    """The pinned Lean checker could not run."""


def sha(data):
    return hashlib.sha256(data).hexdigest()


def toolchain():
    """The Lean binary to run: `$VROOLI_LEAN`, else the pinned elan toolchain, else `lean` on the path."""
    pinned = Path.home() / ".elan" / "toolchains" / TOOLCHAIN / "bin" / "lean"
    path = os.environ.get(ENV) or (str(pinned) if pinned.is_file() else shutil.which("lean"))
    if not path:
        raise VerificationUnavailable(f"Lean {VERSION} is unavailable")
    return path


def run(proof, audited, axioms=CLASSICAL, *, refused, timeout=30, retries=1, failing=None, proof_output=None):
    """Have the kernel check `proof` (bytes) and audit its `audited` `#print axioms` lines against `axioms`.

    Returns `(lean version, axiom audit lines)`. A run that outlasts `timeout` seconds is tried again up to `retries`
    times, since host contention can outlast the first. On refusal the error starts with `refused`, then the rows
    `failing(stdout)` returns (they explain; Lean's exit status and the audit decide), then any axiom outside
    `axioms`, and carries the end of Lean's output. The proof is saved to `proof_output` only once it passes."""
    lean = toolchain()
    try:
        version = subprocess.run([lean, "--version"], capture_output=True, text=True, timeout=VERSION_TIMEOUT,
                                 check=True).stdout.strip()
        if f"(version {VERSION}," not in version:
            raise VerificationUnavailable(f"Expected Lean {VERSION}, got {version}")
        with tempfile.TemporaryDirectory(prefix="lean-runner-") as tmp:
            path = Path(tmp) / "Snapshot.lean"
            path.write_bytes(proof)
            for attempt in range(retries + 1):
                try:
                    result = subprocess.run([lean, str(path)], cwd=tmp, capture_output=True, text=True, timeout=timeout)
                    break
                except subprocess.TimeoutExpired:
                    if attempt == retries:
                        raise
    except (OSError, subprocess.SubprocessError) as exc:
        raise VerificationUnavailable(f"Lean execution failed ({exc})") from exc
    audit = [line for line in result.stdout.splitlines()
             if "depends on axioms" in line or line.endswith("does not depend on any axioms")]
    used = {name.strip() for line in audit if "[" in line for name in line.split("[", 1)[1].rstrip("]").split(",")}
    stray = sorted(used - set(axioms))
    if result.returncode or len(audit) != audited or stray:
        rows = failing(result.stdout) if failing else []
        raise VerificationError(refused + (f"; failing rows: {'; '.join(rows)}" if rows else "")
                                + (f"; axioms outside the allowed set: {stray}" if stray else ""),
                                failing=rows, diagnostics=(result.stdout + result.stderr).strip()[-TAIL:])
    if proof_output is not None:
        Path(proof_output).write_bytes(proof)
    return version, audit
