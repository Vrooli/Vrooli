"""File-backed records for owner-retained deliverables and operator verdicts."""

from __future__ import annotations

import argparse
import datetime as dt
import errno
import hashlib
import json
import os
import re
import stat
import sys
import tempfile
from pathlib import Path, PurePosixPath

DIRECTORY = ".deliverables"
TOKEN = re.compile(r"[a-z0-9][a-z0-9._-]{0,127}\Z")
DIGEST = re.compile(r"[a-f0-9]{64}\Z")
SKIP_DIRECTORIES = frozenset({".git", ".venv", "__pycache__", "node_modules", "backup", "backups", "backup-sets"})
SCHEMA = 1
PARTNER_SUMMARY_LIMIT = 600


class RecordError(ValueError):
    """A record or its referenced evidence is unusable."""


def _fields(record, required, optional=()):
    if not isinstance(record, dict):
        raise RecordError("record must be an object")
    missing = set(required) - record.keys()
    unknown = record.keys() - set(required) - set(optional)
    if missing or unknown:
        raise RecordError(f"invalid fields (missing {sorted(missing)}, unknown {sorted(unknown)})")
    if "schema_version" in record and (type(record["schema_version"]) is not int or record["schema_version"] != SCHEMA):
        raise RecordError("unsupported schema_version")


def _text(value, name):
    if not isinstance(value, str) or not value.strip() or value != value.strip():
        raise RecordError(f"{name} must be nonempty text without surrounding whitespace")
    return value


def _token(value, name):
    if not TOKEN.fullmatch(_text(value, name)):
        raise RecordError(f"{name} must be a lowercase identifier")
    return value


def _day(value):
    try:
        day = dt.date.fromisoformat(_text(value, "at"))
        if day.isoformat() == value:
            return day
    except ValueError:
        pass
    raise RecordError("at must be a date in YYYY-MM-DD format")


def _instant(value, name):
    try:
        instant = dt.datetime.fromisoformat(_text(value, name))
        if instant.tzinfo is not None:
            return instant.astimezone(dt.timezone.utc)
    except (OverflowError, ValueError):
        pass
    raise RecordError(f"{name} must be an ISO 8601 timestamp with a UTC offset")


def _timestamp(value, name):
    return _instant(value, name).isoformat().replace("+00:00", "Z")


def _now():
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def _provenance(record):
    _fields(record, ("source", "ref"))
    return {"source": _token(record["source"], "source"), "ref": _text(record["ref"], "ref")}


def _weekly_outcome(record):
    _fields(record, ("title", "summary"))
    result = {}
    for field, limit in (("title", 120), ("summary", 400)):
        name = f"weekly_outcome.{field}"
        value = _text(record[field], name)
        if len(value) > limit or not value.isprintable():
            raise RecordError(f"{name} must be printable text on one line, at most {limit} characters")
        result[field] = value
    return result


def _relative(value, files=None):
    path = PurePosixPath(_text(value, "path"))
    if (not path.parts or path.is_absolute() or path.as_posix() != value
            or ".." in path.parts
            or any(ord(ch) < 32 or ch == "\\" for ch in value)):
        raise RecordError("path must be a normalized relative file path within the owner")
    if DIRECTORY in path.parts and (files is None or path == files or not path.is_relative_to(files)
                                    or DIRECTORY in path.relative_to(files).parts):
        raise RecordError("path must reference a file within this deliverable version")
    return path


def _directory(value):
    path = Path(os.path.abspath(os.path.expanduser(value)))
    if path.resolve(strict=True) != path or not path.is_dir():
        raise RecordError(f"expected a canonical directory without symlinks: {path}")
    return path


def _dirfd(path):
    descriptor = os.open(path.anchor, os.O_RDONLY | os.O_DIRECTORY)
    try:
        for part in path.parts[1:]:
            child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=descriptor)
            os.close(descriptor)
            descriptor = child
        return descriptor
    except BaseException:
        os.close(descriptor)
        raise


def _open_read(path):
    # O_NONBLOCK avoids hanging when a non-file occupies the expected path.
    parent = _dirfd(path.parent)
    try:
        fd = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=parent)
    finally:
        os.close(parent)
    try:
        if not stat.S_ISREG(os.fstat(fd).st_mode):
            raise RecordError(f"expected a regular file: {path}")
        return os.fdopen(fd, "rb")
    except BaseException:
        os.close(fd)
        raise


def _identity(path, *, copy_to=None):
    digest = hashlib.sha256()
    with _open_read(path) as handle:
        before = os.fstat(handle.fileno())
        size = 0
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            size += len(chunk)
            digest.update(chunk)
            if copy_to is not None:
                copy_to.write(chunk)
        after = os.fstat(handle.fileno())
    if _file_state(before) != _file_state(after) or _file_state(path.lstat()) != _file_state(after) or after.st_size != size:
        raise RecordError(f"file changed while hashing: {path}")
    if size == 0:
        raise RecordError(f"empty file: {path}")
    return size, digest.hexdigest()


def _file_state(info):
    return (info.st_dev, info.st_ino, info.st_mode, info.st_size, info.st_mtime_ns, info.st_ctime_ns)


def _ref(record, owner, *, register=False, verify=True, files=None, retain=None):
    _fields(record, ("path",) if register else ("path", "bytes", "sha256"), ("bytes", "sha256"))
    path = _relative(record["path"], files)
    if "bytes" in record and (type(record["bytes"]) is not int or record["bytes"] < 1):
        raise RecordError("bytes must be a positive integer")
    if "sha256" in record and not DIGEST.fullmatch(_text(record["sha256"], "sha256")):
        raise RecordError("sha256 must be a lowercase SHA-256 digest")
    identity = dict(record)
    if verify:
        if retain is None:
            size, digest = _identity(owner / path)
        else:
            retained, (size, digest) = retain(path)
            identity["path"] = retained.as_posix()
        if identity.get("bytes", size) != size or identity.get("sha256", digest) != digest:
            raise RecordError(f"file does not match the recorded size or SHA-256: {owner / path}")
        identity.update(bytes=size, sha256=digest)
    return identity


def _manifest(record, owner, *, register=False, verify=True, retain=None):
    required = ["deliverable_id", "version", "title", "kind", "at", "path", "provenance"]
    optional = ["line", "note", "partner_summary", "preview", "evidence", "recorded_at", "schema_version",
                "review_requested", "review_prompt", "parts", "weekly_outcome"]
    if register:
        optional.extend(("bytes", "sha256"))
    else:
        required.extend(("bytes", "sha256", "recorded_at", "schema_version"))
    _fields(record, required, optional)
    out = dict(record)
    for field in ("deliverable_id", "version", "kind"):
        _token(out[field], field)
    for field in ("title", "line", "note", "partner_summary"):
        if field in out and out[field] is not None and out[field] != "":
            _text(out[field], field)
    _text(out["title"], "title")
    if "review_prompt" in out and len(_text(out["review_prompt"], "review_prompt")) > 200:
        raise RecordError("review_prompt must be 200 characters or fewer")
    _day(out["at"])
    if "review_requested" in out and type(out["review_requested"]) is not bool:
        raise RecordError("review_requested must be a boolean")
    if "partner_summary" in out and len(out["partner_summary"]) > PARTNER_SUMMARY_LIMIT:
        raise RecordError(f"partner_summary must be {PARTNER_SUMMARY_LIMIT} characters or fewer")
    out["provenance"] = _provenance(out["provenance"])
    if "weekly_outcome" in out:
        out["weekly_outcome"] = _weekly_outcome(out["weekly_outcome"])
    out["schema_version"] = SCHEMA
    out["recorded_at"] = _timestamp(out["recorded_at"], "recorded_at") if "recorded_at" in out else _now()
    files = _version_files(out) if not register or _delegation_owner(owner) else None

    def reference(value):
        return _ref(value, owner, register=register, verify=verify, files=files, retain=retain)

    out.update(reference({key: out[key] for key in ("path", "bytes", "sha256") if key in out}))
    for field in ("preview", "evidence"):
        if field in out:
            out[field] = reference(out[field])
    if "parts" in out:
        if not isinstance(out["parts"], list) or not out["parts"]:
            raise RecordError("parts must be a nonempty list")
        parts, paths = [], {out["path"]}
        for part in out["parts"]:
            _fields(part, ["role", "path"], ["bytes", "sha256"])
            role = _token(part["role"], "part role")
            file = reference({key: value for key, value in part.items() if key != "role"})
            if file["path"] in paths:
                raise RecordError(f"duplicate package file {file['path']}")
            parts.append({"role": role, **file})
            paths.add(file["path"])
        out["parts"] = parts
    return out


def _unique_keys(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise RecordError(f"duplicate JSON key: {key}")
        result[key] = value
    return result


def _read_with_digest(path):
    with _open_read(path) as handle:
        data = handle.read()
        try:
            return json.loads(data, object_pairs_hook=_unique_keys), hashlib.sha256(data).hexdigest()
        except (UnicodeError, ValueError) as error:
            raise RecordError(f"invalid JSON in {path}: {error}") from error


def _read(path):
    return _read_with_digest(path)[0]


def _mkdirs(root, *parts):
    parent = _dirfd(root)
    try:
        for part in parts:
            try:
                os.mkdir(part, dir_fd=parent)
            except FileExistsError:
                pass
            else:
                os.fsync(parent)
            child = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=parent)
            os.close(parent)
            parent = child
    finally:
        os.close(parent)


def _append(path, record):
    # A hard link publishes fully written bytes in one operation without replacing an existing record.
    parent = _dirfd(path.parent)
    name = ".pending-" + os.urandom(16).hex()
    try:
        descriptor = os.open(name, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600, dir_fd=parent)
        try:
            with os.fdopen(descriptor, "w", encoding="utf-8") as handle:
                json.dump(record, handle, ensure_ascii=False, sort_keys=True, indent=2)
                handle.write("\n")
                handle.flush()
                os.fsync(handle.fileno())
            try:
                os.link(name, path.name, src_dir_fd=parent, dst_dir_fd=parent, follow_symlinks=False)
            except FileExistsError:
                return False
        finally:
            os.unlink(name, dir_fd=parent)
        os.fsync(parent)
        return True
    finally:
        os.close(parent)


def _version_dir(owner, record):
    return owner / DIRECTORY / _token(record["deliverable_id"], "deliverable_id") / _token(record["version"], "version")


def _delegation_owner(owner):
    return owner.parent.parts[-2:] == ("steward", "delegations")


def _version_files(record):
    return PurePosixPath(DIRECTORY, record["deliverable_id"], record["version"], "files")


def _check_location(path, record):
    if (path.parent.parent.name, path.parent.name) != (record["deliverable_id"], record["version"]):
        raise RecordError("manifest identity does not match its location")


def _match_registration(target, record, existing, *, supplied_time):
    if not supplied_time:
        record["recorded_at"] = existing["recorded_at"]
    if record != existing:
        raise RecordError(f"version already exists with different content or metadata: {target}")
    return existing


def _copy_file(source, stage, relative):
    _mkdirs(stage, "files", *relative.parts[:-1])
    destination = stage / "files" / relative
    parent = _dirfd(destination.parent)
    try:
        fd = os.open(destination.name, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o400, dir_fd=parent)
        with os.fdopen(fd, "wb") as handle:
            identity = _identity(source, copy_to=handle)
            handle.flush()
            os.fsync(handle.fileno())
        os.fsync(parent)
        return identity
    finally:
        os.close(parent)


def _delegation_registration(owner, manifest):
    parsed = _manifest(manifest, owner, register=True, verify=False)
    version = _version_dir(owner, parsed)
    target = version / "manifest.json"
    files = _version_files(parsed)
    supplied_time = "recorded_at" in manifest

    def candidate(stage=None):
        copies = {}

        def retain(path):
            relative = path.relative_to(files) if path.is_relative_to(files) else path
            if relative == PurePosixPath("RETURN.md"):
                raise RecordError("use RETURN.md as provenance and a separate file for retained evidence")
            if stage is not None and relative != path:
                raise RecordError("supply owner source paths when registering a new deliverable version")
            if path not in copies:
                copies[path] = (_identity(owner / path) if stage is None
                                else _copy_file(owner / path, stage, relative))
            return files / relative, copies[path]

        return _manifest(parsed, owner, register=True, retain=retain)

    if os.path.lexists(target):
        existing = _manifest(_read(target), owner)
        # Prior registrations keep their exact paths and can still be retried.
        record = (candidate() if PurePosixPath(existing["path"]).is_relative_to(files)
                  else _manifest(parsed, owner, register=True))
        return _match_registration(target, record, existing, supplied_time=supplied_time)

    _mkdirs(owner, DIRECTORY, parsed["deliverable_id"])
    with tempfile.TemporaryDirectory(prefix=".pending-", dir=version.parent) as pending:
        stage = Path(pending)
        record = candidate(stage)
        _refuse_identical(owner, record)
        _append(stage / "manifest.json", record)
        parent = _dirfd(version.parent)
        try:
            # The manifest and files become visible together. An existing version is nonempty.
            try:
                os.rename(stage.name, version.name, src_dir_fd=parent, dst_dir_fd=parent)
            except OSError as error:
                if error.errno not in (errno.EEXIST, errno.ENOTEMPTY):
                    raise
            else:
                os.fsync(parent)
                return record
        finally:
            os.close(parent)
    return _match_registration(target, record, _manifest(_read(target), owner), supplied_time=supplied_time)


def register(owner, manifest, *, runtime_home=None, portfolio=None):
    """Pin the exact payload at this version in the directory that owns it."""
    owner = _directory(owner)
    if runtime_home is not None and not is_portfolio_owner(owner, runtime_home, portfolio=portfolio):
        raise RecordError(f"owner is outside the portfolio discovery layout: {owner}")
    if _delegation_owner(owner):
        return _delegation_registration(owner, manifest)
    record = _manifest(manifest, owner, register=True)
    target = _version_dir(owner, record) / "manifest.json"
    if not os.path.lexists(target):
        _refuse_identical(owner, record)
    _mkdirs(owner, DIRECTORY, record["deliverable_id"], record["version"])
    if _append(target, record):
        return record
    return _match_registration(target, record, _manifest(_read(target), owner),
                               supplied_time="recorded_at" in manifest)


DISPOSITIONS = {"approve", "revise"}
VERDICTS = ("approve", "revise", "rate_only", "feedback_only")
OPERATOR_SOURCES = ("hub", "operator-chat", "operator-file")
SUMMARY_SOURCES = ("owner", "operator")
OWNER_ACTIONS = ("revising", "applied", "declined")


def _partner(record):
    """The operator's answer to "may this be shown at the partner meeting?" for this exact version."""
    if not isinstance(record, dict):
        raise RecordError("partner must be an object")
    _fields(record, ["show", "preview_sha256"], ["summary", "summary_source"])
    if type(record["show"]) is not bool:
        raise RecordError("partner.show must be a boolean")
    if not DIGEST.fullmatch(_text(record["preview_sha256"], "partner.preview_sha256")):
        raise RecordError("partner.preview_sha256 must be a lowercase SHA-256 digest")
    if record["show"]:
        if len(_text(record.get("summary"), "partner.summary")) > PARTNER_SUMMARY_LIMIT:
            raise RecordError(f"partner.summary must be {PARTNER_SUMMARY_LIMIT} characters or fewer")
        if record.get("summary_source") not in SUMMARY_SOURCES:
            raise RecordError("partner.summary_source must be owner (the owner's proposal) or operator (his edit)")
    return dict(record)


def _verdict(record, *, persisted=False):
    required = ["deliverable_id", "version", "sha256", "decision", "source", "ref", "at"]
    if persisted:
        required.extend(("schema_version", "manifest_sha256"))
    _fields(record, required, ("note", "score", "review_scope", "schema_version", "manifest_sha256", "reviewed_sha256", "partner"))
    out = dict(record)
    if "partner" in out:
        out["partner"] = _partner(out["partner"])
    for field in ("deliverable_id", "version"):
        _token(out[field], field)
    if not DIGEST.fullmatch(_text(out["sha256"], "sha256")):
        raise RecordError("sha256 must be a lowercase SHA-256 digest")
    if "manifest_sha256" in out and not DIGEST.fullmatch(_text(out["manifest_sha256"], "manifest_sha256")):
        raise RecordError("manifest_sha256 must be a lowercase SHA-256 digest")
    if "reviewed_sha256" in out and not DIGEST.fullmatch(_text(out["reviewed_sha256"], "reviewed_sha256")):
        raise RecordError("reviewed_sha256 must be a lowercase SHA-256 digest")
    if out["decision"] not in VERDICTS:
        raise RecordError(f"decision must be one of {', '.join(VERDICTS)}")
    if "review_scope" in out and (out["review_scope"] != "review-experience" or out["decision"] in DISPOSITIONS):
        raise RecordError("review-experience feedback cannot change a deliverable's disposition")
    if out["decision"] == "approve" and "manifest_sha256" not in out:
        raise RecordError("approval requires the digest of the manifest the operator reviewed")
    if out["source"] not in OPERATOR_SOURCES:
        raise RecordError(f"source must be one of {', '.join(OPERATOR_SOURCES)}")
    _text(out["ref"], "ref")
    if "note" in out and out["note"] != "":
        _text(out["note"], "note")
    if "score" in out:
        score = out["score"]
        if type(score) not in (int, float) or not 0 <= score <= 10:
            raise RecordError("score must be numeric and between 0 and 10")
    elif out["decision"] == "rate_only":
        raise RecordError("rate_only requires an explicit operator score")
    out["at"] = _timestamp(out["at"], "at")
    out["schema_version"] = SCHEMA
    return out


def _event_name(verdict):
    key = json.dumps([verdict["source"], verdict["ref"]], ensure_ascii=False)
    return hashlib.sha256(key.encode()).hexdigest() + ".json"


def _check_subject(verdict, manifest, manifest_sha256):
    for field in ("deliverable_id", "version", "sha256"):
        if verdict[field] != manifest[field]:
            raise RecordError(f"verdict does not match the manifest {field}")
    if verdict.get("manifest_sha256", manifest_sha256) != manifest_sha256:
        raise RecordError("verdict does not match the exact manifest digest")
    review_files = [manifest, manifest.get("preview", {}),
                    *(part for part in manifest.get("parts", []) if part["role"] == "review-playback")]
    if "reviewed_sha256" in verdict and verdict["reviewed_sha256"] not in {ref.get("sha256") for ref in review_files}:
        raise RecordError("verdict attachment is not a review copy pinned by the manifest")
    if "partner" in verdict and verdict["partner"]["preview_sha256"] != (manifest.get("preview") or manifest)["sha256"]:
        raise RecordError("the partner answer must refer to this version's exact preview")


def record_verdict(owner, verdict):
    """Append an operator decision about exactly one registered version."""
    owner = _directory(owner)
    record = _verdict(verdict)
    target = _version_dir(owner, record) / "manifest.json"
    raw, manifest_sha256 = _read_with_digest(target)
    manifest = _manifest(raw, owner, verify=False)
    _check_location(target, manifest)
    _check_subject(record, manifest, manifest_sha256)
    record["manifest_sha256"] = manifest_sha256
    path = target.parent / "verdicts" / _event_name(record)
    if path.exists() or path.is_symlink():
        if _verdict(_read(path), persisted=True) == record:
            return record
        raise RecordError(f"operator source reference already recorded with different content: {path}")
    if record["decision"] == "approve":
        _manifest(_located(raw, _relocations(target.parent, manifest, [])), owner)
    _mkdirs(target.parent, "verdicts")
    if _append(path, record):
        return record
    if _verdict(_read(path), persisted=True) != record:
        raise RecordError(f"operator source reference already recorded with different content: {path}")
    return record


def _owner_disposition(record, *, persisted=False):
    """What the owner did about an operator verdict: revising (with a due date), applied, or declined."""
    required = ["deliverable_id", "version", "verdict_ref", "action", "owner", "note", "at"]
    if persisted:
        required.append("schema_version")
    _fields(record, required, ("due", "schema_version"))
    out = dict(record)
    for field in ("deliverable_id", "version"):
        _token(out[field], field)
    for field in ("verdict_ref", "owner", "note"):
        _text(out[field], field)
    if out["action"] not in OWNER_ACTIONS:
        raise RecordError(f"action must be one of {', '.join(OWNER_ACTIONS)}")
    if out["action"] == "revising":
        if "due" not in out:
            raise RecordError("revising needs due: the date the revised version will be registered")
        _day(out["due"])
    elif "due" in out:
        raise RecordError("only revising carries a due date")
    out["at"] = _timestamp(out["at"], "at")
    out["schema_version"] = SCHEMA
    return out


def _disposition_name(record):
    key = json.dumps([record["verdict_ref"], record["action"], record["at"]], ensure_ascii=False)
    return hashlib.sha256(key.encode()).hexdigest() + ".json"


def record_disposition(owner, disposition):
    """Append the owner's disposition of one operator verdict on exactly one registered version."""
    owner = _directory(owner)
    record = _owner_disposition(disposition)
    target = _version_dir(owner, record) / "manifest.json"
    manifest = _manifest(_read(target), owner, verify=False)
    _check_location(target, manifest)
    verdicts = target.parent / "verdicts"
    refs = set()
    if verdicts.is_dir():
        refs = {_verdict(_read(event), persisted=True)["ref"] for event in _children(verdicts, [], directories=False)}
    if record["verdict_ref"] not in refs:
        raise RecordError("verdict_ref must name an operator verdict recorded on this exact version")
    path = target.parent / "dispositions" / _disposition_name(record)
    _mkdirs(target.parent, "dispositions")
    if _append(path, record) or _owner_disposition(_read(path), persisted=True) == record:
        return record
    raise RecordError(f"owner disposition already recorded with different content: {path}")


def _relocation(record, *, persisted=False):
    """Where an owner moved pinned files inside itself: every path at or under `from` now lives under `to`."""
    required = ["deliverable_id", "version", "from", "to", "by", "note", "at"]
    if persisted:
        required.append("schema_version")
    _fields(record, required, ("schema_version",))
    out = dict(record)
    for field in ("deliverable_id", "version"):
        _token(out[field], field)
    for field in ("by", "note"):
        _text(out[field], field)
    _relocation_paths(out["from"], out["to"])
    out["at"] = _timestamp(out["at"], "at")
    out["schema_version"] = SCHEMA
    return out


def _relocation_paths(source, target):
    source, target = _relative(source), _relative(target)
    if target.is_relative_to(source) or source.is_relative_to(target):
        raise RecordError("relocation source and target must be separate paths")
    return source, target


def _relocation_name(record):
    key = json.dumps([record["from"], record["to"], record["at"]], ensure_ascii=False)
    return hashlib.sha256(key.encode()).hexdigest() + ".json"


def _moved(path, relocations):
    current = PurePosixPath(path)
    for event in relocations:
        source = PurePosixPath(event["from"])
        if current.is_relative_to(source):
            current = PurePosixPath(event["to"], current.relative_to(source))
    return current.as_posix()


def _located(manifest, relocations):
    """The manifest with each pinned path (and a path-like provenance ref) where its relocations put the file now.

    The recorded manifest bytes never change, so its digest, verdicts and dispositions stay valid."""
    if not relocations:
        return manifest
    out = dict(manifest, path=_moved(manifest["path"], relocations))
    out["provenance"] = dict(manifest["provenance"], ref=_moved(manifest["provenance"]["ref"], relocations))
    for field in ("preview", "evidence"):
        if field in manifest:
            out[field] = dict(manifest[field], path=_moved(manifest[field]["path"], relocations))
    if "parts" in manifest:
        out["parts"] = [dict(part, path=_moved(part["path"], relocations)) for part in manifest["parts"]]
    return out


def _relocations(version, manifest, issues):
    directory = version / "relocations"
    events = []
    if directory.exists() or directory.is_symlink():
        for event in _children(directory, issues, directories=False):
            try:
                relocation = _relocation(_read(event), persisted=True)
                if ((relocation["deliverable_id"], relocation["version"]) != (manifest["deliverable_id"], manifest["version"])
                        or event.name != _relocation_name(relocation)):
                    raise RecordError("relocation does not match its version or its location")
                events.append(relocation)
            except (OSError, RuntimeError, RecordError) as error:
                _issue(issues, "invalid_relocation", event, error)
    return sorted(events, key=lambda event: _instant(event["at"], "at"))


def _pinned(manifest):
    """Every file reference the manifest pins."""
    return [manifest, *manifest.get("parts", []), *(manifest[field] for field in ("preview", "evidence") if field in manifest)]


def relocate(owner, source, target, *, by, note, at=None, move=None):
    """Move a file or folder that registered versions pin to another path inside the same owner, keeping the records.

    Each affected version gets one relocation event; its manifest, verdicts and dispositions keep their exact bytes,
    so digests, review history and `<id>@<version>` references still resolve, and scans report the new locations.
    `move(source_path, target_path)` performs the move (default: a rename); a caller that also rewrites links in
    documents passes its own mover. Running the same relocation again after an interruption completes it."""
    owner = _directory(owner)
    origin, destination = _relocation_paths(source, target)
    request = {"from": origin.as_posix(), "to": destination.as_posix(), "by": by, "note": note,
               "at": _timestamp(at, "at") if at is not None else _now()}
    old, new = owner / origin, owner / destination
    affected = [entry for entry in scan(owner, recursive=False)["entries"]
                if any(PurePosixPath(ref["path"]).is_relative_to(origin) for ref in _pinned(entry["manifest"]))]
    moved = False
    if os.path.lexists(old):
        if os.path.lexists(new):
            raise RecordError(f"the target already exists: {new}")
        if old.is_symlink() or Path(os.path.realpath(old)) != old:
            raise RecordError(f"the source must be a canonical path without symlinks: {old}")
        if not affected:
            raise RecordError(f"no registered version pins a file under {origin}; move it without a relocation record")
        broken = [entry["manifest_path"] for entry in affected if entry["status"] != "verified"]
        if broken:
            raise RecordError(f"repair these records before relocating (their files do not verify): {', '.join(broken)}")
        if old.is_dir() and any(DIRECTORY in names for _, names, _ in os.walk(old, followlinks=False)):
            raise RecordError(f"{old} holds its own deliverable records; relocate that owner's files instead")
        _mkdirs(owner, *destination.parent.parts)
        (move or os.rename)(old, new)
        moved = True
    elif not os.path.lexists(new) or not affected:
        raise RecordError(f"nothing to relocate: {old} does not exist and no version still pins it")
    for entry in affected:
        manifest, version = entry["manifest"], Path(entry["manifest_path"]).parent
        event = _relocation({**request, "deliverable_id": manifest["deliverable_id"], "version": manifest["version"]})
        for ref in _pinned(_located(manifest, [event])):
            _ref({key: ref[key] for key in ("path", "bytes", "sha256")}, owner)
        _mkdirs(version, "relocations")
        path = version / "relocations" / _relocation_name(event)
        if not _append(path, event) and _relocation(_read(path), persisted=True) != event:
            raise RecordError(f"relocation already recorded with different content: {path}")
    return {**request, "moved": moved,
            "versions": [{"deliverable_id": entry["manifest"]["deliverable_id"], "version": entry["manifest"]["version"],
                          "manifest_path": entry["manifest_path"]} for entry in affected]}


def _identical_version(owner, record):
    """Another version of this deliverable in the same owner with the same primary bytes, if any."""
    family = owner / DIRECTORY / record["deliverable_id"]
    if not family.is_dir():
        return None
    for other in sorted(family.iterdir()):
        target = other / "manifest.json"
        if other.name == record["version"] or other.name.startswith(".") or not target.is_file():
            continue
        try:
            if _read(target).get("sha256") == record["sha256"]:
                return other.name
        except (OSError, RecordError):
            continue
    return None


def _refuse_identical(owner, record):
    same = _identical_version(owner, record)
    if same:
        raise RecordError(f"these bytes are already {record['deliverable_id']}@{same}; one file is one version. "
                          f"Reuse {same}, or change the file before registering a new version")


def _issue(issues, code, path, error):
    issues.append({"code": code, "path": str(path), "message": str(error)})


def _record_directories(root, issues, recursive):
    if not root.exists() and not root.is_symlink():
        _issue(issues, "missing_root", root, "configured discovery root is missing")
        return
    try:
        _directory(root)
    except (OSError, RuntimeError, RecordError) as error:
        _issue(issues, "invalid_root", root, error)
        return
    if set(root.parts) & SKIP_DIRECTORIES:
        _issue(issues, "excluded_root", root, "configured discovery root is a backup or generated directory")
        return
    if not recursive:
        candidate = root / DIRECTORY
        if candidate.exists() or candidate.is_symlink():
            yield candidate
        return

    def log_error(error):
        _issue(issues, "unreadable_directory", error.filename, error)

    for parent, directories, files in os.walk(root, topdown=True, followlinks=False, onerror=log_error):
        owner = Path(parent)
        if DIRECTORY in directories or DIRECTORY in files:
            yield owner / DIRECTORY
        directories[:] = sorted(
            name for name in directories
            if name != DIRECTORY and name not in SKIP_DIRECTORIES and not (owner / name).is_symlink()
        )


def _children(directory, issues, *, directories):
    try:
        children = sorted(_directory(directory).iterdir())
    except (OSError, RuntimeError, RecordError) as error:
        _issue(issues, "invalid_record_directory", directory, error)
        return
    for child in children:
        if child.name.startswith(".pending-"):
            continue
        if child.is_symlink() or (directories and not child.is_dir()) or (not directories and not child.is_file()):
            _issue(issues, "unexpected_record_path", child, "expected a canonical record directory or file")
            continue
        yield child


def _verify_ref(owner, reference, issues, code, files):
    path = owner / reference["path"]
    try:
        _ref(reference, owner, files=files)
        return "verified", str(path)
    except FileNotFoundError as error:
        _issue(issues, code + "_missing", path, error)
        return "missing", None
    except (OSError, RuntimeError, RecordError) as error:
        _issue(issues, code + "_invalid", path, error)
        return "invalid", None


def _scan_entry(path, owner, issues):
    try:
        raw, manifest_sha256 = _read_with_digest(path)
        manifest = _manifest(raw, owner, verify=False)
        _check_location(path, manifest)
    except (OSError, RuntimeError, RecordError) as error:
        _issue(issues, "invalid_manifest", path, error)
        return None
    relocations = _relocations(path.parent, manifest, issues)
    manifest = _located(manifest, relocations)

    fields = ("path", "bytes", "sha256")
    files = _version_files(manifest)
    status, _ = _verify_ref(owner, {key: manifest[key] for key in fields}, issues, "artifact", files)
    for part in manifest.get("parts", []):
        part_status, _ = _verify_ref(owner, {key: part[key] for key in fields}, issues, "package_part", files)
        if status == "verified" and part_status != "verified":
            status = part_status
    preview_path = None
    if "preview" in manifest:
        preview_status, preview_path = _verify_ref(owner, manifest["preview"], issues, "preview", files)
        if status == "verified" and preview_status != "verified":
            status = preview_status
    evidence_path = None
    if "evidence" in manifest:
        evidence_status, evidence_path = _verify_ref(owner, manifest["evidence"], issues, "evidence", files)
        if status == "verified" and evidence_status != "verified":
            status = evidence_status

    verdicts = []
    verdict_directory = path.parent / "verdicts"
    verdict_issues = len(issues)
    if verdict_directory.exists() or verdict_directory.is_symlink():
        for event in _children(verdict_directory, issues, directories=False):
            try:
                verdict = _verdict(_read(event), persisted=True)
                _check_subject(verdict, manifest, manifest_sha256)
                if event.name != _event_name(verdict):
                    raise RecordError("verdict provenance does not match its location")
                verdicts.append(verdict)
            except (OSError, RuntimeError, RecordError) as error:
                _issue(issues, "invalid_verdict", event, error)
    verdicts_valid = len(issues) == verdict_issues
    dispositions = []
    disposition_directory = path.parent / "dispositions"
    if disposition_directory.exists() or disposition_directory.is_symlink():
        refs = {event["ref"] for event in verdicts}
        for event in _children(disposition_directory, issues, directories=False):
            try:
                disposition = _owner_disposition(_read(event), persisted=True)
                if (disposition["deliverable_id"], disposition["version"]) != (manifest["deliverable_id"], manifest["version"]):
                    raise RecordError("owner disposition does not match its version")
                if disposition["verdict_ref"] not in refs or event.name != _disposition_name(disposition):
                    raise RecordError("owner disposition does not match a verdict on this version or its location")
                dispositions.append(disposition)
            except (OSError, RuntimeError, RecordError) as error:
                _issue(issues, "invalid_disposition", event, error)
    decisions_at = {}
    for event in verdicts:
        if event["decision"] in DISPOSITIONS:
            decisions_at.setdefault(event["at"], set()).add(event["decision"])
    for at, decisions in decisions_at.items():
        if len(decisions) > 1:
            _issue(issues, "conflicting_verdicts", verdict_directory, f"different operator verdicts at {at}")
    return {
        "manifest": manifest,
        "relocations": relocations,
        "verdicts": sorted(verdicts, key=lambda event: (_instant(event["at"], "at"), event["source"], event["ref"])),
        "verdicts_valid": verdicts_valid,
        "dispositions": sorted(dispositions, key=lambda event: _instant(event["at"], "at")),
        "owner": str(owner),
        "manifest_path": str(path),
        "manifest_sha256": manifest_sha256,
        "path": str(owner / manifest["path"]),
        "status": status,
        "preview_path": preview_path,
        "evidence_path": evidence_path,
    }


def owner_roots(runtime_home, *, portfolio=None):
    """Canonical owner trees for the portfolio's offline discovery."""
    host = Path(runtime_home).expanduser()
    portfolio = Path(portfolio).expanduser() if portfolio is not None else host / "portfolio"
    return (host / "research" / "topics", portfolio / "pages", portfolio / "steward" / "delegations")


def _owner_children(container):
    if not container.is_dir() or container.is_symlink():
        return []
    return sorted(
        path for path in container.iterdir()
        if not path.name.startswith(".") and path.name not in SKIP_DIRECTORIES
        and path.is_dir() and not path.is_symlink()
    )


def is_portfolio_owner(owner, runtime_home, *, portfolio=None):
    """Check whether a proposed owner is in the portfolio's discovery layout."""
    try:
        owner = _directory(owner)
    except (OSError, RuntimeError, RecordError):
        return False
    for index, root in enumerate(owner_roots(runtime_home, portfolio=portfolio)):
        root = Path(os.path.abspath(root))
        if owner.is_relative_to(root):
            parts = owner.relative_to(root).parts
            if set(owner.parts) & SKIP_DIRECTORIES or any(part.startswith(".") for part in parts):
                return False
            return len(parts) <= 1 or (index == 0 and len(parts) == 3 and parts[1] in ("runs", "work", "support"))
    return False


def scan_portfolio(runtime_home, *, portfolio=None, extra_owners=()):
    """Scan topic, run, support, page and steward-delegation owner homes."""
    topics, pages, delegations = owner_roots(runtime_home, portfolio=portfolio)
    candidates = [*_owner_children(pages), *_owner_children(delegations)]
    for topic in _owner_children(topics):
        candidates.append(topic)
        for group in ("runs", "work", "support"):
            candidates.extend(_owner_children(topic / group))
    owners = [topics, pages, delegations, *extra_owners]
    owners.extend(path for path in candidates if os.path.lexists(path / DIRECTORY))
    return scan(owners, recursive=False)


def _pending_version(path):
    if os.path.lexists(path):
        return False
    try:
        children = list(path.parent.iterdir())
        recent = dt.datetime.now(dt.timezone.utc).timestamp() - 60
        return bool(children) and all(child.name.startswith(".pending-") and child.stat().st_mtime >= recent
                                      for child in children)
    except OSError:
        return False


def scan(roots, *, recursive=True):
    """Discover canonical facts and report errors without repairing or rewriting anything."""
    if isinstance(roots, (str, os.PathLike)):
        roots = (roots,)
    issues = []
    entries = []
    records = set()
    for root in sorted({Path(os.path.abspath(os.path.expanduser(root))) for root in roots}):
        records.update(_record_directories(root, issues, recursive))
    versions = {}
    events = {}
    for directory in sorted(records):
        for identity in _children(directory, issues, directories=True):
            for version in _children(identity, issues, directories=True):
                path = version / "manifest.json"
                # A registration creates the directory before atomically publishing its manifest.
                if _pending_version(path):
                    continue
                entry = _scan_entry(path, directory.parent, issues)
                if entry is None:
                    continue
                entries.append(entry)
                manifest = entry["manifest"]
                versions.setdefault((manifest["deliverable_id"], manifest["version"]), []).append(entry)
                for event in entry["verdicts"]:
                    events.setdefault((event["source"], event["ref"]), []).append(entry)
    for group in versions.values():
        if len(group) > 1:
            for entry in group:
                entry["status"] = "duplicate"
                _issue(issues, "duplicate_version", entry["manifest_path"], "version occurs in several owner directories")
    same_bytes = {}
    for entry in entries:
        manifest = entry["manifest"]
        same_bytes.setdefault((entry["owner"], manifest["deliverable_id"], manifest["sha256"]), []).append(manifest["version"])
    for entry in entries:
        manifest = entry["manifest"]
        others = [v for v in same_bytes[(entry["owner"], manifest["deliverable_id"], manifest["sha256"])] if v != manifest["version"]]
        if others:
            _issue(issues, "identical_versions", entry["manifest_path"],
                   f"same bytes as version {', '.join(sorted(others))}; keep one version")
    for group in events.values():
        if len(group) > 1:
            for entry in group:
                entry["verdicts_valid"] = False
                _issue(issues, "duplicate_verdict_source", entry["manifest_path"], "operator source used for several versions")
    return {"entries": entries, "issues": sorted(issues, key=lambda issue: (issue["path"], issue["code"], issue["message"]))}


def effective_verdict(entry, as_of=None, *, disposition_only=False):
    """Return a version's latest unambiguous operator verdict at a cutoff."""
    if entry["status"] != "verified" or not entry["verdicts_valid"]:
        return None
    cutoff = _instant(as_of, "as_of") if as_of is not None else dt.datetime.max.replace(tzinfo=dt.timezone.utc)
    events = [event for event in entry["verdicts"] if _instant(event["at"], "at") <= cutoff]
    dispositions = [event for event in events if event["decision"] in DISPOSITIONS]
    if dispositions:
        latest = dispositions[-1]
        if any(event["at"] == latest["at"] and event["decision"] != latest["decision"] for event in dispositions):
            return None
    visible = dispositions if disposition_only else events
    return visible[-1] if visible else None


def _preview_mime(path):
    try:
        with _open_read(Path(path)) as handle:
            magic = handle.read(16)
    except (OSError, RecordError):
        return None
    if magic.startswith(b"\x89PNG\r\n\x1a\n"):
        return "image/png"
    if magic.startswith(b"\xff\xd8\xff"):
        return "image/jpeg"
    if magic.startswith((b"GIF87a", b"GIF89a")):
        return "image/gif"
    if magic.startswith(b"RIFF") and magic[8:12] == b"WEBP":
        return "image/webp"
    if magic.startswith(b"%PDF-"):
        return "application/pdf"
    if magic[4:8] == b"ftyp" and magic[8:12] in (
        b"isom", b"iso2", b"iso4", b"iso5", b"iso6", b"mp41", b"mp42", b"M4V ", b"avc1",
    ):
        return "video/mp4"
    return None


def partner_choice(entry, as_of=None):
    """The latest operator answer about showing this exact version at the partner meeting, or None."""
    if entry["status"] != "verified" or not entry["verdicts_valid"]:
        return None
    cutoff = _instant(as_of, "as_of") if as_of is not None else dt.datetime.max.replace(tzinfo=dt.timezone.utc)
    answers = [event for event in entry["verdicts"] if "partner" in event and _instant(event["at"], "at") <= cutoff]
    if not answers or any(event["at"] == answers[-1]["at"] and event["partner"] != answers[-1]["partner"] for event in answers):
        return None
    return answers[-1]


def partner_entries(result, as_of=None, *, start=None, end=None):
    """Versions the operator said may be shown, with the summary he accepted and intact preview bytes."""
    first = _day(start) if start is not None else dt.date.min
    last = _day(end) if end is not None else dt.date.max
    selected = {}
    for entry in result["entries"]:
        manifest = entry["manifest"]
        if not first <= _day(manifest["at"]) <= last:
            continue
        verdict = partner_choice(entry, as_of)
        if verdict is None or not verdict["partner"]["show"]:
            continue
        if "preview" in manifest:
            preview_path = entry["preview_path"]
            preview = manifest["preview"]
        else:
            preview_path = entry["path"]
            preview = {key: manifest[key] for key in ("path", "bytes", "sha256")}
        mime = _preview_mime(preview_path) if preview_path else None
        if not mime or preview["sha256"] != verdict["partner"]["preview_sha256"]:
            continue
        deliverable_id = manifest["deliverable_id"]
        order = (_instant(verdict["at"], "at"), _day(manifest["at"]), manifest["version"])
        if deliverable_id not in selected or order > selected[deliverable_id][0]:
            selected[deliverable_id] = (order, {
                **entry,
                "preview_path": preview_path,
                "partner_preview": {**preview, "mime": mime},
                "partner_verdict": verdict,
                "partner_summary": verdict["partner"]["summary"],
            })
    return [selected[key][1] for key in sorted(selected)]


def _cli(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for action in ("register", "verdict", "dispose"):
        change = commands.add_parser(action)
        change.add_argument("--owner", required=True)
        change.add_argument("--record", required=True, help="JSON input file or - for stdin")
        if action == "register":
            change.add_argument("--runtime-home", help="require an owner visible to this portfolio's discovery")
    move = commands.add_parser("relocate", help="move pinned files inside their owner and keep the records")
    move.add_argument("--owner", required=True)
    move.add_argument("--from", dest="source", required=True, help="owner-relative file or folder that versions pin")
    move.add_argument("--to", dest="target", required=True, help="owner-relative new path (must not exist)")
    move.add_argument("--by", required=True, help="who moved it")
    move.add_argument("--note", required=True, help="why, in one line")
    for action in ("scan", "audit"):
        read = commands.add_parser(action)
        scope = read.add_mutually_exclusive_group(required=True)
        scope.add_argument("--root", action="append", help="owner tree to scan recursively, repeat for more trees")
        scope.add_argument("--runtime-home", help="runtime home with the canonical portfolio owner layout")
    args = parser.parse_args(argv)
    try:
        if args.command == "relocate":
            result = relocate(args.owner, args.source, args.target, by=args.by, note=args.note)
        elif args.command in ("scan", "audit"):
            result = scan_portfolio(args.runtime_home) if args.runtime_home is not None else scan(args.root)
        else:
            source = sys.stdin if args.record == "-" else open(args.record, encoding="utf-8")
            try:
                record = json.load(source, object_pairs_hook=_unique_keys)
            finally:
                if source is not sys.stdin:
                    source.close()
            if args.command == "register":
                result = register(args.owner, record, runtime_home=args.runtime_home)
            elif args.command == "dispose":
                result = record_disposition(args.owner, record)
            else:
                result = record_verdict(args.owner, record)
    except (OSError, RuntimeError, ValueError) as error:
        print(error, file=sys.stderr)
        return 1
    print(json.dumps(result, ensure_ascii=False, sort_keys=True, indent=2))
    return 2 if args.command == "audit" and result["issues"] else 0


if __name__ == "__main__":
    sys.exit(_cli())
