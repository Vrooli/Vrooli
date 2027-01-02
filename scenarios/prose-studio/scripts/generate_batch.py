#!/usr/bin/env python3
"""Generate a batch of Prose Studio deliverables from one manifest.

A manifest is a JSON object:

    {
      "outdir": "/tmp/opencode/batch",       # optional
      "jobs": [
        {"id": "a", "mode": "document", "profile_key": "prose-studio/blog-3b1b",
         "title": "...", "outline": [{"intent": "...", "summary": "...", "target_words": 300}]},
        {"id": "b", "mode": "generate", "profile_key": "prose-studio/in-this-town-script",
         "query": "Premise: ..."}
      ]
    }

`document` jobs run the section-composed path (full long-form); `generate` jobs
run a single measured candidate. Each result is written to `<outdir>/<id>.md`
and a `<outdir>/manifest.json` records the outcome. The runner talks only to the
scenario's Connect JSON API over HTTP; it needs no credentials and no shell.
"""

from __future__ import annotations

import argparse
import json
import re
import sys
import time
import urllib.request
from pathlib import Path

API = "http://localhost:19323"
DOC_URL = API + "/vrooli.prose_studio.v1.prose.ProseStudioService/CreateDocument"
GEN_URL = API + "/vrooli.prose_studio.v1.prose.ProseStudioService/Generate"

# Sentence boundary: terminal punctuation, any closing quotes, whitespace, an
# opener. Numbers are already written as words in a script, so a period is a
# full stop. The boundary is rewritten to a newline.
_SENTENCE_BOUNDARY = re.compile(r'([.!?]["\'\u201d\u2019]*)\s+(?=[A-Z0-9"\'\u201c\u2018])')


def reflow_script(text: str) -> str:
    """Rewrite prose as a spoken script: one sentence per line, beats kept apart.

    The section path writes connected paragraphs; a video script reads one
    sentence per line, each line one shot. Blank lines (the beat breaks) are
    preserved as stanzas.
    """
    blocks = [block for block in re.split(r"\n\s*\n", text.strip()) if block.strip()]
    out = []
    for block in blocks:
        flat = " ".join(block.split())
        out.append(_SENTENCE_BOUNDARY.sub(r"\1\n", flat).strip())
    return "\n\n".join(out)


class BatchError(RuntimeError):
    """A user-facing batch contract failure."""


def build_payload(job: dict) -> tuple[str, dict]:
    mode = job.get("mode", "document")
    if mode == "document":
        doc = {k: job[k] for k in ("id", "profile_key", "title", "outline") if k in job}
        if not doc.get("profile_key") or not doc.get("title"):
            raise BatchError(f"document job {job.get('id')} needs profile_key and title")
        return DOC_URL, {"document": doc}
    if mode == "generate":
        if not job.get("profile_key") or not job.get("query"):
            raise BatchError(f"generate job {job.get('id')} needs profile_key and query")
        return GEN_URL, {"profile_key": job["profile_key"], "query": job["query"], "include_candidates": True}
    raise BatchError(f"job {job.get('id')} has unknown mode {mode!r}")


def extract_text(mode: str, response: dict) -> str:
    if "code" in response and "message" in response:
        raise BatchError(f"{response['code']}: {response['message']}")
    if mode == "document":
        doc = response.get("document", response)
        return (doc.get("assembledText") or "").strip()
    candidates = response.get("candidates") or []
    for candidate in candidates:
        text = (candidate.get("text") or "").strip()
        if text:
            return text
    return ""


def post(url: str, payload: dict, timeout: int) -> dict:
    request = urllib.request.Request(url, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=timeout) as response:
        return json.load(response)


def resolve_outdir(manifest: dict, owner: str | None, runtime_home: str | None) -> Path:
    if manifest.get("outdir"):
        return Path(manifest["outdir"]).expanduser()
    if owner:
        return Path(owner).expanduser() / "deliverables" / "_drafts"
    if runtime_home:
        return Path(runtime_home).expanduser() / "data" / "vrooli" / "prose-studio" / "deliverables" / "_drafts"
    raise BatchError("set manifest.outdir, or pass --owner <scenario data dir> / --runtime-home <home>; "
                     "a batch must write to the owner's storage, never an ad-hoc temporary directory")


def run(manifest: dict, timeout: int, owner: str | None = None, runtime_home: str | None = None) -> list[dict]:
    outdir = resolve_outdir(manifest, owner, runtime_home)
    outdir.mkdir(parents=True, exist_ok=True)
    results = []
    for job in manifest.get("jobs", []):
        mode = job.get("mode", "document")
        started = time.time()
        record = {"id": job.get("id"), "mode": mode, "profile_key": job.get("profile_key")}
        try:
            url, payload = build_payload(job)
            text = extract_text(mode, post(url, payload, timeout))
            if not text:
                raise BatchError("empty output")
            if job.get("format") == "script":
                text = reflow_script(text)
            (outdir / f"{job['id']}.md").write_text(text)
            record.update(status="ok", words=len(text.split()), seconds=round(time.time() - started))
        except Exception as exc:  # noqa: BLE001 - report and continue the batch
            record.update(status="failed", error=str(exc), seconds=round(time.time() - started))
        results.append(record)
        print(f"{record['id']}\t{record['status']}\t{record.get('words', '')}w\t{record['seconds']}s", flush=True)
    (outdir / "manifest.json").write_text(json.dumps({"results": results}, indent=1))
    return results


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Generate a batch of Prose Studio deliverables")
    parser.add_argument("--manifest", required=True, help="batch manifest JSON")
    parser.add_argument("--owner", help="scenario data dir; defaults the outdir under it")
    parser.add_argument("--runtime-home", help="runtime home; resolves <home>/data/vrooli/prose-studio")
    parser.add_argument("--timeout", type=int, default=900)
    args = parser.parse_args(argv)
    results = run(json.loads(Path(args.manifest).read_text()), args.timeout, args.owner, args.runtime_home)
    failed = [r for r in results if r["status"] != "ok"]
    print(f"{len(results) - len(failed)}/{len(results)} ok")
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
