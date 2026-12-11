"""Collect bounded public leads for a locally pinned research question."""

from datetime import datetime, timezone
import hashlib
import json
import re
from urllib.parse import urlsplit


CLAIM_FIELDS = (
    "catalogSnapshotId", "catalogReferenceUrl", "sourceLocator", "sourceVersion",
    "sourceDocumentSha256", "subproblem", "statement", "scope", "outOfScope",
)
PAPER_SOURCES = {
    "arxiv": "https://arxiv.org/search/",
    "openalex": "https://openalex.org/works",
    "delphi": "https://delphi.science/",
}
CATALOG_SOURCES = {
    "palomar": ("priorityCheck", "https://data.palomar-registry.org/api/v1/results"),
    "github": ("githubPriorityCheck", "https://api.github.com/search"),
}
PER_PROVIDER = 2
MAX_PACKET_BYTES = 62000


def timestamp():
    return datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")


def canonical_bytes(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")


def digest(value):
    return hashlib.sha256(canonical_bytes(value)).hexdigest()


def bounded(value, size):
    if not isinstance(value, str):
        return ""
    return value.replace("\x00", "").encode("utf-8")[:size].decode("utf-8", errors="ignore")


def public_url(value):
    if (not isinstance(value, str) or len(value.encode("utf-8")) > 1024
            or re.search(r"[\s\\\x00-\x1f\x7f]", value)):
        return False
    try:
        parsed = urlsplit(value)
        return parsed.scheme in ("https", "http") and bool(parsed.hostname) and parsed.username is None
    except ValueError:
        return False


def claim_pin(data):
    if not isinstance(data, dict) or not set(CLAIM_FIELDS) <= set(data):
        raise ValueError("Supply the nine exact claim pins, including scope and exclusions.")
    claim = {key: data[key] for key in CLAIM_FIELDS}
    if any(not isinstance(value, str) or not value.strip() or "\x00" in value
           or len(value.encode("utf-8")) > 4096 for value in claim.values()):
        raise ValueError("Each exact claim pin must be nonempty text of at most 4096 UTF-8 bytes.")
    if not re.fullmatch(r"(?:wowii|left-to-solve|unsolved-science)-[a-f0-9]{64}", claim["catalogSnapshotId"]):
        raise ValueError("Supply a content-addressed Math Research catalog snapshot ID.")
    if not re.fullmatch(r"[a-f0-9]{64}", claim["sourceDocumentSha256"]):
        raise ValueError("Supply the SHA-256 of the versioned primary source document.")
    if not all(public_url(claim[key]) for key in ("catalogReferenceUrl", "sourceLocator")):
        raise ValueError("Supply absolute HTTP or HTTPS catalog and exact primary source locators.")
    return claim


def public_plan(values):
    if not isinstance(values, list) or len(values) > 4:
        raise ValueError("Supply at most four explicit public search phrases or pinned GitHub files.")
    queries = []
    for value in values:
        if not isinstance(value, str):
            raise ValueError("Public queries must be strings.")
        query = value.strip()
        file_lead = query.startswith("github-file:")
        if not query or len(query.encode("utf-8")) > (1024 if file_lead else 256) or re.search(r"[\x00-\x1f\x7f]", query):
            raise ValueError("Public queries must be bounded text without control characters.")
        if file_lead and not re.fullmatch(
                r"github-file:https://github\.com/[^/\s]+/[^/\s]+/blob/[a-f0-9]{40}/[^\s#]+#[a-f0-9]{40}", query):
            raise ValueError("Pin each GitHub file lead to its full public commit and blob SHA.")
        if query.startswith("github-pr:") and not re.fullmatch(
                r"github-pr:https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/[1-9][0-9]{0,9}", query):
            raise ValueError("Specify a public GitHub pull request by its full repository and numeric URL.")
        if query not in queries:
            queries.append(query)
    return queries


def saved_catalog(response, claim):
    snapshot = response["snapshot"]
    source = snapshot["source"]
    if (snapshot["snapshotId"] != claim["catalogSnapshotId"]
            or snapshot["snapshotId"] != source["catalog"] + "-" + snapshot["sha256"]):
        raise ValueError("Math Research returned a different catalog snapshot.")
    references = {source.get(field) for field in ("pageUrl", "dataUrl", "reference")}
    references.update(value["url"] for value in source.get("references", []))
    if claim["catalogReferenceUrl"] not in references:
        raise ValueError("The catalog reference does not occur in the saved snapshot.")
    if not public_url(source.get("pageUrl")) or not source["title"].strip():
        raise ValueError("The saved catalog response has no public locator or title.")
    return snapshot


def normalize_candidate(source, url, raw, checked_at):
    if not public_url(url) or not bounded(raw.get("title"), 300).strip():
        return None
    identifiers = {key: bounded(raw[key], 120) for key in ("doi", "arxivId") if raw.get(key)}
    if raw.get("theoremNames"):
        identifiers["theorem_names"] = [bounded(name, 120) for name in raw["theoremNames"][:4]]
    if raw.get("kind") == "repository_file":
        identifiers["blob_sha"] = bounded(raw.get("id"), 80)
    version = raw.get("version")
    if isinstance(version, int) and version > 0:
        version = "v" + str(version)
    publication_status = "withdrawn" if raw.get("withdrawn") else raw.get("publicationStatus") or raw.get("registryStatus")
    return {
        "id": digest([source, url]), "provider_id": bounded(raw.get("providerId") or raw.get("id"), 180),
        "source": source, "url": url, "title": bounded(raw["title"], 300),
        "excerpt": bounded(raw.get("abstract") or raw.get("snippet"), 480),
        "kind": bounded(raw.get("kind") or ("proof_registry" if source == "palomar" else "webpage"), 80),
        "publication_status": bounded(publication_status, 80),
        "published_at": bounded(raw.get("publishedAt"), 60),
        "retrieved_at": bounded(raw.get("retrievedAt"), 60) or checked_at,
        "version": bounded(version, 80), "identifiers": identifiers,
        "discovery_source": bounded(raw.get("source") or raw.get("engine"), 100),
        "venue": bounded(raw.get("venue"), 160), "venue_status": bounded(raw.get("venueStatus"), 80),
    }


def catalog_check(snapshot, source, field, reference):
    check = snapshot[field]
    raw_candidates = check.get("candidates", [])
    observed = check["status"]
    if observed not in ("candidate_matches", "no_matches", "incomplete", "unavailable"):
        raise ValueError("Unknown catalog priority search status.")
    checked_at = check["checkedAt"]
    queries = [{
        "query": bounded(query["text"], 1024), "revision": query.get("revision", ""),
        "kind": bounded(query.get("kind"), 50), "complete": query.get("complete", False),
        "issue": bounded(query.get("issue"), 180),
    } for query in check.get("queries", [])]
    status = "unavailable" if observed == "unavailable" else "partial"
    if check.get("complete") and queries:
        status = "ok" if raw_candidates else "empty"
    return ({
        "source": source, "status": status, "checked_at": checked_at,
        "reference_url": reference, "queries": queries, "detail": observed,
    }, [normalize_candidate(source, row.get("recordUrl"), row, checked_at) for row in raw_candidates])


def web_check(query):
    response = web_search.search.search(query=query, limit=PER_PROVIDER, rows="results").raw()
    checked_at = timestamp()
    candidates = [normalize_candidate("web", value.get("url"), value, checked_at)
                  for value in response.get("results", [])]
    issues = [
        bounded(value.get("engine"), 50) + " " + bounded(value.get("reason"), 80)
        for value in response.get("degradedEngines", [])[:4]
    ]
    status = "ok" if candidates else "empty"
    detail = "Up to two results from the web index."
    if response.get("degraded") or issues:
        status = "partial" if candidates else "unavailable"
        detail = bounded(response.get("degradedReason"), 150) or "; ".join(issues)
    return ({
        "source": "web", "status": status, "checked_at": checked_at,
        "reference_url": "https://searxng.org/", "queries": [{"query": query}], "detail": detail,
    }, candidates)


def paper_check(source, reference, query, category):
    args = {"query": query, "provider": source, "limit": PER_PROVIDER}
    if category and source in ("arxiv", "delphi"):
        args["arxiv_category"] = category
    response = web_search.scholarly.papers(**args).raw()
    checks = [item for item in response["coverage"] if item.get("provider", "").lower() == source]
    if len(checks) != 1:
        raise ValueError("Scholarly response did not identify the requested provider exactly once.")
    check = checks[0]
    provider_status = check["status"].lower().removeprefix("scholarly_coverage_status_")
    if provider_status not in ("ok", "empty", "partial", "unavailable", "timeout", "quota"):
        raise ValueError("Unknown scholarly provider status.")
    checked_at = check.get("checkedAt") or check.get("retrievedAt") or timestamp()
    candidates = [normalize_candidate(source, value.get("canonicalUrl"), value, checked_at)
                  if value.get("provider", "").lower() == source else None
                  for value in response.get("papers", [])]
    status = "unavailable" if provider_status in ("timeout", "quota") else provider_status
    if (status == "ok" and not candidates) or (status == "empty" and candidates):
        status = "partial"
    if status == "unavailable" and candidates:
        status = "partial"
    degradations = response.get("degradations", [])
    if degradations and status in ("ok", "empty"):
        status = "partial"
    detail = bounded(check.get("detail") or check.get("message") or provider_status, 220)
    if degradations:
        issue = bounded(degradations[0].get("detail") or degradations[0].get("reason"), 180)
        if issue and issue != detail:
            detail += " " + issue
    query_scope = {"query": query}
    if "arxiv_category" in args:
        query_scope["arxiv_category"] = category
    return ({
        "source": source, "status": status, "checked_at": checked_at, "reference_url": reference,
        "queries": [query_scope], "detail": detail, "provider_status": provider_status,
        "provider_candidate_count": check.get("count", 0),
    }, candidates)


def missing(source, reference, query, detail):
    return ({
        "source": source, "status": "unavailable", "checked_at": timestamp(), "reference_url": reference,
        "queries": [{"query": query}] if query else [], "detail": detail,
    }, [])


def collect_paper_queries(source, reference, focused, alternate, category):
    searches = []
    for query in (focused, alternate) if alternate else (focused,):
        try:
            searches.append(paper_check(source, reference, query, category))
        except Exception as exc:
            searches.append(missing(source, reference, query, program.classify(exc)[1]))

    if len(searches) == 1:
        return searches[0]
    statuses = {coverage["status"] for coverage, _ in searches}
    if statuses <= {"ok", "empty"}:
        status = "ok" if "ok" in statuses else "empty"
    else:
        status = "unavailable" if statuses == {"unavailable"} else "partial"
    queries = [
        {**coverage["queries"][0], "status": coverage["status"],
         "provider_status": coverage.get("provider_status", ""), "detail": coverage["detail"],
         "checked_at": coverage["checked_at"]}
        for coverage, _ in searches
    ]
    # Interleave the lanes so a high-similarity primary query cannot exhaust
    # the packet before the first candidate in the alternate vocabulary.
    candidates = [
        rows[rank] for rank in range(PER_PROVIDER) for _, rows in searches if rank < len(rows)
    ]
    return ({
        "source": source, "status": status, "checked_at": timestamp(),
        "reference_url": reference, "queries": queries, "detail": "Primary and alternate public scholarly queries.",
    }, candidates)


def add_evidence(packet, coverage, candidates, citation=None):
    distinct = {row["id"]: row for row in candidates if row}
    selected = list(distinct.values())
    if citation and citation["id"] not in distinct:
        selected.insert(0, citation)
    if None in candidates or len(selected) > PER_PROVIDER:
        coverage["status"] = "partial"
        coverage["detail"] += " Some candidate rows were invalid or exceeded the packet limit."
    coverage["candidate_count"] = len(distinct)
    packet["coverage"].append(coverage)
    packet["candidates"].extend(selected[:PER_PROVIDER])


def fit_packet(packet):
    if len(canonical_bytes(packet)) <= MAX_PACKET_BYTES:
        return
    for candidate in packet["candidates"]:
        candidate["excerpt"] = bounded(candidate["excerpt"], 100)
    omitted_sources = set()
    while packet["candidates"] and len(canonical_bytes(packet)) > MAX_PACKET_BYTES:
        omitted_sources.add(packet["candidates"].pop()["source"])
    for coverage in packet["coverage"]:
        if coverage["source"] in omitted_sources:
            coverage["status"] = "partial"
            coverage["detail"] += " Candidate rows exceeded the JSON output budget."
    if len(canonical_bytes(packet)) > MAX_PACKET_BYTES:
        raise ValueError("The exact claim and coverage exceed the priority packet byte budget.")


def main():
    inputs = program.inputs()
    claim_id = inputs.get("claim_id", "")
    initial = inputs.get("claim", {})
    envelope = {
        "program": "math-research.priority-discovery", "version": "1",
        "status": "failed", "phase": "validate", "signals": {"packet": {}, "packet_sha256": ""},
        "evidence": [], "errors": [],
    }
    try:
        if bool(claim_id) == bool(initial) or (claim_id and not re.fullmatch(r"claim-[a-f0-9]{64}", claim_id)):
            raise ValueError("Supply either a reviewed claim ID or the nine pins of an initial exact claim.")
        queries = public_plan(inputs.get("public_queries", []))
        alternate = inputs.get("public_scholarly_alias", "")
        if alternate:
            alternate = public_plan([alternate])[0]
            if alternate.startswith(("github-file:", "github-pr:")):
                raise ValueError("The scholarly alias must be a public phrase, not a GitHub lead.")
        citation = inputs.get("public_citation", {})
        if citation and (not isinstance(citation, dict) or set(citation) != {"url", "title"}
                         or not public_url(citation["url"]) or not bounded(citation["title"], 300).strip()
                         or citation["title"] != bounded(citation["title"], 300)):
            raise ValueError("A public citation requires an absolute public URL and a title of at most 300 UTF-8 bytes.")
        category = inputs.get("arxiv_category", "")
        if not isinstance(category, str) or (category and not re.fullmatch(r"[a-z]{2,20}(?:-[a-z]{2,20})?(?:\.[A-Z]{2})?", category)):
            raise ValueError("Supply a public arXiv category such as math.CO or math-ph.")
        if initial and (not isinstance(initial, dict) or set(initial) != set(CLAIM_FIELDS)):
            raise ValueError("The initial claim object must contain exactly the nine claim pins.")
        claim = claim_pin(initial) if initial else None
    except (TypeError, ValueError) as exc:
        envelope["errors"].append({"class": "invalid_input", "detail": str(exc)})
        return envelope

    envelope["phase"] = "collect"
    try:
        if claim_id:
            review = math_research.claim.get(claim_id=claim_id).raw()["claim"]
            if review["claimId"] != claim_id:
                raise ValueError("Math Research returned a different reviewed claim.")
            claim = claim_pin(review["input"])
        snapshot_id = claim["catalogSnapshotId"]
        snapshot = saved_catalog(math_research.catalog.get(snapshot_id=snapshot_id).raw(), claim)
    except (KeyError, TypeError, ValueError, AttributeError) as exc:
        envelope["errors"].append({"class": "invalid_response", "detail": str(exc)[:200]})
        return envelope
    except Exception as exc:
        envelope["status"], error = program.classify(exc)
        envelope["errors"].append({"class": error, "detail": str(exc)[:200]})
        return envelope

    source = snapshot["source"]
    definitions = sorted(source.get("definitions", []), key=lambda value: value["id"])
    phrases = [query for query in queries if not query.startswith(("github-file:", "github-pr:"))]
    # The search plan is independent of all private claim text. The only
    # fallback text sent to Web Search is an imported publisher catalog title.
    focused = phrases[0] if phrases else bounded(" ".join(source["title"].split()), 256)
    if alternate == focused:
        alternate = ""
    packet = {
        "version": 1, "claim": claim, "claim_pin_sha256": digest(claim), "prior_claim_id": claim_id, "collected_at": "",
        "catalog": {
            "catalog": source["catalog"], "external_id": source["externalId"],
            "title": bounded(source["title"], 450), "status": bounded(source.get("status"), 120),
            "snapshot_id": snapshot_id, "sha256": snapshot["sha256"], "url": source["pageUrl"],
            "definition_ids": [value["id"] for value in definitions],
            "source_version": digest({
                "statement": source["statement"], "format": source.get("format", ""),
                "definitions": definitions,
            }),
        },
        "plan": {
            "public_queries": queries, "web_and_scholarly_query": focused, "arxiv_category": category,
            "public_citation": citation,
            **({"public_scholarly_alias": alternate} if alternate else {}),
        },
        "coverage": [], "candidates": [],
    }
    try:
        result = math_research.catalog.search_priority(snapshot_id=snapshot_id, public_queries=queries).raw()
        catalog_snapshot = saved_catalog(result, claim)
    except Exception as exc:
        catalog_snapshot = {}
        catalog_failure = program.classify(exc)[1] + ": " + bounded(str(exc), 180)
    for provider, (field, reference) in CATALOG_SOURCES.items():
        try:
            result = catalog_check(catalog_snapshot, provider, field, reference) if catalog_snapshot else missing(
                provider, reference, "", catalog_failure,
            )
        except (KeyError, TypeError, ValueError, AttributeError):
            result = missing(provider, reference, "", "invalid_response")
        add_evidence(packet, *result)

    try:
        result = web_check(focused)
    except Exception as exc:
        result = missing("web", "https://searxng.org/", focused, program.classify(exc)[1])
    citation_row = normalize_candidate("web", citation["url"], {
        "title": citation["title"], "kind": "public_citation", "source": "caller_citation",
    }, timestamp()) if citation else None
    add_evidence(packet, *result, citation=citation_row)
    for provider, reference in PAPER_SOURCES.items():
        add_evidence(packet, *collect_paper_queries(provider, reference, focused, alternate, category))

    packet["collected_at"] = timestamp()
    try:
        fit_packet(packet)
    except ValueError as exc:
        envelope["errors"].append({"class": "invalid_input", "detail": str(exc)})
        return envelope
    packet_sha = digest(packet)
    incomplete = any(entry["status"] not in ("ok", "empty") for entry in packet["coverage"])
    envelope.update(status="partial" if incomplete else "ok", phase="report")
    envelope["signals"] = {"packet": packet, "packet_sha256": packet_sha}
    envelope["evidence"] = [snapshot_id, packet_sha]
    if claim_id:
        envelope["evidence"].append(claim_id)
    return envelope


print(json.dumps(main(), ensure_ascii=False, separators=(",", ":")))
