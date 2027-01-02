"""Read-only Video Studio library batch planner. Run from the checkout."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[4]
VIDEO = ROOT / "templates/video"
TESTS = {
    "style": "Stage one reveal twice. Vary depth or lighting. Preserve the style's edge, type, camera and sound rules. Check a grayscale frame and the move at full speed.",
    "caption": "Play identical speech over a busy moving shot. Vary one timing or placement choice. Check word sync, collision, contrast and both phone crops.",
    "kit": "Record a setup and consequence in the actual game client. Compare two camera paths. Save world, inputs, take IDs and clean picture.",
    "format": "Give the viewer the promised payoff. Change one structural beat and check whether the opening still forecasts the ending.",
    "skill": "Apply the named skill to a frozen source. Compare against the same task without it. Show the output difference and retain the invocation and cost.",
    "study": "Replay the cited cut and isolate one disputed choice. Match runtime and inputs. Compare the same moment before and after.",
}
ACTIONS = ("resolve", "revise", "create", "review", "reference")


def studio(*args):
    return json.loads(subprocess.check_output(["video-studio", *args, "--json"], timeout=90))


def works():
    offset = 0
    while True:
        page = studio("list", "--purpose", "showcase", "--scope", "project",
                      "--limit", "100", "--offset", str(offset))
        for row in page["items"]:
            # The list projection omits some review and manifest details.
            work = studio("show", row["id"])
            if work["scope"] == "project" and work["purpose"] == "showcase":
                yield work
        offset += len(page["items"])
        if offset >= page["total"]:
            return
        if not page["items"]:
            raise ValueError("Incomplete showcase list")


def resource(kind, key, name, path, record):
    digest = hashlib.sha256(json.dumps(record, sort_keys=True).encode()).hexdigest()
    return dict(kind=kind, id=key, name=name, source=str(path.relative_to(ROOT)),
                revision=digest, tag=f"library:{kind}:{key}", test=TESTS[kind])


def catalog():
    for kind, filename, field in (("style", "styles/catalog.json", "styles"),
                                  ("caption", "craft/text/kits.json", "kits")):
        path = VIDEO / filename
        for row in json.loads(path.read_text())[field]:
            yield resource(kind, row["id"], row.get("name", row["id"]), path, row)
    for kind, folder, key in (("format", "formats", "id"), ("skill", "capabilities", "skill")):
        for path in sorted((VIDEO / folder).glob("*.json")):
            row = json.loads(path.read_text())
            yield resource(kind, row[key], row["name"], path, row)
    for game in ("minecraft", "roblox"):
        path = Path(__file__).parent / f"../video-studio-{game}/SKILL.md"
        yield resource("kit", game, game.title(), path.resolve(), path.read_text())
    path = Path(__file__).with_name("captions.json")
    for key, row in json.loads(path.read_text()).items():
        yield resource("caption", key.lower(), key, path, row)


def matches(item, work):
    tags = work.get("tags") or []
    kind, key = item["kind"], item["id"]
    if kind == "study":
        return key == work["id"]
    if item["tag"] in tags:
        return True
    # Existing exercises predate library tags. Never promote a secondary
    # property of a new exercise into evidence for a different resource.
    if any(t.startswith("library:") for t in tags):
        return False
    if kind == "style":
        return "style:" + key in tags
    return kind == "format" and work.get("format_key") == key


def example(work, version):
    review = max((r for r in version.get("reviews") or [] if r["reviewer"] == "operator"),
                 key=lambda r: (r.get("reviewed_at", ""), r.get("created_at", "")), default=None)
    return dict(work_id=work["id"], version_id=version["id"], review=review,
                **{k: version.get(k) for k in ("sha256", "manifest_path", "models", "owner", "created_at")})


def action(cuts, findings):
    if findings:
        return "resolve"
    if not cuts:
        return "create"
    review = cuts[0]["review"]
    if not review:
        return "review"
    if ((review.get("rating") or 0) >= .95 * (review.get("scale") or 10)
            and review.get("decision") in ("approved", "approve", "publishable", "publish_as_is")
            and cuts[0]["sha256"]):
        return "reference"
    return "revise"


def plan(resources, records, findings, preferences=(), targets=()):
    records = [w for w in records if w["purpose"] == "showcase" and w["scope"] == "project"]
    studies = [dict(kind="study", id=w["id"], name=w["title"], test=TESTS["study"],
                    source="video-studio show " + w["id"]) for w in records]
    for item in [*resources, *studies]:
        linked = [w for w in records if matches(item, w)]
        cuts = sorted((example(w, v) for w in linked for v in w.get("versions") or []),
                      key=lambda c: c["created_at"] or "", reverse=True)
        ids = {c["version_id"] for c in cuts}
        entity = item["kind"] + ":" + item["id"]
        entities = {entity, "library:" + entity}
        if item["kind"] == "style":
            entities.add("code_style:" + item["id"])
        open_rows = [f for f in findings
                     if f.get("status") not in ("fixed", "verified", "duplicate", "accepted", "wontfix")
                     and (f.get("version_id") in ids or (f.get("root_cause") or {}).get("shared_entity") in entities)]
        # A poster or caption preference informs the next trial. It cannot approve a film.
        kind = "Studies" if item["kind"] == "study" else item["kind"].title() + "s"
        votes = [v for v in preferences if v.get("kind") == kind and
                 (v.get("clip") in ids if kind == "Studies" else v.get("name") == item["name"])]
        keys = ids if kind == "Studies" else {item["id"] if kind == "Skills" else item["name"]}
        links = {kind + "/" + key for key in keys}
        references = [t for t in targets if links.intersection(t["items"])]
        yield dict(item, targets=references, examples=cuts, library_preferences=votes, findings=open_rows, action=action(cuts, open_rows),
                   work_ids=[w["id"] for w in linked])


def select(rows, kind, key, requested, count):
    queues = {k: [] for k in TESTS}
    for row in rows:
        if kind and kind != row["kind"]:
            continue
        if key and key.casefold() not in (row["id"].casefold(), row["name"].casefold()):
            if kind != "study" or not any(c["version_id"] == key for c in row["examples"]):
                continue
            selected = sorted(row["examples"], key=lambda c: c["version_id"] != key)
            row = dict(row, requested_version_id=key, examples=selected,
                       targets=[t for t in row["targets"] if "Studies/" + key in t["items"]],
                       library_preferences=[v for v in row["library_preferences"] if v.get("clip") == key],
                       action=action(selected, row["findings"]))
        if requested and requested != row["action"]:
            continue
        queues[row["kind"]].append(row)
    for queue in queues.values():
        queue.sort(key=lambda r: (ACTIONS.index(r["action"]), len(r["examples"]), r["id"]))
    items = []
    seen = set()
    batch = []
    while any(queues.values()):
        for queue in sorted(queues.values(), key=lambda q: ACTIONS.index(q[0]["action"]) if q else len(ACTIONS)):
            if not queue:
                continue
            row = queue.pop(0)
            items.append(row)
            if len(batch) < count and not seen.intersection(row["work_ids"]):
                batch.append(row)
                seen.update(row["work_ids"])
    return dict(items=items, batch=batch, total=len(items))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kind", choices=TESTS)
    parser.add_argument("--id", help="Resource ID or display name, or study version ID")
    parser.add_argument("--action", choices=ACTIONS)
    parser.add_argument("--count", type=int, default=3)
    args = parser.parse_args()
    if not 1 <= args.count <= 100 or (args.id and not args.kind):
        parser.error("Use count 1–100 and supply --kind with --id")
    rows = plan(catalog(), list(works()), studio("quality", "findings")["findings"],
                studio("library-reviews").values(), studio("library-targets"))
    result = select(rows, args.kind, args.id, args.action, args.count)
    if args.id and result["total"] != 1:
        parser.error("Expected one matching resource. Check ID, kind and action.")
    print(json.dumps(result, indent=2))
