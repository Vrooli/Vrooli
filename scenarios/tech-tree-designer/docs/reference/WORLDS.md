# Work with Atlas worlds

A world holds one design and its history. To explore an alternative, fork the revision you want to change. A fork has its own revision counter and records the original world and revision. Changes in either world leave the other intact.

## Choose a starting point

| World | What you can learn |
| --- | --- |
| Learning systems (`learning`) | Explore a 100-application education plan. The 164 placements, three proposed connections, ten releases and twenty markets illustrate a design. The market figures are assumptions. |
| Repository ontology (`repository`) | Inspect a snapshot of local capabilities, typed edges, fulfillment notes and coverage exclusions. An empty installation starts with the macro topology in `data/seed/macro_topology.json`. |
| Atlas direction (`atlas`) | Trace the reasoning behind Atlas, the claims that need evidence and the tests that could change the design. |

Startup adds each missing world once. It preserves existing revisions, including edits to a starter world. A later update to an example only affects a new installation of that example. **Import ontology** reads a fresh snapshot from the local ontology service into a new world. If the source is empty, the explicit import is empty. The Scale study is a generated, read-only UI exercise.

The ontology snapshot preserves source IDs on valid placements and records the original classification separately from the displayed hierarchy. An observed fourth level alone cannot establish that someone implemented an application. Existing fulfillment records become proposals. Duplicate macro edges retain their original multiplicity in `sourceOccurrences`. Look for `quarantine-tile`, `quarantine-edge` and `quarantine-connection` when a record cannot be placed. An oversized document stays in the source and its placeholder records the original size. Legacy plans and their protocol text remain in their own tables.

## Inspect without writing

These examples use the installed scenario CLI. Add `--json` for automation. It emits the protobuf field names in snake case.

```bash
tech-tree-designer world list
tech-tree-designer world load atlas --kind tile --parent ''
tech-tree-designer world load learning --kind tile --query 'turn queue'
tech-tree-designer world load learning --target seat-handoff
tech-tree-designer world history learning --kind tile --id turn-queue
tech-tree-designer world load learning --revision 1 --kind tile --id turn-queue --json
```

`--parent ''` returns root placements. Omit `--parent` to include all levels. Other filters combine by intersection. Search matches text inside the stored JSON, including field names. A world with more than 10,000 records requires at least three characters for a text search. Use an exact ID for a shorter key.

When the response has `next_cursor`, repeat the same operation and filters with `--cursor`. A cursor binds the query to this database and its selected revision. A later commit cannot move or remove a result on a subsequent page. Directory pages pin both membership and the listed head revisions. History is newest first. Both `--kind` and `--id` are required to narrow history to one record, including its removals.

## Make an independent experiment

This example creates one world and commits two changes together. It uses Bash, jq and uuidgen. Keep the request IDs and the exact change file if you need to retry.

```bash
create_id=$(uuidgen)
edit_id=$(uuidgen)
experiment=$(tech-tree-designer world create "Offline lab trial" \
  --from learning --source-revision 1 --request-id "$create_id" --json |
  jq -er '.world.id')
edits=$(mktemp)
cat > "$edits" <<'JSON'
[
  {"kind":"tile","id":"offline","data":{
    "id":"offline","name":"Offline labs","kind":"sector","parent":""
  }},
  {"kind":"tile","id":"sync","data":{
    "id":"sync","name":"Synchronize work","kind":"domain","parent":"offline"
  }}
]
JSON
tech-tree-designer world commit "$experiment" --expected-revision 1 \
  --request-id "$edit_id" --message "Explore interrupted lab sessions" \
  --from-file "$edits" --json
tech-tree-designer world history "$experiment" --kind tile --id sync
tech-tree-designer world load "$experiment" --revision 2 --parent offline
```

To start empty, omit the source options. To capture current ontology data, replace the source options with `--import-ontology`. To remove a document supply `{"kind":"tile","id":"sync","remove":true}`. Removing a parent requires moving or removing its children in the same transaction.

A successful commit creates one revision. If an acknowledgement goes missing, retry the same request with its original ID, change order and JSON bytes. Atlas returns the saved receipt even if someone has since committed another edit. A changed payload with that ID or an out-of-date base produces a conflict. Read history, inspect the latest revision, reevaluate the change and submit a new request ID for a changed intention. A failed validation rolls back the whole commit. Creation IDs are unique across the database. Commit IDs are scoped to one world.

## Integrate through Connect

The [AtlasService contract](../../../../packages/proto/schemas/tech-tree-designer/v1/atlas/atlas.proto) exposes ListWorlds, CreateWorld, LoadWorld, CommitWorld and ListHistory. A returned document carries the revision that introduced its bytes *in that world*. Its enclosing world carries the revision being read. A fork starts at revision 1 and shares immutable document bytes with its source. Closing a version preserves its earlier value. SQLite stores the revision interval with an exclusive end.

Use a JSON object with a string `id` equal to the document ID. The CLI accepts the object under `data` or a serialized string under `json`. Connect takes the serialized object under `json`. Use a lowercase kind starting with a letter, followed by lowercase letters, digits or hyphens. A commit may touch a given kind and ID only once.

| Boundary | Limit |
| --- | --- |
| Page | 100 records by default, at most 500 and at most 1 MiB. Continue even if a page is shorter than requested and has a cursor. |
| Commit | Up to 1,000 changes, 4 MiB request and 2,048 bytes of message |
| Document | 128 KiB, 64 nested levels, unique JSON keys, 48 characters for kind and 512 bytes for ID |
| Service | 16 admitted requests. A full queue returns resource exhausted. A size violation needs a smaller request. |
| Release shortlist | 12 applications including all prerequisites. Cycles and missing prerequisites invalidate the commit. Pending costs require `costUnknown: true` and zero stored cost. |

The server checks hierarchy, connection targets, market links, releases and contract and simulation shapes. Extension records have common envelope checks. Their domain-specific meaning must be checked by the reader. A successful commit establishes what was recorded. It cannot certify a contract, approve a proposal, change the repository or authorize a deployment.

Keep exports private. They can contain original thoughts and evidence. An export covers the selected world at one revision. Use a coherent SQLite snapshot for complete recovery. See [revision-bound review](REVIEW.md), the [data model](../concepts/DATA.md) and the [qualification and rollback rehearsal](../internal/WORLD-QUALIFICATION.md).
