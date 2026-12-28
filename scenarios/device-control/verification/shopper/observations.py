"""Check the offline Aquila fixture contract, never a publication verdict."""

import hashlib
from pathlib import Path

AUTO = "observed automatic restart"
MANUAL = "observed no automatic restart, opening the installed successor manually"


def staged_digest(shop: Path, version: str) -> str:
    with (shop / f"Aquila-{version}.AppImage").open("rb") as artifact:
        return hashlib.file_digest(artifact, "sha256").hexdigest()


def check_observations(records: list[str], previous: str, successor: str) -> bool:
    """Require an ordered account of each action, including a failed restart."""
    if previous == successor:
        raise ValueError("Update requires two distinct builds")
    installed = f"observed installed file {successor}"
    manual = MANUAL in records
    steps = [
        ("download", f"observed download /home/shopper/Downloads/Aquila-0.0.1.AppImage {previous}"),
        ("launch", "observed launch {'platform': 'linux', 'arch': 'x64', 'version': '0.0.1'}"),
        ("use", "observed terminal file AQUILA-SAVED"),
        ("order", "observed fixture order Test receipt 0001 · Active"),
        ("write", "observed saved desktop note"),
        ("install", installed),
        ("restart", MANUAL if manual else AUTO),
        ("successor", "observed app info {'platform': 'linux', 'arch': 'x64', 'version': '0.0.3'}"),
        ("read", "observed desktop note after update My saved desktop note"),
        ("retention", "observed saved data True"),
        ("refund", "observed fixture cancellation Test receipt 0001 · Cancelled and refunded"),
        ("remove", "observed removal complete"),
    ]
    # The first manual rehearsal also remeasured the file after reopening.
    if manual and records[9:10] == [installed]:
        steps.insert(9, ("reopened file", installed))
    for index, (step, expected) in enumerate(steps):
        if index >= len(records) or records[index] != expected:
            raise ValueError(f"Missing or inconsistent offline observation at {step}")
    if len(records) != len(steps):
        raise ValueError("Unexpected observations after removal")
    return not manual
