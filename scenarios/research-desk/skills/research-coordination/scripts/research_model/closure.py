"""Closure (SPEC §7; Lean: Research/Closure.lean): going -> proving -> asking -> the operator decides.

Entry is computed, never chosen. A terminal Decided state comes only from a `decide` event naming the hash of the
workstream's proof packet while that packet was fresh (or it was already terminal before closure existed). `model
prove` (proof.py) builds packets and files the ask; this module reads them back and says the workstream's state.
"""

import datetime as dt
import hashlib
import json
from pathlib import Path

from .quantities import fq, parse_time, q
from .rules import ASK_DEFAULT_DAYS, ASK_PUSH_SHARE, DECIDE_CHOICES, DECIDE_DECIDED, TERMINAL

PACKET_SCHEMA = "research-desk.proof-packet/v1"


def epoch(moment: dt.datetime | None) -> int:
    return 0 if moment is None else int(moment.timestamp())


# --- seams other lanes replace: one function each -------------------------------------------------------------------

def climb_target_state(ctx, ws: dict, m: dict) -> dict:
    """SEAM(L6 targetMet): {target_met, ceiling} before the bar check (entry ANDs bar_met). Stand-in: the target is
    `ws.target.tier` (or a continue's tier); ceiling (no higher tier can be acquired) needs L6's judgment: never."""
    tier, target = m["progress"].get("tier"), (ws.get("target") or {}).get("tier")
    return {"target_met": tier is not None and target is not None and tier >= target, "ceiling": False}


def route_items_exhausted(ctx, ws: dict) -> bool:
    """SEAM(L5 attempts): every `route` item of the workstream hit MAX_ATTEMPTS. Unknown until items exist: never."""
    return False


def item_done_times(ctx, ws: dict) -> list[dt.datetime]:
    """SEAM(L5 items): when each item of the workstream became done. None until items exist."""
    return []


def decide_events(topic) -> list[dict]:
    """SEAM(L6 operator verb): `decide` lines of model/operator.jsonl, in time order; unreadable lines are skipped
    (L6's reader reports them)."""
    path, out = topic.dir / "operator.jsonl", []
    if not path.is_file():
        return out
    for line in path.read_text(encoding="utf-8").splitlines():
        try:
            row = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(row, dict) and row.get("kind") == "decide" and row.get("at") and row.get("ws"):
            out.append(row)
    return sorted(out, key=lambda r: parse_time(r["at"]))


# --- packets --------------------------------------------------------------------------------------------------------

def packet_hash(packet: dict, card: bytes) -> str:
    """Over every field but the hash itself, and the card's bytes."""
    body = json.dumps({k: v for k, v in packet.items() if k != "packet_hash"}, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(body.encode("utf-8") + b"\0" + card).hexdigest()


def read_packets(model_dir: Path, ws_id: str) -> tuple[list[dict], list[str]]:
    """Every packet of a workstream whose hash still matches its files, oldest first, with its ask record."""
    out, problems = [], []
    for folder in sorted((model_dir / "proof" / ws_id).glob("*/")):
        try:
            packet = json.loads((folder / "PACKET.json").read_text(encoding="utf-8"))
            card = (folder / "CARD.md").read_bytes()
        except (OSError, json.JSONDecodeError) as exc:
            problems.append(f"proof packet {folder.name} of {ws_id} is unreadable ({exc}); it is ignored")
            continue
        if packet.get("schema") != PACKET_SCHEMA or packet.get("packet_hash") != packet_hash(packet, card):
            problems.append(f"proof packet {folder.name} of {ws_id} does not match its hash; it is ignored")
            continue
        ask = folder / "ASK.json"
        packet["ask"] = json.loads(ask.read_text(encoding="utf-8")) if ask.is_file() else None
        packet["path"] = str(folder)
        out.append(packet)
    return sorted(out, key=lambda p: parse_time(p["built_at"])), problems


# --- one workstream's closure ---------------------------------------------------------------------------------------

def authored(ctx, ws: dict) -> str:
    # every workstream of a retired topic is retired
    return "retired" if ctx.model.get("retired") else ws["state"]


def was_terminal(ctx, ws: dict, state: str) -> bool:
    """History: a topic's first status takes its authored terminal states as they are; later, a state counts only if
    the previous STATUS had it, by its closure record or, before closure existed, by its state."""
    if ctx.topic.previous is None:
        return True
    prev = next((w for w in ctx.topic.previous.get("workstreams", []) if w.get("id") == ws["id"]), None)
    if state not in TERMINAL or prev is None:
        return False
    if "closure" in prev:
        return prev["closure"].get("decided") == state
    return prev.get("state") == state or (state == "retired" and bool((ctx.topic.previous or {}).get("retired")))


class Case:
    """The closure facts of one workstream: its packets, the operator's decides, its events and its Decided state."""

    def __init__(self, ctx, ws: dict):
        self.ctx, self.ws, self.now = ctx, ws, ctx.now
        self.packets, self.problems = read_packets(ctx.topic.dir, ws["id"])
        self.times = sorted([parse_time(r["at"]) for r in ctx.by_ws.get(ws["id"], [])] + item_done_times(ctx, ws))
        self.decides = [d for d in decide_events(ctx.topic) if d["ws"] == ws["id"]]
        self.authored = authored(ctx, ws)
        self.overruled: list[str] = []
        self.settle()

    def settle(self) -> None:
        """Decided: the latest decide that takes effect, else the authored state (a terminal one only if it was)."""
        self.refused, self.acknowledged = list(self.overruled), []
        self.decision = self._decision()
        self.was = False
        if self.decision and self.decision["choice"] != "continue":
            choice = self.decision["choice"]
            self.decided = "declined" if choice == "abandon" and self.authored == "proposed" else DECIDE_DECIDED[choice]
        elif self.authored in TERMINAL:
            self.was = was_terminal(self.ctx, self.ws, self.authored)
            self.decided = self.authored if self.was else "open"
            if not self.was:
                self.refused.append(f"state {self.authored} has no operator decide on a fresh proof packet; it counts "
                                    f"as open (run model prove {self.ws['id']} and ask)")
        else:
            self.decided = self.authored

    def events_until(self, moment: dt.datetime) -> tuple[int, dt.datetime | None]:
        before = [t for t in self.times if t <= moment]
        return len(before), (before[-1] if before else None)

    def packet_at(self, moment: dt.datetime) -> dict | None:
        built = [p for p in self.packets if parse_time(p["built_at"]) <= moment]
        return built[-1] if built else None

    def fresh_at(self, p: dict, moment: dt.datetime) -> bool:
        count, newest = self.events_until(moment)
        return count == p["events_at_build"] and (newest is None or newest <= parse_time(p["built_at"]))

    def _decision(self) -> dict | None:
        """The latest decide that takes effect; each one that does not is refused with its reason."""
        applied = None
        for d in self.decides:
            why = self.refusal(d)
            if why:
                self.refused.append(f"decide {d.get('choice')} at {d['at']}: {why}")
            elif d["choice"] == "continue" and not d.get("target"):
                self.acknowledged.append(d)  # the default: keep going at the share, nothing changes
            else:
                applied = d
        return applied

    def refusal(self, d: dict) -> str | None:
        at = parse_time(d["at"])
        if d.get("choice") not in DECIDE_CHOICES:
            return f"choice must be one of {', '.join(DECIDE_CHOICES)}"
        p = next((p for p in self.packets if p["packet_hash"] == d.get("packet_hash")), None)
        if p is None:
            return "names no proof packet of this workstream"
        if self.packet_at(at) is not p:
            return "names a packet that a newer packet had replaced"
        if not self.fresh_at(p, at):
            return "names a stale packet: the workstream changed after it was built"
        if d["choice"] in ("land", "handover") and not (p["complete"] and p["gates_pass"]):
            return "a packet that is incomplete or has a failing gate cannot land or hand over"
        if d["choice"] == "land" and self.ws["shape"] == "run":
            return "a run is handed over, never landed"
        if d["choice"] == "continue" and d.get("target"):
            return self.target_problem(d["target"])
        return None

    def target_problem(self, target: dict) -> str | None:
        ws, keys = self.ws, set(target) - {"tier", "checks", "hold_periods", "until"}
        if keys or not target:
            return "a new target names tier, checks, hold_periods or until"
        mine = {c["id"] for c in self.ctx.model.get("checks", []) if c["workstream"] == ws["id"]}
        if "checks" in target and (ws["shape"] != "reach" or not set(target["checks"]) <= mine):
            return "new target checks must be checks of this reach workstream"
        if "tier" in target and ws["shape"] != "climb":
            return "only a climb takes a new tier"
        if "hold_periods" in target and ws["shape"] != "run":
            return "only a run takes new hold_periods"
        return None

    @property
    def target(self) -> dict:
        d = self.decision
        return (d.get("target") or {}) if d and d["choice"] == "continue" else {}

    def effective(self, ws: dict) -> dict:
        """The workstream under the operator's latest new target: added finish checks, a longer hold, a higher tier."""
        t = self.target
        if not t:
            return ws
        ws = json.loads(json.dumps(ws))
        if "checks" in t:
            ws["finish"]["checks"] = list(dict.fromkeys(ws["finish"]["checks"] + t["checks"]))
        if "hold_periods" in t:
            ws["finish"]["band"]["hold_periods"] = max(ws["finish"]["band"]["hold_periods"], t["hold_periods"])
        if "tier" in t:
            ws["target"] = {**(ws.get("target") or {}), "tier": t["tier"]}
        return ws

    def entry(self, ws: dict, m: dict, rung: int) -> tuple[dict, str | None]:
        """The facts Lean re-derives entry from, and the reason it holds (None when it does not)."""
        shape, until = ws["shape"], self.target.get("until")
        climb = climb_target_state(self.ctx, ws, m) if shape == "climb" else {"target_met": False, "ceiling": False}
        facts = {**climb, "route_exhausted": route_items_exhausted(self.ctx, ws),
                 "cap_reached": any(t["exact"] is not None and t["exact"] >= q(t["cap"]) for t in self.ctx.totals),
                 "before_until": bool(until) and self.now.date() < dt.date.fromisoformat(until)}
        if self.decided != "open" or facts["before_until"]:
            return facts, None
        if shape == "reach" and m["all_finish_pass"] and not m["regression"]:
            return facts, "every finish check passes"
        if shape in ("answer", "run") and m["done"]:
            return facts, ("the answer cannot change" if shape == "answer"
                           else f"held inside the band for {m['progress']['in_band_periods']} periods")
        if shape == "climb" and m["bar_met"] and (facts["target_met"] or facts["ceiling"]):
            return facts, "the bar is met at the target tier" if facts["target_met"] else "the bar is met at the top tier"
        if rung == 5 and facts["route_exhausted"]:
            return facts, "exhausted: every route was tried MAX_ATTEMPTS times"
        if facts["cap_reached"]:
            return facts, "exhausted: the topic's spend cap is reached"
        return facts, None

    def state(self, holds: bool) -> tuple[str | None, dict | None]:
        """(closure state or None when terminal, the newest packet)."""
        if self.decided in TERMINAL:
            return None, None
        p = self.packets[-1] if self.packets else None
        if not holds:
            return "going", p
        if p is None or not self.fresh_at(p, self.now):
            return "proving", p
        if not p["gates_pass"]:
            return "going", p
        return ("asking" if p["complete"] and p["ask"] else "proving"), p

    def asked_at(self, p: dict | None) -> dt.datetime | None:
        return parse_time(p["ask"]["asked_at"]) if p and p.get("ask") else None

    def section(self, holds: bool, why: str | None, facts: dict, shape: str) -> tuple[dict, dict, str | None]:
        """(STATUS `closure`, Lean summary `closure`, the closure's move or None to keep the rung's)."""
        state, p = self.state(holds)
        asked = self.asked_at(p)
        defaulted = state == "asking" and asked is not None and asked + dt.timedelta(days=ASK_DEFAULT_DAYS) <= self.now
        share = ASK_PUSH_SHARE if state == "asking" and shape == "climb" else None
        move = {"proving": "prove", "asking": "push" if shape == "climb" else "watch"}.get(state)
        d = self.decision
        status = {
            "state": state, "decided": self.decided, "entry": {"holds": holds, "why": why},
            "target": self.target or None,
            "packet": None if p is None else {
                "id": p["packet_id"], "hash": p["packet_hash"], "built_at": p["built_at"], "complete": p["complete"],
                "gates_pass": p["gates_pass"], "missing": p["missing"], "fresh": self.fresh_at(p, self.now),
                "path": p["path"]},
            "ask": None if not p or not p.get("ask") else {**p["ask"], "defaulted": defaulted},
            "decision": None if d is None else {k: d.get(k) for k in ("at", "choice", "ask", "packet_hash", "target")},
            "share": None if share is None else fq(share),
            "refused": self.refused + self.problems,
        }
        lean = {**facts, "packet": None if p is None else self.lean_packet(p), "events_now": len(self.times),
                "newest_at": epoch(self.times[-1] if self.times else None), "decision": self.lean_decision(),
                "was_terminal": self.was, "now": epoch(self.now), "ask_days": ASK_DEFAULT_DAYS,
                "push_share": fq(q(ASK_PUSH_SHARE)), "claimed": state, "claimed_share": None if share is None else fq(share),
                "claimed_defaulted": defaulted}
        return status, lean, move

    def lean_packet(self, p: dict) -> dict:
        return {"hash": p["packet_hash"], "built_at": epoch(parse_time(p["built_at"])),
                "events_at_build": p["events_at_build"], "complete": p["complete"], "gates_pass": p["gates_pass"],
                "asked_at": None if not p.get("ask") else epoch(self.asked_at(p))}

    def lean_decision(self) -> dict | None:
        d = self.decision
        if d is None:
            return None
        at = parse_time(d["at"])
        p = next(p for p in self.packets if p["packet_hash"] == d["packet_hash"])
        count, newest = self.events_until(at)
        return {"hash": d["packet_hash"], "choice": d["choice"], "decided_at": epoch(at), "events_at_decide": count,
                "newest_at_decide": epoch(newest), "has_target": bool(d.get("target")), "packet": self.lean_packet(p),
                "superseded": self.packet_at(at) is not p}

    def no_events_since_decision(self) -> bool:
        return self.decision is not None and self.events_until(self.now)[0] == self.events_until(parse_time(self.decision["at"]))[0]

    def refuse_continue(self) -> None:
        """A continue whose new target leaves entry true (nothing happened since) is refused; the one before stands."""
        d = self.decision
        self.overruled.append(f"decide continue at {d['at']}: the new target leaves the entry condition true")
        self.decides = [x for x in self.decides if x is not d]
        self.settle()
