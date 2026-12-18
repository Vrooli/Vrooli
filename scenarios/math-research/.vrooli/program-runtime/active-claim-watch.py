"""Compare dated public priority evidence for one reviewed claim."""

from datetime import datetime, timezone
import hashlib
import json
import re
from urllib.parse import urlsplit


NAME = "math-research.active-claim-watch"
VERSION = "1"
SOURCES = {"catalog", "palomar", "github", "arxiv", "openalex", "delphi"}
ARXIV_PRIMARY = "arxiv_primary"
COMPLETE = {"ok", "empty"}
COVERAGE = COMPLETE | {"partial", "unavailable"}
MAX_ROWS = 16
MAX_CHANGES = 12
RETRACTION = {"retracted", "withdrawn", "withdrawal"}
ARXIV_ID = re.compile(r"((?:[0-9]{4}\.[0-9]{4,5}|[a-z][a-z0-9.-]*/[0-9]{7}))(?:v([1-9][0-9]{0,7}))?", re.IGNORECASE)


def digest(value):
    return hashlib.sha256(json.dumps(
        value, sort_keys=True, separators=(",", ":"), ensure_ascii=False,
    ).encode("utf-8")).hexdigest()


def is_digest(value):
    return isinstance(value, str) and re.fullmatch("[0-9a-f]{64}", value)


def bounded(value, size):
    if not isinstance(value, str) or len(json.dumps(value)) > size + 2:
        return ""
    return value.strip()


def public_url(value):
    value = bounded(value, 512)
    parsed = urlsplit(value)
    if parsed.scheme == "https" and parsed.hostname and parsed.username is None:
        return value
    return ""


def timestamp(value):
    parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if parsed.utcoffset() is None:
        raise ValueError("a receipt timestamp must include a time zone")
    return parsed


def receipt_id(receipt):
    return "watch_receipt_" + digest({key: value for key, value in receipt.items() if key != "receipt_id"})


def validate_previous(receipt, claim_id, watch_id):
    if not isinstance(receipt, dict) or len(json.dumps(receipt).encode("utf-8")) > 55000:
        raise ValueError("previous_receipt must be a bounded watch receipt object")
    if not receipt:
        return
    if (receipt.get("schema_version") != 1 or receipt.get("claim_id") != claim_id
            or receipt.get("watch_id") != watch_id or receipt.get("receipt_id") != receipt_id(receipt)):
        raise ValueError("previous receipt digest, schema or watched scope differs")
    timestamp(receipt["checked_at"])
    state = receipt["state"]
    if not isinstance(state, dict) or set(state) - (SOURCES | {ARXIV_PRIMARY}):
        raise ValueError("previous receipt has unexpected sources")
    for saved in state.values():
        if type(saved["basis_complete"]) is not bool or not isinstance(saved["facts"], dict):
            raise ValueError("previous receipt has invalid source state")
        if len(saved["facts"]) > MAX_ROWS:
            raise ValueError("previous receipt has too many candidate rows")
        for key, facts in saved["facts"].items():
            if not is_digest(key) or set(facts) != {"version", "status", "venue"}:
                raise ValueError("previous receipt has invalid candidate state")
            if any(not isinstance(value, str) or len(json.dumps(value)) > 98 for value in facts.values()):
                raise ValueError("previous receipt has unbounded candidate state")


def observed_facts(candidate):
    return {
        "version": bounded(candidate.get("version"), 96),
        "status": bounded(candidate.get("publication_status"), 96).lower(),
        "venue": bounded(candidate.get("venue_status"), 96),
    }


def observed_candidate(candidate):
    source = candidate.get("source")
    provider_id = bounded(candidate.get("provider_id"), 180)
    url = public_url(candidate.get("url"))
    if not provider_id or not url:
        raise ValueError("candidate lacks stable identity or a public reference")
    if source == "arxiv":
        provider_id = re.sub(r"v[1-9][0-9]*$", "", provider_id)
    if source == "palomar":
        provider_id = re.sub(r"-v[1-9][0-9]*$", "", provider_id)
    if source == "github":
        parsed = urlsplit(url)
        parts = parsed.path.strip("/").split("/")
        if parsed.hostname != "github.com" or len(parts) < 4:
            raise ValueError("GitHub evidence does not identify a public repository object")
        # Issue and pull request numbers are only unique within a repository.
        provider_id = "/".join([parts[0].lower(), parts[1].lower(), *parts[2:]])
    return provider_id, url, observed_facts(candidate)


def arxiv_identity(value):
    if not isinstance(value, str):
        return "", 0
    value = value.strip()
    parsed = urlsplit(value)
    if parsed.scheme in {"http", "https"}:
        if parsed.hostname not in {"arxiv.org", "export.arxiv.org"} or parsed.username is not None:
            return "", 0
        section, _, value = parsed.path.lstrip("/").partition("/")
        if section not in {"abs", "html", "pdf"}:
            return "", 0
        value = value.removesuffix(".pdf")
    elif value[:6].lower() == "arxiv:":
        value = value[6:].strip()
    match = ARXIV_ID.fullmatch(value)
    return (match[1].lower(), int(match[2] or 0)) if match else ("", 0)


def collect_primary_arxiv(claim):
    """Check the latest version of the exact paper named by the claim pins."""
    identity = [arxiv_identity(claim.get(field)) for field in ("sourceVersion", "sourceLocator", "catalogReferenceUrl")]
    pins = [(base, version) for base, version in identity if base]
    if not pins:
        return None
    base = pins[0][0]
    url = "https://arxiv.org/abs/" + base
    coverage = {"source": ARXIV_PRIMARY, "status": "unavailable", "checked_at": "",
                "reference_url": url, "detail": ""}
    seed = {"basis_complete": True, "facts": {}}
    pinned_versions = {version for _, version in pins if version}
    if any(other != base for other, _ in pins) or len(pinned_versions) > 1:
        coverage["detail"] = "The exact claim names conflicting arXiv source pins."
        return coverage, {}, seed
    pinned_version = next(iter(pinned_versions), 0)
    if pinned_version:
        seed["facts"][digest(base)] = {"version": "v" + str(pinned_version), "status": "", "venue": ""}
    try:
        result = web_search.scholarly.paper(id=base, provider="arxiv").raw()
        rows = result.get("papers", [])
        checks = [row for row in result["coverage"] if row.get("provider") == "arxiv"]
        if len(checks) != 1:
            raise ValueError("the direct arXiv lookup did not identify its coverage")
        check = checks[0]
        coverage["checked_at"] = check.get("retrievedAt", "")
        coverage["detail"] = bounded(check.get("detail"), 240)
        if check.get("status") != "ok" or len(rows) != 1 or result.get("degradations"):
            coverage["detail"] = coverage["detail"] or "No current observation for the exact arXiv paper."
            return coverage, {}, seed
        row = rows[0]
        found, _ = arxiv_identity(row.get("arxivId"))
        row_url = public_url(row.get("canonicalUrl"))
        url_base, url_version = arxiv_identity(row_url)
        version = row.get("version")
        if (row.get("provider") != "arxiv" or found != base or url_base != base or type(version) is not int
                or version < max(pinned_version, 1) or version != url_version):
            raise ValueError("the direct arXiv lookup returned a different or older paper version")
        coverage.update(status="ok", reference_url=row_url)
        observation = {"version": "v" + str(version), "status": "withdrawn" if row.get("withdrawn") is True else "", "venue": ""}
        return coverage, {digest(base): (base, row_url, observation)}, seed
    except (KeyError, TypeError, ValueError, AttributeError):
        coverage["detail"] = "The exact arXiv lookup did not return verifiable metadata."
    except Exception as exc:
        _, error_class = program.classify(exc)
        coverage["detail"] = "Exact arXiv lookup: " + error_class
    return coverage, {}, seed


def collect_catalog(saved):
    catalog_name = saved["catalog"]
    external_id = saved["external_id"]
    try:
        request = {"catalog": catalog_name, "external_id": external_id, "skip_priority": True}
        if saved.get("definition_ids"):
            request["definition"] = saved["definition_ids"]
        latest = math_research.catalog.preview(**request).raw()["snapshot"]
        source = latest["source"]
        if source["catalog"] != catalog_name or source["externalId"] != external_id:
            raise ValueError("live catalog returned a different entry")
        definitions = sorted(source.get("definitions", []), key=lambda row: row["id"])
        version = digest({"statement": source["statement"], "format": source.get("format", ""),
                          "definitions": definitions})
        return {
            "external_id": external_id, "source_version": version, "status": source["status"],
            "url": source["pageUrl"], "checked_at": latest["capturedAt"], "detail": "",
        }
    except Exception as exc:
        _, error_class = program.classify(exc)
        return {"url": saved.get("url", ""), "detail": "Live catalog check: " + error_class}


def collect_sources(packet, catalog, primary, checked_at):
    coverage = {}
    for row in packet["coverage"]:
        source = row["source"]
        if source not in SOURCES or source == "catalog":
            continue
        if source in coverage or row["status"] not in COVERAGE:
            raise ValueError("collection has ambiguous provider coverage")
        coverage[source] = {
            "source": source, "status": row["status"], "checked_at": row.get("checked_at") or checked_at,
            "reference_url": public_url(row.get("reference_url")), "detail": bounded(row.get("detail"), 240),
        }
    catalog_url = public_url(catalog.get("url"))
    catalog_version = bounded(catalog.get("source_version"), 96)
    catalog_status = bounded(catalog.get("status"), 96).lower()
    catalog_id = bounded(catalog.get("external_id"), 128)
    catalog_complete = bool(catalog_url and catalog_version and catalog_status and catalog_id)
    coverage["catalog"] = {
        "source": "catalog", "status": "ok" if catalog_complete else "unavailable",
        "checked_at": catalog.get("checked_at") or checked_at, "reference_url": catalog_url,
        "detail": catalog.get("detail") or ("" if catalog_complete else "Current catalog revision or status is unavailable."),
    }
    observations = {source: {} for source in SOURCES}
    ambiguous = {source: set() for source in SOURCES}
    primary_base = arxiv_identity(primary[0]["reference_url"])[0] if primary else ""
    if catalog_complete and coverage["catalog"]["status"] in COMPLETE:
        observations["catalog"][digest(catalog_id)] = (catalog_id, catalog_url, {
            "version": catalog_version, "status": catalog_status, "venue": "",
        })
    for candidate in packet["candidates"]:
        source = candidate.get("source")
        if source not in SOURCES or source == "catalog":
            continue
        if source == "delphi":
            original = candidate.get("discovery_source")
            hostname = urlsplit(candidate.get("url") or "").hostname or ""
            if original in {"palomar", "arxiv", "doi"} or hostname.endswith(".palomar-registry.org") or hostname == "palomar-registry.org":
                continue
        try:
            row = observed_candidate(candidate)
            key = digest(row[0])
            if source == "arxiv" and row[0] == primary_base:
                continue
            if key in ambiguous[source]:
                continue
            existing = observations[source].get(key)
            if existing is not None:
                if row[2] != existing[2]:
                    ambiguous[source].add(key)
                    del observations[source][key]
                    raise ValueError("conflicting metadata for one candidate")
                # Prefer a deterministic reference when two URLs name the same revision.
                row = min(row, existing, key=lambda item: item[1])
            observations[source][key] = row
        except ValueError:
            # A conflicting row cannot establish a material change.
            if source in coverage:
                coverage[source].update(status="partial", detail="One or more candidate identities were missing or ambiguous.")
    for source in sorted(SOURCES):
        coverage.setdefault(source, {
            "source": source, "status": "unavailable", "checked_at": checked_at, "reference_url": "",
            "detail": "The priority collection did not report this source.",
        })
    if primary:
        lookup_coverage, lookup_observations, _ = primary
        lookup_coverage["checked_at"] = lookup_coverage["checked_at"] or checked_at
        coverage[ARXIV_PRIMARY] = lookup_coverage
        observations[ARXIV_PRIMARY] = lookup_observations
    return coverage, observations


def emit_change(changes, watch_id, source, candidate, url, kind, before, after):
    identity = [watch_id, source, candidate, kind, before, after]
    changes.append({
        "id": "watch_change_" + digest(identity), "kind": kind, "source": source,
        "candidate_id": candidate, "before": before, "after": after, "reference_url": url,
    })


def compare(watch_id, previous_state, coverage, observations):
    changes = []
    state = {}
    for source in sorted(coverage):
        saved = previous_state.get(source, {})
        basis = saved.get("basis_complete", False)
        facts = dict(saved.get("facts", {}))
        if coverage[source]["status"] == "unavailable":
            state[source] = {"basis_complete": basis, "facts": facts}
            continue
        overflow = False
        for key, (candidate, url, current) in sorted(observations[source].items()):
            before = facts.get(key)
            if before is None:
                if len(facts) == MAX_ROWS:
                    overflow = True
                    continue
                if basis and source not in {"catalog", ARXIV_PRIMARY}:
                    emit_change(changes, watch_id, source, candidate, url, "new_candidate", "", "observed")
            else:
                if source in {"arxiv", ARXIV_PRIMARY} and all(
                    re.fullmatch(r"v[1-9][0-9]*", revision) for revision in (before["version"], current["version"])
                ) and int(current["version"][1:]) < int(before["version"][1:]):
                    coverage[source].update(status="partial", detail="The provider returned a previously superseded arXiv version.")
                    continue
                if source == "github" and before["status"] == "merged" and current["status"] == "closed":
                    # Indexed issues can expose a merged pull request as only closed.
                    current = {**current, "status": "merged"}
                for field, kind in (("version", "source_version_changed"), ("status", "venue_status_changed"), ("venue", "venue_status_changed")):
                    old_value, new_value = before[field], current[field]
                    retracted = field == "status" and new_value in RETRACTION and old_value not in RETRACTION
                    if retracted or (old_value and new_value and old_value != new_value):
                        if retracted:
                            kind = "retraction_reported"
                        emit_change(changes, watch_id, source, candidate, url, kind, old_value, new_value)
            facts[key] = {field: value or (before or {}).get(field, "") for field, value in current.items()}
        if overflow:
            coverage[source].update(status="partial", detail="The retained candidate bound was reached for this source.")
        state[source] = {
            "basis_complete": basis or coverage[source]["status"] in COMPLETE,
            "facts": facts,
        }
    return changes, state


def assess(packet, packet_sha256, catalog, primary, inputs, watch_id):
    claim = packet["claim"]
    if not is_digest(packet_sha256):
        raise ValueError("priority collection did not provide its packet digest")
    check_times = [packet["collected_at"]]
    for check in (catalog, primary[0] if primary else {}):
        if check.get("checked_at"):
            check_times.append(check["checked_at"])
    checked_at = max(check_times, key=timestamp)
    previous = inputs["previous_receipt"]
    if previous and timestamp(checked_at) <= timestamp(previous["checked_at"]):
        raise ValueError("priority collection must be newer than the previous receipt")
    if previous and previous.get("source_document_sha256") != claim["sourceDocumentSha256"]:
        raise ValueError("priority collection and prior receipt pin different claim sources")
    timestamp(checked_at)
    coverage, observations = collect_sources(packet, catalog, primary, checked_at)
    previous_state = dict(previous.get("state", {}))
    if primary:
        previous_state.setdefault(ARXIV_PRIMARY, primary[2])
    changes, state = compare(watch_id, previous_state, coverage, observations)
    complete = all(row["status"] in COMPLETE for row in coverage.values())
    had_full_basis = all(previous_state.get(source, {}).get("basis_complete") for source in coverage)
    disposition = (
        "changed" if changes else "inconclusive" if not complete
        else "unchanged" if had_full_basis else "baseline"
    )
    receipt = {
        "schema_version": 1, "watch_id": watch_id, "claim_id": inputs["claim_id"],
        "checked_at": checked_at, "previous_program_id": inputs["previous_program_id"],
        "previous_receipt_id": previous.get("receipt_id", ""), "collection_sha256": packet_sha256,
        "source_document_sha256": claim["sourceDocumentSha256"],
        "disposition": disposition, "coverage": [coverage[source] for source in sorted(coverage)],
        "changes": changes[:MAX_CHANGES], "change_count": len(changes), "changes_truncated": len(changes) > MAX_CHANGES,
        "state": state,
    }
    receipt["receipt_id"] = receipt_id(receipt)
    return receipt, complete


def main():
    inputs = program.inputs()
    claim_id = inputs["claim_id"]
    queries = inputs["public_queries"]
    category = inputs.get("arxiv_category", "")
    previous_program_id = inputs["previous_program_id"]
    envelope = program.envelope(NAME, VERSION, inputs={
        "claim_id": claim_id, "arxiv_category": category, "previous_program_id": previous_program_id,
    })
    try:
        if (not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", claim_id)
                or not isinstance(queries, list) or not 1 <= len(queries) <= 4
                or any(not isinstance(query, str) or not query.strip() or len(query.encode("utf-8")) > 1024
                       or any(ord(char) < 32 or ord(char) == 127 for char in query)
                       for query in queries)):
            raise ValueError("Provide one exact claim ID and one to four public search phrases.")
        if category and not re.fullmatch(r"[a-z][a-z-]{1,20}(?:\.[a-zA-Z-]{2,24})?", category):
            raise ValueError("Provide an exact arXiv category such as math.CO.")
        if previous_program_id and (
            not inputs["previous_receipt"] or not re.fullmatch(r"prog_[A-Za-z0-9-]{1,100}", previous_program_id)
        ):
            raise ValueError("The previous program locator requires a matching supplied watch receipt.")
        queries = list(dict.fromkeys(query.strip() for query in queries))
        scope = {"claim_id": claim_id, "public_queries": queries}
        if category:
            scope["arxiv_category"] = category
        watch_id = "watch_" + digest(scope)
        validate_previous(inputs["previous_receipt"], claim_id, watch_id)
    except (KeyError, TypeError, ValueError, AttributeError) as exc:
        envelope["errors"] = [{"class": "invalid_input", "detail": str(exc)[:240]}]
        envelope["status"] = "failed"
        return envelope
    envelope["inputs"]["watch_id"] = watch_id
    envelope["phase"] = "collect"
    try:
        child = lib.math_research.priority_discovery(**scope)
        result = program.child_envelope(child, invalid_class="invalid_response", where="collect")
    except Exception as exc:
        envelope["status"], error_class = program.classify(exc)
        envelope["errors"] = [{"class": error_class, "detail": str(exc)[:240]}]
        return envelope
    envelope["evidence"] = [{"program": "math-research.priority-discovery", "artifact": child.meta()}]
    if result["status"] not in {"ok", "partial"}:
        envelope["status"] = result["status"]
        envelope["errors"] = [{"class": "collection_unavailable", "detail": "Priority collection returned " + result["status"] + "."}]
        return envelope
    try:
        signals = result["signals"]
        packet = signals["packet"]
        if packet["prior_claim_id"] != claim_id or not is_digest(packet["claim"]["sourceDocumentSha256"]):
            raise ValueError("priority collection does not identify the exact reviewed claim")
        catalog = collect_catalog(packet["catalog"])
        primary = collect_primary_arxiv(packet["claim"])
        receipt, complete = assess(packet, signals["packet_sha256"], catalog, primary, inputs, watch_id)
    except (KeyError, TypeError, ValueError, AttributeError) as exc:
        envelope["status"] = "failed"
        envelope["errors"] = [{"class": "invalid_response", "detail": str(exc)[:240]}]
        return envelope
    envelope["phase"] = "report"
    envelope["signals"] = {"receipt": receipt}
    envelope["status"] = "ok" if complete else "partial"
    if not complete:
        envelope["errors"] = [{"class": "incomplete_coverage", "detail": "Some monitored sources could not establish complete bounded coverage."}]
    return envelope


program.report(main())
