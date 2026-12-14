#!/usr/bin/env python3
"""Keep Scenario QA's defect queue and publish investigated accounts to Memory."""

import argparse
from contextlib import closing, contextmanager
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import re
import sqlite3
import subprocess
import sys

MEMBER_HOME = Path(__file__).resolve().parent
DEFAULT_SCOPE = "agent-memory"
CATEGORIES = ("defect-report", "resolution-update")
STATUSES = {"suspected", "open", "fixed", "inconclusive", "dismissed"}
TERMINAL = {"fixed", "dismissed"}
SEVERITIES = ("blocker", "major", "minor")
PUBLICATION_BATCH_SIZE = 100
_UNSET = object()

# A publication cannot cite its own receipt as evidence. Imported baselines
# stored the source report in this slot before an account was published.
PUBLISHED_ENTRY = """
    CASE WHEN EXISTS (
        SELECT 1 FROM json_each(accounts.account, '$.evidence_ids')
        WHERE value=accounts.entry_id
    ) THEN NULL ELSE accounts.entry_id END
"""


def encode(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def required(data, key):
    if not isinstance(data, dict):
        raise ValueError("expected a JSON object")
    value = data.get(key)
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{key} is required")
    return value.strip()


def string_list(data, key):
    values = data.get(key, [])
    if not isinstance(values, list) or any(not isinstance(v, str) or not v.strip() for v in values):
        raise ValueError(f"{key} must be an array of nonempty strings")
    return sorted({value.strip() for value in values})


def observed_at(data):
    try:
        stamp = datetime.fromisoformat(required(data, "observed_at").replace("Z", "+00:00"))
        if stamp.tzinfo is None:
            raise ValueError()
    except ValueError:
        raise ValueError("observed_at must be the evidence time in RFC 3339 with a timezone") from None
    return stamp.astimezone(timezone.utc).isoformat(timespec="microseconds")


def optional_review_at(data):
    if "next_review_at" not in data or data["next_review_at"] is None:
        return None
    value = data["next_review_at"]
    if (not isinstance(value, str) or
            not re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})", value.strip())):
        raise ValueError("next_review_at must be an RFC 3339 timestamp with a timezone or null")
    try:
        stamp = datetime.fromisoformat(value.strip().replace("Z", "+00:00"))
        if stamp.tzinfo is None:
            raise ValueError()
    except ValueError:
        raise ValueError("next_review_at must be an RFC 3339 timestamp with a timezone or null") from None
    return stamp.astimezone(timezone.utc).isoformat(timespec="microseconds")


def state_from(data):
    status = required(data, "status")
    if status not in STATUSES:
        raise ValueError(f"unknown status {status!r}")
    return dict(scope=required(data, "scope"), status=status, observed_at=observed_at(data),
                summary=required(data, "summary"), evidence_ids=string_list(data, "evidence_ids"))


def severity_from(data, account):
    if "severity" in data:
        severity = required(data, "severity")
        if severity not in SEVERITIES:
            raise ValueError(f"invalid severity {severity!r}")
        account["severity"] = severity


def memory(*args):
    result = subprocess.run(["vrooli-memory", *args], capture_output=True, text=True, timeout=90)
    if result.returncode:
        operation = " ".join(args[:2]) if args[0] == "journal" else args[0]
        raise ValueError(f"vrooli-memory {operation}: {result.stderr.strip() or result.stdout.strip()}")
    return json.loads(result.stdout)


def leaf(scope, observation_id):
    response = memory("recall", "zoom", "--scope", scope, "--json", "--", observation_id)
    return next((entry for entry in response.get("constituents", []) if entry.get("entry_id") == observation_id), None)


def require_leaf(scope, observation_id):
    entry = leaf(scope, observation_id)
    if not entry:
        raise ValueError(f"evidence {observation_id!r} did not resolve through zoom in {scope}")
    return entry


def connect(path):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    os.close(os.open(path, os.O_CREAT | os.O_RDONLY, 0o600))
    db = sqlite3.connect(path, timeout=15, isolation_level=None)
    db.row_factory = sqlite3.Row
    db.executescript("""
        PRAGMA synchronous=FULL;
        CREATE TABLE IF NOT EXISTS checkpoints (
            memory_scope TEXT NOT NULL, category_id TEXT NOT NULL, sequence INTEGER NOT NULL,
            PRIMARY KEY (memory_scope, category_id)
        );
        CREATE TABLE IF NOT EXISTS notices (
            memory_scope TEXT NOT NULL, observation_id TEXT NOT NULL, sequence INTEGER NOT NULL,
            category_id TEXT NOT NULL, decision TEXT,
            PRIMARY KEY (memory_scope, observation_id)
        );
        CREATE INDEX IF NOT EXISTS notices_pending ON notices(memory_scope,sequence) WHERE decision IS NULL;
        CREATE TABLE IF NOT EXISTS cases (
            case_id TEXT PRIMARY KEY, memory_scope TEXT NOT NULL, account TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS accounts (
            id INTEGER PRIMARY KEY, case_id TEXT NOT NULL, revision INTEGER NOT NULL,
            memory_scope TEXT NOT NULL, account TEXT NOT NULL, entry_id TEXT,
            UNIQUE (case_id, revision)
        );
        CREATE TABLE IF NOT EXISTS monitored_publications (
            run_id TEXT PRIMARY KEY, memory_scope TEXT NOT NULL, account_ids TEXT NOT NULL
        );
    """)
    return db


@contextmanager
def write(db):
    db.execute("BEGIN IMMEDIATE")
    try:
        yield
    except BaseException:
        db.rollback()
        raise
    else:
        db.commit()


def sync(db, scope, max_pages):
    added = 0
    more = []
    for category in CATEGORIES:
        for _ in range(max_pages):
            checkpoint = db.execute(
                "SELECT sequence FROM checkpoints WHERE memory_scope=? AND category_id=?", (scope, category)
            ).fetchone()
            after = checkpoint["sequence"] if checkpoint else 0
            response = memory("journal", "notices", "--scope", scope, "--after", str(after),
                              "--limit", "100", "--json", "--", category)
            page = response.get("notices", [])
            last = after
            with write(db):
                for notice in page:
                    sequence = int(notice["sequence"])
                    if sequence <= last or notice["scope"] != scope or notice["category_id"] != category:
                        raise ValueError("classification notice page does not match its stream and checkpoint")
                    row = db.execute(
                        """INSERT INTO notices(memory_scope,observation_id,sequence,category_id) VALUES (?,?,?,?)
                           ON CONFLICT(memory_scope,observation_id) DO NOTHING""",
                        (scope, required(notice, "observation_id"), sequence, category),
                    )
                    added += row.rowcount
                    last = sequence
                db.execute(
                    """INSERT INTO checkpoints VALUES (?,?,?)
                       ON CONFLICT(memory_scope, category_id)
                       DO UPDATE SET sequence=max(checkpoints.sequence,excluded.sequence)""", (scope, category, last)
                )
            if len(page) < 100:
                break
        else:
            more.append(category)
    return dict(accepted=added, more_categories=more)


def pending(db, scope, limit=10):
    rows = db.execute(
        """SELECT memory_scope,observation_id,sequence,category_id FROM notices
           WHERE memory_scope=? AND decision IS NULL ORDER BY sequence LIMIT ?""", (scope, limit)
    )
    return [dict(row) for row in rows]


def review(db, scope, observation_id, query):
    if not observation_id:
        queue = pending(db, scope, 1)
        if not queue:
            return {"pending": False}
        observation_id = queue[0]["observation_id"]
    source = require_leaf(scope, observation_id)
    query = query or required(source, "text")[:1200]
    recall = memory("recall", "--scope", scope, "--limit", "8", "--json", "--", query)
    recalled_ids = [hit["entry_id"] for hit in recall.get("hits", []) if hit.get("entry_id")]
    related_cases = cases_for_evidence(db, scope, [observation_id, *recalled_ids])
    return dict(observation_id=observation_id, memory_scope=scope, source=source,
                related=recall, related_cases=related_cases)


def cases_for_evidence(db, scope, entries):
    rows = db.execute(
        """SELECT DISTINCT cases.case_id FROM cases JOIN accounts ON accounts.case_id=cases.case_id
           WHERE cases.memory_scope=? AND (
               accounts.entry_id IN (SELECT value FROM json_each(?))
               OR EXISTS (
                   SELECT 1 FROM json_each(cases.account,'$.evidence_ids')
                   WHERE value IN (SELECT value FROM json_each(?))
               )
           ) ORDER BY cases.case_id""", (scope, encode(entries), encode(entries))
    )
    return [row["case_id"] for row in rows]


def lookup(db, case_id):
    row = db.execute("SELECT memory_scope,account FROM cases WHERE case_id=?", (case_id,)).fetchone()
    if row is None:
        raise ValueError(f"unknown defect case {case_id!r}")
    return row["memory_scope"], json.loads(row["account"])


def save_account(db, scope, account):
    payload = encode(account)
    case_id = account["case_id"]
    db.execute(
        """INSERT INTO cases VALUES (?,?,?) ON CONFLICT(case_id) DO UPDATE SET account=excluded.account""",
        (case_id, scope, payload),
    )
    db.execute(
        "INSERT INTO accounts(case_id,revision,memory_scope,account) VALUES (?,?,?,?)",
        (case_id, account["revision"], scope, payload),
    )


def seed(db, records):
    if not isinstance(records, list):
        raise ValueError("seed input must be an array of confirmed imported case records")
    inserted = 0
    with write(db):
        for item in records:
            case_id = required(item, "case_id")
            if not re.fullmatch(r"defect-legacy-[a-zA-Z0-9_-]+", case_id):
                raise ValueError(f"invalid legacy case ID {case_id!r}")
            scope = required(item, "memory_scope")
            states = sorted(map(state_from, item["states"]), key=lambda state: state["scope"])
            if not states or len({state["scope"] for state in states}) != len(states):
                raise ValueError("seed cases require one or more unique evidence scopes")
            evidence = sorted(set(string_list(item, "evidence_ids")).union(*(state["evidence_ids"] for state in states)))
            if not evidence or any(not state["evidence_ids"] for state in states):
                raise ValueError(f"{case_id} requires a Memory evidence ID for each imported state")
            for state in states:
                state.update(opened_at=state["observed_at"], decision_revision=1,
                             decision_source_id=state["evidence_ids"][0])
            account = dict(case_id=case_id, revision=1, title=required(item, "title"),
                           owner=required(item, "owner"), next_action=required(item, "next_action"),
                           states=states, evidence_ids=evidence,
                           created_at=min(state["observed_at"] for state in states))
            severity_from(item, account)
            baseline = item.get("baseline_entry_id")
            if baseline is not None and baseline not in evidence:
                raise ValueError(f"{case_id} baseline_entry_id must identify imported evidence linked to the case")
            prior = db.execute(
                "SELECT memory_scope,account FROM accounts WHERE case_id=? AND revision=1", (case_id,)
            ).fetchone()
            if prior:
                if prior["memory_scope"] != scope or prior["account"] != encode(account):
                    raise ValueError(f"seed input conflicts with the imported baseline for {case_id}")
                continue
            save_account(db, scope, account)
            inserted += 1
    return dict(seeded=inserted)


def prior_decision(db, scope, observation_id, decision):
    row = db.execute("SELECT decision FROM notices WHERE memory_scope=? AND observation_id=?",
                     (scope, observation_id)).fetchone()
    if row is None or row["decision"] is None:
        return None
    prior = json.loads(row["decision"])
    if prior["request"] != decision:
        raise ValueError("observation already handled; capture follow-up evidence for a new decision")
    return prior["result"]


def apply_state(account, update):
    existing = next((state for state in account["states"] if state["scope"] == update["scope"]), None)
    if existing and update["observed_at"] < existing["observed_at"]:
        return "history"
    if existing and existing["status"] in {"fixed", "open"} and update["status"] == "suspected":
        return "history"
    if existing and update["observed_at"] == existing["observed_at"] and update["status"] != existing["status"]:
        update = dict(update, status="inconclusive",
                      summary=f"Conflicting evidence. {existing['summary']} / {update['summary']}",
                      evidence_ids=sorted(set(existing["evidence_ids"] + update["evidence_ids"])))
    if existing and update["observed_at"] == existing["observed_at"]:
        update = dict(update, evidence_ids=sorted(set(existing["evidence_ids"] + update["evidence_ids"])))
    if existing and (existing["status"] not in TERMINAL or update["status"] in TERMINAL):
        update["opened_at"] = existing.get("opened_at", existing["observed_at"])
    account["states"] = sorted(
        [state for state in account["states"] if state["scope"] != update["scope"]] + [update],
        key=lambda state: state["scope"],
    )
    return "current"


def decide(db, scope, decision):
    observation_id = required(decision, "observation_id")
    action = required(decision, "action")
    if action not in {"new", "update", "history", "handoff", "dismiss"}:
        raise ValueError(f"unknown action {action!r}")
    if "next_review_at" in decision and action not in {"new", "update", "handoff"}:
        raise ValueError("next_review_at is only supported for new, update, or handoff decisions")
    review_at = optional_review_at(decision) if "next_review_at" in decision else _UNSET
    prior = prior_decision(db, scope, observation_id, decision)
    if prior is not None:
        return prior
    observations = set(string_list(decision, "evidence_ids")) | {observation_id}
    updates = []
    if action == "dismiss":
        required(decision, "reason")
    elif action in {"history", "handoff"}:
        required(decision, "reason")
        if action == "handoff" and not any(field in decision for field in ("owner", "next_action")):
            raise ValueError("handoff requires the new owner or next action")
    else:
        updates = [state_from(state) for state in decision.get("states", [decision])]
        if not updates or len({state["scope"] for state in updates}) != len(updates):
            raise ValueError("a decision requires at least one state with unique scope labels")
        for state in updates:
            state["evidence_ids"] = sorted(observations.union(state["evidence_ids"]))
        observations.update(entry for state in updates for entry in state["evidence_ids"])
    for entry_id in sorted(observations):
        require_leaf(scope, entry_id)

    with write(db):
        prior = prior_decision(db, scope, observation_id, decision)
        if prior is not None:
            return prior
        result = dict(observation_id=observation_id, action=action)
        if action != "dismiss":
            result.update(advance_case(db, scope, observation_id, action, decision, sorted(observations), updates,
                                       review_at))
        db.execute(
            """INSERT INTO notices(memory_scope,observation_id,sequence,category_id,decision) VALUES (?,?,0,'',?)
               ON CONFLICT(memory_scope,observation_id) DO UPDATE SET decision=excluded.decision""",
            (scope, observation_id, encode(dict(request=decision, result=result))),
        )
    return result


def advance_case(db, scope, observation_id, action, decision, observations, updates, review_at=_UNSET):
    if action == "new":
        associated = cases_for_evidence(db, scope, [observation_id])
        if associated:
            raise ValueError(f"observation is already linked to {', '.join(associated)}; update that case")
        case_id = "defect-" + hashlib.sha256(f"{scope}/{observation_id}".encode()).hexdigest()[:24]
        account = dict(case_id=case_id, revision=0, title=required(decision, "title"),
                       owner=required(decision, "owner"), next_action=required(decision, "next_action"),
                       states=[], evidence_ids=[], created_at=min(state["observed_at"] for state in updates))
    else:
        case_id = required(decision, "case_id")
        case_scope, account = lookup(db, case_id)
        if scope != case_scope:
            raise ValueError(f"{case_id} belongs to Memory scope {case_scope}")
    previous_claims = account.get("reconciled_ids", [
        state["decision_source_id"] for state in account["states"]
        if state.get("decision_source_id") in account["evidence_ids"]
    ])
    was_open = any(state["status"] not in TERMINAL for state in account["states"])
    account["revision"] += 1
    for update in updates:
        update.update(opened_at=update["observed_at"], decision_revision=account["revision"],
                      decision_source_id=observation_id)
    effects = {apply_state(account, update) for update in updates}
    effect = "current" if "current" in effects else "history"
    supersedes = set(string_list(decision, "supersedes_scopes"))
    if supersedes:
        prior_states = {state["scope"]: state for state in account["states"]}
        if (action != "update" or effects != {"current"} or supersedes.intersection(u["scope"] for u in updates)
                or not supersedes.issubset(prior_states)
                or any(prior_states[scope]["observed_at"] > min(u["observed_at"] for u in updates) for scope in supersedes)):
            raise ValueError("supersedes_scopes must refer to older states fully replaced by the current update")
        account["states"] = [state for state in account["states"] if state["scope"] not in supersedes]
    if effect == "current":
        severity_from(decision, account)
        is_open = any(state["status"] not in TERMINAL for state in account["states"])
        if action == "update" and not was_open and is_open:
            required(decision, "next_action")
    if action == "handoff":
        effect = "handoff"
    if effect in {"current", "handoff"}:
        for field in ("owner", "next_action"):
            if field in decision:
                account[field] = required(decision, field)
    if review_at is not _UNSET:
        if review_at is None:
            account.pop("next_review_at", None)
        else:
            account["next_review_at"] = review_at
    if action in {"history", "handoff"}:
        account["last_update"] = required(decision, "reason")
    else:
        account.pop("last_update", None)
    account["evidence_ids"] = sorted(set(account["evidence_ids"] + observations))
    account["reconciled_ids"] = sorted(set(previous_claims + ([observation_id] if action != "handoff" else [])))
    save_account(db, scope, account)
    return dict(case_id=case_id, revision=account["revision"], effect=effect)


def managed_run_id():
    if not os.environ.get("VROOLI_AGENT_IDENTITY_TOKEN"):
        return None
    result = subprocess.run(["agent-manager", "run", "identity", "--json"],
                            capture_output=True, text=True, timeout=15)
    if result.returncode:
        raise ValueError("could not verify the managed run's publication boundary")
    identity = json.loads(result.stdout)
    if identity.get("valid") is not True:
        raise ValueError("Agent Manager returned an invalid run identity")
    return required(identity.get("claims"), "run_id")


def monitor_publications(db, scope, run_id):
    if not run_id:
        raise ValueError("monitored-sync requires a verified Agent Manager run")
    with write(db):
        previous = db.execute(
            "SELECT memory_scope FROM monitored_publications WHERE run_id=?", (run_id,),
        ).fetchone()
        if previous:
            if previous["memory_scope"] != scope:
                raise ValueError("this run already monitors a different Memory scope")
            return
        candidates = db.execute(
            f"""SELECT id FROM accounts WHERE memory_scope=? AND ({PUBLISHED_ENTRY}) IS NULL
                ORDER BY entry_id IS NOT NULL,id LIMIT ?""",
            (scope, PUBLICATION_BATCH_SIZE),
        ).fetchall()
        db.execute(
            "INSERT INTO monitored_publications(run_id,memory_scope,account_ids) VALUES (?,?,?)",
            (run_id, scope, encode([row["id"] for row in candidates])),
        )


def publish(db, limit, run_id=None):
    selection = None
    if db.execute("SELECT 1 FROM monitored_publications LIMIT 1").fetchone():
        run_id = run_id or managed_run_id()
        if run_id:
            batch = db.execute(
                "SELECT account_ids FROM monitored_publications WHERE run_id=?", (run_id,),
            ).fetchone()
            if batch:
                selection = batch["account_ids"]
    eligible = f"""({PUBLISHED_ENTRY}) IS NULL
                   AND (? IS NULL OR id IN (SELECT value FROM json_each(?)))"""
    filters = (selection, selection)
    published = 0
    for _ in range(limit):
        row = db.execute(
            f"SELECT * FROM accounts WHERE {eligible} ORDER BY entry_id IS NOT NULL,id LIMIT 1",
            filters,
        ).fetchone()
        if row is None:
            break
        account = json.loads(row["account"])
        body = f"{account['title']} ({account['case_id']})\n" + "\n".join(
            f"{state['scope']} · {state['status']} · {state['summary']}" for state in account["states"]
        )
        request_key = f"scenario-qa/{account['case_id']}/{account['revision']}"
        receipt = memory("remember", "--scope", row["memory_scope"], "--request-key", request_key,
                         "--routing-hint", "defect-account", "--evidence", row["account"], "--json", "--", body)
        entries = receipt.get("entries", [])
        if len(entries) != 1:
            raise ValueError(f"Memory did not return one receipt for {request_key}")
        entry_id = required(entries[0], "id")
        if entry_id in account["evidence_ids"]:
            raise ValueError(f"Memory returned a source observation instead of the receipt for {request_key}")
        with write(db):
            updated = db.execute(
                "UPDATE accounts SET entry_id=? WHERE id=? AND entry_id IS ?",
                (entry_id, row["id"], row["entry_id"]),
            )
        published += updated.rowcount
    remaining = db.execute(f"SELECT count(*) FROM accounts WHERE ({PUBLISHED_ENTRY}) IS NULL").fetchone()[0]
    result = dict(published=published, pending_publications=remaining)
    if selection is not None:
        result["monitored_batch"] = dict(
            run_id=run_id,
            selected=db.execute("SELECT json_array_length(?)", (selection,)).fetchone()[0],
            pending=db.execute(f"SELECT count(*) FROM accounts WHERE {eligible}", filters).fetchone()[0],
        )
    return result


def status(db, scope, verbose):
    result = {
        "checkpoints": {row["category_id"]: row["sequence"] for row in db.execute(
            "SELECT category_id,sequence FROM checkpoints WHERE memory_scope=?", (scope,))},
        "pending_count": db.execute(
            "SELECT count(*) FROM notices WHERE memory_scope=? AND decision IS NULL", (scope,)).fetchone()[0],
        "pending_publications": db.execute(
            f"SELECT count(*) FROM accounts WHERE memory_scope=? AND ({PUBLISHED_ENTRY}) IS NULL", (scope,)).fetchone()[0],
    }
    if verbose:
        result["pending"] = pending(db, scope)
    return result


def cases(db, scope, after, limit, include_closed, severity):
    rows = db.execute(
        f"""SELECT cases.case_id,cases.account,({PUBLISHED_ENTRY}) AS entry_id
           FROM cases JOIN accounts ON cases.case_id=accounts.case_id
               AND accounts.revision=json_extract(cases.account,'$.revision')
           WHERE cases.memory_scope=? AND cases.case_id>?
           AND (?='' OR json_extract(cases.account,'$.severity')=?)
           AND (? OR EXISTS (
               SELECT 1 FROM json_each(cases.account,'$.states')
               WHERE json_extract(value,'$.status') NOT IN ('fixed','dismissed')
           )) ORDER BY cases.case_id LIMIT ?""", (scope, after, severity, severity, include_closed, limit + 1)
    ).fetchall()
    return dict(cases=[dict(json.loads(row["account"]), published_entry_id=row["entry_id"]) for row in rows[:limit]],
                next_cursor=rows[limit - 1]["case_id"] if len(rows) > limit else "")


def read_json(path):
    if path == "-":
        return json.load(sys.stdin)
    with open(path, encoding="utf-8") as source:
        return json.load(source)


def positive(value):
    number = int(value)
    if not 1 <= number <= 500:
        raise argparse.ArgumentTypeError("enter a number from 1 through 500")
    return number


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state", type=Path, default=MEMBER_HOME / "state" / "triage.sqlite3",
                        help="Path to the investigator's local state database")
    parser.add_argument("--scope", default=DEFAULT_SCOPE, help="Memory ledger scope")
    commands = parser.add_subparsers(dest="command", required=True)
    sync_command = commands.add_parser("sync", help="Accept notices and publish pending case revisions")
    sync_command.add_argument("--pages", type=positive, default=1, help="Maximum pages per category")
    monitored = commands.add_parser("monitored-sync", help="Limit this managed run to one fixed publication batch")
    monitored.add_argument("--pages", type=positive, default=1, help="Maximum pages per category")
    commands.add_parser("status", help="Report checkpoints and pending work")
    review_command = commands.add_parser("review", help="Recall and zoom the next or specified observation")
    review_command.add_argument("observation_id", nargs="?")
    review_command.add_argument("--query", help="Refine the recall query")
    decision_command = commands.add_parser("decide", help="Record and publish an evidence-backed disposition")
    decision_command.add_argument("decision", help="Decision JSON file, or - for stdin")
    show_command = commands.add_parser("show", help="Read the owner, next action, and scoped status of a case")
    show_command.add_argument("case_id")
    cases_command = commands.add_parser("cases", help="List open cases with owners and next actions")
    cases_command.add_argument("--after", default="", help="Continue after this case ID")
    cases_command.add_argument("--limit", type=positive, default=100)
    cases_command.add_argument("--all", action="store_true", help="Include closed cases")
    cases_command.add_argument("--severity", choices=SEVERITIES, default="", help="Filter by recorded severity")
    seed_command = commands.add_parser("seed", help="Import verified legacy cases into the owner queue")
    seed_command.add_argument("input", help="JSON array file with imported case baselines")
    publish_command = commands.add_parser("publish", help="Replay durable unpublished case revisions")
    publish_command.add_argument("--limit", type=positive, default=PUBLICATION_BATCH_SIZE)
    args = parser.parse_args()
    try:
        with closing(connect(args.state)) as db:
            if args.command in {"sync", "monitored-sync"}:
                run_id = None
                if args.command == "monitored-sync":
                    run_id = managed_run_id()
                    monitor_publications(db, args.scope, run_id)
                # Catch up intake before publishing so a writer outage cannot hide new work.
                response = {**sync(db, args.scope, args.pages), **publish(db, PUBLICATION_BATCH_SIZE, run_id),
                            **status(db, args.scope, True)}
            elif args.command == "status":
                response = status(db, args.scope, True)
            elif args.command == "review":
                response = review(db, args.scope, args.observation_id, args.query)
            elif args.command == "decide":
                response = decide(db, args.scope, read_json(args.decision))
                try:
                    response["publication"] = publish(db, PUBLICATION_BATCH_SIZE)
                except (ValueError, OSError, subprocess.TimeoutExpired):
                    print(f"Decision saved locally for {response['observation_id']}. Retry publish when Memory recovers.", file=sys.stderr)
                    raise
            elif args.command == "show":
                scope, response = lookup(db, args.case_id)
                receipt = db.execute(
                    f"SELECT ({PUBLISHED_ENTRY}) AS entry_id FROM accounts WHERE case_id=? AND revision=?",
                    (args.case_id, response["revision"]),
                ).fetchone()
                response = dict(response, memory_scope=scope, published_entry_id=receipt["entry_id"])
            elif args.command == "cases":
                response = cases(db, args.scope, args.after, args.limit, args.all, args.severity)
            elif args.command == "seed":
                response = seed(db, read_json(args.input))
            else:
                response = publish(db, args.limit)
        print(json.dumps(response, indent=2, ensure_ascii=False))
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error, subprocess.TimeoutExpired) as err:
        print(f"Triage failed: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
