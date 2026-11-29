#!/usr/bin/env python3
"""Open a registered Lean target in a new workspace backed by the pinned cache."""

import argparse
import json
from pathlib import Path
import shutil
import subprocess
import sys


def read_profile(profile_name: str) -> dict:
    command = ["resource-mathlib", "profile", "inspect", "--json"]
    if profile_name:
        command.extend(("--profile", profile_name))
    profile = json.loads(subprocess.check_output(command, text=True))
    if not profile["ready"]:
        raise ValueError("the requested Mathlib profile is unavailable")
    return profile


def create_workspace(directory: Path, target: Path, profile: dict) -> None:
    cached = Path(profile["workspace"]).resolve(strict=True)
    upstream = json.loads((cached / "lake-manifest.json").read_text(encoding="utf-8"))
    packages_path = Path(upstream["packagesDir"])
    if packages_path.is_absolute() or ".." in packages_path.parts:
        raise ValueError("the pinned Mathlib manifest has an invalid package path")
    packages_path = (cached / packages_path).resolve(strict=True)
    packages_path.relative_to(cached)
    target_source = target.read_bytes()

    packages = [
        {
            "type": "path",
            "name": "mathlib",
            "scope": "",
            "dir": str(cached),
            "configFile": "lakefile.lean",
            "manifestFile": "lake-manifest.json",
            "inherited": False,
        },
    ]
    for package in upstream["packages"]:
        name = package["name"]
        if not name or Path(name).name != name or name in (".", ".."):
            raise ValueError("the pinned Mathlib manifest has an invalid package name")
        dependency = (packages_path / name).resolve(strict=True)
        dependency.relative_to(packages_path)
        if not dependency.is_dir():
            raise ValueError(f"the pinned Mathlib package is missing: {name}")
        packages.append({
            "type": "path", "name": name, "dir": str(dependency), "inherited": True,
            "scope": package.get("scope", ""),
            "configFile": package["configFile"],
            "manifestFile": package.get("manifestFile", "lake-manifest.json"),
        })

    directory.mkdir(mode=0o700)
    try:
        # A local lock reuses the already provisioned dependency tree and cache.
        # Lake uses the directory paths without resolving git dependencies.
        lock = {"version": upstream["version"], "name": "ProofDraft",
                "packagesDir": ".lake/packages", "packages": packages}
        (directory / "lake-manifest.json").write_text(json.dumps(lock, indent=2) + "\n", encoding="utf-8")
        (directory / "lean-toolchain").write_text(profile["lean_toolchain"] + "\n", encoding="utf-8")
        (directory / "lakefile.toml").write_text(
            'name = "ProofDraft"\ndefaultTargets = ["Draft"]\n\n'
            '[[lean_lib]]\nname = "MathResearchTarget"\n\n'
            '[[lean_lib]]\nname = "Draft"\n\n'
            '[[require]]\nname = "mathlib"\npath = ' + json.dumps(str(cached), ensure_ascii=False) + "\n",
            encoding="utf-8",
        )
        (directory / "MathResearchTarget.lean").write_bytes(target_source)
        (directory / "Draft.lean").write_text(
            "import MathResearchTarget\n\nexample : MathResearchTarget.Goal := by\n  sorry\n",
            encoding="utf-8",
        )
    except Exception:
        shutil.rmtree(directory)
        raise


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", type=Path, help="reviewed file defining MathResearchTarget.Goal")
    parser.add_argument("directory", type=Path, help="new draft directory")
    parser.add_argument("--profile", default="", help="installed Mathlib profile (default: active baseline)")
    args = parser.parse_args()
    try:
        profile = read_profile(args.profile)
        create_workspace(args.directory, args.target, profile)
    except (KeyError, OSError, ValueError, subprocess.CalledProcessError) as err:
        print(f"prepare Lean draft: {err}", file=sys.stderr)
        return 1
    print(args.directory.resolve())
    return 0


if __name__ == "__main__":
    sys.exit(main())
