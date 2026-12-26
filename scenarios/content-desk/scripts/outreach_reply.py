#!/usr/bin/env python3
"""Deterministic reply classification and branch routing for outreach.

This module classifies an inbound reply into one of the 22 reviewed branch
classes, routes it to the exact branch node in the sequence, renders the
reply copy with only verified/operator tokens, and stages it in the store as a
draft for operator review. It never sends and never stores the raw reply body
in the repository store (only a hash, length and classification; Vrooli Mail
owns the message).
"""
from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any

import outreach_store as store

CLASSES = (
    "positive", "curious", "send_info", "price", "not_now_dated",
    "not_now_indefinite", "no", "wrong_person", "referral", "already_have",
    "busy", "no_mail", "call_requested", "opt_out", "who_are_you",
    "how_got_email", "after_call", "proposal_sent", "stall", "won", "lost",
    "reengage",
)

# Sequence trigger aliases -> canonical class.
TRIGGER_TO_CLASS = {
    "call": "call_requested",
    "agency": "already_have",
    "proposal": "proposal_sent",
    "kickoff": "won",
    "text_request": "call_requested",
    "not_appropriate": "no",
    "already_postcards": "already_have",
    "slow_period": "not_now_dated",
}

CLASS_TO_TRIGGERS = {
    "call_requested": ("call_requested", "call"),
    "already_have": ("already_have", "agency"),
    "proposal_sent": ("proposal_sent", "proposal"),
    "won": ("won", "kickoff"),
}

MONTH_RE = r"(january|february|march|april|may|june|july|august|september|october|november|december|jan|feb|mar|apr|jun|jul|aug|sep|sept|oct|nov|dec)"
DATE_SIGNAL_RE = re.compile(
    rf"\b({MONTH_RE}|next\s+(week|month|quarter|season|spring|summer|fall|winter|year)|"
    r"in\s+(\d+|one|two|three|four|five|six)\s+(week|weeks|month|months)|"
    r"after\s+(the\s+)?(holidays|new\s+year|season|summer|winter)|"
    r"in\s+(20\d\d|spring|summer|fall|winter)|"
    r"(monday|tuesday|wednesday|thursday|friday|saturday|sunday))\b",
    re.I,
)

AUTO_REPLY_RE = re.compile(
    r"\b(out of (the )?office|automatic reply|auto[- ]?reply|auto[- ]?response|"
    r"on vacation|will be (out|away) of (the )?office|this is an automated|"
    r"delivery status notification|undeliverable|mailbox full|address not found|"
    r"message could not be delivered)\b",
    re.I,
)

# Ordered rules. More consequential/authoritative classes come first.
RULES: list[tuple[str, re.Pattern[str]]] = [
    ("opt_out", re.compile(
        r"\b(unsubscribe|opt[\s-]?out|take me off|remove me|remove my (email|contact|address)|"
        r"stop (contacting|emailing|messaging|writing|sending)|do not contact|don'?t contact|"
        r"leave me alone|no more (emails|contact|messages)|quit (emailing|contacting)|"
        r"please remove)\b", re.I)),
    ("no_mail", re.compile(
        r"\b((don'?t|do not|stop|no more) (email|emails|emailing|mail|mailing|send me (emails|mail))|"
        r"remove me from (your )?(email|mailing) list|take me off your (email|mailing) list)\b", re.I)),
    ("how_got_email", re.compile(
        r"\b(how did you (get|find)|where did you (get|find)|who gave you|"
        r"how did my email|where did my (email|info)|why are you emailing)\b", re.I)),
    ("who_are_you", re.compile(
        r"\b(who (is this|are you)|what company are you|what is this (about|from)|"
        r"is this a bot|are you (a )?(bot|human|salesperson)|are you real)\b", re.I)),
    ("price", re.compile(
        r"\b(how much|price|pricing|cost|costs|fee|fees|rate|rates|quote|quotation|"
        r"charge|charges|budget|retainer|invoice|\$\s?\d|dollars)\b", re.I)),
    ("call_requested", re.compile(
        r"\b(call me|give me a call|phone call|(let'?s|can we|happy to|would you) (do a )?(call|talk on the phone)|"
        r"schedule a call|book a call|set up a call|hop on a call|talk on the phone|"
        r"when can we talk|available for a call|call (me|us) (at|on|tomorrow|today))\b", re.I)),
    ("wrong_person", re.compile(
        r"\b(wrong person|not (the|my) (right )?(person|area|department|team)|not me|"
        r"i don'?t handle|i do not handle|i'?m not the one|not my (area|department|thing)|"
        r"i only handle|i handle a different)\b", re.I)),
    ("referral", re.compile(
        r"\b(reach out to|contact (?!me)|speak (to|with)|talk to|email (?!me)|cc'?ing|"
        r"copying|loop in|better person|right person is|you should (contact|reach|email|talk)|"
        r"forwarded (this|your))\b", re.I)),
    ("already_have", re.compile(
        r"\b(already (have|use|work with|run|do|use)|we use|currently (use|working with|with)|"
        r"existing (agency|vendor|provider|service)|have (an? )?(agency|vendor|person|team|system)|"
        r"we handle (it )?in[- ]house|in[- ]house|no need for another|we'?re covered)\b", re.I)),
    ("reengage", re.compile(
        r"\b(remember me|back in touch|reaching out again|following up as promised|"
        r"you mentioned to check back|you said to reach out)\b", re.I)),
    ("not_now_dated", re.compile(
        r"\b(not now|not right now|later|next (week|month|quarter|season|spring|summer|fall|winter|year)|"
        r"revisit|circle back|check back|reach (out|back) (in|after|next)|"
        r"try (me|us) (again )?(in|after|next)|after (the )?(holidays|new year|season))\b", re.I)),
    ("not_now_indefinite", re.compile(
        r"\b(not at this time|not currently|maybe (another time|some other time)|"
        r"not right now|not now|some other time)\b", re.I)),
    ("no", re.compile(
        r"\b(not interested|no thanks|no thank you|not a fit|not for us|"
        r"we(?:'re| are) (all )?set|hard pass|decline|we don'?t need|no need( for (this|that|it))?|"
        r"not looking|don'?t reach out|do not reach out)\b", re.I)),
    ("busy", re.compile(
        r"\b(swamped|slammed|snowed under|too busy|very busy|busy (season|right now|at the moment)|"
        r"booked (out|solid)|no (spare )?time|at capacity|can'?t take on|can not take on|"
        r"fully booked|understaffed|no bandwidth)\b", re.I)),
    ("after_call", re.compile(
        r"\b(thanks? for (the|our) call|great talking|enjoyed (the|our) call|"
        r"following up on our call|as discussed on (the|our) call|thanks? for your time (on|today))\b", re.I)),
    ("won", re.compile(
        r"\b(go ahead|let'?s move forward|let'?s do it|we(?:'re| are) in|"
        r"send (me )?(the )?(invoice|contract|next steps|paperwork)|we(?:'ll| will) take it|"
        r"count us in|where do i sign|looks right,? let'?s|sounds good,? let'?s (start|move|go)|"
        r"we approve|proposal (is )?approved)\b", re.I)),
    ("lost", re.compile(
        r"\b(not moving forward|going another direction|going in a different direction|"
        r"go (another|a different) direction|decided to go with|we'?ve decided (not|to pass)|"
        r"decline (the|your) (proposal|offer)|can'?t proceed|cannot proceed|"
        r"not going to work out|not a good fit for us)\b", re.I)),
    ("proposal_sent", re.compile(
        r"\b(here is the proposal|attached is the proposal|proposal is attached|"
        r"i(?:'ve| have) sent the proposal|scope document|here is the one[- ]page scope)\b", re.I)),
    ("stall", re.compile(
        r"\b(checking back|following up on my|circling back|bumping this|did you get my|"
        r"any update|still waiting|haven'?t heard)\b", re.I)),
    ("send_info", re.compile(
        r"\b(send me|send (me )?(the |some |more |your )?(info|information|details|deck|"
        r"one[- ]pager|packet|overview|outline|pricing|summary)|email me (the|some|more)|can you send)\b", re.I)),
    ("curious", re.compile(
        r"\b(what is (it|this)|what does (it|that) do|how does (it|this|that) work|tell me more|"
        r"can you explain|what do you mean|sounds interesting|interesting|more details|"
        r"what exactly|curious|how (would|does) (that|this) work)\b", re.I)),
    ("positive", re.compile(
        r"\b(i'?m interested|we'?re interested|interested in|sounds good|"
        r"happy to (chat|talk|hear|learn|take a look)|would love to|open to (it|that|a chat)|"
        r"yes,? (let'?s|please|sure)|sure,? let'?s|let'?s talk|works for me|"
        r"please do|go for it|worth a (chat|conversation))\b", re.I)),
]

SINGLE_WORD_POSITIVE = re.compile(r"^\s*(yes|sure|ok(ay)?|sounds good|interested|let'?s go)[.!]?\s*$", re.I)
SINGLE_WORD_NO = re.compile(r"^\s*(no|nope|nah)[.!]?\s*$", re.I)
SINGLE_WORD_STOP = re.compile(r"^\s*(stop|stop it|stop please|please stop|unsubscribe)[.!]?\s*$", re.I)


def strip_quoted(text: str) -> str:
    """Keep only the new reply text, dropping quoted history and signatures."""
    if not text:
        return ""
    lines = text.replace("\r\n", "\n").replace("\r", "\n").split("\n")
    kept: list[str] = []
    for line in lines:
        stripped = line.strip()
        if stripped.startswith(">"):
            continue
        if re.match(r"^On .+ wrote:$", stripped, re.I):
            break
        if re.match(r"^From:\s", stripped, re.I) and len(kept) > 0:
            break
        if re.match(r"^_{5,}$", stripped):
            break
        if re.match(r"^-{2,}\s*Original Message\s*-{2,}$", stripped, re.I):
            break
        kept.append(line)
    # Drop common signature blocks (-- followed by contact details).
    out: list[str] = []
    for line in kept:
        if line.strip() == "--":
            break
        out.append(line)
    return "\n".join(out).strip()


def normalize(text: str) -> str:
    return re.sub(r"\s+", " ", text).strip().lower()


def classify(text: str, *, phase: str | None = None) -> dict:
    """Classify a reply deterministically. Unmatched or unsafe replies are held."""
    cleaned = strip_quoted(text)
    if not cleaned:
        return {"class": "hold", "confidence": 0.0, "ambiguous": True, "reason": "empty_or_quoted_only"}
    if AUTO_REPLY_RE.search(cleaned):
        return {"class": "hold", "confidence": 0.0, "ambiguous": True, "reason": "auto_reply_or_bounce"}
    n = normalize(cleaned)
    if SINGLE_WORD_STOP.match(n):
        return {"class": "opt_out", "confidence": 0.99, "ambiguous": False, "reason": "single_word_stop"}
    if SINGLE_WORD_NO.match(n):
        return {"class": "no", "confidence": 0.95, "ambiguous": False, "reason": "single_word_no"}
    if SINGLE_WORD_POSITIVE.match(n):
        return {"class": "positive", "confidence": 0.85, "ambiguous": False, "reason": "single_word_positive"}
    for cls, pattern in RULES:
        if pattern.search(cleaned):
            if cls == "not_now_dated" and not DATE_SIGNAL_RE.search(cleaned):
                cls = "not_now_indefinite"
            return {"class": cls, "confidence": 0.8, "ambiguous": False, "reason": f"matched:{cls}"}
    # A message with only a date signal but no other class indicates a deferred time.
    if DATE_SIGNAL_RE.search(cleaned) and re.search(r"\b(not now|later|revisit|check back|try)\b", n):
        return {"class": "not_now_dated", "confidence": 0.7, "ambiguous": False, "reason": "date_signal"}
    return {"class": "hold", "confidence": 0.0, "ambiguous": True, "reason": "no_confident_class"}


TOKEN_RE = re.compile(r"\{\{([a-z_]+)\}\}")


def _branch_for(sequence: dict, cls: str) -> dict | None:
    """Find the branch node for a canonical class in SC2 or v1 sequence shapes."""
    triggers = {cls, *CLASS_TO_TRIGGERS.get(cls, ())}
    # SC2 shape: reply_branches with trigger.
    for branch in sequence.get("reply_branches", []) or []:
        trigger = branch.get("trigger")
        if trigger in triggers or TRIGGER_TO_CLASS.get(trigger) == cls:
            return {
                "id": branch.get("id"),
                "body": branch.get("body", ""),
                "next_state": branch.get("next_state") or branch.get("exit_state") or "operator_review",
                "terminal": bool(branch.get("terminal")) or branch.get("next_state") == "suppressed",
                "variables": branch.get("variables", []),
                "source": "sequence",
            }
    # v1 shape: nodes with trigger_class.
    for node in sequence.get("nodes", []) or []:
        if node.get("trigger_class") == cls:
            return {
                "id": node.get("id"),
                "body": node.get("body", ""),
                "next_state": node.get("next_state") or "operator_review",
                "terminal": node.get("kind") == "terminal" or node.get("next_state") == "terminal",
                "variables": node.get("variables", []),
                "source": "sequence",
            }
    return None


def _universal_branch(cls: str, outreach_dir: Path = store.OUTREACH) -> dict | None:
    path = outreach_dir / "sequences" / "universal-branches.json"
    if not path.exists():
        return None
    data = json.loads(path.read_text())
    entry = (data.get("classes") or {}).get(cls)
    if not entry:
        return None
    return {
        "id": f"BR-{cls.upper().replace('_', '-')}",
        "body": entry.get("body", ""),
        "next_state": entry.get("next_state") or "operator_review",
        "terminal": entry.get("next_state") == "terminal",
        "variables": [],
        "source": "universal",
    }


def render_tokens(
    body: str,
    *,
    campaign_id: str,
    lead: dict,
    setup: dict | None,
) -> tuple[str, list[str]]:
    """Render allowed tokens. Unknown tokens remain explicit placeholders."""
    is_scryr = campaign_id == "scryr-fence-south-jersey"
    values: dict[str, str] = {}
    values.update(store.setup_tokens(setup, campaign_id=campaign_id))
    if not is_scryr:
        org = lead.get("organization") or lead.get("display_label") or ""
        if org:
            values["company"] = org
        values["business_name"] = values.get("business_name", "")
    placeholders = {
        "first_name": "__VERIFY_PUBLIC_CONTACT_NAME__",
        "slot_1": "__SLOT_1__",
        "slot_2": "__SLOT_2__",
        "month": "__MONTH__",
        "sender_name": "__OPERATOR_SENDER_NAME__",
        "postal_address": "__OPERATOR_POSTAL_ADDRESS__",
    }
    if is_scryr:
        placeholders["company"] = "__COMPANY_FROM_PRIVATE_STORE__"
        placeholders["business_name"] = "__BUSINESS_NAME_FROM_PRIVATE_STORE__"
    else:
        placeholders.setdefault("company", lead.get("organization") or "__COMPANY_FROM_PUBLIC_SOURCE__")
        placeholders.setdefault("business_name", values.get("business_name") or "__OPERATOR_BUSINESS_NAME__")

    missing: list[str] = []

    def substitute(match: re.Match[str]) -> str:
        token = match.group(1)
        value = values.get(token)
        if value:
            return value
        if token in placeholders:
            missing.append(token)
            return placeholders[token]
        missing.append(token)
        return f"__{token.upper()}__"

    rendered = TOKEN_RE.sub(substitute, body)
    # dedupe preserving order
    missing = list(dict.fromkeys(missing))
    return rendered, missing


def _suppress_for_reply(
    conn,
    campaign_id: str,
    lead: dict,
    cls: str,
    export_path: Path | None = None,
) -> list[dict]:
    added = []
    lead_id = lead["lead_id"]
    contact = lead.get("public_contact") or ""
    email = contact if "@" in contact else None
    is_scryr = campaign_id == "scryr-fence-south-jersey"
    if cls == "opt_out":
        added.append(store.add_suppression(
            conn, "lead_id", lead_id, "Reply opt-out received", "reply_router",
            export_path=export_path,
        ))
        if email and not is_scryr:
            added.append(store.add_suppression(
                conn, "email", email, "Reply opt-out received", "reply_router",
                export_path=export_path,
            ))
    elif cls == "no_mail":
        if email and not is_scryr:
            added.append(store.add_suppression(
                conn, "email", email, "Recipient asked not to be emailed", "reply_router",
                export_path=export_path,
            ))
        else:
            added.append(store.add_suppression(
                conn, "lead_id", lead_id, "Recipient asked not to be emailed", "reply_router",
                export_path=export_path,
            ))
    return added


def route_reply(
    conn,
    campaign_id: str,
    lead_id: str,
    text: str,
    *,
    override_class: str | None = None,
    dry_run: bool = False,
    actor: str = "agent",
    setup: dict | None = None,
    write_file: bool = True,
    response_dir: Path | None = None,
    suppressions_export: Path | None = None,
) -> dict:
    """Classify, route and stage a reply response as draft-for-operator-review."""
    store.ensure_db(conn)
    campaign = store.get_campaign(conn, campaign_id)
    if not campaign:
        raise ValueError(f"unknown campaign {campaign_id}")
    lead = store.get_lead(conn, campaign_id, lead_id)
    if not lead:
        raise ValueError(f"unknown lead {campaign_id}/{lead_id}")
    state = store.get_state(conn, campaign_id, lead_id)
    if not state:
        raise store.StateTransitionError(f"no conversation state for {campaign_id}/{lead_id}")
    lead_dict = dict(lead)
    if override_class and override_class in CLASSES:
        cls_result = {"class": override_class, "confidence": 1.0, "ambiguous": False, "reason": "operator_override"}
    else:
        cls_result = classify(text, phase=state["phase"])
    cls = cls_result["class"]

    result: dict[str, Any] = {
        "campaign": campaign_id,
        "lead_id": lead_id,
        "classification": cls_result,
        "phase_before": state["phase"],
        "dry_run": dry_run,
        "external_effects": "disabled",
        "send_credential": "none",
    }

    if cls == "hold":
        result.update({
            "route": "operator_review",
            "branch_state": "operator_review",
            "response_staged": False,
            "note": "Ambiguous/auto/empty reply is held for operator review; no reply drafted.",
        })
        if not dry_run:
            store.record_event(
                conn, "reply_held", actor, campaign_id=campaign_id, lead_id=lead_id,
                payload={
                    "reason": cls_result["reason"],
                    "text_sha256": store.sha256_text(text or ""),
                    "text_chars": len(text or ""),
                },
            )
            store.set_state(conn, campaign_id, lead_id, phase="held", branch_state="operator_review",
                            last_reply_class="hold")
            store.log_audit(conn, actor, "reply.held", "lead", f"{campaign_id}/{lead_id}",
                            {"reason": cls_result["reason"]})
            conn.commit()
        return result

    seq_id = state["sequence_id"]
    seq_row = conn.execute("SELECT raw_json FROM sequences WHERE id=?", (seq_id,)).fetchone() if seq_id else None
    sequence = json.loads(seq_row["raw_json"]) if seq_row else {}
    branch = _branch_for(sequence, cls) if sequence else None
    if not branch:
        branch = _universal_branch(cls)
    if not branch:
        result.update({
            "route": "operator_review",
            "branch_state": "operator_review",
            "response_staged": False,
            "note": f"No branch node found for class {cls}; held for operator review.",
        })
        if not dry_run:
            store.record_event(conn, "reply_held", actor, campaign_id=campaign_id, lead_id=lead_id,
                               payload={"reason": f"no_branch:{cls}",
                                        "text_sha256": store.sha256_text(text or ""),
                                        "text_chars": len(text or "")})
            store.set_state(conn, campaign_id, lead_id, phase="held", branch_state="operator_review",
                            last_reply_class=cls)
            conn.commit()
        return result

    if setup is None:
        setup = store.load_operator_setup()
    body, missing = render_tokens(branch["body"], campaign_id=campaign_id, lead=lead_dict, setup=setup)
    next_state = branch.get("next_state") or "operator_review"
    terminal = bool(branch.get("terminal"))
    phase_after = "replied"
    if cls == "opt_out":
        phase_after = "suppressed"
    elif terminal or cls in {"no", "lost", "not_now_indefinite"} or next_state in {
        "terminal", "closed_lost", "closed_no_contact", "closed_stalled",
        "closed_wrong_person", "suppressed",
    }:
        phase_after = "closed"

    result.update({
        "route": "branch",
        "branch_node_id": branch["id"],
        "branch_source": branch["source"],
        "branch_state": next_state,
        "phase_after": phase_after,
        "body": body,
        "missing_tokens": missing,
        "response_staged": False if dry_run else True,
        "response_state": "draft_for_operator_review",
        "note": (
            "Draft response staged for operator review only. Preparing/sending requires a "
            "separate exact-revision Vrooli Mail draft and operator approval; agent never sends."
        ),
    })

    if not dry_run:
        event_id = store.record_event(
            conn, "reply_classified", actor, campaign_id=campaign_id, lead_id=lead_id,
            payload={
                "class": cls,
                "confidence": cls_result["confidence"],
                "reason": cls_result["reason"],
                "branch_node_id": branch["id"],
                "branch_state": next_state,
                "text_sha256": store.sha256_text(text or ""),
                "text_chars": len(text or ""),
            },
        )
        cur = conn.execute(
            """INSERT INTO response_drafts(campaign_id, lead_id, reply_class, branch_node_id,
                   branch_state, body, missing_tokens_json, state, created_at)
               VALUES (?,?,?,?,?,?,?,?,?)""",
            (campaign_id, lead_id, cls, branch["id"], next_state, body,
             store._json_dump(missing), "draft_for_operator_review", store.utcnow()),
        )
        draft_id = int(cur.lastrowid)
        result["response_draft_id"] = draft_id
        result["reply_event_id"] = event_id
        suppressed = _suppress_for_reply(conn, campaign_id, lead_dict, cls, suppressions_export)
        if suppressed:
            result["suppressed"] = suppressed
        store.set_state(
            conn, campaign_id, lead_id,
            phase=phase_after, branch_state=next_state,
            current_node_id=branch["id"], last_reply_class=cls,
        )
        store.record_event(
            conn, "response_staged", actor, campaign_id=campaign_id, lead_id=lead_id,
            payload={"response_draft_id": draft_id, "class": cls, "branch_node_id": branch["id"],
                     "missing_tokens": missing},
        )
        store.log_audit(conn, actor, "reply.routed", "lead", f"{campaign_id}/{lead_id}",
                        {"class": cls, "branch_node_id": branch["id"], "phase_after": phase_after})
        conn.commit()
        if write_file:
            result["response_file"] = str(_write_response_file(
                campaign_id, lead_id, draft_id, branch, cls_result, body, missing,
                response_dir=response_dir,
            ))
    return result


def _write_response_file(
    campaign_id: str,
    lead_id: str,
    draft_id: int,
    branch: dict,
    classification: dict,
    body: str,
    missing: list[str],
    *,
    response_dir: Path | None = None,
) -> Path:
    base = response_dir or (store.OUTREACH / "responses")
    folder = base / campaign_id / lead_id
    folder.mkdir(parents=True, exist_ok=True)
    path = folder / f"{draft_id:04d}-{classification['class']}.md"
    text = f"""# Reply response draft — {campaign_id} / {lead_id}

**Status:** draft_for_operator_review · NOT APPROVED · no external effect · no send credential
**Reply class:** `{classification['class']}` (confidence {classification['confidence']}, {classification['reason']})
**Branch node:** `{branch['id']}` ({branch['source']})
**Branch next state:** `{branch['next_state']}`

## Draft response copy

```text
{body}
```

## Readiness

- **Missing/operator-owned tokens:** {', '.join(missing) if missing else 'none'}
- **Approval path:** create a separate unsent Vrooli Mail draft from this copy, read back the revision, submit a review request, and let the operator approve or edit the exact revision.
- **Raw reply text:** not stored here; Vrooli Mail owns message content. This file stores classification and branch state only.
"""
    path.write_text(text)
    return path
