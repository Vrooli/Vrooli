"""Shared pieces of the model collectors (model.py skips `_` modules): attribution, commissions, reading lines.

Attribution is exact or absent. An agent name is a workstream's only when its ID appears as a run of whole
`_` tokens (`nb4_owner`, `book_nb10_r2`) and no other workstream's, of this or another topic in the same
commission, does. Where two topics of a commission share an ID, agent names start with the topic key
(`scryr_engine_se1_owner`), and a name after a topic key names that topic's workstreams only. A file is a
workstream's only when one of its folders is exactly the ID (`evidence/NB9/`). Nothing else is attributed.
"""

from __future__ import annotations

import datetime as dt
import json
import re
from pathlib import Path

SEPARATORS = re.compile(r"[^a-z0-9]+")


def norm(text: str) -> str:
    """Lower case with every run of other characters folded to `_`: `NB2-LTC` -> `nb2_ltc`."""
    return SEPARATORS.sub("_", text.lower()).strip("_")


def topic_key(topic: str) -> str:
    """The agent-name prefix that tells two topics' shared IDs apart: `scryr-engine` -> `scryr_engine`."""
    return norm(topic)


def shared_ids(ids: dict[str, list[str]]) -> set[str]:
    """Normalized workstream IDs that more than one of the topics (topic -> its IDs) defines."""
    seen: dict[str, str] = {}
    out = set()
    for topic, idents in ids.items():
        for i in idents:
            if seen.setdefault(norm(i), topic) != topic:
                out.add(norm(i))
    return out


def iso(moment: dt.datetime) -> str:
    return moment.astimezone(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def parse_time(text: str | None) -> dt.datetime | None:
    if not text:
        return None
    try:
        moment = dt.datetime.fromisoformat(text.replace("Z", "+00:00"))
    except ValueError:
        return None
    return moment if moment.tzinfo else moment.replace(tzinfo=dt.timezone.utc)


def mtime_iso(path: Path) -> str:
    return iso(dt.datetime.fromtimestamp(path.stat().st_mtime, dt.timezone.utc))


def workstream_ids(model: dict) -> list[str]:
    return [w["id"] for w in model.get("workstreams", [])]


class Matcher:
    """Maps agent names and path segments to this topic's workstream IDs; `others` are the commission's other
    topics' IDs and `key`, `other_keys` the topic keys."""

    def __init__(self, own: list[str], others: list[str] = (), key: str = "", other_keys: list[str] = ()):
        self.own = {norm(i): i for i in own}
        self.others = {norm(i) for i in others}
        self.keys = {norm(k): k == key for k in (key, *other_keys) if k}

    @classmethod
    def in_commission(cls, ids: dict[str, list[str]], topic: str) -> "Matcher":
        """The matcher for `topic` in a commission whose topics define `ids` (topic -> its workstream IDs)."""
        rest = [o for o in ids if o != topic]
        return cls(ids[topic], [i for o in rest for i in ids[o]], topic_key(topic), [topic_key(o) for o in rest])

    def _scope(self, tokens: list[str]) -> tuple[bool | None, list[str]]:
        """(mine, rest): whether the text starts with this topic's key (True), another topic's (False) or none
        (None), and the tokens after the longest key."""
        for k in sorted(self.keys, key=len, reverse=True):
            parts = k.split("_")
            if tokens[:len(parts)] == parts and len(tokens) > len(parts):
                return self.keys[k], tokens[len(parts):]
        return None, tokens

    def _match(self, text: str, anywhere: bool) -> tuple[bool, str | None]:
        """(named, id): whether `text` names any workstream, and this topic's ID when it names exactly one.

        With `anywhere` an ID may be any run of whole tokens, else the whole text. Overlapping hits keep the
        longest; two IDs, another topic's ID, or a shared ID without a key name a workstream but give none.
        """
        mine, tokens = self._scope(norm(text).split("_"))
        if mine is False:
            return True, None
        others = set() if mine else self.others
        hits = []
        for n in {*self.own, *others}:
            parts = n.split("_")
            spans = range(len(tokens) - len(parts) + 1) if anywhere else [0] if len(parts) == len(tokens) else []
            hits += [(i, i + len(parts), n) for i in spans if tokens[i:i + len(parts)] == parts]
        if not hits:  # a topic key alone names no workstream: the parent segment decides
            return False, None
        kept = {n for i, j, n in hits if not any(a <= i and j <= b and (b - a) > (j - i) for a, b, _ in hits)}
        if len(kept) != 1 or next(iter(kept)) in others:
            return True, None
        return True, self.own[kept.pop()]

    def name(self, name: str) -> str | None:
        """An agent name such as `nb4_critic_loop_owner` or `book_nb10_r2`: the workstream it names."""
        return self._match(name, anywhere=True)[1]

    def agent_path(self, path: str | None) -> str | None:
        """The nearest segment of `/root/av8_owner/roblox_cut`, leaf first, that names a workstream decides."""
        for segment in reversed([s for s in (path or "").split("/") if s and s != "root"]):
            named, ws = self._match(segment, anywhere=True)
            if named:
                return ws
        return None

    def file_path(self, path: Path, root: Path) -> str | None:
        """The one workstream named by whole folder segments of `path` under `root` (`evidence/NB9/...`)."""
        try:
            parts = path.relative_to(root).parts[:-1]
        except ValueError:
            return None
        matches = [self._match(p, anywhere=False) for p in parts]
        named = {ws for hit, ws in matches if hit}
        return named.pop() if len(named) == 1 and None not in named else None


def load_json(path: Path):
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None


def topic_model(research_home: Path, topic: str) -> dict | None:
    data = load_json(research_home / "topics" / topic / "model" / "MODEL.json")
    return data if isinstance(data, dict) else None


class Commission:
    """One research-desk commission folder that names the topic, with its launch and settlement."""

    def __init__(self, folder: Path):
        self.dir, self.id = folder, folder.name
        packet = load_json(folder / "PACKET.json") or {}
        launch = load_json(folder / "LAUNCH.json") or {}
        settlement = folder / "SETTLEMENT.json"
        closeout = folder / "CLOSEOUT.json"
        resolutions = list(folder.glob("RESOLUTION.*.json"))
        self.topics: list[str] = list((packet.get("spec") or {}).get("topics") or [])
        self.session = launch.get("web_console_session_id") or None
        self.root_thread = launch.get("thread_id") or None
        disposition = settlement if settlement.is_file() else closeout if closeout.is_file() else (resolutions[0] if resolutions else None)
        self.settled_at = mtime_iso(disposition) if disposition else None
        self.terminal = disposition is not None or bool(launch.get("failed") or launch.get("discarded"))

    def codex_home(self, codex_sessions: Path) -> Path | None:
        if not self.session:
            return None
        home = codex_sessions / self.session
        return home if (home / "sessions").is_dir() else None


def commissions(research_home: Path, topic: str) -> list[Commission]:
    """Commissions whose packet lists the topic, oldest first by folder name."""
    cohorts = research_home / "cohorts"
    found = []
    for folder in sorted(cohorts.iterdir()) if cohorts.is_dir() else []:
        if folder.is_dir() and (folder / "PACKET.json").is_file():
            c = Commission(folder)
            if topic in c.topics:
                found.append(c)
    return found


def collected_runs(topic_dir: Path, metrics: set[str]) -> set[str]:
    """Commissions with readings of these metrics already; a settled commission's readings are final."""
    path = topic_dir / "model" / "readings.jsonl"
    runs: set[str] = set()
    if not path.is_file():
        return runs
    for line in path.read_text(encoding="utf-8").splitlines():
        try:
            row = json.loads(line)
        except ValueError:
            continue
        if isinstance(row, dict) and row.get("metric") in metrics and row.get("run"):
            runs.add(row["run"])
    return runs


def reading(at: str | dt.datetime, ws: str, kind: str, metric: str, value, unit: str, source_kind: str, ref: str,
            **fields) -> dict:
    """One readings.jsonl line in `$defs/readingLine` order; None fields are left out."""
    row = {"at": at if isinstance(at, str) else iso(at), "ws": ws, "reading": kind, "metric": metric, "value": value,
           "unit": unit}
    row.update({k: v for k, v in fields.items() if v is not None})
    row["source"] = {"kind": source_kind, "ref": ref}
    return row


def rounded(value: float, places: int = 4):
    value = round(value, places)
    return int(value) if float(value).is_integer() else value
