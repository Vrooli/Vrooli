"""Collector: tool failures, debt interest and record-keeping share, from settled commissions' rollouts.

Threads are attributed as in agent_time.py; the step, family, probe and record rules are tables in
_rollouts.py. Each value approximates attention from Codex's own records; its unit says which.

- `failure` (sound, `per: run`): a run is one attributed thread with at least one tool step. 1 when a failed
  step was never followed later in the thread by a success of the same family (the failure stopped that line
  of work), else 0. Probes are not failures, and a failed edit is redone another way, so it never stops a run.
- `interest_h` (sound, `per: window`): active time inside retry loops (`recovery`), summed over the
  workstream's threads; measured from time, never judged, and 0 is a measured zero.
- `record_share` (sound, `per: window`): the share of the owners' (depth-1 threads) tool time spent in calls
  that write records (`_rollouts.RECORD_*`); waiting tools count on neither side. The supervisor's share is
  a reading of ws `_supervision`.

Not emitted: the supervisor's own failures; failed Image Tools and Audio Tools jobs, which carry no caller
label (PROPOSAL-job-labels.md; owners: image-tools, audio-tools).
"""

from __future__ import annotations

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import _rollouts  # noqa: E402
import _shared  # noqa: E402

RETRY_GAP_S = 600  # a family attempted again within 10 active minutes is still being recovered
FAILURE_UNIT = "run stopped by a failed tool step (unrecovered in its thread)"
INTEREST_UNIT = "hours in retry loops: failed tool step to the next success of its family (active time)"
RECORD_UNIT = "share of owner tool time writing records"


def recovery(thread: _rollouts.Thread) -> tuple[float, bool]:
    """(interest seconds, whether a failure was never recovered) for one thread.

    A failure opens a retry loop for its family; each further attempt within RETRY_GAP_S of active time
    continues it, and a success closes it: the loop's span is interest. A family not attempted again within
    RETRY_GAP_S was set aside. Overlapping loops count once, so interest never exceeds active time.
    """
    loops: dict[str, list] = {}
    unrecovered: set[str] = set()
    spans = []
    for step in thread.steps:
        loop = loops.get(step.family)
        if loop and thread.active_seconds(after=loop[1], until=step.at) > RETRY_GAP_S:
            loops.pop(step.family)  # set aside: no interest from this loop
            loop = None
        if not step.ok:
            if not step.family.startswith(_rollouts.EDITS):
                unrecovered.add(step.family)
            loops[step.family] = [loop[0] if loop else step.at, step.at]
        else:
            unrecovered.discard(step.family)
            if loop:
                spans.append((loops.pop(step.family)[0], step.at))
    interest, reach = 0.0, None
    for start, end in sorted(spans):
        if reach is not None and end <= reach:
            continue
        interest += thread.active_seconds(after=max(start, reach) if reach else start, until=end)
        reach = end
    return interest, bool(unrecovered)


def record_share(group: list[_rollouts.Thread]) -> float | None:
    cells = [c for t in group for c in t.cells]
    total = sum(c.seconds for c in cells)
    return sum(c.seconds for c in cells if c.record) / total if total else None


def collect(topic_dir: Path, model: dict, since: str | None) -> list[dict]:
    """`since` is not used: see agent_time.collect."""
    out = []
    done = _shared.collected_runs(topic_dir, {"failure", "interest_h", "record_share"})
    for work in _rollouts.commission_work(topic_dir, model, done):
        for ws, group in sorted(work.by_ws.items()):
            if not any(t.steps for t in group):
                continue
            interest = 0.0
            for thread in sorted(group, key=lambda t: t.end):
                if not thread.steps:
                    continue
                seconds, stopped = recovery(thread)
                interest += seconds
                out.append(_shared.reading(thread.end, ws, "sound", "failure", int(stopped), FAILURE_UNIT,
                                           "transcripts", f"{thread.files[0]}#agent={thread.path}",
                                           per="run", run=work.commission))
            end = max(t.end for t in group)
            ref = _rollouts.agents_ref(work.sessions, group)
            out.append(_shared.reading(end, ws, "sound", "interest_h", _shared.rounded(interest / 3600, 3), INTEREST_UNIT,
                                       "transcripts", ref, per="window", run=work.commission))
            owners = [t for t in group if t.depth == 1]
            share = record_share(owners)
            if share is not None:
                out.append(_shared.reading(end, ws, "sound", "record_share", _shared.rounded(share), RECORD_UNIT,
                                           "transcripts", _rollouts.agents_ref(work.sessions, owners),
                                           per="window", run=work.commission))
        share = record_share(work.supervisor)
        if share is not None:
            out.append(_shared.reading(max(t.end for t in work.supervisor), "_supervision", "sound", "record_share",
                                       _shared.rounded(share), "share of supervisor tool time writing records",
                                       "transcripts", _rollouts.agents_ref(work.sessions, work.supervisor),
                                       per="window", run=work.commission))
    return out


def open_windows(topic_dir: Path, model: dict, recorded: set[tuple]) -> dict[str, list[dict]]:
    """Paired, read-only samples for status. Never append a growing window to the final ledger."""
    windows: dict[str, list[dict]] = {}
    for work in _rollouts.commission_work(topic_dir, model, set(), terminal=False):
        for ws, group in work.by_ws.items():
            if (work.commission, ws) in recorded or not any(t.steps for t in group):
                continue
            seconds = sum(t.active_seconds() for t in group)
            if seconds <= 0:
                continue
            retry = sum(recovery(t)[0] for t in group)
            end = max(t.end for t in group)
            ref = _rollouts.agents_ref(work.sessions, group)
            for kind, metric, value in (("fast", "agent_h", seconds), ("sound", "interest_h", retry)):
                windows.setdefault(ws, []).append(_shared.reading(
                    end, ws, kind, metric, round(value / 3600, 9), "h", "transcripts", ref,
                    per="window", run=work.commission))
    return windows
