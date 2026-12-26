"""Collector: agent hours per workstream per settled commission, from its Codex rollouts.

Threads are attributed by agent path (`_shared` module docstring); the supervisor and threads naming no
workstream are not. `agent_h` (fast, `per: window`, `run`: the commission) is the summed active time of a
workstream's threads (`_rollouts.ACTIVE_GAP_S`); parallel threads add, so it is agent-hours, not elapsed
hours. A running commission stays unknown.

The supervisor's active hours become an `agent_h` reading of ws `_supervision`; a commission serving several
topics splits them by each topic's share of its attributed owner hours, so no hour counts twice.

Not emitted: charge and quota per workstream. Agent Manager imports these threads with `tokens_known: false`
and persists no quota per run (owner: agent-manager); tokens are not a currency.
"""

from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import _rollouts  # noqa: E402
import _shared  # noqa: E402

UNIT = "agent hours (active: event gaps up to 10 min)"


def collect(topic_dir: Path, model: dict, since: str | None) -> list[dict]:
    """`since` is not used: a commission's hours are final once it settles, and collected runs are skipped."""
    out = []
    for work in _rollouts.commission_work(topic_dir, model, _shared.collected_runs(topic_dir, {"agent_h"})):
        groups = sorted(work.by_ws.items())
        if work.supervisor and work.share:
            groups.append(("_supervision", work.supervisor))
        for ws, group in groups:
            hours = sum(t.active_seconds() for t in group) / 3600
            unit = UNIT
            if ws == "_supervision" and work.topics > 1:
                hours *= work.share
                unit = (f"supervisor agent hours (active), this topic's {work.share:.1%} share "
                        f"by owner hours of a commission serving {work.topics} topics")
            out.append(_shared.reading(max(t.end for t in group), ws, "fast", "agent_h", _shared.rounded(hours, 3), unit,
                                       "transcripts", _rollouts.agents_ref(work.sessions, group),
                                       per="window", run=work.commission))
    return out
