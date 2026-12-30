# Deliverable records

The retained output's owner keeps one manifest for each named version. Private operator decisions are separate append-only records in the same owner home. Discovery reads those files directly, so reports and review services can be rebuilt from them. This follows the [topic-folder standard](../../scenarios/research-desk/skills/research-coordination/references/topic-folder.md), where `.deliverables/` is defined, and [agent rules R4, R7, and R9](../../docs/agent-system/RULES.md).

## Register a version

A topic, a direct run within a topic, a steward delegation, the portfolio pages directory, and a scenario-owned storage root are owner homes. Point the manifest input to the exact file the operator should review. Topics, runs, and pages use stable, versioned source paths. Delegation registration retains a copy of the finished source files with the manifest. Scenario storage owners (`<runtime-home>/data/vrooli/<scenario>` or one declared storage entry below it) reference their own retained bytes in place, so a book edition or managed video is never copied into a research folder to become reviewable.

```json
{
  "deliverable_id": "example-cover",
  "version": "v2",
  "title": "Example cover",
  "kind": "cover",
  "summary": "The illustrated front cover at print size, with the spine and back still open.",
  "made_with": [{"name": "FLUX.2 Klein 9B", "use": "cover painting", "license": "FLUX non-commercial",
                 "concern": "Selling the book needs a commercial license or a repaint with a cleared model."}],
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

Use the active runtime home for portfolio work. `--runtime-home` checks that discovery will find the owner before writing, and refuses a `deliverable_id` and `version` that another owner already recorded: one version has one owner, and a retry or a second packet takes a new version there or its own ID. For an alternate tree that you audit explicitly with `--root`, omit `--runtime-home`.

Required fields are `deliverable_id`, `version`, `title`, `kind`, `at` (delivery day), `path`, and `provenance` (`source` and `ref`). An optional `note` belongs to the owner’s private record.

`kind` is one of the kinds in [`kinds.json`](kinds.json); `deliverable_records.py kinds` prints them. Each kind has the label a reader sees, a group (`outcome` for work the operator would review or count, `process` for a record of how work was done), and `operator_review` for whether it belongs in the operator's decision queue. Plans, reports, audits and process evidence remain in the proof inventory without becoming operator decisions. Registration refuses a kind that is not listed and names the replacement for an old spelling. Add a kind to that file when no listed kind describes the output.

An outcome also needs `summary`: one or two plain sentences on one line, at most 400 characters, saying what this is and what it shows. The operator’s weekly review lists every registered outcome of the week with this sentence, its kind, `line`, his rating and its review state, and lets him search, filter and sort them. Name the income `line` the output serves when there is one. When a record is one part of a larger work, title it `<work> · <part>` (for example `Example Book · Print cover`): the review gathers the records of one topic that share the work name into one row, and lists each record's versions together so he can choose which to open. `summary` is private to the operator.

Media kinds (marked `made_with` in `kinds.json`: films, videos, images, covers, books) also need `made_with`: every model, voice, tool or acquired asset that shaped the output, each with `name`, `use`, and its `license` and a one-line `concern` when there is one; `[]` only when nothing of the kind went in. The operator's rule is that work uses the best available tool whatever its license, unless he has stated a restriction, and that a license question never stops the work: it travels with the output here, his weekly review shows it beside the version, and he decides what to do about it after he has seen the result. Records made before these rules keep scanning and can be retried unchanged. All file references are normalized owner-relative paths to nonempty regular files. The writer checks any supplied `bytes` and `sha256` and stores the measured values. It adds `schema_version` and a UTC `recorded_at`. Identical registration can be retried. Changed content requires a new `version`; one file is one version, so registering the same primary bytes under a second version name is refused and audit reports old pairs as `identical_versions`. Give review and report text with the first registration.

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

## Judges, scales and blind comparisons

Every verdict may carry these optional fields, which the [research model](../../scenarios/research-desk/docs/concepts/MODEL.md#climb-judging) reads to calibrate critics and measure readiness:

| Field | Value |
|---|---|
| `judge` | `operator`, or `critic:<id>` with an id that stays the same for one critic brief and model, e.g. `critic:book-reader-v1` |
| `scale` | `relative` (scored against our earlier work) or `absolute` (scored against real releases) |
| `publish_as_is` | `true` or `false`: would this exact version be published in this condition |
| `comparisons` | blind comparisons against frozen references: `[{"reference": "<reference id>", "result": "win" \| "lose" \| "tie", "critical": <critical defects found>, "cites": ["<page or timestamp>", ...]}]` |
| `aspect` | the part of the version judged, as a lowercase identifier (for example `prose`, `cover`, `type`); absent means the whole version |
| `owner` | for a process-level finding, the improvable artifact it points at, as a lowercase identifier from the assessment registry (for example `prose-quality`); the owner is not the maker, and what it names is improved in the owner's own home |
| `parts` | the part(s) of the version the finding is about, a nonempty list of `{"kind": "<page\|spread\|passage>", "ref": "<id>", "quote": "<optional>"}`; a part finding, where an absent `parts` and `owner` is a whole-version finding and an `owner` is a process finding |

A verdict without `judge` is the operator's. Before critic verdicts existed the writer accepted only operator sources (`hub`, `operator-chat`, `operator-file`), each of which names him; an explicit `judge: operator` also needs one of them. A critic verdict names `critic:<id>`, uses source `critic-file` with the critic's filled scorecard as `ref`, and is `rate_only` (with its `score`) or `feedback_only`. Only the operator approves, asks for a revision, answers the partner question or rates the review experience. Scans keep the two apart: `verdicts` holds his decisions only, and `critiques` holds critic verdicts, so no reader of his verdicts can take a critic's score for his. An owner's disposition answers an operator verdict only.

A later operator statement about a rated version is its own `feedback_only` verdict, for example `scale: relative` and `publish_as_is: false` with his words in `note`. His original score stays as recorded.

## Version anchors

```sh
python3 tools/deliverable-records/deliverable_records.py anchors --topic ~/.vrooli/research/topics/<topic> [--work <deliverable_id>] [--json]
```

`anchors` reads the topic and its direct `runs`, `work` and `support` owners. A work is one `deliverable_id`. For each work with an operator verdict or a critique (or the one `--work` names) it prints what every critic brief reads:

- **His judged versions:** each version he gave a verdict, with his exact words, his latest score, and the latest `scale` and `publish_as_is` he stated.
- **His open problems:** a `revise` verdict, or a rating or feedback that carries his words, is a problem until the owner records `applied` or `declined` for it (`dispose`). `revising` keeps it open, with its due day.
- **The best kept version.** Versions are ordered by delivery day, then by the earliest moment the records prove the version existed (its registration or any verdict on it, since a version registered after the fact carries a late `recorded_at`), then by name. The first scored version is kept as the baseline. Each later scored version is kept when it beats the last kept version, and discarded when it does not; a tie is discarded. "Beats" is decided by the operator's scores when he scored both versions, otherwise by the critics that scored both, more of them higher than lower. One judge's score is never compared with another's. A version nobody scored, or that no judge scored beside the last kept version, is undecided, so a critic judging a new version also scores the version it must beat. The best kept version is the last kept one.
- **The current candidate:** the newest version, with whether it is kept, discarded or undecided.

Use `--work` to keep a critic brief short. A blind calibration run gives the critic none of this: it scores the rated versions without his scores.

## Record the owner's disposition

After an operator verdict, the owner records what it did about it: `revising` (with `due`, the day the revised version will be registered), `applied`, or `declined`, each with a one-line `note`, the `owner` name, `at`, and the `verdict_ref` of the verdict on this exact version.

```sh
python3 tools/deliverable-records/deliverable_records.py dispose --owner /path/to/owner --record disposition.json
```

For an applied revision, include `applied_version` to link to the verified version of the same deliverable that incorporates the feedback.

Dispositions live in the version's `dispositions/` directory and appear in scans as `dispositions`. A `revising` promise is kept when a later version of the same deliverable is registered.

## Flag related work

A finding on one version can concern another version that shares a feature. Record a *related-work flag* on the target version, naming the finding it propagates from:

```json
{"deliverable_id": "target-copy", "version": "v1", "aspect": "prose",
 "from": {"deliverable_id": "source-copy", "version": "v1", "ref": "<the source verdict ref>"},
 "severity": "high", "by": "critic:prose-reader-v1", "at": "2026-12-18T05:00:00Z",
 "note": "Optional one line."}
```

```sh
python3 tools/deliverable-records/deliverable_records.py flag --owner /path/to/owner --record flag.json
```

A flag carries **no score**: it opens work on the target's aspect, it is not evidence about the work, so it never enters the judgements a number is computed from. It lives in the version's `flags/` directory and appears in scans as `flags`. It stays open until the owner **dismisses** it, or the target is independently assessed for that aspect (a confident number):

```json
{"deliverable_id": "target-copy", "version": "v1", "flag_id": "<the flag id>",
 "by": "prose-studio", "note": "Does not share the defect.", "at": "2026-12-18T05:05:00Z"}
```

```sh
python3 tools/deliverable-records/deliverable_records.py dismiss --owner /path/to/owner --record dismissal.json
```

Dismissals live in the version's `dismissals/` directory. The rule — a flag closes only on a dismissal or the target's own confident number, never on a provisional one — is proved in [`Assessment.lean`](../assessment/Assessment.lean) and read by `tools/assessment`.

## Withdraw or describe a recorded version

A recorded version is never rewritten or removed. Its owner appends an amendment instead:

```sh
python3 tools/deliverable-records/deliverable_records.py amend --owner /path/to/owner --record amendment.json
```

```json
{"deliverable_id": "example-cover", "version": "v2", "action": "withdraw", "by": "book-run",
 "note": "Recorded under an ID another run holds.", "replaced_by": "example-cover-retail@v1", "at": "2026-12-02T20:00:00Z"}
```

`withdraw` takes the version out of every scan and review while its files, verdicts and history stay in place. Use it for a record made by mistake, a draft that should not have been registered, or one of two copies that share an ID (`duplicate_version`); name what replaced it in `replaced_by` when something did. Scans list withdrawn versions under `withdrawn`. A withdrawal needs only the version's folder, so it also retires a record whose manifest no longer parses. A withdrawn version no longer holds its ID or its bytes, so the output can be registered again correctly.

`describe` carries a `summary` for a version recorded without one, or corrects the one it has. Scans report the latest as the entry's `summary`; the manifest and its digest do not change.

Amendments live in the version's `amendments/` directory. `by` names who amended, `note` says why in one line, and `at` is a timezone-qualified time.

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

The normal portfolio scan checks topic homes and their direct `runs`, `work`, and `support` owners, portfolio pages and their direct directories, the steward's delegation homes, and scenario storage roots (the scenario root or one declared entry below it) that hold `.deliverables`. An explicit `--root /path` recursively checks an alternate canonical tree. You can repeat `--root` to check several trees. Scans skip symlink directories and backup paths. Audit reports missing or malformed records, mismatched bytes, duplicate version IDs across owners, conflicting decisions, and repeated verdict provenance. An audit with issues exits 2.

From Python, use `register(owner, manifest, runtime_home=runtime_home)`, `record_verdict(owner, verdict)`, `relocate(owner, source, target, by=..., note=...)`, `scan_portfolio(runtime_home)`, or `scan(owners, recursive=False)`. Scan returns `entries` and `issues`. Each entry provides the parsed manifest, exact manifest digest, owner and file locations, artifact verification status, any valid operator verdicts (`verdicts`) and critic verdicts (`critiques`). `anchors(topic, work)`, `keep(entries)` and `version_order(entry)` give the anchors and the keep rule above to other tools.

`review_requested` opts into a private review. An optional `partner_summary` is the owner's proposed partner-facing sentence; the review then asks whether this version may be shown at the partner meeting, prefilled with that summary for him to keep or edit. `partner_choice(entry, as_of)` returns his latest unambiguous answer; `partner_entries(scan_result, as_of, start=…, end=…)` returns the versions he agreed to show, with the summary he accepted and the preview bytes he saw (explicit preview, or the primary file when it has a supported image, PDF, or MP4 signature). It provides one eligible version per deliverable. A captured report must verify the digest again when retaining a copy.

The partner view of the weekly report is narrower than the operator’s list. Set `weekly_outcome` with `title` and `summary` only for outcome text the owner is authorized to include in the partner report. Each field is one line of printable text, with a limit of 120 characters for the title and 400 for the summary. Media and artifacts still need his partner answer.

Use the optional `review_prompt` to ask what the operator should judge in one sentence. For example, “Does the worksheet make it clear which assumptions change the bid?” Keep any additional context in `note`. Feedback specifically about the review flow may carry `review_scope: "review-experience"` on a score-only or feedback-only verdict. That score describes the viewing experience and carries no disposition for the deliverable.

When a release reused a primary filename and the displaced version has already been restored elsewhere in the same owner, use `recover_primary(owner, deliverable_id, version, source, target, by=..., note=...)`. It checks the archived bytes and all supporting references before appending a location event for that one version. It leaves both files and the other versions in place. Use `relocate` for ordinary moves.

For private production costs, run `python3 tools/deliverable-records/deliverable_records.py observe-cost --owner /path/to/owner --record request.json`. The request identifies the exact version and its independent review, along with the maker and reviewer runs. See `edition_cost.observe` for fields. This reads existing Agent Manager accounting. It saves the observation in the version’s owner-only `private-cost` directory and leaves the manifest unchanged. Missing cost data stays unknown. Keep these receipts out of the partner report.
