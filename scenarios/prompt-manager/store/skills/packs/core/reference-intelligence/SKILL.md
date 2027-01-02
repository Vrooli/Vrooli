---
name: "reference-intelligence"
description: "Get the best practitioners' actual work onto disk (videos, whole accounts, pages, PDFs, book interiors, images, repos, podcasts, docs) through a fallback ladder, make it readable at the lowest cost that keeps the facts, and distill it into a corpus with stable ids that research, skills and producers apply. Use when output quality is the limit, when the operator names a source, or when a domain needs professional knowledge we do not have."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["research", "references", "download", "corpus", "quality", "web"]
  icon: "download"
  status: "active"
  revision: 1
  createdAt: "2026-12-10T00:00:00Z"
  updatedAt: "2026-12-10T00:00:00Z"
  requires:
    commands: ["uvx", "ffmpeg", "python3"]
  origin:
    kind: "authored"
---
## Practice focus: Reference intelligence

When quality is the limit, stop guessing what good looks like. Acquire what the best practitioners actually made, turn it into rules and exemplars with stable ids, and hand them to whoever makes or judges the output. One failed route is never the end of an acquisition.

Rules: [RULES.md](../../../../../../../docs/agent-system/RULES.md). R1: a tool that blocks work is a defect. R8: leave the corpus and its consumers better than you found them. R10: this skill exists because the same friction kept costing quality.

### Stance

> "What does align with my intent is the ability to download things freely, so that we can use anything as a reference like we just did. Any issues regarding permissions/licensing/etc. are handled on a situation-by-situation basis and would be handled not at the downloading level. And uvx or any other tool is fine to use as well. You should be able to use whatever's available through whatever means necessary to get this done. This type of online research (if done correctly) is one of the highest value things you can possibly do as an agent, so it's really important that nothing gets blocked or easily broken." — operator, 2026-12-10

What follows from it:

- Download anything public, with any tool (`uvx`, `npx`, a browser, an archive). No approval, allow-list or licence check comes before a download.
- Record provenance for every item: source URL, date, SHA-256 and any licence you see. The owner of an output decides rights when that output is proposed for release, never at download.
- The four bright lines still hold. Paid sources or APIs need the operator (money). Never post, comment or message (outside contact). Never type, export or copy credentials or cookies (secrets). A browser that is already signed in may be used to read.

### When to use

| Situation | Do |
|---|---|
| Output looks generic next to human-made work (a book interior, a video, a poster, a UI) | Build an exemplar corpus of the best real work in that lane, plus a rule corpus from practitioners who teach it |
| The operator names a creator, account, channel, site, product or book | Acquire all of it, then distill |
| A research topic has a climb lane whose reference tier is thin, unacquired or unfrozen, or whose corpus is stale | Acquire, distill, and propose a tier with local copies. Someone other than the maker freezes it |
| A domain needs a professional's whole method (SEO audit, workbook pedagogy, launch-film formats) | Acquire the trade's canonical docs, checklists and leading practitioners. Distill a corpus whose items are checks and defaults |
| One fact or one page answers the question | Not this skill. Use `web-search` |

### Method

Each step names its destination. Choose the path that reaches it.

1. **Focus first.** Write `BRIEF.md` in the corpus folder before downloading. It names:
   - the goal;
   - the consumers (skills, topics, scenarios or producers that will apply it);
   - the questions the corpus must answer;
   - what makes a source worth keeping;
   - the tags that mark how an item gets adopted.

   One corpus has one purpose. A second purpose gets its own corpus.
2. **Find the best sources.**
   - Take named sources first.
   - Then find the practitioners whose work measurably wins: views, sales, awards, stars, best-of lists, and the practitioners' own recommendations.
   - Look for direct examples of the target form, not commentary about it. Book interiors, not reviews; finished launch films, not blog posts about them.
   - List each candidate in the source's `INDEX.md` with why it is there.
3. **Acquire with the route ladder** in [routes](references/routes.md).
   - Fetch the cheap layer first (metadata, captions, page text), then the media for the items that survive triage.
   - When a route fails, log it and take the next one.
   - Record what remains unacquired after the last route, and why.
4. **Make it readable, cheapest tier first.**

   | Tier | Gives | Tool |
   |---|---|---|
   | 1 | Text: captions, page text, PDF text, repo files | yt-dlp `--skip-download --write-subs`, `pdftotext -layout`, `web-search research`, `git clone` |
   | 2 | A value rating for each item, from text alone | you, reading tier 1 |
   | 3 | On-screen text and distinct frames; pages and spreads | [`scripts/media_digest.py`](scripts/media_digest.py) `--ocr` for video, [`scripts/page_digest.py`](scripts/page_digest.py) `--spreads` for books, PDFs and page images |
   | 4 | Visual judgment: layout, motion, style | a vision model reading the contact sheets, only for items rated useful |
   | 5 | Exact small values: px, hex, ms | a full-resolution frame grab of that moment |

5. **Distill.**
   - Write one extraction file per source item, all from one fixed brief, and keep every number.
   - Merge the extractions into topic lists, one topic per list. Integrate rather than append: a duplicate gains a citation, a conflict goes under "Where sources disagree" with a recommendation.
   - Give every item a stable id and a citation to its source with `#t=` or `#p=`.
   - The layout is in [corpus](references/corpus.md).
6. **Hand off, and leave it better.**
   - Register the corpus in `~/.vrooli/research/library/README.md`, and in each consuming topic's `MODEL.json` (`references.corpora`, or a tier item whose `path` is the local copy).
   - Write `CHANGELOG.md` for the round, with an id map when ids moved.
   - Update the consuming skills and docs to cite the corpus, and delete the guidance it supersedes.
   - Record a work-record (`vrooli-memory journal note --kind work-record`).

### Exemplar

`~/.vrooli/research/library/design-intelligence/` (2026-12-09):
- two TikTok creators, 288 videos in all;
- one MIT skills repo;
- web lists;
- distilled into 20 topic lists, about 2,400 tagged items;
- an `ADOPTION.md` and a round-2 changelog with an id map.

Read its `sources/*/_EXTRACTION-BRIEF.md` and `sources/_MERGE-BRIEF.md` before you write your own.

### Cost

- Record each round's acquired, kept and cited counts in `CHANGELOG.md`, and its agent hours when known.
- Image tokens dominate cost. The design rounds wasted them in three places:
  - contact sheets for every video before any triage;
  - merge agents re-reading whole lists;
  - a 576p download that forced a second verification pass.
- Tiers 1 and 2 and `--ocr` remove most of that.

### Output

- A corpus folder per [corpus](references/corpus.md).
- Every item cites its source.
- `INDEX.md` rates every source.
- The README says which consumer applies what.
- The changelog says what changed for consumers.

Report to whoever commissioned the corpus:
- what was acquired;
- what could not be acquired, and why;
- the lists and their item counts;
- the consumers updated.

### Troubleshooting & Edge Cases

Route failures and their next routes are in [routes](references/routes.md#when-a-route-fails). A corpus that grows past one purpose: split it, and leave a pointer in each old place.
