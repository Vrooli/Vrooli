#!/usr/bin/env python3
"""Build a Math Research LaTeX manuscript from local sources."""

import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory


SUPPORT_BUNDLE = "https://data1b.fullyjustified.net/tlextras-2022.0r0.tar"
FINAL_LOG_ERRORS = re.compile(
    r"^LaTeX Warning: (?:"
    r"(?:Reference|Citation) .*? undefined|"
    r"There were (?:undefined references|undefined citations|multiply-defined labels)|"
    r"Label\(s\) may have changed)"
    r"|^Missing character:"
)


def embed_attachment(pdf, attachment, build_dir):
    if (not attachment.is_file() or attachment.is_symlink()
            or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", attachment.name)):
        raise ValueError("Attach a regular file with a simple ASCII filename.")
    try:
        from pypdf import PdfReader, PdfWriter
        from pypdf.errors import PyPdfError
    except ImportError as error:
        raise ValueError("Install pypdf to build a PDF with replay evidence attached.") from error
    workspace = build_dir / "pdf-attachment"
    workspace.mkdir()
    attached = workspace / "with-attachment.pdf"
    original = attachment.read_bytes()
    try:
        writer = PdfWriter(clone_from=pdf)
        writer.add_attachment(attachment.name, original)
        writer.write(attached)
        with attached.open("rb") as stream:
            if dict(PdfReader(stream).attachments) != {attachment.name: [original]}:
                raise ValueError("The rendered PDF attachment differs from the named source file.")
    except PyPdfError as error:
        raise ValueError(f"Could not embed and verify the PDF attachment: {error}") from error
    return attached


def build(source, output, tectonic, fetch, aux=None, *, attachment=None):
    command = [
        tectonic, "--untrusted", "--keep-logs", "--color", "never",
        "-Z", "deterministic-mode", "--web-bundle", SUPPORT_BUNDLE,
    ]
    if not fetch:
        command.append("--only-cached")
    if aux is not None:
        command.append("--keep-intermediates")

    output.parent.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(prefix=".manuscript-", dir=output.parent) as directory:
        build_dir = Path(directory)
        result = subprocess.run(
            [*command, "--outdir", directory, "--", source.name],
            cwd=source.parent,
            env={**os.environ, "SOURCE_DATE_EPOCH": "0"},
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            errors="replace",
        )
        if result.returncode:
            diagnostic = result.stdout.strip()
            if not fetch and "cache" in diagnostic.casefold():
                diagnostic += "\nRun again with --fetch to populate the support cache."
            raise ValueError(f"Tectonic exited with status {result.returncode}.\n{diagnostic}")

        pdf = build_dir / source.with_suffix(".pdf").name
        if not pdf.is_file():
            raise ValueError("Tectonic produced no PDF. Check that the document has content.")
        log = (build_dir / source.with_suffix(".log").name).read_text(errors="replace")
        problems = [line for line in log.splitlines() if FINAL_LOG_ERRORS.search(line)]
        if problems:
            raise ValueError("Final TeX pass reported errors.\n" + "\n".join(problems))
        for line in result.stdout.splitlines():
            if line.startswith("warning:"):
                print(line, file=sys.stderr)

        if attachment is not None:
            pdf = embed_attachment(pdf, attachment, build_dir)
        data = pdf.read_bytes()
        if not data.startswith(b"%PDF-"):
            raise ValueError("Tectonic did not produce a valid PDF header.")
        if aux is not None:
            aux.extend(path.read_text(encoding="utf-8") for path in sorted(build_dir.rglob("*.aux")))
        pdf.replace(output)
        return hashlib.sha256(data).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="LaTeX entry point (.tex)")
    parser.add_argument("output", type=Path, help="destination PDF")
    parser.add_argument("--tectonic", default="tectonic", help="Tectonic executable")
    parser.add_argument("--fetch", action="store_true", help="allow support downloads")
    parser.add_argument("--attachment", type=Path, help="embed and verify a local file using pypdf")
    args = parser.parse_args()

    source = args.source.expanduser().resolve()
    output = args.output.expanduser().absolute()
    tectonic = shutil.which(os.path.expanduser(args.tectonic))
    if not source.is_file() or source.suffix != ".tex":
        parser.error(f"expected a .tex source file at {source}")
    if output.suffix != ".pdf":
        parser.error("output must end in .pdf")
    if tectonic is None:
        parser.error("Tectonic was not found. Install it or pass --tectonic /path/to/tectonic.")

    try:
        attachment = args.attachment.expanduser().absolute() if args.attachment else None
        digest = build(source, output, str(Path(tectonic).resolve()), args.fetch, attachment=attachment)
    except (OSError, ValueError, subprocess.TimeoutExpired) as error:
        parser.exit(1, f"manuscript build failed: {error}\n")
    print(f"{digest}  {output}")


if __name__ == "__main__":
    main()
