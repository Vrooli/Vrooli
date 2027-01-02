#!/usr/bin/env python3
"""Reusable dictation benchmark harness for the audio-tools evidence loop.

Runs a frozen benchmark manifest through the real audio-tools STT surface
(streaming CLI or unary CLI), computes direct dictation measures from the
DICTATE rubric (zero-edit rate, normalized WER, term correctness, wrong swaps,
cut-off coverage, first-partial latency), and writes a JSON observation file. Use
audio_tools_improve.py run for postprocessing with the actual serving code.

It is a proving-ground tool, not an exam written for one run: any manifest
following ``audio-tools.dictation-benchmark/v1`` can be replayed. No network
or paid route is used; only the local audio-tools CLI is invoked.

Use --manifest manifest.json --rescore result.json --out scores.json to
recompute recognition and glossary scores without audio or inference. The
manifest hash must match. The output must be new. Only cases present in the
archive are scored, with their original timings and second-pass text.

Example:
  python3 scenarios/audio-tools/scripts/dictation_benchmark.py \
    --manifest ~/.vrooli/research/topics/audio-tools/work/AU6/evidence/benchmark/manifest.json \
    --route stream --out result.json
"""
from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
import signal
import statistics
import subprocess
import sys
import time
import unicodedata
from concurrent.futures import ThreadPoolExecutor, wait
from contextlib import suppress
from pathlib import Path

from dictation_alignment import align as word_alignment

DEFAULT_BIN = os.environ.get("AUDIO_TOOLS_BIN", "audio-tools")
APOSTROPHES = "\u2019\u2018`"


def normalize_tokens(text: str) -> list[str]:
    text = unicodedata.normalize("NFKC", text or "").lower()
    for ch in APOSTROPHES:
        text = text.replace(ch, "'")
    # Retain letters and their combining marks in every script. Punctuation
    # still separates benchmark words, except for intra-word apostrophes.
    text = "".join(ch if ch.isalnum() or ch == "'" or unicodedata.category(ch).startswith("M")
                   else " " for ch in text)
    toks = [t.strip("'") for t in text.split()]
    return [t for t in toks if any(ch.isalnum() for ch in t)]


def align(ref: list[str], pred: list[str]):
    ops = []
    matched_ref = set()
    counts = {"substitutions": 0, "deletions": 0, "insertions": 0}
    tags = {"match": "equal", "substitution": "replace", "deletion": "delete", "insertion": "insert"}
    i = j = 0
    for kind, source, target in word_alignment(ref, pred):
        if kind == "match":
            matched_ref.add(i)
        else:
            counts[kind + "s"] += 1
        end = i + (source is not None)
        limit = j + (target is not None)
        ops.append((tags[kind], i, end, j, limit))
        i, j = end, limit
    wer = sum(counts.values()) / len(ref) if ref else (0.0 if not pred else 1.0)
    return ops, wer, counts, matched_ref


def phrase_occurrences(tokens: list[str], phrase_tokens: list[str]) -> list[int]:
    """Return start indices of non-overlapping phrase occurrences."""
    if not phrase_tokens:
        return []
    out = []
    i = 0
    n = len(phrase_tokens)
    while i <= len(tokens) - n:
        if tokens[i:i + n] == phrase_tokens:
            out.append(i)
            i += n
        else:
            i += 1
    return out


def term_spans(tokens, terms):
    """Longest nonoverlapping glossary occurrences, including repetitions."""
    i = 0
    while i < len(tokens):
        for term in terms:
            if tuple(tokens[i:i + len(term)]) == term:
                yield i, term
                i += len(term)
                break
        else:
            i += 1


def score_terms(ref: list[str], pred: list[str], ops, matched_ref, glossary: list[str], wrong_variants: dict):
    terms = sorted({tuple(normalize_tokens(g)) for g in glossary} - {()}, key=len, reverse=True)
    # A spoken variant may replace one word with several. Include leading
    # insertions in a substitution, never in an exact match.
    spans = {}
    pending = None
    for tag, i, end, j, limit in ops:
        if tag == "insert":
            if pending is None:
                pending = j
            continue
        start = pending if tag == "replace" and pending is not None else j
        spans[i] = (start, limit)
        pending = None

    variants = {}
    for canon, forms in (wrong_variants or {}).items():
        variants[tuple(normalize_tokens(canon))] = [normalize_tokens(form) for form in forms]
    correct = wrong_swap = missed = 0
    details = []
    expected = set()
    for i, term in term_spans(ref, terms):
        end = i + len(term)
        start, stop = spans[i][0], spans[end - 1][1]
        phrase = pred[start:stop]
        if tuple(phrase) == term and all(k in matched_ref for k in range(i, end)):
            status = "correct"
            correct += 1
            expected.add((start, term))
        elif (any(other != term for _, other in term_spans(phrase, terms))
              or any(phrase_occurrences(phrase, form) for form in variants.get(term, []))):
            status = "wrong_swap"
            wrong_swap += 1
        else:
            status = "missed"
            missed += 1
        details.append({"term": " ".join(term), "status": status, "ref_start": i})
    inserted_terms = sum(span not in expected for span in term_spans(pred, terms))
    return {
        "term_occurrences": correct + wrong_swap + missed,
        "term_correct": correct,
        "term_wrong_swaps": wrong_swap,
        "term_missed": missed,
        "term_inserted_unexpected": inserted_terms,
        "term_details": details,
    }


def detect_cutoff(ref_tokens, ops, sentences, coverage):
    """Cut-off = trailing speech lost. Multi-sentence clips: a sentence under
    half matched or the final sentence under 75% matched. Single-sentence
    clips: trailing reference tokens are deleted outright (no predicted
    tokens), not merely misrecognized; interior/terminal word errors are
    counted by WER, not as cut-offs."""
    if len(sentences) > 1:
        return any(c < 0.5 for c in coverage) or (bool(coverage) and coverage[-1] < 0.75)
    if len(ref_tokens) < 3:
        return False
    return any(tag == "delete" and i2 == len(ref_tokens) for tag, i1, i2, j1, j2 in ops)


def sentence_coverage(sentences: list[str], pred: list[str], ops):
    """Per-sentence fraction of reference tokens matched in equal blocks."""
    ref_all = []
    spans = []
    for s in sentences:
        toks = normalize_tokens(s)
        spans.append((len(ref_all), len(ref_all) + len(toks)))
        ref_all.extend(toks)
    matched = set()
    ref = ref_all
    for tag, i1, i2, j1, j2 in ops:
        if tag == "equal":
            matched.update(range(i1, i2))
    out = []
    for a, b in spans:
        n = b - a
        hit = sum(1 for k in range(a, b) if k in matched)
        out.append(round(hit / n, 4) if n else 1.0)
    return out


def _events(pipe, started):
    events = []
    for line in pipe:
        if not line.strip():
            continue
        stamp = round((time.monotonic() - started) * 1000, 1)
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            event = None
        if isinstance(event, dict):
            events.append({"t_ms": stamp, "event": event})
        else:
            events.append({"t_ms": stamp, "raw": line[:200]})
    return events


def _stderr_tail(pipe):
    tail = ""
    for block in iter(lambda: pipe.read(8192), ""):
        tail = (tail + block)[-400:]
    return tail


def _capture_stream(cmd, timeout):
    # A read on a quiet pipe has no deadline. Drain both pipes concurrently,
    # including diagnostics emitted before the first line of transcript.
    started = time.monotonic()
    deadline = started + timeout
    timed_out = False
    with subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          text=True, errors="replace", start_new_session=os.name == "posix") as proc, \
            ThreadPoolExecutor(max_workers=2) as readers:
        events = readers.submit(_events, proc.stdout, started)
        errors = readers.submit(_stderr_tail, proc.stderr)
        try:
            _, pending = wait([events, errors], timeout=max(0, deadline - time.monotonic()))
            if pending:
                raise subprocess.TimeoutExpired(cmd, timeout)
            proc.wait(timeout=max(0, deadline - time.monotonic()))
        except subprocess.TimeoutExpired:
            timed_out = True
        finally:
            if timed_out or proc.poll() is None:
                # A local wrapper can leave a child holding the stream open.
                with suppress(ProcessLookupError):
                    if os.name == "posix":
                        os.killpg(proc.pid, signal.SIGKILL)
                    else:
                        proc.kill()
                proc.wait()
        return events.result(), errors.result(), proc.returncode, timed_out, (time.monotonic() - started) * 1000


def run_stream(binary: str, case: dict, audio_path: Path, args, timeout: float):
    cmd = [binary, "stt", "transcribe-stream", "--file", str(audio_path), "--json"]
    separate = getattr(args, "segment_separation", False)
    if separate:
        cmd.append("--segment-separation")
    if args.engine:
        cmd += ["--engine", args.engine]
    if args.initial_prompt:
        cmd += ["--initial-prompt", args.initial_prompt]
    if args.chunk_bytes:
        cmd += ["--chunk-bytes", str(args.chunk_bytes)]
    if args.realtime:
        cmd += ["--realtime"]
    events, stderr, rc, timed_out, total_ms = _capture_stream(cmd, timeout)
    frames = [(row["t_ms"], row["event"]) for row in events if "event" in row]

    def messages(key):
        return [(ts, event[key]) for ts, event in frames if isinstance(event.get(key), dict)]

    partials = messages("partial")
    segments = messages("segment")
    rejections = messages("speaker_rejection")
    admission_ms, status = next(((ts, status) for ts, status in messages("session_status")
                     if status.get("state") == "accepted"), (None, {}))
    # The CLI requires proof before uploading any audio. A later status
    # cannot retroactively qualify a legacy stream or an earlier segment.
    confirmed = status.get("segment_separation") is True and frames[0][1] == {"session_status": status}
    terminals = messages("done")
    t_done, done = terminals[0] if terminals else (None, {})
    t_first_partial = next((ts for ts, part in partials if part.get("text", "").strip()), None)
    t_first_segment = next((ts for ts, seg in segments if seg.get("text", "").strip()), None)
    first = [t_first_partial, t_first_segment]
    first.extend(ts for ts, event in terminals if event.get("final_text", "").strip())
    complete = (rc == 0 and not timed_out and (not separate or confirmed)
                and len(terminals) == 1 and not messages("error")
                and len(events) == len(frames) and "done" in frames[-1][1]
                and done.get("terminal_reason", "") in ("", "none", "completed"))
    segments = [segment for _, segment in segments]
    # The CLI may withhold the final after a later speaker decision. Earlier
    # words remain exposures, but cannot stand in for the withheld transcript.
    text = done.get("final_text", "")
    model_id = done.get("model_id") or (segments[-1].get("model_id") if segments else None)
    provider_id = done.get("provider_id") or status.get("provider_id")
    return {
        "text": text,
        "provider_id": provider_id,
        "model_id": model_id,
        "segment_count": len(segments),
        "partial_count": len(partials),
        "partials": [part.get("text", "") for _, part in partials],
        "segment_texts": [s.get("text", "") for s in segments],
        "admission_ms": admission_ms,
        "segment_separation_requested": separate,
        "segment_separation_acknowledged": confirmed,
        "stream_complete": complete,
        "speaker_policies": [seg.get("speaker_policy") for seg in segments],
        "speaker_rejections": len(rejections),
        "speaker_fallback_used": any(event.get("fallback_used") is True for _, event in rejections) if rejections else None,
        "other_text_exposed": any(event.get("review_text", "").strip() for _, event in terminals),
        "first_partial_ms": t_first_partial,
        "first_segment_ms": t_first_segment,
        "first_text_ms": min((ts for ts in first if ts is not None), default=None),
        "done_ms": t_done,
        "total_ms": round(total_ms, 1),
        "exit_code": rc,
        "timed_out": timed_out,
        "stderr_tail": stderr[-400:],
        "events": events,
        "command": cmd,
    }


def run_unary(binary: str, case: dict, audio_path: Path, args, timeout: float):
    cmd = [binary, "stt", "transcribe", "--file", str(audio_path), "--json"]
    if args.engine:
        cmd += ["--model", args.engine]
    if getattr(args, "unidentified_speakers", False):
        cmd.append("--skip-speaker-verification")
    if getattr(args, "denoise", False):
        cmd.append("--denoise-enabled")
    if args.initial_prompt:
        cmd += ["--initial-prompt", args.initial_prompt]
    t0 = time.monotonic()
    try:
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
        total_ms = (time.monotonic() - t0) * 1000.0
        out = {}
        try:
            out = json.loads(r.stdout)
        except json.JSONDecodeError:
            out = {}
        if not isinstance(out, dict) or not isinstance(out.get("text", ""), str):
            out = {}
        text = out.get("text", "")
        details = out.get("policy_details", {})
        if not isinstance(details, dict):
            details = {}
        policy = details.get("speaker_policy")
        return {
            "text": text,
            "speaker_policies": [policy],
            "speaker_rejections": int(policy == "rejected"),
            "speaker_fallback_used": {"true": True, "false": False}.get(details.get("speaker_fallback_used")),
            "other_text_exposed": any(word.get("word", "").strip() for word in out.get("word_timestamps") or []),
            "provider_id": out.get("provider_id"),
            "model_id": out.get("model_id"),
            "segment_count": 1 if text else 0,
            "partial_count": 0,
            "partials": [],
            "segment_texts": [text] if text else [],
            "first_partial_ms": None,
            "first_segment_ms": round(total_ms, 1) if text.strip() else None,
            "first_text_ms": round(total_ms, 1) if text.strip() else None,
            "done_ms": round(total_ms, 1),
            "total_ms": round(total_ms, 1),
            "exit_code": r.returncode,
            "response_valid": bool(out),
            "timed_out": False,
            "stderr_tail": r.stderr[-400:],
            "events": [{"event": out}] if out else [],
            "command": cmd,
        }
    except subprocess.TimeoutExpired:
        return {
            "text": "", "provider_id": None, "model_id": None, "segment_count": 0,
            "partial_count": 0, "partials": [], "segment_texts": [],
            "first_partial_ms": None, "first_segment_ms": None, "first_text_ms": None,
            "done_ms": None, "total_ms": round((time.monotonic() - t0) * 1000.0, 1),
            "exit_code": -9, "timed_out": True, "stderr_tail": "timeout",
            "events": [], "command": cmd,
        }


def pct(values, p):
    vals = sorted(v for v in values if v is not None)
    if not vals:
        return None
    if len(vals) == 1:
        return round(vals[0], 1)
    k = (len(vals) - 1) * p
    lo = int(k)
    hi = min(lo + 1, len(vals) - 1)
    return round(vals[lo] + (vals[hi] - vals[lo]) * (k - lo), 1)


def failed(tts):
    return bool(tts["exit_code"] or tts["timed_out"] or tts.get("stream_complete") is False
                or (tts.get("segment_separation_requested") and tts.get("segment_separation_acknowledged") is not True)
                or tts.get("response_valid") is False)


def absent_speaker(case):
    flag = case.get("no_target", False)
    if not isinstance(flag, bool) or flag != (not case["reference"].strip()):
        raise ValueError("no_target must be true exactly for cases with an empty reference")
    if flag and case.get("required", "") != "":
        raise ValueError("no_target controls cannot require a phrase")
    return flag


def reference_tokens(case):
    tokens = normalize_tokens(case["reference"])
    if not tokens:
        raise ValueError("speech reference contains no scorable words")
    required = case.get("required", "")
    if not isinstance(required, str):
        raise ValueError("required must be a string")
    phrase = normalize_tokens(required)
    if required and not phrase_occurrences(tokens, phrase):
        raise ValueError("required phrase missing from reference")
    return tokens, phrase


def attempts(tts):
    return [*tts.get("previous_attempts", []), tts]


def unknown_speaker_policy(row):
    policies = row.get("speaker_policies", [])
    if not policies:
        return bool(row.get("segment_count") or not row.get("speaker_rejections"))
    return any(p not in ("applied", "degraded", "rejected") for p in policies)


def degraded_speaker_policy(row):
    return "degraded" in row.get("speaker_policies", []) or row.get("speaker_fallback_used") is True


def score_observation(case, tts, edited, glossary, variants):
    if not absent_speaker(case):
        return score_transcript(case, tts["text"], normalize_tokens(edited), glossary, variants)
    # Interim text and a failed first attempt still reached the consumer.
    # Empty stdout, a timeout or an old archive missing completion proof
    # cannot establish a successful abstention.
    exposed = bool(tts["text"].strip() or edited.strip() or any(
        row.get("first_text_ms") is not None or row.get("other_text_exposed")
        or any(text.strip() for field in ("partials", "segment_texts") for text in row.get(field, []))
        for row in attempts(tts)))
    completed = tts.get("stream_complete") is True or tts.get("response_valid") is True
    return {"no_target": True, "text_exposed": exposed,
            "abstained": completed and not failed(tts) and not exposed}


def aggregate(observations: list[dict], glossary: list[str], wrong_variants: dict, lane_bar: float, budget_ms: float):
    if not observations:
        return {"cases": 0}
    results = [r for r in observations if not r.get("no_target")]
    controls = [r for r in observations if r.get("no_target")]
    abstained = sum(r["abstained"] for r in controls)
    captures = [r["tts"] for r in observations]
    histories = [attempts(row) for row in captures]
    errors = sum(map(failed, captures))
    n = len(results)
    zero = sum(1 for r in results if r["zero_edit"])
    required = [r for r in results if r["required_phrase_present"] is not None]
    missing_raw = sum(not r["required_phrase_present_raw"] for r in required)
    missing_final = sum(not r["required_phrase_present"] for r in required)
    wers = [r["wer"] for r in results]
    term_occ = sum(r["term_occurrences"] for r in results)
    term_correct = sum(r["term_correct"] for r in results)
    term_wrong = sum(r["term_wrong_swaps"] for r in results)
    term_missed = sum(r["term_missed"] for r in results)
    term_inserted = sum(r["term_inserted_unexpected"] for r in results)
    cutoffs = sum(1 for r in results if r["cutoff_detected"])
    admission = [row.get("admission_ms") for row in captures]
    first_text = [r["tts"]["first_text_ms"] for r in results]
    partials = [r["tts"]["first_partial_ms"] for r in results]
    totals = [row["total_ms"] for row in captures]
    missing_words = sum(r["alignment"]["deletions"] + r["alignment"]["substitutions"] + r["alignment"]["insertions"] for r in results)
    ref_words = sum(r["ref_words"] for r in results)
    over_budget = sum(1 for v in first_text if v is not None and v > budget_ms)
    return {
        "cases": len(observations),
        "speech_cases": n,
        "no_target_cases": len(controls),
        "no_target_abstentions": abstained,
        "no_target_exposures": sum(r["text_exposed"] for r in controls),
        "zero_edit_count": zero,
        "zero_edit_rate": round(zero / n, 4) if n else None,
        "lane_bar": lane_bar,
        "required_phrase_cases": len(required),
        "required_phrase_misses_raw": missing_raw,
        "required_phrase_misses": missing_final,
        "meets_lane_bar": (n > 0 and not errors and abstained == len(controls) and
                           not missing_raw and not missing_final and zero / n >= lane_bar),
        "mean_wer": round(sum(wers) / n, 4) if n else None,
        "median_wer": round(statistics.median(wers), 4) if n else None,
        "corpus_wer": round(missing_words / ref_words, 4) if ref_words else None,
        "term_occurrences": term_occ,
        "term_correct": term_correct,
        "term_correct_rate": round(term_correct / term_occ, 4) if term_occ else None,
        "wrong_swaps": term_wrong,
        "term_missed": term_missed,
        "term_inserted_unexpected": term_inserted,
        "cutoff_clips": cutoffs,
        "retries": sum(row.get("attempts", 1) - 1 for row in captures),
        "speaker_rejections": sum(row.get("speaker_rejections", 0) for history in histories for row in history),
        "speaker_degraded_cases": sum(any(map(degraded_speaker_policy, history)) for history in histories),
        "speaker_policy_unknown_cases": sum(any(map(unknown_speaker_policy, history)) for history in histories),
        "admissions_observed": sum(ms is not None for ms in admission),
        "segment_separation_requested": sum(row.get("segment_separation_requested") is True for row in captures),
        "segment_separation_acknowledged": sum(row.get("segment_separation_acknowledged") is True for row in captures),
        "admission_ms_p50": pct(admission, 0.5),
        "admission_ms_p95": pct(admission, 0.95),
        "first_text_missing": first_text.count(None),
        "first_partial_ms_p50": pct(partials, 0.5),
        "first_partial_ms_p95": pct(partials, 0.95),
        "first_text_ms_p50": pct(first_text, 0.5),
        "first_text_ms_p95": pct(first_text, 0.95),
        "first_text_over_budget": over_budget,
        "latency_budget_ms": budget_ms,
        "total_ms_p50": pct(totals, 0.5),
        "total_ms_p95": pct(totals, 0.95),
        "errors": errors,
    }


def self_test(manifest: dict) -> int:
    """Negative control: deliberately corrupted transcripts must fail metrics."""
    ref = normalize_tokens("the quick brown fox jumps over kubernetes and containerd")
    glossary = ["Kubernetes", "containerd"]
    wv = manifest.get("wrong_variants", {})
    cases = [
        ("perfect", "the quick brown fox jumps over kubernetes and containerd", True, 0),
        ("missing_word", "the quick brown fox jumps over kubernetes", False, 0),
        ("wrong_term_swap", "the quick brown fox jumps over kubernetes and container", False, 1),
        ("extra_word", "the quick brown fox jumps over kubernetes and containerd now", False, 0),
    ]
    ok = True
    for name, pred_text, expect_zero, expect_wrong in cases:
        pred = normalize_tokens(pred_text)
        ops, wer, align_counts, matched = align(ref, pred)
        zero = pred == ref
        tm = score_terms(ref, pred, ops, matched, glossary, wv)
        good = (zero == expect_zero and tm["term_wrong_swaps"] == expect_wrong)
        ok = ok and good
        print(json.dumps({"self_test": name, "zero_edit": zero, "wer": round(wer, 3), "wrong_swaps": tm["term_wrong_swaps"], "ok": good}))
    return 0 if ok else 1


SCORER = "minimum-word-edits+term-occurrences/v3"


def score_transcript(case, raw_text, pred_tokens, glossary, wrong_variants):
    ref_tokens, phrase = reference_tokens(case)
    ops, wer, align_counts, matched = align(ref_tokens, pred_tokens)
    raw_tokens = normalize_tokens(raw_text)
    occurrences = len(phrase_occurrences(ref_tokens, phrase))

    def retained(tokens):
        return len(phrase_occurrences(tokens, phrase)) >= occurrences if phrase else None

    zero_edit = pred_tokens == ref_tokens
    terms = score_terms(ref_tokens, pred_tokens, ops, matched, glossary, wrong_variants)
    if raw_tokens == pred_tokens:
        wer_raw, align_raw, terms_raw = wer, align_counts, terms
    else:
        ops_raw, wer_raw, align_raw, matched_raw = align(ref_tokens, raw_tokens)
        terms_raw = score_terms(ref_tokens, raw_tokens, ops_raw, matched_raw, glossary, wrong_variants)
    sentences = case.get("sentences") or [case["reference"]]
    cov = sentence_coverage(sentences, pred_tokens, ops)
    cutoff = detect_cutoff(ref_tokens, ops, sentences, cov)
    return {
        "reference_words": len(ref_tokens),
        "ref_words": len(ref_tokens),
        "wer": round(wer, 4),
        "wer_raw_before_second_pass": round(wer_raw, 4),
        "zero_edit": zero_edit,
        "zero_edit_raw_before_second_pass": raw_tokens == ref_tokens,
        "required_phrase_present": retained(pred_tokens),
        "required_phrase_present_raw": retained(raw_tokens),
        "alignment": align_counts,
        "alignment_raw_before_second_pass": align_raw,
        **terms,
        "term_correct_raw_before_second_pass": terms_raw["term_correct"],
        "term_wrong_swaps_raw_before_second_pass": terms_raw["term_wrong_swaps"],
        "sentence_coverage": cov,
        "cutoff_detected": cutoff,
    }


def rescore(manifest, digest, source):
    """Reevaluate the archived cohort only. Never imply fresh inference."""
    archived = json.loads(source)
    if archived.get("schema") != "audio-tools.dictation-benchmark-result/v1":
        raise ValueError("expected a dictation benchmark result")
    if archived.get("manifest_sha256") != digest:
        raise ValueError("archive and reference manifest hashes differ")
    cases = {}
    for group in manifest["sets"]:
        for case in group["cases"]:
            key = group["id"], case["id"]
            if key in cases:
                raise ValueError(f"duplicate reference {key}")
            cases[key] = case
    glossary = manifest.get("glossary", [])
    variants = manifest.get("wrong_variants", {})
    seen = set()
    rows = []
    for record in archived["cases"]:
        key = record["set_id"], record["id"]
        if key in seen or key not in cases:
            raise ValueError(f"duplicate or unknown recording {key}")
        seen.add(key)
        if archived.get("segment_separation_requested") and record["tts"].get("segment_separation_requested") is not True:
            raise ValueError("missing segment separation request in archived observation")
        metrics = score_observation(cases[key], record["tts"], record["edited_text"], glossary, variants)
        rows.append({"set_id": key[0], "id": key[1], "tts": record["tts"], **metrics})
    if not rows or len(rows) != archived["overall"]["cases"]:
        raise ValueError("empty or incomplete archive")
    overall = aggregate(rows, glossary, variants, float(manifest.get("lane_bar_zero_edit_rate", 0.7)),
                        float(manifest.get("latency_budget", {}).get("first_partial_ms_p95", 1000)))
    for row in rows:
        del row["tts"]
    return {"schema": "audio-tools.dictation-rescore/v1", "scorer": SCORER,
            "manifest_sha256": digest, "archive_sha256": hashlib.sha256(source).hexdigest(),
            "overall": overall, "cases": rows}


ATTEMPT_FIELDS = ("admission_ms", "first_partial_ms", "first_segment_ms", "first_text_ms",
                  "done_ms", "total_ms", "exit_code", "timed_out", "stream_complete", "response_valid",
                  "segment_separation_requested", "segment_separation_acknowledged",
                  "speaker_rejections", "speaker_policies", "speaker_fallback_used", "other_text_exposed")
OBSERVATION_FIELDS = (*ATTEMPT_FIELDS, "text", "provider_id", "model_id", "segment_count", "partial_count",
                      "segment_texts", "attempts", "previous_attempts", "stderr_tail")
TRANSIENT_ERRORS = ("no_serviceable_engine", "unavailable:", "no local audio-tools api",
                    "connection refused", "http status 505", "http status 502", "http status 503",
                    "audio-tools is stopped", "scenario lifecycle status: stopped",
                    "no eligible provider for the session")


def run_attempts(runner, case, audio_path, args):
    # Keep per-attempt clocks separate. A warm retry must not erase a cold
    # failure or imply that its latency includes the backoff.
    previous = []
    while True:
        run = runner(args.binary, case, audio_path, args, args.timeout)
        attempt = len(previous) + 1
        cause = next((m for m in TRANSIENT_ERRORS if m in run["stderr_tail"].lower()), None)
        if not run["exit_code"] or attempt >= args.max_attempts or not cause:
            return dict(run, attempts=attempt, previous_attempts=previous)
        delay = min(15, 4 * attempt)
        previous.append({**{k: run[k] for k in ATTEMPT_FIELDS if k in run},
                         "reason": cause, "backoff_ms": delay * 1000})
        time.sleep(delay)


def checked_audio(root, case):
    if not absent_speaker(case):
        reference_tokens(case)
    path = root / case["set_id"] / case["audio"]
    if not path.is_file():
        path = root / case["audio"]
    if not path.is_file():
        raise ValueError(f"missing audio {path}")
    if "sha256" in case:
        with path.open("rb") as stream:
            if hashlib.file_digest(stream, "sha256").hexdigest() != case["sha256"]:
                raise ValueError(f"audio hash mismatch for {path}")
    return path


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--manifest", required=True)
    ap.add_argument("--rescore", type=Path, help="Score a saved result against its matching manifest without inference")
    ap.add_argument("--route", choices=["stream", "unary"], default="stream")
    ap.add_argument("--sets", default="", help="comma-separated set ids (default all)")
    ap.add_argument("--case", default="", help="only a single case id")
    ap.add_argument("--binary", default=DEFAULT_BIN)
    ap.add_argument("--engine", default="")
    ap.add_argument("--segment-separation", action="store_true",
                    help="Require confirmed final-segment separation on --route stream --engine whisper-local")
    ap.add_argument("--initial-prompt", default="")
    ap.add_argument("--initial-prompt-file", default="")
    ap.add_argument("--chunk-bytes", default="")
    ap.add_argument("--realtime", action="store_true", help="pace stream chunks at real-time playback cadence")
    ap.add_argument("--label", default="")
    ap.add_argument("--out", default="")
    ap.add_argument("--timeout", type=float, default=300.0)
    ap.add_argument("--max-attempts", type=int, default=5)
    ap.add_argument("--self-test", action="store_true")
    args = ap.parse_args()
    if args.segment_separation and (args.route != "stream" or args.engine != "whisper-local"
                                    or args.rescore or args.self_test):
        ap.error("--segment-separation requires a live --route stream --engine whisper-local capture")

    manifest_path = Path(args.manifest).resolve()
    raw_manifest = manifest_path.read_bytes()
    manifest = json.loads(raw_manifest)
    digest = hashlib.sha256(raw_manifest).hexdigest()
    if args.rescore:
        if args.sets or args.case or args.self_test:
            ap.error("--rescore uses the archived cohort and edits")
        try:
            report = rescore(manifest, digest, args.rescore.read_bytes())
        except (ValueError, KeyError, TypeError) as error:
            ap.error(str(error))
        payload = json.dumps(report, indent=2) + "\n"
        if args.out:
            with Path(args.out).open("x") as target:
                target.write(payload)
        else:
            print(payload, end="")
        return int(report["overall"]["errors"] != 0)
    root = manifest_path.parent
    if args.self_test:
        return self_test(manifest)

    if args.initial_prompt_file:
        text = Path(args.initial_prompt_file).read_text().strip()
        if text.startswith("["):
            terms = json.loads(text)
            args.initial_prompt = "Vocabulary: " + ", ".join(terms) + "."
        else:
            args.initial_prompt = text
    glossary = manifest.get("glossary", [])
    wrong_variants = manifest.get("wrong_variants", {})
    lane_bar = float(manifest.get("lane_bar_zero_edit_rate", 0.7))
    budget_ms = float(manifest.get("latency_budget", {}).get("first_partial_ms_p95", 1000))
    wanted_sets = [s.strip() for s in args.sets.split(",") if s.strip()]
    cases = []
    for s in manifest["sets"]:
        if wanted_sets and s["id"] not in wanted_sets:
            continue
        for c in s["cases"]:
            if args.case and c["id"] != args.case:
                continue
            cc = dict(c)
            cc["set_id"] = s["id"]
            cc["set_kind"] = s["kind"]
            cases.append(cc)
    if not cases:
        print("no cases selected", file=sys.stderr)
        return 2

    if not math.isfinite(args.timeout) or args.timeout <= 0:
        ap.error("--timeout must be finite and positive")
    if args.out and Path(args.out).exists():
        ap.error("--out must name a new file")
    try:
        paths = [checked_audio(root, case) for case in cases]
    except ValueError as error:
        ap.error(str(error))
    runner = run_stream if args.route == "stream" else run_unary
    results = []
    for idx, (case, audio_path) in enumerate(zip(cases, paths, strict=True), start=1):
        run = run_attempts(runner, case, audio_path, args)
        raw_text = run["text"]
        metrics = score_observation(case, run, raw_text, glossary, wrong_variants)
        result = {
            "id": case["id"],
            "set_id": case["set_id"],
            "set_kind": case["set_kind"],
            "condition": case.get("condition"),
            "duration_ms": case.get("duration_ms"),
            "tts": {key: run[key] for key in OBSERVATION_FIELDS if key in run},
            "edited_text": raw_text,
            **metrics,
        }
        results.append(result)
        if metrics.get("no_target"):
            print(f"[{idx}/{len(cases)}] {case['id']}: abstained={metrics['abstained']} "
                  f"text_exposed={metrics['text_exposed']}", file=sys.stderr)
            continue
        print(f"[{idx}/{len(cases)}] {case['id']}: zero_edit={metrics['zero_edit']} wer={metrics['wer']:.4f} "
              f"terms={metrics['term_correct']}/{metrics['term_occurrences']} wrong={metrics['term_wrong_swaps']} "
              f"first_text_ms={run['first_text_ms']} segs={run['segment_count']}", file=sys.stderr)

    by_set = {}
    for sid in sorted({r["set_id"] for r in results}):
        sub = [r for r in results if r["set_id"] == sid]
        by_set[sid] = aggregate(sub, glossary, wrong_variants, lane_bar, budget_ms)
    overall = aggregate(results, glossary, wrong_variants, lane_bar, budget_ms)
    out = {
        "schema": "audio-tools.dictation-benchmark-result/v1",
        "scorer": SCORER,
        "capture_version": "cli-admission/v5",
        "label": args.label,
        "observed_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "manifest_path": str(manifest_path),
        "manifest_sha256": digest,
        "route": args.route,
        "engine": args.engine or "live-default",
        "segment_separation_requested": args.segment_separation,
        "initial_prompt": args.initial_prompt,
        "second_pass": "none",
        "overall": overall,
        "by_set": by_set,
        "cases": results,
    }
    if args.out:
        with Path(args.out).open("x") as target:
            target.write(json.dumps(out, indent=2) + "\n")
        print(f"wrote {args.out}", file=sys.stderr)
    else:
        print(json.dumps({k: out[k] for k in ("schema", "label", "route", "engine", "overall", "by_set")}, indent=2))
    return 0 if overall["errors"] == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
