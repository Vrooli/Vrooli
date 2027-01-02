# CLI Commands — Prose Studio

The [manifest](../../cli/manifest.json) describes the command grammar for CLI Health. The `prose` group uses typed Connect bindings. The writing, corpus and training handlers in [cli/domains](../../cli/domains) parse their own flags for the scenario’s REST operations. Keep both in sync when adding a verb. The scenario installs the binary during setup.

The [CLI manifest schema](../../../../.vrooli/schemas/cli-manifest.schema.json) describes governance, local bindings and RPC commands. After an intentional manifest change run `UPDATE_CLI_EVIDENCE=1 go test -run TestPrimitiveEvidenceArtifactCurrent .` from `cli` and inspect the regenerated evidence before running `go test ./...`.

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start prose-studio` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `prose-studio status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
prose-studio status
prose-studio status --json
```

### `prose-studio configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
prose-studio configure api_base http://localhost:15001/api/v1
```

Read values back without an argument:

```bash
prose-studio configure api_base
```

## Writing and training commands

| Task | Command | What to keep |
| --- | --- | --- |
| Write or revise from a brief | `prose-studio write "Explain the change" --local-only --json` | Run ID, situation and exact evidence |
| Reopen a queued run | `prose-studio write status "$RUN_ID" --wait --json` | Terminal status and model receipt |
| Find a draft | `prose-studio write desk list --status review` | Project and piece IDs |
| Inspect the working copy | `prose-studio write desk open --piece "$PIECE"` | Generation and revision ID |
| Check sample eligibility | `prose-studio corpus check "$SET_ID"` | Counts and validation issues |
| Inspect local resources | `prose-studio training readiness` | Observed hardware and missing requirements |

See [revision commands](../guides/studio-v5.md), [classic writing controls](../guides/writing-desk.md) and [training operations](../guides/training.md). A piece ID identifies editable writing. A run ID identifies a generation and a request ID identifies feedback. Never interchange them.

For long works, [write and resume a manuscript](../operations/MANUSCRIPT.md) with `prose-studio write manuscript --plan "$PLAN" --key "$BOOK_KEY"`. To check continuity against the plan without writing the library, use `prose-studio write manuscript audit --plan "$PLAN" --copy "$COPY" --chapter 3`; see [audit a copy for continuity](../operations/MANUSCRIPT.md#audit-a-copy-for-continuity-before-judging-quality).

### Document operations

Use the CLI for the document lifecycle and durable deliverables. Each command
is bound to its typed Prose Studio RPC in `cli/manifest.json`:

```bash
prose-studio prose document-list --limit 20 --json
prose-studio prose document-show --id "$DOCUMENT_ID" --json
prose-studio prose document-create --request-json "$DOCUMENT_REQUEST" --json
prose-studio prose document-assemble --request-json '{"id":"<document-id>"}' --json
prose-studio prose document-resume --request-json '{"id":"<document-id>"}' --json
prose-studio prose document-asset-add --id "$DOCUMENT_ID" --asset-file figure.json --json
prose-studio prose document-asset-remove --id "$DOCUMENT_ID" --asset-id "$FIGURE_ID" --json
prose-studio prose document-render --id "$DOCUMENT_ID" --pdf --json
```

`document-create`, `document-assemble`, and `document-resume` accept proto JSON
request bodies. `document-asset-add` accepts either `--asset-json` or
`--asset-file`; the latter avoids shell quoting for charts and base64 images.
The render result reports the durable output paths. See the
[deliverables guide](../guides/deliverables.md) for an end-to-end example.

## Output contracts

Every scenario command should render through one of three human
contracts. Proto-backed commands should use `cliapp.RenderProtoList`
or `cliapp.RenderProtoMutation`: human consumers see the report, while
`--json` consumers receive the proto JSON response shape.

| Contract | Used by | Structure |
|---|---|---|
| **Operational** | `status`, `health`, `audit`, `validate`, `doctor` | Status → Triage → Next Steps |
| **Data Retrieval** | `list`, `get`, `view`, `search` | Summary → Results → Retrieval Hints |
| **Mutation** | `create`, `update`, `delete`, `start`, `stop` | Result → What Changed → Next Command |

For commands that aggregate multiple API calls or produce a
non-proto report, use the `RunContext` render helpers directly
(`ctx.RenderList`, `ctx.RenderMutation`, or the operational report
helpers).

**`--json` is an output contract, never an operation selector.** Declare each
command's `architecture.primitive` in the manifest (`proto_list` /
`proto_mutation` / `operational` / `action`) and either bind the matching
cli-core primitive builder (`cliapp.ProtoList` / `ProtoMutation` /
`ProtoOperational`) or render inline with `RenderProtoList` /
`RenderProtoMutation` / `RenderProtoOperational`. Both keep the operation outside
any `if ctx.JSON()` branch — the top rung of CLI Health's command-architecture
maturity capability. Legitimate special cases (streaming, upload, passthrough,
external delegation, durable runs) go in the manifest's top-level `exceptions[]`.

## Adding a new command

For a new domain, copy the worked CRUD command group in the fenced
example above first, then replace it once your real domain is green.

For a command inside an existing domain:

1. If the command needs a new API endpoint (RPC), add it first per
   [`api-endpoints.md`](api-endpoints.md#adding-a-new-endpoint). The
   manifest's coverage test will fail otherwise on the next CLI build.
2. Add a command entry to the matching group in
   [`cli/manifest.json`](../../cli/manifest.json): `name`, optional
   `description`, `positionals` / `flags`, the `binding` (service +
   method), the `governance` block (`effect`, `run_eligible`,
   `permissions`, optional `requires_confirmation`), and an
   `architecture` block (`{ "primitive": "proto_list" | "proto_mutation"
   | "operational" | "action" }`) matching the command's renderer. The
   schema in `.vrooli/schemas/cli-manifest.schema.json` is authoritative.
3. Implement the handler in `cli/domains/<domain>/handlers.go` (or a
   focused sibling file) with signature
   `func(ctx cliapp.RunContext) error`. Read values with
   `ctx.Flag(...)`, `ctx.BoolFlag(...)`, `ctx.Positional(...)`, and
   `ctx.JSON()`.
4. Add the handler to the bindings map in
   `cli/domains/<domain>/register.go` keyed by `"<Service>.<Method>"`
   so `cliapp.LoadFromManifest` can wire it. Missing handler or
   dead handler both fail at startup.
5. Handler implementation should:
   - Construct generated Connect clients with
     `cliapp.NewConnectHTTPClient(core)` for proto-typed operations.
   - Use `cliapp.UploadFile` only for documented multipart REST
     exceptions (append those outside the manifest path in
     `register.go` and document them in the manifest's `omitted[]`).
   - Render proto-backed responses with `cliapp.RenderProtoList` or
     `cliapp.RenderProtoMutation`.
6. Add endpoint metadata in the API handler module and bind the method
   (or list it in `omitted[]`) in `cli/manifest.json`. Then run
   `make endpoints`; do not edit [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json)
   by hand.
7. Add a row to this document.
8. Add a handler test in
   `cli/domains/<domain>/handlers_test.go` using `clitest.NewTestApp`
   + `clitest.NewAPIServer` + `clitest.CaptureStdout` (see
   [`../internal/TESTING.md`](../internal/TESTING.md)). Driving the
   handler via `cliapp.NewTestRunContextFromArgs` against the manifest's
   schema gives the closest parity with the dispatched path.

## Command structure principles

- **Subcommand groups** (`<domain> list`, `<domain> create`) over flat
  verbs (`list-<entity>`, `create-<entity>`). Discoverability via
  `--help` is the goal.
- **Positional for required, flags for optional.** `<domain> get <id>`
  not `<domain> get --id <id>`.
- **One command per API endpoint.** If you find yourself making two
  endpoint calls, the API is missing a use-case.
- **Error messages must be actionable.** "API unreachable" is bad;
  "API unreachable at http://localhost:15001 — try `--auto-start` or
  `vrooli scenario start prose-studio`" is good.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture
