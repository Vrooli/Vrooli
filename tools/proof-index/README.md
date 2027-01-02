# Proof index

One read-only view of the portfolio's proof across the places that now own it:

- `tools/deliverable-records` owns exact-version manifests, operator verdicts, critic verdicts, dispositions and partner approval;
- Book Studio owns retained book editions (`~/.vrooli/data/vrooli/book-studio/editions`) and its derived proof-library previews (`~/.vrooli/cache/vrooli/book-studio/proofs`);
- Video Studio owns works, versions, media, locations and reviews (its SQLite library and managed `storage://video-studio/data/...` bytes);
- Asset Studio and other scenario stores can be added as another adapter without moving or copying bytes.

The index copies no artifacts. It joins scenario-owned records to deliverable records by exact SHA-256, then by logical deliverable id, and prints canonical `storage://` refs plus local links. That makes the ownership boundary explicit:

| Fact | Home |
| --- | --- |
| Artifact bytes and presentation metadata | The owning scenario store (`storage://book-studio/...`, `storage://video-studio/...`) |
| Exact-version review, rating, feedback, partner choice | `.deliverables/<id>/<version>/` in the deliverable owner |
| Cross-store lookup, coverage and drift | This generated index |

## Build

```sh
python3 tools/proof-index/proof_index.py build \
  --runtime-home ~/.vrooli \
  --repo-root . \
  --since 2026-12-08 \
  --out output/proof-index.json \
  --markdown output/proof-index.md
```

The command is read-only unless `--out` or `--markdown` is supplied. It reports:

- how many deliverable records are recent and how many carry `weekly_outcome`, `partner_summary`, `review_requested`, or a partner answer;
- Book Studio editions and proof-library records, including audit pass/fail, whether each is linked to a deliverable record, and catalog quality summaries (production snapshots, open findings and open blockers);
- Video Studio works, versions, media and managed storage locations, separated into project and research scope, with linked and unlinked counts;
- drift: a Video Studio database left in the source tree, deliverable issues, and missing or moved referenced files.

## Query, check and review

```sh
python3 tools/proof-index/proof_index.py query --index output/proof-index.json --source book-studio --recent
python3 tools/proof-index/proof_index.py query --index output/proof-index.json --source video-studio --unlinked --scope project
python3 tools/proof-index/proof_index.py check --since 2026-12-08
python3 tools/proof-index/proof_index.py review-packet --index output/proof-index.json \
  --since 2026-12-08 --out output/proof-review-decisions.md
```

## Organized, format-specific presentation

`present` turns the index plus an explicit evidence-groups catalog into one organized review page.
It keeps books and video in their best format (cover/spreads and playable video shelves) and adds
curated groups for evidence that does not yet have a store adapter, such as UX proposed-vs-in-flight
comparisons, website/POC artifacts, and an engineering-commit narrative. It reads canonical
scenario-owned paths and never copies book/video bytes.

```sh
python3 tools/proof-index/proof_index.py present \
  --index output/proof-index.json \
  --groups tools/proof-index/groups/2026-12-15.json \
  --repo-root . \
  --out artifacts/proof-progress-review-2026-12-15/index.html
```

The groups file under `groups/` is the reviewable registry for non-store evidence: each UX card
names its proposed and in-flight source, the objective it supports, what it proves now, and its
owner links. Keep preview images lightweight and alongside the page; the canonical source path is
always named in the card. When a group becomes a durable deliverable, register it in its owning
home and keep the registry joining to that owner rather than duplicating the bytes.

Write the per-item reviewer pages for an owner home (and copy their relative preview assets) with:

```sh
python3 tools/proof-index/group_pages.py \
  --groups tools/proof-index/groups/2026-12-15.json \
  --asset-root artifacts/proof-progress-review-2026-12-15 \
  --repo-root . \
  --ux-out ~/.vrooli/portfolio/pages/ux-maturity-2026-12-15 \
  --websites-out ~/.vrooli/portfolio/pages/website-proof-2026-12-15
```

Register each generated page as its own exact-version deliverable under that owner so the proof
queue opens the actual comparison page (with its relative previews) and the weekly proof inventory
links to it. The pieces remain independent: review pages can be re-rendered, while canonical
book/video bytes stay in their scenario stores.

### Video playback in the file viewer

Web Console HTML previews run in an opaque, script-only sandbox. The runtime route serves relative
resources under the HTML document's directory and the CSP allows media only from that runtime
origin, so an authored `file:///...` `<video src>` cannot play inline. A normal user-activated
`<a href="file:///.../film.mp4">` click is different: the file-viewer bridge hands the path to the
native viewer, which opens the video through the session-bound blob/range route. Video shelves
therefore use an explicit "Open video" link (or an embedded overlay in an iframe) instead of relying
on inline `file://` playback. Book and video bytes stay in their scenario-owned stores.

`check` exits nonzero on actionable drift: a scenario database in the source tree, a missing
Book Studio proof index, a missing edition path, or a recent Book Studio proof not linked to a
deliverable record. `--strict` also treats legacy record issues and stale research media refs as
failures. `review-packet` lists every partner-view proposal and every latest review-requested
outcome with no verdict, each with one recommended response, so the operator can accept all or
override numbered entries. It also links the whole-book file, cover preview and visual
walkthrough, and adds plain-language "what to look for" and production-readiness rating guidance.
Owner/process kinds stay in the proof inventory without becoming operator decisions.

## Book proof walkthroughs

Book evidence is presented as the whole book (cover first), and a short visual walkthrough
explains what the reviewer is seeing and what to look for:

```sh
python3 tools/proof-index/walkthrough.py --index output/proof-index.json \
  --ref clear-notes-at-work@v0.1.0 \
  --out-dir ~/.vrooli/data/vrooli/book-studio/editions/<edition-id>/presentation
```

It writes `walkthrough.html` (a readable slide deck), `walkthrough.mp4` (a captioned video from
the retained proof spreads), and copies cover/spread previews under `presentation/assets/`.
Register `walkthrough-page` and `walkthrough-video` as supporting parts of the exact-version
deliverable record so the proof queue's video shelf and the decision sheet pick them up. The
generator reads captions from the edition source and renders cover options, every spread, and
a final checklist/rating slide; nothing in the canonical edition is modified.

Scenario storage roots (`<runtime-home>/data/vrooli/<scenario>` or one declared entry below it)
are deliverable owner homes. Register an exact proof in place there—for example under
`book-studio/editions/.deliverables/`—so the proof queue reads scenario-owned bytes directly
without copying them into a research run.

## Ground rules

- A scenario store never becomes a deliverable owner by copying. Register a new exact version in its own owner home or add a store adapter that returns canonical refs.
- A link by logical id is not proof of identical bytes: the index keeps `match` (`sha256`, `logical-id` or `none`) and the compared hashes.
- Import time is not delivery date. Book dates prefer the proof/edition timestamp; video dates prefer the file mtime or review date, never the catalog import timestamp.
- `partner` answers live in deliverable verdicts. A `weekly_outcome` or `partner_summary` alone is a proposal, not approval.
