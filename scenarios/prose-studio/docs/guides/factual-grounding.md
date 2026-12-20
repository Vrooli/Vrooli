# Factual grounding and citations

A research-backed run is generated from evidence fetched through the
`web-search` scenario. Prose Studio records that evidence on the run and, on
completion, produces a **grounding** review: for each concrete sentence in each
draft, whether a supplied source supports it.

## Producing a grounded draft

```sh
# a research question (web-search finds and pins passages)
prose-studio write "Explain the Riemann hypothesis for a general technical reader." \
  --situation article --research-query "Riemann hypothesis statement and significance" \
  --count 1 --wait --json

# or exact sources (up to four); use this when a broad query cannot be established
prose-studio write "…" --situation article \
  --source-url "https://en.wikipedia.org/wiki/Riemann_hypothesis" --count 1 --wait --json
```

A resource-bounded, credentialless query that the search service cannot
establish fails closed:
`research: web search could not establish the claim (evidence_requirements_unmet)`
— with the recovery path in `evidence.recovery`. Supply exact `--source-url`
values instead. This is deliberate: the scenario will not write a "factual" piece
from evidence it could not obtain.

## Reading the grounding review

The run carries `evidence.citations` and a `grounding` list, one finding list per
draft:

```json
"grounding": [[
  {"text": "First posed in 1859 [1], …", "citations": [1], "supported": true},
  {"text": "Sales grew 63% last quarter [1].", "citations": [1], "supported": false,
   "reason": "cited a source, but the supplied passage does not state this"}
]]
```

A sentence is **supported** when it shares enough distinctive wording with a
supplied excerpt that it cited (`[n]`), or — with no marker — with any supplied
excerpt. It is **flagged** ("unsupported") when it makes a concrete claim (a
quantity or a claim verb) with no such support.

## What this is, and is not

It is a **mechanical attribution check**, not verification. It reliably catches:

- a concrete claim with no source at all;
- a **bogus citation** — a `[n]` marker attached to a sentence the cited passage
  does not state (the strongest failure: a model can attach a marker to anything,
  so a marker alone is never accepted as support).

The verdict is decided by the **source**, never by how plausible or surprising a
sentence seems (R2): a recent or otherwise surprising statement that its source
states is **supported**, and a mundane statement its source does not state is
**flagged**. Never call a claim false, or a model hallucinating, because it
describes something new or unexpected — check the cited passage.

It does **not** establish truth. A fluent, false sentence that reuses the source's
own vocabulary can still read as "supported". Treat the review as a checklist for
a human reader, not a guarantee — which is exactly what the scenario's
`limitations` say: it "does not verify facts, sources or catch every unfinished
detail."

The strongest lever on faithfulness is the **writer**: the hosted human-voice
model when available, otherwise a local writer measured with the local detector
(see [ai-detection.md](ai-detection.md)); the grounding review bounds the damage
of the ones that remain.
