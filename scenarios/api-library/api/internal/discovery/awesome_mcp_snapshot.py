"""Project the Server Implementations section from a pinned awesome-MCP revision."""
import hashlib
import html
import json
import re
import sys
import unicodedata
from pathlib import Path
from urllib.parse import urlsplit
from snapshot_manifest import record_snapshot


def clean(value, limit):
    value = re.sub(r"<[^>]*>", " ", value)
    value = re.sub(r"!?\[([^\]]+)\]\([^)]*\)", r"\1", value)
    value = html.unescape(value.replace("`", ""))
    value = "".join(ch for ch in value if unicodedata.category(ch) not in {"Cc", "Cf", "Cs"})
    return " ".join(value.split())[:limit]


def slug(value):
    value = unicodedata.normalize("NFKD", value).encode("ascii", "ignore").decode().lower()
    return re.sub(r"[^a-z0-9]+", "-", value).strip("-")[:72] or "server"


def parse_readme(raw):
    text = raw.decode("utf-8")
    in_servers = False
    category = ""
    rows = []
    seen = set()
    for number, line in enumerate(text.splitlines(), start=1):
        if line.startswith("## "):
            heading = clean(line[3:], 128).casefold()
            if heading == "server implementations":
                in_servers = True
                continue
            if in_servers:
                break
        if not in_servers:
            continue
        heading = re.match(r"^###\s+.*?</a>\s*(.*?)\s*$", line)
        if heading:
            category = clean(heading.group(1), 128)
            continue
        match = re.match(r"^- \[([^\]]+)\]\((https://github\.com/[^)]+)\)(.*)$", line)
        if not match:
            continue
        name = clean(match.group(1), 160)
        candidate = match.group(2).strip()
        parsed = urlsplit(candidate)
        path = [part for part in parsed.path.split("/") if part]
        if parsed.scheme != "https" or parsed.hostname != "github.com" or len(path) < 2 or parsed.username or parsed.password:
            continue
        repo_url = f"https://github.com/{path[0]}/{path[1]}"
        suffix = match.group(3)
        description_match = re.search(r"\s-\s+(.+)$", suffix)
        description = clean(description_match.group(1), 512) if description_match else ""
        key = repo_url.casefold()
        if not name or key in seen:
            continue
        seen.add(key)
        digest = hashlib.sha256(key.encode()).hexdigest()[:12]
        rows.append({"id": f"{slug(name)}-{digest}", "name": name, "description": description,
                     "url": repo_url, "category": category, "record": f"README.md#L{number}"})
    if not rows:
        raise ValueError("no GitHub server listings found in Server Implementations")
    return rows


def main():
    revision, source = sys.argv[1:]
    if not re.fullmatch(r"[a-f0-9]{40}", revision):
        raise ValueError("expected full Git revision")
    raw = Path(source).read_bytes()
    rows = parse_readme(raw)
    snapshot = {"revision": revision, "sha256": hashlib.sha256(raw).hexdigest(),
                "entries": len(rows), "providers": rows}
    target = Path(__file__).with_name("awesome_mcp.json")
    target.write_text(json.dumps(snapshot, ensure_ascii=False, indent=2) + "\n")
    record_snapshot(target)
    print(f"wrote {len(rows)} MCP repository listings from {revision} to {target}")


if __name__ == "__main__":
    main()
