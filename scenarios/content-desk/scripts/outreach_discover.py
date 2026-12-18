#!/usr/bin/env python3
"""Compliant lead discovery runner for public-business outreach campaigns.

Uses `web-search research answer <query> --effort l0 --json` for discovery and
fetches public business pages directly to verify title, route and service facts.
It never contacts anyone, never uses logins or scrapes behind walls, never
collects personal profile data, and refuses SCRYR (private-store workflow).

Accepted candidates carry source family/date, transparent score components,
origin=public_business and the campaign's conservative prepared status.
Applying candidates writes the campaign JSON registry and a discovery receipt;
`db sync` then imports them into the operational store.
"""
from __future__ import annotations

import datetime as dt
import html as html_lib
import json
import re
import ssl
import subprocess
import urllib.parse
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve()
SCENARIO = HERE.parents[1]
OUTREACH = SCENARIO / "outreach"
DISCOVERY_DIR = OUTREACH / "discovery"
QUERIES_PATH = DISCOVERY_DIR / "queries.json"

GENERIC_EXCLUDED_HOSTS = {
    "facebook.com", "linkedin.com", "instagram.com", "x.com", "twitter.com",
    "youtube.com", "tiktok.com", "pinterest.com", "reddit.com",
    "google.com", "maps.google.com", "play.google.com", "apps.apple.com",
}

O14_EXCLUDED_HOSTS = GENERIC_EXCLUDED_HOSTS | {
    "yelp.com", "bbb.org", "thumbtack.com", "angi.com", "homeadvisor.com",
    "houzz.com", "clutch.co", "upcity.com", "designrush.com", "goodfirms.co",
    "sortlist.com", "expertise.com", "g2.com", "capterra.com", "indeed.com",
    "ziprecruiter.com", "glassdoor.com", "yellowpages.com", "manta.com",
    "nextdoor.com", "crunchbase.com", "trustpilot.com", "medium.com",
}

AQUILA_EXCLUDED_HOSTS = GENERIC_EXCLUDED_HOSTS | {
    "medium.com", "dev.to", "hashnode.com", "wikipedia.org", "amazon.com",
    "producthunt.com", "news.ycombinator.com", "github.com", "gitlab.com",
    "t.me", "discord.com", "discord.gg", "cal.com", "docs.google.com",
    "developer.apple.com", "indiemakerlist.com", "reo.dev",
}

STUDIO_EXCLUDED_HOSTS = GENERIC_EXCLUDED_HOSTS | {
    "yelp.com", "classpass.com", "mindbodyonline.com", "wellnessliving.com",
    "bbb.org", "yellowpages.com", "mapquest.com", "tripadvisor.com",
    "eventbrite.com", "meetup.com", "nextdoor.com", "manta.com",
    "indeed.com", "ziprecruiter.com", "glassdoor.com", "thumbtack.com",
    "booksy.com", "fresha.com", "vagaro.com", "g2.com", "capterra.com",
    "medium.com", "substack.com", "patch.com", "southjersey.com",
    "nj.com", "philly.com", "inquirer.com", "onlyinyourstate.com",
}

CAMPAIGN_RULES = {
    "o14-market-scan-buyers": {
        "prefix": "O14",
        "status": "prepared_awaiting_offer_release",
        "strategy": "sample-first-diagnostic",
        "organization_type": "agency_or_consultancy",
        "source_family": "public business website + web-search discovery",
        "excluded_hosts": O14_EXCLUDED_HOSTS,
        "fit_patterns": [
            r"\b(marketing|digital|web design|website design|seo|branding|advertising|consulting|creative agency|design agency|brand studio)\b",
        ],
        "geo_patterns": [
            r"\b(philadelphia|philly|south jersey|new jersey|camden|burlington|gloucester|cherry hill|mount laurel|voorhees|marlton|moorestown|haddonfield|deptford)\b",
        ],
        "service_patterns": [r"\b(services|clients|small business|branding|strategy|web|seo|content|social media)\b"],
        "exclude_patterns": [r"\b(signs? (?:&|and) banners?|custom signs?|sign graphics|directory of agencies|best digital marketing agencies)\b"],
    },
    "aquila-launch-partners": {
        "prefix": "AQ",
        "status": "prepared_not_approved",
        "strategy": "partner-email",
        "source_family": "public developer channel page + web-search discovery",
        "excluded_hosts": AQUILA_EXCLUDED_HOSTS,
        "fit_patterns": [
            r"\b(newsletter|launch|directory|community|developer|devtools|dev tools|startup|indie|maker|hacker|tools|showcase)\b",
        ],
        "geo_patterns": [],
        "service_patterns": [r"\b(product|tool|app|builders|engineers|software|code|programming|technical)\b"],
        "exclude_patterns": [
            r"\b(job board|hiring now|careers page|bootcamp|training course)\b",
            r"\b\d+\s+(best|product launch)\b",
            r"\bbest (developer|product|directories)\b",
            r"\bsubreddits for\b",
            r"\bsteps from creation\b",
        ],
    },
    "o14-content-sample-month": {
        "prefix": "C14",
        "status": "prepared_awaiting_offer_release",
        "strategy": "sample-first-content",
        "organization_type": "independent_studio",
        "source_family": "public studio website + web-search discovery",
        "excluded_hosts": STUDIO_EXCLUDED_HOSTS,
        "fit_patterns": [
            r"\b(yoga|pilates|barre|fitness|gym|studio|movement|training|wellness|classes?|workouts?)\b",
        ],
        "geo_patterns": [
            r"\b(cherry hill|mount laurel|voorhees|marlton|moorestown|haddonfield|hadon township|deptford|washington township|collingswood|medford|sewell|turnersville|glassboro|pitman|westmont|south jersey|new jersey|nj)\b",
        ],
        "service_patterns": [
            r"\b(classes?|schedule|membership|memberships|studio|training|sessions?|coaching|instructors?|yoga|pilates|barre|fitness|strength|conditioning)\b",
        ],
        "exclude_patterns": [
            r"\b(orangetheory|club pilates|yogasix|barre3|hotworx|f45|anytime fitness|la fitness|planet fitness|gold's gym|crunch fitness|life time|equinox|burn boot camp|9round|pure barre|row house|stretchlab|stretch lab)\b",
            r"\b(best \d+|top \d+|best (gyms?|yoga|fitness|studios?)|directory of|find (gyms?|yoga|studios?)|search results?)\b",
            r"\b(teacher training|yoga certification|franchise|franchising|careers?|jobs?|hiring|grand opening|new location)\b",
        ],
    },
}

EMAIL_RE = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
PHONE_RE = re.compile(r"\(?\d{3}\)?[-.\s]\d{3}[-.\s]\d{4}")
TITLE_RE = re.compile(r"<title[^>]*>(.*?)</title>", re.S | re.I)
DESC_RE = re.compile(r'<meta[^>]+name=["\']description["\'][^>]+content=["\'](.*?)["\']', re.S | re.I)
DESC_RE_ALT = re.compile(r'<meta[^>]+content=["\'](.*?)["\'][^>]+name=["\']description["\']', re.S | re.I)
SITE_NAME_RE = re.compile(r'<meta[^>]+property=["\']og:site_name["\'][^>]+content=["\'](.*?)["\']', re.S | re.I)
SITE_NAME_RE_ALT = re.compile(r'<meta[^>]+content=["\'](.*?)["\'][^>]+property=["\']og:site_name["\']', re.S | re.I)
SCRIPT_STYLE_RE = re.compile(r"<script.*?</script>|<style.*?</style>|<noscript.*?</noscript>", re.S | re.I)
TAG_RE = re.compile(r"<[^>]+>")

BAD_EMAIL_DOMAINS = (
    "example.com", "yourbusiness.com", "yourdomain.com", "domain.com", "email.com",
    "sentry.io", "wixpress.com", "shopify.com", "godaddy.com", "cloudflare.com",
    "squarespace.com", "wordpress.com", "2x.png", "3x.png",
)


def normalize_domain(url: str) -> str:
    try:
        host = urllib.parse.urlparse(url).hostname or ""
    except Exception:
        return ""
    host = host.lower().strip(".")
    if host.startswith("www."):
        host = host[4:]
    return host


def is_excluded_url(url: str, excluded_hosts: set[str]) -> bool:
    if not re.match(r"^https?://", url or "", re.I):
        return True
    host = normalize_domain(url)
    if not host:
        return True
    for blocked in excluded_hosts:
        if host == blocked or host.endswith("." + blocked):
            return True
    return False


def parse_search_output(data: dict) -> list[dict]:
    """Extract search result rows from the web-search research answer JSON shape."""
    rows: list[dict] = []
    seen: set[str] = set()
    for item in data.get("results") or []:
        url = item.get("url") or ""
        if url and url not in seen:
            seen.add(url)
            rows.append({"url": url, "title": item.get("title") or "", "snippet": item.get("snippet") or ""})
    brief = data.get("brief") or {}
    for item in brief.get("citations") or []:
        url = item.get("url") or ""
        if url and url not in seen:
            seen.add(url)
            rows.append({"url": url, "title": item.get("title") or "", "snippet": ""})
    return rows


def extract_facts(html: str, url: str) -> dict:
    title_match = TITLE_RE.search(html or "")
    title = html_lib.unescape(title_match.group(1).strip()) if title_match else ""
    desc_match = DESC_RE.search(html or "") or DESC_RE_ALT.search(html or "")
    description = html_lib.unescape(desc_match.group(1).strip()) if desc_match else ""
    site_match = SITE_NAME_RE.search(html or "") or SITE_NAME_RE_ALT.search(html or "")
    site_name = html_lib.unescape(site_match.group(1).strip()) if site_match else ""
    stripped = SCRIPT_STYLE_RE.sub(" ", html or "")
    stripped = TAG_RE.sub(" ", stripped)
    text = re.sub(r"\s+", " ", html_lib.unescape(stripped)).strip()
    emails = []
    for e in EMAIL_RE.findall(html or ""):
        low = e.lower()
        if any(low.endswith("@" + d) or low.endswith(d) for d in BAD_EMAIL_DOMAINS):
            continue
        if low not in emails:
            emails.append(low)
    preferred = ("info@", "hello@", "contact@", "editor@", "team@", "hi@", "support@")
    email = next((e for pref in preferred for e in emails if e.startswith(pref)), emails[0] if emails else "")
    passwords = re.findall(r"type=[\"']password[\"']", html or "", re.I)
    has_form = "<form" in (html or "").lower() or bool(passwords)
    phones = sorted(set(PHONE_RE.findall(text)))[:3]
    return {
        "url": url,
        "domain": normalize_domain(url),
        "title": re.sub(r"\s+", " ", title)[:160],
        "description": re.sub(r"\s+", " ", description)[:300],
        "site_name": re.sub(r"\s+", " ", site_name)[:120],
        "text": text[:4000],
        "emails": emails[:5],
        "public_email": email,
        "phones": phones,
        "has_form": has_form,
    }


def fetch_public_page(url: str, timeout: int = 15) -> dict:
    ctx = ssl.create_default_context()
    headers = {"User-Agent": "Mozilla/5.0 (X11; Linux x86_64) outreach-research/1.0"}
    req = urllib.request.Request(url, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout, context=ctx) as resp:
            raw = resp.read(300000)
            final_url = resp.geturl()
            status = resp.status
            ctype = resp.headers.get("Content-Type", "")
    except Exception as exc:
        return {"url": url, "status": 0, "error": str(exc)[:160], "title": "", "text": ""}
    if "html" not in ctype.lower() and "xml" not in ctype.lower():
        return {"url": url, "status": status, "error": f"non-html content-type: {ctype[:60]}", "title": "", "text": ""}
    html = raw.decode("utf-8", "ignore")
    facts = extract_facts(html, final_url or url)
    facts["status"] = status
    facts["source_url"] = url
    return facts


def _matches_any(patterns: list[str], text: str) -> bool:
    return any(re.search(p, text or "", re.I) for p in patterns)


def score_candidate(campaign_id: str, facts: dict) -> tuple[int, dict]:
    rules = CAMPAIGN_RULES[campaign_id]
    text = " ".join([facts.get("title", ""), facts.get("description", ""), facts.get("text", "")])
    components: dict[str, int] = {}
    components["channel_fit"] = 30 if _matches_any(rules["fit_patterns"], text) else 0
    if campaign_id == "o14-market-scan-buyers":
        components["geography"] = 20 if _matches_any(rules["geo_patterns"], text) else 0
    else:
        components["audience_fit"] = 20 if _matches_any(rules["service_patterns"], text) else 0
    components["public_route"] = 20 if (facts.get("has_form") or facts.get("public_email")) else 10 if facts.get("status") == 200 else 0
    components["page_accessible"] = 15 if facts.get("status") == 200 and facts.get("title") else 0
    components["service_clarity"] = 15 if _matches_any(rules["service_patterns"], text) else 0
    return min(100, sum(components.values())), components


def tier_for(score: int) -> str:
    if score >= 80:
        return "A"
    if score >= 65:
        return "B"
    if score >= 50:
        return "C"
    return "D"


GENERIC_NAME_PARTS = {
    "home", "homepage", "about", "about us", "contact", "contact us", "welcome",
    "submit", "submit a tool", "submit your startup or product for free",
    "blog", "news", "services", "portfolio", "menu",
}


def _domain_name(domain: str) -> str:
    stem = (domain or "").split(".")[0]
    words = [w for w in re.split(r"[-_]", stem) if w]
    if not words:
        return (domain or "").strip()
    return " ".join(w[:1].upper() + w[1:] for w in words)[:90]


def infer_organization(facts: dict) -> str:
    site_name = (facts.get("site_name") or "").strip()
    if site_name:
        first = re.split(r"\s+[|–—-]\s+", site_name)[0].strip()
        first = re.sub(r"^(about|welcome to)\s+", "", first, flags=re.I).strip()
        if first and first.lower() not in GENERIC_NAME_PARTS and 2 <= len(first) <= 70:
            return first
    title = (facts.get("title") or "").strip()
    if title:
        parts = [p.strip() for p in re.split(r"\s+[|–—-]\s+", title) if p.strip()]
        cleaned = []
        for part in parts:
            low = part.lower()
            if low in GENERIC_NAME_PARTS:
                continue
            part = re.sub(r"^(about|welcome to)\s+", "", part, flags=re.I).strip()
            if part and part.lower() not in GENERIC_NAME_PARTS:
                cleaned.append(part)
        if cleaned:
            # Prefer the last meaningful segment (usually the brand after a tagline).
            name = cleaned[-1]
            if 2 <= len(name) <= 70 and not re.match(r"^#?\s*\d+", name) and "best rated" not in name.lower():
                return name
    return _domain_name(facts.get("domain") or "")


def infer_strategy(campaign_id: str, facts: dict) -> str:
    if campaign_id != "aquila-launch-partners":
        return CAMPAIGN_RULES[campaign_id]["strategy"]
    text = " ".join([facts.get("title", ""), facts.get("description", ""), facts.get("url", "")]).lower()
    if re.search(r"\b(newsletter|magazine|digest)\b", text):
        return "partner-email"
    if re.search(r"\b(launch|directory|submit|showcase|listing)\b", text):
        return "directory-launch"
    if re.search(r"\b(community|forum|discussion|hacker|maker|indie)\b", text):
        return "community-post"
    return "partner-email"


def infer_route_type(campaign_id: str, facts: dict) -> str:
    if campaign_id != "aquila-launch-partners":
        return "agency_or_consultancy"
    strategy = infer_strategy(campaign_id, facts)
    return {
        "partner-email": "newsletter_or_editorial_contact",
        "directory-launch": "developer_tool_launch_directory",
        "community-post": "developer_community",
    }.get(strategy, "partner_contact_route")


def next_lead_id(campaign_id: str, existing_ids: list[str]) -> str:
    prefix = CAMPAIGN_RULES[campaign_id]["prefix"]
    max_n = 0
    for lid in existing_ids:
        m = re.match(rf"^{re.escape(prefix)}-(\d+)$", lid or "")
        if m:
            max_n = max(max_n, int(m.group(1)))
    return f"{prefix}-{max_n + 1:03d}"


def candidate_to_lead(campaign_id: str, facts: dict, lead_id: str, date: str, score: int, components: dict, snippet: str = "") -> dict:
    if campaign_id not in CAMPAIGN_RULES:
        raise ValueError(f"campaign {campaign_id} is not enabled for automated discovery")
    rules = CAMPAIGN_RULES[campaign_id]
    notes = (facts.get("description") or facts.get("title") or snippet or "").strip()
    notes = re.sub(r"\s+", " ", notes)[:260]
    if facts.get("has_form") and not facts.get("public_email"):
        route_note = "public contact/submission form on site"
    elif facts.get("public_email"):
        route_note = "public business email displayed on site"
    else:
        route_note = "public site; contact route needs verification"
    score_basis = ", ".join(f"{k}={v}" for k, v in components.items())
    common = {
        "lead_id": lead_id,
        "organization": infer_organization(facts),
        "url": facts.get("url") or facts.get("source_url"),
        "source_date": date,
        "fit_score": score,
        "tier": tier_for(score),
        "strategy": infer_strategy(campaign_id, facts),
        "status": rules["status"],
        "origin": "public_business",
        "source_family": rules["source_family"],
        "source_family_key": "public_developer_channel_page" if campaign_id == "aquila-launch-partners" else "public_business_website",
        "notes": f"{notes} [{route_note}]" if notes else route_note,
        "score_components": components,
        "score_basis": score_basis,
        "gates": {
            "public_business_page": "pass",
            "reachability": "pass" if (facts.get("has_form") or facts.get("public_email")) else "unknown",
            "source_terms": "unknown",
            "manual_qualification": "unknown",
        },
    }
    if campaign_id == "aquila-launch-partners":
        common["route_type"] = infer_route_type(campaign_id, facts)
        common["public_contact"] = facts.get("public_email") or ("public submission/contact form" if facts.get("has_form") else "public site; route needs verification")
    else:
        common["public_email"] = facts.get("public_email") or ("contact form" if facts.get("has_form") else "contact route needs verification")
        common["contact_url"] = facts.get("url") or facts.get("source_url")
        common["organization_type"] = rules["organization_type"]
    return common


def apply_candidates_to_campaign(campaign: dict, campaign_id: str, accepted: list[dict], queries: list[dict], receipt_rel: str) -> list[dict]:
    """Append deduped accepted leads with new IDs. Mutates campaign and returns added leads."""
    existing_ids = [l.get("lead_id", "") for l in campaign.get("leads", [])]
    existing_domains = {normalize_domain(l.get("url", "")) for l in campaign.get("leads", [])}
    added: list[dict] = []
    for cand in accepted:
        dom = normalize_domain(cand.get("facts", {}).get("url") or cand.get("url") or "")
        if not dom or dom in existing_domains:
            continue
        lid = next_lead_id(campaign_id, existing_ids)
        lead = candidate_to_lead(
            campaign_id, cand["facts"], lid, cand["date"], cand["score"], cand["components"], cand.get("snippet", "")
        )
        campaign.setdefault("leads", []).append(lead)
        existing_ids.append(lid)
        existing_domains.add(dom)
        added.append(lead)
    for q in queries:
        campaign.setdefault("source_log", []).append({
            "tool": "web-search research answer",
            "level": "L0",
            "date": q["date"],
            "query": q["query"],
            "result": q.get("result_summary", ""),
            "discovery_receipt": receipt_rel,
        })
    return added


def _search(query: str) -> dict:
    out = subprocess.run(
        ["web-search", "research", "answer", query, "--effort", "l0", "--json"],
        capture_output=True, text=True, timeout=90, check=False,
    )
    if not out.stdout.strip():
        return {"status": "failed", "error": (out.stderr or "empty output")[:300], "results": []}
    try:
        return json.loads(out.stdout)
    except json.JSONDecodeError:
        return {"status": "failed", "error": "invalid json from web-search", "results": []}


def load_query_config(path: Path | None = None) -> dict:
    path = path or QUERIES_PATH
    return json.loads(path.read_text())


def discover(
    campaign_id: str,
    *,
    campaign_path: Path,
    queries: list[str] | None = None,
    excluded_hosts: set[str] | None = None,
    max_per_query: int = 6,
    min_score: int = 60,
    apply: bool = False,
    out_root: Path | None = None,
    date: str | None = None,
    search_fn=None,
    fetch_fn=None,
    extra_source_log: bool = True,
) -> dict:
    if campaign_id not in CAMPAIGN_RULES:
        raise ValueError(f"campaign {campaign_id} is not enabled for automated discovery (SCRYR requires private-store workflow)")
    date = date or dt.date.today().isoformat()
    config = load_query_config().get("campaigns", {}).get(campaign_id, {})
    queries = queries or config.get("queries") or []
    excluded = set(excluded_hosts or set())
    excluded |= set(config.get("excluded_hosts") or [])
    excluded |= CAMPAIGN_RULES[campaign_id]["excluded_hosts"]
    search_fn = search_fn or _search
    fetch_fn = fetch_fn or fetch_public_page
    campaign = json.loads(campaign_path.read_text())
    existing_domains = {normalize_domain(l.get("url", "")) for l in campaign.get("leads", [])}
    accepted: list[dict] = []
    rejected: list[dict] = []
    query_log: list[dict] = []
    seen_domains: set[str] = set()
    for query in queries:
        result = search_fn(query)
        rows = parse_search_output(result)[: max_per_query * 3]
        kept = 0
        for row in rows:
            url = row["url"]
            dom = normalize_domain(url)
            if is_excluded_url(url, excluded):
                rejected.append({"url": url, "reason": "excluded_host"})
                continue
            if not dom or dom in existing_domains or dom in seen_domains:
                rejected.append({"url": url, "reason": "duplicate_domain"})
                continue
            facts = fetch_fn(url)
            if facts.get("status") != 200 or not facts.get("title"):
                rejected.append({"url": url, "reason": "page_unreachable_or_untitled", "status": facts.get("status"), "error": facts.get("error", "")})
                continue
            pretext = " ".join([facts.get("title", ""), facts.get("description", ""), facts.get("url", "")])
            if _matches_any(CAMPAIGN_RULES[campaign_id].get("exclude_patterns", []), pretext):
                rejected.append({"url": url, "domain": dom, "reason": "excluded_pattern", "title": facts.get("title", "")})
                continue
            score, components = score_candidate(campaign_id, facts)
            if score < min_score:
                rejected.append({"url": url, "domain": dom, "reason": "below_min_score", "score": score})
                continue
            if facts.get("domain", dom) in existing_domains or facts.get("domain", dom) in seen_domains:
                rejected.append({"url": url, "reason": "duplicate_domain"})
                continue
            seen_domains.add(facts.get("domain") or dom)
            accepted.append({"facts": facts, "score": score, "components": components, "date": date, "snippet": row.get("snippet", "")})
            kept += 1
            if kept >= max_per_query:
                break
        query_log.append({
            "query": query, "date": date,
            "result_summary": f"{len(rows)} rows parsed; {kept} accepted candidates",
        })
    receipt_dir = out_root or DISCOVERY_DIR
    receipt_dir.mkdir(parents=True, exist_ok=True)
    stamp = dt.datetime.now(dt.timezone.utc).strftime("%H%M%S")
    receipt_path = receipt_dir / f"{campaign_id}-{date}-{stamp}.json"
    receipt_rel = str(receipt_path.relative_to(SCENARIO.parent)) if receipt_path.is_relative_to(SCENARIO.parent) else str(receipt_path)
    added: list[dict] = []
    if apply:
        added = apply_candidates_to_campaign(campaign, campaign_id, accepted, query_log, receipt_rel)
        if added:
            campaign_path.write_text(json.dumps(campaign, indent=2, ensure_ascii=False) + "\n")
    receipt = {
        "schema": "vrooli.outreach.discovery-receipt/v1",
        "campaign": campaign_id,
        "date": date,
        "tool": "web-search research answer L0 + direct public-page retrieval",
        "queries": query_log,
        "accepted": [
            {
                "url": c["facts"].get("url"), "source_url": c["facts"].get("source_url"),
                "domain": c["facts"].get("domain"), "title": c["facts"].get("title"),
                "score": c["score"], "components": c["components"],
                "public_email_present": bool(c["facts"].get("public_email")),
                "has_form": bool(c["facts"].get("has_form")),
                "status": c["facts"].get("status"),
            }
            for c in accepted
        ],
        "rejected": rejected,
        "applied": bool(apply),
        "added_lead_ids": [l["lead_id"] for l in added],
        "external_effects": "none",
        "note": "Discovery only. No contact, send, provider draft or post. Candidates remain prepared and unqualified until manual/public gates and operator approval.",
    }
    receipt_path.write_text(json.dumps(receipt, indent=2, ensure_ascii=False) + "\n")
    return {"receipt_path": str(receipt_path), "accepted": len(accepted), "added": added, "receipt": receipt}
