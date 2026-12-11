#!/usr/bin/env python3
"""Build, preview and check research commission packets.

Usage:
  packet.py preview --home DIR --spec FILE|-     render in memory; print the result with texts
  packet.py build   --home DIR --spec FILE|-     render, gate, write cohorts/<id>/ atomically
  packet.py check   --home DIR COMMISSION_ID     gate an existing packet folder; write nothing

A packet is the charter (README.md), STANCE-MESSAGE.txt, KERNEL.txt and PACKET.json, rendered
from ../templates/ and gated by ../templates/limits.json. Prints one JSON object
(schema research-packet-result/v1). Exit 0 ok; 1 a gate failed; 2 invalid spec, unknown topic
or mission error; 3 filesystem error or folder exists. Contract:
scenarios/research-desk/docs/reference/FILE-CONTRACT.md §2.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import shutil
import sys
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent
sys.dont_write_bytecode = True  # the desk runs this inside the repository; leave no __pycache__
sys.path.insert(0, str(SCRIPTS))
import mission_check as mc  # noqa: E402
import inbox  # noqa: E402
import needs_you  # noqa: E402
import closeout  # noqa: E402

SKILL = SCRIPTS.parent
TEMPLATES = SKILL / "templates"
REPO = SKILL.parents[3]
PATHS = {
    "footprint": SCRIPTS / "footprint.py",
    "topic_health": SCRIPTS / "topic_health.py",
    "inbox": SCRIPTS / "inbox.py",
    "needs_you": SCRIPTS / "needs_you.py",
    "adaptive_research": SKILL.parent / "adaptive-research" / "SKILL.md",
    "review_briefs": TEMPLATES / "review-briefs.md",
    "operator_attention": SKILL / "references" / "operator-attention.md",
    "owner_brief": TEMPLATES / "owner-brief.md",
    "rules": REPO / "docs/agent-system/RULES.md",
    "effort_anatomy": REPO / "scenarios/prompt-manager/store/skills/packs/core/effort-diagnosis/scripts/effort_anatomy.py",
}
SPEC_KEYS = {
    "topics", "allowance_hours", "emphasis", "stance_quotes", "supervisor_model", "supervisor_effort",
    "owner_model_tier", "run_alongside", "read_first", "supersedes", "carry_baseline_from", "slug", "window",
    "order", "card_notes", "landing_targets", "closeout",
}


def default_count(topics: int, most: int) -> int:
    """Workstreams on a card without an operator order: `most`, fewer as topics grow (12 in all)."""
    return min(most, max(2, 12 // topics))
NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}")  # topic folder or commission id
SLUG = re.compile(r"[a-z0-9][a-z0-9-]{0,63}")
PLACEHOLDER = re.compile(r"\{\{([a-z_]+)\}\}")
# An absolute path starts after a delimiter; it ends at whitespace, quotes, brackets or punctuation.
ABS_PATH = re.compile(r"(?<![^\s`'\"(\[])(/[^\s`'\"()\[\]<>|,;*{}$]+)")
CARD_HEADING = re.compile(r"^### Card \d+\b.*$", re.MULTILINE)


class Fail(Exception):
    def __init__(self, code: str, message: str, exit_code: int):
        super().__init__(message)
        self.code, self.message, self.exit_code = code, message, exit_code


def today() -> dt.date:
    return dt.date.today()


def now_utc() -> str:
    return dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def load_limits() -> dict:
    return json.loads((TEMPLATES / "limits.json").read_text(encoding="utf-8"))


def render(template: str, values: dict[str, str]) -> str:
    def sub(m: re.Match) -> str:
        name = m.group(1)
        if name not in values:
            raise Fail("unknown_placeholder", f"template placeholder {{{{{name}}}}} has no value", 2)
        if values[name] is None:
            raise Fail("unfilled_placeholder", f"template placeholder {{{{{name}}}}} is unfilled", 2)
        return values[name]

    return PLACEHOLDER.sub(sub, template)


# ---------------------------------------------------------------- spec


def normalize_spec(raw: object, home: Path, limits: dict) -> dict:
    def bad(msg: str, code: str = "invalid_spec") -> Fail:
        return Fail(code, msg, 2)

    if not isinstance(raw, dict):
        raise bad("spec must be a JSON object")
    unknown = sorted(set(raw) - SPEC_KEYS)
    if unknown:
        raise bad(f"unknown spec fields: {', '.join(unknown)}")
    spec = {k: raw.get(k) for k in sorted(SPEC_KEYS)}
    lim = limits["packet"]
    topics = spec["topics"]
    if not isinstance(topics, list) or not 1 <= len(topics) <= lim["topics_max"] or not all(isinstance(t, str) for t in topics):
        raise bad(f"topics must be a list of 1-{lim['topics_max']} topic names")
    if len(set(topics)) != len(topics):
        raise bad("topics repeat")
    for t in topics:
        if not NAME.fullmatch(t) or not (home / "topics" / t / "MISSION.md").is_file():
            raise bad(f"topic {t!r} has no topics/{t}/MISSION.md", "unknown_topic")
        if (home / "topics" / t).is_symlink():
            owner = (home / "topics" / t).resolve().relative_to((home / "topics").resolve()).parts[0]
            raise bad(f"topics/{t} is an old name kept for records; name its owner {owner!r}", "unknown_topic")
    hours = spec["allowance_hours"]
    low, high = lim["allowance_hours_min"], lim["allowance_hours_max"]
    if not isinstance(hours, int) or isinstance(hours, bool) or not low <= hours <= high:
        raise bad(f"allowance_hours must be an integer from {low} to {high}")
    quotes = spec["stance_quotes"]
    if not isinstance(quotes, list) or not quotes or not all(isinstance(q, str) and q.strip() for q in quotes):
        raise bad("stance_quotes must hold at least one non-empty quote")
    spec["emphasis"] = spec["emphasis"] or ""
    if not isinstance(spec["emphasis"], str):
        raise bad("emphasis must be a string")
    for key, default in limits["defaults"].items():
        spec[key] = spec[key] or default
        allowed = limits["models"][key]
        if spec[key] not in allowed:
            raise bad(f"{key} must be one of {', '.join(allowed)} (templates/limits.json models)")
    spec["run_alongside"] = spec["run_alongside"] or []
    if not isinstance(spec["run_alongside"], list) or not all(isinstance(c, str) and NAME.fullmatch(c) for c in spec["run_alongside"]):
        raise bad("run_alongside must be a list of commission ids")
    spec["read_first"] = spec["read_first"] or {}
    if not isinstance(spec["read_first"], dict):
        raise bad("read_first must map topic to an absolute path")
    for t, p in spec["read_first"].items():
        if t not in topics:
            raise bad(f"read_first names {t!r}, which is not a selected topic")
        if not isinstance(p, str) or not p.startswith("/") or not Path(p).is_file() \
                or not Path(p).resolve().is_relative_to(home.resolve()):
            raise bad(f"read_first for {t} must be an existing file under {home}: {p}")
    spec["order"] = spec["order"] or {}
    if not isinstance(spec["order"], dict):
        raise bad("order must map topic to a list of workstream ids")
    contract = spec["closeout"]
    if contract is not None and contract != closeout.CLOSEOUT:
        raise bad(f"closeout must be {closeout.CLOSEOUT!r} or null")
    if contract or spec["landing_targets"] is not None:
        try:
            targets = closeout.validate_targets(spec["landing_targets"], topics, contracted=bool(contract))
            if contract:
                for target in targets.values():
                    closeout.verifier_file(home, target)
        except (TypeError, ValueError) as exc:
            raise bad(str(exc)) from exc
        if contract:
            exact_order = {topic: [row["id"]] for topic, row in targets.items()}
            if spec["order"] and spec["order"] != exact_order:
                raise bad("order must match the exact closeout target for every topic")
            spec["order"] = exact_order
    for t, ids in spec["order"].items():
        if t not in topics:
            raise bad(f"order names {t!r}, which is not a selected topic")
        if not isinstance(ids, list) or not 1 <= len(ids) <= lim["ordered_workstreams_max"] or len(set(ids)) != len(ids):
            raise bad(f"order for {t} must list 1-{lim['ordered_workstreams_max']} distinct workstream ids")
        live = [w.ident for w in mc.check_mission(t, home / "topics" / t / "MISSION.md").workstreams if w.status in mc.LIVE]
        for i in ids:
            if i not in live:
                raise bad(f"order for {t} names {i!r}, which is not an open, active or approved workstream "
                          f"(live: {', '.join(live) or 'none'})")
    spec["card_notes"] = spec["card_notes"] or {}
    if not isinstance(spec["card_notes"], dict):
        raise bad("card_notes must map topic to text")
    for t, text in spec["card_notes"].items():
        if t not in topics:
            raise bad(f"card_notes names {t!r}, which is not a selected topic")
        if not isinstance(text, str) or not text.strip():
            raise bad(f"card_notes for {t} must be non-empty text")
        if re.search(r"^#", text, re.MULTILINE):
            raise bad(f"card_notes for {t} must not contain a heading line (it would split the charter)")
    sup = spec["supersedes"] or []
    spec["supersedes"] = [sup] if isinstance(sup, str) else sup
    if not isinstance(spec["supersedes"], list) or not all(isinstance(c, str) and NAME.fullmatch(c) for c in spec["supersedes"]) \
            or len(set(spec["supersedes"])) != len(spec["supersedes"]):
        raise bad("supersedes must be a commission id or a list of distinct ones")
    for c in spec["supersedes"]:
        if not (home / "cohorts" / c).is_dir():
            raise bad(f"supersedes: cohorts/{c} does not exist")
    val = spec["carry_baseline_from"]
    if val is not None and (not isinstance(val, str) or not NAME.fullmatch(val)):
        raise bad("carry_baseline_from must be a commission id or null")
    if spec["carry_baseline_from"] and not (home / "cohorts" / spec["carry_baseline_from"] / "BASELINE.json").is_file():
        raise bad(f"carry_baseline_from: cohorts/{spec['carry_baseline_from']}/BASELINE.json does not exist")
    spec["slug"] = spec["slug"] or "research"
    if not isinstance(spec["slug"], str) or not SLUG.fullmatch(spec["slug"]):
        raise bad("slug must match [a-z0-9][a-z0-9-]{0,63}")
    spec["window"] = spec["window"] or ""
    if not isinstance(spec["window"], str) or "\n" in spec["window"]:
        raise bad("window must be one line")
    return spec


def commission_id(home: Path, slug: str) -> str:
    base = f"{slug}-{today():%Y%m%d}"
    cid, n = base, 1
    while (home / "cohorts" / cid).exists():
        n += 1
        cid = f"{base}-{n}"
    return cid


# ---------------------------------------------------------------- missions and cards


def mission_title(text: str, topic: str) -> str:
    m = re.search(r"^# (.+)$", text, re.MULTILINE)
    if not m:
        return topic
    return re.sub(r"\s*[—-]\s*mission\s*$", "", m.group(1).strip(), flags=re.IGNORECASE) or topic


def list_files(topic_dir: Path) -> list[Path]:
    out = []
    for p in sorted(topic_dir.glob("*.md")):
        if p.name in ("MISSION.md", "README.md"):
            continue
        try:
            if re.search(r"^## Wanted\b", p.read_text(encoding="utf-8", errors="replace"), re.MULTILINE):
                out.append(p)
        except OSError:
            continue
    return out


def read_mission(home: Path, topic: str) -> tuple[mc.TopicReport, str, str]:
    path = home / "topics" / topic / "MISSION.md"
    text = path.read_text(encoding="utf-8")
    return mc.check_mission(topic, path), mission_title(text, topic), text


def first_clauses(section: str, cap: int) -> str:
    """Each bullet of a mission section cut to its first clause, at most `cap` characters."""
    out = []
    for item in re.findall(r"^- (.+(?:\n(?![-#\s]).+)*)", section, re.MULTILINE):
        item = re.sub(r"\[([^\]]+)\]\([^)]*\)", r"\1", " ".join(item.replace("**", "").split()))
        item = re.sub(r"\s*\([^()]*\)", "", item)
        clause = ""
        for part in re.split(r"(?<=[.;:])\s+|\s+—\s+", item):
            clause = f"{clause} {part}".strip()
            if len(clause) >= cap * 2 // 5:
                break
        clause = clause.rstrip(".;:, ")
        if len(clause) > cap:
            clause = clause[:cap].rsplit(" ", 1)[0].rstrip(",;: ") + "…"
        out.append(clause)
    return "; ".join(out)


RETURN_HEAD = re.compile(r"^(?:## (.*\breturn\b.*)|\*\*(Return[^*]*)\*\*)", re.IGNORECASE | re.MULTILINE)


# Clause caps tried in turn until the charter fits its gate; 0 leaves the two sections in the mission.
CLAUSE_CAPS = (100, 60, 0)


def mission_facts(rep: mc.TopicReport, text: str, chosen: list, others: dict[str, int], cap: int, *, contracted=False) -> list[str]:
    """What the mission states that the manager checks a card against, carried onto the card."""
    picked = {w.ident for w in chosen}
    later = [w for w in rep.workstreams if w.status in mc.LIVE and w.ident not in picked]
    lines = []
    if (later or rep.later) and not contracted:
        lines.append("- **Also open** (taken when the card's workstreams land or wait): "
                     + ", ".join(w.ident for w in later)
                     + (f"{'; then ' if later else ''}the mission's Later list: {', '.join(w.ident for w in rep.later)}" if rep.later else ""))
    asks = [f"{w.ident} ({w.status})" for w in rep.workstreams if w.status in ("waiting-operator", "proposed")]
    waits = [f"{w.ident} ({w.status})" for w in rep.workstreams if w.status == "waiting-time"]
    if asks or waits:
        lines.append(f"- **Waits on the operator:** {', '.join(asks) or 'no workstream'}"
                     + (f"; waiting on time: {', '.join(waits)}" if waits else "")
                     + "; the rest is in the mission's Approval flow.")
    ret = RETURN_HEAD.search(text)
    if ret:
        lines.append(f"- **Return:** the mission's \"{(ret.group(1) or ret.group(2)).strip(' .')}\".")
    named = [f"Card {n} (`{t}`)" for t, n in others.items()
             if re.search(rf"(?<![\w-]){re.escape(t)}(?![\w-])", text)]
    if named:
        lines.append(f"- **Hand-off:** the mission names {and_join(named)}.")
    if not cap:
        lines.append("- **Not this, Boundaries:** in the mission; the charter gate left no room for them here.")
    sections = mc.split_sections(text)
    for name, label in (("Not this", "Not this"), ("Real boundaries", "Boundaries")):
        if cap and (clauses := first_clauses(sections.get(name, ""), cap)):
            lines.append(f"- **{label}** (first clauses): {clauses}.")
    return lines


def and_join(items: list[str]) -> str:
    return items[0] if len(items) == 1 else ", ".join(items[:-1]) + " and " + items[-1]


def plan_order(tdir: Path, rep: mc.TopicReport) -> list[tuple[str, str | None]]:
    """Live workstreams in the order of the topic's plan (`work/README.md`), each with its brief
    path when written. A row names its workstream in its Brief or Workstream cell."""
    plan = tdir / "work" / "README.md"
    if not plan.is_file():
        return []
    live = [w.ident for w in rep.workstreams if w.status in mc.LIVE]
    out: list[tuple[str, str | None]] = []
    for cells in mc.table_rows(re.split(r"^## Risks", plan.read_text(encoding="utf-8"), maxsplit=1, flags=re.M | re.I)[0]):
        state = ((cells[2] if len(cells) > 2 else "").split() or [""])[0].lower()
        if state in ("done", "landed", "dropped"):
            continue
        ws = next((w for w in live if re.search(rf"(?<![A-Za-z0-9]){re.escape(w)}(?![A-Za-z0-9])", " ".join(cells[:2]))), None)
        if not ws or ws in (o[0] for o in out):
            continue
        brief_id = re.sub(r"[`\[\]]", "", cells[0]).split("(")[0].strip().rstrip("/").split("/")[-1]
        brief = tdir / "work" / brief_id / "BRIEF.md"
        out.append((ws, f"work/{brief_id}/BRIEF.md" if brief_id and brief.is_file() else None))
    return out


def card_workstreams(rep: mc.TopicReport, order: list[str] | None, count: int,
                     plan: list[tuple[str, str | None]] = ()) -> list:
    """The operator's order, else the topic's plan, else active, then approved, then open rows, capped."""
    rows = {w.ident: w for w in rep.workstreams}
    if order:
        return [rows[i] for i in order]
    if plan:
        return [rows[ws] for ws, _ in plan][:count]
    ranked = [w for s in ("active", "approved", "open") for w in rep.workstreams if w.status == s]
    return ranked[:count]


ORDER_LABEL = "- **Order** (the operator's; land in this order):"
CONTRACT_LABEL = "- **Workstream** (bound by the evidence contract):"
PLAN_LABEL = "- **Order** (the topic's plan, `work/README.md`; start each owner from its brief, under the folder):"
CHOICE_LABEL = "- **Workstreams** (active, approved, then open; not a priority order: choose by scorecard movement):"


def render_card(n: int, home: Path, cid: str, topic: str, rep: mc.TopicReport, title: str, text: str,
                others: dict[str, int], read_first: str | None, order: list[str] | None, notes: str | None,
                count: int, cap: int, *, contracted=False) -> tuple[str, dict]:
    tdir = home / "topics" / topic
    plan = [] if order else plan_order(tdir, rep)
    briefs = dict(plan)
    chosen = card_workstreams(rep, order, count, plan)
    lists = ", ".join(f"`{p.name}`" for p in list_files(tdir))
    lines = [
        f"### Card {n} — {title} · mode `{rep.mode}`",
        "",
        f"- **Folder:** `{tdir}/` — `MISSION.md`{'; list files ' + lists if lists else ''}; run folder `{tdir / 'runs' / cid}/` (create `evidence/` inside it for receipts, captures, logs and generated test outputs).",
    ]
    if read_first:
        lines.append(f"- **Read first:** `{read_first}`")
    lines.append(CONTRACT_LABEL if contracted else ORDER_LABEL if order else PLAN_LABEL if plan else CHOICE_LABEL)
    for i, workstream in enumerate(chosen, 1):
        brief = briefs.get(workstream.ident)
        default_brief = tdir / "work" / workstream.ident / "BRIEF.md"
        if not brief and default_brief.is_file():
            brief = default_brief
        showcase = " ".join(workstream.showcase.split())
        label = "Full mission showcase for context: " if contracted else ""
        line = f"  {i}. **{workstream.ident}** ({' '.join(workstream.magnitude.split())}): {label}{showcase}"
        lines.append(line + (f" Brief: `{brief}`." if brief else ""))
    lines += mission_facts(rep, text, chosen, others, cap, contracted=contracted)
    lines.append("- **Feedback:** see `FEEDBACK.md` beside this charter; apply this topic's entries before staffing.")
    if notes:
        lines += ["", "Operator's notes for this card, verbatim:", "", notes.strip("\n")]
    card = {"topic": topic, "mode": rep.mode, "order": [w.ident for w in chosen],
            "order_source": "contract" if contracted else "operator" if order else "plan" if plan else "mission",
            "read_first": read_first, "clause_cap": cap}
    return "\n".join(lines) + "\n", card


# ---------------------------------------------------------------- texts


def quote_text(q: str) -> str:
    q = q.strip()
    return q if q[:1] in "\"“" else f"\"{q}\""


def kernel_excerpt(source: str, budget: int) -> str:
    text = " ".join(source.strip().strip("\"“”").split())
    if len(text) <= budget:
        return text.rstrip(".")
    for part in re.split(r"(?<=[.!?])\s+", text):
        if 0 < len(part) <= budget:
            return part.rstrip(".")
    for part in re.split(r"(?<=[,;—])\s+", text):
        part = part.rstrip(",;— ")
        if 0 < len(part) <= budget:
            return part
    cut = text[: max(budget - 3, 0)].rsplit(" ", 1)[0]
    return cut + "..."


OWNERS_MAX = 5  # eight threads: the manager, owners, and at least two left for reviewers and workers


def owner_split(workstreams: list[int]) -> list[int]:
    """Owners per card: one per card, then one more per listed workstream, round-robin, up to OWNERS_MAX."""
    split = [1] * len(workstreams)
    while sum(split) < OWNERS_MAX:
        grow = [i for i, n in enumerate(workstreams) if split[i] < n]
        if not grow:
            break
        split[min(grow, key=lambda i: split[i])] += 1
    return split


def closeout_instructions(spec, home, cid):
    command = f"python3 -I {SCRIPTS / 'closeout.py'} --home {home}"
    if not spec.get("closeout"):
        return {"closeout_block": "", "closeout_wait": "", "closeout_review": "",
                "closeout_finish": f"\n   Record how it ended: `{command} settle {cid} --receipt <draft.json>` with `status` landed "
                                   "(cite the topic evidence that verifies it) or incomplete (`owner` and `next`: what the topic does next), "
                                   "`reason`, `evidence` paths, `activity_start`, `activity_end` and `recorded_by`.\n  ",
                "closeout_lead": " (30 minutes before allowance end)"}
    targets = "\n".join(
        f"- `{t['topic']}/{t['id']}` → portfolio gate `{t['portfolio_gate']}`. Owner {t['owner']}. "
        f"Next task: {t['next_task']}. Evidence: `{t['evidence_path']}`. Landing test: {t['landing_test']}."
        for t in spec["landing_targets"]
    )
    return {
        "closeout_block": f"\n## Evidence contract\n\n{targets}\n\n"
                          "Work on these targets only. `PACKET.json` carries their bindings. Use the verified launch "
                          "and packet allowance for the deadline and its hard midpoint. "
                          "Plan an evidence artifact specific to this window and retain the reviewed bytes. "
                          "A negative finding can pass a test for adequate evidence of that finding. "
                          "Record the outcome separately from the test and preserve any outstanding gate. "
                          "Use step 7 before ending this commission.\n",
        "closeout_wait": ", or the hard midpoint before it has been reviewed",
        "closeout_lead": " (one quarter of the allowance before its end, capped at 30 minutes)",
        "closeout_review": f" Stop new work at the hard midpoint. Within 15 minutes run `{command} midpoint {cid} --receipt <draft.json>`. "
                           "The draft is `{\"reviews\":[{\"topic\":\"…\",\"landing_test_result\":\"passed|failed|missing|unknown\"}]}` with one row per topic. "
                           "The writer runs the pinned verifier for tested results. Continue only targets with a passing review.",
        "closeout_finish": f"\n   Run `{command} write {cid} --receipt <draft.json>` before pausing the goal. "
                           "The draft is a `returns` list with one row per topic and fields `topic`, `outcome` "
                           "(positive, negative, partial, unknown), `landing_test_result` (passed, failed, missing, unknown), "
                           "`disposition` (accept, continue, rescope, hold, stop), `owner`, `next_date` (YYYY-MM-DD) and `reason`. "
                           "Use `unknown` for incomplete proof. Positive outcomes require a passing midpoint. "
                           "Use `negative` with `stop` for confirmed findings that end the inquiry.\n  ",
    }


def compose(home: Path, spec: dict, cid: str, cap: int, most: int | None = None) -> tuple[dict[str, str], list[dict], list[dict]]:
    """Render charter, stance and kernel. Returns texts, cards and mission errors."""
    limits = load_limits()
    errors: list[dict] = []
    cards_md, cards, titles, open_hours = [], [], [], []
    contracted = bool(spec.get("closeout"))
    for n, topic in enumerate(spec["topics"], 1):
        rep, title, text = read_mission(home, topic)
        errors += [{"code": "mission_error", "message": f"{topic}: {e}"} for e in rep.errors]
        if rep.retired:
            errors.append({"code": "mission_error", "message": f"{topic}: retired {rep.retired}; reopen it before commissioning"})
        others = {t: i for i, t in enumerate(spec["topics"], 1) if t != topic}
        md, card = render_card(n, home, cid, topic, rep, title, text, others, spec["read_first"].get(topic),
                               spec["order"].get(topic), spec["card_notes"].get(topic),
                               most or default_count(len(spec["topics"]), limits["packet"]["ordered_workstreams_max"]), cap,
                               contracted=contracted)
        cards_md.append(md)
        cards.append(card)
        titles.append(title)
        open_hours.append(str(rep.open_hours()))
    folder = home / "cohorts" / cid
    split = owner_split([len(c["order"]) for c in cards])
    owners = sum(split)
    quotes = [quote_text(q) for q in spec["stance_quotes"]]
    emphasis = spec["emphasis"].strip()
    ordered = sum(t in spec["order"] for t in spec["topics"])
    phrase = ("in order" if ordered == len(cards) else "in the order a card gives, else by scorecard movement" if ordered
              else "chosen by scorecard movement")
    listed = sum(len(c["order"]) for c in cards)
    recent = sum(1 for t in spec["topics"] for w in read_mission(home, t)[0].workstreams
                 if w.status == "landed" and w.moved >= (today() - dt.timedelta(days=10)).isoformat())
    waiting = [f"{w['id'] or '?'} ({t}, {w['hours']} h)" for t in spec["topics"]
               for w in needs_you.waiting_answers(home / "topics" / t, [], dt.datetime.now(dt.timezone.utc))]
    values = {
        "answers_line": (f"{len(waiting)} wait at build: {', '.join(waiting)}" if waiting else "none wait at build"),
        "setpoint": (f"test the {listed} bound workstream targets within {spec['allowance_hours']} h and record the observed result."
                     if contracted else f"land the {listed} listed showcases within {spec['allowance_hours']} h of the first owner start and move two "
                     f"scorecard dimensions per topic. Last 10 days: {recent} landed on these topics (mission status cells, `history.py`)."),
        "kernel_order": " in order" if ordered == len(cards) else " (in order where given)" if ordered else "",
        "title": f"Research commission {cid} — {' · '.join(titles)}",
        "commission_id": cid,
        "research_home": str(home),
        "charter_path": str(folder / "README.md"),
        "topic_titles": " · ".join(titles),
        "window_phrase": f", {spec['window']} window" if spec["window"] else "",
        "stance_block": "\n\n".join("> " + q.replace("\n", "\n> ") for q in quotes) + "\n",
        "stance_quotes": "\n\n".join(quotes),
        # A quote carrying an ellipsis was shortened by someone; it is never called verbatim.
        "stance_label": ("shortened where an ellipsis marks a cut" if any("…" in q or "..." in q for q in quotes)
                         else "verbatim"),
        "emphasis_block": f"\n## Emphasis for this window (operator's words)\n\n> {quote_text(emphasis)}\n" if emphasis else "",
        "emphasis_paragraph": f"\nThis window's emphasis, in my words: {quote_text(emphasis)}\n" if emphasis else "",
        "alongside_line": (f"Runs alongside {', '.join(f'`{c}`' for c in spec['run_alongside'])} by the operator's choice; "
                           "edit only this commission's items in shared files.\n") if spec["run_alongside"] else "",
        "supersedes_line": ("Supersedes " + and_join([f"`{c}`" for c in spec["supersedes"]])
                            + (f"; `BASELINE.json` carried from `{spec['carry_baseline_from']}`" if spec["carry_baseline_from"] else "")
                            + ".\n") if spec["supersedes"] else "",
        "open_hours": and_join(open_hours),
        "owner_hours": f"{owners} × {spec['allowance_hours']}",
        "allowance_hours": str(spec["allowance_hours"]),
        "cards": "\n".join(cards_md),
        "owner_count": str(owners),
        "owner_split": ("one per card" if owners == len(cards) else
                        "; ".join(f"card {i}: {k}" for i, k in enumerate(split, 1)) + ", one per listed workstream in card order"),
        "held_slots": str(owners + 1),
        "slots": str(8 - owners - 1),
        "supervisor_model": spec["supervisor_model"],
        "supervisor_effort": spec["supervisor_effort"],
        "owner_model_line": ("`model` and `reasoning_effort` omitted (owners inherit this session's model)"
                             if spec["owner_model_tier"] == "inherit"
                             else f"`model` set to `{spec['owner_model_tier']}` and `reasoning_effort` omitted"),
        "owner_model": spec["supervisor_model"] if spec["owner_model_tier"] == "inherit" else spec["owner_model_tier"],
        "watch_args": " ".join(f"--watch {home / 'topics' / t / 'runs' / cid}" for t in spec["topics"]),
        "start_date": f"{today():%Y-%m-%d}",
        "window_destination": (
            "Carry each bounded task to its exact evidence and disposition. Keep the full workstream open until its full mission showcase passes."
            if contracted else f"Every card lands the showcases listed for it below, {phrase}, or a fresh challenger\n"
            "returns `NONE` for one. When a workstream lands or must wait, its owner takes the next one on the\n"
            "card, then the mission's next open row or Later line, never a smaller one."),
        "waiting_workstream": ("the owner pauses that target" if contracted else "the owner takes the next workstream"),
        **closeout_instructions(spec, home, cid),
        **{k: str(v) for k, v in PATHS.items()},
    }
    stance_t = (TEMPLATES / "stance.txt").read_text(encoding="utf-8")
    texts = {
        "charter": render((TEMPLATES / "charter.md").read_text(encoding="utf-8"), values),
        "stance": fit_stance(stance_t, values, quotes, limits["gates"]["stance_chars"]),
    }
    kernel_t = (TEMPLATES / "kernel.txt").read_text(encoding="utf-8")
    budget = limits["gates"]["kernel_chars"] - len(render(kernel_t, {**values, "kernel_excerpt": ""}))
    values["kernel_excerpt"] = kernel_excerpt(emphasis or spec["stance_quotes"][0], budget)
    texts["kernel"] = render(kernel_t, values)
    return texts, cards, errors


def fit_stance(template: str, values: dict, quotes: list[str], limit: int) -> str:
    """The stance message with every quote, or, when that is over the limit Codex keeps verbatim
    through compaction, the leading quotes that fit and a pointer to the charter, which carries all
    of them. A first quote that alone is too long still renders whole and fails its gate."""
    for keep in range(len(quotes), 0, -1):
        rest = len(quotes) - keep
        block = "\n\n".join(quotes[:keep]) + (
            f"\n\n({rest} more of my quotes, verbatim, are in the charter under Operator stance; read them there.)"
            if rest else "")
        text = render(template, {**values, "stance_quotes": block})
        if len(text) <= limit or keep == 1:
            return text
    return render(template, values)


# ---------------------------------------------------------------- gates


def candidate_paths(text: str, roots: list[Path], cid: str) -> list[str]:
    out = []
    for m in ABS_PATH.finditer(text):
        if text[m.end(): m.end() + 1] in ("*", "{", "$", "<", "["):
            continue  # a pattern or placeholder, not a path
        p = m.group(1).split("#", 1)[0].rstrip(".:!?")
        if not p or cid in p or "..." in p:
            continue  # the commission creates its own folder and run folders
        if any(p == str(r) or p.startswith(str(r) + "/") for r in roots) and p not in out:
            out.append(p)
    return out


SECTION = re.compile(r"^#{2,3} .*$", re.MULTILINE)
NOTES_LABEL = "Operator's notes for this card, verbatim:"


def largest_parts(name: str, text: str) -> list[tuple[str, int]]:
    """Name the biggest parts of an oversized text, biggest first."""
    parts: list[tuple[str, int]] = []
    if name == "charter":
        fences = [m.start() for m in re.finditer(r"^```", text, re.MULTILINE)]
        heads = [h for h in SECTION.finditer(text) if sum(f < h.start() for f in fences) % 2 == 0]
        for i, h in enumerate(heads):
            sec = text[h.start(): heads[i + 1].start() if i + 1 < len(heads) else len(text)]
            label = h.group(0).lstrip("# ").split(" · mode")[0]
            if NOTES_LABEL in sec:
                notes = len(sec.split(NOTES_LABEL, 1)[1].encode("utf-8"))
                label += f" (notes {notes:,})"
            parts.append((label, len(sec.encode("utf-8"))))
    else:
        parts = [(f"paragraph {i}: {' '.join(p.split())[:40]}…", len(p))
                 for i, p in enumerate(re.split(r"\n\s*\n", text), 1) if p.strip()]
    return sorted(parts, key=lambda x: -x[1])[:4]


def overflow_error(name: str, text: str, value: int, limit: int, unit: str) -> dict:
    parts = "; ".join(f"{label} {size:,}" for label, size in largest_parts(name, text))
    return {"code": "gate_overflow",
            "message": f"{name} is {value:,} {unit}, {value - limit:,} over {limit:,}; largest parts: {parts}. "
                       "Cut card notes or a quote, or order fewer workstreams on the largest cards."}


def gate(texts: dict[str, str | None], limits: dict, home: Path, cid: str) -> tuple[list[dict], list[dict]]:
    g = limits["gates"]
    gates, errors = [], []

    def add(name, value, limit, ok, advisory=False):
        # An advisory gate reports honestly (ok false when over) but never refuses a build.
        gates.append({"name": name, "value": value, "limit": limit, "ok": bool(ok), **({"advisory": True} if advisory else {})})

    charter, stance, kernel = texts.get("charter"), texts.get("stance"), texts.get("kernel")
    cb = len(charter.encode("utf-8")) if charter is not None else None
    add("charter_bytes", cb, g["charter_bytes"], cb is not None and cb <= g["charter_bytes"], advisory=True)
    sc = len(stance) if stance is not None else None
    add("stance_chars", sc, g["stance_chars"], sc is not None and sc <= g["stance_chars"])
    ending = stance.rstrip()[-len(g["stance_ending"]):] if stance is not None else None
    add("stance_ending", ending, g["stance_ending"], ending == g["stance_ending"])
    kc = len(kernel.rstrip("\n")) if kernel is not None else None
    add("kernel_chars", kc, g["kernel_chars"], kc is not None and kc <= g["kernel_chars"])
    for name, value, limit, unit in (("charter", cb, g["charter_bytes"], "bytes"), ("stance", sc, g["stance_chars"], "characters"),
                                     ("kernel", kc, g["kernel_chars"], "characters")):
        if value is not None and value > limit:
            # The charter's size is a read cost to cut, not a defect that stops a window (R1); the stance and the
            # kernel are hard gates because Codex drops a goal over about 700 characters.
            errors.append({**overflow_error(name, texts[name], value, limit, unit), **({"warning": True} if name == "charter" else {})})
    roots = sorted({home.resolve(), home, REPO, Path.home()}, key=lambda p: -len(str(p)))
    missing = []
    for name in ("charter", "stance", "kernel"):
        for p in candidate_paths(texts.get(name) or "", roots, cid):
            if not Path(p).exists() and p not in missing:
                missing.append(p)
                errors.append({"code": "missing_path", "message": f"{name}: {p} does not exist"})
    add("paths_exist", len(missing), 0, not missing)
    return gates, errors


# ---------------------------------------------------------------- commands


def result(cid, folder, written=False, gates=(), cards=(), texts=None, errors=()) -> dict:
    gates = list(gates)
    warnings = [e for e in errors if e.get("warning")]
    errors = [e for e in errors if not e.get("warning")]
    return {
        "schema": "research-packet-result/v1",
        "ok": all(x["ok"] or x.get("advisory") for x in gates) and not errors and bool(gates),
        "commission_id": cid,
        "folder": str(folder) if folder else None,
        "written": written,
        "gates": gates,
        "cards": list(cards),
        "texts": texts,
        "errors": errors,
        "warnings": warnings,
    }


def exit_code(res: dict) -> int:
    codes = {e["code"] for e in res["errors"]}
    if codes & {"invalid_spec", "unknown_topic", "mission_error", "unknown_placeholder", "unfilled_placeholder"}:
        return 2
    if codes & {"filesystem", "folder_exists", "not_found"}:
        return 3
    return 0 if res["ok"] else 1


def read_spec(arg: str) -> object:
    try:
        raw = sys.stdin.read() if arg == "-" else Path(arg).read_text(encoding="utf-8")
    except OSError as e:
        raise Fail("filesystem", f"cannot read spec: {e}", 3)
    try:
        return json.loads(raw)
    except json.JSONDecodeError as e:
        raise Fail("invalid_spec", f"spec is not JSON: {e}", 2)


def prepare(home: Path, spec_arg: str) -> tuple[dict, str, dict, list, list, list]:
    limits = load_limits()
    spec = normalize_spec(read_spec(spec_arg), home, limits)
    cid = commission_id(home, spec["slug"])
    full = default_count(len(spec["topics"]), limits["packet"]["ordered_workstreams_max"])
    # The longest mission excerpts, then the most unordered workstreams per card, that let the
    # charter fit; an operator's order is never cut. The mission keeps every workstream.
    for most, cap in [(full, c) for c in CLAUSE_CAPS] + [(m, 0) for m in range(full - 1, 1, -1)]:
        texts, cards, mission_errors = compose(home, spec, cid, cap, most)
        if len(texts["charter"].encode("utf-8")) <= limits["gates"]["charter_bytes"]:
            break
    gates, gate_errors = gate(texts, limits, home, cid)
    gates.append({"name": "missions", "value": len({e["message"].split(":", 1)[0] for e in mission_errors}),
                  "limit": 0, "ok": not mission_errors})
    return spec, cid, texts, cards, gates, mission_errors + gate_errors


def cmd_preview(home: Path, spec_arg: str) -> dict:
    _, cid, texts, cards, gates, errors = prepare(home, spec_arg)
    return result(cid, home / "cohorts" / cid, False, gates, cards, texts, errors)


def cmd_build(home: Path, spec_arg: str) -> dict:
    spec, cid, texts, cards, gates, errors = prepare(home, spec_arg)
    folder = home / "cohorts" / cid
    res = result(cid, folder, False, gates, cards, None, errors)
    if not res["ok"]:
        return res
    tmp = home / "cohorts" / f".{cid}.tmp"
    try:
        if tmp.exists():
            shutil.rmtree(tmp)  # a stale temp folder from an interrupted build of this id
        tmp.mkdir(parents=True)
        (tmp / "README.md").write_text(texts["charter"], encoding="utf-8")
        (tmp / "STANCE-MESSAGE.txt").write_text(texts["stance"], encoding="utf-8")
        (tmp / "KERNEL.txt").write_text(texts["kernel"], encoding="utf-8")
        (tmp / "FEEDBACK.md").write_text(feedback_snapshot(home, spec["topics"]), encoding="utf-8")
        packet = {"schema": "research-desk.packet/v1", "commission_id": cid, "built_at": now_utc(),
                  "template_version": load_limits()["template_version"], "spec": spec}
        (tmp / "PACKET.json").write_text(json.dumps(packet, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        if spec["carry_baseline_from"]:
            shutil.copyfile(home / "cohorts" / spec["carry_baseline_from"] / "BASELINE.json", tmp / "BASELINE.json")
        if folder.exists():
            shutil.rmtree(tmp)
            return {**res, "ok": False, "errors": [{"code": "folder_exists", "message": f"{folder} exists"}]}
        tmp.rename(folder)
    except OSError as e:
        shutil.rmtree(tmp, ignore_errors=True)
        return {**res, "ok": False, "errors": [{"code": "filesystem", "message": str(e)}]}
    return {**res, "written": True}


def feedback_snapshot(home: Path, topics: list[str]) -> str:
    """Preserve feedback verbatim for review; never pretend interpretation is automatic."""
    lines = ["# Operator feedback at packet build", "",
             "At kickoff, check for newer feedback and apply known direction to the plan and affected briefs. "
             "Keep unavailable answers or images pending. This snapshot is not an application receipt.", ""]
    for topic in topics:
        root = home / "topics" / topic
        lines += [f"## {topic}", ""]
        found = False
        feedback = root / "feedback"
        for path in sorted(feedback.rglob("*")) if feedback.is_dir() else []:
            if path.is_file() and path.suffix.lower() in (".md", ".json", ".txt"):
                found = True
                lines += [f"### {path.relative_to(root)}", "", path.read_text(encoding="utf-8"), ""]
        for path in (root / "INBOX.md", root / "history" / "INBOX.md"):
            for entry in inbox.entries(path)[1]:
                if entry["from"] == "operator" and entry["kind"] in ("answer", "feedback", "priority", "clarification"):
                    found = True
                    lines += [f"### {path.relative_to(root)} · {entry['stamp']}", "", entry["raw"].strip(), ""]
        for path in sorted((root / "history").glob("OPERATOR-ANSWERS*.md")):
            found = True
            lines += [f"### {path.relative_to(root)}", "", path.read_text(encoding="utf-8"), ""]
        plan = root / "work" / "README.md"
        if plan.is_file():
            lines += [f"Current plan: `{plan}`.", ""]
        if not found:
            lines += ["No retained feedback entries found at build. Check Hub reports at kickoff.", ""]
    return "\n".join(lines)


def read_opt(path: Path) -> str | None:
    try:
        return path.read_text(encoding="utf-8", errors="replace")
    except OSError:
        return None


def check_cards(home: Path, charter: str, topics: list[str]) -> list[dict]:
    cards = []
    heads = list(CARD_HEADING.finditer(charter))
    sections = [charter[h.start(): heads[i + 1].start() if i + 1 < len(heads) else len(charter)] for i, h in enumerate(heads)]
    for sec in sections:
        m = re.search(r"topics/([A-Za-z0-9][A-Za-z0-9._-]*)/(?:MISSION\.md|`)", sec)
        if not m:
            continue
        topic = m.group(1)
        mode = re.search(r"mode `([a-z-]+)`", sec)
        rf = re.search(r"Read first:\*\*\s*`?([^`\s]+)", sec)
        order = None
        path = home / "topics" / topic / "MISSION.md"
        labels = {"operator": ORDER_LABEL, "plan": PLAN_LABEL, "mission": CHOICE_LABEL, "contract": CONTRACT_LABEL}
        source = next((k for k, label in labels.items() if label in sec), None)
        if source:  # a card built from templates/: its list, not the notes, is the order
            listed = sec.split(labels[source], 1)[1].split("\n\n", 1)[0]
            order = re.findall(r"^  \d+\. \*\*([A-Za-z0-9_-]+)\*\*", listed, re.MULTILINE)
        elif path.is_file():  # an older card: mission workstream IDs in order of first mention
            ids = [w.ident for w in mc.check_mission(topic, path).workstreams]
            first = {i: m.start() for i in ids
                     if (m := re.search(rf"(?<![A-Za-z0-9]){re.escape(i)}(?![A-Za-z0-9])", sec))}
            order = sorted(first, key=first.get)
        cards.append({"topic": topic, "mode": mode.group(1) if mode else None, "order": order,
                      "order_source": source, "read_first": rf.group(1) if rf else None})
    if not cards:
        cards = [{"topic": t, "mode": None, "order": None, "order_source": None, "read_first": None} for t in topics]
    return cards


def cmd_check(home: Path, cid: str) -> dict:
    folder = home / "cohorts" / cid
    if not NAME.fullmatch(cid) or not folder.is_dir():
        return result(cid, folder, errors=[{"code": "not_found", "message": f"{folder} is not a commission folder"}])
    limits = load_limits()
    texts = {"charter": read_opt(folder / "README.md"), "stance": read_opt(folder / "STANCE-MESSAGE.txt"),
             "kernel": read_opt(folder / "KERNEL.txt")}
    errors = [{"code": "missing_file", "message": f"{name} file is missing"} for name, t in texts.items() if t is None]
    gates, gate_errors = gate(texts, limits, home, cid)
    packet = read_opt(folder / "PACKET.json")
    topics: list[str] = []
    if packet:
        try:
            stored = json.loads(packet)
            spec = stored["spec"]
            topics = list(spec["topics"])
            if spec.get("closeout") is not None:
                if spec["closeout"] != closeout.CLOSEOUT or stored.get("commission_id") != cid:
                    raise ValueError("closeout contract or commission identity differs")
                targets = closeout.validate_targets(spec.get("landing_targets"), spec["topics"], contracted=True)
                for target in targets.values():
                    closeout.verifier_file(home, target)
                if spec.get("order") != {topic: [target["id"]] for topic, target in targets.items()}:
                    raise ValueError("packet order differs from the evidence contract")
        except ValueError as exc:
            errors.append({"code": "invalid_packet", "message": f"PACKET.json: {exc}"})
        except (KeyError, TypeError):
            errors.append({"code": "invalid_packet", "message": "PACKET.json is not research-desk.packet/v1"})
    if not topics:
        for t in re.findall(r"topics/([a-z0-9][a-z0-9._-]*)/MISSION\.md", texts["charter"] or ""):
            if t not in topics:
                topics.append(t)
    mission_errors = []
    for t in topics:
        path = home / "topics" / t / "MISSION.md"
        if not path.is_file():
            mission_errors.append({"code": "unknown_topic", "message": f"{t}: topics/{t}/MISSION.md does not exist"})
            continue
        mission_errors += [{"code": "mission_error", "message": f"{t}: {e}"} for e in mc.check_mission(t, path).errors]
    gates.append({"name": "missions", "value": len({e["message"].split(":", 1)[0] for e in mission_errors}),
                  "limit": 0, "ok": not mission_errors})
    cards = check_cards(home, texts["charter"] or "", topics)
    return result(cid, folder, False, gates, cards, None, errors + gate_errors + mission_errors)


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name in ("preview", "build"):
        p = sub.add_parser(name)
        p.add_argument("--home", type=Path, required=True)
        p.add_argument("--spec", required=True, help="spec JSON file, or - for stdin")
    p = sub.add_parser("check")
    p.add_argument("--home", type=Path, required=True)
    p.add_argument("commission_id")
    args = ap.parse_args(argv)
    home = args.home.expanduser().absolute()
    try:
        repo = REPO.resolve()
        if home.is_relative_to(REPO) or home.resolve().is_relative_to(repo):
            raise Fail("filesystem", f"research home must be outside the repository checkout: {home}", 3)
        if not (home / "topics").is_dir() or not (home / "cohorts").is_dir():
            raise Fail("filesystem", f"{home} is not a research home (needs topics/ and cohorts/)", 3)
        if args.cmd == "preview":
            res = cmd_preview(home, args.spec)
        elif args.cmd == "build":
            res = cmd_build(home, args.spec)
        else:
            res = cmd_check(home, args.commission_id)
    except Fail as f:
        res = result(None, None, errors=[{"code": f.code, "message": f.message}])
    except OSError as e:
        res = result(None, None, errors=[{"code": "filesystem", "message": str(e)}])
    print(json.dumps(res, indent=2, ensure_ascii=False))
    return exit_code(res)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
