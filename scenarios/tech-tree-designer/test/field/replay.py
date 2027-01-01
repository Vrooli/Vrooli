"""Exercise the real provider test, the share proxy and the attach handler offline.

Go overlays put the probes and one experimental struct field in the test builds
only. Synthetic authorization data stays in memory and is excluded from output.
"""
import argparse
import difflib
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PRODUCER = "agent-manager/api/internal/handlers"
CONSOLE = "web-console/api"
DEVICE = "device-control/api/handlers/deviceworkspace"
TEST = "TestDeviceTargetAuthorityUsesCurrentWorkspaceRunAndExactReceipt"
SOURCE = [
    f"{PRODUCER}/device_target_authority.go",
    f"{PRODUCER}/device_target_authority_test.go",
    "agent-manager/api/internal/orchestration/device_target_authority.go",
    f"{CONSOLE}/device_target_handoff.go",
    f"{CONSOLE}/browser_target_handoff.go",
    f"{CONSOLE}/device_targets_proxy.go",
    f"{CONSOLE}/browser_stream_proxy_test.go",
    f"{DEVICE}/agent_authority.go",
    f"{DEVICE}/agent.go",
    f"{DEVICE}/agent_test.go",
    f"{DEVICE}/handoff.go",
    f"{DEVICE}/handoff_test.go",
    f"{DEVICE}/module.go",
]


def require(ok, reason):
    if not ok:
        raise SystemExit(reason)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def capture():
    path = HERE.parent / "sda-triangle.json"
    raw = json.loads(path.read_text())
    graph = raw["graph"]
    selected = {"web-console", "device-control", "agent-manager"}
    nodes = {node["scenario"] for node in graph["nodes"]}
    require(selected <= nodes, "A handoff owner disappeared from the captured scope")
    direct = sorted([e["fromScenario"], e["toScenario"]] for e in graph["edges"]
                    if {e["fromScenario"], e["toScenario"]} <= selected
                    and e["fromScenario"] != e["toScenario"])
    errors = sorted(row["scenario"] for row in graph["errors"]
                    if row["scenario"] in selected and "multiple_go_mod_files" in row["message"])
    return {"sha256": digest(path), "computedAt": raw["computedAt"], "nodes": len(nodes),
            "edges": len(graph["edges"]), "directAmongOwners": direct,
            "multiModuleErrorsAmongOwners": errors, "allErrors": len(graph["errors"])}


def overlay_copy(src, scratch, anchor, addition):
    original = src.read_text()
    require(original.count(anchor) == 1, f"Revisit the overlay for {src}")
    dest = scratch / src.name
    dest.write_text(original.replace(anchor, anchor + addition))
    return {str(src): str(dest)}


def probe(package, scratch, overlay, name="TestAtlasHandoff", cases=None):
    path = scratch / "overlay.json"
    path.write_text(json.dumps({"Replace": overlay}))
    env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOPROXY="off",
               ATLAS_CASES=json.dumps(cases))
    proc = subprocess.run(["go", "test", "-mod=readonly", "-count=1", "-v",
                           "-overlay", str(path), "-run", f"^{name}$", "."],
                          cwd=package, env=env, text=True, capture_output=True, timeout=300)
    # Never treat a skipped or unmatched test as evidence.
    lines = proc.stdout.splitlines()
    if proc.returncode or not any(line.startswith(f"--- PASS: {name} (") for line in lines):
        print(proc.stderr, file=sys.stderr)
        for line in lines:
            if "ATLAS " not in line and "grant_receipt" not in line:
                print(line, file=sys.stderr)
        raise SystemExit(f"No passing result for {package}/{name}")
    rows = [json.loads(line.split("ATLAS ", 1)[1]) for line in lines if "ATLAS " in line]
    if cases is None:
        require(len(rows) == 1, "Expected one successful share/verification response")
        return rows[0]
    require(sorted(r["case"] for r in rows) == sorted(cases), f"Missing or repeated case in {package}")
    return {row["case"]: {k: v for k, v in row.items() if k != "case"} for row in rows}


def run(scenarios, scratch):
    sources = {f"scenarios/{file}": digest(scenarios / file) for file in SOURCE}
    graph = capture()
    # Observe the reply only after the provider's own test compares both callers.
    test = scenarios / PRODUCER / "device_target_authority_test.go"
    overlay = overlay_copy(test, scratch,
                           "require.Equal(t, issued.Body.String(), agentCheck.Body.String())",
                           '\n\tt.Logf("ATLAS %s", issued.Body.Bytes())')
    current = probe(test.parent, scratch, overlay, TEST)
    require(set(current) == {"target_id", "owner_key", "run_id", "grant_receipt", "expires_at"},
            "Provider wire shape changed. Reopen the decision.")
    changes = {"current": {}, "proposed": {"handoff_id": "fixture-14"},
               "wrong_target": {"target_id": "android-device-2"},
               "unrelated": {"unrelated_key": "fixture-14"}}
    cases = {name: current | fields for name, fields in changes.items()}

    def client(folder, patch=None):
        package = scenarios / folder
        virtual = package / "atlas_handoff_test.go"
        require(not virtual.exists(), f"Overlay path occupied in {package}")
        source = HERE / folder.split("/")[0] / "field_test.go"
        tests = {str(virtual): str(source), **(patch or {})}
        return probe(package, scratch, tests, cases=cases)

    web = client(CONSOLE)
    device = client(DEVICE)
    patch = overlay_copy(scenarios / DEVICE / "agent_authority.go", scratch,
                         "type deviceTargetDecision struct {",
                         '\n\tHandoffID string `json:"handoff_id,omitempty"`')
    adapted = client(DEVICE, patch)
    require(all(digest(scenarios / file) == sources[f"scenarios/{file}"] for file in SOURCE),
            "Source changed during replay")
    return {"graph": graph, "sources_sha256": sources, "reply_fields": sorted(current),
            "runs": {name: {"reply_changes": change, "web_console_share": web[name],
                            "device_control_attach": device[name],
                            "experimental_device_control_attach": adapted[name]}
                     for name, change in changes.items()}}


def decision(result, receipt):
    """Expected projection for this one case, independent of any Atlas API design."""
    graph = result["graph"]
    runs = result["runs"]
    proposal = runs["proposed"]
    require(not graph["directAmongOwners"] and len(graph["multiModuleErrorsAmongOwners"]) == 3,
            "Revisit graph coverage")
    require(proposal["web_console_share"]["relays"] == ["original five fields"],
            "Relay behavior changed")
    require(proposal["device_control_attach"]["error"] == "agent_authority_unavailable"
            and proposal["device_control_attach"]["if_relay_copied_all_fields"] == 400,
            "Recheck Device Control's two independent readers")
    for key, statuses in [("web_console_share", [200, 200, 403, 200]),
                          ("device_control_attach", [200, 503, 403, 503]),
                          ("experimental_device_control_attach", [200, 200, 403, 503])]:
        actual = [runs[name][key]["status"] for name in ("current", "proposed", "wrong_target", "unrelated")]
        require(actual == statuses, f"Reopen {key}, observed {actual}")
    return {
        "receipt_sha256": digest(receipt),
        "direct_imports_among_owners": 0, "coverage": "partial",
        "producer": "agent-manager", "operation": "POST /api/v1/device/targets/authorize",
        "added_response_field": "handoff_id",
        "web-console": {"share_status": 200, "relays_added_field": False},
        "device-control": {"attach_status": 503, "error": "agent_authority_unavailable",
                           "experimental_attach_status": 200, "share_if_id_forwarded": 400},
        "producer_alone": "blocked", "upgrade_first": ["device-control"],
        "private_status_impact": "unassessed",
    }


def compare(expected, actual, message):
    if expected != actual:
        diff = difflib.unified_diff(expected.splitlines(True), actual.splitlines(True),
                                    fromfile="expected", tofile="actual")
        raise SystemExit("".join(diff) + message)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=Path.home() / "Vrooli")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--print", action="store_true", help="emit new observations for review")
    mode.add_argument("--expected", action="store_true", help="show the saved case's decision without running Go")
    mode.add_argument("--atlas", type=Path, help="also check a normalized Atlas answer against a fresh replay")
    args = parser.parse_args()
    receipt = HERE.parents[1] / "api/internal/assessment/receipt.json"
    if args.expected:
        print(json.dumps(decision(json.loads(receipt.read_text()), receipt), indent=2))
        sys.exit()
    with TemporaryDirectory() as tmp:
        data = run(args.repo.resolve() / "scenarios", Path(tmp))
    rendered = json.dumps(data, indent=2) + "\n"
    if args.print:
        print(rendered, end="")
    else:
        compare(receipt.read_text(), rendered, "Evidence changed. Reopen the decision.")
        expected = decision(data, receipt)
        if args.atlas:
            def normalized(obj):
                return json.dumps(obj, sort_keys=True, indent=2) + "\n"
            compare(normalized(expected), normalized(json.loads(args.atlas.read_text())),
                    "Atlas answer disagrees with the release decision.")
            print("PASS   Atlas answer matches the captured case.")
        print("PASS   Web Console share 200, Device Control attach 200 → 503 → 200. Both controls held.")
