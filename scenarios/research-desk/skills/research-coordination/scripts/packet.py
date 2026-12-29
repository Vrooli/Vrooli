#!/usr/bin/env python3
"""Build, preview and check research commission packets.

Usage:
  packet.py preview --home DIR --spec FILE|-     render in memory; print the result with texts
  packet.py build   --home DIR --spec FILE|-     render, gate, write cohorts/<id>/ atomically
  packet.py check   --home DIR COMMISSION_ID     gate an existing packet folder; write nothing

A packet is the charter (README.md), STANCE-MESSAGE.txt, KERNEL.txt and PACKET.json, rendered
from ../templates/ and gated by ../templates/limits.json. Cards come from each topic's model: a
build runs `model.py collect` then `status`, plans the window (`model.plan`: whole owner shares of
the allowance for the top-ranked open workstreams, or the operator's order), certifies the plan with
Lean and records it in PACKET.json `plan`; every other open workstream carries over. Prints one JSON object
(schema research-packet-result/v1). Exit 0 ok; 1 a gate failed; 2 invalid spec, unknown topic
or mission error; 3 filesystem error or folder exists. Contract:
scenarios/research-desk/docs/reference/FILE-CONTRACT.md §2.
"""

from __future__ import annotations

import argparse
import datetime as dt
import graphlib
import hashlib
import json
import re
import shlex
import shutil
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parent
sys.dont_write_bytecode = True  # the desk runs this inside the repository; leave no __pycache__
sys.path.insert(0, str(SCRIPTS))
import mission_check as mc  # noqa: E402
import model  # noqa: E402
import model_verify  # noqa: E402
from model_collectors import _shared as shared  # noqa: E402
import result_contract as result_contracts  # noqa: E402
import landing as landing_owner  # noqa: E402
import inbox  # noqa: E402
import needs_you  # noqa: E402
import closeout  # noqa: E402

SKILL = SCRIPTS.parent
TEMPLATES = SKILL / "templates"
REPO = SKILL.parents[3]
PATHS = {
    "footprint": SCRIPTS / "footprint.py",
    "topic_health": SCRIPTS / "topic_health.py",
    "supervision": SKILL / "references" / "supervision.md",
    "supervision_query": SCRIPTS / "supervision.py",
    "inbox": SCRIPTS / "inbox.py",
    "needs_you": SCRIPTS / "needs_you.py",
    "adaptive_research": SKILL.parent / "adaptive-research" / "SKILL.md",
    "review_briefs": TEMPLATES / "review-briefs.md",
    "operator_attention": SKILL / "references" / "operator-attention.md",
    "owner_brief": TEMPLATES / "owner-brief.md",
    "model": SCRIPTS / "model.py",
    "model_checks": SCRIPTS / "model_checks.py",
    "deliverable_records": REPO / "tools/deliverable-records/deliverable_records.py",
    "rules": REPO / "docs/agent-system/RULES.md",
    "effort_anatomy": REPO / "scenarios/prompt-manager/store/skills/packs/core/effort-diagnosis/scripts/effort_anatomy.py",
}
SPEC_KEYS = {
    "topics", "allowance_hours", "emphasis", "stance_quotes", "supervisor_model", "supervisor_effort",
    "owner_model_tier", "run_alongside", "read_first", "supersedes", "carry_baseline_from", "slug", "window",
    "order", "card_notes", "landing_targets", "closeout", "manager_runtime", "manager_runner", "handoffs",
}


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


def bind_dimension_landing_targets(home: Path, topics: list[str], targets: object,
                                   *, contracted: bool) -> tuple[object, bool]:
    """Derive exact packet verifier targets from selected model-owned dimension rules."""
    scopes: dict[tuple[str, str], set[str]] = {}
    for topic in topics:
        topic_model = model.Topic(home, topic)
        if topic_model.problems:
            raise ValueError(f"{topic}: model is invalid: {'; '.join(topic_model.problems)}")
        dimensions = topic_model.model.get("dimensions", [])
        if not isinstance(dimensions, list) or any(not isinstance(row, dict) for row in dimensions):
            raise ValueError(f"{topic}: model dimensions must be objects")
        definitions = {dimension["id"]: dimension for dimension in dimensions}
        for stream in topic_model.model["workstreams"]:
            for ident in stream.get("dimensions", []):
                role = result_contracts.dimension_role(topic, stream, definitions[ident])
                if role is not None:
                    scopes.setdefault((topic, stream["id"]), set()).add(role)
    if not scopes:
        return targets, False

    if contracted:
        streams_by_topic: dict[str, set[str]] = {}
        for topic, stream in scopes:
            streams_by_topic.setdefault(topic, set()).add(stream)
        if any(len(streams) != 1 for streams in streams_by_topic.values()):
            topic = next(topic for topic, streams in streams_by_topic.items() if len(streams) != 1)
            raise ValueError(f"{topic}: the closeout receipt contract supports one landing workstream per topic")

    supplied = targets if targets is not None else []
    if not isinstance(supplied, list):
        raise ValueError("landing_targets must be a list")
    merged = list(supplied)
    existing_by_scope = {}
    for row in supplied:
        if isinstance(row, dict) and isinstance(row.get("topic"), str):
            scope = (row["topic"], row.get("id"))
            if scope in existing_by_scope:
                continue  # validate_targets reports the duplicate with its regular contract error
            existing_by_scope[scope] = row

    for (topic, stream), _roles in scopes.items():
        topic_model = model.Topic(home, topic)
        definition = next((row for row in topic_model.model["workstreams"] if row["id"] == stream), None)
        mission = mc.check_mission(topic, home / "topics" / topic / "MISSION.md")
        mission_stream = next((row for row in mission.workstreams if row.ident == stream), None)
        if definition is None or mission_stream is None:
            raise ValueError(f"{topic}/{stream}: dimension owner is not a current model workstream")
        landing_contract = closeout.workstream_landing(home, topic, stream)
        if not landing_contract:
            raise ValueError(f"{topic}/{stream}: canonical LANDING.json is missing or invalid")
        # Resolve through the same pinned owner used by the frozen result contract.
        role_bindings = [landing_owner.resolve_dimension_binding(home, topic, stream, role)
                         for role in sorted(_roles)]
        verifier_path = role_bindings[0]["verifier_path"]
        verifier_sha = role_bindings[0]["verifier_sha256"]
        if any((row["verifier_path"], row["verifier_sha256"]) != (verifier_path, verifier_sha)
               for row in role_bindings):
            raise ValueError(f"{topic}/{stream}: dimension roles do not share one pinned landing verifier")
        derived = {
            "topic": topic, "id": stream, "destination": mission_stream.destination,
            "next_task": landing_contract["next_task"], "owner": landing_contract["owner"],
            "evidence_path": landing_contract["evidence_path"], "landing_test": landing_contract["landing_test"],
            "midpoint": landing_contract["midpoint"],
            "verification": {"path": verifier_path, "sha256": verifier_sha},
        }
        if contracted:
            derived["portfolio_gate"] = landing_contract["portfolio_gate"]
        prior = existing_by_scope.get((topic, stream))
        if prior is not None:
            if prior != derived:
                raise ValueError(f"{topic}/{stream}: supplied landing target differs from the frozen dimension owner target")
        else:
            if contracted and any(isinstance(row, dict) and row.get("topic") == topic for row in merged):
                raise ValueError(f"{topic}/{stream}: the closeout receipt contract supports one landing workstream per topic")
            merged.append(derived)
    return merged, True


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
    if "handoffs" not in raw:
        del spec["handoffs"]
    if spec["manager_runtime"] not in (None, "agent-manager"):
        raise bad("manager_runtime must be agent-manager or null")
    if spec["manager_runner"] is None:
        del spec["manager_runner"]
    elif spec["manager_runner"] != "opencode" or spec["manager_runtime"] != "agent-manager":
        raise bad("manager_runner requires opencode with manager_runtime=agent-manager")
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
    for key, what in (("read_first", "an absolute path"), ("order", "a list of workstream ids"), ("card_notes", "text")):
        spec[key] = spec[key] or {}
        if not isinstance(spec[key], dict):
            raise bad(f"{key} must map topic to {what}")
        if strays := [t for t in spec[key] if t not in topics]:
            raise bad(f"{key} names {strays[0]!r}, which is not a selected topic")
    for t, p in spec["read_first"].items():
        if not isinstance(p, str) or not p.startswith("/") or not Path(p).is_file() \
                or not Path(p).resolve().is_relative_to(home.resolve()):
            raise bad(f"read_first for {t} must be an existing file under {home}: {p}")
    contract = spec["closeout"]
    if contract is not None and contract != closeout.CLOSEOUT:
        raise bad(f"closeout must be {closeout.CLOSEOUT!r} or null")
    owner_targets = False
    if spec["manager_runtime"] == "agent-manager":
        try:
            spec["landing_targets"], owner_targets = bind_dimension_landing_targets(
                home, topics, spec["landing_targets"], contracted=bool(contract))
        except (OSError, ValueError, TypeError, model.UsageError) as exc:
            raise bad(f"managed dimension landing binding: {exc}") from exc
    if contract or spec["landing_targets"] is not None:
        try:
            targets = closeout.validate_targets(spec["landing_targets"], topics, contracted=bool(contract),
                                                require_all=bool(contract) or not owner_targets)
            for target in targets.values():
                if target.get("verification") is not None:
                    closeout.verifier_file(home, target)
        except (TypeError, ValueError) as exc:
            raise bad(str(exc)) from exc
        if contract:
            exact_order = {topic: [row["id"]] for topic, row in targets.items()}
            if spec["order"] and spec["order"] != exact_order:
                raise bad("order must match the exact closeout target for every topic")
            spec["order"] = exact_order
    for t, ids in spec["order"].items():
        if not isinstance(ids, list) or not 1 <= len(ids) <= lim["ordered_workstreams_max"] or len(set(ids)) != len(ids):
            raise bad(f"order for {t} must list 1-{lim['ordered_workstreams_max']} distinct workstream ids")
        live = [w.ident for w in mc.check_mission(t, home / "topics" / t / "MISSION.md").workstreams if w.status in mc.LIVE]
        for i in ids:
            if i not in live:
                raise bad(f"order for {t} names {i!r}, which is not an open or active workstream "
                          f"(live: {', '.join(live) or 'none'})")
    for t, text in spec["card_notes"].items():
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


def validate_handoffs(spec: dict, plan: dict) -> None:
    """Bind dependencies to selected rows and the same frozen gates that model_checks runs."""
    handoffs = spec.get("handoffs", [])
    if not isinstance(handoffs, list):
        raise ValueError("handoffs must be a list")
    if not handoffs:
        return
    rows = {}
    for row in plan["rows"]:
        key = (row["topic"], row["ws"])
        if key in rows:
            raise ValueError(f"handoffs require unique planned rows: {key}")
        rows[key] = row
    release_owners = {}
    graph = graphlib.TopologicalSorter()
    edges = set()
    for index, item in enumerate(handoffs):
        label = f"handoffs[{index}]"
        if not isinstance(item, dict) or set(item) != {"topic", "producer", "consumers", "checks"}:
            raise ValueError(f"{label} requires exactly topic, producer, consumers and checks")
        topic, producer = item["topic"], item["producer"]
        if not isinstance(topic, str) or topic not in spec["topics"] or not isinstance(producer, str) or (topic, producer) not in rows:
            raise ValueError(f"{label} requires a planned producer in the named topic")
        filename = f"{topic}--{producer}.json"
        if release_owners.setdefault(filename, (topic, producer)) != (topic, producer):
            raise ValueError(f"{label} producers share the same handoff filename: {filename}")
        for field in ("consumers", "checks"):
            ids = item[field]
            if (not isinstance(ids, list) or not ids or not all(isinstance(i, str) and i.strip() for i in ids)
                    or len(set(ids)) != len(ids)):
                raise ValueError(f"{label}.{field} requires a nonempty list of distinct ids")
        for consumer in item["consumers"]:
            if (topic, consumer) not in rows:
                raise ValueError(f"{label} consumer {topic}/{consumer} is not planned")
            edge = (topic, producer, consumer)
            if edge in edges:
                raise ValueError(f"{label} repeats edge {edge}")
            edges.add(edge)
            graph.add((topic, consumer), (topic, producer))
        gates = rows[topic, producer]["result_contract"]["quality_gates"]["checks"]
        for ident in item["checks"]:
            matches = [g for g in gates if g["id"] == ident]
            if len(matches) != 1:
                raise ValueError(f"{label} missing or ambiguous check {topic}/{producer}/{ident}")
            gate = matches[0]
            targets, method = gate["targets"], gate["method"]
            runnable = (method["kind"] == "command" and isinstance(method.get("command"), str) and method["command"].strip()
                        or method["kind"] == "results" and isinstance(method.get("rule"), dict) and method["rule"])
            if (gate["state"] != "known" or not runnable or not isinstance(targets, list) or not targets
                    or not all(isinstance(t, str) and t.strip() for t in targets) or len(set(targets)) != len(targets)):
                raise ValueError(f"{label} requires a runnable check with distinct targets: {topic}/{producer}/{ident}")
    try:
        graph.prepare()
    except graphlib.CycleError as exc:
        raise ValueError(f"handoffs contain a cycle: {exc.args[1]}") from exc


def handoff_dependencies(spec: dict, topic: str, consumer: str | None = None) -> dict[str, list[str]]:
    """Each producer publishes once for all its consumers. Retain check order and remove duplicates."""
    required = {}
    for item in spec.get("handoffs", []):
        if item["topic"] == topic and (consumer is None or consumer in item["consumers"]):
            required.setdefault(item["producer"], []).extend(item["checks"])
    return {producer: list(dict.fromkeys(checks)) for producer, checks in required.items()}


HANDOFF_HEADER = "   Require every incoming handoff for each consumer."


def handoff_instructions(home: Path, cid: str, spec: dict) -> str:
    if not spec.get("handoffs"):
        return ""
    lines = [HANDOFF_HEADER + " A producer publishes only when all its listed checks pass."]
    for item in spec["handoffs"]:
        lines.append(f"   - {item['topic']} · {item['producer']} → {', '.join(item['consumers'])} · {', '.join(item['checks'])}")
    for topic in spec["topics"]:
        for producer, checks in handoff_dependencies(spec, topic).items():
            command = ["python3", "-I", str(PATHS["model_checks"]), "handoff", "--home", str(home),
                       "--commission", cid, "--topic", topic, "--ws", producer]
            for ident in checks:
                command.extend(["--check", ident])
            lines.append(f"   - `{shlex.join(command + ['--json'])}`")
    return "\n" + "\n".join(lines)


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


def mission_facts(text: str, tplan: dict, others: dict[str, int], cap: int, *, contracted=False) -> list[str]:
    """What carries over and what the mission states that the manager checks a card against."""
    lines = []
    if (tplan["carried"] or tplan["later"]) and not contracted:
        lines.append("- **Carries over** (first ready after a slot opens): "
                     + ", ".join(c["ws"] for c in tplan["carried"])
                     + (f"{'; then ' if tplan['carried'] else ''}Later: {', '.join(tplan['later'])}" if tplan["later"] else ""))
    filing, existing = [], {}
    for row in tplan["rows"]:
        for ask in row["asks"]:
            description = ask["what"]
            if bright_line := ask.get("bright_line"):
                description += f" ({bright_line})"
            ref = ask.get("ref")
            if state := ask.get("decision_state"):
                workstreams = existing.setdefault((ref, state), {}).setdefault(description, [])
                if ask["ws"] not in workstreams:
                    workstreams.append(ask["ws"])
            elif bright_line:
                filing.append(f"{ask['ws']}: {description}" + (f" — decision `{ref}`" if ref else ""))
    if filing:
        lines.append("- **Needs you** (check named decisions in the topic before filing; continue independent work): "
                     f"{'; '.join(filing)}.")
    if existing:
        decisions = []
        for (ref, state), holds in existing.items():
            details = "; ".join(f"{', '.join(streams)}: {hold}" for hold, streams in holds.items())
            decisions.append(f"`{ref}` ({state}) — {details}")
        lines.append("- **Existing decisions** (use the topic's work view for delivery, answers and effects): "
                     + "; ".join(decisions) + ".")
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


# ---------------------------------------------------------------- the window plan

OWNERS_MAX = 5  # eight threads: the manager, owners, and at least two left for reviewers and workers


def owner_split(workstreams: list[int]) -> list[int]:
    """Owners per card: one per card, then one more per open workstream, round-robin, up to OWNERS_MAX."""
    split = [1] * len(workstreams)
    while sum(split) < OWNERS_MAX:
        grow = [i for i, n in enumerate(workstreams) if split[i] < n]
        if not grow:
            break
        split[min(grow, key=lambda i: split[i])] += 1
    return split


def owner_name(ws: str, topic: str = "", shared_ids: set[str] = frozenset()) -> str:
    """The owner thread's name, which the collectors attribute hours by (model_collectors/_shared.py): the workstream
    ID, after the topic key when another of the commission's topics shares the ID (`scryr_engine_se1_owner`)."""
    key = f"{shared.topic_key(topic)}_" if shared.norm(ws) in shared_ids else ""
    return f"{key}{shared.norm(ws)}_owner"


def commission_shared_ids(home: Path, topics: list[str]) -> set[str]:
    """Workstream IDs (normalized) that two or more of the commission's topics define."""
    ids = {}
    for topic in topics:
        try:
            ids[topic] = shared.workstream_ids(model.Topic(home, topic).model)
        except model.UsageError:
            continue
    return shared.shared_ids(ids)


def link_existing_decisions(rows, topic_dir):
    """Keep holds attached to the topic records already covering their decision."""
    asks = [ask for row in rows for ask in row["asks"] if ask.get("ref")]
    if not asks:
        return
    try:
        pending = {item["id"]: item for item in needs_you.parse(
            needs_you.read(topic_dir / "DECISIONS.md"), "Needs you")[0]}
        archived = set(re.findall(r"(?m)^## ([A-Z0-9][A-Z0-9_-]{0,127}) — settled \d{4}-\d{2}-\d{2}$",
                                  needs_you.read(topic_dir / "history" / "DECISIONS.md")))
        answers = needs_you.inbox_answers(topic_dir)
        research = topic_dir.parent.parent
        commissions = []
        for folder in (research / "cohorts").glob("*"):
            if folder.is_dir():
                commission = needs_you.Commission(folder, research)
                if topic_dir.name in commission.topics:
                    commissions.append(commission)
    except (OSError, UnicodeError):
        for ask in asks:
            ask["decision_state"] = "source unavailable"
        return
    for ask in asks:
        ref = ask["ref"]
        answered = any(needs_you.names(body, ref) for body in answers) or any(ref in c.answers for c in commissions)
        if (ref in archived and ref not in pending) or answered:
            ask["decision_state"] = "answer or settlement recorded"
        elif ref in pending:
            ask["decision_state"] = "filed"


def plan_row(topic: str, tm: model.Topic, w: dict, defn: dict, tdir: Path, hours, move: str | None, why: str, blockers: list[dict],
             shared_ids: set[str] = frozenset()) -> dict:
    """One planned workstream with its next move, gaps and operator decisions."""
    brief = defn.get("brief") or f"work/{w['id']}/BRIEF.md"
    return {"topic": topic, "ws": w["id"], "owner": owner_name(w["id"], topic, shared_ids), "hours": hours, "shape": w["shape"],
            "move": move, "why": why, "urgency": model.urgency(w["pace"], dt.datetime.now(dt.timezone.utc).date().toordinal()), "needed_by": w["pace"]["needed_by"],
            "brief": str(tdir / brief) if (tdir / brief).is_file() else None, "showcase": " ".join(defn.get("showcase", "").split()),
            "result_contract": result_contracts.snapshot(tm, w, defn),
            "gaps": [g["what"] for g in w["gaps"] if g["owner"] == w["id"]],
            "prerequisites": [{"owner": b["owner"], "what": b["what"]} for b in blockers
                              if b["owner"] not in {"operator", w["id"]}],
            "asks": [{"ws": w["id"], "what": b["what"],
                      **({"bright_line": b["bright_line"]} if b.get("bright_line") else {}),
                      **({"ref": b["ref"]} if b.get("ref") else {})} for b in blockers
                     if b["owner"] == "operator" and (b.get("bright_line") or b.get("ref"))]}


def carried_row(topic: str, tm: model.Topic, status_row: dict, definition: dict, **extra) -> dict:
    """Freeze the model contract for a carry that may receive work during this commission."""
    return {"topic": topic, "ws": definition["id"], **extra,
            "result_contract": result_contracts.snapshot(tm, status_row, definition)}


def refresh(home: Path, topics: list[str]) -> list[dict]:
    """`model.py collect`, then `status`, for each topic, concurrently (each status runs Lean): readings current and
    STATUS.json written before the plan reads them. A failed collector or unavailable Lean is a warning; a status
    Lean refuses is an error."""
    def one(topic: str) -> list[dict]:
        args = argparse.Namespace(topic=topic)
        out = []
        try:
            _, collected = model.cmd_collect(home, args)
            _, status = model.cmd_status(home, args)
        except model.UsageError:
            return []  # no model: mission_check names it
        out += [{"code": "collector_failed", "warning": True, "message": f"{topic}: collector {r['collector']}: {r['error']}"}
                for r in collected.get("results", []) if r["error"]]
        for t in status["topics"]:
            cert = t.get("certificate")
            if cert == "refused":
                out.append({"code": "status_refused", "message": f"{topic}: Lean refused the status: {'; '.join(t['failing']) or 'see model.py status'}"})
            elif cert == "unverified":
                out.append({"code": "lean_unavailable", "warning": True, "message": f"{topic}: status written without a Lean certificate"})
        return out
    with ThreadPoolExecutor(max_workers=len(topics)) as pool:
        return [e for errs in pool.map(one, topics) for e in errs]


def window_plan(home: Path, spec: dict, reports: dict[str, mc.TopicReport], *, certify: bool) -> tuple[dict, list[dict]]:
    """The window's plan, per card: whole owner shares of the allowance for the top-ranked open workstreams
    (`model.py plan`), or the operator's order or the evidence contract when the spec gives one. Every other open
    workstream carries over unchanged. Returns the plan PACKET.json records and its errors."""
    allowance, errors, cards, summaries = spec["allowance_hours"], [], [], {}
    shared_ids = commission_shared_ids(home, spec["topics"])
    wants = [len(spec["order"].get(t) or []) or sum(w.status in mc.LIVE for w in reports[t].workstreams)
             for t in spec["topics"]]
    for topic, owners in zip(spec["topics"], owner_split(wants)):
        tdir = home / "topics" / topic
        try:
            tm, status, _ = model.compute(home, topic, certify=False)
        except model.UsageError:
            status = None
        if status is None:  # mission_check names why; the card has nothing to plan
            cards.append({"topic": topic, "owners": 0, "source": None, "rows": [], "carried": [], "later": [], "certificate": None})
            continue
        defs, rows_by_id = {w["id"]: w for w in tm.model["workstreams"]}, {w["id"]: w for w in status["workstreams"]}
        blockers = lambda wid: defs[wid].get("blocked_by", []) + tm.model.get("blocked_by", [])  # noqa: E731
        open_ids = [w.ident for w in reports[topic].workstreams if w.status in mc.LIVE]
        order, certificate = spec["order"].get(topic), None
        if order:
            chosen = [rows_by_id[i] for i in order[:owners]]
            rows = [plan_row(topic, tm, w, defs[w["id"]], tdir, allowance, w["next"]["move"], w["next"]["why"], blockers(w["id"]),
                             shared_ids) for w in chosen]
            carried = [carried_row(topic, tm, rows_by_id[i], defs[i], move=rows_by_id[i]["next"]["move"])
                       for i in order[owners:] + [i for i in open_ids if i not in order]]
            source = "contract" if spec.get("closeout") else "operator"
        else:
            p = model.plan(home, [topic], owners * allowance, owners)
            rows = [plan_row(topic, tm, rows_by_id[r["ws"]], defs[r["ws"]], tdir, r["hours"], r["move"], r["why"], blockers(r["ws"]),
                             shared_ids) for r in p["rows"]]
            carried = [carried_row(topic, tm, rows_by_id[r["ws"]], defs[r["ws"]], move=r["move"],
                                   remaining_h=r["remaining_h"]) for r in p["unselected"]]
            source, summaries[topic] = "plan", p["summary"]
        link_existing_decisions(rows, tdir)
        if not rows and not reports[topic].retired:
            errors.append({"code": "empty_plan", "message": f"{topic}: the plan chose no workstream: "
                           + ("none open has size left" if open_ids else "none is open; add work with an architect pass "
                              "or record the topic's retirement in model/MODEL.json")})
        cards.append({"topic": topic, "owners": len(rows), "source": source, "rows": rows, "carried": carried,
                      "later": [x.ident for x in reports[topic].later], "certificate": certificate})
    if certify and summaries:  # each card's allocation, re-derived by Lean (planValid), concurrently
        with ThreadPoolExecutor(max_workers=len(summaries)) as pool:
            receipts = dict(zip(summaries, pool.map(model_verify.receipt, summaries.values())))
        for card in cards:
            card["certificate"] = receipts.get(card["topic"])
            if card["certificate"] and card["certificate"]["status"] == "refused":
                errors.append({"code": "plan_refused", "message": f"{card['topic']}: Lean refused the window plan: {card['certificate']['reason']}"})
    rows = [r for c in cards for r in c["rows"]]
    plan = {"schema": "research-desk.packet-plan/v1", "allowance_hours": allowance, "owners": len(rows),
            "hours": sum(r["hours"] for r in rows), "rows": rows,
            "carried": [x for c in cards for x in c["carried"]], "cards": cards}
    return plan, errors


def plan_sentence(plan: dict) -> str:
    n, carried = len(plan["rows"]), len(plan["carried"])
    return (f"this window works on {n} workstream{'s' * (n != 1)} for {plan['hours']:g} owner-hours; "
            f"{carried} carr{'ies' if carried == 1 else 'y'} over")


CONTRACT_LABEL = "- **Workstream** (bound by the evidence contract):"
ORDER_LABEL = "- **Plan** (the operator's order; one owner each, as named):"
PLAN_LABEL = "- **Plan** (`model.py plan`; one owner each, as named):"
LABELS = {"contract": CONTRACT_LABEL, "operator": ORDER_LABEL, "plan": PLAN_LABEL}


def commission_blocks(rep):
    """Why a topic cannot be commissioned now: mission errors, retirement, or every workstream paused by decision."""
    blocks = list(rep.errors)
    if rep.retired:
        blocks.append(f"retired {rep.retired}; reopen it before commissioning")
    blocks += [w for w in rep.warnings if w.startswith("paused:")]
    return blocks


def render_card(n: int, home: Path, cid: str, topic: str, rep: mc.TopicReport, title: str, text: str,
                others: dict[str, int], read_first: str | None, notes: str | None, cap: int, tplan: dict,
                *, contracted=False) -> tuple[str, dict]:
    tdir = home / "topics" / topic
    lists = ", ".join(f"`{p.name}`" for p in list_files(tdir))
    lines = [
        f"### Card {n} — {title} · mode `{rep.mode}`",
        "",
        f"- **Folder:** `{tdir}/` — `MISSION.md`, `model/`{'; list files ' + lists if lists else ''}; run folder `{tdir / 'runs' / cid}/` (create `evidence/` inside it for receipts, captures, logs and generated test outputs).",
    ]
    if read_first:
        lines.append(f"- **Read first:** `{read_first}`")
    lines.append(LABELS.get(tplan["source"], PLAN_LABEL))
    for i, r in enumerate(tplan["rows"], 1):
        move = model.MOVE_LABEL.get(r["move"]) or model.PUSH_LABEL.get(r["shape"], r["move"] or "none")
        line = (f"  {i}. **{r['ws']}** ({r['shape']}, {r['hours']:g} h, `{r['owner']}`): {move}: "
                f"{r['why'].rstrip('.')}." + (f" {r['urgency'].capitalize()}: needed by {r['needed_by']}." if r["urgency"] else ""))
        contract = r["result_contract"]
        line += f"\n     Result contract: `PACKET.json` row `{r['ws']}` · snapshot `{contract['snapshot_sha256']}`."
        # Every gap the workstream owns is its "gather check evidence" work list (an uncalibrated critic, an unfrozen
        # reference tier, a blocker it owns); the evaluator lists unknown readings first, so a cut would drop those.
        gaps = [g for g in r["gaps"] if g.lower() not in r["why"].lower()]  # the why already names one
        if gaps:
            line += f" Also: {'; '.join(gaps)}."
        for dependency in r["prerequisites"]:
            line += f" Requires {dependency['owner']} — {dependency['what']}."
        if contracted and r["showcase"]:
            line += f" Full mission showcase for context: {r['showcase']}"
        lines.append(line + (f" Brief: `{r['brief']}`." if r["brief"] else ""))
    lines += mission_facts(text, tplan, others, cap, contracted=contracted)
    lines.append("- **Feedback:** see `FEEDBACK.md` for open review follow-up and retained operator direction. "
                 f"Read current answers and effects with `research-desk model explain --topic {topic} --focused`.")
    if notes:
        lines += ["", "Operator's notes for this card, verbatim:", "", notes.strip("\n")]
    card = {"topic": topic, "mode": rep.mode, "order": [r["ws"] for r in tplan["rows"]],
            "order_source": tplan["source"], "read_first": read_first, "clause_cap": cap}
    return "\n".join(lines) + "\n", card


# ---------------------------------------------------------------- texts


def quote_text(q: str) -> str:
    q = q.strip()
    return q if q[:1] in "\"“" else f"\"{q}\""


def kernel_excerpt(quotes: list[str], budget: int) -> str:
    """The operator's words for the kernel: the first quote, in the spec's order, that fits whole; else the first
    whole sentence that fits (the operator's own "..." is inside a sentence, never its end); a cut is the last resort."""
    texts = [" ".join(q.strip().strip("\"“”").split()) for q in quotes]
    for text in texts:
        if len(text) <= budget:
            return text.rstrip(".")
    for text in texts:
        for part in re.split(r"(?<=[^.][.!?])\s+", text):
            if 0 < len(part) <= budget:
                return part.rstrip(".")
    return texts[0][: max(budget - 3, 0)].rsplit(" ", 1)[0] + "..."


def closeout_instructions(spec, home, cid):
    command = f"python3 -I {SCRIPTS / 'closeout.py'} --home {home}"
    if not spec.get("closeout"):
        return {"closeout_block": "", "closeout_wait": "", "closeout_review": "",
                "closeout_finish": f"\n   Record how it ended: `{command} settle {cid} --receipt <draft.json>` with `status` landed "
                                   "(only when every planned workstream is finished per its model; cite the topic evidence) or incomplete "
                                   "(`owner` and `next`), `reason`, `evidence` paths, `activity_start`, `activity_end` and `recorded_by`.\n  ",
                "closeout_lead": " (30 minutes before allowance end)"}
    targets = "\n".join(
        f"- `{t['topic']}/{t['id']}` → portfolio gate `{t['portfolio_gate']}`. Owner {t['owner']}. "
        f"Next task: {t['next_task'].rstrip('.')}. Evidence: `{t['evidence_path']}`. Landing test: {t['landing_test'].rstrip('.')}."
        for t in spec["landing_targets"]
    )
    return {
        "closeout_block": f"\n## Evidence contract\n\n{targets}\n\n"
                          "Work on these targets only. `PACKET.json` carries their bindings. Use the verified launch "
                          "and packet allowance for the deadline and its hard midpoint. "
                          "Plan an evidence artifact specific to this window and retain the reviewed bytes. "
                          "A negative finding can pass a test for adequate evidence of that finding. "
                          "Record the outcome separately from the test and preserve any outstanding gate. "
                          "Use step 6 before ending this commission.\n",
        "closeout_wait": ", or the hard midpoint before it has been reviewed",
        "closeout_lead": " (one quarter of the allowance before its end, capped at 30 minutes)",
        "closeout_review": f" Stop new work at the hard midpoint. Within 15 minutes run `{command} midpoint {cid} --receipt <draft.json>`. "
                           "The draft is `{\"reviews\":[{\"topic\":\"…\",\"landing_test_result\":\"passed|failed|missing|unknown\"}]}` with one row per topic. "
                           "The writer runs the pinned verifier for tested results. Continue only targets with a passing review.",
        "closeout_finish": f"\n   Run `{command} write {cid} --receipt <draft.json>` before pausing the goal. "
                           "The draft is a `returns` list with one row per topic and fields `topic`, `outcome` "
                           "(positive, negative, partial, unknown), `landing_test_result` (passed, failed, missing, unknown), "
                           "`disposition` (accept, continue, rescope, hold, stop), `owner`, `next_date` (YYYY-MM-DD), `reason`, and the "
                           "workstream's move: `did` (a move word; with `move_reason` when it is not the rule's), which the writer records "
                           "through `model.py move`. A `resolve` draft carries `did` too. "
                           "Use `unknown` for incomplete proof. Positive outcomes require a passing midpoint. "
                           "Use `negative` with `stop` for confirmed findings that end the inquiry.\n  ",
    }


def compose(home: Path, spec: dict, cid: str, cap: int, reports: dict[str, mc.TopicReport],
            plan: dict) -> tuple[dict[str, str], list[dict], list[dict]]:
    """Render charter, stance and kernel from the window plan. Returns texts, cards and mission errors."""
    limits = load_limits()
    errors: list[dict] = []
    cards_md, cards, titles, mission_destinations = [], [], [], []
    contracted = bool(spec.get("closeout"))
    for n, (topic, tplan) in enumerate(zip(spec["topics"], plan["cards"]), 1):
        rep = reports[topic]
        text = (home / "topics" / topic / "MISSION.md").read_text(encoding="utf-8")
        title = mission_title(text, topic)
        errors += [{"code": "mission_error", "message": f"{topic}: {e}"} for e in commission_blocks(rep)]
        others = {t: i for i, t in enumerate(spec["topics"], 1) if t != topic}
        md, card = render_card(n, home, cid, topic, rep, title, text, others, spec["read_first"].get(topic),
                               spec["card_notes"].get(topic), cap, tplan, contracted=contracted)
        cards_md.append(md)
        cards.append(card)
        titles.append(title)
        end_state = re.search(r"^## End state\s*(.*?)(?=^## |\Z)", text, re.MULTILINE | re.DOTALL)
        if end_state:
            mission_destinations.append(" ".join(end_state.group(1).split()).rstrip(" ."))
    folder = home / "cohorts" / cid
    owners = max(plan["owners"], 1)
    managed_child_results = ""
    if spec.get("manager_runtime") == "agent-manager":
        rows = []
        for row in plan["rows"]:
            contract = row["result_contract"]
            schema_file = folder / contract["child_result_schema"]["path"]
            contract_id = f"research:{row['topic']}:{row['ws']}"
            dimension_paths = []
            for dimension in contract["required_result"]["dimensions"]:
                rule = dimension.get("evidence_rule")
                if not isinstance(rule, dict):
                    continue
                role_file = home / "topics" / rule["topic"] / "work" / rule["workstream"] / rule["path"]
                dimension_paths.append(
                    f"  - Dimension {dimension['id']}: write/retain the owner artifact at the exact canonical "
                    f"Research Desk role file {role_file}, then register those same bytes from this active run "
                    "with agent-manager run artifact <exact role-file path> --type validation --json. "
                    "Use that returned artifact ID and SHA-256 in both the dimension row and artifacts list; do not copy, "
                    "reformat or edit the bytes after registration.")
            details = "\n" + "\n".join(dimension_paths) if dimension_paths else ""
            rows.append(f"- {row['topic']}/{row['ws']}: --parent-contract-id {contract_id} "
                        f"--result-schema-file {schema_file}{details}")
        managed_child_results = (
            "## Managed child result protocol\n\n"
            "Include schema path, its role-file instruction from the list below, this protocol and its workstream brief in that child's prompt. Verify schema hash in PACKET.json. "
            "Child registers unchanged evidence while active via `agent-manager run artifact <file> --type validation --json`. "
            "Return one `research-desk.child-result/v2` JSON with `contract_revision_sha256`, `workstream`, "
            "`partition` (check_id/target pairs), `dimension_artifacts` per ID, `artifacts` "
            "(agent-manager-artifact:<artifact_id>, sha256) and `gate_receipts` (refs and hashes or []).\n\n"
            + "\n".join(rows) + "\n"
        )
        owner_launch = (
            "For each ready row start one managed Agent Manager child. "
            "`agent-manager task create --title <topic/workstream> --scope-path <topic folder>`, "
            "then `agent-manager run create --task-id <UUID> --profile-id <role profile UUID> "
            "--parent-run-id <manager UUID> --parent-contract-id <ID> --result-schema-file <absolute path above> "
            f"--idempotency-key {cid}/<topic>/<workstream> "
            "--prompt <workstream brief plus the child protocol above>`. Retain the task UUID and request for retry. "
            f"On exit `research-desk child-result {cid} <child UUID> <contract ID> --json`. "
            "Check partition, bindings and landing outcomes separately. Return gaps to owners."
        )
        if spec.get("manager_runner") == "opencode":
            owner_launch += (
                " If no profile fits use `--role-ref code.research` instead of --profile-id. "
                "Verify runner and model. Keep parent limits and deadline. Reconcile refusals before retry."
            )
    else:
        owner_model_line = ("`model` and `reasoning_effort` omitted (owners inherit this session's model)"
                            if spec["owner_model_tier"] == "inherit" else
                            f"`model` set to `{spec['owner_model_tier']}` and `reasoning_effort` omitted")
        owner_launch = (
            "For each ready row start one native owner with `fork_turns=none` and "
            f"{owner_model_line}. "
            "Name every agent you start `<workstream id>_<role>` in lower case (`nb4_owner`, `nb4_reader_a`, "
            "`av8_review`), after the topic slug in the same form when another card's topic shares the ID "
            "(`scryr_engine_se1_owner`, as the plan names it); one workstream ID per name so the collectors "
            "attribute hours by it."
        )
    quotes = [quote_text(q) for q in spec["stance_quotes"]]
    emphasis = spec["emphasis"].strip()
    sentence = plan_sentence(plan)
    values = {
        "setpoint": (f"test the {len(plan['rows'])} bound workstream targets within {spec['allowance_hours']} h and record the observed result."
                     if contracted else f"{sentence[0].upper()}{sentence[1:]}; owners take each workstream's next move and record it."),
        "plan_sentence": sentence,
        "title": f"Research commission {cid} — {' · '.join(titles)}",
        "commission_id": cid,
        "managed_child_results": managed_child_results,
        "owner_launch": owner_launch,
        "handoff_instructions": handoff_instructions(home, cid, spec),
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
        "allowance_hours": str(spec["allowance_hours"]),
        "cards": "\n".join(cards_md),
        "owner_count": str(owners),
        "held_slots": str(owners + 1),
        "slots": str(8 - owners - 1),
        "supervisor_model": "OpenCode via code.research" if spec.get("manager_runner") else spec["supervisor_model"],
        "supervisor_effort": "resource default" if spec.get("manager_runner") else spec["supervisor_effort"],
        "review_wait": (
            "Use the engine goal loop when available. Do ready work before waiting. "
            "For an idle OpenCode manager use step 2.5."
            if spec.get("manager_runner") else
            "Respect wind-down lead. Before ending, call `arm_managed_review_timer` without arguments. "
            "Only `park_confirmed` with its exact `review-timer` await receipt transfers the wait to Agent Manager. "
            "`no_pending` returns control with the native goal active. `unknown` or `failure` does not authorize waiting. "
            "Report uncertainty and recheck the schedule."
            if spec["manager_runtime"] == "agent-manager" else
            "Use `wait_agent` with running owners (at most 1200000 ms), or a bounded clock wait below its minimum."
        ),
        "review_end_turn": (
            "When only a scheduled review remains, run "
            f"`{shlex.join(['python3', '-I', str(PATHS['supervision_query']), 'arm-review', '--home', '.', '--goal-home', str(home)])}`. "
            "Only `park_confirmed` transfers the wait to Agent Manager. End the turn then. "
            "On `review_due` review now. Otherwise reconcile the run and schedule before retry. "
            "Never spend continuation turns polling."
            if spec.get("manager_runner") else
            "Apply step 2.2 before ending the turn."
            if spec["manager_runtime"] == "agent-manager" else "End your turn."
        ),
        "owner_model_line": ("`model` and `reasoning_effort` omitted (owners inherit this session's model)"
                             if spec["owner_model_tier"] == "inherit"
                             else f"`model` set to `{spec['owner_model_tier']}` and `reasoning_effort` omitted"),
        "owner_model": spec["supervisor_model"] if spec["owner_model_tier"] == "inherit" else spec["owner_model_tier"],
        "watch_args": " ".join(f"--watch {home / 'topics' / t / 'runs' / cid}" for t in spec["topics"]),
        "start_date": f"{today():%Y-%m-%d}",
        "window_destination": (
            f"Full mission destination: {'; '.join(mission_destinations)}. "
            "Carry each bounded task to its exact evidence and disposition. Keep the full workstream open until its full mission showcase passes."
            if contracted else
            f"The plan in `PACKET.json`: {sentence}. A card is complete when every planned workstream is finished per\n"
            "its `STATUS.json`; a climb never completes, its bar rises. What the window does not finish carries over with its\n"
            "pace. A window that moves no planned measure is under-delivery (R2): say so and diagnose it."),
        "waiting_workstream": ("the owner pauses that target" if contracted else "the owner takes the next workstream that carries over"),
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
    values["kernel_excerpt"] = kernel_excerpt(([emphasis] if emphasis else []) + spec["stance_quotes"], budget)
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


def gate(texts: dict[str, str | None], limits: dict, home: Path, cid: str,
         deferred_owner_files: set[str] | None = None) -> tuple[list[dict], list[dict]]:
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
            if p in (deferred_owner_files or set()):
                continue  # exact files required from a planned owner, written after launch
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
    if codes & {"invalid_spec", "unknown_topic", "mission_error", "unknown_placeholder", "unfilled_placeholder",
                 "empty_plan", "plan_refused", "status_refused"}:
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


def dimension_warnings(plan: dict) -> list[dict]:
    """Report the certification boundary from validated snapshots, including carried work."""
    warnings = []
    for key, label in (("rows", "Scheduled"), ("carried", "Carried")):
        gaps = {}
        for row in plan.get(key, []):
            missing = result_contracts.unsupported_dimensions(row["result_contract"])
            if missing:
                gaps.setdefault(row["topic"], []).append(f"{row['ws']} ({', '.join(missing)})")
        for topic, scopes in gaps.items():
            warnings.append({"code": "dimension_has_no_supported_owner_rule", "warning": True,
                             "message": f"{label} work in {topic} lacks frozen evidence rules for "
                                        f"{', '.join(scopes)}. Gate passes alone cannot establish conformance. "
                                        "Check these outcomes independently."})
    return warnings


def prepare(home: Path, spec_arg: str, *, certify: bool = False) -> tuple[dict, str, dict, list, list, list, dict]:
    limits = load_limits()
    spec = normalize_spec(read_spec(spec_arg), home, limits)
    cid = commission_id(home, spec["slug"])
    refreshed = refresh(home, spec["topics"]) if certify else []  # a build reads fresh readings; a preview writes nothing
    live = mc.live_workstreams(home)
    reports = {t: mc.check_mission(t, home / "topics" / t / "MISSION.md", live) for t in spec["topics"]}
    plan, plan_errors = window_plan(home, spec, reports, certify=certify)
    try:
        validate_handoffs(spec, plan)
    except ValueError as exc:
        raise Fail("invalid_spec", str(exc), 2) from exc
    plan_errors = refreshed + plan_errors
    # The longest mission excerpts that let the charter fit; the plan's rows and an operator's notes are never cut.
    # Reserve space for the live header and steering in the scheduler's actual read set.
    target = min(limits["gates"]["charter_bytes"], limits["ceilings"]["scheduler_unit_bytes"] - 1000,
                 limits["ceilings"]["scheduler_start_bytes"] - PATHS["owner_brief"].stat().st_size - 1000)
    for cap in CLAUSE_CAPS:
        texts, cards, mission_errors = compose(home, spec, cid, cap, reports, plan)
        if len(texts["charter"].encode("utf-8")) <= target:
            break
    deferred_owner_files = {
        str(home / "topics" / rule["topic"] / "work" / rule["workstream"] / rule["path"])
        for row in [*plan["rows"], *plan["carried"]]
        for dimension in row["result_contract"]["required_result"]["dimensions"]
        for rule in [dimension.get("evidence_rule")]
        if isinstance(rule, dict)
    }
    gates, gate_errors = gate(texts, limits, home, cid, deferred_owner_files)
    gates.append({"name": "missions", "value": len({e["message"].split(":", 1)[0] for e in mission_errors}),
                  "limit": 0, "ok": not mission_errors})
    blocking = [e for e in plan_errors if not e.get("warning")]
    gates.append({"name": "plan", "value": len(blocking), "limit": 0, "ok": not blocking})
    return spec, cid, texts, cards, gates, mission_errors + plan_errors + gate_errors + dimension_warnings(plan), plan


def cmd_preview(home: Path, spec_arg: str) -> dict:
    _, cid, texts, cards, gates, errors, plan = prepare(home, spec_arg)
    return {**result(cid, home / "cohorts" / cid, False, gates, cards, texts, errors), "plan": plan}


def cmd_build(home: Path, spec_arg: str) -> dict:
    spec, cid, texts, cards, gates, errors, plan = prepare(home, spec_arg, certify=True)
    folder = home / "cohorts" / cid
    res = {**result(cid, folder, False, gates, cards, None, errors), "plan": plan}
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
        packet = {"schema": "research-desk.packet/v1", "commission_id": cid, "built_at": model.iso(dt.datetime.now(dt.timezone.utc)),
                  "template_version": load_limits()["template_version"], "spec": spec, "plan": plan}
        for row in [*plan["rows"], *plan["carried"]]:
            declaration = row["result_contract"].get("child_result_schema")
            if declaration is None:  # retained legacy packet producers may not have emitted one
                continue
            relative = Path(declaration["path"])
            expected = Path("result-schemas") / f"{row['topic']}--{row['ws']}.schema.json"
            if relative != expected or relative.is_absolute() or ".." in relative.parts:
                raise ValueError(f"unsafe child result schema path for {row['topic']}/{row['ws']}")
            schema_bytes = result_contracts.structured_schema_bytes(declaration["json_schema"])
            if hashlib.sha256(schema_bytes).hexdigest() != declaration["sha256"]:
                raise ValueError(f"child result schema digest changed for {row['topic']}/{row['ws']}")
            if len(schema_bytes) > 32 * 1024:
                raise ValueError(f"child result schema exceeds Agent Manager's 32 KiB limit for {row['topic']}/{row['ws']}")
            schema_path = tmp / relative
            schema_path.parent.mkdir(parents=True, exist_ok=True)
            schema_path.write_bytes(schema_bytes)
        (tmp / "PACKET.json").write_text(json.dumps(packet, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        if spec["carry_baseline_from"]:
            shutil.copyfile(home / "cohorts" / spec["carry_baseline_from"] / "BASELINE.json", tmp / "BASELINE.json")
        if folder.exists():
            shutil.rmtree(tmp)
            return {**res, "ok": False, "errors": [{"code": "folder_exists", "message": f"{folder} exists"}]}
        tmp.rename(folder)
    except (OSError, ValueError) as e:
        shutil.rmtree(tmp, ignore_errors=True)
        code = "filesystem" if isinstance(e, OSError) else "child_result_schema"
        return {**res, "ok": False, "errors": [{"code": code, "message": str(e)}]}
    return {**res, "written": True}


def feedback_snapshot(home: Path, topics: list[str]) -> str:
    """Surface follow-up and retain links to already recorded effects."""
    lines = ["# Operator feedback at packet build", "",
             "At kickoff, check the current work view for newer answers and apply any outstanding direction. "
             "Follow archived entries to their recorded effects when you need context.", ""]
    for topic in topics:
        root = home / "topics" / topic
        lines += [f"## {topic}", ""]
        found = False
        try:
            topic_model = model.Topic(home, topic)
            reviews = model.deliverables.operator_feedback(root, topic_model.model)
        except (model.UsageError, OSError, RuntimeError, ValueError) as exc:
            reviews = []
            found = True
            lines += [f"Could not read deliverable feedback for {topic}. {exc}", ""]
        for review in reviews:
            problem = review["problem"]
            if problem["state"] not in ("open", "revising"):
                continue
            found = True
            due = f" · due {problem['due']}" if problem.get("due") else ""
            lines += [f"### Review follow-up · {', '.join(review['workstreams'])}", "",
                      f"`{review['deliverable_id']}@{review['version']}` · verdict `{review['ref']}`"
                      f" · {problem['state']}{due}", "",
                      f"Reviewed artifact: `{root / review['artifact']}`", "",
                      review.get("note", ""), "",
                      "Route any needed follow-up to the workstream owner. Keep independent work scheduled.", ""]
        feedback = root / "feedback"
        for path in sorted(feedback.rglob("*")) if feedback.is_dir() else []:
            if path.is_file() and path.suffix.lower() in (".md", ".json", ".txt"):
                found = True
                lines += [f"### {path.relative_to(root)}", "", path.read_text(encoding="utf-8"), ""]
        history = root / "history" / "INBOX.md"
        drained = inbox.drained_entries(root)
        for path in (root / "INBOX.md", history):
            for entry in inbox.entries(path)[1]:
                if entry["from"] != "operator" or entry["kind"] not in ("answer", "feedback", "priority", "clarification"):
                    continue
                raw = entry["raw"].rstrip("\n")
                if raw in drained or (path == history and raw.rpartition("\nActed: ")[0] in drained):
                    continue
                found = True
                lines += [f"### {path.relative_to(root)} · {entry['stamp']}", "", raw, ""]
        if drained:
            lines += [f"Recorded effects are in `{history}`.", ""]
        for path in sorted((root / "history").glob("OPERATOR-ANSWERS*.md")):
            found = True
            lines += [f"### {path.relative_to(root)}", "", path.read_text(encoding="utf-8"), ""]
        if not found:
            lines += ["No outstanding feedback found at packet build.", ""]
    return "\n".join(lines)


def read_opt(path: Path) -> str | None:
    try:
        return path.read_text(encoding="utf-8", errors="replace")
    except OSError:
        return None


def check_cards(charter: str, topics: list[str]) -> list[dict]:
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
        source = next((k for k, label in LABELS.items() if label in sec), None)
        if source:  # its list, not the notes, is the order
            listed = sec.split(LABELS[source], 1)[1].split("\n\n", 1)[0]
            order = re.findall(r"^  \d+\. \*\*([A-Za-z0-9_-]+)\*\*", listed, re.MULTILINE)
        contract_rows = {ws: sha for ws, sha in re.findall(
            r"Result contract: `PACKET\.json` row `([^`]+)` .*?snapshot `([0-9a-f]{64})`\.", sec)}
        cards.append({"topic": topic, "mode": mode.group(1) if mode else None, "order": order,
                      "order_source": source, "read_first": rf.group(1) if rf else None,
                      "result_contracts": contract_rows})
    if not cards:
        cards = [{"topic": t, "mode": None, "order": None, "order_source": None, "read_first": None} for t in topics]
    return cards


def result_contract_problems(stored: dict, charter: str, topics: list[str]) -> list[str]:
    """Require each planned or carried row and rendered planned card to retain source contracts."""
    plan = stored.get("plan")
    rows = plan.get("rows") if isinstance(plan, dict) else None
    if not isinstance(rows, list):
        return ["packet plan has no delegated result-contract rows"]
    errors, seen, landing_bindings = [], set(), {}
    cards = {card["topic"]: card for card in check_cards(charter, topics)}
    for row in rows:
        if not isinstance(row, dict) or not isinstance(row.get("topic"), str) or not isinstance(row.get("ws"), str):
            errors.append("packet plan has a malformed delegated row")
            continue
        key = (row["topic"], row["ws"])
        if key in seen:
            errors.append(f"packet plan repeats delegated row {key[0]}/{key[1]}")
            continue
        seen.add(key)
        contract = row.get("result_contract")
        problems = result_contracts.validate(contract)
        if problems:
            errors.append(f"{key[0]}/{key[1]}: {'; '.join(problems)}")
            continue
        if (contract.get("topic"), contract.get("workstream")) != key:
            errors.append(f"{key[0]}/{key[1]} result contract binds another workstream")
        for dimension in contract["required_result"]["dimensions"]:
            rule = dimension.get("evidence_rule")
            if isinstance(rule, dict):
                landing_bindings[(key[0], key[1])] = (rule["verifier_path"], rule["verifier_sha256"])
        card = cards.get(key[0])
        if not card or card["result_contracts"].get(key[1]) != contract["snapshot_sha256"]:
            errors.append(f"{key[0]}/{key[1]} charter does not retain its PACKET.json result-contract snapshot")
    carried = plan.get("carried", [])
    if not isinstance(carried, list):
        errors.append("packet plan carried assignments are malformed")
        carried = []
    for row in carried:
        if not isinstance(row, dict) or not isinstance(row.get("topic"), str) or not isinstance(row.get("ws"), str):
            errors.append("packet plan has a malformed carried row")
            continue
        key = (row["topic"], row["ws"])
        if key in seen:
            errors.append(f"packet plan repeats delegated or carried row {key[0]}/{key[1]}")
            continue
        seen.add(key)
        contract = row.get("result_contract")
        problems = result_contracts.validate(contract)
        if problems:
            errors.append(f"{key[0]}/{key[1]} carried result contract: {'; '.join(problems)}")
        elif (contract.get("topic"), contract.get("workstream")) != key:
            errors.append(f"{key[0]}/{key[1]} carried result contract binds another workstream")
        else:
            for dimension in contract["required_result"]["dimensions"]:
                rule = dimension.get("evidence_rule")
                if isinstance(rule, dict):
                    landing_bindings[(key[0], key[1])] = (rule["verifier_path"], rule["verifier_sha256"])
    spec = stored.get("spec") if isinstance(stored.get("spec"), dict) else {}
    targets = spec.get("landing_targets")
    target_by_scope = {(row.get("topic"), row.get("id")): row for row in targets if isinstance(row, dict)} \
        if isinstance(targets, list) else {}
    for (topic, stream), (verifier_path, verifier_sha) in landing_bindings.items():
        target = target_by_scope.get((topic, stream))
        verification = target.get("verification") if isinstance(target, dict) else None
        if (not isinstance(verification, dict) or verification.get("path") != verifier_path
                or verification.get("sha256") != verifier_sha):
            errors.append(f"{topic}/{stream}: PACKET.json landing target does not retain its frozen dimension verifier binding")
    expected = {(row.get("topic"), row.get("ws")) for row in rows if isinstance(row, dict)}
    for topic, card in cards.items():
        for ws, sha in card["result_contracts"].items():
            if (topic, ws) not in expected:
                errors.append(f"{topic}/{ws} charter cites an unplanned result-contract snapshot {sha}")
    return errors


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
            if not isinstance(stored, dict) or stored.get("schema") != "research-desk.packet/v1":
                raise ValueError("unsupported packet schema")
            spec = stored["spec"]
            topics = list(spec["topics"])
            contract_errors = result_contract_problems(stored, texts["charter"] or "", topics)
            errors += [{"code": "result_contract", "message": f"PACKET.json: {problem}"}
                       for problem in contract_errors]
            plan = stored.get("plan") if isinstance(stored.get("plan"), dict) else {}
            validate_handoffs(spec, plan)
            if not contract_errors:
                errors.extend(dimension_warnings(plan))
            instructions = handoff_instructions(home, cid, spec)
            charter = texts["charter"] or ""
            if instructions not in charter or charter.count(HANDOFF_HEADER) != int(bool(instructions)):
                raise ValueError("charter handoffs differ from PACKET.json")
            owner_rules_bound = False
            for row in [*(plan.get("rows") or []), *(plan.get("carried") or [])]:
                if not isinstance(row, dict) or not isinstance(row.get("result_contract"), dict):
                    continue
                required = row["result_contract"].get("required_result")
                dimensions = required.get("dimensions") if isinstance(required, dict) else None
                if isinstance(dimensions, list) and any(
                        isinstance(dimension, dict) and isinstance(dimension.get("evidence_rule"), dict)
                        for dimension in dimensions):
                    owner_rules_bound = True
                    break
            if spec.get("closeout") is not None:
                if spec["closeout"] != closeout.CLOSEOUT or stored.get("commission_id") != cid:
                    raise ValueError("closeout contract or commission identity differs")
                targets = closeout.validate_targets(spec.get("landing_targets"), spec["topics"], contracted=True)
                for target in targets.values():
                    closeout.verifier_file(home, target)
                if spec.get("order") != {topic: [target["id"]] for topic, target in targets.items()}:
                    raise ValueError("packet order differs from the evidence contract")
            elif spec.get("landing_targets") is not None:
                targets = closeout.validate_targets(spec.get("landing_targets"), spec["topics"], contracted=False,
                                                    require_all=not owner_rules_bound)
                for target in targets.values():
                    if target.get("verification") is not None:
                        closeout.verifier_file(home, target)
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
        mission_errors += [{"code": "mission_error", "message": f"{t}: {e}"} for e in commission_blocks(mc.check_mission(t, path))]
    gates.append({"name": "missions", "value": len({e["message"].split(":", 1)[0] for e in mission_errors}),
                  "limit": 0, "ok": not mission_errors})
    cards = check_cards(texts["charter"] or "", topics)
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
