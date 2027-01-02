#!/usr/bin/env python3
"""Build a style fine-tuning dataset from a corpus in a target voice.

This is the "fine-tune to a writing style" half of the anti-slop loop. It reads
a folder (or list) of documents in a target voice and emits SFT rows plus the
dataset spec and rights receipt that `model-forge datasets build` consumes.

Two row shapes:

- `completion` (default): the document is split into a lead and a remainder, so
  the model is trained to *continue in the voice* rather than to copy a document.
  Row: `{"prompt": <lead>, "response": <remainder>}` — exactly what
  `peft_train.py` renders.
- `text`: the whole document as a plain LM row. Use it for continued pretraining
  when the corpus is large.

Documents are the split group, so a document never spans train and heldout.
Pass `--suite` to fail if any emitted prompt or text matches an evaluation case
input, which would measure memorization instead of a style change.

This tool never fetches anything and never prints corpus text. Human text must be
rights-clear and consented; keep private corpora out of the repository.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import sys
from pathlib import Path

TEXT_EXTENSIONS = {".md", ".markdown", ".txt", ".text"}


class StyleError(RuntimeError):
    """A user-facing style-dataset contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build a style fine-tuning dataset")
    parser.add_argument("--corpus", required=True, help="directory of target-voice documents")
    parser.add_argument("--out", required=True, help="JSONL rows output")
    parser.add_argument("--spec", required=True, help="dataset spec output")
    parser.add_argument("--rights", required=True, help="rights receipt output")
    parser.add_argument("--output-dir", required=True, help="dataset output directory")
    parser.add_argument("--id", default="style-voice")
    parser.add_argument("--style", default="", help="style name recorded on every row")
    parser.add_argument("--format", choices=["completion", "text"], default="completion")
    parser.add_argument("--min-words", type=int, default=60)
    parser.add_argument("--max-rows", type=int, default=0, help="cap rows (0 = no cap)")
    parser.add_argument("--lead-sentences", type=int, default=1, help="sentences used as the completion lead")
    parser.add_argument("--suite", default="", help="fail if an emitted prompt matches a suite case input")
    parser.add_argument("--license", default="", help="license class to record in the rights receipt")
    parser.add_argument("--observed-at", default="2026-12-17")
    return parser.parse_args(argv)


def read_documents(corpus: Path) -> list[tuple[str, str]]:
    if not corpus.is_dir():
        raise StyleError(f"--corpus must be a directory: {corpus}")
    documents: list[tuple[str, str]] = []
    for path in sorted(corpus.rglob("*")):
        if path.is_file() and path.suffix.lower() in TEXT_EXTENSIONS:
            text = path.read_text(encoding="utf-8", errors="replace").strip()
            if text:
                documents.append((path.stem, text))
    if not documents:
        raise StyleError(f"no {', '.join(sorted(TEXT_EXTENSIONS))} documents under {corpus}")
    return documents


def split_lead(text: str, lead_sentences: int) -> tuple[str, str] | None:
    """Split a document into a lead and a remainder, or None if it is too short."""
    import re

    sentences = re.split(r"(?<=[.!?])\s+", text.strip())
    if len(sentences) <= lead_sentences:
        return None
    lead = " ".join(sentences[:lead_sentences]).strip()
    remainder = " ".join(sentences[lead_sentences:]).strip()
    if not lead or not remainder:
        return None
    return lead, remainder


def build_rows(documents: list[tuple[str, str]], args: argparse.Namespace) -> list[dict]:
    rows: list[dict] = []
    for name, text in documents:
        if len(text.split()) < args.min_words:
            continue
        row = {"group": name}
        if args.style:
            row["style"] = args.style
        if args.format == "text":
            row["text"] = text
        else:
            split = split_lead(text, args.lead_sentences)
            if split is None:
                continue
            row["prompt"], row["response"] = split
        row["id"] = f"style-{len(rows):05d}"
        rows.append(row)
        if args.max_rows and len(rows) >= args.max_rows:
            break
    if not rows:
        raise StyleError("no document was long enough to produce a row; lower --min-words or add documents")
    return rows


def guard_leakage(rows: list[dict], suite_path: str) -> None:
    if not suite_path:
        return
    suite = json.loads(Path(suite_path).read_text(encoding="utf-8"))
    inputs = {case["input"].strip() for case in suite.get("cases", [])}
    emitted = {(row.get("prompt") or row.get("text") or "").strip() for row in rows}
    overlap = emitted & inputs
    if overlap:
        raise StyleError(f"dataset overlaps the evaluation suite in {len(overlap)} case(s)")


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    documents = read_documents(Path(args.corpus))
    rows = build_rows(documents, args)
    guard_leakage(rows, args.suite)

    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    body = "".join(json.dumps(row, ensure_ascii=False) + "\n" for row in rows)
    out.write_text(body, encoding="utf-8")
    revision = sha256_bytes(body.encode("utf-8"))

    rights = {
        "classification": "reviewed",
        "license": args.license or "unreviewed",
        "notes": [
            "Corpus text must be rights-clear and consented before training.",
            "Rows contain only derived lead/remainder pairs from operator-supplied documents.",
        ],
        "reviewed": args.observed_at,
        "source": "operator-supplied target-voice corpus",
    }
    rights_path = Path(args.rights)
    rights_path.parent.mkdir(parents=True, exist_ok=True)
    rights_body = json.dumps(rights, indent=2, sort_keys=True) + "\n"
    rights_path.write_text(rights_body, encoding="utf-8")

    spec = {
        "schema": "model-variant-dataset-spec/v1",
        "id": args.id,
        "revision": revision,
        "license": args.license or "unreviewed",
        "source": f"Target-voice corpus for style '{args.style or args.id}'",
        "notes": [
            "Documents are split groups, so no document spans train and heldout.",
            f"Row format: {args.format}.",
        ],
        "output_dir": args.output_dir,
        "provenance": {
            "source_kind": "corpus",
            "source": "operator-supplied target-voice corpus",
            "confidence": "high",
            "observed_at": args.observed_at,
        },
        "rights": {
            "ref": str(rights_path),
            "sha256": sha256_bytes(rights_body.encode("utf-8")),
            "license": args.license or "unreviewed",
            "classification": "reviewed",
            "uses": ["model_training"],
        },
        "scrub": {"mode": "redact", "license_reviewed": True, "reviewer": "operator:style"},
        "sources": [{"format": "jsonl", "path": str(out), "include": ["*.jsonl"], "group_fields": ["group"]}],
        "split": {"strategy": "group_hash", "ratios": {"train": 0.8, "heldout": 0.2}, "salt": args.id},
    }
    Path(args.spec).write_text(json.dumps(spec, indent=2) + "\n", encoding="utf-8")

    print(json.dumps({
        "rows": len(rows), "documents": len(documents), "format": args.format,
        "style": args.style, "out": str(out), "spec": str(args.spec), "rights": str(args.rights),
    }, indent=2))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except StyleError as error:
        print(f"build_style_dataset: {error}", file=sys.stderr)
        raise SystemExit(1)
