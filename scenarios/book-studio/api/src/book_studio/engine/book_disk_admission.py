"""Fail-closed client for the host capacity disk-job CLI.

The CLI owns the durable ledger and its lease capability. This module keeps the
book process identity explicit, renews admission while Chromium runs, and leaves
the shared ledger receipt as the authoritative completion record.
"""
from __future__ import annotations

from dataclasses import dataclass
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import uuid

BOOK_OUTPUT_PEAK_BYTES = 512 * 1024 * 1024
# Kept for compatibility with older callers; the shared ledger owns the host
# disk_floor policy, so book jobs name no private floor.
BOOK_DISK_FLOOR_BYTES = 0
HEARTBEAT_SECONDS = 60
BOOK_PLANNING_CEILING_BYTES = 25_000_000_000
READ_PATH_TRACKING_BYTES = 1
TEMP_CONTROL_PEAK_BYTES = 128 * 1024 * 1024
COMPLETION_RECEIPT_NAME = "disk-admission-completion.json"
COMPLETION_RECEIPT_PREALLOCATED_BYTES = 64 * 1024


class AdmissionError(RuntimeError):
    """Raised when shared host disk admission is unavailable or denied."""


def prepare_completion_receipt(package_dir: Path, lease_id: str | None) -> Path:
    """Allocate the final receipt sidecar before publication and disk reconciliation."""
    if not lease_id:
        raise AdmissionError("cannot prepare completion receipt without the admitted lease id")
    target = package_dir / COMPLETION_RECEIPT_NAME
    pending = json.dumps({"status": "completion_pending", "lease_id": lease_id}, sort_keys=True).encode("utf-8")
    if len(pending) > COMPLETION_RECEIPT_PREALLOCATED_BYTES:
        raise AdmissionError("completion placeholder exceeds its reserved size")
    with target.open("xb") as stream:
        stream.write(pending)
        stream.write(b" " * (COMPLETION_RECEIPT_PREALLOCATED_BYTES - len(pending)))
        stream.flush()
        os.fsync(stream.fileno())
    return target


def retain_completion_receipt(package_dir: Path, receipt: dict) -> dict:
    """Fill the preallocated receipt in place, or point to the durable ledger fallback."""
    if not isinstance(receipt, dict) or not receipt:
        raise AdmissionError("capacity completion returned no canonical receipt")
    lease_id = receipt.get("id") or receipt.get("lease_id")
    target = package_dir / COMPLETION_RECEIPT_NAME
    try:
        encoded = (json.dumps(receipt, indent=2, sort_keys=True) + "\n").encode("utf-8")
        with target.open("r+b") as stream:
            if stream.seek(0, os.SEEK_END) != COMPLETION_RECEIPT_PREALLOCATED_BYTES:
                raise OSError("preallocated completion receipt has an unexpected size")
            if len(encoded) > COMPLETION_RECEIPT_PREALLOCATED_BYTES:
                raise OSError("canonical completion receipt exceeds its preallocated size")
            stream.seek(0)
            stream.write(encoded)
            stream.write(b" " * (COMPLETION_RECEIPT_PREALLOCATED_BYTES - len(encoded)))
            stream.flush()
            os.fsync(stream.fileno())
        return {"status": "retained", "path": str(target), "lease_id": lease_id}
    except OSError as exc:
        # `disk-complete` has committed the canonical receipt to the shared
        # capacity ledger. The preallocated file still identifies its lease;
        # keep success explicit and return the full receipt in caller output.
        return {
            "status": "ledger_only",
            "path": None,
            "lease_id": lease_id,
            "error": f"preallocated package receipt could not be finalized after completed lease: {exc}",
            "pending_path": str(target),
        }


def completion_result(package_dir: Path, receipt: dict) -> dict:
    """Build the success payload without discarding the canonical ledger receipt."""
    delivery = retain_completion_receipt(package_dir, receipt)
    return {
        "package": str(package_dir),
        "disk_admission_completion": receipt,
        "disk_admission_receipt_delivery": delivery,
    }


def process_start_token(pid: int | None = None) -> str:
    """Return Linux /proc start time, preventing PID reuse from reviving a lease."""
    pid = pid or os.getpid()
    stat = Path(f"/proc/{pid}/stat").read_text(encoding="ascii")
    fields_after_comm = stat[stat.rfind(")") + 2 :].split()
    # proc field 22 is starttime; the remainder starts at field 3.
    if len(fields_after_comm) <= 19:
        raise AdmissionError("cannot establish caller process identity for disk admission")
    return fields_after_comm[19]


def _receipt(stdout: str) -> dict:
    try:
        value = json.loads(stdout)
    except json.JSONDecodeError as exc:
        raise AdmissionError(f"capacity CLI returned invalid JSON: {exc}") from exc
    if isinstance(value, dict) and isinstance(value.get("receipt"), dict):
        return value["receipt"]
    if not isinstance(value, dict):
        raise AdmissionError("capacity CLI returned no receipt object")
    return value


@dataclass(frozen=True)
class DiskPath:
    path: Path
    role: str
    peak_bytes: int


class DiskJobLease:
    """CLI-backed capability file and heartbeat for one admitted book job."""

    def __init__(self, cli: str, control_dir: Path, lease_file: Path, receipt: dict):
        self.cli = cli
        self.control_dir = control_dir
        self.lease_file = lease_file
        self.initial_receipt = receipt
        self._stop = threading.Event()
        self._failure: BaseException | None = None
        self._thread: threading.Thread | None = None
        self._closed = False

    def _run(self, args: list[str]) -> dict:
        result = subprocess.run([self.cli, "capacity", *args, "--json"], check=False, capture_output=True, text=True)
        if result.returncode:
            raise AdmissionError((result.stderr or result.stdout).strip() or f"capacity CLI failed ({result.returncode})")
        return _receipt(result.stdout)

    def start_heartbeat(self) -> None:
        def beat() -> None:
            while not self._stop.wait(HEARTBEAT_SECONDS):
                try:
                    self._run(["disk-heartbeat", "--lease-file", str(self.lease_file)])
                except BaseException as exc:  # propagate failure to the owning operation
                    self._failure = exc
                    self._stop.set()
        self._thread = threading.Thread(target=beat, name="book-disk-heartbeat", daemon=True)
        self._thread.start()

    def check(self) -> None:
        if self._failure:
            raise AdmissionError(f"disk lease heartbeat failed; stopping book production: {self._failure}")

    def extend(self, paths: list[DiskPath]) -> dict:
        self.check()
        path_file = self.control_dir / "extension.json"
        with path_file.open("w", encoding="utf-8") as stream:
            json.dump([{"path": str(p.path), "role": p.role, "peak_bytes": p.peak_bytes} for p in paths], stream)
        try:
            return self._run(["disk-extend", "--lease-file", str(self.lease_file), "--paths-file", str(path_file)])
        finally:
            path_file.unlink(missing_ok=True)

    def complete(self) -> dict:
        self.check()
        receipt = self._run(["disk-complete", "--lease-file", str(self.lease_file), "--cleanup-verified"])
        self._closed = True
        return receipt

    def close(self) -> None:
        self._stop.set()
        if self._thread:
            self._thread.join(timeout=HEARTBEAT_SECONDS + 2)
        # A failed job intentionally retains its active lease for owner recovery;
        # only a successful verified cleanup may call complete().
        if self._closed:
            shutil.rmtree(self.control_dir, ignore_errors=True)


class CliDiskAdmission:
    """Reserve all book write paths through `vrooli capacity` before staging."""

    def __init__(self, cli: str = "vrooli"):
        self.cli = cli

    def acquire(self, paths: list[DiskPath], *, floor_bytes: int = 0) -> DiskJobLease:
        if not paths or any(p.peak_bytes < 0 for p in paths):
            raise AdmissionError("book disk admission requires declared output and scratch paths")
        control_dir = Path(tempfile.mkdtemp(prefix="book-disk-lease-"))
        request_file = control_dir / "request.json"
        lease_file = control_dir / "lease.json"
        # The capability/request files are small control artifacts on this same
        # filesystem; declare them so the job receipt includes their growth.
        declared = list(paths) + [DiskPath(control_dir, "lease-control-files", 1024 * 1024)]
        request = {
            "owner_id": "niche-book-production",
            "job_id": f"book-pdf-{uuid.uuid4().hex}",
            "process_id": os.getpid(),
            "process_start": process_start_token(),
            "paths": [{"path": str(p.path.resolve()), "role": p.role, "peak_bytes": p.peak_bytes} for p in declared],
            "floor_bytes": floor_bytes,
        }
        request_file.write_text(json.dumps(request, sort_keys=True) + "\n", encoding="utf-8")
        reserved = False
        try:
            result = subprocess.run(
                [self.cli, "capacity", "disk-reserve", "--request-file", str(request_file), "--lease-file", str(lease_file), "--json"],
                check=False, capture_output=True, text=True,
            )
            if result.returncode:
                raise AdmissionError((result.stderr or result.stdout).strip() or f"disk admission denied ({result.returncode})")
            reserved = True
            lease = DiskJobLease(self.cli, control_dir, lease_file, _receipt(result.stdout))
            lease.start_heartbeat()
            return lease
        except Exception:
            # If reserve succeeded, keep the capability file for owner recovery
            # even if receipt decoding or heartbeat startup failed.
            if not reserved:
                shutil.rmtree(control_dir, ignore_errors=True)
            raise
        finally:
            request_file.unlink(missing_ok=True)


def book_write_paths(*, source: Path, output_anchor: Path, production_root: Path, temp_anchor: Path, output_peak_bytes: int = BOOK_OUTPUT_PEAK_BYTES) -> list[DiskPath]:
    """Declare source/assets plus every output and scratch filesystem up front."""
    return [
        DiskPath(source.resolve().parent, "book-source-and-assets", READ_PATH_TRACKING_BYTES),
        DiskPath(production_root.resolve(), "layout-schema-formats-and-font-inputs", READ_PATH_TRACKING_BYTES),
        DiskPath(output_anchor.resolve(), "final-package-pdf-and-chromium-staging", output_peak_bytes),
        DiskPath(temp_anchor.resolve(), "system-temporary-files-and-control-files", TEMP_CONTROL_PEAK_BYTES),
    ]

