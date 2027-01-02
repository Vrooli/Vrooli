# Browser operations from Program Runtime

Device Control owns browser sessions, workflows and execution evidence. The [CLI manifest](../../../../cli/manifest.json) declares the callable procedures. Program Runtime uses generated Connect bindings. The `browser_automation_studio.v1` protocol names remain part of the wire contract.

## Choose the operation

For an ordinary agent task, open an isolated browser, observe the page and perform typed actions on that session. This works for permitted websites and local scenario URLs. Attaching a personal session or tab requires explicit sharing. Leave credentials, account decisions and OAuth consent to the user.

| Program operation | Owner behavior |
|---|---|
| `browser.session.open`, `browser.session.attach` | Resolve the current Agent Manager profile and check the requested backend, URL, consent and lease. |
| `browser.observe`, `browser.act` | Observe or apply one typed action under the active session policy. |
| `browser.run_task` | Execute a bounded plan on one session. Stop at the first failed or denied action and return partial results. |
| `browser.session.read_trace`, `browser.draft_trace` | Inspect the session trace or prepare a draft. |
| `browser.promote_trace`, `browser.replay_flow` | Save a trace with explicit assertions and project access, or replay a supported linear flow at an exact revision on the existing session. |
| `browser.session.close` | End the broker session. |

The [broker](broker.go) rechecks the caller, lease, policy and target on each action. A navigation derives its target from the typed instruction. Any supplied target must agree. A trace records the action and origin for review. It carries no grant.

The [session bindings](../../../../../program-runtime/api/internal/programs/authority_relay.go) follow the public commands. For example, `browser.session.open` calls `device-control/browser/open`, `browser.session.read_trace` calls `device-control/browser/trace` and `browser.run_task` calls `device-control/browser/sequence`. The CLI accepts request files. Programs pass typed fields directly. Only the broker procedures receive a session grant.

For stdio tools on a managed session, see [Run a browser harness](../harness/README.md).

## Project workflows

Use the [shared procedure list](../../../../../../packages/api-core/browserworkflow/program_runtime.go) for governed project operations. The Program Runtime service identity is `program-runtime-browser-workflows`, with audience `scenario-authenticator:device-control`, scope `device-control:browser-workflows` and resource `device-control`. The role has no access to unrelated Device Control methods.

| Binding group | Commands | Project requirement |
|---|---|---|
| `device-control/browser/workflows` | `list`, `get`, `validate` | Read the selected project. |
| `device-control/browser/workflows` | `create`, `update` | Write the exact project. |
| `device-control/browser/workflows` | `execute`, `execute-adhoc` | Read the project and hold an active isolated browser grant for the target. |
| `device-control/browser/executions` | `list`, `get`, `wait-for`, `timeline`, `screenshots` | Read the project owning each execution. |
| `device-control/browser/executions` | `stop` | Write the project owning the execution. |

For a draft, pass `--project-id` to `device-control browser workflows validate` and `device-control browser workflows execute-adhoc`. A draft run stores its project link without adding a workflow to the library. Older executions without a project owner are unavailable through this delegation.

A delegated execution requires a bounded observer graph beginning with one literal HTTP or HTTPS navigation. Additional navigations, retries, stateful profiles, custom headers and environment overrides are excluded. Saved execution uses the exact reviewed revision. The [workflow handler](../../handlers/workflows/project_scope.go) carries the managed permission profile into the session manager. The driver reports transfer usage, including for ordinary profiles with a byte budget. Use the session broker for interactive tasks. Scenario-owned validation, seeded cases and isolated mutations belong to Workflow Health.

## Request authority

1. Program Runtime verifies provenance, the declared binding and its effects. Run-level tool restrictions still apply.
2. The [request preparer](../../../../../program-runtime/api/handlers/bindings/browser_context_relay.go) obtains a fresh Agent Manager browser grant for one invocation. It passes the agent identity and opaque receipt on the trusted request. Only the project procedures above receive the dedicated service credential.
3. [Ingress](program_runtime.go) verifies the named service and exact generated route, rejects missing or duplicate proofs and removes the headers from the delegated request. Workflow and execution handlers resolve the requested object's project and verify the active run's permission with Agent Manager before effects or evidence reads.
4. A lost write response requires reconciliation with the existing session, workflow revision or execution ID. Never replay an uncertain effect to reconstruct its result.

Keep identity tokens, run grants, lease IDs and driver endpoints out of program arguments, results, traces and search records. A raw driver connection bypasses the broker. The session integration test covers the Device Control CLI and Program Runtime MCP transport with local Agent Manager and driver fixtures.

## Focused checks

From `scenarios/device-control/api/browser`, run the scoped project and session checks.

```bash
go test ./automation/agentaccess ./handlers/workflows ./handlers/executions ./services/workflow -run '^Test(ProgramRuntime|Delegated)'
```

From `scenarios/program-runtime/api`, verify the program declarations and shared-session path.

```bash
go test ./handlers/library -run '^TestBrowserProgramsResolveToExactOwnerEffects$'
go test ./tests/mb5integration -run '^TestProgramRuntimeMCPAndCLIShareOneBrokerSessionAndTrace$'
```

## Browser field tasks from the CLI

The session broker’s HTTP task vocabulary supports the following two requests through `vrooli browser task SESSION` on stdin or `device-control browser task --session SESSION --request-file FILE`. These operations use the broker’s accessibility observation and typed action checks. They have no separate Program Runtime binding.

```json
{"operation":"focus_field","origin":"https://app.example","field":"Message"}
```

```json
{"operation":"dictate","origin":"https://app.example","field":"Message","value":"Draft only"}
```

Observe the authorized page first. Supply the exact observed origin and a unique accessible name. Require a successful focus receipt before dictating once within 60 seconds. Dictation accepts plain single-line text for an empty, nonsensitive native text field. It never submits the form. Stop on an unconfirmed write. The driver checks the active document, session lease, workspace control epoch, field identity, focus and resulting value. A page reload or element replacement invalidates the binding. Attached personal tabs without accessibility support cannot use this path. The temporary references are excluded from replay.
