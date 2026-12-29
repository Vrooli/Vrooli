"""Build a low-effort operator review packet from a proof index.

The packet lists every partner-view proposal and every latest review-requested outcome that
has no operator verdict. Each item carries one recommended response; the operator can reply
"accept all" or override numbered items.
"""
from __future__ import annotations

import argparse
import datetime as dt
import html
import json
from pathlib import Path

from walkthrough import RATING_GUIDE, _guidance


# Kinds the operator actually judges: produced artifacts and review requests. Owner/process evidence
# (plans, reports, audits, debt/repair records) stays in the proof inventory but is not a decision.
OPERATOR_REVIEW_KINDS = {
    "book", "book-page", "cover", "cover-set", "copy", "video", "film", "image", "illustration",
    "landing-page", "walkthrough", "demo", "postcard", "ux-preview", "workbook", "sample-set",
    "review-set", "offer", "strategy-memo", "proposal-register",
}

VISUAL_KINDS = {"book", "book-page", "cover", "cover-set", "image", "illustration", "workbook",
                "sample-set", "postcard", "ux-preview", "landing-page"}
MOTION_KINDS = {"video", "film", "walkthrough", "demo"}
COPY_KINDS = {"copy", "review-set"}


def _recent(entry, since):
    return (entry.get("at") or "") >= since


def _review_guidance(entry, evidence=None):
    kind = (entry.get("kind") or "").casefold()
    evidence = evidence or {}
    if kind in {"book", "book-page", "workbook"}:
        return _guidance(evidence.get("template_id") or entry.get("template_id") or entry.get("kind") or "book")
    if kind in {"cover", "cover-set", "image", "illustration", "postcard"}:
        return [
            "Does the image read clearly at thumbnail and full size, with one clear focal point?",
            "Is the title/subject legible and correctly spelled, with enough contrast and safe margins?",
            "Does it match the story/product/tone and look original rather than generic stock?",
            "Is provenance/rights (AI model, license, external assets) recorded honestly?",
        ]
    if kind in MOTION_KINDS:
        return [
            "Does the walkthrough/demo show the actual artifact end to end, without hiding broken parts?",
            "Is it clear what the viewer is seeing and what to look for or rate?",
            "Can the reviewer verify the claim against the linked whole file?",
            "Are captions/audio legible and within a short, watchable length?",
        ]
    if kind in COPY_KINDS:
        return [
            "Is every post/proposal complete, self-contained and understandable without prior context?",
            "Does it match Vrooli's canonical public facts and link to the real repository/product?",
            "Does it avoid invented customers, revenue, release claims or hallucinated specifics?",
            "Is publication explicitly held for operator approval; nothing has been sent or posted?",
        ]
    if kind in {"strategy-memo", "offer", "proposal-register"}:
        return [
            "Is there a concrete recommendation tied to current evidence, not generic advice?",
            "Are costs, risks, owners and next actions explicit?",
            "Is anything presented as approved or published that still needs operator action?",
        ]
    return [
        "Does the artifact deliver its promised outcome in a form a real reader could use?",
        "Open the exact whole file and check this is not a short placeholder or excerpt.",
        "Are evidence, provenance and any unresolved risks stated honestly?",
    ]


def _recommendation(entry, *, partner):
    kind = (entry.get("kind") or "").casefold()
    if partner:
        if kind in {"book", "book-page", "workbook"} or kind in VISUAL_KINDS:
            return "REVIEW whole-book walkthrough · SHOW in partner view only if production-ready; otherwise HIDE"
        if kind in COPY_KINDS:
            return "HOLD · approve copy before any publication; nothing is sent automatically"
        return "REVIEW · SHOW only after explicit operator approval; otherwise HIDE"
    if kind in {"book", "book-page", "workbook"} or kind in VISUAL_KINDS:
        return "REVIEW walkthrough · rate production readiness 1–10; keep private unless approved"
    if kind in MOTION_KINDS:
        return "WATCH video · rate production readiness 1–10; keep private unless approved"
    if kind in COPY_KINDS:
        return "HOLD · publishable copy proposal; approve or return for revision; nothing published"
    if kind in {"strategy-memo", "offer", "proposal-register"}:
        return "OWNER DECISION · approve direction or return for revision; no external action"
    return "REVIEW exact file · keep private unless approved"


def _linked_book(index, entry):
    ref = f"{entry.get('deliverable_id')}@{entry.get('version')}"
    did = entry.get("deliverable_id")
    for row in index.get("book_studio", {}).get("editions", []):
        refs = row.get("deliverable_refs") or []
        if ref in refs or did in refs:
            return row
    return None


def _evidence(index, entry):
    """Links the reviewer needs: whole book, cover image, walkthrough video/page and manifest parts."""
    owner = Path(entry.get("owner") or "")
    manifest_path = entry.get("manifest_path")
    manifest = {}
    if manifest_path and Path(manifest_path).is_file():
        try:
            manifest = json.loads(Path(manifest_path).read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            manifest = {}
    parts = {}
    for part in manifest.get("parts", []):
        rel = part.get("path")
        if rel and owner:
            parts[part.get("role")] = (owner / rel) if not Path(rel).is_absolute() else Path(rel)
    path_value = entry.get("path") or manifest.get("path") or ""
    whole = Path(path_value) if Path(path_value).is_absolute() else (owner / path_value)
    evidence = {
        "whole_book": whole if whole.is_file() else None,
        "walkthrough_page": parts.get("walkthrough-page"),
        "walkthrough_video": parts.get("walkthrough-video"),
        "cover": None,
        "template_id": manifest.get("template_id"),
    }
    for role, path in parts.items():
        if role.startswith("cover-") and evidence["whole_book"] and path.name.endswith(".pdf"):
            break
    book = _linked_book(index, entry)
    if book:
        proof = book.get("proof") or {}
        evidence["template_id"] = book.get("template_id") or evidence["template_id"]
        proof_path = proof.get("proof_path")
        if proof_path:
            proof_dir = Path(proof_path).parent
            assets = proof_dir / "assets"
            try:
                detail = json.loads(Path(proof_path).read_text(encoding="utf-8"))
                if detail.get("template_id"):
                    evidence["template_id"] = detail["template_id"]
                if not evidence["cover"]:
                    covers = detail.get("covers") or []
                    if covers and covers[0].get("front_asset"):
                        candidate = assets / covers[0]["front_asset"]
                        if candidate.is_file():
                            evidence["cover"] = candidate
            except (OSError, json.JSONDecodeError):
                pass
            if not evidence["walkthrough_page"]:
                candidate = assets / "presentation" / "walkthrough.html"
                if candidate.is_file():
                    evidence["walkthrough_page"] = candidate
            if not evidence["walkthrough_video"]:
                candidate = assets / "presentation" / "walkthrough.mp4"
                if candidate.is_file():
                    evidence["walkthrough_video"] = candidate
            preview = proof.get("preview")
            if not evidence["cover"] and preview and (assets / preview).is_file():
                evidence["cover"] = assets / preview
        # Prefer the whole-book PDF attached to the edition when it exists.
        edition_id = book.get("source_id")
        if edition_id:
            candidate = owner / edition_id / "whole-book.pdf"
            if candidate.is_file():
                evidence["whole_book"] = candidate
            presentation = owner / edition_id / "presentation"
            if not evidence["walkthrough_page"] and (presentation / "walkthrough.html").is_file():
                evidence["walkthrough_page"] = presentation / "walkthrough.html"
            if not evidence["walkthrough_video"] and (presentation / "walkthrough.mp4").is_file():
                evidence["walkthrough_video"] = presentation / "walkthrough.mp4"
            if not evidence["cover"] and (presentation / "assets" / "cover-01.png").is_file():
                evidence["cover"] = presentation / "assets" / "cover-01.png"
    if evidence["cover"] is None and evidence["walkthrough_page"]:
        cover = evidence["walkthrough_page"].parent / "assets" / "cover-01.png"
        if cover.is_file():
            evidence["cover"] = cover
    return evidence


def build_packet(index, since):
    entries = index["deliverables"]["entries"]
    outcomes = [e for e in entries
                if e.get("status") == "verified" and e.get("group") == "outcome"]
    # Latest version per deliverable for review-requested/no-verdict decisions.
    latest = {}
    for entry in outcomes:
        key = entry.get("deliverable_id")
        order = (entry.get("at") or "", entry.get("version") or "")
        if key not in latest or order > latest[key][0]:
            latest[key] = (order, entry)
    partner_rows = []
    for entry in sorted(outcomes, key=lambda e: (e.get("at") or "", e.get("deliverable_id") or ""), reverse=True):
        if (entry.get("partner_summary") and entry.get("partner") is not True
                and _recent(entry, since) and entry.get("decision") not in ("revise", "feedback_only")):
            action = _recommendation(entry, partner=True)
            evidence = _evidence(index, entry)
            partner_rows.append({"entry": entry, "action": action, "rating": None,
                                 "guidance": _review_guidance(entry, evidence), "evidence": evidence})
    review_rows = []
    excluded = 0
    for _, entry in sorted(latest.values(), key=lambda pair: (pair[1].get("at") or "", pair[1].get("deliverable_id") or ""), reverse=True):
        if entry.get("review_requested") and entry.get("decision") is None and entry.get("operator_score") is None:
            # Already listed as a partner proposal if it carries a partner summary.
            if entry.get("partner_summary"):
                continue
            operator_review = entry.get("operator_review")
            if operator_review is None:
                operator_review = entry.get("kind") in OPERATOR_REVIEW_KINDS
            if not operator_review or not _recent(entry, since):
                excluded += 1
                continue
            evidence = _evidence(index, entry)
            review_rows.append({"entry": entry, "action": _recommendation(entry, partner=False), "rating": None,
                                "guidance": _review_guidance(entry, evidence), "evidence": evidence})
    return {"generated_at": dt.datetime.now(dt.timezone.utc).isoformat(),
            "since": since, "partner": partner_rows, "review": review_rows,
            "excluded_owner_evidence": excluded}


def _item(number, row, *, partner=False):
    entry = row["entry"]
    evidence = row.get("evidence") or {}
    lines = [f"### {number}. {entry.get('title')}",
             f"- Exact ref: `{entry.get('deliverable_id')}@{entry.get('version')}` · line `{entry.get('line') or '—'}` · kind `{entry.get('kind')}` · {entry.get('at')}",
             f"- Owner: `{entry.get('owner')}`"]
    whole = evidence.get("whole_book")
    if whole:
        lines.append(f"- Whole book/file: [{whole.name}]({whole.as_uri()})")
    elif entry.get("path"):
        lines.append(f"- File: [{Path(entry.get('path') or '').name}]({Path(entry.get('path') or '').as_uri()})")
    if evidence.get("cover"):
        lines.append(f"- Cover preview: [open image]({evidence['cover'].as_uri()})")
    if evidence.get("walkthrough_page"):
        video = f" · [video]({evidence['walkthrough_video'].as_uri()})" if evidence.get("walkthrough_video") else ""
        lines.append(f"- Visual walkthrough: [open walkthrough]({evidence['walkthrough_page'].as_uri()}){video}")
    if entry.get("summary"):
        lines.append(f"- Summary: {entry['summary']}")
    if partner and entry.get("partner_summary"):
        lines.append(f"- Proposed partner text: {entry['partner_summary']}")
    if entry.get("review_prompt"):
        lines.append(f"- Reviewer question: {entry['review_prompt']}")
    guidance = row.get("guidance") or []
    if guidance:
        lines.append("- What to look for:")
        lines += [f"  - {item}" for item in guidance]
    lines.append(f"- How to rate: {RATING_GUIDE}")
    lines.append(f"- **Recommendation:** {row['action']}")
    return "\n".join(lines)


def markdown(packet):
    lines = [
        "# Proof review decisions",
        "",
        f"Generated {packet['generated_at']} · recent since {packet['since']}",
        "",
        "Reply in chat with **`ACCEPT ALL`** to apply every recommendation below, or override by number "
        "(for example `12=no, 14=7/10, 21=show yes`). Nothing is recorded until you answer.",
        "",
        f"Owner/process evidence kept out of operator decisions: {packet.get('excluded_owner_evidence', 0)} record(s).",
        "",
        f"## Partner view proposals · {len(packet['partner'])}",
        "",
    ]
    n = 1
    for row in packet["partner"]:
        lines.append(_item(n, row, partner=True))
        lines.append("")
        n += 1
    lines += [f"## Review-requested outcomes with no verdict · {len(packet['review'])}", ""]
    for row in packet["review"]:
        lines.append(_item(n, row))
        lines.append("")
        n += 1
    return "\n".join(lines) + "\n"


def _options(row, partner):
    if partner:
        opts = [row["action"], "SHOW YES · no rating (approve for partner view)", "HIDE", "SKIP"]
    else:
        opts = [row["action"], "RATE 7/10 · keep private", "RATE 8/10 · keep private",
                "RATE 9/10 · keep private", "RATE 4/10 · send back for revision", "SKIP"]
    seen = []
    for value in opts:
        if value not in seen:
            seen.append(value)
    return seen


def html_document(packet):
    """Self-contained decision sheet: change any select, copy the short reply."""
    cards = []
    counter = 0
    for section, partner in (("Partner view proposals", True), ("Review-requested outcomes with no verdict", False)):
        cards.append(f"<h2>{html.escape(section)}</h2>")
        for row in packet["partner" if partner else "review"]:
            counter += 1
            entry = row["entry"]
            evidence = row.get("evidence") or {}
            options = _options(row, partner)
            selects = "".join(
                f'<option value="{html.escape(opt, quote=True)}"{" selected" if opt == options[0] else ""}>{html.escape(opt)}</option>'
                for opt in options)
            whole = evidence.get("whole_book")
            path = whole or Path(entry.get("path") or "")
            summary = entry.get("summary") or ""
            partner_text = entry.get("partner_summary") if partner else None
            extra = ""
            if partner_text:
                extra += f'<p class="meta"><b>Proposed partner text:</b> {html.escape(partner_text)}</p>'
            if entry.get("review_prompt"):
                extra += f'<p class="meta"><b>Question:</b> {html.escape(entry["review_prompt"])}</p>'
            media = ""
            if evidence.get("cover"):
                media += f'<img class="cover" src="{evidence["cover"].as_uri()}" alt="Cover preview for {html.escape(entry.get("title") or "")}">'
            if evidence.get("walkthrough_video"):
                media += f'<video class="walk" controls preload="metadata" src="{evidence["walkthrough_video"].as_uri()}"></video>'
            links = []
            if path:
                links.append(f'<a href="{path.as_uri()}" target="_blank" rel="noopener">Open whole book/file ↗</a>')
            if evidence.get("walkthrough_page"):
                links.append(f'<a href="{evidence["walkthrough_page"].as_uri()}" target="_blank" rel="noopener">Open visual walkthrough ↗</a>')
            if evidence.get("cover"):
                links.append(f'<a href="{evidence["cover"].as_uri()}" target="_blank" rel="noopener">Open cover image ↗</a>')
            guidance = "".join(f"<li>{html.escape(item)}</li>" for item in (row.get("guidance") or []))
            guide = f'<div class="guide"><b>What to look for</b><ul>{guidance}</ul><p><b>How to rate:</b> {html.escape(RATING_GUIDE)}</p></div>' if guidance else ""
            cards.append(f"""
<article class="card" data-number="{counter}" data-default="{html.escape(options[0], quote=True)}">
  <div class="head"><span class="num">{counter}</span><div>
    <h3>{html.escape(entry.get("title") or "")}</h3>
    <p class="ref">{html.escape(entry.get("deliverable_id") or "")}@{html.escape(entry.get("version") or "")} · line {html.escape(entry.get("line") or "—")} · {html.escape(entry.get("kind") or "")} · {html.escape(entry.get("at") or "")}</p>
  </div></div>
  <p>{html.escape(summary)}</p>{extra}
  <div class="media">{media}</div>
  <p class="links">{' · '.join(links)}</p>
  {guide}
  <label>Response <select class="choice">{selects}</select></label>
  <p class="rec">Recommended: <b>{html.escape(options[0])}</b></p>
</article>""")
    return f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Proof review decisions · {html.escape(packet['since'])}</title>
<style>
:root{{font:16px/1.5 system-ui;color:#18332b;background:#f1f5ed;--accent:#195c47}}
body{{max-width:980px;margin:auto;padding:1.2rem}} a{{color:var(--accent)}}
.card{{background:#fff;border:1px solid #c6d5c9;border-radius:.7rem;padding:1rem 1.1rem;margin:.8rem 0}}
.head{{display:flex;gap:.7rem;align-items:start}}.num{{background:var(--accent);color:#fff;border-radius:999px;width:2rem;height:2rem;display:grid;place-items:center;flex:none;font-weight:700}}
h3{{margin:.1rem 0}}.ref,.meta,.rec{{font-size:.9rem;color:#496158}}.rec b{{color:#18332b}}
select{{font:inherit;padding:.25rem .4rem;max-width:100%}}
.media{{display:grid;grid-template-columns:160px 1fr;gap:.8rem;align-items:start;margin:.7rem 0}}
.media img.cover{{width:160px;max-height:230px;object-fit:contain;background:#fff;border:1px solid #c6d5c9;border-radius:.4rem}}
.media video.walk{{width:100%;max-width:620px;aspect-ratio:16/9;background:#101714;border-radius:.4rem}}
.links{{font-size:.92rem}}
.guide{{background:#f6f8f3;border:1px solid #d7e2d8;border-radius:.5rem;padding:.6rem .8rem;margin:.6rem 0;font-size:.9rem}}
.guide ul{{margin:.35rem 0 .45rem;padding-left:1.2rem}}.guide p{{margin:.35rem 0}}
.reply{{position:sticky;top:0;z-index:2;background:#183b34;color:#f3f7ef;padding:.8rem;border-radius:.7rem;margin-bottom:1rem}}
.reply textarea{{width:100%;font:inherit;box-sizing:border-box;padding:.4rem;border-radius:.4rem}}
.reply button{{font:inherit;padding:.4rem .8rem;border:0;border-radius:.4rem;background:#f3f7ef;color:#183b34;cursor:pointer;margin:.4rem .4rem 0 0}}
</style></head><body>
<h1>Proof review decisions</h1>
<p>Change any response you want, then copy the short reply into chat. If you leave everything as recommended, the reply is simply <b>ACCEPT ALL</b>.</p>
<div class="reply"><textarea id="reply" rows="3" readonly>ACCEPT ALL</textarea><br>
<button type="button" id="copy">Copy reply</button><span id="status"></span></div>
{''.join(cards)}
<script>
const reply = document.getElementById('reply');
function update() {{
  const overrides = [...document.querySelectorAll('.card')].filter(card => {{
    const select = card.querySelector('.choice');
    return select.value !== card.dataset.default;
  }}).map(card => card.dataset.number + '=' + card.querySelector('.choice').value);
  reply.value = overrides.length ? 'Overrides: ' + overrides.join('; ') : 'ACCEPT ALL';
  document.getElementById('status').textContent = overrides.length ? ' · ' + overrides.length + ' override(s)' : '';
}}
for (const select of document.querySelectorAll('.choice')) select.addEventListener('change', update);
document.getElementById('copy').addEventListener('click', async () => {{
  try {{ await navigator.clipboard.writeText(reply.value); document.getElementById('status').textContent = ' · copied'; }}
  catch {{ reply.select(); document.execCommand('copy'); document.getElementById('status').textContent = ' · copied'; }}
}});
</script></body></html>"""


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--index", required=True)
    parser.add_argument("--since", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--html", help="also write an interactive decision sheet")
    args = parser.parse_args(argv)
    index = json.loads(Path(args.index).read_text(encoding="utf-8"))
    packet = build_packet(index, args.since)
    text = markdown(packet)
    out = Path(args.out).expanduser()
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(text, encoding="utf-8")
    if args.html:
        page = Path(args.html).expanduser()
        page.parent.mkdir(parents=True, exist_ok=True)
        page.write_text(html_document(packet), encoding="utf-8")
    print(f"{len(packet['partner'])} partner proposals, {len(packet['review'])} operator review outcomes, "
          f"{packet.get('excluded_owner_evidence', 0)} owner/process records kept out -> {out}")


if __name__ == "__main__":
    main()
