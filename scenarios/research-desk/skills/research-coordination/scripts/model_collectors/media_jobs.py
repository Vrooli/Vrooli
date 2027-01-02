"""Collector: picture and voice cost and time per unit, by route, from the jobs a workstream's records cite.

Image Tools jobs carry no caller label, so a job counts only when a topic record cites its ID (CITE_KEY, or a
Book Engine figure origin) and Image Tools knows it (`image-tools jobs list --json`, read-only). The job is
the workstream's named by the citing files' folders; files naming no workstream do not vote and two named
workstreams leave it unattributed. Its route is the capability route whose `tool` names the job's model, or
its operation when it has none; no match or several leaves it out.

Per workstream, capability and route, over every attributed succeeded job (listed in `source.ref`, so a new
job appends a fresh reading): `wall_s` (fast) mean seconds per job, untimed jobs and NOT_UNITS left out;
`gpu_s` (cheap) mean over jobs whose `result_meta` proves GPU execution; `cash_usd` (cheap) mean reported
`cost_usd`, never invented for local jobs.

Voices: Motion Desk's `<clip>.provider.json` beside each narrated clip gives `wall_s` per narrated minute
(summed latency over summed clip minutes) by route, the first `-` token of the provider. Audio Tools usage
rows carry no clip or caller ID.

Unknown until owners act: job labels on Image Tools and Audio Tools submissions (PROPOSAL-job-labels.md);
a workstream folder for Motion Desk voice runs (the topic's run layout).
"""

from __future__ import annotations

import json
import os
import re
import subprocess
import sys
import wave
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import _shared  # noqa: E402

UUID = r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"
# CITATIONS: the record shapes that name an Image Tools job.
CITE_KEY = re.compile(rb'"(?:[a-z_]*job_id|job|generation_job)"\s*:\s*"(' + UUID.encode() + rb')"')
CITE_ORIGIN = re.compile(rb"Image Tools [a-z_ ]*?job (" + UUID.encode() + rb")")
SKIP_DIRS = {"node_modules", ".git", ".venv", "model", "__pycache__"}
MAX_BYTES = 5_000_000
GPU_PROOF = ("execution_device", "gpu_uuid")
# OPERATIONS that make no unit of their own: installs, and repairs of a picture another job made
# (counted by a tries reading, not as a second picture).
NOT_UNITS = {"model_install", "model_remove", "inpaint", "outpaint"}
SUCCEEDED = "JOB_STATE_SUCCEEDED"


def image_jobs() -> dict[str, dict] | None:
    """Every Image Tools job by ID, read-only; None when Image Tools cannot be read (then nothing is emitted)."""
    try:
        done = subprocess.run(["image-tools", "jobs", "list", "--limit", "1000000", "--json"],
                              capture_output=True, text=True, timeout=180, check=False)
        data = json.loads(done.stdout) if done.returncode == 0 else None
    except (OSError, subprocess.TimeoutExpired, ValueError):
        return None
    jobs = data.get("jobs") if isinstance(data, dict) else None
    return {j["id"]: j for j in jobs if isinstance(j, dict) and j.get("id")} if isinstance(jobs, list) else None


def _files(topic_dir: Path, suffix: str):
    for root, dirs, files in os.walk(topic_dir):
        dirs[:] = [d for d in dirs if d not in SKIP_DIRS and not d.startswith(".")]
        for name in files:
            if name.endswith(suffix):
                yield Path(root) / name


def citations(topic_dir: Path) -> dict[str, list[Path]]:
    """Job IDs cited by the topic's JSON records, with the citing files."""
    found: dict[str, list[Path]] = {}
    for path in _files(topic_dir, ".json"):
        try:
            if path.stat().st_size > MAX_BYTES:
                continue
            data = path.read_bytes()
        except OSError:
            continue
        if b"job" not in data:
            continue
        for match in {*CITE_KEY.findall(data), *CITE_ORIGIN.findall(data)}:
            found.setdefault(match.decode(), []).append(path)
    return found


def owner(paths: list[Path], matcher: _shared.Matcher, topic_dir: Path) -> str | None:
    named = {ws for ws in (matcher.file_path(p, topic_dir) for p in paths) if ws}
    return named.pop() if len(named) == 1 else None


def route_of(model: dict, keys: list[str], tool_prefix: str) -> tuple[str, str] | None:
    """(capability, route) whose tool names one of `keys` (model first, then operation); unique or None."""
    for key in keys:
        if not key:
            continue
        hits = [(c["id"], r["id"]) for c in model.get("capabilities", []) for r in c.get("routes", [])
                if (r.get("tool") or "").startswith(tool_prefix)
                and key in re.split(r"[\s,()]+", r.get("tool") or "")]
        if hits:
            return hits[0] if len(hits) == 1 else None
    return None


def gpu_proven(job: dict) -> bool:
    meta = job.get("result_meta") or {}
    return meta.get("execution_device") == "gpu" or bool(meta.get("gpu_uuid"))


def seconds(job: dict) -> float | None:
    start, end = _shared.parse_time(job.get("started_at")), _shared.parse_time(job.get("finished_at"))
    # synchronous operations (print_prep) are stamped with one instant: untimed, not instant
    return (end - start).total_seconds() if start and end and end > start else None


def _unit(model: dict, capability: str) -> str:
    return next(c.get("unit", capability) for c in model["capabilities"] if c["id"] == capability)


def image_readings(topic_dir: Path, model: dict, matcher: _shared.Matcher, jobs: dict[str, dict]) -> list[dict]:
    groups: dict[tuple[str, str, str], list[dict]] = {}
    for job_id, paths in citations(topic_dir).items():
        job = jobs.get(job_id)
        if not job or job.get("state") != SUCCEEDED or job.get("operation") in NOT_UNITS:
            continue
        ws = owner(paths, matcher, topic_dir)
        request, meta = job.get("request") or {}, job.get("result_meta") or {}
        place = route_of(model, [request.get("model_id") or meta.get("route_local_model"), job.get("operation")],
                         "image-tools")
        if ws and place and seconds(job) is not None:
            groups.setdefault((ws, *place), []).append(job)
    out = []
    for (ws, capability, route), group in sorted(groups.items()):
        group.sort(key=lambda j: j["id"])
        unit = _unit(model, capability)
        at = _shared.parse_time(max(j["finished_at"] for j in group))
        ref = "image-tools jobs get " + " ".join(j["id"] for j in group)
        place = {"per": unit, "capability": capability, "route": route}
        walls = [seconds(j) for j in group]
        out.append(_shared.reading(at, ws, "fast", "wall_s", _shared.rounded(sum(walls) / len(walls), 2),
                                   f"seconds per {unit} (Image Tools job start to finish, mean)", "image-tools", ref,
                                   drivers={"jobs": len(group)}, **place))
        gpu = [seconds(j) for j in group if gpu_proven(j)]
        if gpu:
            out.append(_shared.reading(at, ws, "cheap", "gpu_s", _shared.rounded(sum(gpu) / len(gpu), 2),
                                       f"GPU seconds per {unit} (jobs that report GPU execution, mean)", "image-tools",
                                       ref, drivers={"jobs": len(gpu)}, **place))
        paid = [float(j["result_meta"]["cost_usd"]) for j in group if (j.get("result_meta") or {}).get("cost_usd")]
        if paid:
            out.append(_shared.reading(at, ws, "cheap", "cash_usd", _shared.rounded(sum(paid) / len(paid), 4),
                                       f"USD per {unit} (Image Tools reported cost, mean)", "image-tools", ref,
                                       drivers={"jobs": len(paid)}, **place))
    return out


def clip_seconds(path: Path) -> float | None:
    try:
        with wave.open(str(path)) as clip:
            return clip.getnframes() / clip.getframerate()
    except (OSError, wave.Error, EOFError, ZeroDivisionError):
        return None


def voice_readings(topic_dir: Path, model: dict, matcher: _shared.Matcher) -> list[dict]:
    groups: dict[tuple[str, str, str], list[tuple[Path, float, float]]] = {}
    for receipt in _files(topic_dir, ".provider.json"):
        ws = matcher.file_path(receipt, topic_dir)
        data = _shared.load_json(receipt) if ws else None
        if not isinstance(data, dict) or not isinstance(data.get("latency_ms"), (int, float)):
            continue
        provider = str(data.get("provider_id") or "")
        hits = [(c["id"], r["id"]) for c in model.get("capabilities", []) for r in c.get("routes", [])
                if (r.get("tool") or "").startswith("audio-tools") and r["id"] == provider.split("-")[0]]
        clip = clip_seconds(receipt.with_name(receipt.name[:-len(".provider.json")] + ".wav"))
        if len(hits) == 1 and clip:
            groups.setdefault((ws, *hits[0]), []).append((receipt, data["latency_ms"] / 1000, clip))
    out = []
    for (ws, capability, route), group in sorted(groups.items()):
        group.sort()
        unit = _unit(model, capability)
        minutes = sum(c for _, _, c in group) / 60
        ref = " ".join(str(p) for p, _, _ in group)
        out.append(_shared.reading(max(_shared.mtime_iso(p) for p, _, _ in group), ws, "fast", "wall_s",
                                   _shared.rounded(sum(s for _, s, _ in group) / minutes, 2),
                                   f"seconds of synthesis per {unit} (Audio Tools latency over clip length)",
                                   "audio-tools", ref, per=unit, capability=capability, route=route,
                                   drivers={"clips": len(group), "minutes": _shared.rounded(minutes, 3)}))
    return out


def collect(topic_dir: Path, model: dict, since: str | None) -> list[dict]:
    """`since` is not used: a job cited today may have run long ago; unchanged sets dedupe by ref."""
    matcher = _shared.Matcher(_shared.workstream_ids(model))
    out = voice_readings(topic_dir, model, matcher)
    if any((r.get("tool") or "").startswith("image-tools") for c in model.get("capabilities", [])
           for r in c.get("routes", [])):
        jobs = image_jobs()
        if jobs is not None:
            out += image_readings(topic_dir, model, matcher, jobs)
    return out
