# Corpus layout

A corpus lives in `~/.vrooli/research/library/<slug>/`. The slug names the subject, never a date, because a corpus grows across rounds. Every topic, skill and producer may read any corpus. The library's `README.md` lists every corpus.

```
library/<slug>/
  README.md        purpose, consumers, the list table, adoption notes, known gaps
  BRIEF.md         goal, consumers, questions, source bar, tags (method step 1)
  CHANGELOG.md     one section per round: sources added, structural moves, counts, cost, route failures
  ADOPTION.md      optional: recommendations for how consumers apply it
  lists/NN-<topic>.md
  exemplars/<lane>/   optional: the local copies a climb tier points at (pages, frames, clips)
  sources/
    _MERGE-BRIEF.md
    <source>/      INDEX.md (value-rated), _EXTRACTION-BRIEF.md, <item>.md, raw/, _pipeline/
```

## Lists

- One topic per list. Integrate a new round into the lists; never append a round section.
- Each item starts with a stable id in bold: `- **<slug>** — <the rule, with every number>`. The slug is unique in its list and never changes when items are inserted, moved or renumbered. Consumers cite `<list file>#<slug>`.
- A tag says how an item gets adopted. Use the corpus brief's tags. Examples: `[token]` `[default]` `[check]` `[judgment]` for design; `[audit]` `[fix]` `[schedule]` `[monitor]` for SEO.
- Every item cites at least one source with a timestamp (`#t=`) or page (`#p=`) where one exists.
- End each list with "Where sources disagree" (each conflict with a recommendation) and "Open questions".

The design-intelligence corpus predates the stable-slug rule: its consumers cite ordinal ids and use the round-2 id map.

## Sources

- `INDEX.md` has one row per acquired item: id, title, date, a measured signal (views, sales, stars), the value rating (`high`, `medium`, `low` or `none`) and the extraction file.
- An extraction file has front matter (`id`, `url`, `date`, `kind`, `topics`, `value`), then Items, Examples shown and Notes. Keep the source's own numbers and attributions.
- `raw/` holds the readable layer (`text/<id>.json` from `media_digest.py`, page text). Media files stay in the run's scratch space unless a climb tier or exemplar needs the local copy; such copies go under `exemplars/`.

## A new round on an existing corpus

1. Snapshot the lists before merging.
2. Merge, with one writer per list.
3. Write the round in `CHANGELOG.md`: what was added, what moved, counts before and after, and who must act.
4. If a consumer keys on ids that moved, ship an id map (`CHANGELOG-<round>-idmap.csv`, old id to new id).
