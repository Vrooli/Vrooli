#!/usr/bin/env python3
"""Generate a static, public-safe niche directory from verified campaign leads.

This is the reusable directory-website capability for monetizable niche
directories and the portfolio's own promotion. It reads only public business
fields from a campaign JSON (organization, URL, public route label, notes,
source date); it intentionally omits emails, phone numbers, private-store data
and internal scoring from the public HTML/JSON.

Hard boundaries:
- No fabricated listings, ratings, reviews, traffic or sponsors.
- Organic order is alphabetical by name within category; sponsorship, if added
  later, must be labelled and never silently reorder organic results.
- The maintained-by disclosure names Vrooli's ownership where relevant.
- Prepared assets are not published; deployment/approval belongs to the operator
  through landing-page-business-suite / funnel-builder.
"""
from __future__ import annotations

import datetime as dt
import html
import json
import re
from pathlib import Path

EMAIL_RE = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
PHONE_RE = re.compile(r"\(?\d{3}\)?[-.\s]\d{3}[-.\s]\d{4}")
STRATEGY_CATEGORY = {
    "partner-email": "Newsletters & Editorial",
    "directory-launch": "Launch Directories",
    "community-post": "Communities",
    "sample-first-diagnostic": "Agencies & Consultancies",
    "diagnostic": "Independent Practices",
}
ROUTE_LABEL = {
    "partner-email": "Public editorial / newsletter contact route",
    "directory-launch": "Public submission / launch listing route",
    "community-post": "Public community post route (read rules first)",
    "sample-first-diagnostic": "Public business contact route",
    "diagnostic": "Public practice contact route",
}


def sanitize_public_text(text: str, limit: int = 280) -> str:
    text = text or ""
    text = EMAIL_RE.sub("[contact route on site]", text)
    text = PHONE_RE.sub("[phone on site]", text)
    text = re.sub(r"\s+", " ", text).strip()
    return text[:limit]


def directory_entries(campaign: dict, *, include_strategies: tuple[str, ...] | None = None) -> list[dict]:
    entries: list[dict] = []
    for lead in campaign.get("leads", []):
        name = sanitize_public_text(lead.get("organization") or "", 90)
        url = str(lead.get("url") or "").strip()
        if not name or not url.startswith(("http://", "https://")):
            continue
        strategy = lead.get("strategy") or "partner-email"
        if include_strategies and strategy not in include_strategies:
            continue
        if lead.get("origin") != "public_business":
            continue
        category = STRATEGY_CATEGORY.get(strategy, "Other Public Channels")
        note = sanitize_public_text(lead.get("notes") or "", 220)
        entries.append({
            "lead_id": lead.get("lead_id"),
            "name": name,
            "url": url,
            "category": category,
            "route_label": ROUTE_LABEL.get(strategy, "Public business route on site"),
            "strategy": strategy,
            "note": note,
            "last_verified": lead.get("source_date") or "",
            "source_family": sanitize_public_text(lead.get("source_family") or "public business page", 120),
        })
    entries.sort(key=lambda e: (e["category"], e["name"].lower()))
    return entries


def validate_entries(entries: list[dict]) -> list[str]:
    errors: list[str] = []
    if not entries:
        errors.append("directory has no entries")
    seen = set()
    for e in entries:
        if not e.get("name") or not e.get("url"):
            errors.append("entry missing name or url")
        if e["url"] in seen:
            errors.append(f"duplicate url {e['url']}")
        seen.add(e["url"])
        blob = " ".join([e.get("name", ""), e.get("note", ""), e.get("source_family", "")])
        if EMAIL_RE.search(blob):
            errors.append(f"email-like text leaked in entry {e.get('name')}")
        if PHONE_RE.search(blob):
            errors.append(f"phone-like text leaked in entry {e.get('name')}")
        if not e.get("last_verified"):
            errors.append(f"entry {e['name']} missing last_verified")
    return errors


def render_html(
    entries: list[dict],
    *,
    title: str,
    subtitle: str,
    disclosure: str,
    generated_at: str,
    canonical_status: str = "prepared proof asset — not yet published",
) -> str:
    categories: dict[str, list[dict]] = {}
    for e in entries:
        categories.setdefault(e["category"], []).append(e)
    nav = "".join(
        f'<a href="#{html.escape(cat.lower().replace(" & ", "-").replace(" ", "-"))}">{html.escape(cat)} ({len(items)})</a>'
        for cat, items in categories.items()
    )
    sections = []
    for cat, items in categories.items():
        anchor = html.escape(cat.lower().replace(" & ", "-").replace(" ", "-"))
        cards = []
        for e in items:
            cards.append(
                "<article class=\"card\">"
                f"<h3><a href=\"{html.escape(e['url'])}\" rel=\"noopener noreferrer\">{html.escape(e['name'])}</a></h3>"
                f"<p class=\"route\">{html.escape(e['route_label'])}</p>"
                + (f"<p class=\"note\">{html.escape(e['note'])}</p>" if e.get("note") else "")
                + f"<p class=\"meta\">Last verified {html.escape(e['last_verified'])} · <span class=\"domain\">{html.escape(e['url'].split('/')[2] if '://' in e['url'] else e['url'])}</span></p>"
                "</article>"
            )
        sections.append(
            f"<section id=\"{anchor}\"><h2>{html.escape(cat)} <span class=\"count\">{len(items)}</span></h2>"
            f"<div class=\"grid\">{''.join(cards)}</div></section>"
        )
    return f"""<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{html.escape(title)}</title>
<style>
  :root {{ --ink:#17231f; --muted:#5c6b64; --line:#dbe4df; --soft:#f4f8f6; --accent:#126b4b; --warn:#fff4dd; }}
  body {{ font: 16px/1.55 system-ui, -apple-system, Segoe UI, sans-serif; color: var(--ink); max-width: 1040px; margin: 34px auto; padding: 0 20px; }}
  h1 {{ line-height: 1.15; margin-bottom: .25em; }}
  h2 {{ font-size: 1.15rem; margin-top: 2.2em; border-bottom: 1px solid var(--line); padding-bottom: .25em; }}
  h3 {{ font-size: 1rem; margin: 0 0 .35em; }}
  a {{ color: var(--accent); }}
  .kicker {{ font: 600 12px/1.4 system-ui; letter-spacing: .12em; text-transform: uppercase; color: var(--accent); }}
  .meta, .muted {{ color: var(--muted); font-size: 13px; }}
  aside {{ padding: 13px 16px; background: var(--warn); border-left: 4px solid #a76800; margin: 18px 0; }}
  nav {{ display: flex; flex-wrap: wrap; gap: 10px 16px; margin: 14px 0; font-size: 14px; }}
  .grid {{ display: grid; grid-template-columns: repeat(auto-fit, minmax(270px, 1fr)); gap: 14px; }}
  .card {{ border: 1px solid var(--line); border-radius: 10px; padding: 14px; background: #fff; }}
  .route {{ font-size: 13px; color: var(--accent); margin: .2em 0; font-weight: 600; }}
  .note {{ margin: .4em 0; font-size: 14px; }}
  .count {{ color: var(--muted); font-weight: 400; font-size: 13px; }}
  .domain {{ font-family: ui-monospace, monospace; font-size: 12px; }}
  footer {{ margin-top: 3em; border-top: 1px solid var(--line); padding-top: 1em; color: var(--muted); font-size: 13px; }}
</style>
<main>
  <p class="kicker">Prepared niche directory · {html.escape(canonical_status)}</p>
  <h1>{html.escape(title)}</h1>
  <p class="muted">{html.escape(subtitle)}</p>
  <aside><strong>Disclosure.</strong> {html.escape(disclosure)}</aside>
  <nav>{nav}</nav>
  {''.join(sections)}
  <footer>
    <p><strong>Editorial method.</strong> Listings are included only when a public business/channel page was fetched and a public route or route label was verified. Last-verified dates are the source observation date. No ratings, traffic, user counts or paid rankings are invented here. Organic order is alphabetical within category; any future sponsorship slot must be labelled and must not silently reorder organic entries.</p>
    <p><strong>Corrections and freshness.</strong> This prepared asset requires operator review, current terms checks and a publishing identity/contact before deployment. Re-verify every route before any outreach or publication; a stale listing is removed or marked stale rather than guessed.</p>
    <p>Generated {html.escape(generated_at)} from the campaign registry. No email addresses or phone numbers are included in this public view.</p>
  </footer>
</main>
</html>
"""


def build_directory(
    campaign: dict,
    out_dir: Path,
    *,
    title: str,
    subtitle: str,
    disclosure: str,
    generated_at: str | None = None,
    include_strategies: tuple[str, ...] | None = None,
) -> dict:
    generated_at = generated_at or dt.datetime.now(dt.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")
    entries = directory_entries(campaign, include_strategies=include_strategies)
    errors = validate_entries(entries)
    if errors:
        raise ValueError("directory validation failed: " + "; ".join(errors))
    out_dir.mkdir(parents=True, exist_ok=True)
    html_text = render_html(entries, title=title, subtitle=subtitle, disclosure=disclosure, generated_at=generated_at)
    directory = {
        "schema": "vrooli.outreach.directory/v1",
        "title": title,
        "status": "prepared_proof_not_published",
        "generated_at": generated_at,
        "source_campaign": campaign.get("id"),
        "disclosure": disclosure,
        "method": "Alphabetical within category; verified public business/channel pages only; no emails/phones in public view; labels future sponsorship.",
        "entry_count": len(entries),
        "categories": sorted({e["category"] for e in entries}),
        "entries": entries,
    }
    sources = {
        "schema": "vrooli.outreach.directory-sources/v1",
        "generated_at": generated_at,
        "source_campaign": campaign.get("id"),
        "note": "Public-source provenance for directory entries. Contact details are intentionally not included in the public directory.",
        "entries": [
            {
                "lead_id": e["lead_id"],
                "name": e["name"],
                "url": e["url"],
                "category": e["category"],
                "last_verified": e["last_verified"],
                "source_family": e["source_family"],
            }
            for e in entries
        ],
    }
    (out_dir / "index.html").write_text(html_text)
    (out_dir / "directory.json").write_text(json.dumps(directory, indent=2, ensure_ascii=False) + "\n")
    (out_dir / "sources.json").write_text(json.dumps(sources, indent=2, ensure_ascii=False) + "\n")
    return {"out_dir": str(out_dir), "entry_count": len(entries), "categories": directory["categories"]}
