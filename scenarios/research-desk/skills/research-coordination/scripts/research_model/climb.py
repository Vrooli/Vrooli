"""Climb shape (MODEL.md, Climb judging): what a critic is calibrated on, readiness by the Wilson lower bound against
the current frozen tier, frozen anchors, and that a newly frozen tier is one the best kept version fails."""

import re
from fractions import Fraction

from .quantities import fq, latest, num, parse_time, q, qsum, wilson
from .rules import ANCHORS_MIN, BAR_DEFAULT, MIN_COMPARISONS, SEEDED_MIN, SEEDED_RATE, TIE_WIDTH, WILSON_Z
from .tiers import acquired, lane_tiers, previous_tiers

CITATION = re.compile(r"#(page|pages|p|t)=", re.IGNORECASE)  # a win that names pages or a timestamp
REF_PREFIX = "ref:"  # a critic_score on a reference item has version ref:<item id>
ANCHOR_PREFIX = "anchor:"  # a critic_score on an anchor has version anchor:<id> (or ref:<id> for a reference item)
OPERATOR = "operator"
ABSOLUTE = "absolute"  # scored against real releases, as defined by deliverable-records
ANCHOR_UNACQUIRED = "anchor without a local copy"  # Lean refuses the status, naming it
EVENT_SOURCE = "operator.jsonl"


def work_of(version: str) -> str:
    """A version is `<work>@<version>`; a version without `@` is its own work."""
    return version.split("@", 1)[0]


def is_reference(version: str) -> bool:
    """Reference items and anchors are scored as versions `ref:<id>` and `anchor:<id>`; they are never ours."""
    return version.startswith((REF_PREFIX, ANCHOR_PREFIX))


def kept_now(rs: list[dict]) -> dict[str, bool]:
    """A fresh deliverable score can also withdraw a prior keep decision when the scales became incomparable."""
    rows = [r for r in rs if "version" in r and ("kept" in r or
            (r["metric"] == "critic_score" and r["source"]["kind"] == "deliverable-records"))]
    return {v: r["kept"] for v, r in latest(rows, lambda r: r["version"]).items() if "kept" in r}


def verdicts(rs: list[dict], metric: str, judge: str) -> list[dict]:
    rows = [r for r in rs if r["metric"] == metric and r.get("judge") == judge and "version" in r]
    return [r for r in latest(rows, lambda r: (r["version"], r.get("target"))).values() if r["value"] is not None]


def operator_rows(topic, ws_id: str) -> list[dict]:
    """The operator's `rate` and `veto` events for a workstream, read as the readings the deliverable records give
    (critic_score and publish_as_is by judge `operator`); the latest word on a version wins whatever its source."""
    out = []
    for e in topic.operator:
        if e.get("ws") != ws_id or e["kind"] not in ("rate", "veto"):
            continue
        rate = e["kind"] == "rate"
        out.append({"at": e["at"], "ws": ws_id, "reading": "good", "metric": "critic_score" if rate else "publish_as_is",
                    "value": e["score"] if rate else 0, "unit": e["scale"] if rate else "bool", "version": e["version"],
                    "judge": OPERATOR, "source": {"kind": "operator", "ref": f"{EVENT_SOURCE}:{e['line']}"}})
    return out


def anchors(topic) -> list[dict]:
    """Every frozen anchor: the manager's in references.anchors and the operator's anchor events."""
    folder = topic.dir.parent
    cited = [{"id": a["id"], "lane": a.get("lane") or "", "side": a["side"], "source": "model", "path": a["path"],
              "frozen_on": a["frozen_on"], "frozen_by": a["frozen_by"]}
             for a in (topic.model.get("references") or {}).get("anchors", [])]
    told = [{"id": e.get("id") or f"op-{e['line']}", "lane": e.get("lane") or "", "side": e["side"], "source": "operator",
             "path": e["path"], "frozen_on": e["at"][:10], "frozen_by": OPERATOR, "quote": e["quote"]}
            for e in topic.operator if e["kind"] == "anchor"]
    return [{**a, "acquired": acquired(folder, a["path"])} for a in cited + told]


def anchor_rows(rows: list[dict]) -> list[dict]:
    return [{"id": a["id"], "lane": a["lane"], "above": a["side"] == "above", "acquired": a["acquired"]} for a in rows]


def anchor_problems(topic) -> list[str]:
    """Anchors freeze like tiers: none leaves or changes once a status listed it, and each needs a local copy."""
    found = anchors(topic)
    ids = [a["id"] for a in found]
    now = anchor_rows(found)
    problems = [f"anchor {i} is listed twice; anchor ids are unique" for i in sorted({i for i in ids if ids.count(i) > 1})]
    problems += [f"anchor {a['id']} was removed or changed; a frozen anchor never changes"
                 for a in anchor_rows((topic.previous or {}).get("anchors", [])) if not any(
                     c["id"] == a["id"] and c["lane"] == a["lane"] and c["above"] == a["above"] for c in now)]
    return problems + [f"{ANCHOR_UNACQUIRED}: {a['id']} ({a['path']}); attach a copy" for a in found if not a["acquired"]]


def lower_bound_meets(wins: Fraction, n: int, bar: Fraction) -> bool:
    """The Wilson lower bound of wins/n is at least the bar, by Lean's squared rational inequality (no floats)."""
    zz = q(WILSON_Z) ** 2
    a = wins + zz / 2 - bar * (n + zz)
    return a >= 0 and zz * ((wins * (n - wins) / n if n else 0) + zz / 4) <= a * a


def calibration(critic: str, rs: list[dict], ref_ids: set[str], lane_anchors: list[dict] = (), good: bool = True) -> dict:
    """Use absolute scores for calibration. Keep every latest rating for feedback and every veto regardless of scale."""
    def absolute(rows):
        return {v: q(r["value"]) for v, r in rows.items() if r["unit"] == ABSOLUTE}

    def ratings(rows):
        return [[v, fq(q(r["value"])), r["unit"]] for v, r in sorted(rows.items())]

    reviews = {r["version"]: r for r in verdicts(rs, "critic_score", critic)}
    ours = {v: r for v, r in reviews.items() if not is_reference(v)}
    refs = {v: r for v, r in reviews.items() if v.startswith(REF_PREFIX) and v[len(REF_PREFIX):] in ref_ids}
    by_side = {"above": {}, "below": {}}
    for a in lane_anchors:
        key = ANCHOR_PREFIX + a["id"]
        row = reviews.get(key, reviews.get(REF_PREFIX + a["id"]))
        if row is not None:
            by_side[a["side"]][row["version"]] = row
    operator = {r["version"]: r for r in verdicts(rs, "critic_score", OPERATOR) if not is_reference(r["version"])}
    unpub = {r["version"]: r for r in verdicts(rs, "publish_as_is", OPERATOR)}
    unpublishable = sorted(v for v, r in unpub.items() if r["value"] == 0)
    won = [r for r in verdicts(rs, "win", critic) if r["value"] > 0 and r["target"] in ref_ids]
    kept = kept_now(rs)
    cited = [r for r in won if CITATION.search(r["source"]["ref"])]
    excepted = sorted({r["version"] for r in cited if r["critical"] == 0 and kept.get(r["version"]) is True})
    op, cs = absolute(operator), absolute(ours)
    ref_scores = absolute(refs).values()
    side = {s: list(absolute(rows).values()) for s, rows in by_side.items()}
    below_all = side["below"] + [cs[u] for u in unpublishable if u in cs]
    rated = sorted(v for v in op if v in cs)
    pairs = [(a, b) for i, a in enumerate(rated) for b in rated[i + 1:]]
    ties = [p for p in pairs if abs(op[p[0]] - op[p[1]]) <= TIE_WIDTH]
    strict = [(a, b) if op[a] > op[b] else (b, a) for a, b in pairs if (a, b) not in ties]
    concordant = sum(1 for hi, lo in strict if cs[hi] > cs[lo])
    uncited = len(won) - len(cited)
    seeded = verdicts(rs, "seeded_defect", critic)
    found = sum(1 for r in seeded if r["value"] == 1)
    enough = len(side["above"]) >= ANCHORS_MIN and len(below_all) >= ANCHORS_MIN
    basis = "operator" if strict else "anchors" if enough else "seeded" if seeded else None
    seeded_ok = len(seeded) >= SEEDED_MIN and found >= SEEDED_RATE * len(seeded)
    suffices = basis in ("operator", "anchors") or (basis == "seeded" and not good and seeded_ok)
    ordered = all(b < a for a in side["above"] for b in below_all)
    refs_above = uncited == 0 and all(v in excepted or all(s < r for r in ref_scores) for v, s in cs.items())
    won_by = sorted({r["version"] for r in won})
    unpublishable_below = all(u not in won_by and (u not in cs or all(cs[u] < r for r in ref_scores)) for u in unpublishable)
    agreement = {"pairs": len(pairs), "concordant": concordant, "ties": len(ties), "order_ok": concordant == len(strict),
                 "seeded": len(seeded), "seeded_found": found, "refs_above": refs_above, "uncited_wins": uncited,
                 "unpublishable_below": unpublishable_below,
                 "anchors": {"above": len(side["above"]), "below": len(below_all), "needed": ANCHORS_MIN, "ordered": ordered,
                             "registered": {"above": sum(a["side"] == "above" for a in lane_anchors),
                                            "below": sum(a["side"] == "below" for a in lane_anchors) + len(unpublishable)}}}
    calibrated = suffices and concordant == len(strict) and ordered and refs_above and unpublishable_below

    return {
        "critic": critic, "basis": basis, "agreement": agreement, "calibrated": calibrated,
        "needs": None if calibrated else needs(basis, good, seeded_ok, agreement, len(strict)),
        "lean": {"operator": ratings(operator), "critic": ratings(ours),
                 "refs": ratings(refs), "excepted": excepted, "unpublishable": unpublishable,
                 "won_by": won_by, "uncited_wins": uncited, "seeded": len(seeded), "seeded_found": found, "good": good,
                 "above": ratings(by_side["above"]), "below": ratings(by_side["below"])},
        "scores": [{"version": v, "critic": critic, "score": r["value"], "scale": r["unit"]}
                   for v, r in sorted(reviews.items())],
        "rated": [{"version": v, "score": r["value"], "scale": r["unit"],
                   "publish_as_is": (None if v not in unpub else unpub[v]["value"] == 1), "ref": r["source"]["ref"]}
                  for v, r in sorted(operator.items())],
        "operator_facts": {"vetoed": [v for v in unpublishable if unpub[v]["source"]["kind"] == "operator"],
                           "rated": sorted(v for v, r in operator.items() if r["source"]["kind"] == "operator")},
    }


def needs(basis, good: bool, seeded_ok: bool, a: dict, strict: int) -> str:
    """Why the critic is not calibrated, in the order the rule checks it."""
    n = a["anchors"]
    have = (f"it gave absolute scores to {n['above']} of {n['registered']['above']} above and {n['below']} of "
            f"{n['registered']['below']} below, vetoed versions included")
    reasons = []
    if basis is None:
        reasons.append(f"no basis: have the critic score at least {ANCHORS_MIN} above- and {ANCHORS_MIN} below-anchors "
                       f"({have}), or match the operator on a clear pair of absolute ratings")
    elif basis == "seeded" and good:
        reasons.append(f"seeded defects cannot calibrate a craft critic: score at least {ANCHORS_MIN} anchors on each "
                       f"side ({have}), or match the operator on a clear pair of absolute ratings")
    elif basis == "seeded" and not seeded_ok:
        reasons.append(f"it found {a['seeded_found']} of {a['seeded']} seeded defects")
    if a["concordant"] < strict:
        reasons.append(f"it orders {strict - a['concordant']} of the operator's {strict} clear pairs against him")
    if not a["anchors"]["ordered"]:
        reasons.append("it scores a below-anchor at or above an above-anchor")
    if not a["refs_above"]:
        reasons.append("it scores our work above a reference without a cited win" if a["uncited_wins"] == 0
                       else f"{a['uncited_wins']} of its wins against a reference cite no page or timestamp")
    if not a["unpublishable_below"]:
        reasons.append("it gave a win to, or scored above a reference, a version the operator vetoed")
    return "; ".join(reasons)


def work_progress(work: str, versions: list[str], kept: dict, comparisons_of, cal: dict, target: Fraction,
                  judge_ok: bool) -> dict:
    """The candidate is the newest kept version; a tie counts as half a win; ready needs the Wilson lower bound."""
    kept_versions = [v for v in versions if work_of(v) == work and kept.get(v) is True]
    candidate = kept_versions[-1] if kept_versions else None
    counted = comparisons_of(candidate) if candidate else []
    wins = qsum(counted)
    critical = sum(r["critical"] for r in counted)
    rate = wins / len(counted) if cal["calibrated"] and counted else None
    ready = bool(candidate and judge_ok and candidate not in cal["lean"]["unpublishable"]
                 and len(counted) >= MIN_COMPARISONS and critical == 0 and lower_bound_meets(wins, len(counted), target))
    return {"work": work, "candidate": candidate, "wins": num(wins), "comparisons": len(counted), "win_rate": num(rate),
            "interval": wilson(float(wins), len(counted)) if rate is not None else None,
            "critical_defects": critical if counted else None, "bar_met": ready,
            "_rate": rate, "_wins": wins, "_counted": counted}


def measure(ctx, ws: dict, rs: list[dict], previous: dict | None) -> dict:
    """The best work's win rate: a ready work first, then the higher rate, then more comparisons."""
    tier, tier_ids, all_refs = lane_tiers(ctx.model, ws)
    lane = ws.get("lane") or ""
    lane_anchors = [a for a in anchors(ctx.topic) if a["lane"] == lane and a["acquired"]]
    rs = sorted(rs + operator_rows(ctx.topic, ws["id"]), key=lambda r: parse_time(r["at"]))
    critics = sorted({r["judge"] for r in rs if r.get("judge", "").startswith("critic:")})
    cals = {c: calibration(c, rs, all_refs, lane_anchors) for c in critics}
    last_seen = {r["judge"]: i for i, r in enumerate(rs) if r.get("judge") in cals}
    last_win = {r["judge"]: i for i, r in enumerate(rs) if r["metric"] == "win" and r.get("judge") in cals}
    chosen = max(critics, key=lambda c: (cals[c]["calibrated"], last_win.get(c, -1), last_seen.get(c, -1)), default=None)
    cal = cals.get(chosen) or calibration("critic:none", rs, all_refs, lane_anchors)
    target = q(ws["measure"].get("target") if ws["measure"].get("target") is not None else BAR_DEFAULT)
    kept = kept_now(rs)
    versions = list(dict.fromkeys(r["version"] for r in rs if "version" in r and not is_reference(r["version"])))
    wins_of = [r for r in verdicts(rs, "win", chosen) if r["target"] in tier_ids] if chosen else []

    def comparisons_of(version):
        return [r for r in wins_of if r["version"] == version]

    judge_ok = ws["judge"]["kind"] != "critic" or cal["calibrated"]
    works = [work_progress(w, versions, kept, comparisons_of, cal, target, judge_ok)
             for w in dict.fromkeys(map(work_of, versions))]
    best = max(works, key=lambda w: (w["bar_met"], w["_rate"] is not None, w["_rate"] or 0, w["comparisons"]), default=None)
    rate, counted = (best["_rate"], best["_counted"]) if best else (None, [])
    attempts = []  # each version with a keep verdict, in order of first reading, with its win rate
    for version in (v for v in versions if v in kept):
        cmp = comparisons_of(version)
        value = qsum(cmp) / len(cmp) if cmp and cal["calibrated"] else None
        attempts.append((kept[version], value, max(parse_time(r["at"]) for r in cmp) if cmp else None))
    series = [(at, v) for k, v, at in attempts if k and v is not None]
    newest = max((parse_time(r["at"]) for r in counted), default=None)
    bar_met = any(w["bar_met"] for w in works)
    goal = (ws.get("target") or {}).get("tier")
    public = [{k: v for k, v in w.items() if not k.startswith("_")} for w in works]
    head = public[works.index(best)] if best else {"candidate": None, "wins": 0, "comparisons": 0, "win_rate": None,
                                                    "interval": None, "critical_defects": None}
    return {
        "measure": rate, "unit": "win rate", "metric": "win", "as_of": newest, "series": series, "attempts": attempts,
        "progress": {"lane": ws.get("lane"), "tier": tier, "bar": num(target), "best_work": best["work"] if best else None,
                     **{k: head[k] for k in ("candidate", "wins", "comparisons", "win_rate", "interval", "critical_defects")},
                     "works": public, "rated": cal["rated"],
                     "critic_scores": [s for c in cals.values() for s in c["scores"]], "calibrated": cal["calibrated"],
                     "bar_met": bar_met,
                     "target": None if goal is None else {"lane": ws.get("lane"), "tier": goal,
                                                          "met": bar_met and tier is not None and goal <= tier}},
        "judge": {"kind": ws["judge"]["kind"], "critic": chosen, "agreement": cal["agreement"], "calibrated": cal["calibrated"],
                  "calibration_basis": cal["basis"], "needs": cal["needs"]},
        "lean": {"calib": cal["lean"], "target": fq(target), "tier": tier, "target_tier": goal,
                 "works": [{"candidate": w["candidate"], "wins": fq(w["_wins"]), "comparisons": w["comparisons"],
                            "critical": w["critical_defects"] or 0} for w in works]},
        "bar_met": bar_met, "calibrated": cal["calibrated"], "missing_tier": not tier_ids,
        "operator_facts": cal["operator_facts"],
        "remaining": max(Fraction(0), target - rate) if rate is not None and len(counted) >= MIN_COMPARISONS else None,
    }


def raised_tiers(topic) -> list[tuple[dict, list[str]]]:
    """Tiers frozen since the previous status in a lane that already had a bar, with the workstreams they serve."""
    before = previous_tiers(topic.previous)
    out = []
    for spec in (topic.model.get("references") or {}).get("tiers", []):
        t = {"lane": spec.get("lane") or "", "tier": spec["tier"], "items": [i["id"] for i in spec["items"]]}
        if spec.get("frozen_on") and t not in before and any(p["lane"] == t["lane"] for p in before):
            out.append((t, spec.get("workstreams") or []))
    return out


def raises(topic) -> list[dict]:
    """Per raised tier and climb workstream judged in its lane: the best kept version and critic the previous status
    named, and that version's recorded blind wins against the new tier's items (a tie is half)."""
    prior = {w["id"]: w for w in (topic.previous or {}).get("workstreams", [])}
    out = []
    for t, scope in raised_tiers(topic):
        for ws in topic.model["workstreams"]:
            if ws["shape"] != "climb" or (ws.get("lane") or "") != t["lane"] or (scope and ws["id"] not in scope):
                continue
            was = prior.get(ws["id"]) or {}
            version, critic = (was.get("progress") or {}).get("candidate"), (was.get("judge") or {}).get("critic")
            rs = [r for r in topic.readings if r["ws"] == ws["id"] and r.get("version") == version
                  and r.get("target") in t["items"]]
            counted = verdicts(rs, "win", critic) if version and critic else []
            out.append({"lane": t["lane"], "tier": t["tier"], "ws": ws["id"], "version": version, "critic": critic,
                        "wins": fq(qsum(counted)), "comparisons": len(counted),
                        "bar": fq(q(ws["measure"].get("target") if ws["measure"].get("target") is not None else BAR_DEFAULT))})
    return out


def raise_problems(topic) -> list[str]:
    """`check` refuses an easier tier: a raised bar must be one the best kept version currently fails."""
    rows, problems = raises(topic), []
    for t, _ in raised_tiers(topic):
        name = f"frozen reference tier {t['tier']} (lane {t['lane'] or 'none'})"
        mine = [r for r in rows if r["lane"] == t["lane"] and r["tier"] == t["tier"]]
        if not mine:
            problems.append(f"{name} raises the bar, but no climb workstream is judged against it")
        for r in mine:
            wins, n, bar = q(r["wins"]), r["comparisons"], q(r["bar"])
            if n < MIN_COMPARISONS or wins >= bar * n:
                problems.append(f"{name} raises the bar, but {r['ws']}'s best kept version {r['version'] or '(none)'} has "
                                f"{num(wins)} blind wins in {n} comparisons against it (needs at least {MIN_COMPARISONS} "
                                f"and a win rate below {num(bar)}): freeze a tier it currently fails")
    return problems


def topic_summary(topic) -> dict:
    """The facts Lean checks for the whole topic: frozen anchors now and before, and the evidence for raised tiers."""
    return {"anchors": anchor_rows(anchors(topic)),
            "previous_anchors": anchor_rows((topic.previous or {}).get("anchors", [])),
            "raises": [{k: r[k] for k in ("lane", "tier", "wins", "comparisons", "bar")} for r in raises(topic)]}


def anchors_section(topic, ctx, rows) -> list[dict]:
    return anchors(topic)
