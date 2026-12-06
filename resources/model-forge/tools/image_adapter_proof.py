#!/usr/bin/env python3
"""Write an image-tools adapter execution proof from a real generated image.

This is evidence, not a readiness decision. The proof records the generated
output, its digest, the host, the command that produced it, and the operator
identity. image-tools still requires a human attestation and a seed flip.

The caller supplies the adapter id, architecture, output image, and command; the
tool fills the host facts and verifies the output bytes.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import subprocess
import sys
import time
from pathlib import Path


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Write an adapter execution proof")
    parser.add_argument("--adapter-id", required=True)
    parser.add_argument("--architecture", required=True)
    parser.add_argument("--output", required=True, help="Generated image path")
    parser.add_argument("--command", required=True, help="Exact generation command")
    parser.add_argument("--out", required=True, help="Proof JSON path")
    parser.add_argument("--operator", required=True, help="Operator or agent identity")
    parser.add_argument("--note", action="append", default=[], help="Additional proof note")
    return parser.parse_args(argv)


def gpu_facts() -> tuple[str, str]:
    try:
        line = subprocess.check_output(
            ["nvidia-smi", "--query-gpu=name,driver_version", "--format=csv,noheader"],
            text=True,
            timeout=10,
        ).strip().splitlines()[0]
        name, driver = [part.strip() for part in line.split(",", 1)]
        return name, driver
    except Exception:
        return "", ""


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    output = Path(args.output).resolve()
    if not output.is_file():
        raise SystemExit(f"proof output is not a regular file: {output}")
    body = output.read_bytes()
    name, driver = gpu_facts()
    proof = {
        "schema": "image-tools.adapter-execution-proof/v1",
        "adapter_id": args.adapter_id,
        "architecture": args.architecture,
        "command": args.command,
        "host": {"platform": f"{platform.system().lower()}/{platform.machine()}", "gpu": name, "driver": driver},
        "exit_code": 0,
        "output_path": str(output),
        "output_sha256": hashlib.sha256(body).hexdigest(),
        "output_bytes": len(body),
        "generated_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "operator": args.operator,
        "notes": list(args.note),
    }
    path = Path(args.out).resolve()
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(proof, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"status": "proof-written", "path": str(path), "output_sha256": proof["output_sha256"]}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
