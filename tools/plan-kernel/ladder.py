"""The supervision ladder: one order over a level's children, used by the portfolio steward's window plan and proved in
`Ladder.lean` (the steward certifies each window's ranking against it).

A child's need comes first from what its step needs (`plan_kernel.need`: unknown → measure, behind → unblock, at risk
→ respond, on pace → push); the ladder then orders the jobs that could serve those children:

1. class of the step the job moves (`plan_kernel.plan_class`): 0 behind, 1 at risk, 2 the rest;
2. whether the job's action fits that step's need (a measuring job on a step that needs measuring);
3. sized effect, largest first, where an engine sized it (days saved before dollars a month); unsized after sized;
4. the step's expected-by day, soonest first; undated after dated;
5. the operator's weight on the line, highest first;
6. id.

A job that moves nothing, or whose last n runs moved nothing (`stalled`), is never ranked. "Unknown → measure" is the
first rung of what one child needs, not a class above every child, so a behind step outranks every measurement of an
on-pace one (Research Desk's proved rule: urgent work is never passed over).

A job is a mapping with `id`, `moves` (bool), `stalled` (bool), `class` (0, 1 or 2), `fits` (bool), and optionally
`effect` ({"unit": one of UNITS, "amount": a number}), `expected_by` (ISO date) and `weight` (a number, default 1).
Other keys are carried along untouched. Stdlib only.
"""
from __future__ import annotations

import datetime as dt
from fractions import Fraction

from plan_kernel import stalled

UNITS = ("days", "usd_per_month")  # sized effects, in the order the ladder prefers them
CLASSES = (0, 1, 2)


class LadderError(ValueError):
    """A job the ladder cannot order: a missing field or a value outside its scale."""


def eligible(job) -> bool:
    """A job ranks only when it moves something and has not stalled."""
    return bool(job["moves"]) and not job["stalled"]


def _effect(job):
    effect = job.get("effect")
    if effect is None:
        return (1, 0, Fraction(0))
    if effect.get("unit") not in UNITS:
        raise LadderError(f"{job['id']}: effect unit must be one of {UNITS}, got {effect.get('unit')!r}")
    amount = Fraction(str(effect["amount"]))
    if amount < 0:
        raise LadderError(f"{job['id']}: a sized effect is not negative, got {amount}")
    return (0, UNITS.index(effect["unit"]), -amount)


def rank_key(job) -> tuple:
    """The ladder order of one job: class, fits, sized effect, expected-by, operator weight, id."""
    for key in ("id", "moves", "stalled", "class", "fits"):
        if key not in job:
            raise LadderError(f"{job.get('id', '?')}: a ladder job needs {key!r}")
    if job["class"] not in CLASSES or type(job["class"]) is not int:
        raise LadderError(f"{job['id']}: class must be 0 (behind), 1 (at risk) or 2, got {job['class']!r}")
    due = job.get("expected_by")
    due_key = (1, 0) if due is None else (0, dt.date.fromisoformat(str(due)[:10]).toordinal())
    weight = Fraction(str(job.get("weight", 1)))
    return (job["class"], 0 if job["fits"] else 1, *_effect(job), *due_key, -weight, str(job["id"]))


def rank(jobs) -> list:
    """The eligible jobs in ladder order; a stalled job, or one that moves nothing, is left out."""
    return sorted((job for job in jobs if eligible(job)), key=rank_key)
