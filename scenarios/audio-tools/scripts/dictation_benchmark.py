#!/usr/bin/env python3
"""Reusable dictation benchmark harness for the audio-tools evidence loop.

Runs a frozen benchmark manifest through the real audio-tools STT surface
(streaming CLI or unary CLI), computes direct dictation measures from the
DICTATE rubric (zero-edit rate, normalized WER, term correctness, wrong swaps,
cut-off coverage, first-partial latency), optionally applies a constrained
glossary second pass, and writes a JSON observation file.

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
import statistics
import hashlib
import json
import os
import re
import subprocess
import sys
import time
from pathlib import Path

from dictation_alignment import align as word_alignment

DEFAULT_BIN = os.environ.get("AUDIO_TOOLS_BIN", "audio-tools")
APOSTROPHES = "\u2019\u2018`"


def normalize_tokens(text: str) -> list[str]:
    text = text or ""
    for ch in APOSTROPHES:
        text = text.replace(ch, "'")
    text = text.lower()
    # Keep letters, digits and intra-word apostrophes; everything else separates.
    text = re.sub(r"[^a-z0-9']+", " ", text)
    toks = [t.strip("'") for t in text.split()]
    return [t for t in toks if t]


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


def apply_second_pass(text: str, glossary: list[str], wrong_variants: dict):
    """Constrained glossary cleanup: replace declared wrong variants with their
    canonical glossary term only. No insertion, deletion or other rewrite, and
    never touch an occurrence already matching a canonical glossary term."""
    matches = list(re.finditer(r"[A-Za-z0-9']+", text))
    words = [re.sub(r"[^a-z0-9']+", "", m.group(0).lower()) for m in matches]
    spans = [(m.start(), m.end()) for m in matches]
    n = len(words)
    protected = [False] * n
    canon_tokens = sorted({tuple(normalize_tokens(g)) for g in glossary if normalize_tokens(g)}, key=len, reverse=True)
    for ct in canon_tokens:
        k = len(ct)
        for i in range(0, n - k + 1):
            if not any(protected[i:i + k]) and tuple(words[i:i + k]) == ct:
                for j in range(i, i + k):
                    protected[j] = True
    variants = []
    for canon, vs in (wrong_variants or {}).items():
        canon_norm = " ".join(normalize_tokens(canon))
        if not canon_norm:
            continue
        for v in vs:
            vt = tuple(normalize_tokens(v))
            if vt:
                variants.append((vt, canon_norm, canon))
    variants.sort(key=lambda x: len(x[0]), reverse=True)
    edits = []
    replacements = []
    i = 0
    while i < n:
        if protected[i]:
            i += 1
            continue
        hit = None
        for vt, canon_norm, canon_label in variants:
            k = len(vt)
            if i + k <= n and tuple(words[i:i + k]) == vt:
                hit = (vt, canon_norm, canon_label, k)
                break
        if hit:
            vt, canon_norm, canon_label, k = hit
            start, end = spans[i][0], spans[i + k - 1][1]
            replacements.append((start, end, canon_norm, " ".join(vt), canon_label, text[start:end]))
            i += k
        else:
            i += 1
    out = text
    for start, end, canon_norm, variant_str, canon_label, before in reversed(replacements):
        out = out[:start] + canon_norm + out[end:]
        edits.append({"variant": variant_str, "canonical": canon_label, "before": before})
    edits.reverse()
    return out, edits

# ---------------------------------------------------------------------------
# Glossary second pass v3: conservative lexical/phonetic repair with an
# English-word guard and wrong-swap audit. Keeps v2 available for reproduction.
# ---------------------------------------------------------------------------

DEFAULT_LEXICON_PATHS = (
    "/usr/share/dict/words",
    "/usr/share/dict/american-english",
)

# Ordinary function words that may appear in a declared multi-token wrong
# variant (for example Otter's "ought to"): a span made only of these words
# is treated as normal prose and is never force-rewritten to a glossary term.
COMMON_FUNCTION_WORDS = frozenset("""
a about above after again against all am an and any are as at be because been before being below
between both but by can could did do does doing down during each few for from further had has have
having he her here hers herself him himself his how i if in into is it its itself just me more most
my myself no nor not now of off on once only or other our ours ourselves out over own same she should
so some such than that the their theirs them themselves then there these they this those through to
too under until up very was we were what when where which while who whom why will with would you
your yours yourself yourselves ought must shall may might cannot yes
""".split())


def _concat_norm(text: str) -> str:
    return "".join(re.findall(r"[a-z0-9]+", (text or "").lower()))


def _edit_distance(a: str, b: str) -> int:
    dp = list(range(len(b) + 1))
    for i, ca in enumerate(a, 1):
        ndp = [i]
        for j, cb in enumerate(b, 1):
            ndp.append(min(dp[j] + 1, ndp[-1] + 1, dp[j - 1] + (ca != cb)))
        dp = ndp
    return dp[-1]


def load_lexicon(path: str = "") -> tuple[set[str], dict]:
    """Load a host English-word lexicon for the conservative v3 guard.

    A single ordinary dictionary word may still be a genuine spoken word; v3
    never rewrites one unless it is a declared wrong variant. The lexicon and
    its sha256 are recorded in every result so the guard is inspectable.
    """
    candidates = [path] if path else list(DEFAULT_LEXICON_PATHS)
    for candidate in candidates:
        p = Path(candidate)
        if not p.is_file():
            continue
        raw = p.read_bytes()
        words = {w.strip().lower() for w in raw.decode("utf-8", "replace").splitlines() if w.strip()}
        return words, {
            "path": str(p),
            "sha256": hashlib.sha256(raw).hexdigest(),
            "words": len(words),
        }
    raise RuntimeError(f"no English lexicon found at {candidates}; pass --lexicon")


def unwrap_midword_breaks(text: str) -> str:
    """Join line-wrap breaks that fall directly between two word characters.

    Whisper emits hard newlines at display widths; a newline between letters
    (``hands\nhake``) is a display wrap, not a word boundary. Newlines that
    separate words have whitespace on at least one side and are left alone.
    """
    return re.sub(r"(?<=[A-Za-z0-9])\n(?=[A-Za-z0-9])", "", text)


ORDINARY_DETERMINERS = frozenset("""
a an the his her its our their my your this that these those some any no every each
""".split())


def ordinary_dictionary_variant_is_term_mention(
    text: str,
    spans: list[tuple[int, int]],
    toks: list[str],
    i: int,
    k: int,
    glossary_words: set[str],
) -> bool:
    """Conservative lexical/context decision for a dictionary-word variant.

    A single ordinary English word that also happens to be a declared misheard
    variant of a technical term is only rewritten when the *syntax* marks it as
    a term mention: a comma list next to another glossary term, a conjunction
    ``<glossary> and <variant>`` at a clause edge, or a contrastive
    ``<variant>, not <glossary>``. Ordinary noun/verb uses (determiner or
    possessive before, another glossary word as a pre-modifier such as
    "Docker container", or a following determiner such as "grant the release")
    are never rewritten. This keeps wrong-swap controls intact.
    """
    n = len(toks)
    prev_raw_tok = toks[i - 1] if i > 0 else ""
    next_raw_tok = toks[i + k] if i + k < n else ""
    sep_before = text[spans[i - 1][1]:spans[i][0]] if i > 0 else ""
    sep_after = text[spans[i + k - 1][1]:spans[i + k][0]] if i + k < n else ""
    prev_gloss = prev_raw_tok in glossary_words
    next_gloss = next_raw_tok in glossary_words

    # Ordinary determiner/possessive context is never a technical term mention.
    if prev_raw_tok in ORDINARY_DETERMINERS or next_raw_tok in ORDINARY_DETERMINERS:
        return False
    # Direct glossary pre-modifier with plain whitespace ("Docker container")
    # is a noun compound, not the technical term.
    if prev_gloss and re.fullmatch(r"\s+", sep_before or ""):
        return False

    # 1) comma list next to another glossary term: "Containerd, Grant, Ollama"
    if (prev_gloss and "," in sep_before) or (next_gloss and "," in sep_after):
        return True
    # 2) glossary conjunction at a clause edge: "PostgreSQL and grant."
    if i >= 2 and toks[i - 1] == "and" and toks[i - 2] in glossary_words:
        and_gap = text[spans[i - 2][1]:spans[i][0]]
        if re.fullmatch(r"\s+and\s+", and_gap or "", re.IGNORECASE):
            if not next_raw_tok or re.search(r"[.?!,;:]", sep_after or "") or next_gloss:
                return True
    # 3) contrastive technical phrase: "uses container, not Docker"
    if i + k + 1 < n and toks[i + k] == "not" and toks[i + k + 1] in glossary_words:
        if "," in (sep_after or ""):
            return True
    return False


def apply_second_pass_v3(
    text: str,
    glossary: list[str],
    wrong_variants: dict,
    lexicon: set[str],
    map_dictionary_declared_variants: bool = False,
    context_variants: bool = False,
):
    """Conservative glossary cleanup (v3).

    1. Unwrap display line breaks inside words (no letters changed).
    2. Canonical glossary term: when adjacent tokens concatenate to a
       canonical term (case/space/case-insensitive), rewrite that span to the
       canonical spelling (e.g. ``web socket`` -> ``WebSocket``,
       ``whisper flow`` -> ``WhisperFlow``).
    3. Declared wrong variant: rewrite a matching span when its concatenated
       normalized form is declared. A single ordinary English dictionary word
       is skipped by default, because replacing live English words such as
       ``container`` or ``wrist`` with technical terms is an unverifiable
       sense change (wrong-swap risk); ``map_dictionary_declared_variants``
       re-enables it for comparative measurement only.
    4. Unique conservative fuzzy match: when a span is NOT an English word
       (e.g. ``Libypus``, ``from peg``, ``Think Hat``, ``CRANT``) and exactly
       one glossary term is within edit-distance bounds, repair it. Spans with
       two matching candidates, ordinary words, or loose similarity are left
       untouched.
    """
    text = unwrap_midword_breaks(text)
    matches = list(re.finditer(r"[A-Za-z0-9']+", text))
    spans = [(m.start(), m.end()) for m in matches]
    raw_tokens = [m.group(0) for m in matches]
    toks = [re.sub(r"[^a-z0-9]+", "", t.lower()) for t in raw_tokens]
    n = len(toks)

    canons = []
    for g in glossary:
        nt = normalize_tokens(g)
        if nt:
            canons.append({"norm": "".join(nt), "label": g, "tokens": nt})
    canons.sort(key=lambda c: (len(c["norm"]), len(c["tokens"])), reverse=True)

    glossary_words = set()
    for g in glossary:
        glossary_words.update(normalize_tokens(g))

    vmap = {}
    for canon, variants in (wrong_variants or {}).items():
        cn = _concat_norm(canon)
        if not cn:
            continue
        label = next((g for g in glossary if _concat_norm(g) == cn), canon)
        for variant in variants:
            vt = normalize_tokens(variant)
            if vt:
                vmap.setdefault("".join(vt), (cn, label))

    edits = []
    i = 0
    while i < n:
        # 1) canonical glossary term (reshape spacing/case only when tokenization differs)
        best = None
        for k in range(1, 4):
            if i + k > n:
                break
            sn = "".join(toks[i:i + k])
            if not sn:
                continue
            span_tokens = toks[i:i + k]
            for c in canons:
                if sn == c["norm"]:
                    kind = "canon_ok" if span_tokens == c["tokens"] else "canon_reshape"
                    cand = (i, k, c["label"], kind, c, raw_tokens[i:i + k])
                    if best is None or (len(c["norm"]), k) > (len(best[4]["norm"]), best[1]):
                        best = cand
        if best:
            i, k, label, kind, c, rt = best
            if kind == "canon_reshape":
                start, end = spans[i][0], spans[i + k - 1][1]
                edits.append({
                    "start": start, "end": end, "before": text[start:end],
                    "after": label, "canonical": label, "variant": text[start:end],
                    "kind": "canon_reshape", "norm": c["norm"],
                })
            i += k
            continue

        # 2) declared wrong variant
        vhit = None
        for k in range(1, 4):
            if i + k > n:
                break
            sn = "".join(toks[i:i + k])
            if sn in vmap:
                cn, label = vmap[sn]
                if k == 1 and sn in lexicon and not map_dictionary_declared_variants:
                    if not (context_variants and ordinary_dictionary_variant_is_term_mention(
                        text, spans, toks, i, k, glossary_words
                    )):
                        continue
                if k > 1 and all(toks[t] in COMMON_FUNCTION_WORDS for t in range(i, i + k)) and not map_dictionary_declared_variants:
                    continue
                if vhit is None or len(sn) > len(vhit[3]):
                    vhit = (i, k, label, sn, raw_tokens[i:i + k], cn)
        if vhit:
            i, k, label, rt, _raw_variant, cn = vhit
            start, end = spans[i][0], spans[i + k - 1][1]
            edits.append({
                "start": start, "end": end, "before": text[start:end],
                "after": label, "canonical": label, "variant": text[start:end],
                "kind": "declared", "norm": cn,
            })
            i += k
            continue

        # 3) unique conservative fuzzy match on non-dictionary spans; v4 also
        # allows a dictionary-word span when syntax marks it a term mention
        # (so grant/gRant -> Qdrant in a term list or glossary conjunction,
        # while ordinary grant/container/wrist uses remain untouched).
        fhit = None
        for k in range(1, 4):
            if i + k > n:
                break
            sn = "".join(toks[i:i + k])
            if not sn:
                continue
            if sn in lexicon:
                if not (context_variants and k == 1 and ordinary_dictionary_variant_is_term_mention(
                    text, spans, toks, i, k, glossary_words
                )):
                    continue
            if k > 1 and any(len(toks[t]) < 3 for t in range(i, i + k)):
                continue
            passing = []
            for c in canons:
                cn = c["norm"]
                if min(len(sn), len(cn)) < 5:
                    continue
                if abs(len(sn) - len(cn)) > (1 if k > 1 else 2):
                    continue
                d = _edit_distance(sn, cn)
                ratio = 1 - d / max(len(sn), len(cn))
                maxd = 1 if max(len(sn), len(cn)) <= 5 else 2
                threshold = 0.66 if len(cn) >= 5 else 0.70
                if d <= maxd and ratio >= threshold:
                    passing.append((ratio, c, d))
            if len(passing) == 1:
                ratio, c, d = passing[0]
                cand = (i, k, c["label"], "fuzzy", c, raw_tokens[i:i + k], d, ratio)
                if fhit is None or (ratio, -k) > (fhit[7], -fhit[1]):
                    fhit = cand
        if fhit:
            i, k, label, kind, c, rt, d, ratio = fhit
            start, end = spans[i][0], spans[i + k - 1][1]
            edits.append({
                "start": start, "end": end, "before": text[start:end],
                "after": label, "canonical": label, "variant": text[start:end],
                "kind": "fuzzy", "norm": c["norm"], "distance": d, "similarity": round(ratio, 3),
            })
            i += k
            continue
        i += 1

    out = text
    for e in sorted(edits, key=lambda x: x["start"], reverse=True):
        out = out[:e["start"]] + e["after"] + out[e["end"]:]
    return out, edits


def apply_second_pass_v4(
    text: str,
    glossary: list[str],
    wrong_variants: dict,
    lexicon: set[str],
    map_dictionary_declared_variants: bool = False,
):
    """v3 plus syntax-gated repair of dictionary-word declared variants.

    Dictionary words that collide with a technical term (grant/Qdrant,
    container/containerd, wrist/REST) stay untouched unless the surrounding
    syntax marks a term mention (comma list, glossary conjunction at clause
    edge, or contrastive "X, not Y"). Wrong-swap controls are negative
    controls in the harness self-test.
    """
    return apply_second_pass_v3(
        text, glossary, wrong_variants, lexicon,
        map_dictionary_declared_variants=map_dictionary_declared_variants,
        context_variants=True,
    )


def run_stream(binary: str, case: dict, audio_path: Path, args, timeout: float):
    cmd = [binary, "stt", "transcribe-stream", "--file", str(audio_path), "--json"]
    if args.engine:
        cmd += ["--engine", args.engine]
    if args.initial_prompt:
        cmd += ["--initial-prompt", args.initial_prompt]
    if args.chunk_bytes:
        cmd += ["--chunk-bytes", str(args.chunk_bytes)]
    if args.realtime:
        cmd += ["--realtime"]
    t0 = time.monotonic()
    proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1)
    events = []
    t_first_partial = None
    t_first_segment = None
    t_done = None
    timed_out = False
    try:
        assert proc.stdout is not None
        for line in proc.stdout:
            ts = (time.monotonic() - t0) * 1000.0
            line = line.strip()
            if not line:
                continue
            try:
                ev = json.loads(line)
            except json.JSONDecodeError:
                events.append({"t_ms": round(ts, 1), "raw": line[:200]})
                continue
            events.append({"t_ms": round(ts, 1), "event": ev})
            if "partial" in ev and t_first_partial is None:
                t_first_partial = ts
            if "segment" in ev and t_first_segment is None:
                t_first_segment = ts
            if "done" in ev:
                t_done = ts
        rc = proc.wait(timeout=max(1.0, timeout - (time.monotonic() - t0)))
    except subprocess.TimeoutExpired:
        proc.kill()
        timed_out = True
        rc = -9
    stderr = proc.stderr.read() if proc.stderr else ""
    total_ms = (time.monotonic() - t0) * 1000.0
    partials = [e["event"]["partial"].get("text", "") for e in events if isinstance(e.get("event"), dict) and "partial" in e["event"]]
    segments = [e["event"]["segment"] for e in events if isinstance(e.get("event"), dict) and "segment" in e["event"]]
    done = next((e["event"]["done"] for e in events if isinstance(e.get("event"), dict) and "done" in e["event"]), None)
    status = next((e["event"]["session_status"] for e in events if isinstance(e.get("event"), dict) and "session_status" in e["event"]), None)
    if done and done.get("final_text"):
        text = done["final_text"]
    elif segments:
        text = " ".join(s.get("text", "") for s in segments)
    else:
        text = ""
    model_id = (done or {}).get("model_id") or (segments[-1].get("model_id") if segments else None)
    provider_id = (done or {}).get("provider_id") or (status or {}).get("provider_id")
    return {
        "text": text,
        "provider_id": provider_id,
        "model_id": model_id,
        "segment_count": len(segments),
        "partial_count": len(partials),
        "partials": partials,
        "segment_texts": [s.get("text", "") for s in segments],
        "first_partial_ms": round(t_first_partial, 1) if t_first_partial is not None else None,
        "first_segment_ms": round(t_first_segment, 1) if t_first_segment is not None else None,
        "first_text_ms": round(min(x for x in (t_first_partial, t_first_segment) if x is not None), 1) if (t_first_partial is not None or t_first_segment is not None) else None,
        "done_ms": round(t_done, 1) if t_done is not None else None,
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
    if args.initial_prompt:
        cmd += ["--initial-prompt", args.initial_prompt]
    t0 = time.monotonic()
    try:
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
        total_ms = (time.monotonic() - t0) * 1000.0
        out = {}
        try:
            out = json.loads(r.stdout)
        except Exception:
            out = {}
        text = out.get("text", "")
        return {
            "text": text,
            "provider_id": out.get("provider_id"),
            "model_id": out.get("model_id"),
            "segment_count": 1 if text else 0,
            "partial_count": 0,
            "partials": [],
            "segment_texts": [text] if text else [],
            "first_partial_ms": None,
            "first_segment_ms": round(total_ms, 1),
            "first_text_ms": round(total_ms, 1),
            "done_ms": round(total_ms, 1),
            "total_ms": round(total_ms, 1),
            "exit_code": r.returncode,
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


def aggregate(results: list[dict], glossary: list[str], wrong_variants: dict, lane_bar: float, budget_ms: float):
    n = len(results)
    if n == 0:
        return {"cases": 0}
    zero = sum(1 for r in results if r["zero_edit"])
    wers = [r["wer"] for r in results]
    term_occ = sum(r["term_occurrences"] for r in results)
    term_correct = sum(r["term_correct"] for r in results)
    term_wrong = sum(r["term_wrong_swaps"] for r in results)
    term_missed = sum(r["term_missed"] for r in results)
    term_inserted = sum(r["term_inserted_unexpected"] for r in results)
    cutoffs = sum(1 for r in results if r["cutoff_detected"])
    first_text = [r["tts"]["first_text_ms"] for r in results]
    partials = [r["tts"]["first_partial_ms"] for r in results]
    totals = [r["tts"]["total_ms"] for r in results]
    missing_words = sum(r["alignment"]["deletions"] + r["alignment"]["substitutions"] + r["alignment"]["insertions"] for r in results)
    ref_words = sum(r["ref_words"] for r in results)
    over_budget = sum(1 for v in first_text if v is not None and v > budget_ms)
    return {
        "cases": n,
        "zero_edit_count": zero,
        "zero_edit_rate": round(zero / n, 4),
        "lane_bar": lane_bar,
        "meets_lane_bar": (zero / n) >= lane_bar,
        "mean_wer": round(sum(wers) / n, 4),
        "median_wer": round(statistics.median(wers), 4),
        "corpus_wer": round(missing_words / ref_words, 4) if ref_words else None,
        "term_occurrences": term_occ,
        "term_correct": term_correct,
        "term_correct_rate": round(term_correct / term_occ, 4) if term_occ else None,
        "wrong_swaps": term_wrong,
        "term_missed": term_missed,
        "term_inserted_unexpected": term_inserted,
        "cutoff_clips": cutoffs,
        "first_partial_ms_p50": pct(partials, 0.5),
        "first_partial_ms_p95": pct(partials, 0.95),
        "first_text_ms_p50": pct(first_text, 0.5),
        "first_text_ms_p95": pct(first_text, 0.95),
        "first_text_over_budget": over_budget,
        "latency_budget_ms": budget_ms,
        "total_ms_p50": pct(totals, 0.5),
        "total_ms_p95": pct(totals, 0.95),
        "errors": sum(1 for r in results if r["tts"]["exit_code"] != 0 or r["tts"]["timed_out"]),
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
    # Second pass negative control: a declared variant is fixed, while a
    # correct term is never touched and an undeclared word is never altered.
    fixed, edits = apply_second_pass("the kubernetes and container stay", glossary, {"containerd": ["container"]})
    good = fixed == "the kubernetes and containerd stay" and len(edits) == 1
    ok = ok and good
    print(json.dumps({"self_test": "second_pass_fix", "out": fixed, "edits": edits, "ok": good}))
    untouched, edits2 = apply_second_pass("the kubernetes and containerd are fine", glossary, {"containerd": ["container"]})
    good2 = untouched == "the kubernetes and containerd are fine" and edits2 == []
    ok = ok and good2
    print(json.dumps({"self_test": "second_pass_no_false_edit", "out": untouched, "ok": good2}))
    # v3 negative/positive controls: join a display wrap, reshape a glossary
    # phrase, fuzzy-fix a unique non-word near-miss, and never rewrite clear
    # ordinary dictionary words like container/grant/wrist.
    lexicon = {"kubernetes", "containerd", "container", "grant", "wrist", "rest", "web", "socket", "the", "and", "is", "fine", "on"}
    wrapped = "the kubernetes and containerd are fine on the\nweb socket"
    unwrapped = unwrap_midword_breaks(wrapped)
    good3 = unwrapped == "the kubernetes and containerd are fine on theweb socket"
    ok = ok and good3
    print(json.dumps({"self_test": "v3_midword_wrap_join", "out": unwrapped, "ok": good3}))
    v3glossary = ["Kubernetes", "containerd", "WebSocket", "Qdrant", "REST"]
    v3variants = {"containerd": ["container"], "rest": ["wrist"], "qdrant": ["crant"]}
    fixed3, edits3 = apply_second_pass_v3("the kubernetes container uses web socket and crant", v3glossary, v3variants, lexicon)
    good3a = fixed3 == "the kubernetes container uses WebSocket and Qdrant" and len(edits3) == 2
    ok = ok and good3a
    print(json.dumps({"self_test": "v3_conservative_repair", "out": fixed3, "edits": edits3, "ok": good3a}))
    safe3, edits3b = apply_second_pass_v3("the container is fine and grant the wrist", v3glossary, v3variants, lexicon)
    good3b = safe3 == "the container is fine and grant the wrist" and edits3b == []
    ok = ok and good3b
    print(json.dumps({"self_test": "v3_dictionary_word_wrong_swap_guard", "out": safe3, "ok": good3b}))
    prose3, edits3c = apply_second_pass_v3("with an education which ought to have ensured me", v3glossary, {"otter": ["ought to"]}, lexicon)
    good3c = prose3 == "with an education which ought to have ensured me" and edits3c == []
    ok = ok and good3c
    print(json.dumps({"self_test": "v3_common_phrase_wrong_swap_guard", "out": prose3, "ok": good3c}))
    # v4 context controls: dictionary-word variants are rewritten only when
    # syntax marks a term mention (comma list / glossary conjunction /
    # contrastive phrase), never in ordinary noun or verb uses.
    v4glossary = ["Kubernetes", "containerd", "Docker", "Hetzner", "PostgreSQL", "Qdrant", "Ollama", "REST"]
    v4variants = {"containerd": ["container"], "qdrant": ["grant", "gRant", "crant"], "rest": ["wrist"]}
    v4lex = lexicon | {"qdrant", "qdrant", "docker", "hetzner", "postgresql", "ollama", "rest", "grant", "wrist", "container", "restarted", "release", "log", "clean", "uses", "not"}
    list_fix, list_edits = apply_second_pass_v4("PostgreSQL, Kubernetes, Containerd, gRant, Ollama, NumPy", v4glossary, v4variants, v4lex)
    good4a = list_fix == "PostgreSQL, Kubernetes, Containerd, Qdrant, Ollama, NumPy" and len(list_edits) == 1
    ok = ok and good4a
    print(json.dumps({"self_test": "v4_list_context_repair", "out": list_fix, "edits": list_edits, "ok": good4a}))
    conj_fix, conj_edits = apply_second_pass_v4("the Hetzner cluster with PostgreSQL and grant.", v4glossary, v4variants, v4lex)
    good4b = conj_fix == "the Hetzner cluster with PostgreSQL and Qdrant." and len(conj_edits) == 1
    ok = ok and good4b
    print(json.dumps({"self_test": "v4_glossary_conjunction_repair", "out": conj_fix, "ok": good4b}))
    contrast_fix, contrast_edits = apply_second_pass_v4("the Kubernetes scheduler uses container, not Docker, on Hetzner", v4glossary, v4variants, v4lex)
    good4c = contrast_fix == "the Kubernetes scheduler uses containerd, not Docker, on Hetzner" and len(contrast_edits) == 1
    ok = ok and good4c
    print(json.dumps({"self_test": "v4_contrast_context_repair", "out": contrast_fix, "ok": good4c}))
    safe4, edits4 = apply_second_pass_v4("The Docker container restarted after the image update. So grant the release once the container log is clean. He hurt his wrist while rowing.", v4glossary, v4variants, v4lex)
    good4d = safe4 == "The Docker container restarted after the image update. So grant the release once the container log is clean. He hurt his wrist while rowing." and edits4 == []
    ok = ok and good4d
    print(json.dumps({"self_test": "v4_dictionary_wrong_swap_controls_untouched", "out": safe4, "ok": good4d}))
    return 0 if ok else 1


SCORER = "minimum-word-edits+term-occurrences/v2"


def score_transcript(case, raw_text, pred_tokens, glossary, wrong_variants):
    ref_tokens = normalize_tokens(case["reference"])
    ops, wer, align_counts, matched = align(ref_tokens, pred_tokens)
    raw_tokens = normalize_tokens(raw_text)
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
        metrics = score_transcript(cases[key], record["tts"]["text"],
                                   normalize_tokens(record["edited_text"]), glossary, variants)
        rows.append({"set_id": key[0], "id": key[1], "tts": record["tts"], **metrics})
    if not rows or len(rows) != archived["overall"]["cases"]:
        raise ValueError("empty or incomplete archive")
    overall = aggregate(rows, glossary, variants, manifest.get("lane_bar_zero_edit_rate", 0.7),
                        manifest.get("latency_budget", {}).get("first_partial_ms_p95", 1000))
    for row in rows:
        del row["tts"]
    return {"schema": "audio-tools.dictation-rescore/v1", "scorer": SCORER,
            "manifest_sha256": digest, "archive_sha256": hashlib.sha256(source).hexdigest(),
            "overall": overall, "cases": rows}


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--manifest", required=True)
    ap.add_argument("--rescore", type=Path, help="Score a saved result against its matching manifest without inference")
    ap.add_argument("--route", choices=["stream", "unary"], default="stream")
    ap.add_argument("--sets", default="", help="comma-separated set ids (default all)")
    ap.add_argument("--case", default="", help="only a single case id")
    ap.add_argument("--binary", default=DEFAULT_BIN)
    ap.add_argument("--engine", default="")
    ap.add_argument("--initial-prompt", default="")
    ap.add_argument("--initial-prompt-file", default="")
    ap.add_argument("--chunk-bytes", default="")
    ap.add_argument("--realtime", action="store_true", help="pace stream chunks at real-time playback cadence")
    ap.add_argument("--second-pass", choices=["none", "glossary", "glossary-v3", "glossary-v4", "glossary-v3-aggressive"], default="none")
    ap.add_argument("--lexicon", default="", help="English dictionary path for glossary-v3 (default /usr/share/dict/words)")
    ap.add_argument("--label", default="")
    ap.add_argument("--out", default="")
    ap.add_argument("--timeout", type=float, default=300.0)
    ap.add_argument("--max-attempts", type=int, default=5)
    ap.add_argument("--self-test", action="store_true")
    args = ap.parse_args()

    manifest_path = Path(args.manifest).resolve()
    raw_manifest = manifest_path.read_bytes()
    manifest = json.loads(raw_manifest)
    digest = hashlib.sha256(raw_manifest).hexdigest()
    if args.rescore:
        if args.sets or args.case or args.self_test or args.second_pass != "none":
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
    lexicon_obj = None
    if args.second_pass in ("glossary-v3", "glossary-v4", "glossary-v3-aggressive"):
        lexicon_obj, lexicon_info = load_lexicon(args.lexicon)
    else:
        lexicon_info = None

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

    runner = run_stream if args.route == "stream" else run_unary
    results = []
    for idx, case in enumerate(cases, start=1):
        audio_path = root / case["set_id"] / case["audio"]
        if not audio_path.exists():
            audio_path = root / case["audio"]
        if not audio_path.exists():
            raise SystemExit(f"missing audio {audio_path}")
        run = runner(args.binary, case, audio_path, args, args.timeout)
        attempts = 1
        transient_markers = (
            "no_serviceable_engine", "unavailable:", "no local audio-tools api",
            "connection refused", "http status 505", "http status 502", "http status 503",
            "audio-tools is stopped", "scenario lifecycle status: stopped",
            "no eligible provider for the session",
        )
        while (
            run["exit_code"] != 0
            and attempts < args.max_attempts
            and any(m in run.get("stderr_tail", "").lower() for m in transient_markers)
        ):
            time.sleep(min(15.0, 4.0 * attempts))
            run = runner(args.binary, case, audio_path, args, args.timeout)
            attempts += 1
        run["attempts"] = attempts
        raw_text = run["text"]
        edited_text = raw_text
        edits = []
        edit_base = raw_text
        midword_joins = 0
        if args.second_pass == "glossary":
            edited_text, edits = apply_second_pass(raw_text, glossary, wrong_variants)
        elif args.second_pass in ("glossary-v3", "glossary-v4", "glossary-v3-aggressive"):
            unwrapped = unwrap_midword_breaks(raw_text)
            midword_joins = len(raw_text) - len(unwrapped)
            edit_base = unwrapped
            if args.second_pass == "glossary-v4":
                edited_text, edits = apply_second_pass_v4(raw_text, glossary, wrong_variants, lexicon_obj)
            else:
                edited_text, edits = apply_second_pass_v3(
                    raw_text, glossary, wrong_variants, lexicon_obj,
                    map_dictionary_declared_variants=(args.second_pass == "glossary-v3-aggressive"),
                )
        pred_tokens = normalize_tokens(edited_text)
        metrics = score_transcript(case, raw_text, pred_tokens, glossary, wrong_variants)
        ref_tokens = normalize_tokens(case["reference"])
        # Classify second-pass edits against the reference by re-scoring the
        # canonical phrase: a true fix restores a reference phrase; anything
        # else is an unjustified change / wrong swap.
        edit_audit = []
        if edits or midword_joins:
            before_tokens = normalize_tokens(edit_base)
            after_tokens = pred_tokens
            for e in edits:
                canon_toks = normalize_tokens(e["canonical"])
                variant_toks = normalize_tokens(e.get("before", e["variant"]))
                # Count reference occurrences of the canonical phrase.
                ref_has_canon = len(phrase_occurrences(ref_tokens, canon_toks)) > 0
                before_has_variant = len(phrase_occurrences(before_tokens, variant_toks)) > 0
                after_has_canon = len(phrase_occurrences(after_tokens, canon_toks)) > 0
                # wrong swap if the reference actually contains the before text
                # (i.e., the speaker said the other word) while we replaced it.
                ref_has_variant = len(phrase_occurrences(ref_tokens, variant_toks)) > 0
                wrong_swap = bool(ref_has_variant and not ref_has_canon)
                justified = bool(ref_has_canon and before_has_variant and after_has_canon and not wrong_swap)
                edit_audit.append({
                    **e,
                    "justified_term_fix": justified,
                    "wrong_swap": wrong_swap,
                })
        result = {
            "id": case["id"],
            "set_id": case["set_id"],
            "set_kind": case["set_kind"],
            "condition": case.get("condition"),
            "duration_ms": case.get("duration_ms"),
            "tts": {
                "text": raw_text,
                "provider_id": run["provider_id"],
                "model_id": run["model_id"],
                "segment_count": run["segment_count"],
                "partial_count": run["partial_count"],
                "segment_texts": run["segment_texts"],
                "first_partial_ms": run["first_partial_ms"],
                "first_segment_ms": run["first_segment_ms"],
                "first_text_ms": run["first_text_ms"],
                "done_ms": run["done_ms"],
                "total_ms": run["total_ms"],
                "exit_code": run["exit_code"],
                "timed_out": run["timed_out"],
                "attempts": run.get("attempts", 1),
                "stderr_tail": run["stderr_tail"],
            },
            "edited_text": edited_text,
            "edits": edits,
            "edit_audit": edit_audit,
            "midword_join_chars": midword_joins,
            **metrics,
        }
        results.append(result)
        print(f"[{idx}/{len(cases)}] {case['id']}: zero_edit={metrics['zero_edit']} wer={metrics['wer']:.4f} "
              f"terms={metrics['term_correct']}/{metrics['term_occurrences']} wrong={metrics['term_wrong_swaps']} "
              f"first_text_ms={run['first_text_ms']} segs={run['segment_count']}", file=sys.stderr)

    by_set = {}
    for sid in sorted({r["set_id"] for r in results}):
        sub = [r for r in results if r["set_id"] == sid]
        by_set[sid] = aggregate(sub, glossary, wrong_variants, lane_bar, budget_ms)
    overall = aggregate(results, glossary, wrong_variants, lane_bar, budget_ms)
    # Second-pass edit audit summary
    edit_summary = None
    if args.second_pass != "none":
        all_audits = [a for r in results for a in r["edit_audit"]]
        edit_summary = {
            "edits": len(all_audits),
            "justified_term_fixes": sum(1 for a in all_audits if a["justified_term_fix"]),
            "wrong_swaps_caused": sum(1 for a in all_audits if a["wrong_swap"]),
            "unjustified_changes": sum(1 for a in all_audits if not a["justified_term_fix"] and not a["wrong_swap"]),
        }
    out = {
        "schema": "audio-tools.dictation-benchmark-result/v1",
        "scorer": SCORER,
        "label": args.label,
        "observed_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "manifest_path": str(manifest_path),
        "manifest_sha256": digest,
        "route": args.route,
        "engine": args.engine or "live-default",
        "initial_prompt": args.initial_prompt,
        "second_pass": args.second_pass,
        "second_pass_lexicon": lexicon_info,
        "overall": overall,
        "by_set": by_set,
        "edit_audit_summary": edit_summary,
        "cases": results,
    }
    if args.out:
        Path(args.out).write_text(json.dumps(out, indent=2) + "\n")
        print(f"wrote {args.out}", file=sys.stderr)
    else:
        print(json.dumps({k: out[k] for k in ("schema", "label", "route", "engine", "overall", "by_set", "edit_audit_summary")}, indent=2))
    return 0 if overall["errors"] == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
