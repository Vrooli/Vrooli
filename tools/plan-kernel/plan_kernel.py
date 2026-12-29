"""The plan kernel: the types and rules the portfolio steward and Research Desk share, defined once.

`Kernel.lean` proves the same rules and `kernel.schema.json` gives the JSON shapes; a test pins that each copy of a
pattern equals the one here. Stdlib only, and exact (`Fraction`) wherever a value feeds Lean.

- `Ref`: a typed reference (`step:O3:M1`, `risk:O1:R2`, `work:<topic>:<ws>`, `work:<line>:<row>` ...) with one grammar, `REF_PATTERN`.
- `BASIS` and `weakest`: one grade scale, best first.
- Quantities: `q`, `total` (any unknown makes the total unknown), `Money` and `add` (currencies never add) and
  `state` (a value past its recheck day is stale, never known).
- Days: `day`, `DayRange`, `duration_days` (the steward scheduler's arithmetic), `project`, `BEYOND` (a finish
  past the century horizon, a known state) with `projection_json`, and `measured_expectation`.
- Order: `behind`, `plan_class`, `plan_key` and `need`; `stalled` is the shared no-progress window.
"""
from __future__ import annotations

from dataclasses import dataclass
import datetime as dt
from fractions import Fraction
import math
import re

# ---------------------------------------------------------------- references

LINE = r"[A-Z][A-Z0-9]{0,15}"          # O1 … O15, PARTNER
SLUG = r"[a-z0-9][a-z0-9-]*"           # a research topic folder
WORKSTREAM = r"[A-Za-z0-9][A-Za-z0-9._-]*"
REF_KINDS = {  # kind -> the pattern of each part after it
    "step": (LINE, r"M[0-9]+[a-z]?"),
    "line": (LINE,),
    "goal": (r"[a-z][a-z0-9-]*",),
    "cap": (r"cap\.[a-z0-9][a-z0-9-]*",),
    "risk": (LINE, r"R[0-9]+"),
    "route": (LINE, r"H[0-9]+[a-z]?"),
    "proposed": (LINE, r"P[0-9]+"),
    "work": (f"(?:{SLUG}|{LINE})", WORKSTREAM),  # a topic's workstream, or a line's own Work row (work:O1:send-cards)
    "topic": (SLUG,),
    "none": (),
}
REF_PATTERN = "^(" + "|".join(kind + "".join(":" + part for part in parts) for kind, parts in REF_KINDS.items()) + ")$"
_REF = re.compile(REF_PATTERN)


class RefError(ValueError):
    """Text that is not a reference in the one grammar."""


@dataclass(frozen=True)
class Ref:
    """A typed reference. `str(ref)` is its canonical text; `Ref.parse(str(ref)) == ref`."""
    kind: str
    parts: tuple = ()

    def __post_init__(self):
        if not _REF.fullmatch(":".join((self.kind, *self.parts))) or len(self.parts) != len(REF_KINDS[self.kind]):
            raise RefError(f"not a reference: {self.kind!r} {self.parts!r}")

    @classmethod
    def parse(cls, text) -> "Ref":
        if not isinstance(text, str) or not _REF.fullmatch(text):
            raise RefError(f"{text!r} is not a reference ({', '.join(f'{k}:…' for k in REF_KINDS if k != 'none')} or none)")
        kind, *parts = text.split(":")
        return cls(kind, tuple(parts))

    def __str__(self):
        return ":".join((self.kind, *self.parts))


# ---------------------------------------------------------------- grades and quantities

BASIS = ("measured", "sourced", "assumed", "unknown")  # best first


def weakest(*grades: str) -> str:
    """The worst of the grades; with none, `unknown` (nothing establishes the value)."""
    bad = [g for g in grades if g not in BASIS]
    if bad:
        raise ValueError(f"not a basis grade: {bad} (one of {', '.join(BASIS)})")
    return max(grades, key=BASIS.index, default="unknown")


def q(value) -> Fraction | None:
    """Exact value of a JSON number, as Lean reads it (a float by its decimal text); None stays unknown."""
    return None if value is None else Fraction(str(value))


def total(parts) -> Fraction | None:
    """A sum in which any unknown term makes the total unknown (Kernel.lean `total`, `unknownPropagates`)."""
    parts = list(parts)
    return None if any(p is None for p in parts) else sum(parts, Fraction(0))


class CurrencyError(ValueError):
    """Two amounts in different currencies were added. There is no conversion."""


@dataclass(frozen=True)
class Money:
    amount: Fraction | None
    currency: str


def add(a: Money, b: Money) -> Money:
    """Kernel.lean `Money.add`: the same currency only (`currenciesNeverAdd`); an unknown amount stays unknown."""
    if a.currency != b.currency:
        raise CurrencyError(f"cannot add {a.currency} to {b.currency}")
    return Money(total([a.amount, b.amount]), a.currency)


def state(as_of, recheck_by, today) -> str:
    """`known`, `stale` (past its recheck day, so never known: `staleIsUnknown`) or `unknown` (no value read).

    Any one ordered frame works: dates, times, or seconds since the reading (`state(0, limit, age)`)."""
    if as_of is None:
        return "unknown"
    return "stale" if recheck_by is not None and recheck_by < today else "known"


def stalled(moved, n) -> bool:
    """True when the last `n` judged runs all moved nothing; fewer runs is not a stall."""
    if type(n) is not int or n < 1:
        raise ValueError(f"stall runs must be a positive whole number, got {n!r}")
    runs = [bool(m) for m in moved]
    return len(runs) >= n and not any(runs[-n:])


# ---------------------------------------------------------------- days

def day(value) -> int | None:
    """A day number (`date.toordinal()`) from an ISO date text, a date or a day number; None stays unknown."""
    if value is None or isinstance(value, int):
        return value
    if isinstance(value, dt.datetime):
        return value.date().toordinal()
    if isinstance(value, dt.date):
        return value.toordinal()
    return dt.date.fromisoformat(value).toordinal()


@dataclass(frozen=True)
class DayRange:
    """earliest ≤ expected ≤ latest, as dates (Kernel.lean `DayRange.valid`)."""
    earliest: dt.date
    expected: dt.date
    latest: dt.date

    def __post_init__(self):
        if not all(type(d) is dt.date for d in (self.earliest, self.expected, self.latest)):
            raise TypeError("a DayRange holds three dates")
        if not self.earliest <= self.expected <= self.latest:
            raise ValueError(f"not earliest ≤ expected ≤ latest: {self.earliest} {self.expected} {self.latest}")

    def to_json(self) -> dict:
        return {"earliest": self.earliest.isoformat(), "expected": self.expected.isoformat(),
                "latest": self.latest.isoformat()}

    @classmethod
    def from_json(cls, value: dict) -> "DayRange":
        return cls(*(dt.date.fromisoformat(value[k]) for k in ("earliest", "expected", "latest")))


def duration_days(hours, hours_per_week) -> int | None:
    """Whole days `hours` of work take at `hours_per_week`: ceil(hours × 7 / rate), the steward scheduler's agent-hour
    duration. Unknown hours or a rate that is unknown or not positive give None."""
    hours, rate = q(hours), q(hours_per_week)
    if hours is None or rate is None or rate <= 0:
        return None
    if hours < 0:
        raise ValueError(f"negative hours: {hours}")
    return math.ceil(hours * 7 / rate)


HORIZON_DAYS = 36525  # a century: a projection past it is BEYOND


class Beyond:
    """The one value `BEYOND`: work that at its current pace does not finish within `HORIZON_DAYS` (Kernel.lean
    `Estimate.beyond`). It is known, not unknown: no day is given, but every needed-by day is missed."""
    __slots__ = ()

    def __repr__(self) -> str:
        return "BEYOND"

    def __reduce__(self) -> str:  # copies and pickles stay the one value, so `is BEYOND` holds
        return "BEYOND"


BEYOND = Beyond()


def projection_json(projected) -> dict:
    """A projection's JSON: `range` (a DayRange's dates, or null) and `beyond_horizon` (true for `BEYOND`)."""
    return {"range": projected.to_json() if isinstance(projected, DayRange) else None,
            "beyond_horizon": projected is BEYOND}


def measured_expectation(rate, remaining_measure) -> bool:
    """Whether a measurement sets the expected day: the measure has nothing left, or a positive rate (measure gained
    per 10 hours) was measured. A projection without one rests on the size estimate (basis `assumed`)."""
    measure, speed = q(remaining_measure), q(rate)
    return measure is not None and (measure == 0 or (speed is not None and speed > 0))


def project(remaining_low, remaining_high, hours_per_week, today: dt.date, rate=None,
            remaining_measure=None) -> DayRange | Beyond | None:
    """The projected finish of remaining work: a DayRange, `BEYOND`, or None when the hours or the weekly rate are
    unknown.

    earliest and latest place the remaining hours range at `hours_per_week`. expected is today when the measure has
    nothing left; else, with a positive measured `rate` (measure gained per 10 hours), today plus
    floor(70 × remaining_measure / (rate × hours_per_week)) days; else the range's midpoint. A measured expectation
    outside the sized range widens it: the measurement outranks the size estimate. A projection reaching past
    `HORIZON_DAYS` is `BEYOND`: the dates would be noise, the fact that it does not finish is not."""
    low, high = duration_days(remaining_low, hours_per_week), duration_days(remaining_high, hours_per_week)
    if low is None or high is None:
        return None
    measure = q(remaining_measure)
    if not measured_expectation(rate, remaining_measure):
        expected = duration_days((q(remaining_low) + q(remaining_high)) / 2, hours_per_week)
    elif measure == 0:
        expected = 0
    else:  # weeks of 7 days; a measure past its goal counts as none left (Lean's `toNat`)
        expected = max(0, math.floor(70 * measure / (q(rate) * q(hours_per_week))))
    if max(high, expected) > HORIZON_DAYS:
        return BEYOND
    offset = lambda days: today + dt.timedelta(days=days)  # noqa: E731
    return DayRange(offset(min(low, expected)), offset(expected), offset(max(high, expected)))


# ---------------------------------------------------------------- classification and order

RISK_DAYS_UNKNOWN = 21  # projection unknown: at risk when the expected-by day is this close to today
RISK_DAYS_KNOWN = 7     # projection known: at risk when the projected day comes this close to the expected-by day


def behind(projected, needed) -> bool | None:
    """Kernel.lean `behind`: the projected day falls after the needed-by day, or the projection is `BEYOND`; None
    without a needed-by day or a projection. Days are day numbers or dates."""
    if projected is None or needed is None:
        return None
    return projected is BEYOND or day(projected) > day(needed)


def plan_class(today, projected, needed) -> int:
    """0 behind, 1 at risk, 2 the rest (Kernel.lean `planClass`). Days are day numbers or dates. A `BEYOND`
    projection is behind any needed-by day and, without one, ranks as an unknown projection does: the rest."""
    if behind(projected, needed):
        return 0
    if projected is BEYOND:
        return 2
    today, projected, needed = day(today), day(projected), day(needed)
    if needed is not None and needed <= (today + RISK_DAYS_UNKNOWN if projected is None else projected + RISK_DAYS_KNOWN):
        return 1
    return 2


def plan_key(row: dict) -> tuple:
    """Kernel.lean `planKey` over a row's `class`, `needed` (day number or None), `position` and `topic_ix`: behind, then
    at risk, each by needed-by day, soonest first; then the rest by position, a needed-by day breaking a tie."""
    needed = (0, row["needed"]) if row["needed"] is not None else (1, 0)
    if row["class"] < 2:
        return (row["class"], *needed, row["position"], row["topic_ix"])
    return (2, row["position"], *needed, row["topic_ix"])


NEEDS = ("measure", "unblock", "respond", "push")


def need(projected_day, expected_by_day, basis: str) -> str:
    """What a level needs next (Kernel.lean `need`, total): `measure` when the projection or the expected-by day is
    unknown, or when it is behind or at risk on an `assumed` or `unknown` basis; otherwise behind gives `unblock`, at
    risk `respond`, and the rest `push`. A `BEYOND` projection is behind its expected-by day."""
    if basis not in BASIS:
        raise ValueError(f"not a basis grade: {basis!r}")
    if projected_day is None or expected_by_day is None:
        return "measure"
    cls = plan_class(0, projected_day, expected_by_day)  # today plays no part once the projection is known
    if cls < 2 and BASIS.index(basis) >= BASIS.index("assumed"):
        return "measure"
    return NEEDS[1 + cls]
