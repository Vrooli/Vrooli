"""Resumable local dictation trials. The Go evidence owner scores every paired take."""

import base64
import fcntl
import hashlib
import io
import json
import math
import shutil
import subprocess
import sys
import tempfile
import time
import wave
from collections import Counter
from contextlib import contextmanager
from datetime import datetime, timezone
from pathlib import Path
from types import SimpleNamespace

from audio_tools_improve import (
    DEFAULT_MIN_COMPARISONS, DEFAULT_TARGET, cmd_calibrate, cmd_climb, evidence,
    identifier, produce, read_json, sha256_file, transform, verify_lock, write_json,
)
from dictation_benchmark import run_unary

HERE = Path(__file__).resolve().parent
CATALOG = HERE.parent / "api/internal/catalog/catalog.seed.json"
SOURCES = [Path(__file__).resolve(), HERE / "audio_tools_improve.py",
           HERE / "dictation_benchmark.py", HERE / "dictation_alignment.py"]
FORGE = HERE.parents[2] / "resources/model-forge/tools"
VOICING_SOURCES = [FORGE / (name + ".py") for name in
                   ("audio_voicing_replay", "audio_voicing", "audio_conflict",
                    "audio_gap_replay", "audio_gap", "audio_speaker_windows")]


def digest(obj):
    return hashlib.sha256(json.dumps(obj, sort_keys=True, allow_nan=False).encode()).hexdigest()


def save(path, obj):
    # One writer per run. Readers only observe completed checkpoints.
    temp = path.with_suffix(".tmp")
    write_json(temp, obj)
    temp.replace(path)


def pin(paths):
    return {"schema": "audio-tools.evidence-lock/v1",
            "files": [{"path": str(p), "sha256": sha256_file(p)} for p in sorted(set(paths))]}


def fields(obj, allowed):
    extra = obj.keys() - set(allowed.split())
    if extra:
        raise ValueError(f"unexpected options: {sorted(extra)}")


def import_corpus(source, root):
    """Extract an explicit local-only Studio export. The source never grants training rights."""
    export = read_json(source)
    if export["schema"] != "audio-tools.local-corpus/v1" or not export["cases"]:
        raise ValueError("expected a nonempty Studio corpus export")
    root.mkdir(mode=0o700, parents=True, exist_ok=False)
    cases, keys = [], set()
    for row in export["cases"]:
        key = identifier(row["case_key"])
        wav = base64.b64decode(row["audio_wav_base64"], validate=True)
        if (key in keys or not row["reference"].strip() or hashlib.sha256(wav).hexdigest() != row["audio_sha256"]):
            raise ValueError("repeated case, missing reference or invalid audio hash")
        keys.add(key)
        with wave.open(io.BytesIO(wav)) as audio:
            if (audio.getparams()[:3] != (1, 2, 16000) or audio.getnframes() < 1
                    or len(audio.readframes(audio.getnframes())) != 2 * audio.getnframes()):
                raise ValueError("expected complete 16 kHz mono PCM16 WAV")
        path = root / (row["audio_sha256"] + ".wav")
        path.write_bytes(wav)
        cases.append({"case_key": key, "source_kind": "local_studio", "reference": row["reference"],
                      "tags": row["tags"], "audio_path": path.name, "audio_sha256": row["audio_sha256"]})
    save(root / "cases.json", {"scope": "local_diagnostic", "cases": cases})
    return {"state": "complete", "cases": len(cases), "cohort": str(root / "cases.json")}


def policy_recipe(report_path, report, policy, model, inputs):
    # Separate fitted policies may emit identical decisions on a given cohort.
    if "spatial_sha256" not in report:
        return digest([report["policy_sha256"], report["plan_sha256"], model or policy])
    masks = report["masks"]
    if set(masks) != {"int8", "float32"}:
        raise ValueError("incomplete spatial mask pair")
    for mask in masks.values():
        artifact = report_path.with_name(mask["file"])
        if artifact.stat().st_size != mask["bytes"] or sha256_file(artifact) != mask["sha256"]:
            raise ValueError("spatial mask changed")
        inputs.append(artifact)
    return digest([report["spatial_sha256"], report["plan_sha256"], policy, masks])


def policy_records(decoder, cases, candidate):
    """Forge's measured CPU work isn't interactive end-to-end latency."""
    rows = {}
    with Path(decoder["records"]).open() as stream:
        for line in stream:
            row = json.loads(line)
            if row["case_id"] in rows:
                raise ValueError("duplicate policy attempt")
            rows[row["case_id"]] = row
    if set(rows) != {case["case_key"] for case in cases}:
        raise ValueError("incomplete policy cohort")
    for case in cases:
        key = case["case_key"]
        row = rows[key]
        if (row["condition"] != case["condition"] or row["positive"] != (not case["no_target"])
                or not 0 <= row["compute_ms"] < math.inf or row["emitted"] != bool(row["text"].strip())):
            raise ValueError("policy outcome does not match the episode")
        yield {"producer": "model-forge.policy", "job": "dictate", "completed": True,
               "record_id": f"{candidate['id']}-{key}-{decoder['sha256']}", "case_key": key,
               "route_id": candidate["route_id"], "platform": "forge/replay", "condition": "cpu",
               "audio_path": case["audio_path"], "audio_sha256": case["audio_sha256"],
               "no_target": case["no_target"], "reference_text": case["reference"], "hypothesis_text": row["text"],
               "metadata": {"candidate_version": candidate["id"], "hypothesis_text": row["text"],
                            "policy_sha256": decoder["sha256"], "compute_ms": row["compute_ms"],
                            "flags": row["flags"], "reason": row["reason"]}}


def cohort(path, split):
    if path.suffix == ".jsonl":
        if split not in ("train", "dev"):
            raise ValueError("Forge diagnostics require an explicit train or dev split")
        rows = []
        partitions = {}
        with path.open() as stream:
            for line in stream:
                r = json.loads(line)
                for key in ("speaker_id", "source_id", "audio_sha256"):
                    if partitions.setdefault((key, r[key]), r["split"]) != r["split"]:
                        raise ValueError(f"{key} leaked across splits")
                # A single spatial scene is replayed with distinct enrollments.
                # Group by intended source, keeping every replay in the same split.
                requested = r.get("requested_speaker_id", r["speaker_id"])
                if partitions.setdefault(("speaker_id", requested), r["split"]) != r["split"]:
                    raise ValueError("requested speaker leaked across splits")
                source = r["source_id"]
                if requested != r["speaker_id"] and not r["expected_abstain"]:
                    source += "/requested-" + identifier(requested)
                if r["split"] == split:
                    rows.append({"case_key": r["case_id"], "audio_path": r["audio_path"],
                                 "reference": r["reference"], "no_target": r["expected_abstain"],
                                 "condition": r["condition"], "source_id": source + ("/absent" if r["expected_abstain"] else ""),
                                 "speaker_id": r["speaker_id"], "audio_sha256": r["audio_sha256"],
                                 "background_text": r.get("other") or ""})
        doc = {"scope": "forge_diagnostic", "split": split, "cases": rows}
    else:
        if split:
            raise ValueError("split is only valid for Forge episode manifests")
        doc = read_json(path)
    seen = set()
    for row in doc["cases"]:
        key = identifier(row["case_key"])
        if key in seen or (not row["reference"].strip()) != row.get("no_target", False):
            raise ValueError(f"duplicate key or invalid no_target label: {key}")
        seen.add(key)
        audio = (path.parent / row["audio_path"]).resolve()
        if sha256_file(audio) != row["audio_sha256"]:
            raise ValueError(f"audio digest mismatch: {key}")
        row["audio_path"] = str(audio)
    if not seen:
        raise ValueError("empty cohort")
    return doc


def local_model(model, catalog):
    local = {p["id"] for p in catalog["providers"] if p["tier"] == "local"}
    for entry in catalog["models"]:
        if (entry["id"] == model and entry["capability"] == "stt"
                and entry["provider_ids"] and set(entry["provider_ids"]) <= local):
            return entry["provider_ids"]
    raise ValueError(f"expected an exclusively local STT model: {model}")


def prepare_voicing(plan, base, inputs):
    """A voicing trial consumes a single archived primary and sparse retry observations."""
    routes = plan["routes"]
    if (len(plan["decoders"]) != 1 or "captures" not in next(iter(plan["decoders"].values()))
            or "voicing_retry" in routes[plan["baseline"]]):
        raise ValueError("voicing retry requires one archived decoder and its unchanged baseline")
    for name, route in routes.items():
        fields(route, "id decoder voicing_retry")
        if name == plan["baseline"]:
            continue
        recipe = route.get("voicing_retry")
        if not isinstance(recipe, dict):
            raise ValueError("expected voicing_retry on each challenger")
        fields(recipe, "model threshold files")
        identifier(recipe["model"])
        cutoff = recipe["threshold"]
        if type(cutoff) not in (int, float) or not 0 < cutoff <= 1:
            raise ValueError("voicing threshold must be in (0, 1]")
        if not isinstance(recipe["files"], dict) or not recipe["files"]:
            raise ValueError("expected pinned secondary observations")
        files = {}
        for path, expected in recipe["files"].items():
            target = (base / path).resolve()
            if str(target) in files or sha256_file(target) != expected:
                raise ValueError("duplicate or changed secondary observations")
            files[str(target)] = expected
            inputs.append(target)
        recipe["files"] = files


def prepare(plan_path, binary, cli):
    plan = read_json(plan_path)
    fields(plan, "schema cohort split tier fixtures baseline routes decoders unidentified_speakers canary")
    if plan["schema"] != "audio-tools.experiment/v1":
        raise ValueError("unknown experiment schema")
    base = plan_path.parent
    inputs = [plan_path, binary]
    cli_hash = None
    for key in ("cohort", "fixtures", "tier"):
        plan[key] = (base / plan[key]).resolve()
        inputs.append(plan[key])
    doc = cohort(plan["cohort"], plan.get("split"))
    if not isinstance(plan.get("unidentified_speakers", False), bool):
        raise ValueError("unidentified_speakers must be boolean")
    if doc.get("scope") == "licensed_validation":
        attribution = plan["cohort"].with_name("ATTRIBUTION.json")
        if (doc.get("split") != "validation" or doc.get("attribution_sha256") != sha256_file(attribution)
                or "local_evaluation" not in read_json(attribution)["allowed_use"]
                or any(not c.get("source_id") or not (c.get("no_target") or c.get("speaker_id")) for c in doc["cases"])):
            raise ValueError("expected licensed validation sources with attribution and speaker IDs")
        inputs.append(attribution)
    elif plan.get("unidentified_speakers") and plan["cohort"].suffix != ".jsonl":
        raise ValueError("speaker verification bypass requires licensed validation or Forge diagnostics")
    if plan["cohort"].suffix == ".jsonl":
        attribution = plan["cohort"].with_name("ATTRIBUTION.json")
        if "local_model_training" not in read_json(attribution)["allowed_use"]:
            raise ValueError("Forge source not cleared for local training")
        inputs.append(attribution)
        if {c["no_target"] for c in doc["cases"]} != {True, False}:
            raise ValueError("Forge experiments require positive and absent-speaker controls")
    routes, decoders = plan["routes"], plan["decoders"]
    if len(routes) < 2 or plan["baseline"] not in routes:
        raise ValueError("a baseline and at least one challenger are required")
    if {r["decoder"] for r in routes.values()} != decoders.keys():
        raise ValueError("every decoder must be defined and used")
    if any("voicing_retry" in spec for spec in routes.values()):
        prepare_voicing(plan, base, inputs)
        plan["voicing"] = {name: r["voicing_retry"] for name, r in routes.items() if name != plan["baseline"]}
    if "canary" in plan and (plan["canary"] is not True or len(decoders) != 1 or
                             not next(iter(decoders.values())).get("isolated_cpu")):
        raise ValueError("canary requires a single isolated CPU worker")
    recipes, versions = set(), set()
    for name, decoder in decoders.items():
        identifier(name)
        if "forge_policy" in decoder:
            fields(decoder, "forge_policy")
            if plan.get("split") != "dev":
                raise ValueError("Forge policy output requires dev episodes")
            report_path = plan["cohort"].with_name("report.json")
            report = read_json(report_path)
            policy = identifier(decoder["forge_policy"])
            entry = report["policy_runs"][policy]
            target = report_path.with_name(entry["file"])
            traces, config = report_path.with_name("traces.jsonl"), report_path.with_name("plan.json")
            if (sha256_file(plan["cohort"]) != report["episodes_sha256"] or sha256_file(target) != entry["sha256"]
                    or sha256_file(traces) != report["traces_sha256"] or digest(read_json(config)) != report["plan_sha256"]
                    or report["serving_authorized"] is not False):
                raise ValueError("unverified policy replay")
            inputs.extend([target, report_path, traces, config])
            result = report["policies"][policy]
            model = result.get("model_sha256")
            if model:
                artifact = report_path.with_name(policy + ".json")
                if sha256_file(artifact) != model:
                    raise ValueError("policy weights changed")
                inputs.append(artifact)
            recipe = policy_recipe(report_path, report, policy, model, inputs)
            decoder.update(records=str(target), sha256=entry["sha256"], recipe=recipe, result=result)
            continue
        fields(decoder, "model captures isolated_cpu initial_prompt denoise expected_gain estimated_seconds")
        identifier(decoder["model"])
        for key in ("estimated_seconds", "expected_gain"):
            if not 0 < decoder.get(key, 1) < math.inf:
                raise ValueError(f"invalid {key}")
        if "isolated_cpu" in decoder:
            fields(decoder, "model isolated_cpu expected_gain estimated_seconds")
            if decoder["isolated_cpu"] is not True or doc.get("scope") != "software_regression":
                raise ValueError("isolated CPU runs require first-party software regression controls")
        elif "captures" in decoder:
            if "initial_prompt" in decoder or "denoise" in decoder:
                raise ValueError("cannot change decoding settings on an archived capture")
            decoder["captures"] = str((base / decoder["captures"]).resolve())
            identities = set()
            for case in doc["cases"]:
                path = Path(decoder["captures"]) / (case["case_key"] + ".stt.json")
                if sha256_file(path) != case["raw_stt_sha256"]:
                    raise ValueError(f"unverified capture {case['case_key']}")
                identities.add(digest(capture_identity(read_json(path))))
                inputs.append(path)
            decoder["identity"] = sorted(identities)
        else:
            if not isinstance(decoder.get("denoise", False), bool):
                raise ValueError("denoise must be boolean")
            # One private executable per invocation. A package update cannot
            # replace it between clips. Never run a binary from a saved trial.
            if cli_hash is None:
                installed = shutil.which("audio-tools")
                if not installed:
                    raise ValueError("live capture requires audio-tools on PATH")
                shutil.copyfile(installed, cli)
                cli.chmod(0o700)
                cli_hash = sha256_file(cli)
                catalog_snapshot = cli.with_name(CATALOG.name)
                shutil.copyfile(CATALOG, catalog_snapshot)
                catalog = read_json(catalog_snapshot)
            decoder["providers"] = local_model(decoder["model"], catalog)
            decoder["binary"] = str(cli)
            decoder["request_sha256"] = digest([cli_hash, decoder["model"], decoder.get("initial_prompt"),
                                                decoder.get("denoise", False), plan.get("unidentified_speakers", False)])
        recipe = digest([decoder["model"], decoder.get("initial_prompt") or "", decoder.get("denoise", False),
                         decoder.get("captures"), decoder.get("isolated_cpu")])
        if recipe in recipes:
            raise ValueError("use one decoder for identical settings")
        recipes.add(recipe)
    for route, spec in routes.items():
        identifier(route)
        if route in {"captures", "receipts", "failures", "source", "evidence", "run.lock", "evidence.db"} or route.endswith((".json", ".jsonl")):
            raise ValueError("route collides with an experiment artifact")
        fields(spec, "id decoder dictionary transforms voicing_retry")
        if identifier(spec["id"]) in versions:
            raise ValueError("repeated candidate version")
        versions.add(spec["id"])
        if "forge_policy" in decoders[spec["decoder"]] and spec.get("transforms"):
            raise ValueError("a policy record is a completed decision")
        if "dictionary" in spec:
            spec["dictionary"] = (base / spec["dictionary"]).resolve()
            inputs.append(spec["dictionary"])
        if bool(spec.get("dictionary")) != ("dictionary" in spec.get("transforms", [])):
            raise ValueError("dictionary input and transforms disagree")
        if spec.get("transforms"):
            transform([""], dict(spec, route_id=route), decoders[spec["decoder"]]["model"], spec.get("dictionary"), binary)
    return plan, doc, pin(inputs)


def schedule(plan, cases):
    # Run the control first, then prefer the most expected gain per second.
    # Rotate at each recording to avoid systematically favoring warm decoders.
    decoders = plan["decoders"]
    baseline = plan["routes"][plan["baseline"]]["decoder"]
    order = sorted(decoders, key=lambda k: (k != baseline, -decoders[k].get("expected_gain", 1)
                                            / decoders[k].get("estimated_seconds", 1), k))
    for i, case in enumerate(cases):
        for j in range(len(order)):
            name = order[(i+j) % len(order)]
            if "forge_policy" not in decoders[name]:
                yield name, decoders[name], case


def capture(decoder, case, target, unidentified_speakers):
    args = SimpleNamespace(engine=decoder["model"], initial_prompt=decoder.get("initial_prompt"),
                           denoise=decoder.get("denoise", False), unidentified_speakers=unidentified_speakers)
    row = run_unary(decoder["binary"], case, Path(case["audio_path"]), args, 300)
    if row["exit_code"] or row["timed_out"] or not row["events"]:
        error = row["stderr_tail"].lower()
        reason = next((label for label in ("unavailable", "deadline", "timeout", "connection refused", "eof",
                                           "invalid_argument", "permission denied", "resource_exhausted")
                       if label in error), "capture_failed")
        return {"failed": True, "exit_code": row["exit_code"], "timed_out": row["timed_out"],
                "reason": reason, "transient": row["timed_out"] or reason in {"unavailable", "deadline", "timeout", "connection refused", "eof"},
                "elapsed_ms": row["total_ms"], "error_sha256": digest(row["stderr_tail"])}
    raw = row["events"][0]["event"]
    if raw.get("policy_details", {}).get("speaker_policy") == "rejected":
        return {"failed": True, "reason": "speaker_rejected", "elapsed_ms": row["total_ms"]}
    if (raw.get("provider_tier") != "PROVIDER_TIER_LOCAL" or raw.get("model_id") != decoder["model"]
            or raw.get("provider_id") not in decoder["providers"] or raw.get("error")
            or not 0 < raw.get("latency_ms", 0) < math.inf):
        return {"failed": True, "reason": "unverified_response", "elapsed_ms": row["total_ms"]}
    if raw.get("audio_sha256", case["audio_sha256"]) != case["audio_sha256"]:
        raise ValueError("response audio digest mismatch")
    if (raw.get("policy_details", {}).get("ingress_denoise") == "true") != args.denoise:
        return {"failed": True, "reason": "unverified_denoise", "elapsed_ms": row["total_ms"]}
    raw["unidentified_speakers"] = unidentified_speakers
    raw["decoder_sha256"] = decoder["request_sha256"]
    raw["observed_at"] = datetime.now(timezone.utc).isoformat()
    raw["audio_sha256"] = case["audio_sha256"]
    save(target, raw)
    return {"elapsed_ms": row["total_ms"]}


def capture_identity(raw):
    policy = raw.get("policy_details", {})
    return {"provider": raw["provider_id"], "model": raw["model_id"],
            "unidentified_speakers": raw.get("unidentified_speakers"), "decoder_sha256": raw.get("decoder_sha256"),
            "model_sha256": policy.get("managed_whisper_selected_model_sha256"),
            "runtime_sha256": policy.get("managed_whisper_runtime_sha256"),
            "mode": policy.get("managed_whisper_mode")}


def reuse_captures(previous, root, plan, cases):
    # Compare actual inputs and request settings, independent of the old
    # scorer. Never execute code from another run or reuse its decision.
    verify_lock(previous / "inputs.json")
    for name, decoder in plan["decoders"].items():
        if "binary" not in decoder:
            continue
        for case in cases:
            key = case["case_key"]
            receipt = Path("receipts") / name / (key + ".json")
            if not (previous / receipt).is_file() or (root / receipt).exists():
                continue
            record = read_json(previous / receipt)
            capture = Path("captures") / name / (key + ".stt.json")
            raw = read_json(previous / capture)
            if raw.get("decoder_sha256") != decoder["request_sha256"] or record["audio"] != case["audio_sha256"]:
                continue
            if record["sha256"] != sha256_file(previous / capture) or raw["audio_sha256"] != record["audio"]:
                raise ValueError("seed checkpoint no longer matches the recording")
            (root / capture).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(previous / capture, root / capture)
            save(root / receipt, dict(record, reused_from=str(previous), elapsed_ms=0))


def isolated_cpu(root, name, decoder, plan, cases, binary):
    directory = root / "captures" / name
    directory.parent.mkdir(exist_ok=True)
    receipt = directory / "receipt.json"
    if not receipt.exists():
        evidence("capture-cpu", "--cohort", plan["cohort"], "--model", decoder["model"],
                 "--out", directory, binary=binary)
    run = read_json(receipt)
    if (run["schema"] != "audio-tools.cpu-capture/v1" or run["model_id"] != decoder["model"]
            or run["cohort_sha256"] != sha256_file(plan["cohort"]) or run["condition"] != "cpu"):
        raise ValueError("worker receipt changed")
    for index, (case, row) in enumerate(zip(cases, run["cases"], strict=True), start=1):
        key = case["case_key"]
        if (row["sequence"] != index or row["case_key"] != key or row["audio_sha256"] != case["audio_sha256"]
                or row["raw_stt_sha256"] != sha256_file(directory / (key + ".stt.json"))):
            raise ValueError("worker receipt does not match capture")
    return run


def collect(root, plan, cases, args, progress, binary):
    count = 0
    start = time.monotonic()
    receipts = root / "receipts"
    paths = {name: [] for name in plan["decoders"]}
    runs, workers = {}, {}
    for name, decoder in plan["decoders"].items():
        if "isolated_cpu" not in decoder:
            continue
        fresh = not (root / "captures" / name / "receipt.json").exists()
        if fresh and ((args.max_captures is not None and count + len(cases) > args.max_captures)
                      or (args.budget_seconds is not None and time.monotonic() - start >= args.budget_seconds)):
            progress.update(state="paused", reason="whole_generation_budget", next_capture=[name, cases[0]["case_key"]])
            return None
        run = isolated_cpu(root, name, decoder, plan, cases, binary)
        if fresh:
            count += len(cases)
        workers[name] = {r["case_key"]: r["handler_ms"] for r in run["cases"]}
        progress.setdefault("startup_ms", {})[name] = run["startup_ms"]
    for name, decoder, case in schedule(plan, cases):
        key = case["case_key"]
        target = Path(decoder.get("captures", root / "captures" / name)) / (key + ".stt.json")
        paths[name].append(target)
        receipt = receipts / name / (key + ".json")
        if receipt.exists():
            saved = read_json(receipt)
            if saved["sha256"] != sha256_file(target) or saved["audio"] != case["audio_sha256"]:
                raise ValueError(f"checkpoint mismatch {name}/{key}")
        elif "captures" in decoder or name in workers:
            outcome = {"elapsed_ms": workers.get(name, {}).get(key, 0)}
        else:
            failures = root / "failures" / name / key
            previous = sorted(failures.glob("*.json"))
            if previous and not args.retry_failed and (len(previous) >= 2 or not read_json(previous[-1]).get("transient")):
                progress.update(state="incomplete", reason="retry_requires_flag", next_capture=[name, key])
                return None
            if ((args.max_captures is not None and count >= args.max_captures)
                    or (args.budget_seconds is not None and time.monotonic() - start >= args.budget_seconds)):
                progress.update(state="paused", reason="budget", next_capture=[name, key])
                return None
            if shutil.disk_usage(root).free < 64 << 20:
                progress.update(state="paused", reason="disk_space", next_capture=[name, key])
                return None
            for attempt in range(2):
                with inference_slot() as available:
                    if not available:
                        progress.update(state="paused", reason="local_decoder_busy", next_capture=[name, key])
                        return None
                    outcome = capture(decoder, case, target, plan.get("unidentified_speakers", False))
                count += 1
                if not outcome.get("failed"):
                    break
                save(failures / f"{time.time_ns()}.json", outcome)
                if (not attempt and not previous and outcome.get("transient")
                        and (args.max_captures is None or count < args.max_captures)
                        and (args.budget_seconds is None or time.monotonic() - start + 0.5 < args.budget_seconds)):
                    time.sleep(0.5)
                    continue
                progress.update(state="incomplete", reason=outcome.get("reason", "capture_failed"), next_capture=[name, key])
                return None
        if not receipt.exists():
            save(receipt, {**outcome, "sha256": sha256_file(target), "audio": case["audio_sha256"]})
        if "captures" not in decoder:
            raw = read_json(target)
            policy = raw.get("policy_details", {})
            if (case.get("no_target") and raw.get("filtered") and not raw.get("text")
                    and policy.get("raw_transcript_length") == "0" and not policy.get("managed_whisper_generation")):
                # Silence may terminate before any recognizer is invoked.
                # No cold/warm, hardware or worker claim for this result.
                decoder["unobserved"] = True
                continue
            identity = capture_identity(raw)
            mode = identity.pop("mode")
            if runs.setdefault(name, identity) != identity:
                raise ValueError(f"decoder identity changed during {name}/{key}")
            if mode and decoder.setdefault("mode", mode) != mode:
                raise ValueError(f"worker mode changed during {name}/{key}")
    for name, decoder in plan["decoders"].items():
        if name in workers or "binary" not in decoder:
            continue
        identity = dict(runs.get(name, {}), mode=decoder.get("mode"))
        decoder["identity"] = identity
        # The same captures can seed any number of new offline plans.
        directory = root / "captures" / name
        frozen = [dict(c, raw_stt_sha256=sha256_file(p)) for c, p in zip(cases, paths[name], strict=True)]
        save(directory / "cases.json", {"scope": "capture_replay", "identity": identity, "cases": frozen})
    return paths


@contextmanager
def inference_slot():
    # Lock only the local decoder call. Detached experiments and offline scoring
    # must not block a new plan or a live dictation.
    directory = Path.home() / ".cache" / "audio-tools"
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    with (directory / "inference.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            yield False
        else:
            yield True


def canary(root, plan, decisions, cells, binary):
    """Exercise the actual selector across process exits, always in a private store."""
    platform, condition = cells[plan["baseline"]]
    steps = []
    with tempfile.TemporaryDirectory(dir=root) as folder:
        db = Path(folder) / "selector.db"
        order = [plan["baseline"], *sorted(set(decisions) - {plan["baseline"]})]
        admitted = []
        for route in order:
            result = root / route / "result.json"
            action = "qualify" if decisions[route]["decision"] == "keep" else "ingest-rejection"
            evidence(action, "--db", db, "--lock", root / "lock.json", "--result", result, binary=binary)
            if action == "qualify":
                admitted.append(route)
            step = selector_step(binary, db, platform, condition, action, route)
            if step["selected"] not in admitted and not step["degraded"]:
                raise ValueError("selector served a route without a qualifying comparison")
            steps.append(step)
        for route in reversed(admitted):
            evidence("rollback", "--db", db, "--result-sha256", decisions[route]["result_sha256"],
                     "--reason", "isolated trial rollback", binary=binary)
            step = selector_step(binary, db, platform, condition, "rollback", route)
            if step["selected"] == route and not step["degraded"]:
                raise ValueError("withdrawn route was still eligible")
            steps.append(step)
        if not steps[-1]["degraded"]:
            raise ValueError("selector still qualified after complete rollback")
    return steps


def selector_step(binary, db, platform, condition, action, route):
    choice = evidence("explain", "--db", db, "--job", "dictate", "--platform", platform,
                      "--condition", condition, binary=binary)["choice"]
    return {"action": action, "route": route, "selected": choice.get("route_id"), "degraded": choice["degraded"]}


def policy_decision(decoder, groups):
    # Forge's reward tokenizer differs from the product scorer. Reconcile
    # individual cases because opposite changes can cancel in the totals.
    result = decoder["result"]
    with Path(decoder["records"]).open() as stream:
        training = {r["case_id"]: r for r in map(json.loads, stream)}
    drift = []
    for group in groups:
        for row in group["paired_cases"]:
            key = row["case_key"]
            other = training[key]
            if not row["no_target"] and (row["errors"], row["words"]) != (other["edits"], other["words"]):
                drift.append(key)
    score = {k: sum(group[k] for group in groups) for k in ("positive", "normalized_exact", "edits", "words", "false_insertions")}
    if score["positive"] != result["positive"]:
        raise ValueError("Forge and Audio Tools positive counts differ")
    reject = result["disposition"] == "reject" or score["false_insertions"] > 0
    return {"scope": "forge_diagnostic", "decision": "reject" if reject else "diagnostic_only",
            "audio_tools": score, "forge_reward": {k: result[k] for k in ("exact", "edits", "words", "positive")},
            "score_difference_cases": sorted(drift),
            **{k: result[k] for k in ("flagged", "missed", "absent_releases", "failed_conditions", "mean_ms")}}


def voicing_replay(routes, cases, paths, binary):
    """Send Forge only observed PCM locations and drafts. Join labels after selection."""
    captures = []
    for case, path in zip(cases, next(iter(paths.values())), strict=True):
        raw = read_json(path)
        if raw.get("audio_sha256") != case["audio_sha256"]:
            raise ValueError(f"capture audio mismatch: {case['case_key']}")
        captures.append({"path": case["audio_path"], "sha": case["audio_sha256"],
                         "text": raw.get("text", ""), "filtered": raw.get("filtered", False)})
    result = subprocess.run([sys.executable, VOICING_SOURCES[0], "--evidence-bin", binary],
                            input=json.dumps({"captures": captures, "routes": routes}), text=True,
                            stdout=subprocess.PIPE, check=True)
    return json.loads(result.stdout)


def voicing_records(rows, observations, route, recipe):
    choices = observations["routes"][route] if recipe else ({} for _ in observations["primary"])
    for row, base, score, choice in zip(rows, observations["primary"], observations["periodicity"], choices, strict=True):
        draft = choice.get("text", base)
        row.update(producer="model-forge.voicing", platform="unobserved", condition="unobserved", hypothesis_text=draft)
        row.pop("latency_ms")  # The original capture did not measure the replayed route.
        row["metadata"].update(phase="unknown", hypothesis_text=draft, primary_text=base, pitch_periodicity=score,
                               requested=choice.get("requested", False), switched=choice.get("switched", False))
        if recipe:
            row["metadata"].update(secondary_model=recipe["model"], voicing_threshold=recipe["threshold"])
        yield row


def capture_placement(rows, route, unobserved):
    # Live and archived captures can both lack placement observations. Keep
    # the paired words but never hide a conflict between known observations.
    rows = list(rows)
    for field in ("platform", "condition"):
        values = {row[field] for row in rows}
        if len(values - {"unobserved"}) > 1:
            raise ValueError(f"execution platform or device changed during {route}")
        unobserved |= "unobserved" in values
    if unobserved:
        for row in rows:
            row["metadata"]["observed_device"] = row["condition"]
            row["metadata"]["observed_platform"] = row["platform"]
            row["condition"] = row["platform"] = "unobserved"
    return rows


def evaluate(root, plan, doc, paths, binary):
    cases = doc["cases"]
    db, records = root / "evidence.db", root / "producers.jsonl"
    paired = {"baseline": plan["baseline"], "routes": {}, "route_platforms": {}, "cases": []}
    for case in cases:
        paired["cases"].append({
            "case_key": case["case_key"], "condition": case.get("condition") or case.get("source_set", "default"),
            "reference_text": case["reference"], "audio_sha256": case["audio_sha256"],
            "source_id": case.get("source_id", ""), "no_target": case.get("no_target", False),
            "background_text": case.get("background_text", ""),
        })
    cells = {}
    voicing = voicing_replay(plan["voicing"], cases, paths, binary) if "voicing" in plan else None
    with records.open("w") as source:
        for route, spec in plan["routes"].items():
            decoder = plan["decoders"][spec["decoder"]]
            candidate = dict(spec, route_id=route, model=decoder.get("model"))
            if "forge_policy" in decoder:
                rows = policy_records(decoder, cases, candidate)
            else:
                cohort_cases = cases if "captures" in decoder else read_json(root / "captures" / spec["decoder"] / "cases.json")["cases"]
                rows = produce(cohort_cases, paths[spec["decoder"]], candidate, spec.get("dictionary"), binary)
                rows = capture_placement(rows, route, decoder.get("unobserved", False))
            version = digest({"decoder": {k: decoder[k] for k in ("model", "initial_prompt", "denoise", "recipe", "identity") if k in decoder},
                              "transforms": spec.get("transforms", []),
                              "dictionary": sha256_file(spec["dictionary"]) if spec.get("dictionary") else None})
            if voicing is not None:
                retry = spec.get("voicing_retry")
                rows = voicing_records(rows, voicing, route, retry)
                recipe = dict(retry, files=sorted(retry["files"].values())) if retry else None
                version = digest([version, plan["voicing_sha256"], recipe])
            paired["routes"][route] = version
            for key, row in zip(paired["cases"], rows, strict=True):
                cell = row["platform"], row["condition"]
                if cells.setdefault(route, cell) != cell:
                    raise ValueError(f"execution platform or device changed during {route}")
                paired["route_platforms"][route] = row["platform"]
                row["fingerprint"] = version
                row["acoustic_condition"] = key["condition"]
                origin = doc.get("scope", "diagnostic")
                if "captures" in decoder or decoder.get("seed"):
                    origin = "archive"
                elif decoder.get("initial_prompt") or decoder.get("denoise") or plan.get("unidentified_speakers"):
                    origin = "diagnostic"
                row["metadata"]["origin"] = origin
                print(json.dumps(row), file=source)
    if len(set(cells.values())) == 1 and not any("forge_policy" in d for d in plan["decoders"].values()):
        platform, device = next(iter(cells.values()))
        if "unobserved" not in (platform, device):
            paired["platform"] = platform
            del paired["route_platforms"]
    frozen, pair_plan = root / "cases.json", root / "paired.json"
    write_json(frozen, doc)
    write_json(pair_plan, paired)
    report = evidence("compare-dictation", "--plan", pair_plan, "--records", records,
                      "--paired-cases", "--text-drift", binary=binary)
    write_json(root / "comparison.json", report)
    evidence("ingest", "--db", db, "--records", records, binary=binary)
    lock = root / "lock.json"
    locked = verify_lock(root / "inputs.json")
    locked["files"].extend(pin([db, records, frozen, pair_plan, root / "calibration.json",
                                *(root / "captures").glob("*/*.json")])["files"])
    write_json(lock, locked)
    decisions = {}
    for route, spec in plan["routes"].items():
        platform, condition = cells[route]
        directory = root / route
        decoder = plan["decoders"][spec["decoder"]]
        if "forge_policy" in decoder:
            decisions[route] = policy_decision(decoder, [group[route] for group in report["conditions"].values()])
            continue
        if voicing is not None or any(c.get("no_target") for c in cases):
            # A mixed cohort uses the event scorer, never the positive-only
            # writing gate. Make a failed control visible even when WER is zero.
            count = sum(group[route]["false_insertions"] for group in report["conditions"].values())
            decisions[route] = {"decision": "reject" if count else "diagnostic_only",
                                "false_insertions": count, "scope": "mixed_controls"}
            if voicing is not None:
                choices = voicing["routes"].get(route, [])
                decisions[route].update(scope="voicing_replay", requested=sum(c["requested"] for c in choices),
                                        switched=sum(c["switched"] for c in choices))
            continue
        cmd_climb(SimpleNamespace(db=db, job="dictate", version=spec["id"], route=route,
                                  platform=platform, condition=condition, tier=plan["tier"],
                                  frozen_cases=frozen, lock=lock, out_dir=directory,
                                  target=DEFAULT_TARGET, min_comparisons=DEFAULT_MIN_COMPARISONS, quiet=True), verified=locked)
        summary = read_json(directory / "decision.json")
        defects = Counter(d["code"] for row in read_json(directory / "result.json")["cases"]
                          for d in row["critic"]["defects"])
        decisions[route] = dict(summary, defects=dict(defects))
    verify_lock(lock)
    trial = {"decisions": decisions, "timing": "transcription_ms" if "platform" in paired else "not_comparable",
            "conditions": {k: {route: {name: value for name, value in values.items()
                                       if name in ("wer", "positive", "edits", "words", "normalized_exact",
                                                   "controls", "false_insertions", "p95_latency_ms")}
                               for route, values in group.items()} for k, group in report["conditions"].items()}}
    if plan.get("canary"):
        trial["isolated_selection"] = canary(root, plan, decisions, cells, binary)
        save(root / "selection.json", trial["isolated_selection"])
    return trial


def counters(root):
    receipts = list((root / "receipts").glob("*/*.json"))
    failures = list((root / "failures").glob("*/*/*.json"))
    rows = [read_json(p) for p in receipts + failures]
    return {"completed": len(receipts), "failed_attempts": len(failures),
            "reused": sum("reused_from" in row for row in rows),
            "capture_wall_ms": round(sum(row["elapsed_ms"] for row in rows), 1)}


def status(root):
    progress = read_json(root / "status.json")
    for entry in progress["artifacts"]:
        path = root / entry
        if not path.is_file() or sha256_file(path) != progress["artifacts"][entry]:
            return dict(progress, state="stale", reason=entry, decisions={}, conditions={})
    try:
        verify_lock(root / "inputs.json")
        if progress["state"] == "running":
            with (root / "run.lock").open("r") as guard:
                try:
                    fcntl.flock(guard, fcntl.LOCK_SH | fcntl.LOCK_NB)
                except BlockingIOError:
                    pass
                else:
                    progress.update(state="interrupted", reason="no_active_writer")
            progress.update(counters(root))
        if progress["state"] == "complete":
            verify_lock(root / "lock.json")
            for case in read_json(root / "cases.json")["cases"]:
                if sha256_file(case["audio_path"]) != case["audio_sha256"]:
                    raise ValueError("changed audio")
    except (OSError, ValueError, SystemExit) as exc:
        return dict(progress, state="stale", reason=str(exc), decisions={}, conditions={})
    return progress


def freeze_source(root, extra=()):
    # A checkout change cannot invalidate an existing result. A resume,
    # however, must use the original code. Never execute code from a run.
    directory = root / "source"
    directory.mkdir(exist_ok=True)
    for source in [*SOURCES, *extra]:
        snapshot = directory / source.name
        if snapshot.exists():
            if sha256_file(snapshot) != sha256_file(source):
                raise ValueError("runner changed since pause, start a new experiment")
        else:
            shutil.copyfile(source, snapshot)
    return pin(directory.iterdir())["files"]


def execute(args):
    root = Path(args.out_dir).resolve()
    if args.command == "import-corpus":
        return import_corpus(args.source, root)
    if args.command == "status":
        return status(root)
    if ((args.max_captures is not None and args.max_captures < 0) or
            (args.budget_seconds is not None and not 0 <= args.budget_seconds < math.inf)):
        raise ValueError("capture and time budgets must be finite and nonnegative")
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    if not (root / "run.lock").exists() and any(root.iterdir()):
        raise ValueError("start in an empty output directory")
    with (root / "run.lock").open("a") as guard, tempfile.TemporaryDirectory(prefix="dictation-") as tools:
        fcntl.flock(guard, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if (root / "status.json").exists() and read_json(root / "status.json")["state"] == "complete":
            if str(Path(args.plan).resolve()) != read_json(root / "status.json")["plan"]:
                raise ValueError("experiment plan changed, use a new output directory")
            return status(root)
        if args.evidence_bin:
            binary = args.evidence_bin.resolve()
        else:
            binary = root / "evidence"
            # Only execute a local build or a binary explicitly selected by
            # the caller. A downloaded run directory is data, never a tool.
            with tempfile.TemporaryDirectory(dir=root) as folder:
                candidate = Path(folder) / "evidence"
                subprocess.run(["go", "build", "-buildvcs=false", "-o", candidate, "./cmd/evidence"],
                               cwd=HERE.parent / "api", check=True)
                if binary.exists() and sha256_file(binary) != sha256_file(candidate):
                    raise ValueError("evidence build changed, seed a new experiment with the previous captures")
                candidate.replace(binary)
        cli = Path(tools) / "audio-tools"
        plan, doc, pins = prepare(Path(args.plan).resolve(), binary, cli)
        sources = list(VOICING_SOURCES) if "voicing" in plan else []
        if cli.exists():
            sources.extend([cli, cli.with_name(CATALOG.name)])
        source = freeze_source(root, sources)
        if "voicing" in plan:
            plan["voicing_sha256"] = digest([sha256_file(binary), *(f["sha256"] for f in source)])
        if args.reuse_captures_from:
            previous = args.reuse_captures_from.resolve()
            if previous == root:
                raise ValueError("build a new run when reusing prior captures")
            pins["files"].extend(pin([previous / "inputs.json"])["files"])
            for decoder in plan["decoders"].values():
                if "binary" in decoder:
                    decoder["seed"] = True
        pins["files"].extend(source)
        snapshot = root / "inputs.json"
        if snapshot.exists():
            if read_json(snapshot) != pins:
                raise ValueError("experiment inputs changed, use a new output directory")
        else:
            save(snapshot, pins)
        if cmd_calibrate(SimpleNamespace(fixtures=str(plan["fixtures"]), out=root / "calibration.json", quiet=True)):
            raise ValueError("critic failed calibration")
        total = sum("forge_policy" not in d for d in plan["decoders"].values()) * len(doc["cases"])
        progress = {"state": "running", "total": total, "trials": len(plan["routes"]) * len(doc["cases"]),
                    "plan": str(Path(args.plan).resolve()),
                    "artifacts": {"inputs.json": sha256_file(snapshot)}, "promoted": False}
        save(root / "status.json", progress)
        if args.reuse_captures_from:
            reuse_captures(previous, root, plan, doc["cases"])
        paths = collect(root, plan, doc["cases"], args, progress, binary)
        progress.update(counters(root))
        if paths:
            progress.update(evaluate(root, plan, doc, paths, binary), state="complete")
            if plan.get("canary"):
                progress["artifacts"]["selection.json"] = sha256_file(root / "selection.json")
            for file in [root / "lock.json", root / "comparison.json", *root.glob("*/result.json"), *root.glob("*/decision.json")]:
                progress["artifacts"][str(file.relative_to(root))] = sha256_file(file)
        save(root / "status.json", progress)
        return progress
