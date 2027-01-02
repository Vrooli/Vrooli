"""A STATUS certificate's currency and its degradation (SPEC §10), and the `certify` verb.

Currency: a certificate is current when the checker (and plan kernel) that issued it is the one installed now; the
reading is computed when STATUS is read, never stored, so an upgrade needs no sweep before readers can see it.
Degradation: Lean unavailable, timed out, of the wrong version or being replaced by an install makes the certificate
`unverified`; the last verified one is kept under `last_verified` and every reader shows it. Nothing stops on it.
"""

import json
import time
from pathlib import Path

import model_verify

from .cli import Verb, topic_choice, topics_arg
from .quantities import runner
from .topic import UsageError, model_dir

OLDER = "certified by an older checker"
INSTALLING = Path(model_verify.__file__).resolve().parent.parent / ".install-in-progress"  # install_tree.py's marker
INSTALL_WINDOW = 900  # seconds a marker counts; one left behind by a crashed install expires
KEPT = ("checker_sha256", "kernel_sha256", "lean", "proof_sha256", "summary_sha256", "checked")


def identity() -> dict:
    """The installed checker, as `model_verify.attest` binds it into a receipt."""
    return {"checker_sha256": runner.sha(model_verify.checker()), "kernel_sha256": runner.sha(model_verify.KERNEL.read_bytes())}


def is_current(cert: dict, ident: dict) -> bool:
    return (cert.get("checker_sha256") == ident["checker_sha256"]
            and cert.get("kernel_sha256", ident["kernel_sha256"]) == ident["kernel_sha256"])


def installing() -> bool:
    try:
        return time.time() - INSTALLING.stat().st_mtime < INSTALL_WINDOW
    except OSError:
        return False


def receipt(summary: dict) -> dict:
    """Lean's verdict on `summary`: verified, refused (it names claims that are wrong) or unverified. Lean not running,
    a tree being replaced, or a refusal naming no failing claim (the checker itself will not compile or proves too
    little) is unverified: the tooling failed, not the claims, and nothing may stop on it."""
    if installing():
        return {"status": "unverified", "reason": "an upgrade is installing",
                "summary_sha256": runner.sha(model_verify.summary_bytes(summary))}
    out = model_verify.receipt(summary)
    if out["status"] == "refused" and not out.get("failing"):
        return {**out, "status": "unverified", "reason": f"the checker itself failed: {out['reason']}"}
    return out


def certify(previous: dict | None, computed_at: str, summary: dict) -> dict:
    """The receipt for a fresh STATUS, always carrying `at` and, unless verified, `last_verified`: the previous verified
    receipt (kept through any run of outages and refusals), or null."""
    receipt_ = receipt(summary)
    if receipt_["status"] == "verified":
        return receipt_
    old = (previous or {}).get("certificate") or {}
    kept = ({"at": previous["computed_at"], **{k: old[k] for k in KEPT if k in old}} if old.get("status") == "verified"
            else old.get("last_verified"))
    return {**receipt_, "at": computed_at, "last_verified": kept}


def reading(status: dict | None, ident: dict | None) -> dict:
    """What a reader of `status` is told: `current` (True, False, or None when the installed checker cannot be read)
    and a `label` for people; `last_verified` when the certificate is not verified."""
    cert = (status or {}).get("certificate") or {}
    state = cert.get("status") or "none"

    def current(c: dict):
        return None if ident is None else is_current(c, ident)

    out = {"status": state, "current": False, "checker_sha256": cert.get("checker_sha256"), "label": "no certificate"}
    if state == "verified":
        out["current"] = current(cert)
        out["label"] = ("verified" if out["current"] else OLDER if out["current"] is False else "verified; the installed checker is unreadable")
        return out
    if state in ("refused", "unverified"):
        last = cert.get("last_verified")
        if last:
            out["last_verified"] = {**last, "current": current(last)}
        was = "never verified before" if not last else (
            f"last verified {last['at']} by " + ("the current checker" if out["last_verified"]["current"] else "an older checker"))
        out["label"] = (f"Lean refused this status ({cert.get('reason', '')}); {was}" if state == "refused" else
                        f"unverified since {cert.get('at', '?')} ({cert.get('reason', 'Lean did not run')}); {was}")
    return out


def stored(path: Path) -> dict | None:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


def read_status(path: Path) -> dict | None:
    """STATUS.json with `certificate.current` filled in for the installed checker: the one read the desk and the
    steward use."""
    status = stored(path)
    if status is not None:
        try:
            ident = identity()
        except (model_verify.VerificationError, OSError):
            ident = None
        status["certificate"] = {**(status.get("certificate") or {}), "current": reading(status, ident)["current"]}
    return status


def explain_reading(topic_dir: Path) -> tuple[dict, list[str]]:
    """The certificate reading `explain` carries and the line it prints when the certificate is not current."""
    status = stored(topic_dir / "STATUS.json")
    try:
        ident = identity()
    except (model_verify.VerificationError, OSError):
        ident = None
    read = reading(status, ident)
    return read, ([] if status is None or read["current"] else [f"certificate: {read['label']}"])


def stale(home: Path, topics: list[str]) -> dict:
    ident = identity()
    rows = []
    for name in topics:
        read = reading(stored(model_dir(home, name) / "STATUS.json"), ident)
        if read["current"] is not True:
            rows.append({"topic": name, **{k: v for k, v in read.items() if k != "current"}})
    return {"checker": ident, "topics": len(topics), "stale": rows}


def run(home: Path, args) -> tuple[int, dict]:
    if args.shadow:
        from . import shadow
        return shadow.run(home, args, topics_arg(home, args))
    return 0, stale(home, topics_arg(home, args))


def arguments(parser) -> None:
    topic_choice(parser)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--stale", action="store_true", help="list the topics whose STATUS needs recertifying (read-only)")
    mode.add_argument("--shadow", type=Path, metavar="TREE",
                      help="run the candidate research-coordination TREE over the topics and list the claims that would change")
    parser.add_argument("--jobs", type=int, default=4, help="candidate runs at once (--shadow)")
    parser.add_argument("--keep", type=Path, help="keep the candidate's STATUS files and SHADOW.md/.json in DIR (--shadow)")


def show(result: dict) -> None:
    if "candidate" in result:
        from . import shadow
        print(shadow.markdown(result))
        return
    rows = result["stale"]
    print(f"{len(rows)} of {result['topics']} topics need recertifying; checker {result['checker']['checker_sha256'][:12]}")
    for label in dict.fromkeys(r["label"] for r in rows):
        print(f"{label}: {', '.join(r['topic'] for r in rows if r['label'] == label)}")
    if rows:
        print("Recertify one with `model.py status --topic T`; each run is safe while research runs.")


VERBS = (Verb("certify", arguments, run, show),)
