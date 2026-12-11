"""Generate and summarize the weekly per-owner host-headroom report."""

import json

try:
    inputs = program.inputs()
except NameError:
    inputs = {}

report_type = str(inputs.get("report_type", "weekly")).strip()
envelope = {
    "program": "system-monitor.owner-headroom-weekly",
    "version": "5",
    "status": "failed",
    "phase": "validate",
    "inputs": {"report_type": report_type},
    "signals": {},
    "errors": [],
    "evidence": [],
}


def step_validate():
    if report_type != "weekly":
        return program.fail("failed", "invalid_input", "report_type must be weekly", "validate")
    return "act"


def step_act():
    envelope["phase"] = "act"
    try:
        response = system_monitor.reports.generate(type="weekly")
        meta = response.meta()
        report = meta.get("report") if isinstance(meta, dict) else None
        if not isinstance(report, dict):
            return program.fail("failed", "invalid_response", "report generation returned no report object", "act")
        if report.get("reportType") != "weekly" or not report.get("reportId"):
            return program.fail("failed", "invalid_response", "report response lacks the weekly report identity", "act")

        envelope["signals"].update({
            "report_id": report.get("reportId"),
            "report_type": report.get("reportType"),
            "generated_at": report.get("generatedAt"),
        })
        recommendations = report.get("recommendations", [])
        if not isinstance(recommendations, list):
            return program.fail("failed", "invalid_response", "report recommendations is not a list", "act")
        recommendations = [item for item in recommendations if isinstance(item, str)]
        action_items = recommendations[:8]
        envelope["signals"]["action_items"] = action_items
        envelope["signals"]["action_items_truncated"] = len(recommendations) > 4
        owner_resources = report.get("ownerResources")
        if not isinstance(owner_resources, dict):
            envelope["status"] = "partial"
            envelope["signals"]["owner_resources"] = {"available": False}
            envelope["errors"].append({
                "class": "missing_owner_resources",
                "detail": "the report response does not contain owner-resource accounting",
                "where": "act",
            })
            return "report"

        owner_rows = owner_resources.get("owners", [])
        if not isinstance(owner_rows, list):
            return program.fail("failed", "invalid_response", "owner_resources.owners is not a list", "act")

        unknown_split = owner_resources.get("unknownOwnerBreakdown", {})
        if not isinstance(unknown_split, dict):
            unknown_split = {}
        observed_vram_rows = [
            row for row in owner_rows
            if isinstance(row, dict) and float(row.get("peakSingleProcessVramGib", row.get("peak_single_process_vram_gib", 0)) or 0) > 0
        ]
        rankings = owner_resources.get("rankings", {})
        if not isinstance(rankings, dict):
            rankings = {}
        envelope["signals"]["owner_resources"] = {
            "available": True,
            "window_start": owner_resources.get("windowStart"),
            "window_end": owner_resources.get("windowEnd"),
            "complete": owner_resources.get("complete") is True,
            "attribution_complete": owner_resources.get("attributionComplete") is True,
            "swap_coverage_complete": owner_resources.get("swapCoverageComplete") is True,
            "swap_measured_samples": owner_resources.get("swapMeasuredSamples", 0),
            "swap_unknown_samples": owner_resources.get("swapUnknownSamples", 0),
            "swap_coverage_start": owner_resources.get("swapCoverageStart"),
            "swap_coverage_end": owner_resources.get("swapCoverageEnd"),
            "returned_process_groups": owner_resources.get("returnedProcessGroups", 0),
            "owner_count": owner_resources.get("ownerCount", len(owner_rows)),
            "owners_truncated": owner_resources.get("ownersTruncated", False),
            "inventory_hint": owner_resources.get("inventoryHint", ""),
            "ranking_attribution_policy": owner_resources.get("rankingAttributionPolicy", ""),
            "rankings": {
                "core_hours": rankings.get("coreHours", []),
                "rss_gib": rankings.get("rssGib", []),
                "swap_gib": rankings.get("swapGib", []),
                "source_group_counts": {
                    "core_hours": rankings.get("coreHoursProcessGroups", 0),
                    "rss_gib": rankings.get("rssProcessGroups", 0),
                    "swap_gib": rankings.get("swapProcessGroups", 0),
                },
                "selected_process_groups": rankings.get("selectedProcessGroups", 0),
                "cohort_policy": owner_resources.get("selectionMethod", ""),
                "capped": {
                    "core_hours": rankings.get("coreHoursCapped", False),
                    "rss_gib": rankings.get("rssCapped", False),
                    "swap_gib": rankings.get("swapCapped", False),
                },
            },
            "unknown_owner_breakdown": unknown_split,
            "resource_coverage": {
                "cpu_core_hours": "observed_for_union_selection; named rankings exclude unknown owner",
                "ram_process_mean_sum_gib": "observed_for_union_selection; named rankings exclude unknown owner",
                "swap_process_mean_sum_gib": "measured" if owner_resources.get("swapCoverageComplete") is True else "partial_or_unknown",
                "historical_vram_peak_gib": "observed_for_some_returned_owners" if observed_vram_rows else "unavailable_in_process_timeline",
                "vram_observed_owner_count": len(observed_vram_rows),
                "owner_attribution": "complete" if owner_resources.get("attributionComplete") is True else "partial_with_unknown_owner_row",
                "process_group_accounting": "complete" if owner_resources.get("complete") is True else "partial_or_capped",
            },
        }

        current_vram = report.get("currentVram", {})
        if not isinstance(current_vram, dict):
            current_vram = {}
        envelope["signals"]["current_vram"] = {
            "status": current_vram.get("status", "unavailable"),
            "observed_at": current_vram.get("observedAt"),
            "sensing_available": current_vram.get("sensingAvailable", False),
            "device_observed_use_free_and_reservations": current_vram.get("devices", []),
            "claim_reservations_separate_from_observed_use": current_vram.get("claims", []),
            "warnings": current_vram.get("warnings", []),
            "interpretation": "device used/free are live observations; claimed bytes and owner claims are reservations and are not added to observed use",
        }
        host_resources = report.get("hostResources", {})
        if not isinstance(host_resources, dict):
            host_resources = {}
        envelope["signals"]["host_resources"] = host_resources

        if owner_resources.get("complete") is not True:
            envelope["status"] = "partial"
            envelope["errors"].append({
                "class": "incomplete_accounting",
                "detail": "the owner-resource query had no data or reached its process-group cap",
                "where": "act",
            })
        if owner_resources.get("attributionComplete") is not True:
            envelope["status"] = "partial"
            envelope["errors"].append({
                "class": "unknown_owner",
                "detail": "one or more process groups have unknown attribution",
                "where": "act",
            })
        if owner_resources.get("swapCoverageComplete") is not True:
            envelope["status"] = "partial"
            envelope["errors"].append({
                "class": "incomplete_swap_coverage",
                "detail": "swap was not measured for every returned process sample across the report window",
                "where": "act",
            })
        if not observed_vram_rows:
            envelope["status"] = "partial"
            envelope["errors"].append({
                "class": "missing_vram_coverage",
                "detail": "the process-timeline source has no positive per-owner VRAM observations for this report window; zeros are not treated as measured no-use",
                "where": "act",
            })
        if envelope["status"] == "failed":
            envelope["status"] = "ok"
    except Exception as exc:
        status, klass = program.classify(exc)
        return program.fail(status, klass, str(exc)[:240], "act")
    return "report"


def step_report():
    envelope["phase"] = "report"
    program.report()
    return None


program.run({"validate": step_validate, "act": step_act, "report": step_report}, "validate")
