"""Exact quantities and times over the plan kernel, and kept attempts; repo tools load by path under `python3 -I`."""

import datetime as dt
import importlib.util
import math
import sys
from fractions import Fraction
from pathlib import Path

from .rules import WILSON_Z


def tool_path(relative: str) -> Path:
    """tools/<relative> of the nearest enclosing checkout, else of ~/Vrooli."""
    here = Path(__file__).resolve()
    for root in (*here.parents, Path.home() / "Vrooli"):
        if (root / "tools" / relative).is_file():
            return root / "tools" / relative
    raise ImportError(f"tools/{relative} is missing from the repository")


def tool(relative: str):
    name = Path(relative).stem
    if name not in sys.modules:
        spec = importlib.util.spec_from_file_location(name, tool_path(relative))
        module = sys.modules[name] = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
    return sys.modules[name]


pk = tool("plan-kernel/plan_kernel.py")
events = tool("plan-kernel/events.py")
runner = tool("lean-runner/lean_runner.py")
q, total, day = pk.q, pk.total, pk.day
HOURS_PER = {"agent_h": 1, "loop_h": 1, "wall_s": Fraction(1, 3600)}  # time metrics in hours


def parse_time(text: str) -> dt.datetime:
    value = dt.datetime.fromisoformat(text.replace("Z", "+00:00"))
    return value if value.tzinfo else value.replace(tzinfo=dt.timezone.utc)


def iso(moment: dt.datetime) -> str:
    return moment.astimezone(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def receipt_time(moment: dt.datetime) -> str:
    """Retain ordering against supervision decisions within the same second."""
    return moment.astimezone(dt.timezone.utc).isoformat(timespec="microseconds").replace("+00:00", "Z")


def num(value: Fraction | None):
    """Rounded for display only; the evaluator keeps the exact value."""
    if value is None:
        return None
    return int(value) if value.denominator == 1 else round(float(value), 6)


def fq(value: Fraction | None) -> str | None:
    return None if value is None else f"{value.numerator}/{value.denominator}"


def qsum(rows: list[dict]) -> Fraction:
    return sum((q(r["value"]) for r in rows), Fraction(0))


def latest(readings: list[dict], key) -> dict:
    out: dict = {}
    for r in readings:  # in time order, so the newest per key wins
        out[key(r)] = r
    return out


def measure_at(series: list[tuple], moment: dt.datetime):
    before = [v for t, v in series if t <= moment]
    return before[-1] if before else None


def wilson(wins: float, n: int) -> list[float] | None:
    if n == 0:
        return None
    p, z = wins / n, WILSON_Z
    centre = (p + z * z / (2 * n)) / (1 + z * z / n)
    half = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n)) / (1 + z * z / n)
    return [round(max(0.0, centre - half), 4), round(min(1.0, centre + half), 4)]


def plain_attempts(rs: list[dict], metric: str) -> list[tuple]:
    """Outside climb, an attempt is a reading of the shape's metric that says whether it was kept."""
    return [(r["kept"], q(r["value"]), parse_time(r["at"])) for r in rs if r["metric"] == metric and "kept" in r]


def attempt_moves(attempts: list[tuple], higher: bool) -> list[bool]:
    """Per attempt: whether a kept value beat the best kept value before it."""
    moved, best = [], None
    for kept, value, _ in attempts:
        gain = kept and value is not None and (best is None or (value > best if higher else value < best))
        moved.append(bool(gain))
        if gain:
            best = value
    return moved
