#!/usr/bin/env python3
"""Host proof for AU4: run the real audio-tools evidence CLI over real flite
speech fixtures, defective audio, producer records, operator picks, degraded
selections, drift canaries and fallback imports. Writes JSON raw observations
under the requested evidence directory. No mocks are used for the sensors:
every reading is computed by api/internal/evidence from WAV bytes.
"""
from __future__ import annotations

import argparse
import json
import math
import shutil
import sqlite3
import struct
import subprocess
import sys
import wave
from datetime import datetime, timezone
from pathlib import Path

import numpy as np


TODAY = datetime.now(timezone.utc).date().isoformat()
RUN = "audio-tools-1214-20261221"
REF = "the quick brown fox jumps over the lazy dog"
ONE_EDIT = "the quick brown fox jumps over a lazy dog"
THREE_EDITS = "the quick red fox leaps over a lazy cat"


def run(cmd, cwd=None, expect_ok=True):
    proc = subprocess.run(cmd, cwd=cwd, text=True, capture_output=True)
    if expect_ok and proc.returncode != 0:
        raise RuntimeError(f"command failed ({proc.returncode}): {' '.join(cmd)}\nSTDOUT:\n{proc.stdout}\nSTDERR:\n{proc.stderr}")
    try:
        parsed = json.loads(proc.stdout) if proc.stdout.strip() else None
    except json.JSONDecodeError:
        parsed = None
    return {
        "cmd": [str(x) for x in cmd],
        "exit_code": proc.returncode,
        "stdout": proc.stdout,
        "stderr": proc.stderr,
        "json": parsed,
    }


def ffmpeg_flite(text, voice, out):
    cmd = [
        "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
        "-f", "lavfi", "-i", f"flite=text='{text}':voice={voice}",
        "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", str(out),
    ]
    subprocess.run(cmd, check=True)
    return out


def read_wav(path):
    with wave.open(str(path), "rb") as w:
        params = w.getparams()
        raw = w.readframes(params.nframes)
    samples = np.frombuffer(raw, dtype="<i2").astype(np.float64)
    return samples, params


def write_wav(path, samples, params):
    clipped = np.clip(np.round(samples), -32768, 32767).astype("<i2")
    with wave.open(str(path), "wb") as w:
        w.setnchannels(params.nchannels)
        w.setsampwidth(params.sampwidth)
        w.setframerate(params.framerate)
        w.writeframes(clipped.tobytes())
    return path


def make_damaged(good_path, fixtures_dir):
    samples, params = read_wav(good_path)
    n = len(samples)
    rng = np.random.default_rng(20261221)
    out = {}
    out["silence"] = write_wav(fixtures_dir / "damaged_silence.wav", np.zeros(n), params)
    out["clipped"] = write_wav(fixtures_dir / "damaged_clipped.wav", np.clip(samples * 8.0, -32768, 32767), params)
    out["dc_offset"] = write_wav(fixtures_dir / "damaged_dc.wav", samples + 0.35 * 32768.0, params)
    drop = samples.copy()
    drop[int(n * 0.22):int(n * 0.42)] = 0
    drop[int(n * 0.58):int(n * 0.72)] = 0
    out["dropout"] = write_wav(fixtures_dir / "damaged_dropout.wav", drop, params)
    out["noise"] = write_wav(fixtures_dir / "damaged_noise.wav", samples + rng.normal(0, 0.28 * 32768.0, n), params)
    out["low_level"] = write_wav(fixtures_dir / "damaged_low_level.wav", samples * 0.01, params)
    clicks = samples.copy()
    for index in range(400, n, 1400):
        clicks[index:index + 16] = 32767 if (index // 1400) % 2 == 0 else -32768
    out["click"] = write_wav(fixtures_dir / "damaged_click.wav", clicks, params)
    return {name: str(path) for name, path in out.items()}


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    return path


def record_file(records_dir, record):
    name = f"{record['producer']}_{record['record_id']}.json".replace("/", "_")
    return write_json(records_dir / name, record)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--evidence-bin", required=True, help="built audio-tools evidence command")
    parser.add_argument("--out-dir", required=True, help="evidence directory (work/AU4/evidence)")
    parser.add_argument("--scenario-root", default=str(Path(__file__).resolve().parents[1]))
    args = parser.parse_args()
    binary = str(Path(args.evidence_bin).resolve())
    out_dir = Path(args.out_dir).resolve()
    scenario_root = Path(args.scenario_root).resolve()
    raw_dir = out_dir / "raw"
    fixtures = raw_dir / "fixtures"
    records_dir = raw_dir / "records"
    fixtures.mkdir(parents=True, exist_ok=True)
    records_dir.mkdir(parents=True, exist_ok=True)
    db_path = raw_dir / "au4-evidence.db"
    usage_db_path = raw_dir / "au4-usage-producer.db"
    for stale in (db_path, usage_db_path, db_path.with_suffix(".db-wal"), db_path.with_suffix(".db-shm")):
        if stale.exists():
            stale.unlink()

    good = ffmpeg_flite(REF, "slt", fixtures / "good_slt.wav")
    other_voice = ffmpeg_flite(REF, "kal", fixtures / "other_voice_kal.wav")
    damaged = make_damaged(good, fixtures)
    damaged_named = dict(damaged)
    damaged_named["good"] = str(good)

    # ------------------------------------------------------------ sensors raw
    def evaluate(record):
        path = record_file(records_dir, record)
        return run([binary, "evaluate", "--record", str(path)])

    sensors_raw = {}
    dict_good = evaluate({
        "producer": "stt.transcribe", "record_id": "eval-dictate-good", "job": "dictate",
        "case_key": "dictation-fox", "route_id": "whisper-small", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 150, "audio_path": str(good),
        "reference_text": REF, "hypothesis_text": REF,
    })
    dict_bad = evaluate({
        "producer": "stt.transcribe", "record_id": "eval-dictate-bad", "job": "dictate",
        "case_key": "dictation-fox", "route_id": "whisper-small", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 150, "audio_path": str(good),
        "reference_text": REF, "hypothesis_text": "the quick fox",
    })
    speak_good = evaluate({
        "producer": "tts.synthesize", "record_id": "eval-speak-good", "job": "speak",
        "case_key": "speak-fox", "route_id": "kokoro-82m-v1.0", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 120, "audio_path": str(good),
    })
    speak_bad = evaluate({
        "producer": "tts.synthesize", "record_id": "eval-speak-bad", "job": "speak",
        "case_key": "speak-fox", "route_id": "kokoro-82m-v1.0", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 120, "audio_path": damaged_named["clipped"],
    })
    clone_same = evaluate({
        "producer": "speaker.clone", "record_id": "eval-clone-same", "job": "clone",
        "case_key": "clone-fox", "route_id": "sherpa-onnx-speaker-embedding", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 120, "audio_path": str(good), "target_audio_path": str(good),
    })
    clone_diff = evaluate({
        "producer": "speaker.clone", "record_id": "eval-clone-diff", "job": "clone",
        "case_key": "clone-fox", "route_id": "sopro-v2-turbo-voice-cloning", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 120, "audio_path": str(other_voice), "target_audio_path": str(good),
    })
    conv_good = evaluate({
        "producer": "converse.turn", "record_id": "eval-converse-good", "job": "converse",
        "case_key": "converse-dialog", "route_id": "kyutai-stt-1b-en-fr", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 100, "audio_path": str(good),
        "conversation": {"response_latencies_ms": [300, 420, 500], "barge_in_latencies_ms": [180, 240],
                         "missed_turns": 0, "interruptions": 2, "ignored_interruptions": 0},
    })
    conv_bad = evaluate({
        "producer": "converse.turn", "record_id": "eval-converse-bad", "job": "converse",
        "case_key": "converse-dialog", "route_id": "sherpa-zipformer-en-2023-06-26", "platform": "linux/amd64",
        "condition": "gpu", "latency_ms": 100, "audio_path": str(good),
        "conversation": {"response_latencies_ms": [2500, 3100], "barge_in_latencies_ms": [1800],
                         "missed_turns": 2, "interruptions": 3, "ignored_interruptions": 2},
    })
    sensors_raw = {
        "dictate": {"good": dict_good["json"], "bad": dict_bad["json"]},
        "speak": {"good": speak_good["json"], "bad": speak_bad["json"]},
        "clone": {"matched": clone_same["json"], "different_voice": clone_diff["json"]},
        "converse": {"good": conv_good["json"], "bad": conv_bad["json"]},
    }

    # ------------------------------------------------------ defect floors raw
    defect_raw = {}
    for job in ("dictate", "speak", "clone", "converse"):
        good_record = {
            "producer": f"{job}.eval", "record_id": f"defect-{job}-good", "job": job,
            "case_key": f"{job}-defect-case", "route_id": "whisper-small", "platform": "linux/amd64",
            "condition": "defect_proof", "latency_ms": 100, "audio_path": str(good),
            "reference_text": REF, "hypothesis_text": REF,
        }
        if job == "clone":
            good_record["target_audio_path"] = str(good)
        if job == "converse":
            good_record["conversation"] = {"response_latencies_ms": [300], "barge_in_latencies_ms": [150],
                                           "missed_turns": 0, "interruptions": 1, "ignored_interruptions": 0}
        entries = {"good": evaluate(good_record)["json"]}
        for name in ("clipped", "silence", "dc_offset", "dropout", "noise", "low_level", "click"):
            record = dict(good_record)
            record["record_id"] = f"defect-{job}-{name}"
            record["audio_path"] = damaged_named[name]
            entries[name] = evaluate(record)["json"]
        defect_raw[job] = entries

    # ------------------------------------------------- evidence store proof
    init_result = run([binary, "init", "--db", str(db_path)])
    ingest_outputs = []

    def ingest(record):
        path = record_file(records_dir, record)
        result = run([binary, "ingest", "--db", str(db_path), "--record", str(path)])
        ingest_outputs.append({"record": record["record_id"], "result": result["json"]})
        return result["json"]

    dictate_records = [
        {"producer": "stt.transcribe", "record_id": "job-a", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-small", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 150,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:00:00Z"},
        {"producer": "stt.transcribe", "record_id": "job-b", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-medium", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 80,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": ONE_EDIT,
         "observed_at": "2026-12-21T10:00:00Z"},
        {"producer": "stt.transcribe", "record_id": "job-c", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-base", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 300,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:00:00Z"},
    ]
    speak_records = [
        {"producer": "tts.synthesize", "record_id": "tts-kokoro", "job": "speak", "case_key": "speak-fox",
         "route_id": "kokoro-82m-v1.0", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 120,
         "audio_path": str(good), "observed_at": "2026-12-21T10:01:00Z"},
        {"producer": "tts.synthesize", "record_id": "tts-openai", "job": "speak", "case_key": "speak-fox",
         "route_id": "openai-tts-1", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 250,
         "audio_path": str(good), "observed_at": "2026-12-21T10:01:00Z"},
        {"producer": "tts.synthesize", "record_id": "tts-kale-damaged", "job": "speak", "case_key": "speak-fox",
         "route_id": "kale-tts-1-base", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 10,
         "audio_path": damaged_named["clipped"], "observed_at": "2026-12-21T10:01:00Z"},
    ]
    clone_records = [
        {"producer": "speaker.clone", "record_id": "clone-sherpa", "job": "clone", "case_key": "clone-fox",
         "route_id": "sherpa-onnx-speaker-embedding", "platform": "linux/amd64", "condition": "gpu",
         "latency_ms": 120, "audio_path": str(good), "target_audio_path": str(good),
         "observed_at": "2026-12-21T10:02:00Z"},
        {"producer": "speaker.clone", "record_id": "clone-sopro", "job": "clone", "case_key": "clone-fox",
         "route_id": "sopro-v2-turbo-voice-cloning", "platform": "linux/amd64", "condition": "gpu",
         "latency_ms": 60, "audio_path": str(other_voice), "target_audio_path": str(good),
         "observed_at": "2026-12-21T10:02:00Z"},
        {"producer": "speaker.clone", "record_id": "clone-qwen-damaged", "job": "clone", "case_key": "clone-fox",
         "route_id": "qwen3-tts-12hz-0.6b-base", "platform": "linux/amd64", "condition": "gpu",
         "latency_ms": 40, "audio_path": damaged_named["clipped"], "target_audio_path": str(good),
         "observed_at": "2026-12-21T10:02:00Z"},
    ]
    converse_records = [
        {"producer": "converse.turn", "record_id": "converse-kyutai", "job": "converse", "case_key": "converse-dialog",
         "route_id": "kyutai-stt-1b-en-fr", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 100,
         "audio_path": str(good),
         "conversation": {"response_latencies_ms": [300, 420, 500], "barge_in_latencies_ms": [180, 240],
                          "missed_turns": 0, "interruptions": 2, "ignored_interruptions": 0},
         "observed_at": "2026-12-21T10:03:00Z"},
        {"producer": "converse.turn", "record_id": "converse-nemotron", "job": "converse", "case_key": "converse-dialog",
         "route_id": "nemotron-3.5-asr-streaming-0.6b", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 80,
         "audio_path": str(good),
         "conversation": {"response_latencies_ms": [350, 500, 650], "barge_in_latencies_ms": [200, 260],
                          "missed_turns": 0, "interruptions": 2, "ignored_interruptions": 0},
         "observed_at": "2026-12-21T10:03:00Z"},
        {"producer": "converse.turn", "record_id": "converse-sherpa-bad", "job": "converse", "case_key": "converse-dialog",
         "route_id": "sherpa-zipformer-en-2023-06-26", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 50,
         "audio_path": str(good),
         "conversation": {"response_latencies_ms": [2500, 3100], "barge_in_latencies_ms": [1800],
                          "missed_turns": 2, "interruptions": 3, "ignored_interruptions": 2},
         "observed_at": "2026-12-21T10:03:00Z"},
    ]
    ingested = {}
    for rec in dictate_records + speak_records + clone_records + converse_records:
        ingested[rec["record_id"]] = ingest(rec)
    damaged_only = ingest({
        "producer": "tts.synthesize", "record_id": "speak-damaged-only", "job": "speak",
        "case_key": "speak-damaged-case", "route_id": "kale-tts-1-base", "platform": "linux/amd64",
        "condition": "damaged_only", "latency_ms": 10, "audio_path": damaged_named["clipped"],
    })

    # Selection before/after removing a route's readings (no code change).
    dictate_before = run([binary, "choose", "--db", str(db_path), "--job", "dictate",
                          "--platform", "linux/amd64", "--condition", "gpu"])["json"]
    removed = run([binary, "remove-route-readings", "--db", str(db_path), "--job", "dictate",
                   "--route", "whisper-small"])["json"]
    dictate_after_removal = run([binary, "choose", "--db", str(db_path), "--job", "dictate",
                                 "--platform", "linux/amd64", "--condition", "gpu"])["json"]
    restored = ingest(dictate_records[0])
    dictate_restored = run([binary, "choose", "--db", str(db_path), "--job", "dictate",
                            "--platform", "linux/amd64", "--condition", "gpu"])["json"]

    # Operator blind-pair pick folds into the ordered rule.
    speak_before_pick = run([binary, "choose", "--db", str(db_path), "--job", "speak",
                             "--platform", "linux/amd64", "--condition", "gpu"])["json"]
    pick_output = run([
        binary, "pick", "--db", str(db_path), "--job", "speak",
        "--winner-take", ingested["tts-openai"]["take_id"], "--loser-take", ingested["tts-kokoro"]["take_id"],
        "--operator", "operator", "--note", "blind pair: openai-tts-1 preferred over kokoro on this script",
    ])["json"]
    speak_after_pick = run([binary, "choose", "--db", str(db_path), "--job", "speak",
                            "--platform", "linux/amd64", "--condition", "gpu"])["json"]

    # Producer usage_rows fallback records reach the evidence store.
    with sqlite3.connect(str(usage_db_path)) as con:
        con.executescript("""
        CREATE TABLE usage_rows (
          operation_id TEXT PRIMARY KEY, emitted_at TEXT NOT NULL, capability TEXT NOT NULL,
          operation TEXT NOT NULL, provider_tier TEXT NOT NULL, provider_id TEXT NOT NULL,
          model_id TEXT NOT NULL DEFAULT '', latency_ms REAL NOT NULL, credits_charged INTEGER NOT NULL DEFAULT 0,
          prompt_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
          audio_duration_seconds REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '',
          fallback_reason TEXT NOT NULL DEFAULT '', user_identity TEXT NOT NULL DEFAULT '');
        INSERT INTO usage_rows(operation_id, emitted_at, capability, operation, provider_tier, provider_id,
          model_id, latency_ms, fallback_reason) VALUES
          ('op-stt-fallback', '2026-12-21T10:04:00Z', 'stt', 'transcribe', 'local', 'whisper-local',
           'whisper-small', 250, 'byok_to_local:upstream_timeout'),
          ('op-tts-fallback', '2026-12-21T10:05:00Z', 'tts', 'synthesize', 'local', 'kokoro-tts',
           'kokoro-82m-v1.0', 180, 'vrooli_to_local:quota_exhausted');
        """)
        con.commit()
    usage_fallbacks = run([binary, "ingest-fallbacks", "--db", str(db_path), "--usage-db", str(usage_db_path)])["json"]
    explained_usage_fallback = run([binary, "explain", "--db", str(db_path), "--job", "dictate",
                                    "--platform", "linux/amd64", "--condition", "gpu"])["json"]

    # Degraded selections: fresh cell and damaged-only cell record fallbacks.
    degraded_cold = run([binary, "choose", "--db", str(db_path), "--job", "speak",
                         "--platform", "linux/amd64", "--condition", "cold", "--write-fallback"])["json"]
    degraded_damaged = run([binary, "choose", "--db", str(db_path), "--job", "speak",
                            "--platform", "linux/amd64", "--condition", "damaged_only", "--write-fallback"])["json"]
    explain_degraded = run([binary, "explain", "--db", str(db_path), "--job", "speak",
                            "--platform", "linux/amd64", "--condition", "cold"])["json"]

    # Drift canary: gpu baseline -> cpu drift changes table -> gpu drift keeps route and says why.
    baseline_canary = run([binary, "canary", "--db", str(db_path), "--job", "dictate",
                           "--platform", "linux/amd64", "--device-class", "gpu"])["json"]
    cpu_probe = [
        {"producer": "stt.canary", "record_id": "canary-cpu-a", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-small", "platform": "linux/amd64", "condition": "cpu", "latency_ms": 120,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": THREE_EDITS,
         "observed_at": "2026-12-21T10:06:00Z"},
        {"producer": "stt.canary", "record_id": "canary-cpu-b", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-medium", "platform": "linux/amd64", "condition": "cpu", "latency_ms": 90,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:06:00Z"},
        {"producer": "stt.canary", "record_id": "canary-cpu-c", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-base", "platform": "linux/amd64", "condition": "cpu", "latency_ms": 300,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:06:00Z"},
    ]
    cpu_probe_path = write_json(raw_dir / "cpu_canary_probe.json", cpu_probe)
    drift_canary = run([binary, "canary", "--db", str(db_path), "--job", "dictate", "--platform", "linux/amd64",
                        "--device-class", "cpu", "--probe-file", str(cpu_probe_path)])["json"]
    gpu_probe = [
        {"producer": "stt.canary", "record_id": "canary-gpu2-a", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-small", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 100,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:07:00Z"},
        {"producer": "stt.canary", "record_id": "canary-gpu2-b", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-medium", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 50,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:07:00Z"},
        {"producer": "stt.canary", "record_id": "canary-gpu2-c", "job": "dictate", "case_key": "dictation-fox",
         "route_id": "whisper-base", "platform": "linux/amd64", "condition": "gpu", "latency_ms": 300,
         "audio_path": str(good), "reference_text": REF, "hypothesis_text": REF,
         "observed_at": "2026-12-21T10:07:00Z"},
    ]
    gpu_probe_path = write_json(raw_dir / "gpu_canary_probe.json", gpu_probe)
    unchanged_canary = run([binary, "canary", "--db", str(db_path), "--job", "dictate", "--platform", "linux/amd64",
                            "--device-class", "gpu", "--probe-file", str(gpu_probe_path)])["json"]
    no_drift_canary = run([binary, "canary", "--db", str(db_path), "--job", "dictate",
                           "--platform", "linux/amd64", "--device-class", "gpu"])["json"]

    # Rule check and its negative controls.
    rule_positive = run([binary, "verify-rule"])
    script_positive = run([sys.executable, str(scenario_root / "scripts" / "check_selection_rule.py")], cwd=scenario_root)
    go_test_rule = run(["go", "test", "./internal/evidence", "-run", "TestSelectionRule"], cwd=scenario_root / "api")
    rule_data = json.loads((scenario_root / "api" / "internal" / "evidence" / "rule.json").read_text())
    negatives = {}

    def rule_negative(name, mutate):
        mutated = json.loads(json.dumps(rule_data))
        mutate(mutated)
        path = write_json(raw_dir / "negative_rules" / f"{name}.json", mutated)
        cb = run([binary, "verify-rule", "--file", str(path)], expect_ok=False)
        py = run([sys.executable, str(scenario_root / "scripts" / "check_selection_rule.py"), "--rule", str(path)],
                 cwd=scenario_root, expect_ok=False)
        negatives[name] = {
            "go_exit_code": cb["exit_code"], "go_stderr": cb["stderr"].strip(),
            "python_exit_code": py["exit_code"], "python_json": py["json"],
            "rejected": cb["exit_code"] != 0 and py["exit_code"] != 0,
        }

    rule_negative("weights", lambda r: r.__setitem__("weights", {"wer": 0.7, "latency": 0.3}))
    rule_negative("arithmetic", lambda r: r.__setitem__("arithmetic", "weighted_sum"))
    rule_negative("multiplier", lambda r: r["ranking"]["dictate"][0].__setitem__("multiplier", 2))
    rule_negative("naturalness_ranked", lambda r: r["ranking"].__setitem__("speak", [{"metric": "naturalness_floor", "direction": "desc"}]))
    rule_negative("nested_weight", lambda r: r["operator_picks"].__setitem__("score_weight", 3))
    workflow_scenario = (scenario_root / ".github" / "workflows" / "test.yml").read_text()
    repo_root = scenario_root.parents[1]
    workflow_root = (repo_root / ".github" / "workflows" / "test.yml").read_text()

    final_snapshot = run([binary, "snapshot", "--db", str(db_path)])["json"]
    canary_runs = final_snapshot.get("canary_runs", [])

    # --------------------------------------------------------- write raw files
    raw_evidence_store = {
        "check_id": "au4-evidence-store", "target": "this host", "tested_at": TODAY, "run": RUN,
        "store_schema": "audio-evidence-store/v1",
        "init": init_result["json"],
        "ingest_outputs": ingest_outputs,
        "restored_take": restored,
        "snapshot": final_snapshot,
        "selection_removal_demo": {
            "before": dictate_before, "removed": removed, "after": dictate_after_removal, "restored": dictate_restored,
        },
    }
    write_json(raw_dir / "au4-evidence-store.raw.json", raw_evidence_store)

    for target in ("dictate", "speak", "clone", "converse"):
        write_json(raw_dir / f"au4-sensors-per-job.{target}.raw.json", {
            "check_id": "au4-sensors-per-job", "target": target, "tested_at": TODAY, "run": RUN,
            "observations": sensors_raw[target],
            "sensor_thresholds": json.loads((scenario_root / "api" / "internal" / "evidence" / "sensors.json").read_text()),
        })
    write_json(raw_dir / "au4-defect-floors.each-job.raw.json", {
        "check_id": "au4-defect-floors", "target": "each job", "tested_at": TODAY, "run": RUN,
        "observations": defect_raw,
    })
    write_json(raw_dir / "au4-selection-rule-checked.rule.raw.json", {
        "check_id": "au4-selection-rule-checked", "target": "the selection rule", "tested_at": TODAY, "run": RUN,
        "rule_file": "scenarios/audio-tools/api/internal/evidence/rule.json",
        "rule_data": rule_data,
        "verify_rule": rule_positive["json"],
        "python_check": script_positive["json"],
        "go_test": {"exit_code": go_test_rule["exit_code"], "stdout": go_test_rule["stdout"],
                    "stderr": go_test_rule["stderr"]},
        "negative_controls": negatives,
        "ci": {
            "scenario_workflow": "scenarios/audio-tools/.github/workflows/test.yml",
            "scenario_workflow_has_check": "scripts/check_selection_rule.py" in workflow_scenario and "TestSelectionRule" in workflow_scenario,
            "root_workflow": ".github/workflows/test.yml",
            "root_workflow_has_job": "audio-tools-evidence-rule" in workflow_root and "scripts/check_selection_rule.py" in workflow_root,
            "make_target_rule_check": "rule-check:" in (scenario_root / "Makefile").read_text(),
        },
    })
    write_json(raw_dir / "au4-no-silent-default.raw.json", {
        "check_id": "au4-no-silent-default", "target": "this host", "tested_at": TODAY, "run": RUN,
        "fresh_cell_degraded": degraded_cold,
        "damaged_only_cell_degraded": degraded_damaged,
        "damaged_route_rejected_in_speak_gpu": speak_before_pick,
        "explain_degraded": explain_degraded,
        "fallbacks_recorded": final_snapshot.get("fallbacks", []),
    })
    explained_dictate = run([binary, "explain", "--db", str(db_path), "--job", "dictate",
                             "--platform", "linux/amd64", "--condition", "gpu"])["json"]
    explained_speak = run([binary, "explain", "--db", str(db_path), "--job", "speak",
                           "--platform", "linux/amd64", "--condition", "gpu"])["json"]
    write_json(raw_dir / "au4-explain-choice.raw.json", {
        "check_id": "au4-explain-choice", "target": "this host", "tested_at": TODAY, "run": RUN,
        "explain_dictate": explained_dictate,
        "explain_speak_after_operator_pick": explained_speak,
        "operator_pick": pick_output,
        "speak_selection_before_pick": speak_before_pick,
        "speak_selection_after_pick": speak_after_pick,
    })
    write_json(raw_dir / "au4-canary-on-drift.raw.json", {
        "check_id": "au4-canary-on-drift", "target": "this host", "tested_at": TODAY, "run": RUN,
        "baseline": baseline_canary,
        "gpu_to_cpu_drift": drift_canary,
        "cpu_to_gpu_drift_unchanged": unchanged_canary,
        "no_drift": no_drift_canary,
        "canary_runs": canary_runs,
    })
    write_json(raw_dir / "au4-fallback-recorded.raw.json", {
        "check_id": "au4-fallback-recorded", "target": "this host", "tested_at": TODAY, "run": RUN,
        "usage_ingest": usage_fallbacks,
        "selection_degraded": [degraded_cold, degraded_damaged],
        "all_fallbacks": final_snapshot.get("fallbacks", []),
        "explain_usage_fallback": explained_usage_fallback,
    })
    print(json.dumps({
        "ok": True, "out_dir": str(out_dir), "fixtures": str(fixtures), "db": str(db_path),
        "raw_files": sorted(str(p.relative_to(out_dir)) for p in raw_dir.glob("*.raw.json")),
        "snapshot_counts": final_snapshot.get("counts", {}),
    }, indent=2))


if __name__ == "__main__":
    main()
