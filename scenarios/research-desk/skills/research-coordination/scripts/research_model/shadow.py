"""`certify --shadow TREE`: the upgrade review. The candidate tree's own evaluator and checker run over each topic into a
scratch folder (`status --out`; the topics are never written) and are compared with what the installed evaluator says
now, so every difference is the tree's and none is the day's. Time-stamps and the receipt are not claims."""

import json
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import model_verify

from .status import compute
from .topic import UsageError

NOT_CLAIMS = ("computed_at", "certificate")
BLOCKING = ("refused", "unverified", "weaker", "error")  # a candidate that cannot certify a topic installs for none
RUN_SECONDS = 1800
SHOWN = 12  # changes per topic in the Markdown; the JSON has all of them


def _key(rows: list):
    ids = [r.get("id") for r in rows if isinstance(r, dict)]
    return ids if len(ids) == len(rows) and all(isinstance(i, str) for i in ids) and len(set(ids)) == len(ids) else None


def diff(old, new, path: str = "") -> list[dict]:
    """Paths whose value differs; lists of rows with unique ids compare by id, other lists as sets of rows."""
    if isinstance(old, dict) and isinstance(new, dict):
        return [c for k in sorted(set(old) | set(new)) for c in
                (diff(old[k], new[k], f"{path}.{k}" if path else k) if k in old and k in new else
                 [{"path": f"{path}.{k}" if path else k, "kind": "removed" if k in old else "added",
                   "old": old.get(k), "new": new.get(k)}])]
    if isinstance(old, list) and isinstance(new, list):
        ko, kn = _key(old), _key(new)
        if ko and kn:
            a, b = dict(zip(ko, old)), dict(zip(kn, new))
            return [c for k in [*ko, *(k for k in kn if k not in a)] for c in
                    (diff(a[k], b[k], f"{path}[{k}]") if k in a and k in b else
                     [{"path": f"{path}[{k}]", "kind": "removed" if k in a else "added", "old": a.get(k), "new": b.get(k)}])]
        dump = lambda rows: [json.dumps(r, sort_keys=True) for r in rows]
        gone, came = [r for r in dump(old) if r not in dump(new)], [r for r in dump(new) if r not in dump(old)]
        if gone or came:
            return [{"path": path, "kind": "changed", "old": [json.loads(r) for r in gone], "new": [json.loads(r) for r in came]}]
        return [] if old == new else [{"path": path, "kind": "reordered", "old": None, "new": None}]
    return [] if old == new else [{"path": path, "kind": "changed", "old": old, "new": new}]


def claims(status: dict) -> dict:
    return {k: v for k, v in json.loads(json.dumps(status)).items() if k not in NOT_CLAIMS}


def candidate_script(tree: Path) -> Path:
    for path in (tree / "scripts" / "model.py", tree / "model.py"):
        if path.is_file():
            return path
    raise UsageError(f"{tree} has no scripts/model.py: give a research-coordination tree")


def candidate_status(script: Path, home: Path, topic: str, scratch: Path) -> tuple[dict | None, str]:
    """(STATUS the candidate wrote, why not)."""
    try:
        proc = subprocess.run([sys.executable, "-I", "-B", str(script), "status", "--home", str(home), "--topic", topic,
                               "--out", str(scratch), "--json"], capture_output=True, text=True, timeout=RUN_SECONDS)
    except subprocess.TimeoutExpired:
        return None, f"the candidate did not finish in {RUN_SECONDS}s"
    path = scratch / topic / "STATUS.json"
    if not path.is_file():
        return None, (proc.stdout.strip() or proc.stderr.strip() or f"exit {proc.returncode}")[-400:]
    return json.loads(path.read_text(encoding="utf-8")), ""


def one(home: Path, script: Path, topic: str, scratch: Path) -> dict:
    row = {"topic": topic}
    installed_topic, installed, _ = compute(home, topic, certify=False)
    if installed is None:
        return {**row, "state": "error", "why": "the installed evaluator refuses the model: " + "; ".join(installed_topic.problems)[:300]}
    new, why = candidate_status(script, home, topic, scratch)
    if new is None:
        return {**row, "state": "error", "why": f"the candidate wrote no STATUS: {why}"}
    cert = new.get("certificate") or {}
    changes = diff(claims(installed), claims(new))
    proved = set(cert.get("theorems") or model_verify.THEOREMS)  # a refusal names none: nothing to compare
    lost, gained = sorted(set(model_verify.THEOREMS) - proved), sorted(proved - set(model_verify.THEOREMS))
    state = ("refused" if cert.get("status") == "refused" else "unverified" if cert.get("status") != "verified"
             else "weaker" if lost else "changed" if changes else "same")
    was = ((json.loads(path.read_text(encoding="utf-8")) if (path := installed_topic.dir / "STATUS.json").is_file() else {})
           .get("certificate") or {}).get("status")
    return {**row, "state": state, "was": was, "changes": changes, "certificate": {"status": cert.get("status"), "reason": cert.get("reason"),
            "checker_sha256": cert.get("checker_sha256"), "theorems_removed": lost, "theorems_added": gained}}


def run(home: Path, args, topics: list[str]) -> tuple[int, dict]:
    script = candidate_script(args.shadow)
    with tempfile.TemporaryDirectory(prefix="shadow-") as tmp:
        scratch = args.keep or Path(tmp)
        scratch.mkdir(parents=True, exist_ok=True)
        with ThreadPoolExecutor(max_workers=max(1, args.jobs)) as pool:
            rows = list(pool.map(lambda t: one(home, script, t, scratch), topics))
        result = {"candidate": str(args.shadow.resolve()), "topics": rows,
                  "checkers": sorted({r["certificate"]["checker_sha256"] for r in rows if r.get("certificate", {}).get("checker_sha256")}),
                  "counts": {s: sum(1 for r in rows if r["state"] == s) for s in sorted({r["state"] for r in rows})},
                  "blocking": [r["topic"] for r in rows if r["state"] in BLOCKING],
                  "regressed": [r["topic"] for r in rows if r["state"] in BLOCKING and r.get("was") == "verified"]}
        if args.keep:
            (scratch / "SHADOW.json").write_text(json.dumps(result, indent=2, ensure_ascii=False, default=str) + "\n", encoding="utf-8")
            (scratch / "SHADOW.md").write_text(markdown(result) + "\n", encoding="utf-8")
    return (0 if set(result["counts"]) <= {"same"} else 1), result


def _value(v) -> str:
    text = json.dumps(v, ensure_ascii=False, default=str)
    return text if len(text) <= 80 else text[:77] + "..."


def markdown(result: dict) -> str:
    counts = ", ".join(f"{n} {s}" for s, n in result["counts"].items())
    lines = [f"# Upgrade review: {result['candidate']}", ""]
    if result["blocking"]:
        lines += [f"**DO NOT INSTALL.** The candidate cannot certify {len(result['blocking'])} topic(s)"
                  + (f"; {len(result['regressed'])} had a verified certificate: {', '.join(result['regressed'][:8])}" if result["regressed"] else "")
                  + ". Fix the candidate; never edit the installed checker in place.", ""]
    lines += [
             f"{len(result['topics'])} topics: {counts}. Candidate checker {', '.join(c[:12] for c in result['checkers']) or 'none'}. "
             "`same` = identical claims and a verified certificate; `changed` = claims differ (review each); `weaker` = the candidate "
             "proves fewer theorems than the installed certificate; `refused`/`unverified`/`error` = the candidate cannot certify that topic.", ""]
    for r in result["topics"]:
        if r["state"] == "same":
            continue
        lines.append(f"## {r['topic']} — {r['state']}")
        if r["state"] == "error":
            lines.append(f"- {r['why']}")
            continue
        cert = r["certificate"]
        if cert["status"] != "verified":
            lines.append(f"- certificate {cert['status']}: {cert.get('reason') or ''}")
        if cert["theorems_removed"]:
            lines.append(f"- theorems no longer proved: {', '.join(cert['theorems_removed'])}")
        if cert["theorems_added"]:
            lines.append(f"- theorems added: {', '.join(cert['theorems_added'])}")
        for c in r["changes"][:SHOWN]:
            lines.append(f"- `{c['path']}` {c['kind']}: {_value(c['old'])} -> {_value(c['new'])}")
        if len(r["changes"]) > SHOWN:
            lines.append(f"- ... {len(r['changes']) - SHOWN} more claim changes (`--json` or `--keep DIR` has all)")
    return "\n".join(lines).rstrip()
