"""The review path: a finding's scope, and closing only on an independent check.

Mirrors the `Finding` model in `Assessment.lean`, where the invariants are proved and the
`review` vectors are printed; `test_assessment.py` replays those vectors here, so a rule
changed in one place without the other fails a test.

A finding is feedback about one *part*, one whole *version*, or a *process* the owner
controls (a skill, a tool, a style). It is fixed by someone and verified by someone else:
the maker never verifies its own fix. A process finding closes only if it named an owner,
so the fix lands on a capability rather than on one page.

This module is pure logic over plain dicts. It stores nothing and routes nothing; the
engine (`assessment.py`) and the ledger (`tools/deliverable-records`) own those.
"""
from __future__ import annotations

SCOPES = ("part", "version", "process")
STAGES = ("opened", "fixed", "verified")
DISPOSITIONS = ("opened", "revising", "applied", "declined")


def fix_finding(finding: dict, who: str) -> dict:
    """Record a fix, naming who did it."""
    return {**finding, "stage": "fixed", "fixer": who}


def verify_finding(finding: dict, who: str) -> dict:
    """Verify a fixed finding. A verifier who is not the fixer advances it; a self-verification is a no-op."""
    if finding.get("stage") == "fixed" and who != finding.get("fixer"):
        return {**finding, "stage": "verified", "verifier": who}
    return finding


def finding_closeable(finding: dict) -> bool:
    """A finding closes only when verified; a process finding also names an owner."""
    if finding.get("stage") != "verified":
        return False
    if finding.get("scope") == "process":
        return finding.get("owner") is not None
    return True


def is_independent(finding: dict, verifier: str) -> bool:
    """Whether `verifier` may verify this finding without being its fixer."""
    return verifier != finding.get("fixer")


def flag_open(dismissed: bool, target_confident: bool) -> bool:
    """Whether a related-work flag still opens work on its target version's aspect.

    A flag is open until the target is independently assessed for that aspect (a confident number) or the owner
    dismisses it. A flag carries no score, so a provisional target number never closes it. Mirrors `flagOpen`."""
    return not dismissed and not target_confident


def disposition_open(disposition: str) -> bool:
    """Whether an operator finding still needs the owner's attention.

    `opened` and `revising` are open; `applied` and `declined` close it. Mirrors `dispositionOpen`."""
    return disposition in ("opened", "revising")
