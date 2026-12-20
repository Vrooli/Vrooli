# Deliverables: prose is text and presentation

A finished piece is rarely just a string. It is a blog with an embedded chart, a
script with a storyboard image, a report with a diagram, a PDF a reader can hold.
Prose Studio therefore treats a document's *figures* and its *rendered
deliverable* as first-class, durable outputs, not temporary files.

The whole path is data-driven: the document owns its figures as **data** (a chart
is a spec, not a picture), the service draws them and renders the deliverable
into its declared storage, and `tools/deliverable-records` registers the result.

## Where deliverables live

Every studio writes its retained output into its own declared storage class.
Prose Studio declares `deliverables` in `.vrooli/service.json`:

```json
"deliverables": {
  "rung": "owned", "kind": "dir", "class": "data", "subpath": "deliverables",
  "regenerable": false
}
```

so the durable home is `<runtime-home>/data/vrooli/prose-studio/deliverables/`.
Nothing writes a deliverable to a source tree or an ad-hoc temporary directory:
the location is a declared storage entry, resolved at run time and passed to the
service as `Service.SetDeliverablesDir`.

## Figures belong to the document

A document carries an `assets` list. Each figure is either a **chart** (drawn
from a spec: a title and one or more labelled series) or an **image** (bytes with
a media type). The chart spec, not the picture, is the durable truth, so the same
numbers always draw the same figure on any renderer.

```bash
# Attach a chart drawn from the document's own figures.
prose-studio prose document-asset-add --id itt-doors --asset-json '{
  "kind": "chart",
  "caption": "The detector on this script family",
  "chart": {"title": "AI-likelihood", "x_label": "Script", "y_label": "Score",
            "series": [{"label": "ai-likelihood", "points": [
              {"label": "itt-doors", "value": 0.004},
              {"label": "itt-names", "value": 0.008}]}]}}'

# Or from a file, and remove one by id (document-show lists the ids).
prose-studio prose document-asset-add --id itt-doors --asset-file chart.json
prose-studio prose document-asset-remove --id itt-doors --asset-id itt-doors-chart
```

Adding a figure with an id that already exists replaces it, so a corrected chart
does not accumulate beside its draft. A chart is bounded data; an image is
bounded bytes (≤ 2 MiB) and its digest is derived, never trusted from a caller.

## Render a deliverable

```bash
prose-studio prose document-render --id itt-doors --pdf \
  --title "In This Town Every Door Leads To The Same Hallway" \
  --byline "Prose Studio · In This Town script"
```

The service writes, under `<deliverables>/<id>/`:

| File | What it is |
|---|---|
| `index.html` | Self-contained: charts and images are embedded, so it opens with no external files. |
| `index.md` | The Markdown source, figures referenced under `assets/`. |
| `index.pdf` | Written when a headless browser is available. Its absence is not an error. |
| `assets/` | The figure files (a chart as `.svg`, an image with its own extension). |
| `deliverable.json` | A manifest of what was written. |

The same work is available as a Connect method (`RenderDeliverable`) and as the
REST exception `POST /api/v1/prose/documents/render`, so any client — the UI, the
CLI, another scenario — renders through one path and the service owns the write.

## Register the deliverable

The retained-output owner keeps one manifest per version. Register the rendered
deliverable so reports and review services can be rebuilt from it:

```bash
python3 tools/deliverable-records/deliverable_records.py register \
  --runtime-home ~/.vrooli \
  --owner ~/.vrooli/data/vrooli/prose-studio \
  --record itt-doors-record.json
```

The manifest (`.deliverables/<id>/<version>/manifest.json`) pins the primary file
and each `part` (`markdown-source`, `pdf`, …) by path, size and digest, and
records `made_with` — the model and its licence — so a reader can see how the
output was made. The `made_with` list comes from the document's provenance.

## Batches

`scripts/generate_batch.py` generates a batch of documents and draft text. It
writes to the owner's storage: pass `--owner` or `--runtime-home`, or set `outdir`
in the manifest; it refuses to run without a durable location.

## The sibling studios

The same pattern — declared storage, durable output, one registration ledger —
already holds across the studios, and prose-studio now matches them:

- **Book Studio** declares `editions`, `quality` and `portfolio` and registers
  via `deliverable-records`.
- **Video Studio** retains managed review masters and thumbnails under its `data`
  class; its improvement skill records judgements through `deliverable-records`.
  No production code writes to the system temporary directory.
- **Web Studio** keeps an agent-facing `works` inbox and immutable exact-version
  snapshots under `data`; its upload staging lives under the data root
  (`<data>/.tmp`), not the system temporary directory. It, too, records through
  `deliverable-records`.

A studio writes retained bytes into a declared storage class and registers the
result; no studio hands a caller a path in `/tmp` and calls it delivered.
