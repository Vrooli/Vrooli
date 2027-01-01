#!/usr/bin/env python3
"""Validate a loopback storefront release manifest against the rendered site."""
import argparse
from hashlib import sha256
from html.parser import HTMLParser
import ipaddress
import json
from pathlib import Path
import re
import ssl
from urllib.error import URLError
from urllib.parse import urljoin, urlsplit
from urllib.request import HTTPRedirectHandler, HTTPSHandler, ProxyHandler, Request, build_opener
from urllib.robotparser import RobotFileParser
from xml.etree import ElementTree


MAX_BODY = 4 << 20


class Page(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.ids = set()
        self.links = []
        self.base = None
        self.canonicals = []
        self.noindex = False
        self.global_noindex = False
        self.has_viewport = False
        self.has_description = False
        self.title = ""
        self.in_title = False

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if values.get("id"):
            self.ids.add(values["id"])
        if tag == "base" and "href" in values and self.base is None:
            self.base = (values["href"] or "").strip()
        if tag == "a" and values.get("href"):
            self.links.append(values["href"])
        if tag == "link" and "canonical" in (values.get("rel") or "").lower().split():
            self.canonicals.append(values.get("href"))
        if tag == "title":
            self.in_title = True
        if tag == "meta":
            name = (values.get("name") or "").lower().strip()
            content = (values.get("content") or "").strip()
            if name in ("robots", "googlebot", "bingbot") and noindex(content):
                self.noindex = True
                self.global_noindex |= name == "robots"
            if name == "viewport":
                self.has_viewport |= bool(content)
            if name == "description":
                self.has_description |= bool(content)

    def handle_endtag(self, tag):
        if tag == "title":
            self.in_title = False

    def handle_data(self, data):
        if self.in_title:
            self.title += data


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def noindex(value):
    return re.search(r"(?:^|[,\s:])(?:noindex|none)(?=$|[,\s])", value, flags=re.I) is not None


def has_global_header_noindex(headers):
    return any(
        any(token.strip().lower() in {"noindex", "none"} for token in value.split(":", 1)[0].split(","))
        for value in headers.get_all("X-Robots-Tag", [])
    )

class Reader:
    def __init__(self, origin, certificate):
        parts = urlsplit(origin)
        try:
            loopback = bool(parts.hostname) and ipaddress.ip_address(parts.hostname).is_loopback
        except ValueError:
            loopback = False
        if (parts.scheme not in {"http", "https"} or not loopback or parts.path
                or parts.query or parts.fragment or parts.username or parts.password):
            raise ValueError("supply an HTTP(S) origin with a literal loopback address")
        self.origin = origin
        self.opener = build_opener(
            ProxyHandler({}), NoRedirect(), HTTPSHandler(context=ssl.create_default_context(cafile=certificate))
        )

    def get(self, path):
        parts = urlsplit(path)
        if not path.startswith("/") or path.startswith("//") or parts.netloc or parts.scheme:
            raise ValueError(f"expected an origin-relative route: {path}")
        with self.opener.open(Request(self.origin + path), timeout=8) as response:
            content = response.read(MAX_BODY + 1)
            if len(content) > MAX_BODY:
                raise ValueError("body exceeded the 4 MiB limit")
            return response.status, response.headers, content


def check_route(client, entry, profile, robots, sitemap):
    path = entry["path"]
    record = {"path": path, "failures": [], "actions": []}

    def fail(code):
        record["failures"].append(code)

    try:
        status, headers, body = client.get(path)
    except (URLError, OSError, ValueError) as error:
        record["error"] = str(error)
        fail("route_unavailable")
        return record
    record["body_sha256"] = sha256(body).hexdigest()
    record["status"] = status
    if status != 200 or headers.get_content_type() != "text/html":
        fail("route_not_successful_html")
        return record
    text = body.decode(headers.get_content_charset() or "utf-8", errors="replace")
    page = Page()
    page.feed(text)
    record["title"] = page.title.strip()
    if not record["title"]:
        fail("missing_title")
    if not page.has_description:
        fail("missing_description")
    if not page.has_viewport:
        fail("missing_viewport")
    if profile == "preview":
        if not (page.global_noindex or has_global_header_noindex(headers)):
            fail("preview_noindex_missing")
    else:
        expected = client.origin + path
        if urlsplit(client.origin).scheme != "https":
            fail("https_required")
        if page.noindex or any(noindex(value) for value in headers.get_all("X-Robots-Tag", [])):
            fail("public_noindex")
        if page.canonicals != [expected]:
            fail("canonical_mismatch")
        if robots is None or not robots.can_fetch("Googlebot", expected):
            fail("robots_excluded")
        if expected not in sitemap:
            fail("sitemap_route_missing")

    try:
        base = urljoin(client.origin + path, page.base or "")
        links = {urljoin(base, value.strip()) for value in page.links}
    except ValueError:
        fail("invalid_action_url")
        return record
    for prefix in entry.get("forbidden_action_paths", []):
        if any(urlsplit(link).path == prefix for link in links):
            fail("forbidden_action_present")
    for value in entry.get("required_actions", []):
        destination = client.origin + value
        if destination not in links:
            fail("required_action_link_missing")
            record["actions"].append({"target": value, "status": "missing"})
            continue
        parts = urlsplit(value)
        if parts.path == path and not parts.query:
            if parts.fragment and parts.fragment not in page.ids:
                fail("broken_action_target")
                record["actions"].append({"target": value, "status": "broken"})
                continue
        else:
            try:
                target = parts.path + (f"?{parts.query}" if parts.query else "")
                action_status, action_headers, action_body = client.get(target)
                if action_status != 200 or action_headers.get_content_type() != "text/html":
                    raise ValueError("action did not return successful HTML")
                if parts.fragment:
                    action_page = Page()
                    action_page.feed(action_body.decode("utf-8", errors="replace"))
                    if parts.fragment not in action_page.ids:
                        raise ValueError("action fragment is absent")
            except (URLError, OSError, ValueError) as error:
                fail("broken_action_target")
                record["actions"].append({"target": value, "status": "broken", "error": str(error)})
                continue
        record["actions"].append({"target": value, "status": "observed"})
    return record


def check_site(client, config, profile):
    robots = None
    sitemap = set()
    failures = []
    paths = [entry["path"] for entry in config["routes"]]
    if len(paths) != len(set(paths)):
        raise ValueError("manifest must contain unique route paths")
    if profile == "public":
        try:
            status, _, body = client.get("/robots.txt")
            if status != 200:
                raise ValueError("robots.txt did not return HTTP 200")
            robots = RobotFileParser()
            robots.parse(body.decode("utf-8").splitlines())
        except (URLError, OSError, ValueError):
            failures.append("robots_unavailable")
        try:
            status, _, body = client.get("/sitemap.xml")
            root = ElementTree.fromstring(body)
            if status != 200 or root.tag.rsplit("}", 1)[-1] != "urlset":
                raise ValueError("sitemap must use a flat urlset")
            locations = [node.text.strip() for url in root for node in url
                         if node.tag.rsplit("}", 1)[-1] == "loc" and node.text]
            sitemap = set(locations)
            if len(locations) != len(sitemap):
                failures.append("duplicate_sitemap_locations")
            if sitemap - {client.origin + path for path in paths}:
                failures.append("unexpected_sitemap_locations")
        except (URLError, OSError, ValueError, ElementTree.ParseError):
            failures.append("sitemap_unavailable")
    return failures, [check_route(client, entry, profile, robots, sitemap) for entry in config["routes"]]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", type=Path, required=True)
    parser.add_argument("--profile", choices=("preview", "public"), required=True)
    parser.add_argument("--origin", required=True)
    parser.add_argument("--certificate", help="trusted CA file for this loopback rehearsal only")
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    raw = args.manifest.read_bytes()
    config = json.loads(raw)
    if config.get("schema_version") != 1:
        parser.error("release manifest schema_version must be 1")
    client = Reader(args.origin, args.certificate)
    failures, routes = check_site(client, config, args.profile)
    outcome = "fail" if failures or any(route["failures"] for route in routes) else "pass"
    receipt = {"schema_version": 1, "profile": args.profile, "origin": args.origin,
               "manifest_sha256": sha256(raw).hexdigest(), "outcome": outcome,
               "site_failures": failures, "routes": routes}
    with args.output.open("x") as output:
        json.dump(receipt, output, indent=2)
        output.write("\n")
    print(f"{outcome}: {args.output}")
    return int(outcome == "fail")


if __name__ == "__main__":
    raise SystemExit(main())
