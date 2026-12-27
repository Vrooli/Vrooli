"""Content Desk readers use the shared final reporter without changing read/status policy."""
import contextlib
import io
import json
import sys
from pathlib import Path
from types import SimpleNamespace

KERNEL = Path(__file__).resolve().parents[1]
REPO = KERNEL.parents[2]
sys.path.insert(0, str(KERNEL))
sys.path.insert(0, str(KERNEL / "host"))

from host.program_helper import ProgramHelper  # noqa: E402


class Rows:
    def __init__(self, rows=()):
        self.rows = list(rows)

    def head(self, limit):
        return self.rows[:limit]

    def map(self, transform):
        return Rows(transform(row) for row in self.rows)

    def filter(self, predicate):
        return Rows(row for row in self.rows if predicate(row))

    def group_by(self, key):
        return {row[key]: 1 for row in self.rows}

    def count(self):
        return len(self.rows)


class NotFound(Exception):
    http_status = 404


def execute(name, inputs, bindings):
    path = REPO / "scenarios/content-desk/.vrooli/program-runtime" / f"{name}.py"
    contract = json.loads(path.with_suffix(".json").read_text())
    helper = ProgramHelper(contract["helpers"]["program"], contract["outputs"])
    reports = []
    original_report = helper.report

    def report(envelope=None):
        reports.append(envelope)
        return original_report(envelope)

    helper.report = report
    namespace = {"inputs": inputs, "gather": lambda *calls: [call() for call in calls], **bindings}
    helper._bind(namespace)
    namespace["program"] = helper
    output = io.StringIO()
    with contextlib.redirect_stdout(output):
        exec(compile(path.read_text(), str(path), "exec"), namespace)
    return contract, reports, output.getvalue()


def assert_one_report(contract, reports, raw, status):
    result = json.loads(raw)
    assert len(reports) == 1
    assert result["program"] == contract["name"]
    assert result["status"] == status
    assert result["phase"] == "report"
    return result


def board_bindings(*, campaign_error=None, capability_error=None, offer_error=None):
    calls = []

    def read(name, values=(), error=None, **kwargs):
        calls.append((name, kwargs))
        if error:
            raise error
        return Rows(values)

    bindings = {
        "content_desk": SimpleNamespace(
            campaigns=SimpleNamespace(list=lambda **kwargs: read("campaigns", error=campaign_error, **kwargs)),
            artifacts=SimpleNamespace(list=lambda **kwargs: read("drafts", **kwargs)),
            outreach=SimpleNamespace(summary=lambda: read("outreach", [{"overview": {
                "approvalBoundary": "Operator review and separate send grant",
                "preparedPacketCount": 17, "nextActions": ["Review packets"],
            }}])),
            capabilities=SimpleNamespace(list=lambda **kwargs: read("capabilities", error=capability_error, **kwargs)),
        ),
        "offer_desk": SimpleNamespace(offers=SimpleNamespace(
            release_ladder=lambda **kwargs: read("offer_ladder", error=offer_error, **kwargs))),
    }
    return bindings, calls


def test_capabilities_read_reports_successful_absence_and_unavailable_read():
    calls = []
    capability = {"id": "cap-1", "medium": "text", "owner": "marketing",
                  "definitionStatus": "defined", "implementationStatus": "implemented",
                  "operationalReadiness": "ready", "outputQuality": "good",
                  "distributionConnectivity": "connected", "readinessLimitations": ["fixture"],
                  "latestQualification": {"observedAt": "2026-11-24", "maxAgeSeconds": 60}}

    def list_capabilities(**kwargs):
        calls.append(("list", kwargs))
        return Rows([capability])

    def get_missing(**kwargs):
        calls.append(("get", kwargs))
        raise NotFound("missing")

    bindings = {"content_desk": SimpleNamespace(capabilities=SimpleNamespace(
        list=list_capabilities, get=get_missing))}
    contract, reports, raw = execute("capabilities-read", {"medium": "text", "capability": "missing"}, bindings)
    result = assert_one_report(contract, reports, raw, "ok")
    assert calls == [("list", {"medium": "text"}), ("get", {"alias": "missing"})]
    assert result["signals"]["total"] == 1
    assert result["signals"]["focus_found"] is False
    assert result["signals"]["readiness"]["definition_status"] == {"defined": 1}

    def unavailable(**kwargs):
        calls.append(("list-error", kwargs))
        raise RuntimeError("connection refused")

    calls.clear()
    bindings = {"content_desk": SimpleNamespace(capabilities=SimpleNamespace(list=unavailable, get=get_missing))}
    contract, reports, raw = execute("capabilities-read", {}, bindings)
    result = assert_one_report(contract, reports, raw, "unavailable")
    assert calls == [("list-error", {})]
    assert result["errors"][0]["class"] == "scenario_unreachable"
    assert result["errors"][0]["where"] == "collect"


def test_board_read_preserves_required_and_optional_read_status_policy():
    bindings, calls = board_bindings()
    contract, reports, raw = execute("board-read", {}, bindings)
    result = assert_one_report(contract, reports, raw, "ok")
    assert calls == [("campaigns", {}), ("drafts", {}), ("capabilities", {}),
                     ("outreach", {}), ("offer_ladder", {"rows": "entries"})]
    assert result["signals"]["changes_status"] == "no_baseline"
    assert result["signals"]["campaign_total"] == result["signals"]["draft_total"] == 0
    assert result["signals"]["capability_read_status"] == result["signals"]["offer_read_status"] == "read"

    bindings, calls = board_bindings(capability_error=RuntimeError("connection refused"),
                                     offer_error=RuntimeError("connection refused"))
    contract, reports, raw = execute("board-read", {}, bindings)
    result = assert_one_report(contract, reports, raw, "partial")
    assert len(calls) == 5
    assert result["signals"]["capability_read_status"] == result["signals"]["offer_read_status"] == "unavailable"
    assert [error["class"] for error in result["errors"]] == [
        "capabilities_unavailable", "offer_readiness_unavailable"]

    bindings, calls = board_bindings(campaign_error=RuntimeError("connection refused"))
    contract, reports, raw = execute("board-read", {}, bindings)
    result = assert_one_report(contract, reports, raw, "unavailable")
    assert len(calls) == 5
    assert result["errors"][0]["class"] == "scenario_unreachable"
    assert result["errors"][0]["where"] == "collect"


def test_board_filters_by_scope_before_counting_matching_and_comparing():
    bindings, _ = board_bindings()
    desk = bindings["content_desk"]
    desk.campaigns.list = lambda: Rows([
        {"id": "a", "name": "Fixture evaluation", "workScope": "production", "status": "active",
         "scenarioNames": ["launch"]},
        {"id": "b", "name": "Launch", "work_scope": "fixture", "status": "active", "scenarioNames": ["hidden"]},
        {"id": "c", "workScope": "evaluation", "status": "active"},
    ])
    desk.artifacts.list = lambda: Rows([
        {"id": "1", "campaignId": "a", "status": "blocked"},
        {"id": "2", "campaign_id": "b", "status": "approved"},
        {"id": "3", "campaignId": "c", "status": "reviewed"},
        {"id": "4", "oneOff": True, "status": "unrecognized"},
    ])
    baseline = {"campaigns": {"a": "active", "b": "active"}, "drafts": {"1": "drafted", "2": "approved"}}
    result = assert_one_report(*execute("board-read", {"baseline": baseline}, bindings), "ok")
    signals = result["signals"]
    assert signals["campaign_total"] == 1
    assert signals["draft_total"] == signals["excluded_draft_count"] == signals["excluded_campaign_count"] == 2
    assert signals["campaign_snapshot"] == {"a": "active"}
    assert signals["draft_snapshot"] == {"1": "blocked", "4": "unrecognized"}
    assert signals["offer_readiness"]["launch_scenarios"] == ["launch"]
    assert [row["draft_id"] for row in signals["current_work"]] == ["1", "4"]
    assert "Verify" in signals["current_work"][1]["next_action"]
    assert any("Resolve the blocking gate" in action for action in signals["blockers"])
    assert signals["changes"]["campaigns"]["removed"] == signals["changes"]["drafts"]["removed"] == []
    assert signals["changes"]["drafts"]["status_changed"][0]["to"] == "blocked"
    assert signals["outreach_read_status"] == "read"
    assert signals["outreach"]["prepared_packet_count"] == 17
    assert signals["outreach"]["approved_count"] == signals["outreach"]["delivered_count"] == 0
    assert signals["outreach"]["next_actions"] == ["Review packets"]
    assert "separate send grant" in signals["outreach"]["approval_boundary"]


def test_board_missing_scope_and_orphaned_work_cannot_claim_removals():
    bindings, _ = board_bindings()
    desk = bindings["content_desk"]
    desk.campaigns.list = lambda: Rows([{"id": "legacy", "status": "active"}])
    desk.artifacts.list = lambda: Rows([{"id": "1", "campaignId": "missing", "status": "approved"}])
    inputs = {"baseline": {"campaigns": {"legacy": "active"}}}
    result = assert_one_report(*execute("board-read", inputs, bindings), "partial")
    assert result["errors"][0]["class"] == "unknown_work_scope"
    assert result["signals"]["changes_status"] == "incomplete"
    assert result["signals"]["changes"] is None
    assert result["signals"]["current_work"] == result["signals"]["active_campaigns"] == []


def test_board_outreach_missing_malformed_or_offline_preserves_production_work():
    def offline():
        raise RuntimeError("connection refused")

    for summary in (offline, lambda: Rows(), lambda: Rows([{"overview": {}}])):
        bindings, _ = board_bindings()
        desk = bindings["content_desk"]
        desk.outreach.summary = summary
        desk.campaigns.list = lambda: Rows([{"id": "a", "workScope": "production", "status": "active"}])
        result = assert_one_report(*execute("board-read", {}, bindings), "partial")
        assert result["signals"]["campaign_total"] == 1
        assert result["signals"]["outreach_read_status"] == "unavailable"
        assert result["signals"]["outreach"] is None
        assert result["errors"][0]["class"] == "outreach_unavailable"
        assert "content-desk/outreach/summary" not in result["evidence"]


def test_board_applies_row_cap_after_campaign_and_draft_scope():
    bindings, _ = board_bindings()
    desk = bindings["content_desk"]
    fixtures = [{"id": f"f{i}", "workScope": "fixture"} for i in range(81)]
    drafts = [{"id": f"d{i}", "campaignId": f"f{i}"} for i in range(81)]
    desk.campaigns.list = lambda: Rows(fixtures + [{"id": "live", "status": "active", "workScope": "production"}])
    desk.artifacts.list = lambda: Rows(drafts + [{"id": "work", "campaignId": "live", "status": "drafted"}])
    inputs = {"baseline": {"campaigns": {"f80": "active"}, "drafts": {"d80": "drafted"}}}
    result = assert_one_report(*execute("board-read", inputs, bindings), "ok")
    signals = result["signals"]
    assert signals["excluded_campaign_count"] == signals["excluded_draft_count"] == 81
    assert signals["campaign_snapshot"] == {"live": "active"}
    assert signals["draft_snapshot"] == {"work": "drafted"}
    assert signals["truncated"] is False
    assert signals["changes"]["campaigns"]["removed"] == signals["changes"]["drafts"]["removed"] == []

    desk.artifacts.list = lambda: Rows([{"id": f"p{i}", "campaignId": "live", "status": "drafted"} for i in range(81)])
    result = assert_one_report(*execute("board-read", inputs, bindings), "partial")
    assert result["signals"]["truncated"] is True
    assert result["signals"]["draft_total"] == 80
    assert result["signals"]["changes_status"] == "incomplete"
    assert result["errors"][0]["class"] == "row_cap_reached"
