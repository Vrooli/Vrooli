# Quickstart

Get Knowledge Observatory running and perform a first search in under 5 minutes.

## Prerequisites
- Qdrant and Postgres resources running (required). Optional: Ollama for embeddings.
- Scenario installed via Vrooli lifecycle.

## Start the scenario
From the scenario directory:

```bash
make start
```

Find the assigned ports:

```bash
vrooli scenario status knowledge-observatory
```

## Open the UI
Navigate to the UI port reported above:

```
http://localhost:${UI_PORT}
```

The dashboard surfaces health status and quick links. [REQ: OT-P0-006]

## Run a governed documentation search (CLI)

```bash
knowledge-observatory knowledge-base search --query "How do scenarios work?" --scope scenario --target knowledge-observatory --limit 5 --json
```

This uses the governed source-grounded search interface. [REQ: OT-P0-001]
[CODE: cli/domains/knowledgebase/register.go]
[CODE: api/search.go]

## Inspect repository documentation (CLI)

```bash
knowledge-observatory knowledge-base search --query "scenario architecture" --scope scenario --target knowledge-observatory --limit 5 --json
knowledge-observatory knowledge-base inspect --path scenarios/knowledge-observatory/README.md --limit 3000 --json
```

These commands read the repository documentation already discovered by the indexer. Knowledge Observatory has no generic record-ingest CLI; see the [CLI reference](reference/cli-commands.md#knowledge-base) for the supported commands.
[CODE: cli/domains/knowledgebase/register.go]
[CODE: cli/manifest.json]

## Next steps
- Explore the graph view in the UI or via CLI. [REQ: OT-P0-003]
- Review health/quality metrics. [REQ: OT-P0-002]
- Run `knowledge-observatory docs audit knowledge-observatory` to check doc structure, traceability refs, and marked inline `path:` / `doc:` refs.
- See: [DOC: docs/guides/getting-started.md#end-to-end-flow]
