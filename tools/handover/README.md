# Handover — moving a matured capability out of the topic, and proving it

A research topic grows capabilities: skills, knowledge, feedback loops, templates. When one matures it
should move to the **scenario that owns it**, the topic should **shrink**, and the move should be recorded
so the topic's landing figure is real. Without this, a topic keeps its files forever and nothing measures
whether its work ever became product.

## The rule

1. **A capability lands in a project home, never back in the topic.** `destination` must start with
   `scenarios/`, `packages/`, `templates/`, or `docs/`.
2. **The source is removed.** A recorded handover whose source is still in the topic is a defect — the
   topic did not shrink. `handover.py check` fails on it.
3. **The move is recorded** with what moved, where, how big, and its digest.

## The figure

`handover.py measure` reports the topic's **landing ratio**: `landed_bytes / (landed_bytes + remaining_bytes)`,
where `landed_bytes` counts only handovers whose source actually left, and `remaining_bytes` is what is still
in the topic. It also lists every source that was recorded but not removed. That ratio is the topic's shrink
figure — high means the topic has mostly become product; low means it is still holding its own weight.

## Commands

```sh
# record one handover (idempotent)
cat > h.json <<'JSON'
{"at":"2026-12-18T10:00:00Z","kind":"skill","source":"skills/cover-style/SKILL.md",
 "destination":"scenarios/cover-scenario/skills/cover-style/SKILL.md","by":"owner",
 "note":"matured into the covering scenario","bytes":4096,"sha256":"<64-hex>"}
JSON
python3 tools/handover/handover.py record  --topic <topic-dir> --record h.json
python3 tools/handover/handover.py measure --topic <topic-dir> [--json]
python3 tools/handover/handover.py check   --topic <topic-dir>   # exit 1 on a source left behind
```

The ledger is `<topic>/HANDOVERS.jsonl`. `kind` is one of `skill`, `knowledge`, `feedback`, `capability`,
`template`, `tool`.

## For the climb

`handover.reading(topic)` turns the figure into one `$defs/readingLine` row — `ws: _supervision`, metric
`handover_ratio`, unit `ratio` — so a climb can read how much of a topic has landed with no terminal step.
It is `None` until something has actually been handed over, so a topic that has landed nothing adds no reading.

## Tests

```sh
python3 tools/handover/test_handover.py
```
