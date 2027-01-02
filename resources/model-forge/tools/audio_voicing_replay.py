"""Compare archived second decodes without giving the policy case labels."""
import argparse
import hashlib
import json
import subprocess
import sys
from pathlib import Path

from audio_gap_replay import audio
from audio_voicing import choose_draft, needs_second_decode, pitch_periodicity


def _draft(row):
    if not isinstance(row["text"], str) or type(row.get("filtered", False)) is not bool:
        raise ValueError("expected text and an optional boolean filtered flag")
    return "" if row.get("filtered") else row["text"]


def _alternatives(files, wanted):
    texts = {}
    for path, digest in files.items():
        data = Path(path).read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError(f"changed secondary observations: {path}")
        for line in data.splitlines():
            row = json.loads(line)
            if row.keys() - {"sha", "text", "duration", "seconds", "filtered"}:
                raise ValueError("expected decoder observations without labels")
            key = row["sha"]
            if key not in wanted:
                continue
            if key in texts:
                raise ValueError(f"duplicate secondary observation: {key}")
            texts[key] = _draft(row)
    missing = wanted - texts.keys()
    if missing:
        raise ValueError(f"missing secondary observation: {min(missing)}")
    return texts


def text_policy(binary, texts):
    result = subprocess.run([binary, "apply-dictation"], check=True, text=True, stdout=subprocess.PIPE,
                            input=json.dumps({"texts": texts, "text_policy": True}))
    batch = json.loads(result.stdout)
    if batch.get("text_policy") is not True or len(batch["texts"]) != len(texts):
        raise ValueError("expected one default policy decision per draft")
    return batch["texts"]


def replay(captures, routes, apply):
    """Measure pitch once per nonblank primary and share the gate across candidates."""
    if any(row.keys() - {"path", "sha", "text", "filtered"} for row in captures):
        raise ValueError("expected archived audio and decoder drafts without labels")
    primary = apply([_draft(row) for row in captures])
    scores = [pitch_periodicity(audio(Path(row["path"]), row["sha"])) if text.strip() else None
              for row, text in zip(captures, primary, strict=True)]
    results = {}
    for name, recipe in routes.items():
        threshold = recipe["threshold"]
        requested = [needs_second_decode(text, p, threshold=threshold)
                     for text, p in zip(primary, scores, strict=True)]
        wanted = {row["sha"] for row, retry in zip(captures, requested, strict=True) if retry}
        drafts = _alternatives(recipe["files"], wanted)
        filtered = dict(zip(drafts, apply(list(drafts.values())), strict=True)) if drafts else {}
        decisions = []
        for row, text, retry in zip(captures, primary, requested, strict=True):
            choice = choose_draft(text, filtered[row["sha"]]) if retry else text
            decisions.append({"text": choice, "requested": retry, "switched": choice != text})
        results[name] = decisions
    return {"primary": primary, "periodicity": scores, "routes": results}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--evidence-bin", type=Path, required=True)
    args = parser.parse_args()
    try:
        request = json.load(sys.stdin)
        print(json.dumps(replay(request["captures"], request["routes"],
                                lambda texts: text_policy(args.evidence_bin, texts)), allow_nan=False))
    except (KeyError, ValueError, OSError, subprocess.CalledProcessError) as exc:
        raise SystemExit(str(exc)) from exc
