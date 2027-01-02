"""Check the product, test and browser links without contacting an API."""
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REGISTRY = ROOT / "requirements"


def read(path):
    return json.loads(path.read_text())


def verify():
    entries = re.findall(r"^- \[([ x])\] (OT-P\d-\d+) \|", (ROOT / "PRD.md").read_text(), re.M)
    targets = {target for _, target in entries}
    completed = {target for check, target in entries if check == "x"}
    assert len(targets) == len(entries), "Duplicate operational target"
    assert targets, "No operational targets"
    owners = {}
    referenced = set()
    checks = set()
    modules = read(REGISTRY / "index.json")["imports"]
    assert sorted(modules) == sorted(str(p.relative_to(REGISTRY)) for p in REGISTRY.glob("*/module.json")), "Unregistered or duplicate module"
    for name in modules:
        for row in read(REGISTRY / name)["requirements"]:
            key = row["id"]
            assert key not in owners, (name, "already registered", key)
            owners[key] = name
            assert row["prd_ref"] in targets, (key, "unknown target", row["prd_ref"])
            if row["prd_ref"] in completed:
                assert row["status"] == "complete", (row["prd_ref"], "checked off with open requirement", key)
            referenced.add(row["prd_ref"])
            assert row["validation"], (key, "no evidence")
            # Test Genie promotes a row when every validation says implemented.
            # A demonstration of the command cannot qualify an attended run.
            if row["status"] != "complete":
                assert any(v["status"] != "implemented" for v in row["validation"]), (
                    key, "open requirement would be auto-completed by sync"
                )
            for entry in row["validation"]:
                ref = entry["ref"].split("#")[0]
                path, _, target = ref.partition(":")
                assert (ROOT / path).is_file(), (key, "missing evidence", ref)
                if target:
                    assert re.search("^" + re.escape(target) + ":", (ROOT/path).read_text(), re.M), (key, target)
                checks.add(ref)
    assert referenced == targets, ("unlinked targets", targets - referenced)
    selectors = read(ROOT / "ui/src/consts/selectors.manifest.json")["selectors"]
    flows = read(ROOT / "bas/registry.json")["playbooks"]
    assert {entry["file"] for entry in flows} == {str(p.relative_to(ROOT)) for p in ROOT.glob("bas/cases/**/*.json")}
    for item in flows:
        flow = read(ROOT / item["file"])
        assert flow["metadata"]["requirement"] in owners, item["file"]
        for selector in re.findall(r"@selector/([.\w-]+)", json.dumps(flow)):
            assert selector in selectors, (item["file"], selector)
    print(f"{len(targets)} targets, {len(owners)} requirements, {len(checks)} evidence sources, {len(flows)} browser workflows")


if __name__ == "__main__":
    verify()
