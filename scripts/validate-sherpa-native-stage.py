#!/usr/bin/env python3
"""Validate an offline Sherpa ONNX release stage against resource.json."""

import hashlib
import json
import posixpath
import sys
import tarfile
from urllib.parse import urlsplit
from pathlib import Path


def fail(message):
    raise SystemExit(f"sherpa stage validation: {message}")


def sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def tree_digest(root):
    entries = []
    for path in root.rglob("*"):
        if path.is_symlink():
            fail(f"bundle contains symlink: {path.relative_to(root)}")
        if path.is_file():
            entries.append((path.relative_to(root).as_posix(), sha256(path)))
        elif not path.is_dir():
            fail(f"bundle contains unsupported entry: {path.relative_to(root)}")
    return digest_entries(entries)


def digest_entries(entries):
    payload = b"".join(name.encode() + b"\0" + digest.encode() + b"\n" for name, digest in sorted(entries))
    return hashlib.sha256(payload).hexdigest()


def archive_tree_digest(archive, bundle_name, entry_path, *, require_executable, bounds=None):
    """Hash archive regular files using tree_digest's bundle-relative layout."""
    entries = []
    seen = set()
    found_entry = False
    expanded_bytes = 0
    with tarfile.open(archive, "r:gz") as stream:
        for member in stream:
            raw_name = member.name
            if not raw_name or "\\" in raw_name or raw_name.startswith("/"):
                fail(f"archive contains non-canonical path: {raw_name!r}")
            name = raw_name[:-1] if member.isdir() and raw_name.endswith("/") else raw_name
            parts = name.split("/")
            if any(part in ("", ".", "..") for part in parts) or posixpath.normpath(name) != name:
                fail(f"archive contains non-canonical path: {raw_name!r}")
            if parts[0] != bundle_name:
                fail(f"archive contains path outside declared bundle: {raw_name!r}")
            if len(parts) == 1 and not member.isdir():
                fail("archive bundle root must be a directory")
            if name in seen:
                fail(f"archive contains duplicate path: {raw_name!r}")
            seen.add(name)
            if member.isdir():
                continue
            if not member.isreg():
                fail(f"archive contains unsupported entry type: {raw_name!r}")
            if name == f"{bundle_name}/{entry_path}":
                found_entry = True
                if require_executable and member.mode & 0o111 == 0:
                    fail("archive entrypoint is not executable for its POSIX target")
            source = stream.extractfile(member)
            if source is None:
                fail(f"cannot read regular archive member: {raw_name!r}")
            digest = hashlib.sha256()
            with source:
                for chunk in iter(lambda: source.read(1024 * 1024), b""):
                    digest.update(chunk)
            entries.append(("/".join(parts[1:]), digest.hexdigest()))
            expanded_bytes += member.size
    if not found_entry:
        fail("archive does not contain the declared entrypoint")
    if bounds is not None:
        bounds.update(download_bytes=archive.stat().st_size, max_expanded_bytes=expanded_bytes, max_entries=len(seen))
    return digest_entries(entries)


def read_json(path):
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        fail(f"cannot read {path}: {exc}")


def valid_publication_base_url(value):
    if not isinstance(value, str) or not value.startswith("https://"):
        return False
    try:
        parsed = urlsplit(value)
        # Accessing port validates its numeric range and syntax.
        _ = parsed.port
    except ValueError:
        return False
    return bool(parsed.hostname) and parsed.username is None and parsed.password is None and not parsed.query and not parsed.fragment


def main():
    if len(sys.argv) != 3:
        fail("usage: validate-sherpa-native-stage.py STAGE RESOURCE_JSON")
    stage, resource_path = Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve()
    resource = read_json(resource_path)
    declaration = resource.get("managed_service", {}).get("artifact", {})
    manifest = read_json(stage / "release-manifest.json")
    publication = read_json(stage / "publication-target.json")

    if manifest.get("schema_version") != "v1" or len(manifest.get("artifacts", [])) != 1:
        fail("release manifest must contain exactly one v1 artifact")
    artifact = manifest["artifacts"][0]
    target = publication.get("target", {})
    # Signing consumes the whole directory. Reject unaccounted files at the
    # stage root so an unsigned sidecar cannot be smuggled into the signed
    # handoff without being covered by either declared digest.
    expected_root_entries = {
        "release-manifest.json",
        "publication-target.json",
        artifact.get("name", ""),
        publication.get("archive", ""),
    }
    actual_root_entries = {path.name for path in stage.iterdir()}
    if actual_root_entries != expected_root_entries:
        fail("stage root must contain only the declared bundle, archive, and metadata")

    os_name, arch = target.get("os"), target.get("arch")
    platform = f"{os_name}-{arch}"
    expected_name = declaration.get("bundle_artifact", "").replace("${os}", os_name or "").replace("${arch}", arch or "")
    if publication.get("resource") != resource.get("name"):
        fail("publication resource does not match resource.json")
    if artifact.get("name") != expected_name or publication.get("archive") != expected_name + ".tar.gz":
        fail("artifact or archive name does not match resource.json bundle_artifact")
    if artifact.get("role") != resource.get("managed_service", {}).get("artifact_role"):
        fail("manifest artifact role does not match resource.json")
    if artifact.get("os") != os_name or artifact.get("arch") != arch:
        fail("manifest platform does not match publication target")
    provenance = artifact.get("upstream_provenance")
    if not isinstance(provenance, str) or not provenance.strip():
        fail("release manifest must identify owner-supplied upstream provenance")
    publication_url = publication.get("publication_url", "")
    if publication_url and not valid_publication_base_url(publication_url):
        fail("publication URL must be an absolute HTTPS URL with a valid host and no credentials, query, or fragment")
    if publication.get("layout") != declaration.get("layout"):
        fail("publication layout does not match resource.json")
    entry_path = declaration.get("entry_path")
    if publication.get("entry_path") != entry_path or publication.get("bin_path") != entry_path:
        fail("publication entry paths do not match resource.json")

    bundle = stage / expected_name
    entry = bundle / entry_path
    if not bundle.is_dir() or not entry.is_file():
        fail(f"staged bundle or declared entry is missing: {entry}")
    if os_name != "windows" and entry.stat().st_mode & 0o111 == 0:
        fail("staged entrypoint is not executable for its POSIX target")
    digest = tree_digest(bundle)
    if artifact.get("sha256") != digest or publication.get("artifact_sha256") != digest:
        fail("staged tree digest does not match manifest and publication metadata")
    pinned = declaration.get("sha256_by_platform", {}).get(platform)
    if pinned and pinned != digest:
        fail(f"staged tree digest does not match resource.json sha256_by_platform[{platform}]")

    archive = stage / publication.get("archive", "")
    if not archive.is_file() or publication.get("archive_format") != "tar.gz":
        fail("declared tar.gz archive is missing")
    archive_digest = sha256(archive)
    if publication.get("archive_sha256") != archive_digest:
        fail("archive checksum does not match publication metadata")
    try:
        observed_bounds = {}
        archived_digest = archive_tree_digest(
            archive, expected_name, entry_path, require_executable=os_name != "windows", bounds=observed_bounds
        )
    except (tarfile.TarError, OSError) as exc:
        fail(f"cannot inspect archive: {exc}")
    if archived_digest != digest:
        fail("archive contents do not match the staged tree digest")
    if any(key in publication for key in observed_bounds):
        for key, observed in observed_bounds.items():
            if type(publication.get(key)) is not int or publication[key] != observed:
                fail(f"publication {key} must match the measured archive bound")

    print(f"sherpa stage validation: {platform} bundle and metadata match {resource_path}")


if __name__ == "__main__":
    main()
