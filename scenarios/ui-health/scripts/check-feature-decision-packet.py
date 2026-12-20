"""Replay a synthetic UI Health feature loss through the Hub's stored packet check.

Requires Pillow, Go and the local module cache. No browser capture or live ask.
"""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from test_prepare_feature_decision_cards import FeatureDecisionCardTests, MODULE


def main():
    fixture = FeatureDecisionCardTests()
    card = MODULE.build_cards(fixture.diff(), *fixture.inventories())["cards"][0]
    with tempfile.TemporaryDirectory() as temp:
        packet = Path(temp) / "synthetic.json"
        packet.write_text(json.dumps({"Card": card, "Page": MODULE.render_card(card)}), encoding="utf-8")
        test = "TestPacketCheckFeatureDecisionFromStoredAttachments"
        result = subprocess.run(
            ["go", "test", "./internal/hub", "-count=1", "-json", "-run",
             f"^({test}|TestFeatureDecisionCard.*|TestValidateFeatureDecisionCard.*|TestCheckFeatureDecisionCards.*)$"],
            cwd=HERE.parents[1] / "notification-hub/api",
            env={**os.environ, "HUB_TEST_FEATURE_PACKET": str(packet), "GOPROXY": "off", "GOTOOLCHAIN": "local"},
            stdout=subprocess.PIPE, text=True, timeout=120, check=False,
        )
    rows = [json.loads(line) for line in result.stdout.splitlines() if line.startswith("{")]
    passed = {row["Test"] for row in rows if row.get("Test") and row["Action"] == "pass"}
    if result.returncode or test not in passed:
        print(result.stdout[-2500:], file=sys.stderr)
        return 1 if any(row["Action"] == "fail" and row.get("Test") for row in rows) else 75
    print(f"{test} passed. The stored synthetic packet accepted valid evidence and flagged missing, unreadable and disabled content.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
