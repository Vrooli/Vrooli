"""Prove the installed default generator can run one local, admitted GPU job."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import mkdtemp
from uuid import uuid4

PROMPT = "A yellow ceramic teapot on a blue tabletop with soft studio light, still life."
REQUEST = ["ai", "generate", "--prompt", PROMPT, "--seed", "48271", "--priority", "interactive",
           "--fallback-policy", "local_only", "--require-gpu", "--no-auto-acquire", "--no-reclaim"]


def check(ok, message):
    if not ok:
        raise ValueError(message)


def check_plan(plan):
    check(plan.get("operation") == "text_to_image" and plan.get("model_id") and
          plan.get("gpu_viable") is True and plan.get("tier") == "local-gpu",
          f"Default generator is unavailable on GPU. {plan}")


def check_job(plan, result, job):
    check_plan(plan)
    check(result.get("state") == "succeeded" and result.get("job_id") and
          job.get("id") == result["job_id"] and job.get("state") == "JOB_STATE_SUCCEEDED" and
          job.get("operation") == "text_to_image" and job.get("result_ref") and
          job["result_ref"] in result.get("result_refs", []), "Output and job receipts disagree")
    meta = job["result_meta"]
    check(plan["model_id"] == result.get("model") == job["request"].get("model_id"),
          "Generator changed after preflight")
    check(result.get("execution_tier") == meta.get("execution_tier") == "local-gpu" and
          job.get("lane") == "JOB_LANE_GPU" and meta.get("execution_device") == "gpu",
          "Generation did not use the local GPU")
    grant = int(meta["gpu_claim_bytes"])
    check(meta.get("gpu_capacity_claim_id") and grant == int(result["gpu_claim_bytes"]) > 0 and
          int(meta["ram_capacity_claim_bytes"]) > 0 and int(meta["cpu_capacity_milli"]) > 0,
          "Missing or inconsistent capacity claim")
    available = int(meta["gpu_available_before_claim_bytes"])
    check(0 < grant <= available and int(meta["gpu_driver_reserved_bytes"]) >= 0 and
          int(meta["gpu_unobserved_grants_bytes"]) >= 0 and
          available == int(meta["gpu_observed_free_bytes"]) - int(meta["gpu_unobserved_grants_bytes"]),
          "Pre-admission GPU budget cannot fund this grant")
    check(meta.get("capacity_release") == "released" and
          meta.get("disk_job_completion_status") == "completed", "Missing release or disk completion")
    if result["model"] == "flux-2-klein-4b" and meta.get("gpu_residency") == "streamed":
        check(0 < int(meta["inference_cuda_peak_reserved_bytes"]) <=
              int(meta["inference_cuda_allocator_limit_bytes"]) < grant,
              "Streamed allocator peak exceeds its limit or leaves no driver allowance")


def run_cli(path, *args, timeout=90):
    with path.open("xb") as output:
        subprocess.run(["image-tools", *args, "--json"], stdout=output, check=True, timeout=timeout)
    return json.loads(path.read_bytes())


def check_events(lines, job_id):
    last = {}
    for line in lines:
        event = json.loads(line)
        check(event.get("job_id") == job_id and event.get("state") and
              0 <= event.get("progress", 0) <= 100, "Unrelated or invalid progress event")
        check(last.get("state") not in TERMINAL, "Event after terminal state")
        last = event
    check(last.get("state") == "JOB_STATE_SUCCEEDED" and last.get("progress") == 100,
          f"Job {job_id} did not finish successfully. Last event {last}")


TERMINAL = {"JOB_STATE_SUCCEEDED", "JOB_STATE_CANCELED", "JOB_STATE_FAILED"}


def generate(evidence, out):
    timeout = int(os.getenv("GPU_E2E_TIMEOUT_SECONDS", "900"))
    check(timeout > 0, "GPU_E2E_TIMEOUT_SECONDS must be positive")
    operation = str(uuid4())
    request = [*REQUEST, "--operation-id", operation]
    (evidence / "operation.txt").write_text(operation + "\n")
    job_id = run_cli(evidence / "submit.json", *request)["job_id"]
    check(job_id, "Missing job identifier")
    event_path = evidence / "progress.jsonl"
    print(f"Job {job_id} has {timeout}s to finish. Follow with image-tools jobs watch {job_id}", flush=True)
    try:
        with event_path.open("xb") as stream:
            subprocess.run(["image-tools", "jobs", "watch", job_id, "--json"],
                           stdout=stream, timeout=timeout, check=True)
        with event_path.open() as stream:
            check_events(stream, job_id)
    except (subprocess.SubprocessError, OSError, ValueError, KeyboardInterrupt):
        # Only cancel this test's job if it still exists and is unfinished.
        state = run_cli(evidence / "interrupted.json", "jobs", "get", job_id)["job"]
        if state["id"] == job_id and state["state"] not in TERMINAL:
            print(f"Stopping test job {job_id}. {state.get('message', '')}", file=sys.stderr)
            run_cli(evidence / "cancel.json", "jobs", "cancel", job_id)
            final = run_cli(evidence / "stopped.json", "jobs", "wait", job_id)["job"]
            check(final["id"] == job_id and final["state"] in TERMINAL, f"Check job {job_id} cleanup")
        raise
    # Retry the exact operation to exercise the normal --wait download path.
    # The server must return the original result without dispatching new work.
    result = run_cli(evidence / "result.json", *request, "--wait", "--out", str(out))
    check(result["job_id"] == job_id, "Retry created a duplicate generation job")
    return result


def decode(path):
    info = subprocess.check_output(["ffprobe", "-v", "error", "-select_streams", "v:0",
                                    "-show_entries", "stream=codec_name,width,height",
                                    "-of", "json", str(path)])
    stream = json.loads(info)["streams"][0]
    check(stream["codec_name"] == "png" and min(stream["width"], stream["height"]) > 0,
          "Expected a PNG with positive dimensions")
    subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-xerror", "-i", str(path),
                    "-frames:v", "1", "-f", "null", "-"], check=True)
    return stream


def main():
    for tool in ("image-tools", "ffprobe", "ffmpeg"):
        check(shutil.which(tool), f"Missing required command {tool}")
    dest = os.getenv("GPU_E2E_OUT")
    out = Path(dest).absolute() if dest else Path(mkdtemp(prefix="image-tools-gpu-")) / "teapot.png"
    check(out.suffix == ".png" and not os.path.lexists(out), f"Choose an unused .png path for {out}")
    evidence = out.with_suffix(".receipts")
    evidence.mkdir(parents=True)
    print(f"GPU evidence in {evidence}", flush=True)
    plan = run_cli(evidence / "plan.json", *REQUEST, "--explain")
    check_plan(plan)
    result = generate(evidence, out)
    job = run_cli(evidence / "job.json", "jobs", "get", result["job_id"])["job"]
    check_job(plan, result, job)
    check(Path(result["output_path"]).samefile(out), "Delivered file differs from requested output")
    image = decode(out)
    print(json.dumps({"job": job["id"], "model": result["model"], "file": str(out),
                      "gpu_claim_bytes": int(result["gpu_claim_bytes"]), **image}))


if __name__ == "__main__":
    try:
        main()
    except (KeyError, ValueError, OSError, IndexError, TypeError, subprocess.SubprocessError) as err:
        sys.exit(f"GPU verification failed. {err}")
