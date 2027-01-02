# CLI Commands — Vrooli Bridge

The scenario CLI is a thin Go wrapper over the API. Every command
calls a single API endpoint and renders the result; there is no
business logic in the CLI. If a command needs to make a decision the
API doesn't expose, the correct fix is to add the API endpoint —
**not** to compute it locally.

The CLI binary is built from `cli/`, installed by `make setup` to
`~/.vrooli/bin/vrooli-bridge`, and rebuilt automatically when its
sources change (cli-core's stale-detection rebuilds before any command
that touches the API).

## Source of truth: `cli/manifest.json`

The CLI's command surface (groups, commands, positionals, flags,
RPC bindings, governance metadata) is declared in
[`cli/manifest.json`](../../cli/manifest.json) and validated against
[`.vrooli/schemas/cli-manifest.schema.json`](../../../../.vrooli/schemas/cli-manifest.schema.json)
(schema id `cli-manifest/v1`). The manifest is loaded at startup by
`cliapp.LoadFromManifest`, which:

- builds each domain's `SubcommandGroup` from its manifest group
- wires each command's `binding.method` (e.g.
  `<Domain>Service.List<Entity>`) to a handler registered in the
  domain's `register.go` bindings map
- fails loudly on missing handlers, dead handlers, or unknown groups

Per-domain tests use `cliapp.RequireProtoServiceCoverage` to assert
that every RPC on the bound proto service either has a manifest command
binding or appears in the manifest's `omitted[]` list with a reason —
adding a new RPC without exposing it as a CLI command (or explicitly
omitting it) fails the test.

The manifest's `governance` block (`effect`, `run_eligible`,
`permissions`, `requires_confirmation`) is consumed by prompt-manager
to derive action certainty automatically; scenarios that adopt the
manifest don't need hand-classified action-safety lists.

`binding.kind` is currently `connect-rpc` only. REST-exception
commands (for example, a multipart file-upload command whose request
body carries opaque bytes) are appended to the loaded group outside the
manifest path in the domain's `register.go` and documented in the
manifest's `omitted[]` array.

For environment-variable precedence and CLI config-file shape, see
[`configuration.md`](configuration.md).

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start vrooli-bridge` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `vrooli-bridge status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
vrooli-bridge status
vrooli-bridge status --json
```

### `vrooli-bridge configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
vrooli-bridge configure api_base http://localhost:15001/api/v1
vrooli-bridge configure token <token>
```

### `vrooli-bridge auth login --email <email>`

Sign in the local CLI with the same owner account as the Bridge UI. The
password is read from a masked terminal prompt and is never accepted on argv
or printed. The returned owner session is saved for later owner-gated commands.

```bash
vrooli-bridge auth login --email you@example.com

# Non-interactive: read the password from standard input.
password-manager read bridge-owner | vrooli-bridge auth login --email you@example.com --password-stdin
```

### `vrooli-bridge auth refresh`

Rotate the saved owner refresh token and replace both saved session tokens. The
same rotation is attempted once automatically when an owner-gated command
receives `unauthenticated`; the original command remains the reported outcome.

```bash
vrooli-bridge auth refresh
```

Read values back without an argument:

```bash
vrooli-bridge configure api_base
```

## Scenario commands — `<domain>`

Each product domain exposes its commands as a subcommand group
(`vrooli-bridge <domain> <verb>`). Every command calls a single API
endpoint and renders the result through one of the three output
contracts below. Document your domain's commands here as you build
them, one row/section per command, mirroring the endpoints they call
in [`api-endpoints.md`](api-endpoints.md).

The scaffold ships one fully worked CRUD command group as a copyable
reference (see the fenced example below); `vrooli scenario detemplate
<scenario>` removes it once your real domains are green.

### Readiness and machine join

`vrooli-bridge readiness status` reports the canonical control-plane endpoint,
local API health, latest candidate admission, and any pending machine join.
From that live endpoint, print the exact machine-side join command:

```bash
vrooli-bridge readiness join-command --os unix --name my-node
vrooli-bridge readiness join-command --os windows --name my-node
```

`readiness join-command` asks the control plane's
`POST /api/v1/readiness/join-command` to render the commands from the shared
setup-profile registry and shell-escaping contract, using the configured
`endpoint` and `install_base_url`; override the base with
`--install-base <url>` for forks or self-hosted mirrors. It uses the
low-resource `minimal` profile unless a profile (or shared alias such as
`presence`) is passed. `GET /api/v1/readiness` also publishes the canonical
setup profiles so generated UI/CLI guidance stays in sync. See the
[Add a Machine guide](../guides/add-a-machine.md) for the end-to-end flow and
`vrooli-bridge pair list` / `pair approve` for owner approval.

### Asking for more

```bash
vrooli-bridge access limit look-only       # on a joined computer, by a person: what the first one may do
vrooli-bridge access ask <node> --level full-control --reason "To change apps there."
vrooli-bridge access list                  # what was asked from here, and the answers
vrooli-bridge access received              # on the asked computer: its limit, and what others ask
vrooli-bridge access answer <id> --yes     # on the asked computer, by a person
```

### Folders

| Command | Does |
|---|---|
| `artifacts check-folder` | Say whether files of a size fit here, and on a standby node |
| `artifacts send-folder` | Send a folder to a node |
| `artifacts return-folder` | Bring one back, now or at a time by itself |
| `artifacts change-return`, `start-return` | Change a prepared return, or let it leave now |
| `artifacts get-folder`, `list-folders` | State and progress |
| `artifacts cancel-folder` | Stop one. What arrived only in part is removed; a folder that is in its place stays |
| `artifacts remove-folder` | Remove from the node the folder a send made in its files folder, also when the send was cancelled as it arrived. One that was there before, replaced another, or lost its mark, stays |

With `--wait` a command returns when the transfer settles, and its exit code is
not zero when it failed. A name such as `films` is inside the node's own files
folder and needs the node scope `vrooli-bridge:write`. A full path needs
`vrooli-bridge:destructive`. `.` is the whole files folder. A limit set while a
folder is on its way [ends it](../concepts/FLOWS.md#folder-transfer).

### Readings and background programs

| Command | Does |
|---|---|
| `readings list` | The newest reading of each joined machine. `--history` adds the last hour, `--node` picks one |
| `companion install`, `inspect`, `remove` with `--service <id>` | Keep a [listed program](../operations/DEPLOYMENT.md#managed-services) of another app running on a node |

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
   method), and the `governance` block (`effect`, `run_eligible`,
   `permissions`, optional `requires_confirmation`). The schema in
   `.vrooli/schemas/cli-manifest.schema.json` is authoritative.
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
  `vrooli scenario start vrooli-bridge`" is good.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) — CLI architecture
