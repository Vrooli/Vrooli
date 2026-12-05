#!/usr/bin/env python3
"""Run the Vrooli scholarly discovery benchmark and emit a JSON evidence record."""
import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import hashlib
import json
import math
from pathlib import Path
import re
import statistics
import time
import urllib.parse

import providers

CASES = Path(__file__).with_name("cases.json")
CUTOFFS = (1, 3, 5, 10)
PALOMAR_ID = re.compile(r"palomar-\d{4}-\d{2}-\d{2}-\d{6}(?:-v(\d+))?", re.I)
ARXIV_PATH = re.compile(r"/(?:abs|pdf|html|format|src)/(.+?)(?:\.pdf)?$")
DOI = re.compile(r"10\.\d{4,9}/\S+")
RELATED_CATEGORIES = ("neighbors", "support", "context")


def utc_now():
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def hash_bytes(raw):
    return hashlib.sha256(raw).hexdigest()


def canonical_identity(row):
    identities = set()
    declared = str(row.get("version") or "").lower().removeprefix("v")
    versions = {declared} if declared else set()

    def add_arxiv(value):
        if not providers.ARXIV_ID.fullmatch(value):
            return
        work, _, revision = value.rpartition("v")
        if revision.isdigit():
            identities.add("arxiv:" + work)
            versions.add(revision)
        else:
            identities.add("arxiv:" + value)

    def add_doi(value):
        value = re.sub(r"^(?:https?://)?(?:dx\.)?doi\.org/|^doi:\s*", "", value)
        if DOI.fullmatch(value):
            identities.add("doi:" + value)
            add_arxiv(value.removeprefix("10.48550/arxiv."))

    def add_palomar(value):
        match = PALOMAR_ID.fullmatch(value.removesuffix(".json"))
        if match:
            identities.add("palomar:" + re.sub(r"-v\d+$", "", match[0]))
            if match[1]:
                versions.add(match[1])

    for field in ("id", "url", "page", "doi", "arxiv"):
        value = str(row.get(field) or "").strip().lower()
        if not value:
            continue
        add_doi(value)
        add_arxiv(value.removeprefix("arxiv/").removeprefix("arxiv:"))
        add_palomar(value.removeprefix("palomar/"))
        if re.fullmatch(r"hexagon/\d{4}\.\d{5}(?:v\d+)?", value):
            identities.add("hexagon:" + re.sub(r"v\d+$", "", value.split("/")[1]))
        if value.startswith("formal-conjectures/"):
            identities.add("formal-conjectures:" + value.removeprefix("formal-conjectures/"))

        parsed = urllib.parse.urlsplit(value)
        host, path = parsed.hostname, urllib.parse.unquote(parsed.path.rstrip("/"))
        if not host:
            continue
        path = path.removesuffix(".git") if host == "github.com" else path
        identities.add("url:" + host + path)
        if parsed.fragment:
            identities.add("url:" + host + path + "#" + parsed.fragment)
        if host in ("arxiv.org", "export.arxiv.org", "www.arxiv.org"):
            match = ARXIV_PATH.fullmatch(path)
            if match:
                add_arxiv(match[1])
        if host == "hexagonmath.org" and (match := ARXIV_PATH.fullmatch(path)):
            identities.add("hexagon:" + re.sub(r"v\d+$", "", match[1]))
        if host == "data.palomar-registry.org":
            add_palomar(path.rsplit("/", 1)[-1])
        if host == "delphi.science":
            record = path.split("/", 2)[-1]
            add_arxiv(record.removeprefix("arxiv/"))
            add_palomar(record.removeprefix("palomar/"))
            if re.fullmatch(r"hexagon/\d{4}\.\d{5}(?:v\d+)?", record):
                identities.add("hexagon:" + re.sub(r"v\d+$", "", record.split("/")[1]))
        if host == "github.com":
            parts = path.lstrip("/").split("/")
            if len(parts) >= 2:
                repo = "/".join(parts[:2])
                identities.add("repo:" + repo)
                if len(parts) >= 4 and parts[2] in ("pull", "pulls") and parts[3].isdigit():
                    identities.add("github:" + repo + "#" + parts[3])
        if host in ("journals.aps.org", "link.aps.org") and "/10." in path:
            add_doi("10." + path.split("/10.", 1)[1])
    return identities, versions


def matches(row, keys, label):
    if not keys.intersection(label["keys"]):
        return False
    name = str(row.get("name", "")).strip().casefold().rstrip(".")
    if label.get("statement_name") and name != label["statement_name"].casefold():
        return False
    if label.get("statement_contains") and label["statement_contains"].casefold() not in str(
        row.get("statement", "")
    ).casefold():
        return False
    return True


def assess(case, rows, receipt, cutoffs):
    exact_ranks = {}
    version_ranks = {}
    status_ranks = {}
    output_rows = []
    mislabeled = 0
    counts = Counter()
    for rank, row in enumerate(rows, start=1):
        keys, versions = canonical_identity(row)
        version = next(iter(versions)) if len(versions) == 1 else ""
        exact = [item["label"] for item in case["exact"] if matches(row, keys, item)]
        labels = {category: [item["label"] for item in case.get(category, [])
                             if matches(row, keys, item)] for category in RELATED_CATEGORIES}
        category = "exact" if exact else next((key for key in RELATED_CATEGORIES if labels[key]), "unjudged")
        counts[category] += 1
        status = str(row.get("publication_status") or "").lower()
        claimed_exact = str(row.get("relationship") or "").lower() in ("exact", "resolution", "proves", "refutes")
        status_error = bool(exact and case.get("publication_status") and status
                            and status != case["publication_status"] and version == case.get("version"))
        version_error = bool(exact and case.get("version") and len(versions) > 1)
        label_error = status_error or version_error or (claimed_exact and category in RELATED_CATEGORIES)
        mislabeled += label_error
        for target in exact:
            exact_ranks.setdefault(target, rank)
            if case.get("version") and version == case["version"]:
                version_ranks.setdefault(target, rank)
            if case.get("publication_status") and status == case["publication_status"]:
                if not case.get("version") or version == case["version"]:
                    status_ranks.setdefault(target, rank)
        evidence_row = {key: value for key, value in row.items() if key != "statement"}
        if isinstance(row.get("statement"), str) and row["statement"]:
            evidence_row["statement_sha256"] = hash_bytes(row["statement"].encode("utf-8"))
        evidence_row.update(position=rank, category=category, normalized_keys=sorted(keys))
        if exact or labels.get(category):
            evidence_row["labels"] = exact or labels[category]
        if version:
            evidence_row["effective_version"] = version
        if len(versions) > 1:
            evidence_row["conflicting_versions"] = sorted(versions)
        if label_error:
            evidence_row["mislabeled"] = True
        output_rows.append(evidence_row)

    metrics = {
        "gold_targets": len(case["exact"]),
        "exact_hits": {str(k): sum(rank <= k for rank in exact_ranks.values()) for k in cutoffs},
        "first_exact_rank": min(exact_ranks.values(), default=None),
        "first_version_exact_rank": min(version_ranks.values(), default=None),
        "first_status_exact_rank": min(status_ranks.values(), default=None),
        "counts": dict(counts),
        "mislabeled_candidates": mislabeled,
    }
    if "expect_empty" in case:
        metrics["verified_empty"] = receipt["status"] == "empty"
        metrics["unexpected_candidates"] = len(rows)
    return metrics, output_rows


def summarize(records, cutoffs):
    durations = [row["receipt"]["duration_ms"] for row in records if "duration_ms" in row["receipt"]]
    available = [row for row in records if row["receipt"]["status"] not in providers.FAILED | {"not_run"}]
    complete = [row for row in available if not row["receipt"].get("partial")]
    gold = sum(row["metrics"]["gold_targets"] for row in records)
    available_gold = sum(row["metrics"]["gold_targets"] for row in available)
    counts = Counter()
    coverage = Counter()
    reported_credits = []
    for row in records:
        counts.update(row["metrics"]["counts"])
        coverage.update(f'{item["provider"]}:{item["status"]}' for item in row["receipt"].get("coverage", []))
        credits = row["receipt"].get("usage_headers", {}).get("x-ratelimit-credits-used", "")
        if credits.isdecimal():
            reported_credits.append(int(credits))

    def recall(rows, denominator):
        return {
            str(k): round(sum(row["metrics"]["exact_hits"][str(k)] for row in rows) / denominator, 4)
            if denominator else None
            for k in cutoffs
        }

    return {
        "cases": len(records),
        "attempted_requests": sum("duration_ms" in row["receipt"] for row in records),
        "available_cases": len(available),
        "complete_cases": len(complete),
        "partial_cases": sum(bool(row["receipt"].get("partial")) for row in records),
        "statuses": dict(Counter(row["receipt"]["status"] for row in records)),
        "provider_coverage": dict(coverage),
        "gold_targets": gold,
        "available_gold_targets": available_gold,
        "exact_recall_at_k": recall(records, gold) if durations else recall((), 0),
        "available_exact_recall_at_k": recall(available, available_gold),
        "exact_version_cases": sum(row["metrics"]["first_version_exact_rank"] is not None for row in records),
        "exact_publication_status_cases": sum(row["metrics"]["first_status_exact_rank"] is not None for row in records),
        "mislabeled_candidates": sum(row["metrics"]["mislabeled_candidates"] for row in records),
        "candidate_counts": dict(counts),
        "latency_ms": {
            "median": statistics.median(durations) if durations else None,
            "p95": sorted(durations)[math.ceil(0.95 * len(durations)) - 1] if durations else None,
        },
        "response_bytes": sum(row["receipt"].get("response_bytes", 0) for row in records),
        "reported_quota_credits_used": sum(reported_credits) if reported_credits else None,
        "reported_cost_usd": None,
    }


def run_route(route, cases, limit, timeout, urls):
    output = []
    cutoffs = [k for k in CUTOFFS if k <= limit]
    previous_request = None
    interval = providers.MINIMUM_REQUEST_INTERVALS.get(route, 0)
    quota = None
    for case in cases:
        if route in providers.DIRECT and route not in case["sources"]:
            continue
        if route == "vrooli-matlas" and case["kind"] != "lemma":
            continue
        if route not in providers.DIRECT and not urls.get(route):
            rows, receipt = [], {"status": "not_run", "detail": f"no {route} endpoint supplied"}
        elif quota:
            rows, receipt = [], {"status": "not_run", "detail": "stopped after source quota response"}
        else:
            if interval and previous_request is not None:
                time.sleep(max(0, interval - (time.monotonic() - previous_request)))
            previous_request = time.monotonic()
            rows, receipt = providers.retrieve(route, case, limit, timeout, urls)
            quota = receipt["status"] == "quota" and route in providers.DIRECT
        metrics, candidates = assess(case, rows, receipt, cutoffs)
        output.append({"case": case["id"], "split": case["split"], "kind": case["kind"],
                       "route": route, "metrics": metrics, "receipt": receipt, "candidates": candidates})
    return output


def parse_args():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cases", type=Path, default=CASES)
    parser.add_argument("--case", action="append", help="select a case by id, repeatable")
    parser.add_argument("--route", action="append", choices=providers.ROUTES, help="select routes, repeatable")
    parser.add_argument("--general-web-url", help="base URL of the Web Search API running LiveSearchService")
    parser.add_argument("--searxng-url", help="base URL of the native SearXNG instance")
    parser.add_argument("--scholarly-url", help="base URL of the Web Search API running ScholarlyService")
    parser.add_argument("--timeout", type=float, default=12, help="HTTP timeout in seconds per request")
    parser.add_argument("--limit", type=int, choices=CUTOFFS, default=10)
    parser.add_argument("--output", type=Path, help="write report here (otherwise print JSON)")
    args = parser.parse_args()
    if not math.isfinite(args.timeout) or args.timeout <= 0:
        parser.error("--timeout must be finite and positive")
    return parser, args


def main():
    parser, args = parse_args()
    raw_cases = args.cases.read_bytes()
    corpus = json.loads(raw_cases)
    cases = corpus["cases"]
    case_ids = {case["id"] for case in cases}
    if len(case_ids) != len(cases):
        parser.error("case IDs must be unique")
    selected = set(args.case or case_ids)
    if missing := selected - case_ids:
        parser.error("unknown cases " + ", ".join(sorted(missing)))
    cases = [case for case in cases if case["id"] in selected]
    limit = args.limit
    cutoffs = [k for k in CUTOFFS if k <= limit]
    urls = {"general-web": args.general_web_url, "searxng": args.searxng_url,
            "vrooli-scholarly": args.scholarly_url, "vrooli-matlas": args.scholarly_url}
    routes = list(dict.fromkeys(args.route or providers.ROUTES))
    started = utc_now()
    timer = time.monotonic()
    observations = {}
    direct = [name for name in routes if name in providers.DIRECT]
    for name in routes:
        if name not in providers.DIRECT:
            observations[name] = run_route(name, cases, limit, args.timeout, urls)
    if direct:
        with ThreadPoolExecutor(max_workers=len(direct)) as pool:
            batches = {name: pool.submit(run_route, name, cases, limit, args.timeout, urls) for name in direct}
            observations.update({name: batch.result() for name, batch in batches.items()})
    summary = {}
    for route, rows in observations.items():
        splits = {split: summarize([row for row in rows if row["split"] == split], cutoffs)
                  for split in sorted({row["split"] for row in rows})}
        summary[route] = {"overall": summarize(rows, cutoffs), "by_split": splits}
    report = {
        "benchmark": corpus["version"], "corpus_sha256": hash_bytes(raw_cases),
        "started_at": started, "ended_at": utc_now(), "limit": limit, "cutoffs": cutoffs,
        "elapsed_ms": round((time.monotonic() - timer) * 1000),
        "request_timeout_seconds": args.timeout,
        "selected_cases": [case["id"] for case in cases],
        "summary": summary,
        "observations": [row for rows in observations.values() for row in rows],
    }
    output = json.dumps(report, indent=2, ensure_ascii=False) + "\n"
    if args.output:
        args.output.write_text(output, encoding="utf-8")
    else:
        print(output, end="")


if __name__ == "__main__":
    main()
