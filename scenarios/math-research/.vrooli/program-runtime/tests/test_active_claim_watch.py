from datetime import datetime, timedelta, timezone
import fcntl
import importlib.util
import json
from pathlib import Path
import runpy
from types import SimpleNamespace

import pytest


ROOT = Path(__file__).resolve().parents[3]
PROGRAM = ROOT / ".vrooli/program-runtime/active-claim-watch.py"
SCRIPT_SPEC = importlib.util.spec_from_file_location(
    "refresh_active_claim_watch", ROOT / "scripts/refresh-active-claim-watch.py",
)
SCRIPT = importlib.util.module_from_spec(SCRIPT_SPEC)
SCRIPT_SPEC.loader.exec_module(SCRIPT)
SCOPE = {"claim_id": "claim-" + "b" * 64, "public_queries": ["Total domination in graphs"]}
FIRST = "2026-11-29T12:00:00Z"
SECOND = "2026-11-30T12:00:00Z"
THIRD = "2026-12-01T12:00:00Z"


def candidate(source, provider_id, *, version="", status="", venue="", url=None):
    if source == "github" and url is None:
        repository, number = provider_id.split("#")
        provider_id = number
        url = f"https://github.com/{repository}/issues/{number}"
    return {
        "source": source, "provider_id": provider_id, "version": version,
        "publication_status": status, "venue_status": venue,
        "url": url or f"https://example.org/{source}/{provider_id}",
    }


def packet(checked_at, candidates=(), **statuses):
    return {
        "claim": {"sourceDocumentSha256": "1" * 64},
        "prior_claim_id": SCOPE["claim_id"], "collected_at": checked_at,
        "catalog": {"catalog": "wowii", "external_id": "268", "statement": "original statement",
                    "status": "open", "url": "https://example.org/catalog/268", "definition_ids": [61]},
        "coverage": [
            {"source": source, "status": statuses.get(source, "ok"), "checked_at": checked_at, "revision": checked_at}
            for source in ("catalog", "palomar", "github", "arxiv", "openalex", "delphi")
        ],
        "candidates": list(candidates),
    }


def run(observation, previous=None, exact_paper=None, **inputs):
    reports = []
    child_calls = []
    args = {"previous_receipt": previous or {}, "previous_program_id": "", **SCOPE, **inputs}
    result = {"status": "ok", "signals": {"packet": observation, "packet_sha256": "3" * 64}}
    child = SimpleNamespace(meta=lambda: {"digest": "4" * 64})
    stub = SimpleNamespace(
        inputs=lambda: args,
        envelope=lambda name, version, inputs: {"program": name, "version": version, "inputs": inputs, "phase": "validate"},
        child_envelope=lambda handle, **kwargs: result,
        classify=lambda exc: ("unavailable", "binding_error"),
        report=reports.append,
    )

    def discover(**kwargs):
        child_calls.append(kwargs)
        return child

    def preview(**kwargs):
        assert kwargs == {"catalog": "wowii", "external_id": "268", "definition": [61], "skip_priority": True}
        if any(row["source"] == "catalog" and row["status"] == "unavailable" for row in observation["coverage"]):
            raise RuntimeError("catalog not reachable")
        catalog = observation["catalog"]
        source = {
            "catalog": catalog["catalog"], "externalId": catalog["external_id"], "statement": catalog["statement"],
            "status": catalog["status"], "pageUrl": catalog["url"], "definitions": [{"id": 61, "text": "public definition"}],
        }
        return SimpleNamespace(raw=lambda: {"snapshot": {"source": source, "capturedAt": observation["collected_at"]}})

    def exact(**kwargs):
        assert kwargs == {"id": "2607.07851", "provider": "arxiv"}
        assert exact_paper is not None
        return SimpleNamespace(raw=lambda: exact_paper)

    variables = runpy.run_path(str(PROGRAM), init_globals={
        "program": stub, "lib": SimpleNamespace(math_research=SimpleNamespace(priority_discovery=discover)),
        "math_research": SimpleNamespace(catalog=SimpleNamespace(preview=preview)),
        "web_search": SimpleNamespace(scholarly=SimpleNamespace(paper=exact)),
    })
    assert len(reports) == 1
    return reports[0], child_calls, variables


def receipt(observation, previous=None):
    envelope, calls, _ = run(observation, previous)
    assert calls == [SCOPE]
    return envelope["signals"]["receipt"], envelope["status"]


def test_baseline_and_no_change_from_dates_rank_or_bulk_revision():
    a = candidate("palomar", "PALOMAR-2026-0001", version="1")
    b = candidate("github", "owner/repo#42", status="open")
    first, status = receipt(packet(FIRST, [a, b]))
    assert first["disposition"] == "baseline"
    assert status == "ok"
    a["title"] = "Changed title"
    a["retrieved_at"] = SECOND
    later, status = receipt(packet(SECOND, [b, a]), first)
    assert status == "ok"
    assert later["disposition"] == "unchanged"
    assert later["changes"] == []
    assert later["watch_id"] == first["watch_id"]
    assert later["previous_receipt_id"] == first["receipt_id"]
    assert later["receipt_id"] != first["receipt_id"]


def test_material_changes_keep_stable_identity_across_refresh_dates():
    paper = candidate("arxiv", "2611.01234v1", version="1")
    journal = candidate("openalex", "W123", status="published", venue="Journal A")
    issue = candidate("github", "owner/repo#42", status="open")
    first, _ = receipt(packet(FIRST, [paper, journal, issue]))

    updated = [
        candidate("arxiv", "2611.01234v2", version="2"),
        candidate("openalex", "W123", status="retracted", venue="Journal A"),
        candidate("github", "owner/repo#42", status="closed"),
        candidate("palomar", "PALOMAR-2026-0001", version="1"),
    ]
    observation = packet(SECOND, updated)
    observation["catalog"].update(statement="updated statement", status="solved")
    later, status = receipt(observation, first)
    assert status == "ok"
    assert later["disposition"] == "changed"
    assert {(change["source"], change["kind"]) for change in later["changes"]} == {
        ("arxiv", "source_version_changed"), ("openalex", "retraction_reported"),
        ("github", "venue_status_changed"), ("palomar", "new_candidate"),
        ("catalog", "source_version_changed"), ("catalog", "venue_status_changed"),
    }
    arxiv = next(change for change in later["changes"] if change["source"] == "arxiv")
    assert arxiv["candidate_id"] == "2611.01234"
    observation["collected_at"] = THIRD
    retry, _ = receipt(observation, first)
    assert retry["changes"] == later["changes"]


def test_outage_never_removes_candidate_and_partial_positive_changes_survive():
    a = candidate("palomar", "PALOMAR-2026-0001", version="1")
    b = candidate("github", "owner/repo#42", status="open")
    first, _ = receipt(packet(FIRST, [a, b]))
    a["version"] = "2"
    outage, status = receipt(packet(SECOND, [a], palomar="partial", github="unavailable", catalog="unavailable"), first)
    assert status == "partial"
    assert outage["disposition"] == "changed"
    assert outage["state"]["github"] == first["state"]["github"]
    assert outage["state"]["catalog"] == first["state"]["catalog"]
    assert [change["source"] for change in outage["changes"]] == ["palomar"]
    restored, _ = receipt(packet(THIRD, [a, b]), outage)
    assert restored["changes"] == []
    assert restored["disposition"] == "unchanged"


def test_missing_basis_and_conflicting_candidates_are_inconclusive():
    a = candidate("arxiv", "2611.01234", version="1")
    b = candidate("arxiv", "2611.01234", version="2")
    first, status = receipt(packet(FIRST, [a, b, a]))
    assert status == "partial"
    assert first["disposition"] == "inconclusive"
    assert first["state"]["arxiv"]["facts"] == {}
    restored, status = receipt(packet(SECOND, [b]), first)
    assert status == "ok"
    assert restored["disposition"] == "baseline"
    assert restored["changes"] == []


def test_real_arxiv_category_and_repository_scope_form_the_watch_identity():
    a = candidate("github", "owner/first#42", status="open")
    b = candidate("github", "owner/second#42", status="closed")
    envelope, calls, _ = run(packet(FIRST, [a, b]), arxiv_category="math.CO")
    first = envelope["signals"]["receipt"]
    assert calls == [{**SCOPE, "arxiv_category": "math.CO"}]
    assert len(first["state"]["github"]["facts"]) == 2
    rejected, calls, _ = run(packet(SECOND, [a, b]), first, arxiv_category="math.NT")
    assert not calls
    assert rejected["status"] == "failed"


def test_exact_pinned_arxiv_version_and_withdrawal_require_same_paper():
    observation = packet(FIRST, [candidate("arxiv", "2607.07851v2", version="v2")])
    observation["claim"].update(
        sourceVersion="arXiv:2607.07851v1", sourceLocator="https://arxiv.org/html/2607.07851v1#S3.Thmtheorem12",
        catalogReferenceUrl="http://arxiv.org/abs/2607.07851v1",
    )

    def exact(version, *, base="2607.07851", withdrawn=False):
        return {
            "coverage": [{"provider": "arxiv", "status": "ok", "retrievedAt": observation["collected_at"]}],
            "papers": [{"provider": "arxiv", "arxivId": base, "version": version,
                        "canonicalUrl": "https://arxiv.org/abs/" + base + "v" + str(version), "withdrawn": withdrawn}],
        }

    envelope, _, _ = run(observation, exact_paper=exact(2, withdrawn=True))
    first = envelope["signals"]["receipt"]
    assert envelope["status"] == "ok"
    assert {(item["source"], item["kind"], item["candidate_id"]) for item in first["changes"]} == {
        ("arxiv_primary", "source_version_changed", "2607.07851"),
        ("arxiv_primary", "retraction_reported", "2607.07851"),
    }
    assert first["state"]["arxiv"]["facts"] == {}

    observation["collected_at"] = SECOND
    for wrong in (exact(3, base="2607.07852"), exact(1)):
        envelope, _, _ = run(observation, first, exact_paper=wrong)
        next_receipt = envelope["signals"]["receipt"]
        assert envelope["status"] == "partial"
        assert next_receipt["disposition"] == "inconclusive"
        assert next_receipt["state"]["arxiv_primary"] == first["state"]["arxiv_primary"]
        assert next_receipt["changes"] == []


def test_delphi_distinct_venue_not_palomar_mirror():
    first, _ = receipt(packet(FIRST))
    registry_mirror = candidate("delphi", "mirror", url="https://data.palomar-registry.org/entries/test-v1.json")
    actual_submission = candidate("delphi", "venue-41", status="submitted")
    newer, _ = receipt(packet(SECOND, [registry_mirror, actual_submission]), first)
    assert [(item["source"], item["candidate_id"]) for item in newer["changes"]] == [("delphi", "venue-41")]


def test_github_index_closed_does_not_reverse_verified_merge():
    url = "https://github.com/Owner/Repo/pull/42"
    first, _ = receipt(packet(FIRST, [candidate("github", "42", version="a" * 40, status="merged", url=url)]))
    later, _ = receipt(packet(SECOND, [candidate("github", "42", status="closed", url=url.lower())]), first)
    assert later["disposition"] == "unchanged"
    assert later["state"]["github"] == first["state"]["github"]


def test_reject_invalid_or_cross_scope_baseline_before_public_calls():
    first, _ = receipt(packet(FIRST))
    forged = dict(first, claim_id="another-claim")
    envelope, calls, _ = run(packet(SECOND), forged)
    assert envelope["status"] == "failed"
    assert not calls
    envelope, calls, _ = run(packet(SECOND), first, public_queries=["Different theorem"])
    assert envelope["status"] == "failed"
    assert not calls
    envelope, _, _ = run(packet(FIRST), first)
    assert envelope["status"] == "failed"
    assert envelope["errors"][0]["class"] == "invalid_response"


def test_candidate_state_and_alerts_are_bounded():
    first, _ = receipt(packet(FIRST))
    rows = [candidate("openalex", f"W{i}", status="published") for i in range(30)]
    later, status = receipt(packet(SECOND, rows), first)
    assert status == "partial"
    assert later["change_count"] == 16
    assert len(later["changes"]) == 12
    assert later["changes_truncated"]
    assert len(later["state"]["openalex"]["facts"]) == 16


def test_recurring_refresh_keeps_prior_on_failure_and_respects_lease_and_cadence(tmp_path):
    calls = []
    t0 = datetime(2026, 11, 29, 12, tzinfo=timezone.utc)
    now = [t0]

    def collect(scope, prior):
        assert scope == SCOPE
        calls.append(prior)
        if len(calls) == 2:
            return SCRIPT.unavailable("fixture outage")
        previous = SCRIPT.receipt_of(prior) if prior else None
        envelope, _, _ = run(packet(SCRIPT.stamp(now[0])), previous)
        return {"id": f"prog_{len(calls)}", "program_name": PROGRAM.stem}, envelope

    interval = timedelta(hours=12)
    refresh = lambda: SCRIPT.refresh(tmp_path, SCOPE, interval, collect, lambda: now[0])
    first, code = refresh()
    assert first["disposition"] == "baseline"
    assert code == 0
    assert refresh()[0]["status"] == "not_due"
    now[0] += interval
    with (tmp_path / ".refresh.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        assert refresh()[0]["status"] == "already_running"
    failed, code = refresh()
    assert failed["baseline_receipt_id"] == first["receipt_id"]
    assert failed["status"] == "unavailable"
    assert code == 2
    now[0] += interval
    latest, code = refresh()
    assert latest["disposition"] == "unchanged"
    assert code == 0
    assert calls[1] == calls[2]
    assert len(list(tmp_path.glob("watch_receipt_*.json"))) == 2
    with pytest.raises(ValueError, match="different watch scope"):
        SCRIPT.refresh(tmp_path, dict(SCOPE, claim_id="claim-other"), interval, collect, lambda: now[0])


def test_refresh_calls_governed_runtime_with_exact_previous_receipt(monkeypatch):
    first, _ = receipt(packet(FIRST))
    second, _, _ = run(packet(SECOND), first, previous_program_id="prog_first")
    command_calls = []

    def invoke(command, **options):
        command_calls.append((command, options))
        return SimpleNamespace(stdout=json.dumps({
            "terminal": True,
            "program": {
                "id": "prog_second", "status": "PROGRAM_STATUS_SUCCEEDED",
                "program_name": SCRIPT.PROGRAM, "program_digest": "a" * 64,
                "stdout": json.dumps(second),
            },
        }))

    monkeypatch.setattr(SCRIPT.subprocess, "run", invoke)
    prior = {"envelope": {"signals": {"receipt": first}}, "runtime": {"id": "prog_first"}}
    runtime, envelope = SCRIPT.run_watch(SCOPE, prior)
    assert runtime["id"] == "prog_second"
    assert envelope == second
    command, options = command_calls[0]
    assert command[:5] == ["program-runtime", "library", "run", SCRIPT.PROGRAM, "--json"]
    provided = {key: json.loads(value) for key, _, value in (flag.partition("=") for flag in command[6::2])}
    assert provided == {**SCOPE, "previous_receipt": first, "previous_program_id": "prog_first"}
    assert options["timeout"] == 150
