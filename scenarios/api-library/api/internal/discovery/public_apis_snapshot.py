"""Project Public APIs README tables into attributed, non-executable facts."""

import hashlib
import html
import json
import re
import sys
import unicodedata
from pathlib import Path
from urllib.parse import urlsplit, urlunsplit
from snapshot_manifest import record_snapshot


def clean(value, limit):
    value = html.unescape(re.sub(r"<[^>]*>", " ", value))
    value = re.sub(r"\[([^\]]+)\]\([^)]*\)", r"\1", value)
    value = value.replace("`", "")
    value = "".join(ch for ch in value if unicodedata.category(ch) not in {"Cc", "Cf", "Cs"})
    return " ".join(value.split())[:limit]


def cells(line):
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|"):
        line = line[:-1]
    return [cell.strip() for cell in line.split("|")]


def linked_api(cell):
    match = re.match(r"^\[([^\]]+)\]\((https?://.+)\)$", cell.strip())
    if not match:
        return "", ""
    name = clean(match.group(1), 128)
    candidate = match.group(2).strip()
    try:
        parsed = urlsplit(candidate)
        if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.password:
            return name, ""
        if any(ch.isspace() for ch in parsed.netloc):
            return name, ""
        url = urlunsplit(("https", parsed.netloc, parsed.path or "/", "", ""))
    except ValueError:
        return name, ""
    return name, url


def parse_readme(raw):
    text = raw.decode("utf-8")
    category = ""
    in_table = False
    rows = []
    seen = set()
    for number, line in enumerate(text.splitlines(), start=1):
        stripped = line.strip()
        if stripped.startswith("### "):
            category = clean(stripped[4:], 128)
        values = cells(stripped) if "|" in stripped else []
        if len(values) == 5 and [part.lower() for part in values] == ["api", "description", "auth", "https", "cors"]:
            in_table = True
            continue
        if not in_table:
            continue
        if not stripped.startswith("|"):
            in_table = False
            continue
        if len(values) != 5 or all(re.fullmatch(r"[-: ]+", part or " ") for part in values):
            continue
        name, url = linked_api(values[0])
        if not name:
            continue
        key = (name.casefold(), url.casefold(), category.casefold())
        if key in seen:
            continue
        seen.add(key)
        auth = clean(values[2], 64) or "Unknown"
        https = clean(values[3], 32) or "Unknown"
        cors = clean(values[4], 32) or "Unknown"
        rows.append({
            "id": key_id(name, url, category),
            "name": name,
            "description": clean(values[1], 512),
            "url": url,
            "category": category,
            "auth": auth,
            "https": https,
            "cors": cors,
            "record": f"README.md#L{number}",
        })
    if not rows:
        raise ValueError("no API tables found")
    return rows


def key_id(name, url, category):
    slug = re.sub(r"[^a-z0-9]+", "-", unicodedata.normalize("NFKD", name).encode("ascii", "ignore").decode().lower()).strip("-")[:72] or "api"
    digest = hashlib.sha256((name.casefold() + "\0" + url.casefold() + "\0" + category.casefold()).encode()).hexdigest()[:12]
    return slug + "-" + digest


def main():
    revision, source = sys.argv[1:]
    if not re.fullmatch(r"[a-f0-9]{40}", revision):
        raise ValueError("expected full Git revision")
    raw = Path(source).read_bytes()
    rows = parse_readme(raw)
    snapshot = {
        "revision": revision,
        "sha256": hashlib.sha256(raw).hexdigest(),
        "entries": len(rows),
        "providers": rows,
    }
    target = Path(__file__).with_name("public_apis.json")
    target.write_text(json.dumps(snapshot, ensure_ascii=False, indent=2) + "\n")
    record_snapshot(target)
    print(f"wrote {len(rows)} Public APIs listings from {revision} to {target}")


if __name__ == "__main__":
    main()
