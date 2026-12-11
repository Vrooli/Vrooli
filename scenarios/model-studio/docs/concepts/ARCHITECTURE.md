# Architecture

```
browser / CLI
     |
     v
model-studio API (Go stdlib, loopback)
     |  read: studio report --json, studio drilldown --json
     |  stream: jobs watch --follow --json (SSE)
     |  write: closed forge action argv
     v
resource-model-forge
     |
     +--> ledger, datasets, experiments, adapters, catalog
     +--> serving owner projections
```

The API has no database. It projects the resource's durable state and returns
the resource's JSON unchanged where possible. The action layer validates the
closed action name and required fields, builds an argv, and returns the exact
command, stdout, stderr, and error.

The dashboard is one embedded HTML document. It renders the report's lineage
nodes and edges as an interactive SVG, follows job progress through
`GET /api/jobs/{id}/events`, opens per-case experiment comparisons through
`GET /api/experiments/{id}/drilldown`, and projects workers, assignments, and
paired experiment statistics. It uses `textContent` for all operator
data and never injects untrusted HTML.
