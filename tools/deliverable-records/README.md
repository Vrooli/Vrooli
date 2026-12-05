# Deliverable records

The retained output's owner keeps one manifest for each named version. Private operator decisions are separate append-only records in the same owner home. Discovery reads those files directly, so reports and review services can be rebuilt from them. This follows the [topic-folder standard](../../scenarios/research-desk/skills/research-coordination/references/topic-folder.md), where `.deliverables/` is defined, and [agent rules R4, R7, and R9](../../docs/agent-system/RULES.md).

## Register a version

A topic, a direct run within a topic, a steward delegation, and the portfolio pages directory are owner homes. Point the manifest input to the exact file the operator should review. Topics, runs, and pages use stable, versioned source paths. Delegation registration retains a copy of the finished source files with the manifest.

```json
{
  "deliverable_id": "example-cover",
  "version": "v2",
  "title": "Example cover",
  "kind": "cover",
  "line": "O3",
  "at": "2026-11-24",
  "path": "v2/cover.pdf",
  "parts": [{"role": "retail-jacket", "path": "v2/retail-jacket.pdf"}],
  "preview": {"path": "v2/preview.png"},
  "evidence": {"path": "v2/proof.md"},
  "provenance": {"source": "owner-evidence", "ref": "RETURN.md"},
  "review_requested": true,
  "partner_summary": "The illustrated print cover."
}
```

```sh
python3 tools/deliverable-records/deliverable_records.py register --runtime-home ~/.vrooli --owner /path/to/owner --record manifest-input.json
```

Use the active runtime home for portfolio work. `--runtime-home` checks that discovery will find the owner before writing. For an alternate tree that you audit explicitly with `--root`, omit `--runtime-home`.

Required fields are `deliverable_id`, `version`, `title`, `kind`, `at` (delivery day), `path`, and `provenance` (`source` and `ref`). An optional `note` belongs to the owner’s private record. All file references are normalized owner-relative paths to nonempty regular files. The writer checks any supplied `bytes` and `sha256` and stores the measured values. It adds `schema_version` and a UTC `recorded_at`. Identical registration can be retried. Changed content requires a new `version`; one file is one version, so registering the same primary bytes under a second version name is refused and audit reports old pairs as `identical_versions`. Give review and report text with the first registration.

Use `parts` for retained alternate formats and supporting files that belong to the same deliverable. The manifest pins each part by role, path, size, and digest. The Hub review normally opens the primary file. The partner report uses the preview the operator agreed to show.

For a social post, use the exact `.md` draft as the primary file and add a `post-context` part. The JSON part supplies `channel` and optional `layout` (`forum`, `feed`, or `caption`), `destination`, and `author`. Use the real author when known. A first Markdown `#` heading supplies the post title. The Hub renders the selectable post from these verified files and keeps the original Markdown attached. Keep posted copy in the Markdown file.

For a video larger than Hub's 64 MiB attachment limit, retain an MP4 playback copy as a `review-playback` part. Transcode the complete pinned master without editorial changes, check duration, framing, captions and audio, and retain the recipe or receipt in the run evidence. The steward verifies the master and playback digests before delivery, identifies the playback copy in the review, and records which digest the operator saw.

The manifest goes in `.deliverables/<deliverable_id>/<version>/manifest.json`. Delegation registration publishes the manifest and its retained files together. It preserves the source layout under that version's `files/` directory, so a source used as both a preview and a part has one retained copy. List any local files the primary artifact needs as parts. Future revisions can reuse the working paths with a new `version`. Use the delegation's `RETURN.md` in `provenance.ref` and add `Deliverable: <id>@<version>` to that return after registration. Use a separate file for retained evidence. To retry after source files are changed or removed, pass the manifest returned by the successful registration.

Keep files referenced by earlier delegation records and by topic, run, or page records at the paths their manifests name, or move them with `relocate` (below). Audit checks every recorded file for drift and missing bytes. Owner retention and backup policies apply to the manifest and its files.

## Record a verified operator decision

The verified operator source supplies `deliverable_id`, `version`, artifact `sha256`, `decision` (`approve`, `revise`, `rate_only`, or `feedback_only`), `source` (`hub`, `operator-chat`, or `operator-file`), unique source `ref`, and timezone-qualified `at`. An approval requires the `manifest_sha256` of the record shown to the operator. Other decisions can omit this digest if the artifact hash identifies the input that was reviewed. Include the operator's verbatim `note` and an explicit numeric `score` from 0 through 10 when supplied. `rate_only` and `feedback_only` carry no approval or staffing effect. Only a caller that has verified the operator and their exact answer should invoke this operation.

```sh
python3 tools/deliverable-records/deliverable_records.py verdict --owner /path/to/owner --record operator-answer.json
```

A verdict may carry his answer to "may this be shown at the partner meeting?" as `partner`: `{"show": true|false, "summary": "...", "summary_source": "owner"|"operator", "preview_sha256": "..."}`. `summary` (at most 600 characters, required when `show` is true) is the owner's proposed `partner_summary` or his edit of it; `preview_sha256` is the manifest `preview` (or the primary file) he saw.

The version's `verdicts/` directory retains one event per source reference. Identical retries return the same event. A correction uses its own source reference and decision time. An acceptance of a different file, an editorial rating, and a successful test are separate evidence. The latest exact, unambiguous decision governs that version.

## Record the owner's disposition

After an operator verdict, the owner records what it did about it: `revising` (with `due`, the day the revised version will be registered), `applied`, or `declined`, each with a one-line `note`, the `owner` name, `at`, and the `verdict_ref` of the verdict on this exact version.

```sh
python3 tools/deliverable-records/deliverable_records.py dispose --owner /path/to/owner --record disposition.json
```

Dispositions live in the version's `dispositions/` directory and appear in scans as `dispositions`. A `revising` promise is kept when a later version of the same deliverable is registered.

## Relocate pinned files

An owner can move a file or folder that registered versions pin to another path inside the same owner, for example a dated run folder into `runs/`:

```sh
python3 tools/deliverable-records/deliverable_records.py relocate --owner /path/to/topic \
  --from income-readiness-20261201 --to runs/income-readiness-20261201 --by tool-sites --note "Dated run belongs in runs/."
```

The tool moves the path and adds one event to each affected version's `relocations/` directory. Manifests, verdicts and dispositions keep their exact bytes, so their digests, the review history and `<id>@<version>` references stay valid. Scans apply the events in time order and report the files, and a path-like `provenance.ref`, at their new locations. Each event lists its `from`, `to`, `by`, `note` and `at` values.

The tool refuses to move any of the following:

- a target that already exists;
- a source with no pinned files;
- records whose files do not verify;
- a folder holding its own `.deliverables/`.

If the move is interrupted, run the same command again to complete it. The tool does not rewrite document links. A caller that also rewrites links, such as a topic hygiene mover, passes its own mover as `relocate(owner, source, target, by=..., note=..., move=...)`.

## Discover or audit

```sh
python3 tools/deliverable-records/deliverable_records.py audit --runtime-home ~/.vrooli
```

The normal portfolio scan checks topic homes and their direct `runs`, `work`, and `support` owners, portfolio pages and their direct directories, and the steward's delegation homes. An explicit `--root /path` recursively checks an alternate canonical tree. You can repeat `--root` to check several trees. Scans skip symlink directories and backup paths. Audit reports missing or malformed records, mismatched bytes, duplicate version IDs across owners, conflicting decisions, and repeated verdict provenance. An audit with issues exits 2.

From Python, use `register(owner, manifest, runtime_home=runtime_home)`, `record_verdict(owner, verdict)`, `relocate(owner, source, target, by=..., note=...)`, `scan_portfolio(runtime_home)`, or `scan(owners, recursive=False)`. Scan returns `entries` and `issues`. Each entry provides the parsed manifest, exact manifest digest, owner and file locations, artifact verification status, and any valid verdicts.

`review_requested` opts into a private review. An optional `partner_summary` is the owner's proposed partner-facing sentence; the review then asks whether this version may be shown at the partner meeting, prefilled with that summary for him to keep or edit. `partner_choice(entry, as_of)` returns his latest unambiguous answer; `partner_entries(scan_result, as_of, start=…, end=…)` returns the versions he agreed to show, with the summary he accepted and the preview bytes he saw (explicit preview, or the primary file when it has a supported image, PDF, or MP4 signature). It provides one eligible version per deliverable. A captured report must verify the digest again when retaining a copy.

Set `weekly_outcome` with `title` and `summary` only for outcome text the owner is authorized to include in the partner report. Each field is one line of printable text, with a limit of 120 characters for the title and 400 for the summary. Media and artifacts still need his partner answer.

Use the optional `review_prompt` to ask what the operator should judge in one sentence. For example, “Does the worksheet make it clear which assumptions change the bid?” Keep any additional context in `note`. Feedback specifically about the review flow may carry `review_scope: "review-experience"` on a score-only or feedback-only verdict. That score describes the viewing experience and carries no disposition for the deliverable.
