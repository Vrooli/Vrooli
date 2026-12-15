"""The `plan` verb: whole owner shares of a window to the top-ranked open workstreams (Research/Plan.lean)."""

import datetime as dt
from fractions import Fraction
from pathlib import Path

import needs_you

from . import certificate
from .cli import Verb
from .decisions import commissions, link_courier, link_decisions, print_answer_recovery_reference, resolution_label
from . import operator
from .quantities import day, num, pk, q
from .status import blocking, evaluate
from .topic import Topic, UsageError

URGENCY = ("behind", "at risk", None)


def finish(pace: dict):
    return pk.BEYOND if pace["beyond_horizon"] else pace["projected"]


def urgency(pace: dict, today: int) -> str | None:
    return URGENCY[pk.plan_class(today, finish(pace), pace["needed_by"])]


def pick(rows: list[dict], window: int, owners: int) -> None:
    """Hours a small allocation leaves are not redistributed."""
    share, left = window // owners, owners
    for r in rows:
        alloc = min(r["remaining"], share)
        r["alloc"] = alloc if left > 0 and alloc > 0 else 0
        left -= 1 if r["alloc"] else 0


def plan(home: Path, topics: list[str], hours: float, owners: int, now: dt.datetime | None = None) -> dict:
    """Remaining is size_hours high less agent hours spent; unselected workstreams carry over unchanged."""
    now = now or dt.datetime.now(dt.timezone.utc)
    today, window = now.date().toordinal(), int(q(hours) * 100)
    rows, refused, answer_recovery, answers_ready = [], [], [], []
    pending_holds, decision_problems = [], []
    try:
        found = commissions(home)
    except (OSError, UnicodeError) as exc:
        found = None
        decision_problems.append(f"Cannot read commission answers: {exc}")
    for ix, name in enumerate(topics):
        topic = Topic(home, name)
        try:
            waiting = needs_you.waiting_answers(topic.dir.parent, [], now)
        except (OSError, UnicodeError) as exc:
            answer_recovery.append({"topic": name, "problems": [f"Cannot read waiting operator answers: {exc}"]})
        else:
            for answer in waiting:
                ident = answer["id"]
                receipt = {"topic": name, "id": ident, "hours": answer["hours"], "defaulted": answer["defaulted"],
                           "delegated": answer["delegated"], "choice": answer["answer"], "stamp": answer["stamp"],
                           "answer_inbox": str(topic.dir.parent / "INBOX.md")}
                receipt.update({key: answer[key] for key in ("hub_resolution", "executor_key") if key in answer})
                if answer.get("spawn"):
                    answers_ready.append(receipt)
                else:
                    recovery = receipt | {"problems": answer.get("problems") or ["Answer has no usable decision ID or choice"]}
                    if failure := answer.get("execution_failure"):
                        recovery["execution_failure"] = failure
                    answer_recovery.append(recovery)
        if blocking(topic):
            refused.append({"topic": name, "problems": blocking(topic)})
            continue
        status, _ = evaluate(topic, now)
        if found is not None:
            try:
                pending = needs_you.topic_open_items(topic.dir.parent, [c for c in found if name in c.topics])
                link_decisions(pending, status)
                pending_holds.extend(item | {"topic": name, "answer_inbox": str(topic.dir.parent / "INBOX.md")}
                                     for item in pending if item["holds"])
            except (OSError, UnicodeError) as exc:
                decision_problems.append(f"{name}: cannot read pending operator decisions: {exc}")
        order = operator.plan_order(topic)  # the operator's priorities first, then MODEL order
        defs = {w["id"]: (order[w["id"]], w) for w in topic.model["workstreams"]}
        for w in status["workstreams"]:
            if w["state"] != "open" or w["finish"]["state"] != "open":
                continue
            position, definition = defs[w["id"]]
            brief = str(topic.dir.parent / definition["brief"]) if definition.get("brief") else None
            projected, needed = day(w["pace"]["projected"]), day(w["pace"]["needed_by"])
            left = q(w["pace"]["remaining_hours"][1])
            cap = operator.plan_cap(topic, w["id"], window)
            rows.append({"topic": name, "id": f"{name}/{w['id']}", "ws": w["id"], "position": position, "topic_ix": ix,
                         "projected": projected, "beyond_horizon": w["pace"]["beyond_horizon"], "needed": needed,
                         "class": pk.plan_class(today, finish(w["pace"]), needed),
                         "needed_by": w["pace"]["needed_by"], "rung": w["next"]["rung"], "move": w["next"]["move"],
                         "why": w["next"]["why"], "brief": brief,
                         "remaining": int(left * 100) if cap is None else min(int(left * 100), cap)})
    rows.sort(key=pk.plan_key)
    pick(rows, window, owners)
    summary = {"previous_tiers": [], "tiers": [], "workstreams": [], "recipes": [], "today": today, "window": window,
               "owners": owners, "moves": [],
               "plan": [{k: r[k] for k in ("id", "projected", "beyond_horizon", "needed", "position", "topic_ix",
                                           "remaining", "alloc")}
                        for r in rows]}
    allotted = sum(r["alloc"] for r in rows)

    def out(r):
        return {"topic": r["topic"], "ws": r["ws"], "move": r["move"], "urgency": URGENCY[r["class"]],
                "needed_by": r["needed_by"], "remaining_h": num(Fraction(r["remaining"], 100))}

    return {"schema": "research-desk.window-plan/v1", "hours": num(Fraction(window, 100)), "owners": owners,
            "share_h": num(Fraction(window // owners, 100)),
            "allocated": num(Fraction(allotted, 100)), "unallocated": num(Fraction(window - allotted, 100)),
            "rows": [{**out(r), "hours": num(Fraction(r["alloc"], 100)), "why": r["why"], "rung": r["rung"], "brief": r["brief"]}
                     for r in rows if r["alloc"]],
            "unselected": [{**out(r), "reason": "not this window" if r["remaining"] > 0 else "no size left"}
                           for r in rows if not r["alloc"]],
            "refused": refused, "answer_recovery": answer_recovery, "answers_ready": answers_ready,
            "pending_holds": pending_holds, "decision_problems": decision_problems, "summary": summary}


def cmd_plan(home: Path, args) -> tuple[int, dict]:
    if args.hours <= 0:
        raise UsageError("--hours must be positive")
    if args.owners < 1:
        raise UsageError("--owners must be at least 1")
    result = plan(home, [t for t in args.topics.split(",") if t], args.hours, args.owners)
    if problem := link_courier(result["pending_holds"]):
        result["decision_problems"].append(problem)
    result["pending_holds"].sort(key=lambda item: (item.get("silence_date", "9999-12-31"), item["topic"], item["id"]))
    result["certificate"] = certificate.receipt(result["summary"])
    return (0 if result["certificate"]["status"] != "refused" and not result["refused"] else 1), result


def show_plan(result: dict) -> None:
    for r in result["rows"]:
        print(f"{r['topic']}/{r['ws']} · {r['hours']} h · {r['move']}: {r['why']}"
              + (f" · {r['urgency']}, needed by {r['needed_by']}" if r["urgency"] else "")
              + (f" · brief {r['brief']}" if r["brief"] else ""))
    print(f"{result['allocated']} of {result['hours']} h allocated to {len(result['rows'])} of {result['owners']} owners"
          f" · {len(result['unselected'])} carry over · Lean {result['certificate']['status']}")
    for r in result["refused"]:
        print(f"refused {r['topic']}: {'; '.join(r['problems'])}")
    for problem in result["decision_problems"]:
        print(problem)
    for item in result["pending_holds"]:
        print(f"Pending operator decision {item['topic']}/{item['id']} · {item['title']}")
        if courier := item.get("courier"):
            print(f"  Delivery · {courier['why']}")
        if item.get("silence_date"):
            print(f"  If silent · {item['silence_key']} on {item['silence_date']} (UTC)")
        for hold in item["holds"]:
            print(f"  Held action · {hold}")
        if item["packet"]:
            print(f"  Decision brief · {item['packet']}")
        print(f"  Answer inbox · {item['answer_inbox']}")
    for answer in result["answers_ready"]:
        print(f"{resolution_label(answer)} for {answer['topic']}/{answer['id']} · "
              f"needs_you.py spawn {answer['id']} --level topic:{answer['topic']}")
    for issue in result["answer_recovery"]:
        ident = issue.get("id")
        where = f"{issue['topic']}/{ident}" if ident else issue["topic"]
        print(f"{resolution_label(issue)} needs recovery in {where} · {'; '.join(issue['problems'])}")
        if issue.get("execution_failure"):
            print_answer_recovery_reference(issue, issue["answer_inbox"])


def plan_arguments(parser) -> None:
    parser.add_argument("--topics", required=True, help="comma-separated topic names")
    parser.add_argument("--hours", type=float, required=True, help="the window's owner-hours")
    parser.add_argument("--owners", type=int, required=True, help="owners working the window")


VERBS = (Verb("plan", plan_arguments, cmd_plan, show_plan),)
