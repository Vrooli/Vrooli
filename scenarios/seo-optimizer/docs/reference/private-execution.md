# Private work and repair receipts

Use **Checks → Inspect saved HTML** or check a public page, return to **Now**, select the failed section link and review access. The review shows which actions are available. A private brief records the task, visitor goal, context and proposed check. It does not clear a finding. An optional Agent Manager investigation needs a verified human session. A private replacement and its browser check can run without a model.

## What changes

For a selected fragment link with one matching target and one occurrence, a document base may send the visitor to another route. The API replaces the href with the complete original page address and intended fragment, including the meaningful query. It hashes both versions, preserves unrelated source outside the replaced anchor start tag and saves a list of exact replacements. The replacement is available only when the capture cache has this actor’s matching project and source. Refresh the capture after an API restart, eviction or 30 minutes. A review expires after 10 minutes.

The independent browser check needs Python 3, Playwright and Chromium. It exercises an inert projection of navigation structure in a fresh context for each version and viewport. Requests are intercepted locally. A pass requires failure on the original and the correct location plus a visible or focused target on the replacement, with touch at 390px and Enter at 1440px. It strips scripts, styles and remote resources. Check the integrated page separately for layout, event handlers, redirects and accessibility. Ambiguous or absent targets, unavailable browsers and skipped checks cannot establish a pass.

To reproduce, create a disposable project with address **https://example.com/field-guide?edition=winter**. Import this HTML and choose **Section links**.

```html
<!doctype html>
<base href="/">
<title>Winter field guide</title>
<a href="#packing-list">Jump to the packing list</a>
<h2 id="packing-list" tabindex="-1">Packing list</h2>
```

The replacement should be **https://example.com/field-guide?edition=winter#packing-list**. Remove the base and capture again to check the negative control. Neither the source project nor a public website is modified. The browser receives digests, changes and observations. It never serves a captured document under the SEO Optimizer origin.

## Execution API

All routes under `/api/v1/execution` require project access. The API resolves identity and settings on the server. Send JSON for writes.

| Request | Content |
| --- | --- |
| POST /review | projectId, captureId if present, goal, note and tasks with id, title and optional description, source and check |
| POST /start | projectId, reviewId, revision, requestId and a subset of the reviewed effects |
| GET /latest?projectId=… | Most recent scoped receipt, including in-flight work |
| GET /{batchId}?projectId=… | Reconnect and read the current private receipt |
| GET /{batchId}/candidate?projectId=… | Base and candidate SHA-256, replacement list and check observations |
| POST /{batchId}/stop | projectId |

Effects are `draft`, `patch`, `test` and `agent`. Testing needs patch access. A run exclusively reserves the project, records its intent before dispatch and rejects a changed revision or changed input under a reused request key. Retrying the exact start returns the existing batch. To retry unfinished items, create a new review and use a new request key. A stop fences late completions by advancing the claim attempt. The API limits concurrent browser workers to 3. After a crash, reading an active run can reclaim an expired 60-second lease. Review and batch data are scoped in PostgreSQL. The item snapshot and sequential event records commit together.

## Authorize a protected investigation

1. On this computer, open **Now**, select work and choose **Set agent access**. If the agent is unavailable, choose **Sign in to Vrooli**. Scenario Authenticator opens in a separate tab on the same host. Sign in with the installation owner’s password there. Keep the original tab open.
2. Return to the review and choose **Check agent access**. The server checks the session again. Prior choices and notes stay in the review. The protected agent is off by default.
3. Read the limits, enable **Start a protected agent** and choose **Start agent**. Only the reviewed request is dispatched. Private briefs and browser checks can also run independently.
4. Open **Run** to follow progress or request a stop. **Open Agent Manager** opens the verified run. If the session expires, sign back in as the same owner and choose **Check progress**. A fresh review or sign-in alone does not launch anything.

Agent Manager requires both `agent-manager:read` and `agent-manager:write` on the account. If the signed-in owner lacks one, **Which permissions?** shows the Scenario Authenticator commands. Granting these permissions is an account-wide operator decision. If the owner changes a grant, sign in again to receive the updated permissions. Do not paste credentials into SEO Optimizer.

A trusted local project stays in its existing workspace when an installation owner signs in with the shared session cookie on this computer. A forwarded connection, an explicit API identity and a locked multi-user installation retain their separate subject bindings. The cookie stays HttpOnly. A per-review subject digest binds protected dispatch, live progress and stop to the reviewer. Session credentials never enter the receipt.

## Agent Manager boundary

The active verified human request must permit both reading and launching through Agent Manager. A trusted local workspace alone, agent identity or tunnel proof for another service cannot be used as a transferable human session. The server creates per-procedure clients and discards them after the request. Unavailable authority leaves the local actions usable. Use `agent-manager status --json` for owner readiness and `agent-manager runner tools` for runner capabilities. Neither proves admission.

The investigation uses the reviewed brief, sandboxed protected mode, explicit empty write policy, disabled tool network, no inherited MCP servers or extra flags, manual review and no automatic apply. The requested limits are ten minutes, a turn limit of 8 and a weighted token budget of 30,000. This flow does not invoke a paid SEO feature, submit a form or publish. Agent Manager owns the run and its review. If the owner cannot confirm a write, reconnect to check the original tag, task, run ID and idempotency key. An uncertain response holds the reservation. Never create a second run to work around reconciliation. Stop remains pending until the owner confirms a terminal state. Progress comes from verified run snapshots, so intermediate phases may be absent. Raw transcripts stay with the owner.

## Verification

Run from `scenarios/seo-optimizer/api`.

```sh
SEO_BROWSER_TEST=1 go test -count=1 ./internal/execution
SEO_BROWSER_TEST=1 go test -race -count=1 -run TestExecutionPostgres .
```

The PostgreSQL integration test expects `SEO_TEST_ADMIN_DSN` and `SEO_TEST_CLIENT_DSN` for a disposable database using lib/pq keyword connection strings. The second role must have neither superuser nor BYPASSRLS. It creates and drops an isolated schema, runs separate workspaces against the same address, checks request replay and cross-project isolation, verifies the private replacement, and tests cancellation during verification. The generated-client test simulates lost owner replies and checks protection, receipt matching and stop semantics. A real model launch needs an operator’s supervised permission review.

## Reproduce a complete visitor journey

With the scenario running on the trusted computer, use Python with Playwright and Chromium from the scenario directory.

```sh
python3 scripts/private-journey.py
python3 scripts/private-journey.py --record /tmp/trace-video
```

Use `--chromium /absolute/path/to/chrome` to select an installed browser. The script creates a temporary project and imports the field guide under `scripts/testdata`. Its section link resolves against the wrong base. The browser test checks both input methods, reads the completed receipt from run history, imports 28 days of synthetic measurements, drills into the chart, reloads the page and archives its project. Nothing visits the example domain or submits work to a publisher.

The latest receipt is available at `GET /api/v1/execution/latest?projectId={id}`. An authorized project with no history returns JSON null. Use `GET /api/v1/execution/history?projectId={id}` to read the latest 20 runs without starting a worker.
