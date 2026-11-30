# Vrooli Memory

Capture observations, retrieve related context, and inspect the original evidence.
Source Ledger owns the append-only journal and derived recall indexes. Vrooli
Memory provides the shared agent CLI and API. Search Hub queries the same
Source Ledger recall provider.

## Personal and team access

The CLI uses a Unix socket authenticated by the operating system for personal
memory. From the machine running Vrooli, run `vrooli-memory browser` to open the
private Memory UI. Open its one-time link and leave the terminal running while
you use the session. An ordinary Web Console proxy or TCP request needs a
verified identity and a Source Ledger grant for the requested team scope. The
private browser session supports personal journal and recall operations. Harness
and policy administration use the local CLI.

Native harness files keep curated instructions and a managed command for live
`vrooli-memory recall wake`. Startup replaces previous generated wake snapshots
in the managed block. Live recall applies current access and source trust before
returning evidence. `vrooli-memory harness project --dry-run` previews the live
rendering for the local owner. An active browser revalidates visible evidence
every 15 seconds and on focus, and hides the previous result during a refresh.

## Shared observations

```sh
vrooli-memory remember --evidence "run-239" "Browser capture times out on remote sessions"
vrooli-memory remember "Voice cloning is missing from the editor" "Local browser capture works after the fix"
vrooli-memory recall "browser capture setup"
vrooli-memory recall --category "bug reports" "remote browser capture" --limit 5
vrooli-memory recall --category "capability gaps"
vrooli-memory recall zoom --scope agent-memory <node-id>
```

Give each observation its own argument. Options apply to the whole batch, so use
separate calls when observations have different evidence. Record corrections as
new observations and name the conditions you verified. Exact retries can reuse
a request key and the same payload.

### Read the results

- Start with a specific topic, scenario, symptom, or environment. Use
  `--category` when you need a category filter. A category-only query lists
  results from that category. The default scope is `agent-memory`.
- Recall ranks summaries and observations. In JSON output, `score` helps explain
  result order within that query. Use the printed `recall zoom` command to inspect
  the underlying observations and any recorded evidence before acting. Follow
  constituent summaries as needed. For a JSON result, pass the hit's `node_id`
  and `scope`.
- A lexical fallback still returns text matches when semantic ranking is
  unavailable. A pending category index can leave related observations out of
  filtered results. In either case, broaden or rephrase the query before
  concluding that evidence is missing. Check `degradations` in JSON output.
- For federated results, see [opening Memory evidence from Search Hub](../search-hub/docs/reference/cli-commands.md#agent-memory).

### Subscriber intelligence

With a dedicated `VROOLI_SUBSCRIBER_ACCESS_TOKEN` available to the CLI, use
`vrooli-memory recall --subscriber-intelligence "query"` to send the explicit
query and result limit to the configured Search Hub subscriber provider. Its
results appear as request-scoped evidence. Subscriber outages and expired access
are reported alongside local results. The journal and native harness files
receive no subscriber payload from recall.

Scenario QA uses recall and source evidence to investigate defects. Its case
accounts record current findings by environment or condition. A verified local
fix can coexist with an open remote failure. See the [Scenario QA operating
guide](../../docs/scenario-qa/README.md).

## Learning capture contract

Program Runtime records an immutable attempt tree for a learning task.
The root owns task identity. Child steps retain inputs, outcomes, and parent
order. Delivery retries reuse the frozen finish intent.

Structured notes use the vocabulary in
[`note-kinds.json`](.vrooli/program-runtime/note-kinds.json). See the
[Program Runtime learning contract](../program-runtime/docs/guides/program-contracts.md)
for attempts, recall, choice, notes, and outcome comparisons.

## Running the scenario

Use `make setup` and `make start` in this directory. Run `make test` for the
scenario suite.

| Need | Start with |
|---|---|
| Install and configure | [Quick start](docs/QUICKSTART.md) |
| Understand the service boundary | [Architecture](docs/concepts/ARCHITECTURE.md) |
| Work with scopes, facets, and learning | [Vrooli Memory skill](skills/vrooli-memory/SKILL.md) |
| Look up interfaces | [CLI commands](docs/reference/cli-commands.md) and [API endpoints](docs/reference/api-endpoints.md) |
| Run and troubleshoot | [Runbook](docs/operations/RUNBOOK.md) and [Observability](docs/operations/OBSERVABILITY.md) |
