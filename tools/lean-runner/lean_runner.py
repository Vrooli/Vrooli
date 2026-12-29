"""The one Lean runner: the pinned toolchain, its version check, a kernel run on fresh proof data, the axiom audit.

Callers (the steward's finance, planning and evidence verifiers; Research Desk's `model_verify.py`) write their own
proof text and receipt. None starts Lean itself. A missing or wrong toolchain is `VerificationUnavailable`; a proof
Lean refuses, a wrong number of audited theorems or an axiom outside the allowed set is `VerificationError`. Neither
is ever reported as verified.
"""
from __future__ import annotations

import hashlib
import json
import stat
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


class Run(tuple):
    """The version and audit pair, with digests of the source modules compiled for this run."""

    def __new__(cls, version, audit, imports):
        result = super().__new__(cls, (version, audit))
        result.imports = imports
        return result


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


def _checker_cache():
    """One replaceable build artifact, outside caller-controlled proof and research directories."""
    if not hasattr(os, "getuid"):
        return None
    directory = Path.home() / ".cache" / "vrooli-lean"
    try:
        directory.parent.mkdir(mode=0o700, exist_ok=True)
        directory.mkdir(mode=0o700, exist_ok=True)
        for folder in (directory.parent, directory):
            info = folder.lstat()
            if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o022:
                return None
        return directory / "Checker.build"
    except OSError:
        return None


def _prepare_checker(directory, lean, version, env, timeout, imports, checker):
    """Build the fixed module once per ordered source closure. Never reuse a snapshot or its audit."""
    cache = _checker_cache()
    if cache is None:
        return False
    binary = Path(shutil.which(lean) or lean).resolve()
    try:
        executable = sha(binary.read_bytes())
    except OSError:
        return False
    identity = [version, str(binary), executable, list(imports.items()), sha(checker)]
    key = sha(json.dumps(identity).encode()).encode()
    module = directory / "Checker.olean"
    try:
        info = cache.lstat()
        if stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid() and not info.st_mode & 0o022:
            data = cache.read_bytes()
            payload = data[128:]
            if payload and data[:64] == key and data[64:128] == sha(key + payload).encode():
                module.write_bytes(payload)
                return True
    except OSError:
        pass
    (directory / "Checker.lean").write_bytes(checker)
    compiled = subprocess.run([lean, "-o", module.name, "Checker.lean"], cwd=directory, env=env,
                              capture_output=True, text=True, timeout=timeout)
    if compiled.returncode:
        raise VerificationError("Lean refused the checker module",
                                diagnostics=(compiled.stdout + compiled.stderr).strip()[-TAIL:])
    payload = module.read_bytes()
    try:
        with tempfile.TemporaryDirectory(dir=cache.parent) as stage:
            build = Path(stage) / cache.name
            build.write_bytes(key + sha(key + payload).encode() + payload)
            build.chmod(0o600)
            os.replace(build, cache)
    except OSError:
        pass  # A read-only cache still permits fresh verification.
    return True


def run(proof, audited, axioms=CLASSICAL, *, refused, timeout=30, retries=1, failing=None, proof_output=None,
        imports=(), checker=None):
    """Have the kernel check `proof` (bytes) and audit its `audited` `#print axioms` lines against `axioms`.

    Returns `(lean version, axiom audit lines)`. A run that outlasts `timeout` seconds is tried again up to `retries`
    times, since host contention can outlast the first. On refusal the error starts with `refused`, then the rows
    `failing(stdout)` returns (they explain; Lean's exit status and the audit decide), then any axiom outside
    `axioms`, and carries the end of Lean's output. The proof is saved to `proof_output` only once it passes.
    An optional trusted checker prefix can be compiled as a reusable module. The suffix must contain every
    observation, decision and audit. Supplying proof_output always runs the complete standalone source.
    Compile the supplied local `.lean` imports in dependency order and expose their source digests on `result.imports`."""
    lean = toolchain()
    digests = {}
    try:
        version = subprocess.run([lean, "--version"], capture_output=True, text=True, timeout=VERSION_TIMEOUT,
                                 check=True).stdout.strip()
        if f"(version {VERSION}," not in version:
            raise VerificationUnavailable(f"Expected Lean {VERSION}, got {version}")
        with tempfile.TemporaryDirectory(prefix="lean-runner-") as tmp:
            path = Path(tmp) / "Snapshot.lean"
            env = {**os.environ, "LEAN_PATH": tmp}
            for source in map(Path, imports):
                if source.suffix != ".lean" or source.name == path.name or source.name in digests:
                    raise VerificationError(f"Invalid Lean import name: {source.name}")
                payload = source.read_bytes()
                (Path(tmp) / source.name).write_bytes(payload)
                compiled = subprocess.run([lean, "-o", source.with_suffix(".olean").name, source.name],
                                          cwd=tmp, env=env, capture_output=True, text=True, timeout=timeout)
                if compiled.returncode:
                    raise VerificationError(f"{refused}; could not compile {source.name}",
                                            diagnostics=(compiled.stdout + compiled.stderr).strip()[-TAIL:])
                digests[source.name] = sha(payload)
            snapshot = proof
            if checker is not None:
                if not checker or not proof.startswith(checker) or "Checker.lean" in digests:
                    raise VerificationError("Expected a fixed Lean checker prefix")
                if proof_output is None and _prepare_checker(path.parent, lean, version, env, timeout, digests, checker):
                    snapshot = b"import Checker\n" + proof[len(checker):]
            path.write_bytes(snapshot)
            for attempt in range(retries + 1):
                try:
                    result = subprocess.run([lean, str(path)], cwd=tmp, env=env if digests or checker is not None else None,
                                            capture_output=True, text=True, timeout=timeout)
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
    return Run(version, audit, digests)
