"""Collector: the topic's handover landing figure, as one `_supervision` reading.

Reads `<topic>/HANDOVERS.jsonl` (`tools/handover`): the ratio of bytes handed out to its owning scenario over
bytes handed plus bytes still here. Nothing is read until the topic has handed something over, so a topic that
has landed nothing adds no reading; the stamp is the last handover's time, so re-collecting dedupes. This is how
a topic's shrink reaches the climb without a terminal step.
"""

from __future__ import annotations

import importlib.util
from pathlib import Path

TOOL = Path(__file__).resolve().parents[6] / "tools" / "handover" / "handover.py"


def tool():
    """The handover tool, loaded by path so this collector needs no cross-package import."""
    spec = importlib.util.spec_from_file_location("model_collectors_handover_tool", TOOL)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def collect(topic_dir: Path, model: dict, since: str | None) -> list[dict]:
    """`since` is not used: the landing figure is derived whole from the ledger each time."""
    if not (Path(topic_dir) / "HANDOVERS.jsonl").is_file():
        return []
    row = tool().reading(Path(topic_dir))
    return [row] if row else []
