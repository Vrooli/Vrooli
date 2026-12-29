"""The `explain` verb: one line per workstream, with the decisions, answers and feedback bearing on it."""

import datetime as dt
from pathlib import Path

import needs_you
from model_collectors import deliverables

from . import certificate, operator
from .cli import one_topic, Verb
from .decisions import (commissions, link_courier, link_decisions, print_answer_recovery_reference,
                        recorded_answer_holds, resolution_label)
from .status import blocking, compute, explain_lines
from .interventions import owner_direction
from .tiers import corpus_text


def cmd_explain(home: Path, args) -> tuple[int, dict]:
    topic, status, _ = compute(home, args.topic, certify=False)
    result = {"topic": args.topic, "answer_inbox": str(topic.dir.parent / "INBOX.md")}
    now = dt.datetime.now(dt.timezone.utc)
    effects = []
    try:
        result["waiting_answers"] = needs_you.waiting_answers(topic.dir.parent, [], now)
        effects = needs_you.answer_effects(topic.dir.parent, now)
        cutoff = now - dt.timedelta(days=1)
        result["recent_answer_effects"] = [effect for effect in effects
                                           if needs_you.utc(effect["recorded_at"]) >= cutoff]
        if effects and not result["recent_answer_effects"]:
            latest = max(effects, key=lambda effect: needs_you.utc(effect["recorded_at"]))
            link_decisions([latest], status)
            result["last_recorded_answer_effect"] = latest
    except (OSError, UnicodeError) as exc:
        result["answers_problem"] = f"Cannot read waiting operator answers: {exc}"
    try:
        result["pending_decisions"] = needs_you.topic_open_items(
            topic.dir.parent, [c for c in commissions(home) if topic.name in c.topics])
    except (OSError, UnicodeError) as exc:
        result["decisions_problem"] = f"Cannot read pending operator decisions: {exc}"
    if problem := link_courier(result.get("pending_decisions", [])):
        result["courier_problem"] = problem
    for group in ("pending_decisions", "waiting_answers", "recent_answer_effects"):
        link_decisions(result.get(group, []), status)
    if "answers_problem" not in result and "decisions_problem" not in result:
        current = {item["id"] for group in ("pending_decisions", "waiting_answers") for item in result[group]}
        result["recorded_answer_holds"] = recorded_answer_holds(effects, status, current)
    if status is None:
        return 1, result | {"problems": blocking(topic)}
    try:
        feedback = deliverables.operator_feedback(topic.dir.parent, topic.model)
        if args.focused:
            current = [row for row in feedback if row.get("problem", {}).get("state") in ("open", "revising")]
            result["deliverable_feedback"] = [
                {"deliverable_id": row["deliverable_id"], "version": row["version"],
                 "ref": row.get("ref"), "state": row["problem"]["state"]}
                for row in current[:10]
            ]
            result["deliverable_feedback_summary"] = {
                "open_or_revising": len(current), "shown": min(len(current), 10),
                "omitted": max(0, len(current) - 10),
            }
        else:
            result["deliverable_feedback"] = feedback
    except (OSError, RuntimeError, ValueError) as exc:
        result["feedback_problem"] = f"Cannot read deliverable feedback: {exc}"
    briefs = {w["id"]: str(topic.dir.parent / w["brief"])
              for w in topic.model["workstreams"] if w.get("brief")}
    targets = {w["id"]: w["measure"]["name"] for w in topic.model["workstreams"]
               if (w.get("measure") or {}).get("name")}
    definitions = {w["id"]: w for w in topic.model["workstreams"]}
    directions = {w["id"]: owner_direction(w, definitions[w["id"]]) for w in status["workstreams"]}
    lines = [
        line + (f" · measure {targets[w['id']]}" if w["next"]["move"] == "measure" and w["id"] in targets else "")
        + (f" · brief {briefs[w['id']]}" if w["id"] in briefs else "")
        + (f" · owner request {direction}" if (direction := directions[w["id"]]) else "")
        for w, line in zip(status["workstreams"], explain_lines(status))
    ] + [f"{w['id']} phase {phase['id']} · gate "
         f"{'passed' if phase['gate_passed'] is True else 'failed' if phase['gate_passed'] is False else 'not run'} · "
         f"{sum(item['state'] in ('done', 'dropped', 'split') for item in phase['items'])}/{len(phase['items'])} terminal items"
         for w in status["workstreams"] for phase in w.get("checklist", [])]
    lines += [corpus_text(c) for c in status["corpora"] if c["state"] != "current"]
    lines = operator.explain_lines(status) + lines  # Operator (L6): his latest stance first
    cert, cert_lines = certificate.explain_reading(topic.dir)
    output = result | {"certificate": cert, "lines": lines + cert_lines, "corpora": status["corpora"], "workstreams": [
        {"id": w["id"], "shape": w["shape"], "measure": w["measure"], "next": w["next"], "pace": w["pace"],
         "owner_request": directions[w["id"]], "finish": w["finish"], "gaps": w["gaps"], "brief": briefs.get(w["id"]), "measure_target": targets.get(w["id"])} for w in status["workstreams"]]}
    if args.focused:
        output["workstreams"] = [
            {key: workstream[key] for key in ("id", "next", "owner_request", "brief", "measure_target")}
            for workstream in output["workstreams"]
        ]
    return 0, output


def show_explain(result: dict) -> None:
    print("\n".join(result.get("lines") or result.get("problems", [])))
    if summary := result.get("deliverable_feedback_summary"):
        print(f"Deliverable feedback · {summary['open_or_revising']} open or revising · "
              f"showing {summary['shown']} references · {summary['omitted']} omitted")
    for effect in result.get("recent_answer_effects", []):
        label = "Answer closed" if effect.get("disposition") == "inapplicable" else "Recorded effect"
        print(f"{label} for {effect['id']} · {effect['detail']} · {effect['source']}")
        if evidence := effect.get("owner_outcome_evidence"):
            print(f"  Owner outcome evidence · {evidence}")
    if effect := result.get("last_recorded_answer_effect"):
        label = "Last answer closed" if effect.get("disposition") == "inapplicable" else "Last recorded effect"
        print(f"{label} for {effect['id']} · {effect['recorded_at']} · {effect['detail']} · {effect['source']}")
        if evidence := effect.get("owner_outcome_evidence"):
            print(f"  Owner outcome evidence · {evidence}")
    if problem := result.get("feedback_problem"):
        print(problem)
    for review in result.get("deliverable_feedback", []):
        if "problem" not in review:
            print(f"Deliverable feedback · {review['deliverable_id']}@{review['version']} · "
                  f"{review['state']} · verdict {review['ref']}")
            continue
        detail = review["problem"]
        destination = f" · applied in {detail['applied_version']}" if detail.get("applied_version") else ""
        artifact = review.get("applied_artifact", {}).get("path")
        if artifact:
            destination += f" · {artifact}"
        print(f"Deliverable feedback · {review['deliverable_id']}@{review['version']} · "
              f"{detail['state']} · verdict {review['ref']}{destination}")
        if disposition := review.get("disposition"):
            print(f"  Recorded follow-up · {disposition['note']}")
        if detail["state"] in ("open", "revising") and review.get("note"):
            print(f"  {review['note']}")
    if problem := result.get("answers_problem"):
        print(problem)
    for answer in result.get("waiting_answers", []):
        ident = answer["id"] or "(unknown decision)"
        affected = ", ".join(answer["workstreams"])
        scope = f" · linked workstreams {affected}" if affected else ""
        if answer.get("spawn"):
            print(f"{resolution_label(answer)} for {ident}{scope} · needs_you.py spawn {ident} --level topic:{result['topic']}")
        else:
            details = "; ".join(answer.get("problems") or ["the answer has no usable decision ID or choice"])
            print(f"{resolution_label(answer)} for {ident} needs attention{scope} · {details}")
            if answer.get("execution_failure"):
                print_answer_recovery_reference(answer, result["answer_inbox"])
    if problem := result.get("decisions_problem"):
        print(problem)
    if problem := result.get("courier_problem"):
        print(problem)
    for item in result.get("recorded_answer_holds", []):
        print(f"Recheck standing hold {item['id']} · recorded answer {item['answer']} · {item['source']} · {item['answer_stamp']}")
        for hold in item["holds"]:
            print(f"  {hold['workstream']} · {hold['what']}")
    for item in result.get("pending_decisions", []):
        affected = ", ".join(item["workstreams"])
        suffix = f" · linked workstreams {affected}" if affected else ""
        print(f"Pending operator decision {item['id']} · {item['title']}{suffix}")
        if courier := item.get("courier"):
            print(f"  Delivery · {courier['why']}")
        for hold in item["holds"]:
            print(f"  Held action · {hold}")
        if item["packet"]:
            print(f"  Decision brief · {item['packet']}")
    if result.get("pending_decisions"):
        print(f"Answers arrive in {result['answer_inbox']}.")


def explain_arguments(parser) -> None:
    one_topic(parser)
    parser.add_argument("--focused", action="store_true", help="Keep explain output compact; show at most 10 feedback references without notes")


VERBS = (Verb("explain", explain_arguments, cmd_explain, show_explain),)
