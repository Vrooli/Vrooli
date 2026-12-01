#!/usr/bin/env python3
"""Package a LaTeX manuscript with a verified Lean receipt or a local replay script."""

import argparse
import hashlib
from importlib.metadata import version as installed_version
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
from tempfile import TemporaryDirectory
from zipfile import BadZipFile, ZIP_DEFLATED, ZipFile, ZipInfo

from build import SUPPORT_BUNDLE, build
import publication


PROOF_FILES = {"manifest.json", "Statement.md", "Target.lean", "Proof.lean", "replay.sh"}
PROOF_LIMIT = 10 << 20  # Math Research portable proof limit.
REPLAY_ATTACHMENT = "replay-evidence.zip"


def run(command):
    result = subprocess.run(command, capture_output=True, text=True, errors="replace")
    if result.returncode:
        diagnostic = result.stderr.strip() or result.stdout.strip()
        raise ValueError(f"{Path(command[0]).name} exited with status {result.returncode}.\n{diagnostic}")
    return result.stdout.strip()


def sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def check_filename(source):
    if any(character in source.name for character in "\\\r\n"):
        raise ValueError(f"unsupported archive filename {source.name!r}")


def copy_input(source, destination):
    if source.is_symlink() or not source.is_file():
        raise ValueError(f"expected a regular file at {source}")
    check_filename(source)
    destination.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(source, destination)


def copy_sources(source_dir, destination):
    for entry in sorted(source_dir.iterdir()):
        if entry.name.startswith("."):
            continue
        target = destination / entry.name
        if entry.is_dir() and not entry.is_symlink():
            check_filename(entry)
            copy_sources(entry, target)
        else:
            copy_input(entry, target)


def export_receipt(command, problem, receipt, destination):
    bundle = destination / "receipt.zip"
    output = run([*command, "proof", "export", problem, receipt, "--output", str(bundle), "--json"])
    result = json.loads(output)
    if bundle.stat().st_size > PROOF_LIMIT:
        raise ValueError("portable proof exceeds the Math Research export limit")
    digest = sha256(bundle)
    if not isinstance(result, dict) or digest != result.get("sha256"):
        raise ValueError("portable proof SHA-256 differs from the CLI export digest")

    with ZipFile(bundle) as archive:
        entries = archive.infolist()
        if len(entries) != len(PROOF_FILES) or {entry.filename for entry in entries} != PROOF_FILES:
            raise ValueError("portable proof export has unexpected entries")
        if sum(entry.file_size for entry in entries) > PROOF_LIMIT:
            raise ValueError("portable proof exceeds the Math Research export limit")
        manifest = json.loads(archive.read("manifest.json"))
        checked = manifest["receipt"]
        if manifest["format_version"] != 1 or manifest["problem_id"] != problem or (
            checked["receipt_id"] != receipt or checked["problem_id"] != problem or
            checked["verdict"] != "verified" or not manifest["statement_review"]
        ):
            raise ValueError("portable proof export lacks the requested verified receipt and statement review")
        for entry in entries:
            (destination / entry.filename).write_bytes(archive.read(entry))
    return digest


def replay_instructions(args, proof_digest):
    if args.replay is None:
        receipt = args.receipt
        return f"""## Replay the Lean proof

Use a Math Research instance on Linux with working Bubblewrap namespaces and
the Lean, Mathlib, and checker pins in `proof/manifest.json`. The portable
receipt supplies the check inputs and review. An empty research database is
sufficient.

```sh
math-research proof replay-export --bundle proof/receipt.zip --sha256 {proof_digest} --json
```

The command should return a verified receipt with ID `{receipt}`.
The receipt covers the Lean target and proof term. The statement review records
their correspondence to the published problem. Read the manuscript and its
citations to review the prose argument.
"""
    command = shlex.quote("./" + args.replay.name)
    return f"""## Replay the supporting checks

After inspecting the script, run it with the interpreter named on its first line.
Read the manuscript and the supporting files to review the conclusion and the
scope of the checks.

```sh
cd evidence && {command}
```
"""


def write_readme(root, args, source, tectonic_version, proof_digest, pdf_digest):
    title = "Proof manuscript" if args.replay is None else "Manuscript"
    if args.replay is None:
        evidence_contents = f"""- `proof/` contains the exact registered statement, Lean target and proof term,
  verification receipt `{args.receipt}`, and statement review. `proof/receipt.zip`
  is the byte-for-byte portable Math Research proof export.
- `evidence/`, when present, contains supporting files selected by the packager."""
    else:
        evidence_contents = "- `evidence/` contains the local replay script and supporting files."

    attachment_entry = ""
    rebuild_flag = ""
    build_note = ""
    if args.embed_replay:
        attachment_entry = f"\n- `{REPLAY_ATTACHMENT}` contains the replay files embedded in `manuscript.pdf`."
        rebuild_flag = f" --attachment {REPLAY_ATTACHMENT}"
        build_note = f"Rebuild the attachment with `pypdf=={installed_version('pypdf')}`.\n"
    publication_link = ""
    if args.publication:
        publication_link = """
- [Claim-level verification](VERIFICATION.md) records the reviewed scope, pins, and checks.
- [Submission checklist](VENUE-CHECKLIST.md) records the completed and pending steps."""
    (root / "README.md").write_text(f"""# {title} for {args.problem}

- `manuscript.pdf` contains the argument and citations.
- `manuscript/` contains the LaTeX source and its local inputs.
{evidence_contents}{attachment_entry}{publication_link}

## Verify the packaged files

```sh
sha256sum -c SHA256SUMS
```

## Rebuild the manuscript

Use Python 3 and Tectonic {tectonic_version} with `{SUPPORT_BUNDLE}`.
Add `--fetch` to the first command if the support bundle needs to be cached.
{build_note}

```sh
python3 build.py {shlex.quote('manuscript/' + source)} rebuilt.pdf{rebuild_flag}
cmp manuscript.pdf rebuilt.pdf
```

The PDF SHA-256 is `{pdf_digest}`.

{replay_instructions(args, proof_digest)}""", encoding="utf-8")


def write_archive(root, output, replay_path, verify=False):
    files = sorted(path.relative_to(root).as_posix() for path in root.rglob("*")
                   if path.is_file() and path != root / "SHA256SUMS")
    checksums = "".join(f"{sha256(root / name)}  {name}\n" for name in files)
    (root / "SHA256SUMS").write_text(checksums, encoding="utf-8")

    output.parent.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(prefix=".manuscript-package-", dir=output.parent) as directory:
        staged = Path(directory) / "archive.zip"
        with ZipFile(staged, "w", compression=ZIP_DEFLATED) as archive:
            for name in sorted([*files, "SHA256SUMS"]):
                entry = ZipInfo(name)
                entry.compress_type = ZIP_DEFLATED
                entry.create_system = 3  # Unix file modes, independent of packaging host.
                mode = 0o100755 if name == replay_path else 0o100644
                entry.external_attr = mode << 16
                with (root / name).open("rb") as source, archive.open(entry, "w") as destination:
                    shutil.copyfileobj(source, destination)
        if verify:
            publication.verify_checksums(staged)
        digest = sha256(staged)
        os.link(staged, output)
    return digest


def write_replay_attachment(root, args, proof_digest, replay_path):
    with TemporaryDirectory(prefix="math-research-attachment-") as directory:
        staging = Path(directory)
        if (root / "evidence").is_dir():
            shutil.copytree(root / "evidence", staging / "evidence")
        if args.replay is None:
            copy_input(root / "proof/receipt.zip", staging / "proof/receipt.zip")
        (staging / "README.md").write_text(
            "# Manuscript replay\n\nVerify the extracted files with `sha256sum -c SHA256SUMS`.\n\n"
            + replay_instructions(args, proof_digest), encoding="utf-8",
        )
        return write_archive(staging, root / REPLAY_ATTACHMENT, replay_path, verify=True)


def package(source, output, tectonic, cli, args):
    with TemporaryDirectory(prefix="math-research-manuscript-") as directory:
        root = Path(directory)
        copy_sources(source.parent, root / "manuscript")
        evidence_files = [*args.evidence]
        if args.replay is not None:
            evidence_files.append(args.replay)
        for evidence in evidence_files:
            destination = root / "evidence" / evidence.name
            if destination.exists():
                raise ValueError(f"duplicate evidence filename {evidence.name!r}")
            copy_input(evidence.expanduser(), destination)

        proof_digest = None
        if args.replay is None:
            proof = root / "proof"
            proof.mkdir()
            proof_digest = export_receipt(cli, args.problem, args.receipt, proof)
            replay_path = "proof/replay.sh"
        else:
            replay_path = f"evidence/{args.replay.name}"
            with (root / replay_path).open("rb") as script:
                if script.read(2) != b"#!":
                    raise ValueError("local replay script must start with an interpreter shebang")

        version_output = run([tectonic, "--version"])
        version = re.search(r"\btectonic\s+(\d+\.\d+\.\d+(?:[-+]\S+)?)", version_output, re.IGNORECASE)
        if version is None:
            raise ValueError(f"unrecognized Tectonic version: {version_output!r}")
        entry_point = root / "manuscript" / source.name
        if args.publication:
            specification = publication.read_spec(args.publication)
            embedded_delivery = specification.get("replay_delivery") == "embedded_pdf"
            if args.embed_replay and not embedded_delivery:
                raise ValueError("Declare replay_delivery as embedded_pdf in the reviewed publication manifest.")
            args.embed_replay = embedded_delivery
            report, replay = publication.prepare(root, entry_point, specification, cli, replay_path, proof_digest)
            entry_point = root / "manuscript" / "publication.tex"
        attachment = root / REPLAY_ATTACHMENT if args.embed_replay else None
        attachment_digest = write_replay_attachment(root, args, proof_digest, replay_path) if attachment else None
        pdf_digest = build(entry_point, root / "manuscript.pdf", tectonic, args.fetch, attachment=attachment)
        shutil.copyfile(Path(__file__).with_name("build.py"), root / "build.py")
        write_readme(root, args, entry_point.name, version[1], proof_digest, pdf_digest)
        if args.publication:
            with TemporaryDirectory(prefix="math-research-publication-draft-") as check_directory:
                draft = Path(check_directory) / "draft.zip"
                write_archive(root, draft, replay_path)
                replay_result = publication.cold_checks(
                    draft, tectonic, cli, report, replay, replay_path, pdf_digest,
                    attachment_name=attachment.name if attachment else None,
                )
            publication.finish(root, report, replay_result, version[1], pdf_digest)
        digest = write_archive(root, output, replay_path, verify=bool(args.publication))
    result = {"output": str(output), "sha256": digest, "pdf_sha256": pdf_digest}
    if proof_digest is not None:
        result["proof_sha256"] = proof_digest
    if attachment_digest is not None:
        result["pdf_attachment"] = {"name": REPLAY_ATTACHMENT, "sha256": attachment_digest}
    if args.publication:
        result["publication"] = {**report["pins"], "verification": "verification.json", "checklist": "VENUE-CHECKLIST.md"}
    return result


def executable(parser, path, name):
    found = shutil.which(os.path.expanduser(path))
    if found is None:
        parser.error(f"{name} was not found. Install it or pass the path with --{name}.")
    return str(Path(found).absolute())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("problem", help="problem ID or local manuscript identifier")
    parser.add_argument("receipt", nargs="?", help="verified proof receipt ID")
    parser.add_argument("source", type=Path, help="LaTeX entry point in a dedicated manuscript directory")
    parser.add_argument("output", type=Path, help="destination ZIP")
    parser.add_argument("--tectonic", default="tectonic", help="Tectonic executable")
    parser.add_argument("--fetch", action="store_true", help="allow Tectonic support downloads")
    parser.add_argument("--math-research", help="Math Research CLI executable (default: math-research)")
    parser.add_argument("--instance", help="forward the Math Research instance selection to the CLI")
    parser.add_argument("--api-base", help="forward the Math Research API base URL override to the CLI")
    parser.add_argument("--evidence", action="append", type=Path, default=[],
                        help="include an additional review or supporting file (repeatable)")
    parser.add_argument("--replay", type=Path, help="include a local replay script in place of a receipt")
    parser.add_argument("--publication", type=Path, help="generate and check a publication package against exact-revision peer reviews")
    parser.add_argument("--embed-replay", action="store_true", help="embed the replay evidence ZIP in the PDF using pypdf")
    args = parser.parse_intermixed_args()
    if (args.receipt is None) == (args.replay is None):
        parser.error("specify either a verified proof receipt ID or --replay FILE")
    if args.replay is not None and not args.publication and any(value is not None for value in (args.math_research, args.instance, args.api_base)):
        parser.error("--math-research, --instance, and --api-base require a verified receipt ID")

    source = args.source.expanduser().absolute()
    output = args.output.expanduser().absolute()
    if not source.is_file() or source.is_symlink() or source.suffix != ".tex" or source.name.startswith("."):
        parser.error(f"expected a regular .tex source file at {source}")
    if output.suffix != ".zip":
        parser.error("output must end in .zip")
    if output.exists() or output.is_symlink():
        parser.error(f"output already exists: {output}")
    tectonic = executable(parser, args.tectonic, "tectonic")
    cli = []
    if args.receipt is not None or args.publication:
        math_research = "math-research" if args.math_research is None else args.math_research
        cli = [executable(parser, math_research, "math-research")]
        if args.instance:
            cli.extend(["--instance", args.instance])
        if args.api_base:
            cli.extend(["--api-base", args.api_base])

    try:
        result = package(source, output, tectonic, cli, args)
    except (BadZipFile, KeyError, OSError, TypeError, ValueError, subprocess.TimeoutExpired) as error:
        parser.exit(1, f"manuscript package failed: {error}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
