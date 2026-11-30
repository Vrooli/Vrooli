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


def build(source, output, tectonic, fetch):
    command = [
        tectonic, "--untrusted", "--keep-logs", "--color", "never",
        "-Z", "deterministic-mode", "--web-bundle", SUPPORT_BUNDLE,
    ]
    if not fetch:
        command.append("--only-cached")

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

        data = pdf.read_bytes()
        if not data.startswith(b"%PDF-"):
            raise ValueError("Tectonic did not produce a valid PDF header.")
        pdf.replace(output)
        return hashlib.sha256(data).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="LaTeX entry point (.tex)")
    parser.add_argument("output", type=Path, help="destination PDF")
    parser.add_argument("--tectonic", default="tectonic", help="Tectonic executable")
    parser.add_argument("--fetch", action="store_true", help="allow support downloads")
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
        digest = build(source, output, str(Path(tectonic).resolve()), args.fetch)
    except (OSError, ValueError) as error:
        parser.exit(1, f"manuscript build failed: {error}\n")
    print(f"{digest}  {output}")


if __name__ == "__main__":
    main()
