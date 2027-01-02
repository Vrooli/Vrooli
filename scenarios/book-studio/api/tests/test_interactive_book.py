"""Tests for the data-driven interactive/web book engine and builder."""
from __future__ import annotations

import json
from pathlib import Path

import pytest

from book_studio.engine.interactive_book import (
    audit_html,
    build_html,
    from_legacy_lesson,
    interactive_style,
    load_lesson,
    write_epub,
)
from book_studio.interactive_builder import _sanitize_config

LESSON = Path(__file__).resolve().parents[1] / "src" / "book_studio" / "engine" / "proofs" / "say-it-clearly-interactive" / "lesson.json"


def test_staged_lesson_is_self_contained_and_audits_clean():
    lesson = load_lesson(LESSON)
    style = interactive_style("cafe-roleplay-lesson")
    result = build_html(lesson, style)
    html = result["html"]
    assert result["page_count"] == 9
    assert "Say It Clearly at Work" in html
    assert "Six for the road" in html
    assert "@page{size:8.5in 11in;margin:0}" in html
    assert "@media print" in html
    assert 'data-goto="keys"' in html
    assert 'role="status"' in html
    assert 'aria-pressed="false"' in html
    assert "<textarea " in html
    assert "eval(" not in html
    audit = audit_html(html, result["lesson"], style)
    assert audit["passed"], audit
    labels = {gate["label"]: gate["status"] for gate in audit["gates"]}
    assert labels["Self-contained offline document"] == "pass"
    assert labels["Direct task-to-answer route"] == "pass"
    assert labels["Direct task-to-answer route"] == "pass"
    assert labels["Practice and answer key separated"] == "pass"
    assert labels["Print CSS and trim size"] == "pass"


def test_variant_order_changes_sequence_without_changing_content():
    lesson = load_lesson(LESSON)
    style = interactive_style("cafe-roleplay-lesson")
    interleaved = build_html(lesson, style, variant={"order": ["cover", "intro", "lesson-1", "quiz-1", "lesson-2", "write-1", "quiz-2", "write-2", "keys"]})["html"]
    blocked = build_html(lesson, style, variant={"order": ["cover", "intro", "lesson-1", "lesson-2", "quiz-1", "write-1", "quiz-2", "write-2", "keys"]})["html"]
    assert interleaved.index('id="page-quiz-1"') < interleaved.index('id="page-lesson-2"')
    assert blocked.index('id="page-lesson-2"') < blocked.index('id="page-quiz-1"')
    assert interleaved.index('id="page-cover"') < interleaved.index('id="page-intro"')
    assert blocked.index('id="page-cover"') < blocked.index('id="page-intro"')
    with pytest.raises(ValueError):
        build_html(lesson, style, variant={"order": ["cover", "intro"]})


def test_other_staged_style_and_legacy_conversion():
    lesson = load_lesson(LESSON)
    style = interactive_style("workbook-staged-writer")
    result = build_html(lesson, style)
    assert audit_html(result["html"], result["lesson"], style)["passed"]
    legacy = {
        "title": "Trial lesson",
        "subtitle": "Short practice",
        "intro": "Intro paragraph.",
        "case": {"time": "08:00", "heading": "A call", "setup": "Setup.", "quote": "Quote.", "prompt": "Pick one?", "options": ["A", "B"], "correct": 1, "why": "Because B."},
        "rule": {"heading": "Rule", "lead": "Lead.", "examples": [["q", "r", "n"], ["q2", "r2", "n2"]], "tip": "Tip."},
        "role": {"time": "08:10", "heading": "Role", "setup": "S.", "quote": "Q.", "prompt": "P.", "answer": "Model.", "why": "Reason."},
        "transfer": "Transfer?",
        "check": "Check.",
    }
    canonical = from_legacy_lesson(legacy)
    assert canonical["schema"] == "book-studio/interactive-lesson/v1"
    assert [page["id"] for page in canonical["pages"]] == ["cover", "intro", "case", "rule", "role", "keys"]
    assert canonical["pages"][2]["correct"] == 1
    assert "options" not in canonical["pages"][5]


def test_chapters_layout_supports_direct_keys_and_simulator(tmp_path):
    svg = '<svg viewBox="0 0 10 10" aria-hidden="true"><rect width="10" height="10" fill="#205646"/></svg>'
    lesson = {
        "schema": "book-studio/interactive-lesson/v1",
        "title": "A small field guide",
        "slug": "small-field-guide",
        "subtitle": "Two chapters",
        "eyebrow": "Reader proof",
        "reading_map": [{"id": "ch-1", "title": "First", "hint": "Begin here"}],
        "chapters": [
            {
                "id": "ch-1",
                "kicker": "01 · Start",
                "title": "The first idea",
                "lead": "Lead paragraph.",
                "body_html": ["<p>Body <strong>text</strong>.</p>"],
                "figure": {"svg": svg, "alt": "Decorative diagram"},
                "figure_caption": "Figure 1.",
                "exercise": {"id": "c1-answer", "questions": ["What is it?"], "answer_html": "<p><strong>Answer.</strong></p>", "summary": "Open key"},
                "simulator": {"id": "sim-1", "kind": "rule30", "width": 21, "generations": 8},
            },
            {
                "id": "ch-2",
                "kicker": "02 · Next",
                "title": "The second idea",
                "body_html": ["<p>More text.</p>"],
                "exercise": {"id": "c2-answer", "questions": ["Why?"], "answer": "Because."},
            },
        ],
        "_base": str(tmp_path),
    }
    style = interactive_style("field-guide-reader")
    result = build_html(lesson, style)
    html = result["html"]
    assert "data-layout" not in html  # chapters mode has its own layout, not staged pages
    assert 'class="toc"' in html and 'href="#ch-1"' in html and 'href="#ch-2"' in html
    assert 'href="#c1-answer"' in html and 'href="#c2-answer"' in html
    assert "print-answer" in html
    assert "data-rule30-sim" in html
    assert "eval(" not in html
    audit = audit_html(html, result["lesson"], style)
    assert audit["passed"], audit
    epub = tmp_path / "book.epub"
    write_epub(result["lesson"], style, epub)
    assert epub.is_file() and epub.stat().st_size > 500


def test_sanitize_interactive_config_resolves_paths_and_validates_variants(tmp_path):
    config_path = tmp_path / "interactive-config.json"
    config = {
        "book_key": "demo-book",
        "title": "Demo Book",
        "version": "0.1.0",
        "store_version": "0.1.0-interactive",
        "template_id": "interactive-lesson",
        "lesson": "lesson.json",
        "work_dir": "work",
        "catalog_output": "catalog.json",
        "variants": [
            {"slug": "call-first", "style": "cafe-roleplay-lesson", "order": ["cover", "intro", "case", "keys"]},
            {"slug": "rule-first", "style": "workbook-staged-writer", "label": "Rule first"},
        ],
    }
    config_path.write_text(json.dumps(config), encoding="utf-8")
    resolved = _sanitize_config(config, config_path)
    assert resolved["lesson"] == str((tmp_path / "lesson.json").resolve())
    assert resolved["work_dir"] == str((tmp_path / "work").resolve())
    assert resolved["catalog_output"] == str((tmp_path / "catalog.json").resolve())
    assert resolved["browser"] is True
    assert resolved["variants"][0]["store_version"] == "0.1.0-interactive-call-first"
    assert resolved["variants"][1]["label"] == "Rule first"
    assert resolved["guidance"]["posture"] == "adaptive"
    assert resolved["guidance"]["skills"] == ["book-studio-interactive-design"]

    bad = dict(config)
    bad["variants"] = [{"slug": "Bad Slug", "style": "cafe-roleplay-lesson"}]
    with pytest.raises(ValueError):
        _sanitize_config(bad, config_path)

    bad_style = dict(config)
    bad_style["variants"] = [{"slug": "one", "style": "missing-style"}]
    with pytest.raises(ValueError):
        _sanitize_config(bad_style, config_path)
