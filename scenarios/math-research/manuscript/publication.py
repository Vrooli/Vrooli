#!/usr/bin/env python3
"""Prepare and audit the reviewed portion of a Math Research manuscript package."""

import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import shlex
import subprocess
from tempfile import TemporaryDirectory
from urllib.parse import quote, urlsplit
from zipfile import BadZipFile, ZipFile

from build import SUPPORT_BUNDLE, build


EVIDENCE_KINDS = {"manuscript", "formal_proof", "exact_computation", "simulation"}
ACCEPTED = "PEER_REVIEW_VERDICT_ACCEPTED"
MANUSCRIPT_ASSESSMENTS = ("Method attribution", "Novelty scope")
REPLAY_ASSESSMENTS = ("Central replay coverage", "Replay portability")
KEY = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.:-]*")
DIGEST = re.compile(r"[0-9a-f]{64}")
THEOREM = re.compile(r"[\w.']+")
CLAIM_ENVIRONMENTS = {"theorem", "lemma", "proposition", "corollary", "conjecture"}
GENERATED = ("publication.tex", "verification.tex")
LABEL = re.compile(r"\\label\s*\{([^{}]+)\}")
TEX_COMMENT = re.compile(r"(?<!\\)%[^\n]*")
LATEX_ESCAPES = {
    "\\": r"\textbackslash{}", "{": r"\{", "}": r"\}", "%": r"\%",
    "&": r"\&", "#": r"\#", "_": r"\_", "$": r"\$",
    "~": r"\textasciitilde{}", "^": r"\textasciicircum{}",
}


def digest(data):
    return hashlib.sha256(data).hexdigest()


def json_bytes(value):
    return (json.dumps(value, indent=2, sort_keys=True, ensure_ascii=False) + "\n").encode()


def text(value, description):
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{description} must be nonempty text")
    return value.strip()


def identifier(value, description):
    value = text(value, description)
    if not KEY.fullmatch(value):
        raise ValueError(f"invalid {description}: {value!r}")
    return value


def require_digest(value, description):
    if not isinstance(value, str) or not DIGEST.fullmatch(value):
        raise ValueError(f"invalid SHA-256 for {description}")
    return value


def https_url(value, description):
    value = text(value, description)
    parsed = urlsplit(value)
    if parsed.scheme != "https" or not parsed.hostname or parsed.username is not None or any(c.isspace() for c in value):
        raise ValueError(f"{description} requires an HTTPS URL")
    return value


def source_location(value):
    parsed = urlsplit(value)
    return parsed.netloc.casefold(), parsed.path.rstrip("/"), parsed.query


def archive_path(value, folders):
    value = text(value, "artifact path")
    path = PurePosixPath(value)
    if (not path.parts or len(path.parts) < 2 or path.parts[0] not in folders or value != path.as_posix()
            or any(part.startswith(".") for part in path.parts)
            or any(c in value for c in "\\\r\n")):
        raise ValueError(f"invalid archive artifact path: {value!r}")
    return value


def require_file(root, name):
    path = root / name
    if path.is_symlink() or not path.is_file():
        raise ValueError(f"archive artifact is missing: {name}")
    return path


def list_of(value, description):
    if not isinstance(value, list):
        raise ValueError(f"{description} must be a list")
    return value


def unique(values, description):
    if len(set(values)) != len(values):
        raise ValueError(f"duplicate {description}")
    return values


def read_spec(path):
    def object_pairs(pairs):
        unique([key for key, _ in pairs], "publication JSON field")
        return dict(pairs)

    spec = json.loads(path.read_bytes(), object_pairs_hook=object_pairs)
    if spec["format_version"] != 1:
        raise ValueError("unsupported publication manifest version")
    if "replay_delivery" in spec and spec["replay_delivery"] != "embedded_pdf":
        raise ValueError("unsupported publication replay_delivery; use embedded_pdf for a PDF attachment")
    return spec


def source_inventory(source):
    def files(directory):
        for path in sorted(directory.iterdir()):
            if path.name.startswith("."):
                continue
            if path.is_dir() and not path.is_symlink():
                yield from files(path)
            else:
                if path.is_symlink() or not path.is_file():
                    raise ValueError(f"expected a regular manuscript file at {path}")
                yield path
    return {
        path.relative_to(source.parent).as_posix(): digest(path.read_bytes())
        for path in files(source.parent)
    }


def canonical_draft(source, spec, artifacts):
    return json_bytes({
        "entry_point": source.name,
        "manuscript": source_inventory(source),
        "publication": spec,
        "claim_artifacts": artifacts,
    })


def revision_inputs(source, spec, artifacts, inputs, proof, proof_target):
    draft = canonical_draft(source, spec, artifacts)
    target = proof_target if proof else json_bytes(inputs)
    pins = {"draft_sha256": digest(draft), "target_sha256": digest(target)}
    if proof and pins["target_sha256"] != require_digest(proof["receipt"]["target_sha256"], "portable proof target"):
        raise ValueError("portable proof target does not match the receipt SHA-256")
    return pins, draft, target


def local_inputs(spec, replay_name):
    paths = [archive_path(path, {"evidence"}) for path in list_of(spec["replay_inputs"], "replay_inputs")]
    return unique([replay_name, *paths], "replay input path")


def claim_artifacts(spec):
    artifacts = {archive_path(path, {"manuscript", "proof", "evidence"})
                 for item in list_of(spec["claims"], "claims")
                 for path in list_of(item["artifacts"], "claim artifacts")}
    if spec.get("replay_setup"):
        artifacts.add(archive_path(spec["replay_setup"], {"evidence"}))
    return sorted(artifacts)


def uncommented(path):
    return TEX_COMMENT.sub("", path.read_text(encoding="utf-8"))


def manuscript_scope(source):
    """Find the claim environments and bibliography entries of literal local inputs."""
    claim_labels = {}
    bibliography = {}
    visited = set()
    bodies = []

    def visit(path):
        if path in visited:
            return
        visited.add(path)
        body = uncommented(path)
        bodies.append((path, body))
        for name in re.findall(r"\\(?:input|include)\s*\{([^{}]+)\}", body):
            child = Path(name)
            if not child.suffix:
                child = child.with_suffix(".tex")
            child = (source.parent / child).resolve()
            if child.is_relative_to(source.parent) and child.is_file():
                visit(child)

    visit(source)
    environments = CLAIM_ENVIRONMENTS | {
        name for _, body in bodies for name, title in
        re.findall(r"\\newtheorem\*?\s*\{([\w*]+)\}(?:\[[^\]]+\])?\s*\{([^{}]+)\}", body)
        if title.casefold() in CLAIM_ENVIRONMENTS
    }
    scope = "|".join(re.escape(name) for name in sorted(environments))
    environment = re.compile(r"\\begin\{(" + scope + r")\}(.*?)\\end\{\1\}", re.DOTALL)
    bibitem = re.compile(r"\\bibitem(?:\[[^\]]*\])?\s*\{([^{}]+)\}(.*?)(?=\\bibitem|\\end\{thebibliography\})", re.DOTALL)
    for path, body in bodies:
        for match in environment.finditer(body):
            labels = LABEL.findall(match[2])
            if not labels:
                raise ValueError(f"unlabelled {match[1]} in {path.name}; add a claim label")
            label = identifier(labels[0], "statement label")
            if label in claim_labels:
                raise ValueError(f"duplicate statement label: {label}")
            claim_labels[label] = {
                "environment": match[1],
                "path": f"manuscript/{path.relative_to(source.parent).as_posix()}",
                "sha256": digest(match.group().encode()),
            }
        for key, entry in bibitem.findall(body):
            bibliography[key] = entry
        for names in re.findall(r"\\(?:bibliography|addbibresource)\s*\{([^{}]+)\}", body):
            for name in names.split(","):
                filename = (source.parent / name.strip()).resolve()
                if not filename.suffix:
                    filename = filename.with_suffix(".bib")
                if filename.is_relative_to(source.parent) and filename.is_file():
                    entries = re.split(r"@[\w-]+\s*[({]\s*([^,{}\s]+)\s*,", uncommented(filename))
                    bibliography.update(zip(entries[1::2], entries[2::2]))
    return claim_labels, bibliography


def exact_keys(actual, expected, description):
    missing = sorted(set(expected) - set(actual))
    extra = sorted(set(actual) - set(expected))
    if missing or extra:
        raise ValueError(f"{description} differs (missing: {', '.join(missing) or 'none'}; extra: {', '.join(extra) or 'none'})")


def command_result(command, cwd, timeout=300):
    result = subprocess.run(command, cwd=cwd, capture_output=True, text=True, errors="replace", timeout=timeout)
    if result.returncode:
        error = result.stderr.strip() or result.stdout.strip()
        raise ValueError(f"{Path(command[0]).name} exited with status {result.returncode}.\n{error}")
    return result


def cli_json(cli, arguments, cwd):
    return json.loads(command_result([*cli, *arguments, "--json"], cwd).stdout)


def pages(cli, arguments, cursor_field, item_field, cwd):
    result = cli_json(cli, arguments, cwd)
    items = list(result.get(item_field, []))
    cursor = result.get(cursor_field)
    seen = set()
    while cursor:
        if cursor in seen:
            raise ValueError(f"Math Research repeated a pagination cursor: {cursor}")
        seen.add(cursor)
        page = cli_json(cli, [*arguments, "--after", cursor], cwd)
        items.extend(page.get(item_field, []))
        cursor = page.get(cursor_field)
    return result, items


def read_review(cli, root, claim_id, kind, pins, reviewed_sources, checker_source):
    query = [
        "claim", "peer-reviews", claim_id,
        "--target-sha256", pins["target_sha256"], "--draft-sha256", pins["draft_sha256"],
    ]
    result, reviews = pages(cli, query, "next_after_review_id", "reviews", root)
    claim = result["claim"]
    if claim["claim_id"] != claim_id:
        raise ValueError(f"claim reader returned a different claim for {claim_id}")
    evidence_kind = f"PEER_REVIEW_EVIDENCE_KIND_{kind.upper()}"
    dispositions = {item["evidence_kind"]: item["verdict"] for item in result.get("dispositions", [])}
    if dispositions.get(evidence_kind) != ACCEPTED:
        raise ValueError(f"{claim_id} has no current accepted {kind} review for this target and draft")
    active = [review for review in reviews if review.get("current") and review["input"]["evidence_kind"] == evidence_kind]
    if not active:
        raise ValueError(f"accepted {kind} review records are missing for {claim_id}")
    for review in active:
        value = review["input"]
        if (value["claim_id"] != claim_id or value["verdict"] != ACCEPTED or
                any(value[key] != pin for key, pin in pins.items()) or
                any(finding["resolution"] != "PEER_REVIEW_FINDING_RESOLUTION_RESOLVED"
                    for finding in value.get("findings", []))):
            raise ValueError(f"current review {review['review_id']} does not accept the exact {kind} revision")
    assessed = [review for review in active if has_publication_assessment(
        review["input"].get("coverage_limits", ""), kind, reviewed_sources, checker_source)]
    if not assessed:
        raise ValueError(f"{claim_id} has no accepted {kind} review with a complete publication assessment for this target and draft")
    return claim, assessed


def has_publication_assessment(limits, kind, reviewed_sources, checker_source):
    _, heading, details = limits.rpartition("\n\nPublication assessment\n")
    labels = MANUSCRIPT_ASSESSMENTS if kind == "manuscript" else MANUSCRIPT_ASSESSMENTS + REPLAY_ASSESSMENTS
    lines = details.splitlines()
    if not heading or len(lines) != len(labels):
        return False
    for label, line in zip(labels, lines):
        marker = f"- {label} (supported) "
        if not line.startswith(marker):
            return False
        evidence = line[len(marker):]
        try:
            paths, end = json.JSONDecoder().raw_decode(evidence)
        except ValueError:
            return False
        if (not isinstance(paths, list) or not 1 <= len(paths) <= 4
                or not all(isinstance(path, str) and path in reviewed_sources for path in paths)
                or len(set(paths)) != len(paths)
                or not evidence[end:].startswith(" — ") or not evidence[end + 3:].strip()):
            return False
        if label != "Replay portability" and not any(path.startswith("manuscript/") for path in paths):
            return False
        if label in REPLAY_ASSESSMENTS and checker_source not in paths:
            return False
    return True


def checked_replay(cli, root, claim_id, kind, replay_id, inputs):
    _, records = pages(cli, ["claim", "get", claim_id], "next_after_replay_id", "replays", root)
    replay = next((item for item in records if item["replay_id"] == replay_id), None)
    if replay is None:
        raise ValueError(f"reviewed replay {replay_id} is missing for {claim_id}")
    record = replay["input"]
    if (record["claim_id"] != claim_id or record["kind"] != f"RESEARCH_REPLAY_KIND_{kind.upper()}" or
            record["outcome"] != "RESEARCH_REPLAY_OUTCOME_PASSED"):
        raise ValueError(f"{replay_id} does not record a passed {kind} replay for {claim_id}")
    recorded = {item["sha256"] for item in record["artifacts"]}
    if not set(inputs.values()) <= recorded:
        raise ValueError(f"{replay_id} does not bind each packaged replay input")
    require_digest(record["checker_sha256"], f"{replay_id} checker")
    return replay


def theorem_names(root, entries, artifacts, proof):
    theorems = []
    for entry in list_of(entries, "theorems"):
        name = text(entry["name"], "theorem name")
        if not THEOREM.fullmatch(name):
            raise ValueError(f"invalid Lean theorem name: {name!r}")
        path = archive_path(entry["artifact"], {"proof", "evidence"})
        if path not in artifacts or not path.endswith(".lean"):
            raise ValueError(f"theorem {name} requires a packaged Lean artifact: {path}")
        if not (proof and path == "proof/Proof.lean" and name == "MathResearchAudit.result"):
            module = re.sub(r"/\-.*?\-/|--[^\n]*", "", require_file(root, path).read_text(encoding="utf-8"), flags=re.DOTALL)
            qualifier, _, base = name.rpartition(".")
            direct = r"(?m)^\s*(?:@\[[^\n]*\]\s*)?(?:(?:private|protected|noncomputable)\s+)*(?:theorem|lemma)\s+"
            named = re.search(direct + re.escape(name) + r"(?=[\s:{.(])", module)
            if not named and qualifier:
                namespace = r"(?ms)^\s*namespace[ \t]+" + re.escape(qualifier) + r"[ \t]*$(.*?)^\s*end[ \t]+" + re.escape(qualifier) + r"[ \t]*$"
                named = any(re.search(direct + re.escape(base) + r"(?=[\s:{.(])", body)
                            for body in re.findall(namespace, module))
            if not named:
                raise ValueError(f"{path} does not declare {name}")
        theorems.append({"name": name, "artifact": path})
    return theorems


def prepare(root, source, spec, cli, replay_path, proof_digest):
    if source.name in GENERATED or any((source.parent / name).exists() for name in GENERATED):
        raise ValueError("manuscript already uses a generated publication filename")
    proof = json.loads((root / "proof/manifest.json").read_bytes()) if proof_digest else None
    proof_receipt = proof["receipt"] if proof else None
    inputs = {} if proof else {
        path: digest(require_file(root, path).read_bytes()) for path in local_inputs(spec, replay_path)
    }
    if proof and spec.get("replay_inputs"):
        raise ValueError("portable proof publications derive replay inputs from the proof ZIP")
    artifact_digests = {path: digest(require_file(root, path).read_bytes()) for path in claim_artifacts(spec)}
    proof_target = require_file(root, "proof/Target.lean").read_bytes() if proof else None
    pins, review_draft, review_target = revision_inputs(source, spec, artifact_digests, inputs, proof, proof_target)
    reviewed_sources = {"manuscript/" + path for path in json.loads(review_draft)["manuscript"]}
    reviewed_sources.update(artifact_digests, inputs)
    checker_source = "proof/Proof.lean" if proof else replay_path
    venue = {
        "name": text(spec["venue"]["name"], "venue name"),
        "url": https_url(spec["venue"]["url"], "venue URL"),
    }
    source_claims, bibliography = manuscript_scope(source)
    citations = {}
    for key, references in spec["citations"].items():
        identifier(key, "citation key")
        references = unique([https_url(url, f"citation {key}") for url in list_of(references, f"citation {key}")],
                            f"citation {key} URL")
        entry = bibliography.get(key, "").replace(r"\#", "#").replace(r"\&", "&").replace(r"\_", "_")
        if not references or any(url not in entry for url in references):
            raise ValueError(f"citation {key} has no matching source URL in its bibliography entry")
        citations[key] = references
    bibliography_locations = {source_location(url) for references in citations.values() for url in references}

    claim_specs = list_of(spec["claims"], "claims")
    labels = unique([identifier(item["label"], "statement label") for item in claim_specs], "claim label")
    if not labels:
        raise ValueError("publication requires at least one labelled claim")
    exact_keys(labels, source_claims, "claim statement coverage")
    used_citations = set()
    claims = []
    captured = {}
    replay_records = {}
    for item in claim_specs:
        label = item["label"]
        kind = item["evidence_kind"]
        if kind not in EVIDENCE_KINDS:
            raise ValueError(f"unsupported evidence kind {kind!r} for {label}")
        claim_id = identifier(item["claim_id"], "claim ID")
        claim_citations = unique(list_of(item["citations"], "claim citations"), "citation assignment")
        unknown = set(claim_citations) - citations.keys()
        if unknown:
            raise ValueError(f"{label} uses unregistered citation keys: {', '.join(sorted(unknown))}")
        used_citations.update(claim_citations)
        artifacts = {path: artifact_digests[path] for path in unique(item["artifacts"], "claim artifact")}
        replay = None
        if kind != "manuscript":
            if proof and kind != "formal_proof":
                raise ValueError(f"portable Lean replay cannot cover {kind} for {label}")
            if not proof:
                if not set(artifacts) & inputs.keys():
                    raise ValueError(f"{label} must link a checked local replay input")
                replay_id = identifier(item["replay_id"], "replay ID")
                replay_key = (claim_id, kind, replay_id)
                if replay_key not in replay_records:
                    replay_records[replay_key] = checked_replay(cli, root, claim_id, kind, replay_id, inputs)
                replay = replay_records[replay_key]
        if kind == "manuscript" and item.get("replay_id"):
            raise ValueError(f"manuscript-only claim {label} cannot attribute a checker replay")
        theorems = theorem_names(root, item.get("theorems", []), artifacts, proof)
        if bool(theorems) != (kind == "formal_proof"):
            raise ValueError(f"{label} must name Lean declarations exactly when it uses formal proof evidence")
        if proof and kind == "formal_proof" and not set(artifacts) & {"proof/Target.lean", "proof/Proof.lean"}:
            raise ValueError(f"{label} must link the portable proof target or checked proof term")
        if not proof and any(theorem["artifact"] not in inputs for theorem in theorems):
            raise ValueError(f"{label} links a Lean file outside the checked replay inputs")
        review_key = (claim_id, kind)
        if review_key not in captured:
            captured[review_key] = read_review(cli, root, claim_id, kind, pins, reviewed_sources, checker_source)
        claim, reviews = captured[review_key]
        if replay and not any(review["input"].get("replay_id") == replay["replay_id"] for review in reviews):
            raise ValueError(f"{label} has no current accepted review citing replay {replay['replay_id']}")
        manuscript_key = (claim_id, "manuscript")
        if manuscript_key not in captured:
            captured[manuscript_key] = read_review(cli, root, claim_id, "manuscript", pins, reviewed_sources, checker_source)
        if kind != "manuscript":
            reviews = [*captured[manuscript_key][1], *reviews]
        claim_source = claim["input"]
        locator = https_url(claim_source["source_locator"], f"{label} reviewed source")
        source_locations = {source_location(locator), source_location(claim_source.get("catalog_reference_url", locator))}
        if source_locations.isdisjoint(bibliography_locations):
            raise ValueError(f"{label} lacks a bibliography link to its reviewed source")
        if proof and kind == "formal_proof":
            snapshot = proof["statement_review"].get("source_snapshot_id")
            if snapshot and snapshot != claim_source.get("catalog_snapshot_id"):
                raise ValueError(f"{label} uses a different source snapshot than the portable proof")
            if not snapshot and source_location(proof["source_url"]) not in source_locations:
                raise ValueError(f"{label} uses a different source than the portable proof")
        claims.append({
            "label": label,
            "statement": text(item["statement"], f"{label} statement"),
            "coverage": text(item["coverage"], f"{label} coverage"),
            "evidence_kind": kind,
            "citations": claim_citations,
            "artifacts": artifacts,
            "theorems": theorems,
            "anchor": source_claims[label],
            "claim": claim,
            "reviews": reviews,
            "source_locator": locator,
            "replay": replay,
        })
    exact_keys(used_citations, citations, "claim citation assignment coverage")
    if not any(claim["evidence_kind"] != "manuscript" for claim in claims):
        raise ValueError("publication requires at least one claim with a machine replay")

    if proof:
        for relative, expected in {
            "proof/Statement.md": proof["statement_sha256"],
            "proof/Target.lean": proof_receipt["target_sha256"],
            "proof/Proof.lean": proof_receipt["candidate_sha256"],
        }.items():
            if digest(require_file(root, relative).read_bytes()) != require_digest(expected, relative):
                raise ValueError(f"portable proof digest differs for {relative}")
        for pin in ("statement_sha256", "target_sha256"):
            expected = proof["statement_sha256"] if pin == "statement_sha256" else pins[pin]
            if proof["statement_review"][pin] != expected:
                raise ValueError(f"portable source review has a different {pin}")
        replay_command = ["math-research", "proof", "replay-export", "--bundle", "proof/receipt.zip", "--sha256", proof_digest, "--json"]
        replay_display = shlex.join(replay_command)
    else:
        replay_command = ["./" + PurePosixPath(replay_path).name]
        replay_display = "cd evidence && " + shlex.join(replay_command)
    report = {
        "format_version": 1, "pins": pins, "venue": venue, "claims": claims,
        "citations": citations, "proof": proof, "proof_zip_sha256": proof_digest,
        "replay_inputs": inputs, "replay_command": replay_display,
    }
    if spec.get("replay_setup"):
        path = spec["replay_setup"]
        report["replay_setup"] = {"path": path, "sha256": artifact_digests[path]}
    render_section(root, source, report)
    (root / "publication.json").write_bytes(json_bytes(spec))
    (root / "review-input").mkdir()
    (root / "review-input/draft.txt").write_bytes(review_draft)
    (root / "review-input/target.txt").write_bytes(review_target)
    return report, replay_command


def latex(value):
    return "".join(LATEX_ESCAPES.get(c, c) for c in value)


def latex_code(value):
    parts = re.split(r"([_./-])|([0-9a-f]{16})(?=[0-9a-f])", value)
    return r"\texttt{" + r"\allowbreak{}".join(latex(part) for part in parts if part) + "}"


def render_section(root, source, report):
    lines = [r"\section*{Claim-level verification}"]
    replays = {}
    for claim in report["claims"]:
        label = claim["label"]
        kind = claim["evidence_kind"].replace("_", " ")
        source_version = claim["claim"]["input"]["source_version"]
        lines.extend([
            rf"\paragraph{{Claim~\ref{{{label}}} ({latex(kind)}).}}",
            latex(claim["statement"]) + r"\par",
            latex(claim["coverage"]) + r"\par",
            "Reviewed source version " + latex(source_version) + "." + r"\par",
        ])
        for theorem in claim["theorems"]:
            lines.append(latex_code(theorem["name"]) + r"\par")
        if claim["artifacts"]:
            lines.append("Archive files " + ", ".join(latex_code(path) for path in claim["artifacts"]) + "." + r"\par")
        if claim["replay"]:
            replays[claim["replay"]["replay_id"]] = claim["replay"]["input"]
    if replays:
        lines.append(r"\paragraph{Replay checker pins.}")
        for replay in replays.values():
            for detail in replay["checker_version"].split("; "):
                lines.append(latex(detail) + "." + r"\par")
            lines.extend([
                r"Checker SHA-256\par",
                r"{\raggedright\noindent " + latex_code(replay["checker_sha256"]) + r"\par}",
            ])
    if report["proof"]:
        checked = report["proof"]["receipt"]
        lines.extend([
            r"\paragraph{Portable Lean checker.}",
            "Lean " + latex(checked["lean_toolchain"]) + "." + r"\par",
            "Mathlib commit " + latex_code(checked["mathlib_commit"]) + "." + r"\par",
            r"Checker SHA-256\par",
            r"{\raggedright\noindent " + latex_code(checked["checker_sha256"]) + r"\par}",
        ])
    lines.extend([r"\paragraph{Replay from the extracted archive.}", r"\leavevmode\par"])
    if report.get("replay_setup"):
        lines.append("Provision the toolchain using " + latex(report["replay_setup"]["path"]) + "." + r"\par")
    replay_lines = [report["replay_command"]]
    if report["proof"]:
        replay_lines = [
            "math-research proof replay-export \\",
            "--bundle proof/receipt.zip --sha256 \\",
            report["proof_zip_sha256"] + " --json",
        ]
    lines.extend(r"{\raggedright\noindent " + latex_code(command) + r"\par}" for command in replay_lines)
    lines.append(r"See VERIFICATION.md for coverage limits, review records, and artifact digests.")
    (source.parent / "verification.tex").write_text("\n".join(lines) + "\n", encoding="utf-8")
    source_text = source.read_text(encoding="utf-8")
    end = re.search(r"^[ \t]*\\end\{document\}[^\n]*$", source_text, re.MULTILINE)
    if end is None:
        raise ValueError("publication entry point requires a standalone \\end{document}")
    generated = source_text[:end.start()] + "\\input{verification.tex}\n" + source_text[end.start():]
    (source.parent / "publication.tex").write_text(generated, encoding="utf-8")


def inspect_aux(aux, report):
    data = "\n".join(aux)
    labels = set(re.findall(r"\\newlabel\{([^{}]+)\}", data))
    cites = {
        key.strip() for group in re.findall(r"\\citation\{([^{}]+)\}", data)
        for key in group.split(",") if key.strip() != "*"
    }
    resolved = set(re.findall(r"\\bibcite\{([^{}]+)\}", data))
    missing = {claim["label"] for claim in report["claims"]} - labels
    if missing:
        raise ValueError(f"compiled manuscript lacks statement labels: {', '.join(sorted(missing))}")
    exact_keys(cites, report["citations"], "compiled citation coverage")
    if cites - resolved:
        raise ValueError(f"unresolved compiled citations: {', '.join(sorted(cites - resolved))}")


def verify_checksums(archive, root=None):
    with ZipFile(archive) as files:
        if root is not None:
            files.extractall(root)
        checksums = files.read("SHA256SUMS").decode().splitlines()
        expected = dict(line.split("  ", 1)[::-1] for line in checksums)
        unique(files.namelist(), "ZIP member")
        exact_keys(files.namelist(), {*expected, "SHA256SUMS"}, "archive checksum coverage")
        for name, checksum in expected.items():
            data = require_file(root, name).read_bytes() if root is not None else files.read(name)
            if digest(data) != checksum:
                raise ValueError(f"archive checksum differs for {name}")


def cold_checks(archive, tectonic, cli, report, replay, replay_path, pdf_digest, *, attachment_name=None):
    with TemporaryDirectory(prefix="math-research-publication-cold-") as directory:
        root = Path(directory)
        verify_checksums(archive, root)
        built = root / "rebuilt.pdf"
        aux = []
        attachment = require_file(root, attachment_name) if attachment_name is not None else None
        rebuilt = build(root / "manuscript/publication.tex", built, tectonic, False, aux=aux, attachment=attachment)
        if rebuilt != pdf_digest or built.read_bytes() != (root / "manuscript.pdf").read_bytes():
            raise ValueError("fresh manuscript rebuild differs from the packaged PDF")
        inspect_aux(aux, report)
        replay_root = root
        if attachment is not None:
            replay_root = root / "attached-replay"
            replay_root.mkdir()
            verify_checksums(attachment, replay_root)
        if report["proof"]:
            result = command_result([*cli, *replay[1:]], replay_root)
            receipt = json.loads(result.stdout)
            expected_receipt = report["proof"]["receipt"]
            fields = ("receipt_id", "problem_id", "verdict", "lean_toolchain", "mathlib_commit",
                      "checker_sha256", "target_sha256", "candidate_sha256")
            if any(receipt.get(field) != expected_receipt[field] for field in fields) or (
                sorted(receipt.get("axioms", [])) != sorted(expected_receipt["axioms"])
            ):
                raise ValueError("fresh portable replay differs from the exported receipt")
        else:
            require_file(replay_root, replay_path).chmod(0o755)
            result = command_result(replay, replay_root / "evidence")
        return {"command": report["replay_command"], "exit_code": result.returncode,
                "stdout": result.stdout, "stderr": result.stderr,
                **({"evidence_location": "pdf_attachment"} if attachment is not None else {})}


def md(value):
    return re.sub(r"([\\`*_[\]<>])", r"\\\1", str(value)).replace("\n", " ")


def markdown_link(text, destination):
    return f"[{md(text)}]({quote(destination, safe=':/#?=&@%+,-._~')})"


def finish(root, report, replay, version, pdf_digest):
    report["validation"] = {
        "archive_hashes": "passed", "statement_coverage": "passed", "citation_coverage": "passed",
        "rebuild": "byte_identical", "proof_replay": "passed",
        "tectonic_version": version, "support_bundle": SUPPORT_BUNDLE, "pdf_sha256": pdf_digest,
    }
    (root / "verification.json").write_bytes(json_bytes(report))
    (root / "replay-result.json").write_bytes(json_bytes(replay))
    lines = [
        "# Claim-level verification", "",
        "The package rebuilt byte-for-byte after extraction and reran the checks documented below.", "",
        f"- Draft SHA-256 `{report['pins']['draft_sha256']}`",
        f"- Target SHA-256 `{report['pins']['target_sha256']}`",
        f"- PDF SHA-256 `{pdf_digest}`", "",
        "[Machine-readable verification](verification.json) · [Fresh replay result](replay-result.json)", "",
        "## Replay", "", "```sh", report["replay_command"], "```", "",
    ]
    if report.get("replay_setup"):
        path = report["replay_setup"]["path"]
        lines.extend(["Toolchain setup " + markdown_link(path, path) +
                      f" with SHA-256 `{report['replay_setup']['sha256']}`.", ""])
    if report["proof"]:
        receipt = report["proof"]["receipt"]
        lines.extend([
            f"- Lean `{receipt['lean_toolchain']}`",
            f"- Mathlib commit `{receipt['mathlib_commit']}`",
            f"- Checker SHA-256 `{receipt['checker_sha256']}`",
            f"- Receipt `{receipt['receipt_id']}` and bundle SHA-256 `{report['proof_zip_sha256']}`",
            "- " + " · ".join(markdown_link(Path(path).name, path) for path in (
                "proof/receipt.zip", "proof/manifest.json", "proof/Statement.md", "proof/Target.lean", "proof/Proof.lean")),
            "",
        ])
    for claim in report["claims"]:
        lines.extend([
            f"## {md(claim['label'])} · {claim['evidence_kind'].replace('_', ' ')}", "",
            md(claim["statement"]), "", md(claim["coverage"]), "",
            f"Statement anchor {markdown_link(claim['anchor']['path'], claim['anchor']['path'])} "
            f"with SHA-256 `{claim['anchor']['sha256']}`.", "",
            "Reviewed source " + markdown_link(claim["claim"]["input"]["source_version"], claim["source_locator"]) + ".",
            "",
        ])
        for review in claim["reviews"]:
            value = review["input"]
            kind = value["evidence_kind"].removeprefix("PEER_REVIEW_EVIDENCE_KIND_").lower().replace("_", " ")
            lines.append(f"- Accepted {kind} review `{review['review_id']}` by {md(value['reviewer'])}. "
                         f"Scope — {md(value['reviewed_scope'])}. Limits — {md(value['coverage_limits'])}.")
        for theorem in claim["theorems"]:
            lines.append(f"- Lean declaration `{theorem['name']}` in "
                         + markdown_link(theorem["artifact"], theorem["artifact"]) + ".")
        for path, checksum in claim["artifacts"].items():
            lines.append(f"- Artifact {markdown_link(path, path)} with SHA-256 `{checksum}`.")
        if claim["replay"]:
            replay_record = claim["replay"]
            replay_input = replay_record["input"]
            lines.extend([
                f"- Recorded replay `{replay_record['replay_id']}` with checker {md(replay_input['checker'])}.",
                f"- Checker version {md(replay_input['checker_version'])} and SHA-256 `{replay_input['checker_sha256']}`.",
                f"- Replay scope — {md(replay_input['checked_scope'])}. Limits — {md(replay_input['coverage_limits'])}.",
            ])
        for key in claim["citations"]:
            lines.append(f"- Citation `{key}` " + " · ".join(markdown_link(url, url) for url in report["citations"][key]))
        lines.append("")
    (root / "VERIFICATION.md").write_text("\n".join(lines), encoding="utf-8")
    venue = report["venue"]
    (root / "VENUE-CHECKLIST.md").write_text(
        f"# Submission checklist for {md(venue['name'])}\n\n"
        + markdown_link("Venue information", venue["url"]) + "\n\n"
        "- [x] Each theorem, lemma, proposition, and corollary has a reviewed statement anchor.\n"
        "- [x] Each compiled citation has a mapped bibliography URL and claim assignment.\n"
        "- [x] Current reviews support the exact revision and record method attribution, novelty scope, and covered replay checks.\n"
        "- [x] Extracted files passed their SHA-256 checks and rebuilt the PDF byte-for-byte.\n"
        "- [x] The checker replay returned successfully from the extracted package.\n"
        "- [ ] Inspect the rendered PDF and verify the venue's current format, disclosures, and submission rules.\n"
        "- [ ] Confirm authorship, rights, and the public artifact destination before submitting.\n\n"
        "[Claim verification and scope](VERIFICATION.md)\n", encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description="Print the exact target and draft pins for publication review.")
    parser.add_argument("source", type=Path)
    parser.add_argument("publication", type=Path)
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--proof-bundle", type=Path)
    group.add_argument("--replay", type=Path)
    parser.add_argument("--evidence", action="append", type=Path, default=[])
    parser.add_argument("--review-input-dir", type=Path, help="write exact UTF-8 draft and target inputs to a new directory")
    args = parser.parse_args()
    try:
        spec = read_spec(args.publication)
        source = args.source.absolute()
        proof = None
        proof_target = None
        proof_artifacts = {}
        input_contents = {}
        evidence = [args.replay, *args.evidence] if args.replay else args.evidence
        unique([path.name for path in evidence], "evidence filename")
        supplied = {f"evidence/{path.name}": path for path in evidence}
        artifacts = claim_artifacts(spec)
        if args.proof_bundle:
            with ZipFile(args.proof_bundle) as bundle:
                proof = json.loads(bundle.read("manifest.json"))
                proof_target = bundle.read("Target.lean")
                proof_artifacts = {name: bundle.read(name.removeprefix("proof/"))
                                   for name in artifacts if name.startswith("proof/") and name != "proof/receipt.zip"}
            proof_artifacts["proof/receipt.zip"] = args.proof_bundle.read_bytes()
        else:
            replay_path = f"evidence/{args.replay.name}"
            for name in local_inputs(spec, replay_path):
                input_contents[name] = supplied[name].read_bytes()
        artifact_contents = {}
        for name in artifacts:
            if name.startswith("proof/"):
                artifact_contents[name] = proof_artifacts[name]
            else:
                path = supplied[name] if name.startswith("evidence/") else source.parent / name.removeprefix("manuscript/")
                artifact_contents[name] = path.read_bytes()
        pins, draft, target = revision_inputs(source, spec,
                                             {name: digest(data) for name, data in artifact_contents.items()},
                                             {name: digest(data) for name, data in input_contents.items()},
                                             proof, proof_target)
        if args.review_input_dir:
            target.decode("utf-8")
            submitted = {}
            for name in json.loads(draft)["manuscript"]:
                submitted[f"manuscript/{name}"] = (source.parent / name).read_bytes().decode("utf-8")
            for name, data in {**artifact_contents, **input_contents}.items():
                try:
                    submitted[name] = data.decode("utf-8")
                except UnicodeDecodeError:
                    continue
            if sum(len(body.encode("utf-8")) for body in submitted.values()) > 64000:
                raise ValueError("package sources exceed the governed reviewer text limit of 64000 bytes")
            args.review_input_dir.mkdir(parents=True)
            (args.review_input_dir / "draft.txt").write_bytes(draft)
            (args.review_input_dir / "target.txt").write_bytes(target)
            (args.review_input_dir / "package-sources.json").write_bytes(json_bytes(submitted))
        print(json_bytes(pins).decode(), end="")
    except (BadZipFile, KeyError, OSError, TypeError, ValueError) as error:
        parser.exit(1, f"publication pins failed: {error}\n")


if __name__ == "__main__":
    main()
