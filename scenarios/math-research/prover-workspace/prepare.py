#!/usr/bin/env python3
"""Open a registered Lean target in a new workspace backed by the pinned cache."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from typing import Optional


def read_profile(profile_name: str) -> dict:
    command = ["resource-mathlib", "profile", "inspect", "--json"]
    if profile_name:
        command.extend(("--profile", profile_name))
    # Inspect the installed resource without triggering a source refresh from
    # a draft whose only writable location is the prover workspace.
    env = {**os.environ, "VROOLI_CLI_ARTIFACT_MODE": "1"}
    profile = json.loads(subprocess.check_output(command, text=True, env=env))
    if not profile["ready"]:
        raise ValueError(profile.get("reason") or "the requested Mathlib profile is unavailable")
    return profile


def create_workspace(directory: Path, target: Path, proof: Optional[Path], profile: dict) -> None:
    cached = Path(profile["workspace"]).resolve(strict=True)
    upstream = json.loads((cached / "lake-manifest.json").read_text(encoding="utf-8"))
    target_source = target.read_bytes()
    proof_source = proof.read_bytes() if proof else b"by\n  sorry\n"
    libraries = [Path(entry).resolve(strict=True) for entry in profile["lean_path"]]
    if cached / ".lake" / "build" / "lib" / "lean" not in libraries:
        raise ValueError("the profile is missing the Mathlib library path")

    directory.mkdir(mode=0o700)
    try:
        packages, requirements = [], []
        # Lake searches the declared packages in reverse order. Preserve the
        # profile's import order and expose source files for editor navigation.
        for library in reversed(libraries):
            relative = library.relative_to(cached)
            if relative.parts[-4:] != (".lake", "build", "lib", "lean"):
                raise ValueError(f"unexpected Mathlib library layout: {library}")
            source = library.parents[3]
            name = "mathlib" if source == cached else source.name
            package = Path(".lake") / "packages" / name
            destination = directory / package
            destination.mkdir(parents=True)
            # Empty roots expose source and prebuilt modules without making Lake
            # rebuild dependencies or write artifact hashes to the shared cache.
            (destination / "lakefile.toml").write_text(
                f"name = {toml_string(name)}\nleanLibDir = {toml_string(str(library))}\n\n"
                '[[lean_lib]]\nname = "CachedSources"\nroots = []\nglobs = []\n'
                f"srcDir = {toml_string(str(source))}\n",
                encoding="utf-8",
            )
            packages.append({
                "type": "path", "name": name, "dir": package.as_posix(), "scope": "",
                "inherited": False, "configFile": "lakefile.toml", "manifestFile": "lake-manifest.json",
            })
            requirements.append(
                f"\n[[require]]\nname = {toml_string(name)}\npath = {toml_string(package.as_posix())}\n"
            )

        lock = {"version": upstream["version"], "name": "ProofDraft",
                "packagesDir": ".lake/packages", "packages": packages}
        (directory / "lake-manifest.json").write_text(json.dumps(lock, indent=2) + "\n", encoding="utf-8")
        (directory / "lean-toolchain").write_text(profile["lean_toolchain"] + "\n", encoding="utf-8")
        (directory / "lakefile.toml").write_text(
            'name = "ProofDraft"\ndefaultTargets = ["Draft"]\n\n'
            '[[lean_lib]]\nname = "MathResearchTarget"\n\n'
            '[[lean_lib]]\nname = "Draft"\n' + "".join(requirements),
            encoding="utf-8",
        )
        (directory / "MathResearchTarget.lean").write_bytes(target_source)
        (directory / "Draft.lean").write_bytes(
            b"import MathResearchTarget\n\nexample : MathResearchTarget.Goal := " + proof_source,
        )
        (directory / "Premises.lean").write_text(
            "import MathResearchTarget\nimport Mathlib.Tactic.Find\n\n"
            "-- Add #check NAME or #find SIGNATURE here, then run `lake env lean Premises.lean`.\n"
            "-- Try `#check MathResearchTarget.Goal` to check the imported declaration.\n",
            encoding="utf-8",
        )
    except Exception:
        shutil.rmtree(directory)
        raise


def toml_string(value: str) -> str:
    return json.dumps(value, ensure_ascii=False)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", type=Path, help="reviewed file defining MathResearchTarget.Goal")
    parser.add_argument("directory", type=Path, help="new draft directory")
    parser.add_argument("--profile", default="", help="installed Mathlib profile (default: v4.33.1)")
    parser.add_argument("--proof", type=Path, help="existing single Lean term to put in Draft.lean")
    args = parser.parse_args()
    try:
        profile = read_profile(args.profile)
        create_workspace(args.directory, args.target, args.proof, profile)
    except (KeyError, OSError, ValueError, subprocess.CalledProcessError) as err:
        print(f"prepare Lean draft: {err}", file=sys.stderr)
        return 1
    print(args.directory.resolve())
    return 0


if __name__ == "__main__":
    sys.exit(main())
