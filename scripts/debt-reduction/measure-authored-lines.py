#!/usr/bin/env python3
"""Compare Git-base and current worktree lines in disjoint ownership paths.

The retained research-home entry point delegates here. Use --repo when the
caller is not already inside the checkout; all owner paths remain relative to
the resolved repository root.
"""
import argparse
import collections
import hashlib
import json
import os
import pathlib
import subprocess

def git(*args):
    return subprocess.check_output(["git", *args])

def classify(path, raw):
    if b"\0" in raw:
        return "binary"
    if path.name in {"go.sum", "pnpm-lock.yaml", "package-lock.json", "yarn.lock"}:
        return "locks"
    if ("platforms", "electron", "bundle") == path.parts[2:5]:
        return "bundle payload"
    evidence_paths = (
        ("coverage", "manual-validations"),
        ("scripts", "scholarly-eval", "evidence"),
    )
    if any(
        any(path.parts[index:index + len(prefix)] == prefix for index in range(len(path.parts) - len(prefix) + 1))
        for prefix in evidence_paths
    ):
        return "evidence"
    if "generated" in path.parts or ".generated." in path.name or b"Code generated" in raw[:1000]:
        return "generated"
    if path.suffix in {".qnt", ".lean", ".tla", ".als"}:
        return "formal"
    if path.suffix in {".md", ".mdx", ".rst"}:
        return "docs"
    if (
        {"test", "tests", "fixtures", "testdata", "__tests__"}.intersection(path.parts)
        or (path.suffix == ".py" and path.name.startswith("test_"))
        or any(marker in path.name for marker in ("_test.", ".test.", ".spec."))
    ):
        return "tests"
    return "implementation"

def electron_receipt(root, template_root):
    """Use the materializer's own allowlist and require exact receipt hashes."""
    receipt_path = root / ".generated-template-receipt.json"
    if not receipt_path.is_file() or (root / ".generated-template-receipt.lock").exists():
        return {}
    receipt = json.loads(receipt_path.read_text())
    if receipt.get("schema") != 1 or not isinstance(receipt.get("files"), dict):
        raise ValueError(f"invalid materializer receipt: {receipt_path}")

    module = root / "scripts" / "materialize-template.mjs"
    script = """
        import { pathToFileURL } from "node:url";
        const { TEMPLATE_FILES, ROOT_TEMPLATE_FILES } = await import(pathToFileURL(process.argv[2]));
        console.log(JSON.stringify(TEMPLATE_FILES.map(name => [
            name, ROOT_TEMPLATE_FILES.has(name) ? name : "src/" + name
        ])));
    """
    allowlist = json.loads(subprocess.check_output([
        "node", "--input-type=module", "-e", script, "--", "measure-only", str(module.resolve()),
    ]))
    return {
        root / destination: (template_root / source, receipt["files"][source])
        for source, destination in allowlist
        if source in receipt["files"]
    }

def baseline_receipt(base, receipt):
    """Classify baseline copies only when the recorded template path and baseline bytes agree."""
    sources = {source for source, _ in receipt.values()}
    if not sources:
        return {}
    entries = git("ls-tree", "-rz", base, "--", *sorted(map(str, sources))).split(b"\0")
    hashes = {path: hashlib.sha256(raw).hexdigest() for path, raw in blobs(entries)}
    return {
        destination: (source, hashes[source])
        for destination, (source, _) in receipt.items()
        if source in hashes
    }


def hash_file(path):
    return hashlib.sha256(path.read_bytes()).hexdigest() if path.is_file() else None

AUTHORED = ("implementation", "tests", "docs", "formal")


def totals(files, owner, depth, receipt=None, copies=None, baseline=False):
    count = collections.Counter()
    groups = collections.defaultdict(collections.Counter)
    for path, raw in files:
        kind = classify(path, raw)
        if receipt and path in receipt:
            source, expected = receipt[path]
            if hashlib.sha256(raw).hexdigest() == expected:
                kind = "materialized copy"
                source_hash = expected if baseline else hash_file(source)
                copies[str(path)] = {
                    "source": str(source),
                    "receipt_sha256": expected,
                    "source_sha256": source_hash,
                    "source_bytes_equal_copy": source_hash == expected,
                }
        amount = 1
        if kind != "binary":
            try:
                amount = len(raw.decode("utf-8").splitlines())
            except UnicodeDecodeError:
                kind = "non-UTF-8"
        if kind == "materialized copy":
            copies[str(path)]["lines"] = amount
        count[kind] += amount
        if depth:
            relative = path.relative_to(owner)
            directory = str(pathlib.Path(*relative.parts[:-1][:depth]))
            groups[directory][kind] += amount
    return dict(sorted(count.items())), groups


def measurement(before, after):
    previous = sum(before.get(key, 0) for key in AUTHORED)
    current = sum(after.get(key, 0) for key in AUTHORED)
    previous_with_copies = previous + before.get("materialized copy", 0)
    current_with_copies = current + after.get("materialized copy", 0)
    previous_text = sum(lines for kind, lines in before.items() if kind not in {"binary", "non-UTF-8"})
    current_text = sum(lines for kind, lines in after.items() if kind not in {"binary", "non-UTF-8"})
    return {
        "all_text_before": previous_text,
        "all_text_after": current_text,
        "all_text_delta": current_text - previous_text,
        "authored_before": previous,
        "authored_after": current,
        "authored_delta": current - previous,
        "authored_reduction_percent": round((previous - current) * 100 / previous, 2) if previous else None,
        "authored_plus_verified_materialized_before": previous_with_copies,
        "authored_plus_verified_materialized_after": current_with_copies,
        "authored_plus_verified_materialized_delta": current_with_copies - previous_with_copies,
        "authored_plus_verified_materialized_reduction_percent": round((previous_with_copies - current_with_copies) * 100 / previous_with_copies, 2) if previous_with_copies else None,
        "evidence_lines_before": before.get("evidence", 0),
        "evidence_lines_after": after.get("evidence", 0),
        "base": dict(sorted(before.items())),
        "worktree": dict(sorted(after.items())),
    }


def sum_counts(counts):
    total = collections.Counter()
    for count in counts:
        total.update(count)
    return total


def snapshot_digest(files):
    """Bind a measurement to the exact relative paths and bytes it counted."""
    digest = hashlib.sha256()
    for path, raw in sorted(files, key=lambda item: item[0].as_posix()):
        name = path.as_posix().encode("utf-8")
        digest.update(len(name).to_bytes(8, "big"))
        digest.update(name)
        digest.update(len(raw).to_bytes(8, "big"))
        digest.update(raw)
    return digest.hexdigest()


def blobs(entries):
    with subprocess.Popen(["git", "cat-file", "--batch"], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as proc:
        for line in entries:
            if not line:
                continue
            metadata, name = line.split(b"\t", 1)
            mode, kind, oid = metadata.split()
            if mode == b"120000" or kind != b"blob":
                continue
            proc.stdin.write(oid + b"\n")
            proc.stdin.flush()
            _, _, length = proc.stdout.readline().split()
            yield pathlib.Path(name.decode()), proc.stdout.read(int(length))
            proc.stdout.read(1)
        proc.stdin.close()

def current(entries):
    for name in set(entries) - {b""}:
        path = pathlib.Path(name.decode())
        if not path.is_symlink() and path.is_file():
            yield path, path.read_bytes()

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true", help="Emit the same counts as structured evidence")
    parser.add_argument("--depth", type=int, default=0, help="Report directory breakdowns to this depth within each owner")
    parser.add_argument("--repo", default=".", help="Repository path (defaults to the current directory; may be a subdirectory of the checkout)")
    parser.add_argument("base", help="Git commit or ref for the baseline")
    parser.add_argument("owners", nargs="+", help="Disjoint repository-relative owner paths")
    args = parser.parse_args()
    if args.depth < 0:
        parser.error("--depth must be nonnegative")
    try:
        repo = pathlib.Path(subprocess.check_output(
            ["git", "rev-parse", "--show-toplevel"], cwd=pathlib.Path(args.repo).expanduser(), text=True
        ).strip())
    except (OSError, subprocess.CalledProcessError) as exc:
        parser.error(f"--repo must point inside a Git checkout: {exc}")
    os.chdir(repo)
    base = git("rev-parse", "--verify", args.base + "^{commit}").decode().strip()
    head = git("rev-parse", "HEAD").decode().strip()
    paths = [pathlib.PurePosixPath(owner) for owner in args.owners]
    if any(path.is_absolute() or ".." in path.parts for path in paths):
        parser.error("owner paths must be repository-relative")
    if any(first == second or first in second.parents or second in first.parents
           for i, first in enumerate(paths) for second in paths[i + 1:]):
        parser.error("owner paths overlap")
    owners = [str(path) for path in paths]
    measurements = {}
    measured_files = []
    electron = pathlib.Path("scenarios/secrets-manager/platforms/electron")
    template = pathlib.Path("scenarios/scenario-to-desktop/templates/vanilla")
    receipt = electron_receipt(electron, template) if any(
        pathlib.Path(owner) == electron
        or pathlib.Path(owner) in electron.parents
        or electron in pathlib.Path(owner).parents
        for owner in owners
    ) else {}
    baseline = baseline_receipt(base, receipt)
    before_copies = {}
    copies = {}
    for owner in owners:
        root = pathlib.Path(owner)
        before, before_groups = totals(blobs(git("ls-tree", "-rz", base, "--", owner).split(b"\0")), root, args.depth, baseline, before_copies, baseline=True)
        checkout_paths = set(git("ls-files", "-z", "-c", "-o", "--exclude-standard", "--", owner).split(b"\0"))
        # Verified materializer destinations can ship even when Git ignores them.
        checkout_paths.update(str(path).encode() for path in receipt if path.is_relative_to(root))
        owner_files = list(current(sorted(checkout_paths)))
        measured_files.extend(owner_files)
        after, after_groups = totals(owner_files, root, args.depth, receipt, copies)
        row = measurement(before, after)
        if args.depth:
            groups = {
                directory: measurement(before_groups.get(directory, {}), after_groups.get(directory, {}))
                for directory in before_groups.keys() | after_groups.keys()
            }
            row["directories"] = dict(sorted(groups.items(), key=lambda item: (-item[1]["authored_after"], item[0])))
        measurements[owner] = row

    for entry in [*before_copies.values(), *copies.values()]:
        source = pathlib.PurePosixPath(entry["source"])
        entry["measured_source_owner"] = next(
            (str(owner) for owner in paths if source == owner or owner in source.parents), None
        )
    boundary = measurement(
        sum_counts(row["base"] for row in measurements.values()),
        sum_counts(row["worktree"] for row in measurements.values()),
    )
    if args.json:
        print(json.dumps({
            "schema_version": 1,
            "repository": str(repo),
            "git_base": base,
            "worktree_head": head,
            "measurement_tool_sha256": hash_file(pathlib.Path(__file__).resolve()),
            "measured_content_sha256": snapshot_digest(measured_files),
            "owners": measurements,
            "boundary": boundary,
            "baseline_materialized_copies": dict(sorted(before_copies.items())),
            "materialized_copies": dict(sorted(copies.items())),
        }, indent=2))
    else:
        print(f"Git base {base} compared with the working tree, including nonignored additions")
        print(f"Worktree HEAD {head}; measurement tool sha256 {hash_file(pathlib.Path(__file__).resolve())}")
        print(f"Measured content sha256 {snapshot_digest(measured_files)}")
        print(f"Measured boundary: {boundary['authored_before']:,} -> {boundary['authored_after']:,} authored lines")
        print(f"Retained validation evidence: {boundary['evidence_lines_before']:,} -> {boundary['evidence_lines_after']:,} lines (reported separately)")
        if copies:
            unmeasured = sum(entry["measured_source_owner"] is None for entry in copies.values())
            different_bytes = sum(not entry["source_bytes_equal_copy"] for entry in copies.values())
            print(f"Materialized copies: {len(copies)} files, {unmeasured} without a measured source owner, {different_bytes} with bytes different from the source template")
        for owner, row in measurements.items():
            print(f"{owner}  {row['authored_before']:,} -> {row['authored_after']:,}  ({row['authored_delta']:+,})")
            print(f"  base {row['base']}\n  worktree {row['worktree']}")
            for directory, detail in row.get("directories", {}).items():
                print(f"    {directory}  {detail['authored_before']:,} -> {detail['authored_after']:,}  ({detail['authored_delta']:+,})")


if __name__ == "__main__":
    main()
