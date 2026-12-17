# Run a browser harness

A harness lets a coding agent use the browser that its current Agent Manager run already owns. It can inspect the page or perform a small set of typed operations. Starting the CLI harness creates no browser, listener or model request. The running agent and browser can still incur costs.

For account setup, begin in an isolated session. If the task needs a personal tab, ask the user to approve that request in Web Console and select the tab in Chrome. Use the ordinary browser controls on that tab. The stdio harnesses below accept managed sessions only. Keep passwords, consent and private account choices with the user.

## Select an adapter

Run the following commands inside the authorized Agent Manager run. The CLI resolves the current grant through Agent Manager. Never copy tokens, grants or service credentials into an MCP client configuration.

```sh
device-control browser capabilities --json
device-control browser harnesses --json
```

| Adapter | What it exposes | Runtime and cost |
|---|---|---|
| `accessibility-first` | One read-only snapshot tool | Installed Device Control. No model call. |
| `typed-flow` | Accessible tree as JSON, typed actions, receipt and draft | Installed Device Control. No model call. |
| `playwright-mcp` | Playwright snapshots and actions using current references, receipt and draft | Installed Playwright Core 1.65.0. No additional browser or model call. |
| `browser-use` | Optional decision loop on the same broker task API | External Python client with Browser Use 1.0.3 and an explicitly supplied model. Provider charges may apply. |

The registry also explains unavailable clients. Select an installed entry with `transport=mcp-stdio` for the CLI. Discovery never installs software or changes a model route.

## Connect an MCP client

Use an existing managed session if you have one. For a new isolated test, save a request such as the following in `open.json`. Replace the example URL with the authorized local page.

```json
{"backend":"managed","start_url":"http://127.0.0.1:8080/"}
```

```sh
device-control browser open --request-file open.json --json
```

Use the returned `session_id` as `$SESSION` in the same run. The optional qualification command checks the current grant and reads the accessibility tree. It does not launch a client or verify a task. A read can replace previous element references.

```sh
device-control browser qualify --adapter playwright-mcp --session "$SESSION" --json
device-control browser harness --adapter playwright-mcp --session "$SESSION"
```

Configure your MCP client to invoke the second command as a stdio server, with the session ID as one argument. Use the installed `device-control` executable. A source checkout, host Node installation, browser debugging port and driver address are unnecessary. The CLI checks the installed integration before accepting messages. Diagnostics and cost information go to stderr. Stdout carries one JSON-RPC message per line. The input limit is 1 MiB per message.

For a read-only check, send these messages on stdin to the running command.

```jsonl
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"local-check","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"browser_snapshot","arguments":{}}}
```

Use the returned tools and schemas. The read-only adapter exposes only the first row.

| Tool | Input and effect |
|---|---|
| `browser_snapshot` | No parameters. Read the current accessible tree. |
| `browser_click` | `target` is a current reference such as `e17`. Click once. |
| `browser_type` | Supply `target` and non-sensitive `text`. Replace the current field without submitting. |
| `browser_navigate` | Supply an authorized HTTP or HTTPS `url`. Navigate the same tab. |
| `browser_press_key` | Supply a supported `key`, optionally with Control or Meta. |
| `browser_draft_trace` | Supply a `name` and typed `assertions` to preview an unsaved workflow. Ephemeral element references cannot become deterministic selectors. |
| `browser_receipt` | No parameters. Request the original owner’s settlement status after the session closes. A receipt can remain pending. |

Scripts, arbitrary selectors, file writes, browser lifecycle, new tabs and account lookup are outside this tool set. Neither `tools/list` nor a notification can execute a browser action. A rejected tool returns `isError`. Use the recovery message, inspect the current page and avoid repeating an uncertain operation. The model's completion statement needs an independent postcondition.

Disconnecting stdio leaves the session with its owner. When your run is finished, close a session you created with `device-control browser close --session "$SESSION"`. An already connected client can request the receipt. See the [evidence contract](../agentaccess/SERVICE-EVIDENCE-CONTRACT.md) for how trusted settlement differs from a completed browser step.

## Use Browser Use separately

Browser Use is optional. It requires a separately provisioned Python environment with `browser-use==1.0.3`, an approved model, and the [Device Control adapter](browser_use_adapter.py). The executable and desktop bundle never install Python or select a model for you. Admit the provider, privacy scope and budget before supplying a model. Page observations may reach that model.

A client running with the adapter on its Python import path can use the following entry point. The owning run must provide the Device Control API origin, signed identity and current browser grant in its trusted environment. If those are unavailable, use an installed CLI adapter. Never paste the credentials into a prompt.

```python
from browser.automation.harness.browser_use_adapter import (
    AgentManagerTaskTransport,
    BrowserUseBrokerAdapter,
)


async def inspect(session_id, approved_model):
    transport = AgentManagerTaskTransport(session_id)
    client = BrowserUseBrokerAdapter(approved_model, transport, session_id)
    return await client.run(
        "Read the page and report the visible setup status without making changes.",
        max_steps=4,
        timeout_s=30,
    )
```

The loop uses typed tools and a finish operation. It has no REPL or independent browser. A denied or unconfirmed effect stops the loop. For strictly enforced read-only access use `accessibility-first`.

## Verification

Run focused checks from the indicated directories. All use synthetic state. The optional Browser Use tests require the pinned dependency. A skipped dependency check is not evidence of a working client.

| Directory under Device Control | Command |
|---|---|
| `api` | `go test ./browser/automation/harness ./browser/automation/agentaccess ./browser/automation/driver -run 'Harness\|BrowserActionDoesNotReportFailedStep\|AccessibilityFirst\|Registry'` |
| `cli` | `go test ./browser/agentaccess -run 'Harness\|Stdio'` |
| `playwright-driver` | `node_modules/.bin/jest --runInBand --coverage=false tests/unit/agentaccess/playwright-mcp-adapter.test.ts` |
| `api` | `python3 -B -m unittest browser.automation.harness.test_browser_use_transport browser.automation.harness.test_browser_use_draft_adapter browser.automation.harness.test_harness_conformance` |
| `api` with Browser Use 1.0.3 | `python3 -B -m unittest browser.automation.harness.test_browser_use_adapter` |

The [shared task fixture](../agentaccess/testdata/harness-conformance.json) covers one session, ordered effects, revocation and origin restrictions. For an end-to-end check, use an ordinary signed run on a disposable local form, verify one trusted input and click independently, then close the session before a second edit. The second edit must fail without changing the page.

See the [architecture](../../../../../../docs/architecture/agentic-browser-device-control.md) for handoff, privacy and usage boundaries and [Program Runtime bindings](../agentaccess/PROGRAM-RUNTIME-ADAPTER.md) for governed workflow operations.
