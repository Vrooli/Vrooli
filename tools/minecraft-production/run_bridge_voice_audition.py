#!/usr/bin/env python3
"""Run a local Audio Tools audition for AV8 bridge dialogue under disk admission."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time

REPO = Path(os.environ.get("VROOLI_REPO_ROOT", str(Path(__file__).resolve().parents[2]))).resolve()
RUN = Path(os.environ.get(
    "AV8_RUN_ROOT",
    Path.home() / ".vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/av8",
)).resolve()
CLI = Path(os.environ.get("VROOLI_BIN_DIR", str(Path.home() / ".vrooli/bin"))) / "audio-tools"
AUDITION = REPO / "scenarios/audio-tools/scripts/audition-narration.py"


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def process_start():
    return Path("/proc/self/stat").read_text().rsplit(")", 1)[1].split()[19]


def wait_for_lease(path, timeout):
    deadline = time.monotonic() + timeout
    while not path.exists() and time.monotonic() < deadline:
        time.sleep(0.5)
    if not path.exists():
        raise TimeoutError(f"No disk lease after {timeout}s; no audition output written")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--recipe", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--await-admission", action="store_true")
    parser.add_argument("--admission-timeout-seconds", type=int, default=3600,
                        help="maximum no-write wait for the disk lease (default: 3600)")
    parser.add_argument("--lease-file", type=Path, default=Path("/tmp/av8-bridge-voice-disk.lease"))
    args = parser.parse_args()
    recipe, output = args.recipe.resolve(), args.output.resolve()
    evidence = (RUN / "evidence").resolve()
    if not output.is_relative_to(evidence):
        raise ValueError("Output must be under the AV8 evidence folder")
    if output.exists() and any(output.iterdir()):
        raise FileExistsError(f"Refusing to overwrite evidence: {output}")
    if not recipe.is_file() or not CLI.is_file() or not AUDITION.is_file():
        raise FileNotFoundError("Recipe, Audio Tools CLI, or audition runner is missing")
    if args.await_admission:
        if args.admission_timeout_seconds <= 0:
            raise ValueError("Admission timeout must be positive")
        print(json.dumps({"pid":os.getpid(),"process_start":process_start(),
                          "lease_file":str(args.lease_file),"output":str(output)}),flush=True)
        wait_for_lease(args.lease_file, args.admission_timeout_seconds)
    if not args.lease_file.exists():
        raise RuntimeError("No disk lease supplied; no audition output written")
    try:
        output.mkdir(parents=True, exist_ok=True)
        subprocess.run([sys.executable,str(AUDITION),str(recipe),str(output),"--cli",str(CLI)],
                       check=True,timeout=1200)
        takes_path = output / "takes.json"
        takes = json.loads(takes_path.read_text())
        plan = json.loads(recipe.read_text())
        if len(takes) != len(plan["variants"]):
            raise RuntimeError("Audition take count does not match recipe variants")
        for take in takes:
            wav = output / take["file"]
            if not wav.is_file() or wav.stat().st_size <= 44:
                raise RuntimeError(f"Missing or empty WAV take: {wav}")
        manifest = {
            "schema":"vrooli.av8.bridge-voice-audition/v1",
            "recipe":"bridge-dialogue-v2.recipe.json",
            "recipe_sha256":sha256(recipe),
            "audition_runner_sha256":sha256(AUDITION),
            "audio_tools_cli_sha256":sha256(CLI),
            "takes_json_sha256":sha256(takes_path),
            "takes":[{"file":item["file"],"sha256":sha256(output/item["file"]),
                      "voice":item["voice"],"adapter_voice":item.get("adapter_voice"),
                      "segments":item["segments"]} for item in takes],
            "permitted_use":"local-research-only",
            "status":"generated audition samples; listening, cast choice and picture lock pending"
        }
        (output/"manifest.json").write_text(json.dumps(manifest,indent=2)+"\n")
        (output/"rights.json").write_text(json.dumps({
            "permitted_use":"local-research-only","synthetic_only":True,
            "source_model":"Kale TTS 1 Nano via Audio Tools local route",
            "derivative_hashes":{item["file"]:sha256(output/item["file"]) for item in takes},
            "restriction":"Private local research only; no public release or external transmission."
        },indent=2)+"\n")
        print(json.dumps({"status":"complete","output":str(output),"take_count":len(takes)},indent=2),flush=True)
    finally:
        subprocess.run(["vrooli","capacity","disk-complete","--lease-file",str(args.lease_file),
                        "--cleanup-verified"],check=True)


if __name__ == "__main__":
    main()
