"""Reserve local production disk capacity for the lifetime of a job."""

from contextlib import contextmanager
import json
import os
from pathlib import Path
import subprocess
import tempfile
from uuid import uuid4


@contextmanager
def disk_job(root, role, peak_bytes):
    start = Path("/proc/self/stat").read_text().rsplit(")", 1)[1].split()[19]
    with tempfile.TemporaryDirectory(prefix="minecraft-disk-") as metadata:
        request = Path(metadata) / "request.json"
        lease = Path(metadata) / "lease"
        request.write_text(json.dumps({
            "owner_id": "minecraft-production",
            "job_id": f"{role}-{uuid4().hex}",
            "process_id": os.getpid(),
            "process_start": start,
            "paths": [{"path": str(root), "role": role, "peak_bytes": peak_bytes}],
        }))
        reserve = ["vrooli", "capacity", "disk-reserve", "--request-file", str(request)]
        subprocess.run(reserve + ["--lease-file", str(lease)], check=True,
                       stdout=subprocess.DEVNULL)
        try:
            yield
        finally:
            subprocess.run(
                ["vrooli", "capacity", "disk-complete", "--lease-file", str(lease),
                 "--cleanup-verified"], check=True, stdout=subprocess.DEVNULL,
            )


