#!/usr/bin/env python3
"""Check a storefront's public crawler endpoints and server-rendered canonicals."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
from html.parser import HTMLParser
import json
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener
from xml.etree import ElementTree

REQUIRED_ROUTES = ("/", "/apps/aquila", "/apps/vega", "/contact", "/privacy", "/terms")
SITEMAP_TAG = "{http://www.sitemaps.org/schemas/sitemap/0.9}"


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class DocumentHead(HTMLParser):
    def __init__(self):
        super().__init__()
        self.in_head = False
        self.canonicals = []
        self.robots = []

    def handle_starttag(self, tag, attrs):
        self.in_head = self.in_head or tag == "head"
        if not self.in_head:
            return
        fields = dict(attrs)
        if tag == "link" and "canonical" in (fields.get("rel") or "").lower().split():
            self.canonicals.append(fields.get("href"))
        if tag == "meta" and (fields.get("name") or "").lower() in {"robots", "googlebot"}:
            self.robots.append(fields.get("content") or "")

    def handle_endtag(self, tag):
        if tag == "head":
            self.in_head = False


def fetch(url):
    request = Request(url, headers={"User-Agent": "Vrooli-Search-Release-Check/1"})
    with build_opener(NoRedirect()).open(request, timeout=10) as response:
        body = response.read(2_000_001)
        if response.status != 200 or len(body) > 2_000_000:
            raise ValueError(f"unexpected response status or body size ({response.status})")
        return body.decode("utf-8"), response.headers


def audit(origin):
    expected_sitemap = origin + "/sitemap.xml"
    required_urls = [origin + path for path in REQUIRED_ROUTES]
    report = {"origin": origin, "checked_at": datetime.now(timezone.utc).isoformat(),
              "robots_sitemaps": [], "sitemap_locations": [], "pages": [], "errors": []}
    errors = report["errors"]

    try:
        robots, _ = fetch(origin + "/robots.txt")
        for line in robots.splitlines():
            key, separator, value = line.partition("#")[0].partition(":")
            if separator and key.strip().lower() == "sitemap":
                report["robots_sitemaps"].append(value.strip())
        if expected_sitemap not in report["robots_sitemaps"]:
            errors.append("robots.txt does not advertise the expected sitemap")
        if any(urlsplit(url).netloc != urlsplit(origin).netloc for url in report["robots_sitemaps"]):
            errors.append("robots.txt advertises a sitemap on a different host")
    except (OSError, ValueError) as error:
        errors.append(f"robots.txt: {error}")

    try:
        sitemap, _ = fetch(expected_sitemap)
        tree = ElementTree.fromstring(sitemap)
        if tree.tag != SITEMAP_TAG + "urlset":
            raise ValueError("expected a sitemap urlset")
        report["sitemap_locations"] = [entry.text or "" for entry in tree.findall(
            f"{SITEMAP_TAG}url/{SITEMAP_TAG}loc"
        )]
    except (OSError, ValueError, ElementTree.ParseError) as error:
        errors.append(f"sitemap.xml: {error}")

    locations = report["sitemap_locations"]
    if missing := sorted(set(required_urls) - set(locations)):
        errors.append("required routes missing from sitemap: " + ", ".join(missing))
    if len(locations) != len(set(locations)):
        errors.append("sitemap contains duplicate locations")

    canonical_pages = set(required_urls)
    for location in locations:
        parts = urlsplit(location)
        if (f"{parts.scheme}://{parts.netloc}" != origin or parts.query or parts.fragment
                or not parts.path.startswith("/") or parts.path.startswith("//")):
            errors.append(f"sitemap location is outside the canonical origin or route space: {location}")
        else:
            canonical_pages.add(location)

    def check_page(url):
        result = {"url": url, "canonicals": [], "robots": [], "errors": []}
        try:
            html, headers = fetch(url)
            if headers.get_content_type() != "text/html":
                raise ValueError("expected HTML")
            head = DocumentHead()
            head.feed(html)
            result["canonicals"] = head.canonicals
            result["robots"] = head.robots + headers.get_all("X-Robots-Tag", [])
            if head.canonicals != [url]:
                result["errors"].append("expected one self-referencing canonical in the HTML head")
            if any(token.lower() in {"noindex", "none"} for value in result["robots"]
                   for token in value.replace(",", " ").replace(":", " ").split()):
                result["errors"].append("page has a noindex directive")
        except (OSError, ValueError) as error:
            result["errors"].append(str(error))
        return result

    with ThreadPoolExecutor(max_workers=4) as pool:
        report["pages"] = list(pool.map(check_page, sorted(canonical_pages)))
    errors.extend(f"{page['url']}: {error}" for page in report["pages"] for error in page["errors"])
    report["passed"] = not errors
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("origin", help="canonical origin, for example https://vrooli.com")
    origin = parser.parse_args().origin.rstrip("/")
    parts = urlsplit(origin)
    if parts.scheme not in {"http", "https"} or not parts.hostname or parts.username is not None or any(
        (parts.path, parts.query, parts.fragment)
    ):
        parser.error("provide an HTTP(S) origin with no credentials, path, query, or fragment")
    report = audit(origin)
    print(json.dumps(report, indent=2))
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
