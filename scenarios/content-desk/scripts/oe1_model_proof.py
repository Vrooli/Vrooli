#!/usr/bin/env python3
"""Run OE1 card proof checks with Python's standard library only.

The research model executes checks with a temporary HOME. Reusing the existing
assertions here keeps the proof independent of a developer's user-site pytest
installation while retaining the exact card, hold-card, and reply-loop tests.
"""
from __future__ import annotations

import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

from test_oe1_send_gate import (  # noqa: E402
    test_oe1_blocked_route_becomes_source_linked_hold_card,
    test_oe1_send_gate_rule_verdict_is_visible_on_exact_card,
)
from test_outreach import ReplyApprovalLoopTest  # noqa: E402


def run_card_assertion(test) -> None:
    with tempfile.TemporaryDirectory(prefix="oe1-card-proof-") as directory:
        test(Path(directory))


def main() -> int:
    run_card_assertion(test_oe1_send_gate_rule_verdict_is_visible_on_exact_card)
    print("PASS exact card exposes rule verdict and source; send remains disabled")
    run_card_assertion(test_oe1_blocked_route_becomes_source_linked_hold_card)
    print("PASS blocked route creates source-linked hold card with no contact action")

    result = unittest.TextTestRunner(verbosity=2).run(
        unittest.TestSuite([ReplyApprovalLoopTest("test_reply_packet_to_receipt_delivery_loop")])
    )
    return 0 if result.wasSuccessful() else 1


if __name__ == "__main__":
    raise SystemExit(main())
