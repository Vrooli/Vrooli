"""Check Web Console's serving identity, public launch module and API without credentials."""
import hashlib
from html.parser import HTMLParser
import json
import os
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

LIMIT = 8 * 1024 * 1024


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Entry(HTMLParser):
    def __init__(self):
        super().__init__()
        self.asset = None
        self.root = False

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if tag == "div" and values.get("id") == "root":
            self.root = True
        if tag == "script" and values.get("type") == "module":
            src = values.get("src") or ""
            if re.fullmatch(r"\.?/assets/[a-zA-Z0-9_-]+\.js", src):
                self.asset = src.removeprefix(".")


def get(url):
    request = Request(url, headers={"User-Agent": "test-genie-web-console/1"})
    with build_opener(NoRedirect).open(request, timeout=15) as response:
        return response.status, response.headers, response.read(LIMIT + 1)


def verify(env, fetch=get):
    evidence = {"suite": "web-console/target-journey-verification", "status": "failed", "checks": []}
    origin = env.get("TG_HTTPS_ORIGIN", "")
    deployment = env.get("TG_DEPLOYMENT_ID", "")
    target = env.get("TG_TARGET_KEY", "")
    release = env.get("TG_EXPECTED_S2C_RELEASE_DIGEST", "")
    bundle = env.get("TG_EXPECTED_DEPLOYED_BUNDLE_SHA256", "")

    def read(path):
        status, headers, body = fetch(origin + path)
        if status != 200 or not 0 < len(body) <= LIMIT:
            raise ValueError(f"unavailable or oversized response for {path}")
        evidence["checks"].append({"path": path, "sha256": hashlib.sha256(body).hexdigest()})
        return headers, body

    try:
        url = urlsplit(origin)
        if (url.scheme != "https" or not url.hostname or url.username is not None or
                url.password is not None or url.path or url.query or url.fragment or
                not target.strip() or not deployment.strip() or
                not all(re.fullmatch("[0-9a-f]{64}", d) for d in (release, bundle))):
            raise ValueError("incomplete or unsafe target binding")
        headers, body = read("/.well-known/vrooli/release")
        identity = json.loads(body)
        if (not isinstance(identity, dict) or identity.get("deployment_id") != deployment or
                str(identity.get("release_digest", "")).removeprefix("sha256:") != release or
                str(identity.get("bundle_sha256", "")).removeprefix("sha256:") != bundle or
                not identity.get("operation_id") or "no-store" not in headers.get("Cache-Control", "").lower()):
            raise ValueError("served release differs from the admitted deployment")
        evidence.update({"deployment": deployment, "target": target, "release": release, "bundle": bundle})
        _, body = read("/")
        entry = Entry()
        entry.feed(body.decode("utf-8"))
        if not entry.root or not entry.asset or b"wc-launch" not in body:
            raise ValueError("Web Console launch screen or entry module missing")
        headers, body = read(entry.asset)
        if "javascript" not in headers.get("Content-Type", "").lower() or body.lstrip().startswith(b"<"):
            raise ValueError("entry module is not executable JavaScript")
        _, body = read("/api/v1/health")
        health = json.loads(body)
        if not isinstance(health, dict) or health.get("status") not in ("healthy", "ok"):
            raise ValueError("Web Console API is not healthy")
        evidence["status"] = "passed"
    except (TimeoutError, OSError, ValueError) as error:
        evidence["error"] = str(error)
    return evidence


if __name__ == "__main__":
    directory = Path(sys.argv[1])
    directory.mkdir(parents=True, exist_ok=True)
    result = verify(os.environ)
    (directory / "target-journeys.json").write_text(json.dumps(result, indent=2) + "\n")
    sys.exit(0 if result["status"] == "passed" else 1)
