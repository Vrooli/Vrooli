"""Render and audit self-contained interactive/web book editions.

One structured lesson JSON plus one interactive style (packages/asset-generation)
produces the web edition (HTML), its clean print companion (PDF from print CSS),
a simple companion EPUB, a structural audit and optional Playwright browser checks.

The earlier proof artifacts (Running late A/B, Six for the road, the Rule 30
reader) established the pattern; this module makes it data-driven and reusable.
No server, account, remote asset or eval() is required by the output.
"""
from __future__ import annotations

import argparse
from collections import Counter
from html import escape
from html.parser import HTMLParser
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
from typing import Any
import zipfile

from project_defaults import project_author, project_defaults

REPO_ROOT = Path(__file__).resolve().parents[6]
INTERACTIVE_STYLES = REPO_ROOT / "packages" / "asset-generation" / "styles" / "interactive.json"
SCHEMA = "book-studio/interactive-lesson/v1"


def sha256_text(value: str) -> str:
    import hashlib
    return hashlib.sha256(value.encode("utf-8")).hexdigest()


def sha256_file(path: Path) -> str:
    import hashlib
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def read_json(path: Path) -> Any:
    return json.loads(Path(path).read_text(encoding="utf-8"))


def esc(value: Any) -> str:
    return escape("" if value is None else str(value), quote=True)


def interactive_style(style_id: str) -> dict[str, Any]:
    document = read_json(INTERACTIVE_STYLES)
    for style in document.get("styles", []):
        if style.get("id") == style_id:
            resolved = dict(style)
            resolved.setdefault("theme", {})
            resolved.setdefault("print", {})
            return resolved
    raise ValueError(f"unknown interactive style: {style_id}; known: {', '.join(row.get('id', '?') for row in document.get('styles', []))}")


def _art_entry(raw: Any, base: Path) -> tuple[str, str]:
    if isinstance(raw, dict):
        if raw.get("file"):
            path = (base / raw["file"]).resolve()
        else:
            svg = str(raw.get("svg") or "")
            return svg, str(raw.get("alt") or raw.get("label") or "")
        alt = str(raw.get("alt") or raw.get("label") or "")
    else:
        text = str(raw or "")
        if text.lstrip().startswith("<svg"):
            return text, ""
        if not text.strip():
            return "", ""
        path = (base / text).resolve()
        alt = ""
    if path.suffix.lower() in {".png", ".jpg", ".jpeg", ".webp", ".gif"}:
        import base64
        mime = {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif"}[path.suffix.lower()]
        data = base64.b64encode(path.read_bytes()).decode("ascii")
        return f'<img src="data:{mime};base64,{data}" alt="{esc(alt)}">', alt
    return path.read_text(encoding="utf-8"), alt


def resolve_lesson_art(lesson: dict[str, Any], base: Path) -> dict[str, tuple[str, str]]:
    art = lesson.get("art") or {}
    return {key: _art_entry(value, base) for key, value in art.items()}


def from_legacy_lesson(data: dict[str, Any]) -> dict[str, Any]:
    """Convert the earlier Six-for-the-road lesson.json shape into lesson/v1."""
    c, r, t = data["case"], data["rule"], data["role"]
    correct = int(c["correct"])
    letter = "AB"[correct]
    return {
        "schema": SCHEMA,
        "title": data["title"],
        "subtitle": data.get("subtitle") or "",
        "slug": re.sub(r"[^a-z0-9]+", "-", str(data["title"]).lower()).strip("-"),
        "series": "ENGLISH AT WORK / 02",
        "cover_tag": "Morning shift · A café workbook",
        "cover_kicker": "ENGLISH AT WORK / 02",
        "intro_heading": "On the morning shift",
        "intro_goal": "Check a changed order before anyone starts making it.",
        "intro_how_to": "On your own, read both sides of each call aloud. With a partner, take turns being the caller and the person at the counter. Cover the replies until you have tried your own.",
        "intro_check": "Check your work on the answer page.",
        "art": {
            "open": {"file": "assets/0.svg", "alt": "Illustrated café counter with open sign and espresso machine"},
            "counter": {"file": "assets/1.svg", "alt": "Illustrated café counter scene with a customer and barista"},
            "scene": {"file": "assets/2.svg", "alt": "Illustrated café scene with the closed sign turned away"},
            "ticket": {"file": "assets/ticket.svg", "alt": "Order ticket 28: six coffees and three rolls for Mina"},
        },
        "pages": [
            {"id": "cover", "kind": "cover", "heading": data["title"], "subheading": data.get("subtitle") or "", "art": "scene", "kicker": "ENGLISH AT WORK / 02", "tag": "Morning shift · A café workbook"},
            {"id": "intro", "kind": "intro", "heading": "On the morning shift", "art": "open", "body": [data["intro"], "By the end of this shift, you’ll be able to check a changed order before anyone starts making it."], "goal": "Check a changed order before anyone starts making it.", "how_to": "On your own, read both sides of each call aloud. With a partner, take turns being the caller and the person at the counter. Cover the replies until you’ve tried your own.", "check": "Check your work on the answer page."},
            {"id": "case", "kind": "scene", "time": c["time"], "heading": c["heading"], "art": "counter", "setup": c["setup"], "quote": c["quote"], "prompt": c["prompt"], "options": c["options"], "correct": correct, "why": c["why"], "correct_feedback": c["why"], "retry_feedback": "That reply changes the wrong thing. Think about whether Mina wants the total or extra cups, then try the other reply."},
            {"id": "rule", "kind": "rule", "heading": r["heading"], "lead": r["lead"], "examples": [{"quote": a, "reply": b, "note": e} for a, b, e in r["examples"]], "tip": r["tip"]},
            {"id": "role", "kind": "role", "time": t["time"], "heading": t["heading"], "art": "ticket", "setup": t["setup"], "quote": t["quote"], "prompt": t["prompt"], "write": {"label": "Write your reply to Mina (then play Sam and write the two numbers you heard).", "lines": 4}, "answer": t["answer"], "why": t["why"]},
            {"id": "keys", "kind": "keys", "heading": "Check the ticket", "items": [
                {"id": "key-case", "source": "case", "label": f"{c['heading']} · {letter}", "answer": c["options"][correct], "why": c["why"]},
                {"id": "key-role", "source": "role", "label": t["heading"], "answer": t["answer"], "why": t["why"]},
            ], "transfer": {"id": "transfer", "prompt": data["transfer"], "check": data["check"]}},
        ],
    }


def load_lesson(path: Path) -> dict[str, Any]:
    path = Path(path).resolve()
    data = read_json(path)
    if isinstance(data, dict) and "pages" not in data and "chapters" not in data and all(k in data for k in ("case", "rule", "role")):
        data = from_legacy_lesson(data)
    data = dict(data)
    data.setdefault("schema", SCHEMA)
    data.setdefault("slug", re.sub(r"[^a-z0-9]+", "-", str(data.get("title", "lesson")).lower()).strip("-"))
    data["_base"] = str(path.parent)
    return data


def validate_lesson(lesson: dict[str, Any], style: dict[str, Any]) -> None:
    if lesson.get("schema") != SCHEMA:
        raise ValueError(f"lesson schema must be {SCHEMA}")
    for field in ("title", "slug"):
        if not str(lesson.get(field) or "").strip():
            raise ValueError(f"lesson requires {field}")
    layout = style.get("layout")
    if layout == "staged":
        pages = lesson.get("pages")
        if not isinstance(pages, list) or not pages:
            raise ValueError("staged lesson requires a non-empty pages array")
        ids = [str(page.get("id") or "") for page in pages]
        if any(not item for item in ids) or len(set(ids)) != len(ids):
            raise ValueError("staged lesson pages require unique non-empty ids")
        if "keys" not in ids:
            raise ValueError("staged lesson requires a keys page so tasks have a direct answer route")
        keys_page = next((page for page in pages if page.get("kind") == "keys"), {})
        key_ids = {str(item.get("id") or f'key-{item.get("source", "item")}') for item in keys_page.get("items") or [] if isinstance(item, dict)}
        seen_question_ids: set[str] = set()
        for page in pages:
            if "options" in page:
                options = page.get("options")
                if not isinstance(options, list) or len(options) < 2 or len(set(map(str, options))) != len(options):
                    raise ValueError(f"page {page.get('id')} needs at least two distinct options")
                correct = page.get("correct")
                if not isinstance(correct, int) or isinstance(correct, bool) or not 0 <= correct < len(options):
                    raise ValueError(f"page {page.get('id')} needs a zero-based correct index")
                if not str(page.get("why") or "").strip():
                    raise ValueError(f"page {page.get('id')} needs a why explanation")
            if page.get("kind") == "quiz":
                questions = page.get("questions")
                if not isinstance(questions, list) or not questions:
                    raise ValueError(f"quiz page {page.get('id')} needs a non-empty questions array")
                for question in questions:
                    if not isinstance(question, dict):
                        raise ValueError(f"quiz page {page.get('id')} questions must be objects")
                    qid = str(question.get("id") or "").strip()
                    if not qid or qid in seen_question_ids or qid in ids:
                        raise ValueError(f"quiz question {qid!r} needs a unique non-empty id")
                    seen_question_ids.add(qid)
                    options = question.get("options")
                    if not isinstance(options, list) or len(options) < 2 or len(set(map(str, options))) != len(options):
                        raise ValueError(f"question {qid} needs at least two distinct options")
                    correct = question.get("correct")
                    if not isinstance(correct, int) or isinstance(correct, bool) or not 0 <= correct < len(options):
                        raise ValueError(f"question {qid} needs a zero-based correct index")
                    if not str(question.get("prompt") or "").strip():
                        raise ValueError(f"question {qid} needs a prompt")
                    if not str(question.get("why") or question.get("explanation") or "").strip():
                        raise ValueError(f"question {qid} needs an answer explanation")
                    if f"key-{qid}" not in key_ids:
                        raise ValueError(f"question {qid} needs a matching answer-key item key-{qid}")
            if page.get("kind") in {"role", "write", "task"} or page.get("write"):
                if f"key-{page.get('id')}" not in key_ids and not any(
                    isinstance(item, dict) and item.get("source") == page.get("id") for item in keys_page.get("items") or []
                ):
                    raise ValueError(f"task page {page.get('id')} needs a matching answer-key item")
    elif layout == "chapters":
        chapters = lesson.get("chapters")
        if not isinstance(chapters, list) or not chapters:
            raise ValueError("chapters lesson requires a non-empty chapters array")
        ids = [str(ch.get("id") or "") for ch in chapters]
        if any(not item for item in ids) or len(set(ids)) != len(ids):
            raise ValueError("chapters require unique non-empty ids")
    else:
        raise ValueError(f"unsupported interactive layout: {layout}")


def apply_variant_order(lesson: dict[str, Any], order: list[str] | None) -> dict[str, Any]:
    if not order:
        return lesson
    pages = lesson.get("pages") or []
    by_id = {page["id"]: page for page in pages}
    if len(order) != len(pages) or set(order) != set(by_id):
        raise ValueError(f"variant order must list each page id once; pages: {', '.join(by_id)}")
    resolved = dict(lesson)
    resolved["pages"] = [by_id[item] for item in order]
    return resolved


def _art_figure(lesson: dict[str, Any], art_map: dict[str, tuple[str, str]], key: str | None,
                *, decorative: bool = False, extra_class: str = "") -> str:
    if not key:
        return ""
    svg, alt = art_map.get(key, ("", ""))
    if not svg:
        return ""
    label = alt or lesson.get("title") or "Illustration"
    if decorative:
        return f'<div class="art {extra_class}" aria-hidden="true">{svg}</div>'
    return (f'<figure class="art {extra_class}" role="img" aria-label="{esc(label)}">'
            f'<div aria-hidden="true">{svg}</div></figure>')


def _page_art_key(page: dict[str, Any], lesson: dict[str, Any]) -> str | None:
    return page.get("art") or (lesson.get("art_default") if isinstance(lesson.get("art_default"), str) else None)


def _print_lines(count: int) -> str:
    return "".join('<div class="print-only line" aria-hidden="true"></div>' for _ in range(max(1, int(count))))


def _render_choice_block(page: dict[str, Any]) -> str:
    options = page.get("options") or []
    correct = int(page["correct"])
    why = str(page.get("why") or "")
    correct_feedback = str(page.get("correct_feedback") or why)
    retry = str(page.get("retry_feedback") or "That reply changes the wrong thing. Read the line again and try the other reply.")
    buttons = []
    for index, option in enumerate(options):
        is_correct = index == correct
        feedback = correct_feedback if is_correct else retry
        buttons.append(
            f'<button type="button" class="choice" data-choice="{index}" data-correct="{"true" if is_correct else "false"}" '
            f'data-feedback="{esc(feedback)}" aria-pressed="false"><b>{"ABCDEFGH"[index]}</b><span>{esc(option)}</span></button>'
        )
    return (f'<div class="choice-block" data-choice-block>{"".join(buttons)}'
            f'<div class="feedback" role="status" aria-live="polite"></div></div>')


def _render_quiz_page(page: dict[str, Any], *, keys_page_id: str, keys_index: int) -> str:
    """Render a practice quiz without revealing answers on the question page."""
    parts: list[str] = []
    if page.get("eyebrow"):
        parts.append(f'<p class="section-label">{esc(page["eyebrow"])}</p>')
    parts.append(f'<h2>{esc(page.get("heading") or "Practice")}</h2>')
    if page.get("lead"):
        parts.append(f'<p class="lead">{esc(page["lead"])}</p>')
    questions = page.get("questions") or []
    prefix = str(page.get("question_prefix") or "Question")
    for number, question in enumerate(questions, start=1):
        qid = question["id"]
        options = question.get("options") or []
        buttons = []
        for index, option in enumerate(options):
            buttons.append(
                f'<button type="button" class="choice quiz-choice" data-quiz-choice="{index}" '
                f'data-question="{esc(qid)}" data-letter="{"ABCDEFGH"[index]}" aria-pressed="false">'
                f'<b>{"ABCDEFGH"[index]}</b><span>{esc(option)}</span></button>'
            )
        parts.append(
            f'<section class="quiz-question" data-quiz-question="{esc(qid)}" id="question-{esc(qid)}">'
            f'<p class="question-prompt"><span class="question-number">{esc(prefix)} {number}</span> {esc(question.get("prompt") or "")}</p>'
            f'<div class="choice-block" data-choice-block>{"".join(buttons)}</div>'
            f'<p class="small answer-route"><a href="#key-{esc(qid)}" data-goto="{esc(keys_page_id)}" '
            f'data-focus="#key-{esc(qid)}">Check {esc(prefix.lower())} {number} in the answer key (page {keys_index + 1})</a></p>'
            f'</section>'
        )
    parts.append('<p class="small quiz-note">Choose your best answer for each question. Your choices are saved on this page; the correct answers and explanations are in the answer key.</p>')
    parts.append('<div class="feedback quiz-feedback" role="status" aria-live="polite"></div>')
    return "".join(parts)


def _render_write_block(page: dict[str, Any], write: dict[str, Any] | bool, *, page_no: int) -> str:
    write = write if isinstance(write, dict) else {}
    label = write.get("label") or page.get("prompt") or "Write your reply"
    lines = int(write.get("lines") or page.get("lines") or 3)
    textarea_id = f"{page['id']}-draft"
    return (f'<label class="prompt-label" for="{esc(textarea_id)}">{esc(label)}</label>'
            f'<textarea id="{esc(textarea_id)}" class="write-area screen-only" data-draft-for="{esc(page["id"])}" '
            f'placeholder="Write your reply here." rows="5"></textarea>'
            f'{_print_lines(lines)}')


def _render_keys_page(page: dict[str, Any], lesson: dict[str, Any]) -> str:
    parts = [f'<h2>{esc(page.get("heading") or "Check your work")}</h2>']
    if page.get("lead"):
        parts.append(f'<p>{esc(page["lead"])}</p>')
    for item in page.get("items") or []:
        item_id = item.get("id") or f'key-{item.get("source", "item")}'
        source = item.get("source")
        parts.append(f'<section class="key-item" id="{esc(item_id)}">')
        parts.append(f'<h3>{esc(item.get("label") or item_id)}</h3>')
        if item.get("answer"):
            parts.append(f'<blockquote>{esc(item["answer"])}</blockquote>')
        if item.get("why"):
            parts.append(f'<p>{esc(item["why"])}</p>')
        if source:
            parts.append(f'<p class="small"><a href="#page-{esc(source)}" data-goto="{esc(source)}">Back to task</a></p>')
        parts.append('</section>')
    transfer = page.get("transfer")
    if isinstance(transfer, dict):
        tid = transfer.get("id") or "transfer"
        parts.append(f'<section class="transfer" id="key-{esc(tid)}"><h3>One last call</h3>'
                     f'<p>{esc(transfer.get("prompt") or "")}</p>'
                     f'<details class="answer screen-only"><summary>Check your answer</summary>'
                     f'<div class="answer-body">{esc(transfer.get("check") or "")}</div></details>'
                     f'<div class="print-only answer-print">{esc(transfer.get("check") or "")}</div></section>')
    parts.append('<div class="draft-summary" id="draft-summary" aria-live="polite"></div>')
    parts.append('<button type="button" class="nav-btn secondary screen-only" data-action="reset">Clear my replies</button>')
    return "".join(parts)


def _render_staged_page(page: dict[str, Any], lesson: dict[str, Any], art_map: dict[str, tuple[str, str]],
                        *, index: int, total: int, keys_index: int, keys_page_id: str, print_pdf: str) -> str:
    kind = page.get("kind") or "scene"
    page_id = page["id"]
    art = _art_figure(lesson, art_map, _page_art_key(page, lesson))
    body: list[str] = []
    answer_target = None
    if kind == "cover":
        body.append(art)
        body.append(f'<h1>{esc(page.get("heading") or lesson["title"])}</h1>')
        if page.get("subheading") or lesson.get("subtitle"):
            body.append(f'<p class="subtitle">{esc(page.get("subheading") or lesson.get("subtitle"))}</p>')
        body.append(f'<p class="cover-author">by {esc(project_author(lesson.get("author")))}</p>')
    elif kind == "quiz":
        body.append(_render_quiz_page(page, keys_page_id=keys_page_id, keys_index=keys_index))
    elif kind == "intro":
        body.append(art)
        body.append(f'<h2>{esc(page.get("heading") or lesson.get("intro_heading") or "Introduction")}</h2>')
        paragraphs = page.get("body") or ([lesson.get("intro")] if lesson.get("intro") else [])
        for paragraph in paragraphs:
            if paragraph:
                body.append(f'<p>{esc(paragraph)}</p>')
        goal = page.get("goal") or lesson.get("intro_goal")
        if goal:
            body.append(f'<p class="goal"><strong>By the end:</strong> {esc(goal)}</p>')
        how = page.get("how_to") or lesson.get("intro_how_to")
        check = page.get("check") or lesson.get("intro_check")
        if how or check:
            body.append('<aside class="how-to"><b>How to practise</b>')
            if how:
                body.append(f'<p>{esc(how)}</p>')
            if check:
                body.append(f'<p><a href="#page-{esc(keys_page_id)}" data-goto="{esc(keys_page_id)}">{esc(check)}</a> (page {keys_index + 1})</p>')
            body.append('</aside>')
    elif kind == "rule":
        if page.get("eyebrow"):
            body.append(f'<p class="section-label">{esc(page["eyebrow"])}</p>')
        body.append(f'<h2>{esc(page.get("heading") or "The rule")}</h2>')
        if page.get("lead"):
            body.append(f'<p class="lead">{esc(page["lead"])}</p>')
        for paragraph in page.get("body") or []:
            if paragraph:
                body.append(f'<p>{esc(paragraph)}</p>')
        pattern = page.get("pattern")
        if isinstance(pattern, dict) and (pattern.get("title") or pattern.get("items")):
            p_title = f'<b>{esc(pattern.get("title") or "Pattern")}</b>' if pattern.get("title") else ""
            p_items = "".join(f'<li>{esc(item)}</li>' for item in pattern.get("items") or [])
            p_list = f'<ol>{p_items}</ol>' if p_items else ""
            body.append(f'<aside class="pattern">{p_title}{p_list}</aside>')
        for example in page.get("examples") or []:
            body.append('<div class="example">'
                        f'<blockquote>{esc(example.get("quote") or "")}</blockquote>'
                        f'<aside><span>{esc(example.get("reply") or "")}</span>'
                        f'<br><b>{esc(example.get("note") or "")}</b></aside></div>')
        if page.get("tip"):
            body.append(f'<p class="tip">{esc(page["tip"])}</p>')
    else:
        if page.get("eyebrow"):
            body.append(f'<p class="section-label">{esc(page["eyebrow"])}</p>')
        body.append(art)
        if page.get("heading"):
            body.append(f'<h2>{esc(page["heading"])}</h2>')
        if page.get("setup"):
            body.append(f'<p>{esc(page["setup"])}</p>')
        if page.get("quote"):
            body.append(f'<blockquote>{esc(page["quote"])}</blockquote>')
        if page.get("prompt"):
            body.append(f'<p class="task-prompt"><strong>{esc(page["prompt"])}</strong></p>')
        if "options" in page:
            answer_target = f"key-{page_id}"
            body.append(_render_choice_block(page))
        if page.get("write"):
            answer_target = answer_target or f"key-{page_id}"
            body.append(_render_write_block(page, page["write"], page_no=index))
        if kind == "write":
            answer_target = answer_target or f"key-{page_id}"
            body.append(_render_write_block(page, page.get("write") or {}, page_no=index))
        if answer_target:
            body.append(f'<p class="small"><a class="screen-only answer-jump" href="#{esc(answer_target)}" '
                        f'data-goto="{esc(keys_page_id)}" data-focus="#{esc(answer_target)}">Jump to answer ↓</a></p>')
        if page.get("transfer"):
            transfer = page["transfer"]
            tid = transfer.get("id") or f"check-{page_id}"
            answer_target = tid
            body.append('<section class="transfer">')
            if transfer.get("prompt"):
                body.append(f'<p>{esc(transfer["prompt"])}</p>')
            body.append(f'<details class="answer screen-only"><summary>Check your answer</summary>'
                        f'<div class="answer-body">{esc(transfer.get("check") or transfer.get("answer") or "")}</div></details>')
            body.append(f'<div class="print-only answer-print">{esc(transfer.get("check") or transfer.get("answer") or "")}</div>')
            body.append('</section>')
    if kind == "keys":
        body = [_render_keys_page(page, lesson)]
    if kind == "figure":
        body.append(art)
        if page.get("caption"):
            body.append(f'<p class="caption">{esc(page["caption"])}</p>')

    head_label = "" if kind == "cover" else lesson["title"]
    head = (f'<header class="page-head"><span class="screen-only">{esc(head_label)}</span>'
            f'<a class="screen-only" href="{esc(print_pdf)}">Print PDF</a>'
            f'<span class="print-only">{esc(page.get("running_head") or lesson["title"])}</span></header>')
    if kind == "keys":
        answer_link = ""
        print_footer = '<span class="print-only">Answer page</span>'
    elif kind == "cover":
        answer_link = ""
        print_footer = f'<span class="print-only">{esc(lesson["title"])}</span>'
    else:
        answer_link = (f'<a class="screen-only answer-jump" href="#page-{esc(keys_page_id)}" data-goto="{esc(keys_page_id)}">'
                       f'Check answers ↓</a>')
        print_footer = (f'<a class="print-only" href="#page-{esc(keys_page_id)}">'
                        f'{esc(page.get("print_footer") or "Check your answer")} · page {keys_index + 1}</a>')
    foot = (f'<footer class="page-foot">'
            f'<button type="button" class="nav-btn secondary screen-only" data-action="back"{"" if index else " disabled"}>Back</button>'
            f'{answer_link}'
            f'<button type="button" class="nav-btn next screen-only" data-action="next">{"Start over" if index == total - 1 else "Next"}</button>'
            f'{print_footer}'
            f'<span class="print-only">{index + 1} / {total}</span>'
            f'<span class="screen-only page-indicator" data-page-indicator>{index + 1} / {total}</span>'
            f'</footer>')
    target_attr = f' data-answer-target="{esc(answer_target)}"' if answer_target else ""
    hidden_attr = "" if index == 0 else " hidden"
    return (f'<article id="page-{esc(page_id)}" data-page-id="{esc(page_id)}" data-page-index="{index}" '
            f'class="page page-{esc(kind)}" tabindex="-1"{target_attr}{hidden_attr}>'
            f'{head}<div class="page-body">{"".join(body)}</div>{foot}</article>')


def _staged_css(style: dict[str, Any], lesson: dict[str, Any]) -> str:
    t = style["theme"]
    p = style["print"]
    trim_in = f'{p["trim_width_in"]}in {p["trim_height_in"]}in'
    margin_pt = p["margin_pt"]
    return f'''
:root{{--paper:{t.get("paper","#fff9ec")};--backdrop:{t.get("backdrop","#d1cdc3")};--ink:{t.get("ink","#282040")};--accent:{t.get("accent","#a43321")};--accent-soft:{t.get("accent_soft","#ffd36d")};--quote-bg:{t.get("quote_bg","#282040")};--quote-ink:{t.get("quote_ink","#ffffff")};--muted:{t.get("muted","#62566b")};--line:{t.get("line","#282040")};--serif:{t.get("serif","Georgia, serif")};--sans:{t.get("sans","Arial, sans-serif")};--mono:{t.get("mono","monospace")}}}
*{{box-sizing:border-box}}html{{scroll-behavior:smooth}}
body{{margin:0;background:var(--backdrop);color:var(--ink);font:17px/1.48 var(--sans)}}
.lesson{{margin:auto;max-width:560px;background:var(--paper);min-height:100vh}}
.page{{padding:0 6% 30px}}
.page-head,.page-foot{{display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;font:700 13px/1.4 var(--mono);min-height:50px}}
.page-foot{{margin-top:18px;border-top:2px solid var(--line);padding-top:10px}}
a{{color:inherit;text-underline-offset:4px}}
.art{{display:block;width:113.636%;margin:0 -6.818% 20px}}
.art>div,.art>div>svg,.art>div>img{{display:block;width:100%;height:auto}}
h1,h2{{font:900 clamp(35px,9vw,52px)/1 var(--serif);letter-spacing:-.035em;margin:14px 0}}
p{{margin:12px 0}}
small.kicker{{display:block;font:700 13px/1.4 var(--mono);letter-spacing:.08em;color:var(--accent);margin:8px 0}}
blockquote{{margin:15px 0 24px;padding:14px 17px;background:var(--quote-bg);color:var(--quote-ink);position:relative;font:21px/1.3 var(--serif)}}
blockquote:after{{content:'';position:absolute;bottom:-13px;left:28px;border:8px solid transparent;border-top-color:var(--quote-bg);border-left-color:var(--quote-bg)}}
button,textarea{{font:inherit;color:inherit}}
button{{min-height:48px;cursor:pointer;font-weight:bold;padding:12px;background:transparent;border:0;text-align:left}}
.choice{{width:100%;display:flex;gap:15px;border-top:1px solid var(--line)}}
.choice b{{color:var(--accent)}}
.choice[aria-pressed="true"]{{background:var(--accent-soft)}}
.nav-btn{{background:var(--ink);color:var(--paper);border-radius:4px;padding:10px 14px}}
.nav-btn.secondary{{background:transparent;color:inherit;border:1px solid var(--line)}}
.nav-btn:disabled{{visibility:hidden}}
.next{{margin-left:auto}}
.answer-jump{{font-size:.86rem}}
textarea{{resize:vertical;width:100%;padding:12px;min-height:130px;border:1px solid var(--line);background:#fff}}
label.prompt-label{{display:block;font-weight:bold;margin:.5rem 0 .4rem}}
.feedback,#draft-summary{{overflow-wrap:anywhere}}.feedback{{margin:15px 0;min-height:1.4em}}
.feedback strong{{color:var(--accent)}}
.feedback[data-state="correct"] strong{{color:var(--accent)}}
.feedback[data-state="retry"] strong{{color:var(--muted)}}
.aside,.how-to,.example,.tip,.key-item,.transfer,.pattern,.quiz-question{{border-top:2px solid var(--line);padding:12px 0;margin:16px 0}}
.section-label{{font:700 12px/1.4 var(--mono);letter-spacing:.12em;text-transform:uppercase;color:var(--accent);margin:14px 0 4px}}
.pattern{{padding:14px 16px;background:#fff;border:1px solid var(--line);border-top:3px solid var(--accent)}}
.pattern b{{display:block;font:700 14px/1.4 var(--sans);margin-bottom:8px}}
.pattern ol{{margin:0;padding-left:22px}}.pattern li{{margin:6px 0}}
.quiz-question{{border-top:1px solid var(--line);padding:14px 0}}
.question-prompt{{font:600 17px/1.45 var(--sans);margin:0 0 8px}}
.question-number{{display:block;font:700 11px/1.4 var(--mono);letter-spacing:.1em;text-transform:uppercase;color:var(--accent);margin-bottom:4px}}
.answer-route{{margin:8px 0 0}}
.quiz-note{{color:var(--muted)}}
.example aside{{border:0;padding:8px 0 0}}
.example aside b{{color:var(--accent);font-family:var(--mono);font-size:.85em}}
.key-item h3{{margin:.2rem 0 .4rem;font-family:var(--sans);font-size:1rem}}
.draft-summary{{font-size:.9rem;color:var(--muted);margin:12px 0}}
.small{{font-size:.86rem}}
.caption{{font:12px/1.5 var(--sans);color:var(--muted)}}
:focus-visible{{outline:3px solid var(--accent);outline-offset:2px}}
.page-body h1:focus,.page-body h2:focus,.page-body h3:focus,.key-item:focus{{outline:none}}
[hidden]{{display:none!important}}.print-only{{display:none!important}}
@media (prefers-reduced-motion: reduce){{html{{scroll-behavior:auto}}*{{animation:none!important;transition:none!important}}}}
@page{{size:{trim_in};margin:0}}
@media print{{
 body{{background:#fff;print-color-adjust:exact;-webkit-print-color-adjust:exact;font-size:{p["body_font_pt"]}pt}}
 .lesson{{max-width:none}}
 .screen-only{{display:none!important}}.print-only{{display:block!important}}
 article[hidden],article.page[hidden]{{display:block!important}}
 .page{{break-after:page;height:{p["trim_height_in"]}in;position:relative;padding:0 {margin_pt}pt}}
 .page:last-child{{break-after:auto}}
 .page-cover .page-head,.page-cover .page-foot{{display:none!important}}
 .page-head{{height:34pt}}
 .page-foot{{position:absolute;bottom:16pt;left:{margin_pt}pt;right:{margin_pt}pt;min-height:0;font-size:10pt;border-top:1px solid #888;padding-top:5pt}}
 .art{{width:calc(100% + {margin_pt * 2}pt);margin:0 -{margin_pt}pt 10pt}}
 .art>div>svg,.art>div>img{{max-height:2.1in;margin:auto}}
 .art>div>img{{object-fit:cover;width:auto;max-width:100%}}
 h1{{font-size:52pt;line-height:.98;margin:6pt 0}}h2{{font-size:{p["display_font_pt"]}pt;margin:6pt 0 8pt}}
 .page-cover h1{{font-size:{min(44, p["display_font_pt"] + 11)}pt}}
 p{{margin:7pt 0}}
 blockquote{{font-size:14pt;margin:8pt 0 12pt;padding:8pt 11pt}}
 .choice{{font-weight:bold;padding:8pt 0;min-height:0}}
 .quiz-question{{break-inside:avoid;padding:8pt 0;margin:8pt 0}}
 .question-prompt{{font-size:11.5pt}}
 .pattern{{break-inside:avoid;padding:8pt 10pt}}

 .page-quiz .art>div>svg,.page-quiz .art>div>img{{max-height:1.25in}}
 .page-quiz .quiz-question{{padding:5pt 0;margin:5pt 0}}
 .page-quiz .question-prompt{{font-size:10.5pt}}
 .page-quiz .choice{{padding:4pt 0;font-size:10pt}}
 .page-quiz .quiz-note{{display:none!important}}
 .page-keys .page-body{{column-count:2;column-gap:20pt}}
 .page-keys .page-body>h2,.page-keys .page-body>p{{column-span:all}}
 .page-keys .key-item{{font-size:9pt;padding:3pt 0;margin:4pt 0}}
 .page-keys .key-item .small{{display:none!important}}
 .page-keys .key-item blockquote{{font-size:9.5pt;padding:4pt 6pt;margin:4pt 0}}
 .page-keys .transfer{{font-size:9pt;padding:3pt 0;margin:4pt 0}}
 .page-keys h2{{font-size:24pt;margin:3pt 0 5pt}}
 .page-keys .page-body>p{{font-size:9.5pt;margin:4pt 0}}
 .line{{height:25pt;border-bottom:1px solid #888}}
 .key-item,.transfer,.example{{break-inside:avoid;margin:7pt 0;padding:6pt 0}}
 .key-item h3{{margin:0 0 3pt}}.example aside{{padding:4pt 0 0}}
 .draft-summary{{display:none!important}}
 .answer-print{{font-weight:bold}}
 .page-body{{overflow-wrap:anywhere}}
}}
'''


def _staged_js(lesson: dict[str, Any]) -> str:
    return r'''
(function(){
  const lesson = document.querySelector('main.lesson');
  if(!lesson) return;
  const pages = [...lesson.querySelectorAll('article.page')];
  const total = pages.length;
  const keysIndex = Math.max(0, pages.findIndex(p => p.dataset.pageId === 'keys' || p.classList.contains('page-keys')));
  let current = 0;
  function focusTarget(target){
    if(!target) return;
    const node = document.querySelector(target);
    if(node){ node.setAttribute('tabindex','-1'); node.focus({preventScroll:true}); node.scrollIntoView({block:'nearest'}); }
  }
  function echoDrafts(){
    const summary = document.getElementById('draft-summary');
    if(!summary) return;
    const drafts = [...lesson.querySelectorAll('textarea.write-area')].map(area => ({label: area.getAttribute('data-draft-for') || area.id, value: area.value.trim()}));
    const filled = drafts.filter(item => item.value);
    summary.innerHTML = '';
    if(!filled.length) return;
    const title = document.createElement('strong');
    title.textContent = 'Your written replies';
    summary.appendChild(title);
    for(const item of filled){
      const p = document.createElement('p');
      p.textContent = '“' + item.value + '”';
      summary.appendChild(p);
    }
  }
  function showPage(index, focusSelector){
    const nextIndex = Math.max(0, Math.min(total - 1, index));
    pages[current].setAttribute('hidden','');
    current = nextIndex;
    pages[current].removeAttribute('hidden');
    pages[current].querySelectorAll('.page-indicator').forEach(el => { el.textContent = (current + 1) + ' / ' + total; });
    const back = pages[current].querySelector('[data-action="back"]');
    if(back) back.disabled = current === 0;
    const next = pages[current].querySelector('[data-action="next"]');
    if(next) next.textContent = current === total - 1 ? 'Start over' : 'Next';
    if(current === keysIndex) echoDrafts();
    const heading = pages[current].querySelector('h1,h2,h3');
    if(focusSelector){ focusTarget(focusSelector); }
    else if(heading){ heading.setAttribute('tabindex','-1'); heading.focus({preventScroll:true}); }
    if(window.scrollTo) window.scrollTo(0,0);
  }
  lesson.addEventListener('click', event => {
    const action = event.target.closest('[data-action]');
    if(action){
      const kind = action.getAttribute('data-action');
      if(kind === 'next') showPage(current === total - 1 ? 0 : current + 1);
      if(kind === 'back') showPage(current - 1);
      if(kind === 'reset'){
        lesson.querySelectorAll('textarea.write-area').forEach(area => { area.value = ''; });
        lesson.querySelectorAll('[data-choice-block]').forEach(block => {
          block.querySelectorAll('.choice').forEach(btn => btn.setAttribute('aria-pressed','false'));
          const feedback = block.querySelector('.feedback');
          if(feedback){ feedback.textContent = ''; feedback.removeAttribute('data-state'); }
        });
        showPage(0);
      }
      return;
    }
    const goto = event.target.closest('[data-goto]');
    if(goto){
      event.preventDefault();
      const target = goto.getAttribute('data-goto');
      const idx = pages.findIndex(p => p.dataset.pageId === target);
      if(idx >= 0) showPage(idx, goto.getAttribute('data-focus') || null);
      return;
    }
    const quizChoice = event.target.closest('.quiz-choice');
    if(quizChoice){
      const question = quizChoice.closest('[data-quiz-question]');
      if(!question) return;
      question.querySelectorAll('.choice').forEach(btn => btn.setAttribute('aria-pressed', btn === quizChoice ? 'true' : 'false'));
      const pageBody = quizChoice.closest('.page-body');
      const feedback = pageBody && pageBody.querySelector('.quiz-feedback');
      if(feedback){
        feedback.dataset.state = 'recorded';
        feedback.textContent = 'Choice ' + quizChoice.getAttribute('data-letter') + ' recorded. Compare your answers with the answer key when you are ready.';
      }
      return;
    }
    const choice = event.target.closest('.choice');
    if(choice && !choice.classList.contains('quiz-choice')){
      const block = choice.closest('[data-choice-block]');
      if(!block) return;
      block.querySelectorAll('.choice').forEach(btn => btn.setAttribute('aria-pressed', btn === choice ? 'true' : 'false'));
      const correct = choice.getAttribute('data-correct') === 'true';
      const feedback = block.querySelector('.feedback');
      if(feedback){
        feedback.dataset.state = correct ? 'correct' : 'retry';
        feedback.innerHTML = '';
        const lead = document.createElement('strong');
        lead.textContent = correct ? 'Yes. ' : 'Try again. ';
        feedback.appendChild(lead);
        feedback.appendChild(document.createTextNode(choice.getAttribute('data-feedback') || ''));
      }
    }
  });
  document.addEventListener('keydown', event => {
    if(event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return;
    if(/^(TEXTAREA|INPUT|SELECT)$/.test(document.activeElement && document.activeElement.tagName)) return;
    if(event.key === 'ArrowRight') showPage(current === total - 1 ? 0 : current + 1);
    else showPage(current - 1);
  });
  showPage(0);
})();
'''


def _chapters_css(style: dict[str, Any]) -> str:
    t = style["theme"]
    p = style["print"]
    trim_in = f'{p["trim_width_in"]}in {p["trim_height_in"]}in'
    margin_pt = p["margin_pt"]
    return f'''
:root{{--paper:{t.get("paper","#f4f0e5")};--backdrop:{t.get("backdrop","#e7e4d9")};--ink:{t.get("ink","#202927")};--accent:{t.get("accent","#bf5940")};--accent-soft:{t.get("accent_soft","#e6eee3")};--quote-bg:{t.get("quote_bg","#205646")};--quote-ink:{t.get("quote_ink","#ffffff")};--muted:{t.get("muted","#58645f")};--line:{t.get("line","#c9cbbd")};--serif:{t.get("serif","Georgia, serif")};--sans:{t.get("sans","Arial, sans-serif")};--mono:{t.get("mono","monospace")}}}
*{{box-sizing:border-box}}html{{scroll-behavior:smooth;scroll-padding-top:20px}}
body{{margin:0;background:var(--backdrop);color:var(--ink);font:17px/1.7 var(--serif)}}
a{{color:inherit;text-underline-offset:3px}}
.layout{{max-width:1320px;margin:auto;display:grid;grid-template-columns:210px minmax(0,830px);gap:64px;justify-content:center;padding:28px 36px 90px}}
.toc{{font:12px/1.5 var(--sans);color:var(--muted);position:sticky;top:20px;align-self:start;max-height:calc(100vh - 40px);overflow:auto}}
.toc .brand{{font-weight:bold;color:var(--quote-bg);letter-spacing:.12em;text-transform:uppercase;margin:6px 0 20px}}
.toc ol{{padding-left:19px}}.toc li{{margin:7px 0}}.toc a{{text-decoration:none;color:inherit}}.toc a:hover{{text-decoration:underline}}
.book{{min-width:0}}
.mast{{border-bottom:1px solid var(--line);padding:18px 0 38px;margin-bottom:58px}}
.eyebrow,.kicker{{font:700 11px/1.4 var(--sans);letter-spacing:.15em;text-transform:uppercase;color:var(--quote-bg)}}
h1{{font:normal clamp(50px,8vw,94px)/.94 var(--serif);letter-spacing:-.055em;max-width:820px;margin:23px 0}}
.dek{{font-size:22px;line-height:1.45;max-width:670px;color:var(--muted)}}
.mast-art{{background:var(--quote-bg);padding:20px;margin:30px 0 0}}
.mast-art svg,.mast-art img{{width:100%;height:auto;display:block}}
.mast-art figcaption{{color:#e8edda;font:12px/1.5 var(--sans);margin:10px 3px 0}}
.chapter{{border-top:1px solid var(--line);padding-top:35px;margin:0 0 72px;scroll-margin-top:16px}}
.chapter h2{{font:normal clamp(34px,5vw,50px)/1.04 var(--serif);letter-spacing:-.035em;margin:12px 0 20px}}
.chapter h3{{font:700 18px/1.35 var(--sans);margin:24px 0 8px}}
.chapter p{{margin:0 0 17px}}.chapter .lead{{font-size:20px;line-height:1.55;color:var(--muted)}}
.figure{{margin:25px 0;background:var(--paper);border:1px solid var(--line);padding:18px}}
.figure svg{{display:block;max-width:100%;height:auto;margin:auto}}
.figure figcaption{{font:12px/1.55 var(--sans);color:var(--muted);margin-top:12px}}
.exercise{{border-top:4px solid var(--quote-bg);background:var(--paper);padding:20px 23px;margin:26px 0}}
.exercise h3{{margin-top:0}}.exercise li{{padding-left:5px;margin:9px 0}}
.answer{{border-top:1px solid var(--line);padding-top:13px;margin-top:16px}}
.answer summary{{font:700 13px var(--sans);color:var(--quote-bg);cursor:pointer}}
.answer-body{{padding-top:12px}}
.smallcaps{{font:700 11px var(--sans);letter-spacing:.1em;text-transform:uppercase;color:var(--quote-bg)}}
.simulator{{background:var(--accent-soft);border:1px solid var(--line);padding:18px;margin:24px 0}}
.sim-controls{{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin:14px 0}}
.sim-controls button,.sim-controls select{{font:13px var(--sans);padding:9px 11px;background:var(--paper);border:1px solid var(--muted);color:var(--ink);cursor:pointer}}
.sim-controls label,.sim-caption{{font:12px/1.5 var(--sans);color:var(--muted)}}
.simulator svg{{width:100%;height:auto;background:#fafbf6;border:1px solid var(--line)}}
.print-only{{display:none!important}}
:focus-visible{{outline:3px solid var(--accent);outline-offset:2px}}
@media (max-width:820px){{.layout{{display:block;padding:20px 20px 60px}}.toc{{position:static;max-height:none;margin-bottom:24px}}}}
@media (prefers-reduced-motion: reduce){{html{{scroll-behavior:auto}}*{{animation:none!important;transition:none!important}}}}
@page{{size:{trim_in};margin:.68in .72in .72in}}
@media print{{
 body{{background:white;font:{p["body_font_pt"]}pt/1.48 var(--serif);print-color-adjust:exact;-webkit-print-color-adjust:exact}}
 .layout{{display:block;padding:0;max-width:none}}
 .toc,.sim-controls,.screen-only{{display:none!important}}.print-only{{display:block!important}}
 .mast{{margin-bottom:28pt}}.mast h1{{font-size:42pt}}.dek{{font-size:14pt}}
 .mast-art,.figure,.exercise,.simulator{{break-inside:avoid}}
 .chapter{{margin-bottom:34pt}}.chapter h2{{font-size:25pt;break-after:avoid}}.chapter h3{{break-after:avoid}}
 .chapter p{{orphans:3;widows:3}}.figure{{padding:10pt}}.figure figcaption{{font-size:8pt}}
 .answer:not([open]) .answer-body{{display:none}}
 .print-answer{{display:block!important;margin-top:8pt;font-weight:bold}}
 a{{color:#111;text-decoration:none}}
}}
'''


def _render_rule30_simulator(sim: dict[str, Any]) -> str:
    sid = esc(sim.get("id") or "simulator")
    width = int(sim.get("width") or 41)
    max_gen = int(sim.get("generations") or 32)
    return (
        f'<div class="simulator" data-rule30-sim data-width="{width}" data-generations="{max_gen}">'
        '<h3>Watch the same rule meet different starts</h3>'
        '<p class="sim-caption">Generation zero is at the top; time moves down. Filled cells are on. The rust guide marks the original seed position.</p>'
        f'<div class="sim-controls"><button type="button" data-sim="back" aria-label="Go back one generation">← Back</button>'
        '<button type="button" data-sim="next">Next row →</button>'
        '<button type="button" data-sim="play" aria-pressed="false">Play</button>'
        '<button type="button" data-sim="reset">Reset</button>'
        f'<label for="{sid}-seed">Starting row</label><select id="{sid}-seed" data-sim="seed">'
        '<option value="single">One on-cell</option><option value="pair">Neighboring pair</option><option value="alternating">Alternating row</option></select></div>'
        f'<div class="sim-controls"><label for="{sid}-time">Generation</label>'
        f'<input id="{sid}-time" data-sim="time" type="range" min="0" max="{max_gen}" value="8">'
        '<output data-sim="generation" for="' + sid + '-time">Generation 8</output></div>'
        f'<svg data-sim="svg" viewBox="0 0 520 200" role="img" aria-label="Rule 30 space-time evolution"></svg>'
        '<p class="sim-caption" data-sim="status" aria-live="polite">Ready at generation zero. Press Next row to advance one update.</p>'
        '</div>'
    )


def _chapters_js(lesson: dict[str, Any]) -> str:
    return r'''
(function(){
  const sims = [...document.querySelectorAll('[data-rule30-sim]')];
  for(const root of sims){
    const width = Number(root.dataset.width || 41);
    const maxGen = Number(root.dataset.generations || 32);
    const center = Math.floor(width / 2);
    const svg = root.querySelector('[data-sim="svg"]');
    const slider = root.querySelector('[data-sim="time"]');
    const label = root.querySelector('[data-sim="generation"]');
    const seed = root.querySelector('[data-sim="seed"]');
    const status = root.querySelector('[data-sim="status"]');
    const play = root.querySelector('[data-sim="play"]');
    if(!svg || !slider) continue;
    let rows = []; let timer = null;
    const initial = kind => {
      const row = Array(width).fill(0);
      if(kind === 'single') row[center] = 1;
      else if(kind === 'pair'){ row[center] = 1; row[center + 1] = 1; }
      else { for(let i = 0; i < width; i++) row[i] = i % 2; }
      return row;
    };
    const next = row => row.map((_, i) => (row[i - 1] || 0) ^ ((row[i] || 0) | (row[i + 1] || 0)));
    const draw = () => {
      const t = Number(slider.value); const cell = 9; const gap = 3; const step = cell + gap;
      const x0 = 12; const y0 = 12; let out = '';
      for(let y = 0; y <= t; y++) rows[y].forEach((v, x) => {
        if(v) out += '<rect x="' + (x0 + x * step) + '" y="' + (y0 + y * step) + '" width="' + cell + '" height="' + cell + '" fill="#205646"/>';
      });
      const gy = y0 + (t + 1) * step; const gx = x0 + center * step + cell / 2;
      svg.setAttribute('viewBox', '0 0 ' + Math.min(520, x0 + width * step + 20) + ' ' + Math.min(440, gy + 20));
      svg.innerHTML = '<title>Rule 30 through generation ' + t + '</title><desc>' + (t + 1) + ' rows from the selected starting pattern. Filled squares are active cells.</desc>'
        + '<line x1="' + gx + '" y1="4" x2="' + gx + '" y2="' + gy + '" stroke="#bf5940" stroke-dasharray="3 4"/>' + out;
      if(label) label.textContent = 'Generation ' + t;
    };
    const rebuild = () => {
      rows = [initial(seed ? seed.value : 'single')];
      for(let i = 1; i <= maxGen; i++) rows.push(next(rows[i - 1]));
      slider.max = String(maxGen); draw();
    };
    const stop = () => { if(timer){ clearInterval(timer); timer = null; } if(play){ play.textContent = 'Play'; play.setAttribute('aria-pressed','false'); } };
    root.addEventListener('click', event => {
      const button = event.target.closest('[data-sim]');
      if(!button) return;
      const action = button.getAttribute('data-sim');
      if(action === 'next'){ slider.value = String(Math.min(maxGen, Number(slider.value) + 1)); draw(); if(status) status.textContent = 'Generation ' + slider.value + '.'; }
      if(action === 'back'){ slider.value = String(Math.max(0, Number(slider.value) - 1)); draw(); if(status) status.textContent = 'Generation ' + slider.value + '.'; }
      if(action === 'reset'){ stop(); slider.value = '0'; draw(); if(status) status.textContent = 'Reset to generation zero.'; }
      if(action === 'play'){
        if(timer){ stop(); if(status) status.textContent = 'Paused.'; return; }
        if(Number(slider.value) >= maxGen) slider.value = '0';
        button.textContent = 'Pause'; button.setAttribute('aria-pressed','true');
        timer = setInterval(() => {
          if(Number(slider.value) >= maxGen){ stop(); if(status) status.textContent = 'End of displayed run.'; return; }
          slider.value = String(Number(slider.value) + 1); draw();
        }, 360);
      }
    });
    slider.addEventListener('input', () => { draw(); if(status) status.textContent = 'Generation ' + slider.value + ' selected.'; });
    if(seed) seed.addEventListener('change', () => { stop(); slider.value = '0'; rebuild(); if(status) status.textContent = 'Starting row changed; Rule 30 stayed the same.'; });
    rebuild();
  }
})();
'''


def _render_chapters(lesson: dict[str, Any], style: dict[str, Any], art_map: dict[str, tuple[str, str]]) -> str:
    chapters = lesson["chapters"]
    title = lesson["title"]
    toc_items = "".join(f'<li><a href="#{esc(ch["id"])}">{esc(ch.get("toc") or ch.get("title") or ch["id"])}</a></li>' for ch in chapters)
    mast_art = ""
    if lesson.get("mast_art"):
        svg, alt = _art_entry(lesson["mast_art"], Path(lesson["_base"]))
        mast_art = (f'<figure class="mast-art" role="img" aria-label="{esc(alt or title)}">'
                    f'<div aria-hidden="true">{svg}</div><figcaption>{esc(lesson.get("mast_caption") or "")}</figcaption></figure>')
    reading_map = ""
    if lesson.get("reading_map"):
        reading_map = '<div class="reading-map">' + "".join(
            f'<a href="#{esc(item["id"])}"><b>{esc(item.get("title") or item["id"])}</b><span>{esc(item.get("hint") or "")}</span></a>'
            for item in lesson["reading_map"]
        ) + '</div>'
    chapter_html = []
    for ch in chapters:
        parts = [f'<article class="chapter" id="{esc(ch["id"])}">']
        if ch.get("kicker"):
            parts.append(f'<div class="kicker">{esc(ch["kicker"])}</div>')
        parts.append(f'<h2>{esc(ch.get("title") or ch["id"])}</h2>')
        if ch.get("lead"):
            parts.append(f'<p class="lead">{esc(ch["lead"])}</p>')
        for block in ch.get("body_html") or ch.get("body") or []:
            # body_html is trusted authored markup from the lesson JSON; body strings are escaped prose.
            parts.append(block if isinstance(block, str) and block.lstrip().startswith("<") else f'<p>{esc(block)}</p>')
        if ch.get("figure"):
            svg, alt = _art_entry(ch["figure"], Path(lesson["_base"]))
            caption = ch.get("figure_caption") or ""
            parts.append(f'<figure class="figure" role="img" aria-label="{esc(alt or caption or "Figure")}">'
                         f'<div aria-hidden="true">{svg}</div><figcaption>{esc(caption)}</figcaption></figure>')
        if ch.get("simulator"):
            parts.append(_render_rule30_simulator(ch["simulator"]))
        exercise = ch.get("exercise")
        if exercise:
            eid = exercise.get("id") or f'{ch["id"]}-answer'
            questions = "".join(f'<li>{esc(q)}</li>' for q in exercise.get("questions") or [])
            parts.append(f'<div class="exercise"><h3>{esc(exercise.get("title") or "Try it before reading the key")}</h3>'
                         f'<ol>{questions}</ol>'
                         f'<p class="smallcaps"><a href="#{esc(eid)}">Jump to worked key ↓</a></p>'
                         f'<details class="answer screen-only" id="{esc(eid)}"><summary>{esc(exercise.get("summary") or "Open worked answers")}</summary>'
                         f'<div class="answer-body">{exercise.get("answer_html") or esc(exercise.get("answer") or "")}</div></details>'
                         f'<div class="print-only print-answer">{exercise.get("answer_html") or esc(exercise.get("answer") or "")}</div>'
                         f'<p class="smallcaps"><a href="#{esc(ch["id"])}">↑ Return to chapter</a></p></div>')
        parts.append('</article>')
        chapter_html.append("".join(parts))
    if lesson.get("sources_html"):
        chapter_html.append(f'<article class="chapter" id="sources">'
                            f'<div class="kicker">{esc(lesson.get("sources_kicker") or "Sources · check the trail")}</div>'
                            f'<h2>{esc(lesson.get("sources_title") or "Evidence, sources, and limits")}</h2>'
                            f'{lesson["sources_html"]}</article>')
    toc_items += '<li><a href="#sources">Sources &amp; limits</a></li>' if lesson.get("sources_html") else ""
    return f'''
<div class="layout">
<nav class="toc" aria-label="Book contents"><div class="brand">{esc(lesson.get("toc_brand") or "Reader proof")}</div><ol>{toc_items}</ol></nav>
<main class="book">
<header class="mast" id="opening"><div class="eyebrow">{esc(lesson.get("eyebrow") or "")}</div>
<h1>{lesson.get("heading_html") or esc(title)}</h1>
<p class="dek">{esc(lesson.get("dek") or lesson.get("subtitle") or "")}</p>
<p class="credit">{esc(lesson.get("credit") or "")}</p>{mast_art}{reading_map}</header>
{"".join(chapter_html)}
<footer class="end">{esc(lesson.get("footer") or title)}</footer>
</main></div>
'''


def build_html(lesson: dict[str, Any], style: dict[str, Any], *, variant: dict[str, Any] | None = None,
               print_pdf: str = "interior.pdf") -> dict[str, Any]:
    """Return the HTML document and metadata for one lesson/style/variant."""
    lesson = dict(lesson)
    lesson["author"] = project_author(lesson.get("author"))
    variant = variant or {}
    if style.get("layout") == "staged":
        lesson = apply_variant_order(lesson, variant.get("order"))
    validate_lesson(lesson, style)
    art_map = resolve_lesson_art(lesson, Path(lesson["_base"]))
    if style["layout"] == "staged":
        pages = lesson["pages"]
        keys_id = next((page["id"] for page in pages if page.get("kind") == "keys"), "keys")
        keys_index = next(i for i, page in enumerate(pages) if page["id"] == keys_id)
        articles = "".join(
            _render_staged_page(page, lesson, art_map, index=index, total=len(pages),
                                keys_index=keys_index, keys_page_id=keys_id, print_pdf=print_pdf)
            for index, page in enumerate(pages)
        )
        body = (f'<main class="lesson" data-layout="staged" data-style="{esc(style["id"])}">'
                f'<noscript><p class="screen-only"><a href="{esc(print_pdf)}">Open the complete lesson in PDF</a></p></noscript>'
                f'{articles}</main>')
        css = _staged_css(style, lesson)
        js = _staged_js(lesson)
        page_map = [{"page": index + 1, "id": page["id"], "kind": page.get("kind") or "scene",
                     "title": page.get("heading") or page.get("kind") or page["id"]}
                    for index, page in enumerate(pages)]
        pages_count = len(pages)
    else:
        body = _render_chapters(lesson, style, art_map)
        css = _chapters_css(style)
        js = _chapters_js(lesson)
        page_map = [{"chapter": ch["id"], "title": ch.get("title") or ch["id"]} for ch in lesson["chapters"]]
        pages_count = None
    html_text = (
        '<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n'
        '<meta name="viewport" content="width=device-width,initial-scale=1">\n'
        f'<title>{esc(lesson["title"])} · interactive edition</title>\n'
        f'<style>{css}</style>\n</head>\n<body data-interactive-style="{esc(style["id"])}">'
        f'{body}\n<script>{js}</script>\n</body>\n</html>\n'
    )
    return {"html": html_text, "lesson": lesson, "style": style, "page_map": page_map, "page_count": pages_count,
            "variant": variant}


class _StructureParser(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.ids: Counter[str] = Counter()
        self.fragment_links: list[str] = []
        self.remote_assets: list[str] = []
        self.inline_handlers: list[str] = []
        self.script_srcs: list[str] = []
        self.styles: list[str] = []
        self.scripts: list[str] = []
        self.in_style = False
        self.in_script = False
        self.textareas = 0
        self.buttons = 0
        self.choices = 0
        self.details = 0
        self.svgs: list[dict[str, str | None]] = []
        self.tags: set[str] = set()

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        self.tags.add(tag)
        data = dict(attrs)
        if data.get("id"):
            self.ids[data["id"]] += 1
        if tag == "a" and (data.get("href") or "").startswith("#"):
            self.fragment_links.append(str(data.get("href")))
        if any((name or "").lower().startswith("on") for name in data):
            self.inline_handlers.append(tag)
        for name in ("src", "href"):
            value = str(data.get(name) or "")
            if tag in {"script", "img", "iframe", "audio", "video", "source", "link"} and re.match(r"^(https?:)?//", value):
                self.remote_assets.append(f"{tag}:{value}")
        if tag == "script":
            self.in_script = True
            if data.get("src"):
                self.script_srcs.append(str(data["src"]))
        if tag == "style":
            self.in_style = True
        if tag == "textarea":
            self.textareas += 1
        if tag == "button":
            self.buttons += 1
            if "data-choice" in data:
                self.choices += 1
        if tag == "details":
            self.details += 1
        if tag == "svg":
            self.svgs.append({"role": data.get("role"), "aria-label": data.get("aria-label"), "aria-hidden": data.get("aria-hidden")})

    def handle_endtag(self, tag: str) -> None:
        if tag == "style":
            self.in_style = False
        if tag == "script":
            self.in_script = False

    def handle_data(self, data: str) -> None:
        if self.in_style:
            self.styles.append(data)
        if self.in_script:
            self.scripts.append(data)


def audit_html(html_text: str, lesson: dict[str, Any], style: dict[str, Any]) -> dict[str, Any]:
    parser = _StructureParser()
    parser.feed(html_text)
    gates: list[dict[str, str]] = []

    def gate(label: str, ok: bool, detail: str) -> None:
        gates.append({"label": label, "status": "pass" if ok else "fail", "detail": detail})

    css_text = "\n".join(parser.styles)
    js_text = "\n".join(parser.scripts)
    remote_css = bool(re.search(r"@import|url\(\s*['\"]?(?:https?:)?//", css_text, re.I))
    remote = parser.remote_assets + parser.script_srcs + (["css-remote"] if remote_css else [])
    forbidden_js = []
    if re.search(r"\beval\s*\(", js_text):
        forbidden_js.append("eval(")
    if re.search(r"\bnew\s+Function\s*\(", js_text):
        forbidden_js.append("new Function(")
    if re.search(r"\bfetch\s*\(", js_text) or "XMLHttpRequest" in js_text:
        forbidden_js.append("network call")
    gate("Self-contained offline document",
         not remote and not forbidden_js and not parser.inline_handlers,
         f"remote assets: {remote or 'none'}; forbidden JS: {forbidden_js or 'none'}; inline handlers: {parser.inline_handlers or 'none'}")

    local_missing = sorted({link for link in parser.fragment_links if link[1:] and parser.ids[link[1:]] == 0})
    duplicate_ids = sorted(key for key, count in parser.ids.items() if count > 1)
    gate("Local fragment links resolve", not local_missing and not duplicate_ids,
         f"{len(parser.fragment_links)} links; missing {local_missing or 'none'}; duplicate ids {duplicate_ids or 'none'}")

    layout = style["layout"]
    if layout == "staged":
        pages = lesson["pages"]
        task_pages = [p for p in pages if "options" in p or p.get("questions") or p.get("write") or p.get("kind") in ("choice", "role", "write", "task", "quiz")]
        keys_page = next((p for p in pages if p.get("kind") == "keys"), None)
        key_ids = set()
        if keys_page:
            for item in keys_page.get("items") or []:
                key_ids.add(item.get("id") or f'key-{item.get("source", "item")}' if isinstance(item, dict) else str(item))
        answer_route_ok = True
        detail = []
        for page in task_pages:
            pid = page["id"]
            if f'id="page-{pid}"' not in html_text:
                answer_route_ok = False; detail.append(f"missing page {pid}")
                continue
            for target in [f"key-{pid}"] if ("options" in page or page.get("write") or page.get("kind") in ("choice", "role", "write", "task")) else []:
                if target not in key_ids:
                    answer_route_ok = False; detail.append(f"no key for {pid}")
                if f'href="#{target}"' not in html_text and f'data-answer-target="{target}"' not in html_text:
                    answer_route_ok = False; detail.append(f"no direct link for {pid}")
            for question in page.get("questions") or []:
                qid = question.get("id")
                target = f"key-{qid}"
                if target not in key_ids:
                    answer_route_ok = False; detail.append(f"no key for {qid}")
                if f'href="#{target}"' not in html_text:
                    answer_route_ok = False; detail.append(f"no direct link for {qid}")
        keys_id = keys_page["id"] if keys_page else None
        if not keys_page or f'href="#page-{keys_id}"' not in html_text:
            answer_route_ok = False; detail.append("no contents/answer link to keys")
        gate("Direct task-to-answer route", answer_route_ok, f"{len(task_pages)} task pages; {detail or 'all linked to keys'}")
        quiz_pages = [p for p in pages if p.get("kind") == "quiz"]
        if quiz_pages:
            expected_quiz = sum(len(q.get("options") or []) for p in quiz_pages for q in p.get("questions") or [])
            quiz_buttons = len(re.findall(r'class="choice quiz-choice"', html_text))
            no_inline_answers = 'data-correct=' not in html_text
            live_status = 'role="status"' in html_text
            gate("Practice and answer key separated",
                 quiz_buttons == expected_quiz and no_inline_answers and live_status and bool(keys_page),
                 f"{expected_quiz} quiz options, {quiz_buttons} choice buttons, inline answers {'none' if no_inline_answers else 'present'}, live status {'present' if live_status else 'missing'}")
        immediate_pages = [p for p in pages if "options" in p and p.get("kind") != "quiz"]
        if immediate_pages:
            choice_ok = True
            choice_detail = []
            for page in immediate_pages:
                block = f'data-choice-block' in html_text and 'role="status"' in html_text and 'aria-pressed="false"' in html_text
                if not block or not page.get("why"):
                    choice_ok = False; choice_detail.append(page["id"])
            correct_count = len(re.findall(r'data-correct="true"', html_text))
            expected_choices = sum(len(p.get("options") or []) for p in immediate_pages)
            wrong_count = len(re.findall(r'data-correct="false"', html_text))
            choice_ok = choice_ok and correct_count == len(immediate_pages) and wrong_count == expected_choices - correct_count
            gate("Choice feedback and bounded retry", choice_ok,
                 f"{expected_choices} options, {correct_count} correct, {wrong_count} retry, live status region {'present' if 'role=\"status\"' in html_text else 'missing'}")
        write_pages = [p for p in pages if p.get("write") or p.get("kind") in ("write", "task")]
        write_ok = len(re.findall(r'<textarea ', html_text)) >= len(write_pages) and 'class="print-only line"' in html_text
        gate("Writing space and print lines", write_ok,
             f"{len(write_pages)} writing prompts; {parser.textareas} textareas; print lines {'present' if 'print-only line' in html_text else 'missing'}")
        gate("Phone and print navigation", 'data-action="next"' in html_text and 'data-action="back"' in html_text and 'page-indicator' in html_text,
             f"{len(pages)} staged pages with Back/Next and page indicator")
    else:
        chapters = lesson["chapters"]
        toc_ok = all(f'href="#{ch["id"]}"' in html_text for ch in chapters)
        keys_ok = all(f'href="#{(ch.get("exercise") or {}).get("id") or ch["id"] + "-answer"}"' in html_text for ch in chapters if ch.get("exercise"))
        gate("Contents and direct worked-key routes", toc_ok and keys_ok,
             f"{len(chapters)} chapters linked; exercises with direct keys: {sum(1 for ch in chapters if ch.get('exercise'))}")
        gate("Print representation for worked keys", 'print-answer' in html_text and 'class="answer screen-only"' in html_text,
             "screen details plus print-visible answer blocks")

    print_ok = "@page" in css_text and "@media print" in css_text and ".screen-only{display:none!important}" in css_text.replace(" ", "")
    style_print = style["print"]
    size_literal = f'{style_print["trim_width_in"]}in {style_print["trim_height_in"]}in'
    trim_ok = size_literal in css_text
    controls_hidden = re.search(r"\.screen-only\s*[,{][^}]*display\s*:\s*none", css_text) is not None
    gate("Print CSS and trim size", print_ok and trim_ok and controls_hidden,
         f"@page size {size_literal}: {'present' if trim_ok else 'missing'}; screen controls hidden: {'yes' if controls_hidden else 'no'}")

    svg_bad = [s for s in parser.svgs if not (s.get("role") == "img" and s.get("aria-label")) and s.get("aria-hidden") != "true"]
    focus_ok = ":focus-visible" in css_text
    motion_ok = "prefers-reduced-motion" in css_text
    meta_ok = 'name="viewport"' in html_text and '<html lang="en">' in html_text and "<title>" in html_text
    gate("Accessibility and progressive enhancement",
         not svg_bad and focus_ok and motion_ok and meta_ok,
         f"{len(parser.svgs)} svg; unlabeled {len(svg_bad)}; focus-visible {focus_ok}; reduced-motion {motion_ok}")

    failures = [g["label"] for g in gates if g["status"] != "pass"]
    return {"passed": not failures, "gates": gates, "failures": failures,
            "stats": {"choices": parser.choices, "buttons": parser.buttons, "textareas": parser.textareas,
                      "details": parser.details, "svgs": len(parser.svgs), "pages": len(parser.fragment_links)}}


def write_epub(lesson: dict[str, Any], style: dict[str, Any], output: Path) -> None:
    """Write a small valid EPUB 3 companion (text-first; art lives in the HTML/PDF)."""
    title = lesson["title"]
    identifier = f"urn:vrooli:book-studio:{lesson.get('slug', 'interactive')}"
    css = ("body{font-family:Georgia,serif;line-height:1.55;margin:5%}"
           "h1,h2{line-height:1.15}blockquote{border-left:3px solid #888;margin:1em 0;padding:.4em .8em}"
           ".page{margin-bottom:2em}.answer-print{font-weight:bold}")
    body_parts = [f"<h1>{esc(title)}</h1>"]
    if lesson.get("subtitle"):
        body_parts.append(f"<p><em>{esc(lesson['subtitle'])}</em></p>")
    if style["layout"] == "staged":
        for page in lesson.get("pages") or []:
            body_parts.append(f'<section class="page" id="{esc(page["id"])}">')
            heading = page.get("heading") or lesson["title"]
            body_parts.append(f"<h2>{esc(heading)}</h2>")
            for field in ("setup", "quote", "prompt", "lead", "tip", "answer", "why", "check"):
                if page.get(field):
                    body_parts.append(f"<p>{esc(page[field])}</p>")
            for label, key in (("body", "body"),):
                for paragraph in page.get("body") or []:
                    body_parts.append(f"<p>{esc(paragraph)}</p>")
            for example in page.get("examples") or []:
                body_parts.append(f"<blockquote>{esc(example.get('quote') or '')}</blockquote><p>{esc(example.get('reply') or '')} — {esc(example.get('note') or '')}</p>")
            for item in page.get("items") or []:
                body_parts.append(f"<h3>{esc(item.get('label') or '')}</h3><p>{esc(item.get('answer') or '')} {esc(item.get('why') or '')}</p>")
            if page.get("transfer"):
                body_parts.append(f"<p>{esc(page['transfer'].get('prompt') or '')}</p><p class=\"answer-print\">{esc(page['transfer'].get('check') or '')}</p>")
            body_parts.append("</section>")
    else:
        for chapter in lesson.get("chapters") or []:
            body_parts.append(f'<section class="page" id="{esc(chapter["id"])}">')
            body_parts.append(f"<h2>{esc(chapter.get('title') or chapter['id'])}</h2>")
            if chapter.get("lead"):
                body_parts.append(f"<p>{esc(chapter['lead'])}</p>")
            for block in chapter.get("body_html") or chapter.get("body") or []:
                if isinstance(block, str) and block.lstrip().startswith("<"):
                    # strip tags conservatively for the text companion
                    body_parts.append(re.sub(r"<[^>]+>", "", block))
                else:
                    body_parts.append(f"<p>{esc(block)}</p>")
            exercise = chapter.get("exercise")
            if exercise:
                body_parts.append(f"<h3>{esc(exercise.get('title') or 'Exercise')}</h3><ol>")
                for q in exercise.get("questions") or []:
                    body_parts.append(f"<li>{esc(q)}</li>")
                body_parts.append("</ol><p>" + re.sub(r"<[^>]+>", "", str(exercise.get("answer_html") or exercise.get("answer") or "")) + "</p>")
            body_parts.append("</section>")
    xhtml = ('<?xml version="1.0" encoding="utf-8"?>\n'
             '<!DOCTYPE html>\n'
             '<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="en" lang="en">\n'
             f'<head><meta charset="utf-8"/><title>{esc(title)}</title><link rel="stylesheet" href="style.css" type="text/css"/></head>\n'
             f'<body>{"".join(body_parts)}</body>\n</html>\n')
    nav = ('<?xml version="1.0" encoding="utf-8"?>\n<!DOCTYPE html>\n'
           '<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="en" lang="en">\n'
           f'<head><meta charset="utf-8"/><title>Contents</title></head><body><nav epub:type="toc" id="toc"><h1>Contents</h1><ol>'
           f'<li><a href="text.xhtml">{esc(title)}</a></li></ol></nav></body></html>\n')
    package = ('<?xml version="1.0" encoding="utf-8"?>\n'
               '<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">\n'
               f'<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">{esc(identifier)}</dc:identifier>'
               f'<dc:title>{esc(title)}</dc:title><dc:language>en</dc:language>'
               f'<dc:creator>{esc(project_author(lesson.get("author")))}</dc:creator>'
               '<meta property="dcterms:modified">2026-01-01T00:00:00Z</meta></metadata>\n'
               '<manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>'
               '<item id="text" href="text.xhtml" media-type="application/xhtml+xml"/>'
               '<item id="css" href="style.css" media-type="text/css"/></manifest>\n'
               '<spine><itemref idref="nav"/><itemref idref="text"/></spine>\n</package>\n')
    container = ('<?xml version="1.0" encoding="utf-8"?>\n'
                 '<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">'
                 '<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>\n')
    output.parent.mkdir(parents=True, exist_ok=True)

    def add(name: str, content: str, compress: int) -> None:
        info = zipfile.ZipInfo(name, date_time=(2026, 1, 1, 0, 0, 0))
        info.compress_type = compress
        info.external_attr = 0o644 << 16
        archive.writestr(info, content)

    with zipfile.ZipFile(output, "w") as archive:
        add("mimetype", "application/epub+zip", zipfile.ZIP_STORED)
        add("META-INF/container.xml", container, zipfile.ZIP_DEFLATED)
        add("OEBPS/content.opf", package, zipfile.ZIP_DEFLATED)
        add("OEBPS/nav.xhtml", nav, zipfile.ZIP_DEFLATED)
        add("OEBPS/text.xhtml", xhtml, zipfile.ZIP_DEFLATED)
        add("OEBPS/style.css", css, zipfile.ZIP_DEFLATED)


def freeze_pdf_metadata(path: Path) -> dict[str, str]:
    """Normalize Chromium PDF wall-clock metadata so rebuilds are deterministic."""
    from pypdf import PdfReader, PdfWriter
    reader = PdfReader(str(path))
    writer = PdfWriter()
    writer.clone_document_from_reader(reader)
    epoch = "D:20000101000000Z"
    writer.add_metadata({"/CreationDate": epoch, "/ModDate": epoch})
    temporary = path.with_name(path.name + ".metadata.tmp")
    with temporary.open("wb") as output:
        writer.write(output)
    temporary.replace(path)
    return {"policy": "fixed-reproducible-epoch", "timestamp": epoch, "library": "pypdf"}


def _chromium_path(playwright: Any) -> Path:
    chrome = Path(playwright.chromium.executable_path)
    if chrome.exists():
        return chrome
    found = next((Path.home() / ".cache" / "ms-playwright").glob("chromium-*/chrome-linux/chrome"), None)
    if found:
        return found
    return chrome


def browser_verify(html_path: Path, pdf_path: Path | None, lesson: dict[str, Any], style: dict[str, Any],
                   output_dir: Path | None = None, *, viewports: tuple[int, ...] = (320, 390, 430, 1024)) -> dict[str, Any]:
    """Exercise the emitted HTML in Chromium and produce the print PDF when requested."""
    from playwright.sync_api import sync_playwright
    results: dict[str, Any] = {"viewports": list(viewports), "errors": [], "checks": {}}
    url = Path(html_path).resolve().as_uri()
    output_dir = Path(output_dir) if output_dir else None
    if output_dir:
        output_dir.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=str(_chromium_path(pw)), args=["--no-sandbox"])
        page = browser.new_page()
        errors: list[str] = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        layout = style["layout"]
        try:
            for width in viewports:
                page.set_viewport_size({"width": width, "height": 844})
                page.goto(url)
                overflow = page.evaluate("document.documentElement.scrollWidth <= window.innerWidth + 1")
                if not overflow:
                    results["errors"].append(f"horizontal overflow at {width}px")
                if layout == "staged":
                    count = page.locator("article.page").count()
                    if count == 0:
                        results["errors"].append(f"no staged pages at {width}px"); continue
                    drafted = False
                    for index in range(count):
                        if not page.evaluate("document.documentElement.scrollWidth <= window.innerWidth + 1"):
                            results["errors"].append(f"overflow on page {index + 1} at {width}px")
                        active = page.locator("article.page:not([hidden])")
                        if active.locator("[data-choice-block]").count():
                            block = active.locator("[data-choice-block]").first
                            buttons = block.locator(".choice")
                            if block.locator('.choice[data-correct]').count() >= 2:
                                wrong = block.locator('.choice[data-correct="false"]').first
                                right = block.locator('.choice[data-correct="true"]').first
                                wrong.click()
                                feedback = block.locator(".feedback").inner_text()
                                if not feedback.startswith("Try again"):
                                    results["errors"].append(f"wrong choice feedback at {width}px: {feedback[:40]}")
                                right.click()
                                feedback = block.locator(".feedback").inner_text()
                                if not feedback.startswith("Yes"):
                                    results["errors"].append(f"correct choice feedback at {width}px: {feedback[:40]}")
                            elif buttons.count() >= 2 and active.locator(".quiz-choice").count():
                                first_choice = active.locator(".quiz-choice").first
                                first_choice.click()
                                feedback = active.locator(".quiz-feedback").inner_text()
                                if first_choice.get_attribute("aria-pressed") != "true" or "recorded" not in feedback.lower():
                                    results["errors"].append(f"quiz choice recording at {width}px: {feedback[:50]}")
                                if active.locator("[data-correct]").count():
                                    results["errors"].append(f"quiz page reveals inline answers at {width}px")
                        if active.locator("textarea.write-area").count():
                            area = active.locator("textarea.write-area").first
                            area.fill("Draft test reply.")
                            drafted = True
                        if width == 390 and index == 0 and output_dir:
                            page.screenshot(path=str(output_dir / "phone.png"), full_page=True)
                        if width == 390 and index == count - 1 and output_dir:
                            page.screenshot(path=str(output_dir / "keys.png"), full_page=True)
                        page.locator('article.page:not([hidden]) [data-action="next"]').click()
                    # after wrap we should be at first page
                    first_id = page.evaluate("document.querySelector('article.page:not([hidden])').id")
                    if first_id != "page-cover" and first_id != f"page-{lesson['pages'][0]['id']}":
                        results["errors"].append(f"next from last page did not return to first at {width}px (got {first_id})")
                    if drafted:
                        for _ in range(count):
                            if page.locator("article.page:not([hidden])").get_attribute("data-page-id") == lesson["pages"][-1]["id"]:
                                break
                            page.locator('article.page:not([hidden]) [data-action="next"]').click()
                        summary = page.locator("#draft-summary").inner_text()
                        if "Draft test" not in summary:
                            results["errors"].append(f"draft did not persist to keys at {width}px: {summary[:60]}")
                    # direct answer link from a task page
                    page.goto(url)
                    for step in range(count):
                        active = page.locator("article.page:not([hidden])")
                        route = None
                        if active.get_attribute("data-answer-target"):
                            target_id = active.get_attribute("data-answer-target")
                            route = active.locator(f'a[data-goto][href="#{target_id}"]').first
                        elif active.locator('.answer-route a[data-goto]').count():
                            route = active.locator('.answer-route a[data-goto]').first
                            target_id = (route.get_attribute("href") or "").lstrip("#")
                        if route is not None:
                            route.click()
                            if not target_id or page.locator(f"#{target_id}").count() == 0:
                                results["errors"].append(f"direct answer target {target_id} missing at {width}px")
                            break
                        page.locator('article.page:not([hidden]) [data-action="next"]').click()
                else:
                    if not page.evaluate("document.querySelectorAll('.chapter').length > 0"):
                        results["errors"].append("no chapters rendered")
                    if page.locator(".toc a").count() == 0:
                        results["errors"].append("contents empty")
                    if page.locator(".exercise details").count():
                        det = page.locator(".exercise details").first
                        det.locator("summary").click()
                        if not det.evaluate("e => e.open"):
                            results["errors"].append("worked key did not open")
                    if width == 390 and output_dir:
                        page.screenshot(path=str(output_dir / "phone.png"), full_page=False)
                    sim = page.locator("[data-rule30-sim]")
                    if sim.count():
                        before = sim.locator('[data-sim="time"]').input_value()
                        sim.locator('[data-sim="next"]').click()
                        after = sim.locator('[data-sim="time"]').input_value()
                        if int(after) != int(before) + 1:
                            results["errors"].append("simulator did not advance")
            # print rendering and PDF
            page.goto(url)
            page.emulate_media(media="print")
            if layout == "staged":
                gaps = page.locator("article.page").evaluate_all(
                    "els => els.map(e => { const foot = e.querySelector('.page-foot'); const body = e.querySelector('.page-body'); if (!foot || !body || getComputedStyle(foot).display === 'none') return 999; return foot.getBoundingClientRect().top - body.getBoundingClientRect().bottom; })"
                )
                results["checks"]["footer_clearance_px"] = [round(value, 1) for value in gaps]
                if min(gaps) <= 8:
                    results["errors"].append(f"print content overlaps footer (min gap {min(gaps):.1f}px)")
                results["checks"]["print_screen_controls_hidden"] = page.locator(".screen-only").first.evaluate("e => getComputedStyle(e).display === 'none'")
                if not results["checks"]["print_screen_controls_hidden"]:
                    results["errors"].append("screen-only controls visible in print")
            if pdf_path is not None:
                page.pdf(path=str(pdf_path), prefer_css_page_size=True, print_background=True, tagged=True)
                try:
                    results["checks"]["pdf_metadata_policy"] = freeze_pdf_metadata(Path(pdf_path))
                except Exception as error:
                    results["errors"].append(f"PDF metadata freeze failed: {error}")
                try:
                    from pypdf import PdfReader
                    reader = PdfReader(str(pdf_path))
                    results["checks"]["pdf_pages"] = len(reader.pages)
                    box = list(reader.pages[0].mediabox)
                    results["checks"]["pdf_mediabox_pt"] = [float(box[2]), float(box[3])]
                    expected = [float(style["print"]["trim_width_in"]) * 72, float(style["print"]["trim_height_in"]) * 72]
                    results["checks"]["expected_trim_pt"] = expected
                    if abs(float(box[2]) - expected[0]) > 1.5 or abs(float(box[3]) - expected[1]) > 1.5:
                        results["errors"].append(f"PDF trim {box[2]}x{box[3]} does not match {expected[0]}x{expected[1]}")
                    if layout == "staged" and len(reader.pages) != len(lesson["pages"]):
                        results["errors"].append(f"PDF page count {len(reader.pages)} != staged pages {len(lesson['pages'])}")
                except Exception as error:  # pragma: no cover - dependency-specific
                    results["errors"].append(f"PDF inspection failed: {error}")
            if output_dir and pdf_path is not None and shutil.which("pdftoppm"):
                try:
                    from PIL import Image
                    prefix = output_dir / "pdf-page"
                    subprocess.run(["pdftoppm", "-scale-to", "405", "-png", str(pdf_path), str(prefix)], check=True, timeout=120)
                    files = sorted(output_dir.glob("pdf-page-*.png"))
                    if files:
                        images = [Image.open(path).convert("RGB") for path in files]
                        columns = min(3, len(images))
                        rows = (len(images) + columns - 1) // columns
                        tw, th = images[0].size
                        sheet = Image.new("RGB", (tw * columns, th * rows), (238, 236, 228))
                        for index, image in enumerate(images):
                            sheet.paste(image, ((index % columns) * tw, (index // columns) * th))
                        sheet.save(output_dir / "print-proof.png", optimize=True)
                        for path in files:
                            path.unlink()
                except Exception as error:
                    results["errors"].append(f"proof sheet failed: {error}")
        finally:
            if errors:
                results["errors"].extend(f"page error: {item}" for item in errors)
            browser.close()
    results["passed"] = not results["errors"]
    return results


def build_interactive_edition(lesson_path: Path, style_id: str, output_dir: Path, *,
                              variant: dict[str, Any] | None = None, browser: bool = True) -> dict[str, Any]:
    """Render HTML, PDF, EPUB, audit and previews for one interactive variant."""
    lesson = load_lesson(lesson_path)
    style = interactive_style(style_id)
    result = build_html(lesson, style, variant=variant or {})
    output_dir = Path(output_dir)
    output_dir.mkdir(parents=True, exist_ok=True)
    html_path = output_dir / "interactive.html"
    pdf_path = output_dir / "interior.pdf"
    epub_path = output_dir / "interior.epub"
    html_path.write_text(result["html"], encoding="utf-8")
    audit = audit_html(result["html"], result["lesson"], style)
    write_epub(result["lesson"], style, epub_path)
    browser_result = browser_verify(html_path, pdf_path, result["lesson"], style, output_dir) if browser else {
        "passed": None, "skipped": True, "errors": [], "checks": {}, "viewports": [320, 390, 430, 1024]
    }
    manifest = {
        "schema": "book-studio.interactive-edition.v1",
        "author": project_author(result["lesson"].get("author")),
        "lesson_title": result["lesson"]["title"],
        "lesson_slug": result["lesson"]["slug"],
        "template_id": "interactive-lesson",
        "style_id": style["id"],
        "layout": style["layout"],
        "variant": variant or {},
        "print": style["print"],
        "components": style["components"],
        "lesson_sha256": sha256_file(lesson_path),
        "html_sha256": sha256_file(html_path),
        "pdf_sha256": sha256_file(pdf_path) if pdf_path.is_file() else None,
        "epub_sha256": sha256_file(epub_path),
        "audit": audit,
        "browser": browser_result,
        "page_map": result["page_map"],
        "self_contained": True,
        "limits": [
            "No cold human reader trial has run; automated structural/browser checks do not establish learning gains.",
            "EPUB is a simple text companion; print PDF and interactive HTML are the primary reviewed formats.",
            "Printer-specific CMYK/bleed preflight and physical proof remain open before sale.",
        ],
    }
    (output_dir / "page-map.json").write_text(json.dumps({
        "schema_version": 1, "layout": style["layout"], "page_count": result["page_count"],
        "pages": result["page_map"],
    }, indent=2) + "\n", encoding="utf-8")
    (output_dir / "source.json").write_text(json.dumps(result["lesson"], indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    (output_dir / "interactive-manifest.json").write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    return {"output_dir": str(output_dir), "manifest": manifest, "lesson": result["lesson"], "style": style,
            "html": str(html_path), "pdf": str(pdf_path), "epub": str(epub_path)}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--lesson", type=Path, required=True)
    parser.add_argument("--style", required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--order", help="comma-separated page ids for a variant")
    parser.add_argument("--no-browser", action="store_true")
    args = parser.parse_args(argv)
    variant = {"order": [item.strip() for item in args.order.split(",") if item.strip()]} if args.order else {}
    result = build_interactive_edition(args.lesson, args.style, args.out, variant=variant, browser=not args.no_browser)
    print(json.dumps({"output_dir": result["output_dir"], "audit": result["manifest"]["audit"]["passed"],
                      "browser": result["manifest"]["browser"].get("passed")}, indent=2))
    return 0 if result["manifest"]["audit"]["passed"] and result["manifest"]["browser"].get("passed") is not False else 2


if __name__ == "__main__":
    raise SystemExit(main())
