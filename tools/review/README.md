# Review

The shared review reader: one queryable view over the deliverable records, for any owner. A studio is an **owner plus
the kinds it reviews**; its own review script is a thin wrapper over this one, so every studio's review surface, every
agent and the research climb read the same thing.

## Where the pieces live

- [`tools/deliverable-records`](../deliverable-records/README.md) owns every judgement: a version manifest, operator
  verdicts, critic critiques, owner dispositions, blind comparisons, **related-work flags** and the **parts** a finding
  points at.
- [`tools/assessment`](../assessment/README.md) scores them: one number per aspect, sensor trust (earned from operator
  orderings or from planted defects via [`calibrate.py`](../assessment/calibrate.py)), a **declared aspect vocabulary**
  ([`aspects.json`](../assessment/aspects.json)) and a routed worklist.
- **This tool** reads those two and answers the studio's questions, writing nothing of its own.

## What a studio is

A studio is an **owner plus the kinds it reviews**. The mapping lives once, in `STUDIOS`
([`review_reader.py`](review_reader.py)), so `--studio <name>` derives both; a studio's own script is a thin wrapper
over this reader and nothing else is per-studio.

| Studio | Owner | Kinds |
|---|---|---|
| Prose Studio | `data/vrooli/prose-studio/outreach` | `copy` |
| Book Studio | `data/vrooli/book-studio/editions` | `book`, `book-page`, `cover`, …, `workbook` |
| Video Studio | `data/vrooli/video-studio` | `film`, `video`, `animatic`, `walkthrough` |
| Web Studio | `data/vrooli/web-studio` | `landing-page`, `prototype`, `ux-preview`, `walkthrough` |

Web Studio owns no deliverables of its own yet: its pages live in research topics and portfolio pages, so it reads the
portfolio queue filtered to its kinds (`--studio web-studio list --portfolio`) until a bridge brings them under its home.

## Commands

```sh
# one studio, its owner entry and kinds derived from the registry
python3 tools/review/review_reader.py --studio prose-studio list
python3 tools/review/review_reader.py --studio book-studio list
python3 tools/review/review_reader.py --studio web-studio list --portfolio   # web kinds across the portfolio
python3 tools/review/review_reader.py --owner ~/.vrooli/data/vrooli/book-studio/editions list --kind book

# the operator's whole queue: every reviewable deliverable across the portfolio, one list
python3 tools/review/review_reader.py --runtime-home ~/.vrooli list --portfolio

python3 tools/review/review_reader.py --owner DIR show <deliverable_id>          # the exact artifact + findings + flags
python3 tools/review/review_reader.py --owner DIR verdict --record verdict.json  # record a verified operator verdict
python3 tools/review/review_reader.py --owner DIR flag --from <id> --aspect <a> --to <id>   # flag related work
python3 tools/review/review_reader.py aspects --kind copy                        # the declared aspects for a kind
python3 tools/review/review_reader.py owners                                     # the improvable owners a process finding may name
```

`list` returns one item per version: its number and who decided it, what is still open (operator problems, failed
checks, an untrusted critic, a **related-work flag**), and whether it may close. `show` adds the exact artifact text,
its parts, and every recorded verdict, critique, flag and disposition. `verdict` and `flag` write through the shared
writers, so the studio and the climb cannot drift.

## Library

```python
import review_reader
review_reader.build(owner, kinds=["copy"])          # one owner (or a list of owners)
review_reader.build_portfolio(runtime_home)         # every reviewable deliverable, one queue
review_reader.show(owner, deliverable_id)           # the artifact + judgements
review_reader.record_verdict(owner, verdict)        # through tools/deliverable-records
review_reader.propagate(owner, source, aspect, [targets])   # related-work flags
review_reader.aspects(kind)                          # the declared vocabulary
```

`python3 -m pytest tools/review` covers it. A finding about one part of a version carries `parts`; a finding about a
process carries an `owner`; a finding that concerns another version is a flag. The rules are proved in
[`Assessment.lean`](../assessment/Assessment.lean).

## The unified review desk

`review_queue.py` renders the whole portfolio as one self-contained HTML desk — a snapshot the operator opens to see
every deliverable, each shown in its own way: a cover or illustration shows its art (images are inlined), a film shows a
play tile, a page shows a link, prose shows its opening lines. It is searchable, filterable by kind, sortable
(recent / name / open first) and can hide everything with nothing open; all inline, nothing loads from the network.

```sh
python3 tools/review/review_queue.py --runtime-home ~/.vrooli --out ~/.vrooli/portfolio/review-desk.html
python3 tools/review/review_queue.py --kind copy --kind book       # limit the desk to some kinds
python3 tools/review/review_queue.py --no-embed                     # link previews instead of inlining images
```
