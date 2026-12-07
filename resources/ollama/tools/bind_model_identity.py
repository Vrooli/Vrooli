#!/usr/bin/env python3
"""Bind an installed Ollama model's rights and runtime identity.

Pulling a model installs weights; it does not create the policy facts the
gateway requires before local inference. A model whose policy entry has no
`runtime_identity` (or whose rights are still `unknown`) is refused with
"runtime artifact identity binding is missing or does not match current Ollama
inventory". This tool records those facts in one reviewed step instead of a
hand edit:

  * reads the live `/api/tags` digest for the model;
  * records the license, evidence revision, lineage and obligations;
  * binds `runtime_identity` to the exact live digest;
  * writes atomically, then validates with the owning CLI and rolls back if the
    policy no longer loads.

It never invents evidence: the caller must supply a license, a license URL and
an immutable source revision. It refuses a model that is not already declared in
`models` (onboarding a new model is a separate catalog decision).

Usage:
  bind_model_identity.py --model huihui_ai/granite4.1-abliterated:8b \
    --license Apache-2.0 \
    --license-url https://huggingface.co/ibm-granite/granite-4.1-8b/blob/<rev>/README.md \
    --license-revision <40-or-64-hex> \
    --lineage upstream_model:ibm-granite/granite-4.1-8b:<rev> \
    --obligation "retain the supplied Apache License 2.0 text and NOTICE" \
    --dry-run
"""

from __future__ import annotations

import argparse
import datetime as _dt
import json
import os
import shutil
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

DEFAULT_TRIGGERS = [
    "license_source_revision_changed",
    "artifact_revision_changed",
    "business_context_changed",
    "use_changed",
]
CLASSIFICATIONS = {
    "unrestricted",
    "conditional",
    "behavioral_restrictions",
    "prohibited",
    "unknown",
}


def hexish(value: str, lengths: tuple[int, ...]) -> bool:
    value = value.strip().removeprefix("sha256:")
    if len(value) not in lengths:
        return False
    try:
        bytes.fromhex(value)
    except ValueError:
        return False
    return True


def parse_lineage(values: list[str]) -> list[dict[str, str]]:
    out = []
    for raw in values:
        parts = raw.split(":", 2)
        if len(parts) != 3 or not all(part.strip() for part in parts):
            raise SystemExit(f"--lineage must be kind:identity:revision, got {raw!r}")
        kind, identity, revision = (part.strip() for part in parts)
        out.append({"kind": kind, "identity": identity, "revision": revision})
    return out


def default_policy_path() -> Path:
    env = os.environ.get("OLLAMA_MODEL_POLICY_PATH", "").strip()
    if env:
        return Path(env)
    here = Path(__file__).resolve()
    for parent in here.parents:
        candidate = parent / "resources" / "ollama" / "model-policy.json"
        if candidate.is_file():
            return candidate
        candidate = parent / "model-policy.json"
        if candidate.is_file():
            return candidate
    raise SystemExit("cannot locate model-policy.json; pass --policy")


def live_digest(base_url: str, model: str) -> str:
    url = base_url.rstrip("/") + "/api/tags"
    with urllib.request.urlopen(url, timeout=15) as response:
        payload = json.load(response)
    for entry in payload.get("models", []):
        if entry.get("name") == model:
            digest = entry.get("digest", "")
            if hexish(digest, (64,)):
                return digest.strip().removeprefix("sha256:")
    raise SystemExit(f"model {model!r} is not installed (no /api/tags entry)")


def validate_with_cli(policy_path: Path) -> tuple[bool, str]:
    cli = shutil.which("resource-ollama") or str(Path.home() / ".vrooli" / "bin" / "resource-ollama")
    if not Path(cli).is_file():
        return False, f"validator not found: {cli}"
    env = dict(os.environ)
    env["OLLAMA_MODEL_POLICY_PATH"] = str(policy_path)
    proc = subprocess.run([cli, "policy", "models", "--json"], capture_output=True, text=True, env=env)
    if proc.returncode != 0:
        return False, (proc.stderr or proc.stdout).strip()
    return True, "ok"


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Bind an installed Ollama model's rights and runtime identity")
    parser.add_argument("--model", required=True)
    parser.add_argument("--license", required=True, help="SPDX license id, e.g. Apache-2.0")
    parser.add_argument("--license-url", required=True, help="URL of the license/README at the pinned revision")
    parser.add_argument("--license-revision", required=True, help="Immutable 40- or 64-hex source revision")
    parser.add_argument("--classification", default="unrestricted", choices=sorted(CLASSIFICATIONS))
    parser.add_argument("--lineage", action="append", default=[], help="kind:identity:revision (repeatable)")
    parser.add_argument("--obligation", action="append", default=[], help="Retained obligation (repeatable)")
    parser.add_argument("--review-trigger", action="append", default=[], help="Override the default trigger set")
    parser.add_argument("--digest", default="", help="Override the live digest (default: read /api/tags)")
    parser.add_argument("--policy", default="", help="Policy file (default: repo resource or OLLAMA_MODEL_POLICY_PATH)")
    parser.add_argument("--ollama-url", default="http://127.0.0.1:11434")
    parser.add_argument("--observed-at", default=_dt.datetime.now(_dt.timezone.utc).strftime("%Y-%m-%d"))
    parser.add_argument("--dry-run", action="store_true")
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)

    if not hexish(args.license_revision, (40, 64)):
        raise SystemExit("--license-revision must be a 40- or 64-character hex revision")
    try:
        _dt.date.fromisoformat(args.observed_at)
    except ValueError:
        raise SystemExit("--observed-at must be YYYY-MM-DD")

    policy_path = Path(args.policy) if args.policy else default_policy_path()
    if not policy_path.is_file():
        raise SystemExit(f"policy not found: {policy_path}")

    digest = args.digest.strip().removeprefix("sha256:") or live_digest(args.ollama_url, args.model)
    if not hexish(digest, (64,)):
        raise SystemExit("digest must be a 64-character hex Ollama contents digest")

    # Python dicts preserve file order, so loading and dumping keeps the rest of
    # the policy byte-stable except for the model entry we change.
    policy = json.loads(policy_path.read_text(encoding="utf-8"))
    models = policy.get("models") or {}
    if args.model not in models:
        raise SystemExit(
            f"model {args.model!r} is not declared in {policy_path}; add the catalog entry first"
        )

    artifact_id = f"registry.ollama.ai/library/{args.model}"
    revision = f"ollama-manifest:sha256:{digest}"
    triggers = args.review_trigger or DEFAULT_TRIGGERS
    rights = {
        "artifact_id": artifact_id,
        "classification": args.classification,
        "evidence": {
            "observed_at": args.observed_at,
            "revision": args.license_revision.strip().removeprefix("sha256:"),
            "sha256": "",
            "url": args.license_url,
        },
        "license_id": args.license,
        "lineage": parse_lineage(args.lineage),
        "obligations": args.obligation,
        "review_triggers": triggers,
        "revision": revision,
        "sha256": digest,
    }
    runtime_identity = {
        "provider": "ollama",
        "model": args.model,
        "artifact_id": artifact_id,
        "artifact_revision": revision,
        "digest_kind": "ollama_model_contents",
        "digest": digest,
        "source": "ollama /api/tags",
        "observed_at": args.observed_at,
    }

    updated = dict(policy)
    updated["models"] = dict(models)
    entry = dict(models[args.model])
    entry["rights"] = rights
    entry["runtime_identity"] = runtime_identity
    updated["models"][args.model] = entry

    result = {
        "model": args.model,
        "policy": str(policy_path),
        "digest": digest,
        "license": args.license,
        "classification": args.classification,
        "revision": revision,
        "dry_run": args.dry_run,
    }
    if args.dry_run:
        result["rights"] = rights
        result["runtime_identity"] = runtime_identity
        print(json.dumps(result, indent=2) if args.json else f"would bind {args.model} -> {digest}")
        return 0

    backup = policy_path.with_suffix(policy_path.suffix + ".bind-backup")
    shutil.copy2(policy_path, backup)
    tmp_fd, tmp_name = tempfile.mkstemp(dir=str(policy_path.parent), prefix=".model-policy-", suffix=".json")
    try:
        with os.fdopen(tmp_fd, "w", encoding="utf-8") as handle:
            json.dump(updated, handle, indent=2)
            handle.write("\n")
        os.replace(tmp_name, policy_path)
        ok, detail = validate_with_cli(policy_path)
        if not ok:
            shutil.copy2(backup, policy_path)
            raise SystemExit(f"policy validation failed; rolled back: {detail}")
    except BaseException:
        if Path(tmp_name).exists():
            Path(tmp_name).unlink()
        raise
    finally:
        if backup.exists():
            backup.unlink()

    if args.json:
        print(json.dumps(result, indent=2))
    else:
        print(f"bound {args.model}")
        print(f"  digest     {digest}")
        print(f"  license    {args.license} ({args.classification})")
        print(f"  revision   {revision}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
