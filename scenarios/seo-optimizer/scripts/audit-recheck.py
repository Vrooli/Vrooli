#!/usr/bin/env python3
"""Record and schedule comparable SEO Optimizer URL audits."""
import argparse
import hashlib
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.error import URLError
from urllib.parse import urlsplit
from urllib.request import Request, urlopen


REPOSITORY = Path(__file__).resolve().parents[3]


def utc_now():
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def api_url(explicit_port):
    port = explicit_port
    if port is None:
        port = int(subprocess.check_output(
            ["vrooli", "scenario", "port", "seo-optimizer", "API_PORT"],
            text=True, timeout=10, cwd=REPOSITORY,
        ).strip())
    if not 1 <= port <= 65535:
        raise ValueError("invalid SEO Optimizer API port")
    return f"http://127.0.0.1:{port}/api/seo-audit"


def get_audit(url, port):
    endpoint = api_url(port)
    request = Request(endpoint, data=json.dumps({"url": url}).encode(), method="POST",
                      headers={"Content-Type": "application/json"})
    with urlopen(request, timeout=40) as response:
        audit = json.load(response)
    if not isinstance(audit, dict) or audit.get("url") != url:
        raise ValueError("SEO Optimizer returned an invalid or mismatched audit")
    return endpoint, audit


def reported_codes(audit):
    issues = audit.get("issues") or []
    return {issue["code"] for issue in issues}


def has_global_noindex(technical):
    robots_meta = (value.split(":", 1)[1] for value in (technical.get("robots_meta") or [])
                   if value.partition(":")[0].strip().lower() == "robots")
    for value in robots_meta:
        if {"noindex", "none"} & {token.strip().lower() for token in value.split(",")}:
            return True
    for value in technical.get("robots_headers") or []:
        for token in value.lower().split(","):
            if ":" in token:
                break
            if token.strip() in {"noindex", "none"}:
                return True
    return False


def gate(audit, profile):
    technical = audit.get("technical_audit") or {}
    codes = reported_codes(audit)
    failures = codes & {"unexpected_http_status", "non_html_response", "missing_title",
                        "missing_description", "invalid_canonical", "multiple_canonicals",
                        "missing_image_alt", "fragment_destination_mismatch"}
    if (audit.get("status") != "success" or technical.get("status_code") != 200
            or "non_html_response" in codes):
        return sorted(failures | {"audit_unavailable"})
    if not technical.get("viewport_declared"):
        failures.add("missing_viewport")
    if profile == "public":
        failures |= codes & {"http_without_tls", "noindex_declared", "missing_canonical",
                             "canonical_points_elsewhere"}
    elif not has_global_noindex(technical):
        failures.add("preview_noindex_missing")
    return sorted(failures)


def write_receipt(path, receipt):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as pending:
        temporary = Path(pending.name)
        try:
            json.dump(receipt, pending, indent=2, ensure_ascii=False)
            pending.write("\n")
            pending.flush()
            # Link the completed file without replacing an existing receipt.
            os.link(temporary, path)
        finally:
            temporary.unlink()


def load_baseline(args):
    if not args.baseline:
        return None
    source = args.baseline.read_bytes()
    baseline = json.loads(source)
    if (baseline["schema_version"], baseline["url"], baseline["profile"]) != (
            1, args.url, args.profile):
        raise ValueError("baseline schema, URL and profile must match the requested check")
    if baseline["audit"] is None:
        raise ValueError("baseline must include an audit response")
    return {"path": str(args.baseline.resolve()), "sha256": hashlib.sha256(source).hexdigest(),
            "issue_codes": baseline["issue_codes"], "gate_failures": baseline["gate_failures"]}


def capture(args):
    if args.output.exists():
        raise ValueError(f"receipt already exists: {args.output}")
    baseline = load_baseline(args)
    receipt = {
        "schema_version": 1, "url": args.url, "profile": args.profile,
        "trigger": "systemd_timer" if args.timer_unit else "manual",
        "timer_unit": args.timer_unit, "systemd_invocation_id": os.environ.get("INVOCATION_ID"),
        "started_at": utc_now(), "baseline": baseline, "api_endpoint": None, "audit": None,
    }
    try:
        receipt["api_endpoint"], receipt["audit"] = get_audit(args.url, args.api_port)
        issue_codes = reported_codes(receipt["audit"])
        failures = gate(receipt["audit"], args.profile)
    except (OSError, URLError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
        receipt["error"] = str(error)
        issue_codes = set()
        failures = ["audit_unavailable"]
    receipt.update({"finished_at": utc_now(), "issue_codes": sorted(issue_codes),
                    "gate_failures": failures, "outcome": "fail" if failures else "pass"})
    if baseline and receipt["audit"] is not None and receipt["audit"].get("status") == "success" and (
            "audit_unavailable" not in failures):
        previous_codes = set(baseline["issue_codes"])
        receipt["comparison"] = {
            "new_issue_codes": sorted(issue_codes - previous_codes),
            "resolved_issue_codes": sorted(previous_codes - issue_codes),
            "unchanged_issue_codes": sorted(issue_codes & previous_codes),
            "new_gate_failures": sorted(set(failures) - set(baseline["gate_failures"])),
            "resolved_gate_failures": sorted(set(baseline["gate_failures"]) - set(failures)),
        }
    write_receipt(args.output, receipt)
    print(f"{receipt['outcome']}: {args.output}")
    return int(bool(failures))


def schedule(args):
    if args.output.exists():
        raise ValueError(f"receipt already exists: {args.output}")
    load_baseline(args)
    if re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,73}", args.unit) is None:
        raise ValueError("unit must be 1–74 letters, digits, hyphens, or underscores")
    unit = f"seo-recheck-{args.unit}"
    command = [sys.executable, str(Path(__file__).resolve()), "capture", args.url,
               "--profile", args.profile, "--output", str(args.output.resolve()),
               "--timer-unit", unit + ".timer"]
    if args.api_port is not None:
        command.extend(["--api-port", str(args.api_port)])
    if args.baseline:
        command.extend(["--baseline", str(args.baseline.resolve())])
    return subprocess.run([
        "systemd-run", "--user", "--unit", unit, "--timer-property=AccuracySec=1s",
        "--property=Type=oneshot", f"--on-active={args.after}", "--", *command,
    ], timeout=15, check=False).returncode


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="command", required=True)
    for name in ("capture", "schedule"):
        subcommand = subcommands.add_parser(name)
        subcommand.add_argument("url")
        subcommand.add_argument("--profile", choices=("preview", "public"), required=True)
        subcommand.add_argument("--output", type=Path, required=True)
        subcommand.add_argument("--baseline", type=Path)
        subcommand.add_argument("--api-port", type=int, help="explicit SEO Optimizer variant port")
        if name == "schedule":
            subcommand.add_argument("--after", required=True, help="systemd duration such as 15s or 1d")
            subcommand.add_argument("--unit", required=True, help="distinct run identifier")
        else:
            subcommand.add_argument("--timer-unit", help=argparse.SUPPRESS)
    args = parser.parse_args()
    try:
        target = urlsplit(args.url)
        if target.scheme not in ("https", "http") or not target.hostname or target.username is not None:
            raise ValueError("target must be an absolute HTTP(S) URL without user information")
        return capture(args) if args.command == "capture" else schedule(args)
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        print(str(error), file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
