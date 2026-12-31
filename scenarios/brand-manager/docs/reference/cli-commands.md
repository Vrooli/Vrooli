# Brand Manager CLI

Use `brand-manager workspace` for the same saved records that the Manual editor opens. Use `brand-manager catalog` for the branding actually present in an app. A brand can have several linked apps, each on a different version.

Run `brand-manager --help` or `brand-manager <group> <command> --help` for flags. The [manifest](../../cli/manifest.json) declares the document operations and their permissions, alongside the Connect methods. The new document commands return JSON by default. Specify `--json` when scripting across groups.

## Inspect existing work

```sh
brand-manager catalog list --json
brand-manager catalog get "$scenario" --json
brand-manager workspace list --json
brand-manager workspace get "$brand" --json > draft.json
```

The catalog's `s` is a scenario slug. The workspace's `id` identifies a managed brand. A discovered scenario does not need a managed record until someone makes a draft. In a working document, `st` is the current status and `ver` is the latest approval number. Version zero means the brand has never been approved. `applied` records the versions delivered to individual apps.

For a new standalone draft, use `brand-manager workspace create "$brand" --name "$name"` with a new identifier of 1 to 128 letters, digits, underscores or hyphens. Read it back before editing.

## Edit, approve and restore

```sh
jq '.line = "Workshop supplies" | .st = "draft"' draft.json |
  brand-manager workspace save --file -
brand-manager workspace approve "$brand" --icon flat.png --dark dark-tab.png
```

Save replaces the complete working document. Keep the `_revision` value returned by `workspace get` or `workspace settings` when editing a file. The CLI sends it as a precondition and removes it from the stored document. Older files without this field remain unconditional writes. Read the latest record and preserve its directions, layer model, versions and app links. On a conflict, read it again and merge the intended changes. The editor and CLI share the same immutable approvals.

Supply the exact reviewed square PNG, from 16 through 4096 pixels per side. Omit `--dark` when the default works in both browser themes. The CLI stores the supplied render alongside the editable design. It cannot render layers or verify that the supplied PNG matches them. Use the editor to generate the flat rendering from the actual bench.

Set `version` to the number returned by approval.

```sh
brand-manager workspace version "$brand" --version "$version" --json
brand-manager workspace export "$brand" --version "$version" --out approved.png
```

Export writes to a new path. For an earlier design, `workspace restore "$brand" --version "$version"` loads it into a draft and keeps later versions and app links. Imported approvals without a stored PNG need rendering in the editor or a fresh approval before CLI export.

## Deliver and check

```sh
brand-manager delivery preview "$brand" --scenario "$scenario" --version "$version"
brand-manager delivery apply "$brand" --scenario "$scenario" --version "$version"
brand-manager catalog get "$scenario" --json
brand-manager provider validate "$scenario" --json
```

Review the preview before applying. The [delivery contract](../concepts/BRAND-ASSET-PIPELINE.md) lists the app files and rollback behavior. The CLI records the assignment after the app write succeeds. If that second step fails, inspect the catalog and repeat the same approved delivery once the workspace is writable. `delivery detach "$brand" --scenario "$scenario"` removes the link and lock while keeping the finished app files.

`provider validate` prints its report before exiting. A blocking finding or failed inspection exits nonzero in both text and JSON modes. A warning or skipped check leaves the command successful. In JSON, `status` gives the release decision. Check `native_detail.status` for `passed`, `partial`, `issues_found` or `skipped`. The native summary counts checked and skipped questions separately. A checked question may have a finding. Each skipped question carries a reason in `assessment.capabilities`.

Preview metadata repairs with `provider fix "$scenario"`, optionally limited by `--rule`. Use the suggested `provider fix-apply` command to keep the selected rules, path and preview revision. If the plan changes, preview again. Omitting `--revision` applies the latest plan.

## Intake, preferences and backup

| Command | Result |
|---|---|
| `intake name --name "$name"` | Dated naming leads. Add `--web` or `--store` to contact outside services. |
| `intake site --url "$url"` | Public website metadata and available logo, ready for review. |
| `intake voice --file brief.json` | Suggested wording from the local model. Include `name`, `line` and `story`. |
| `workspace settings` | Current settings, including shared family definitions and release policy. |
| `workspace configure --file settings.json` | Replace the entire preferences document. Read settings first. |
| `workspace storage` | Managed path and portable file sizes by folder. |
| `workspace backup --out library.zip` | Portable documents and assets. See the [runbook](../operations/RUNBOOK.md) for complete recovery including the index. |

## Agent controls

**Settings → Agents and connections** sets the workspace rules. The same approval setting appears under **Approvals and alerts**. The operator can change settings. Agent requests cannot relax their own controls, move the library, or decide their own reviews.

| Setting key | Operation | Default for trusted local agents |
|---|---|---|
| `a_read` | Read guides, files and checks, preview delivery | Yes |
| `a_draft` | Create or change a draft | Yes |
| `a_draw` | Draw locally | Yes |
| `a_pay` | Explicitly request a paid provider with `--byok` | Ask me first |
| `a_ok` | Approve a version | Yes |
| `a_app` | Deliver, detach, assign or apply a fix | Yes |

Each value is `yes`, `ask` or `no`. A guide lock requires review before an agent changes the protected field or unlocks it. A denial stops the request with HTTP 403. A review requirement returns HTTP 428 before the request reaches the operation. A verified Agent Manager run receives a request ID. An operator can review it under **Agents and connections**, or use these commands.

```sh
brand-manager agents list
brand-manager agents allow "$request"
brand-manager agents decline "$request"
```

Choose one decision and have the original run retry the same operation. A decision covers the exact request, including the route, request body and verified run. A write consumes the decision immediately on dispatch, even if the handler later fails. Matching reads can repeat until expiry. The review window is ten minutes from the first request. Restarting the API clears requests and decisions. The review stores the request fingerprint and a short description, excluding the full request body.

The API uses Vrooli's verified agent provenance. Known harness signals can restrict a request but cannot establish the caller's identity. An unverified tool cannot open a review on a run's behalf. The host's trusted local access and tunnel restrictions remain in force. Workspace controls do not protect an open API from arbitrary callers.

The optional outside-tool setting enables `GET /api/v1/agent-guide/{id}` for the latest approved guide, palette, type, voice and flat artwork. It starts off. This read-only HTTP export uses the existing connection and excludes drafts, candidates and private history.

Run `brand-manager workspace drawing` to inspect the monthly budget and held amounts. Drawing is local by default. A paid request still requires an available provider, explicit permission to spend, and remaining budget.

For a required second opinion, run the proposed `workspace approve` command with `--review` first. Read the response, then repeat without `--review` to approve the same proposal. A change to the proposal requires a new review.

## Connect clients and verification

Graphics Studio reads `brands tokens <brand-id>` through the corresponding GetTokens RPC. React Component Library reads the assignment, brand and mark for the pinned version. For migrated brands, the Connect identifier is `legacyId` in the workspace document. Use `assignments status <scenario>` to verify the link. The existing asset, style, candidate and generation commands use their dedicated Connect services.

Run `go test -tags=e2e -count=1 -run '^TestWorkspaceCLI$' -v .` from the Brand Manager API directory. The test compiles the CLI and uses isolated storage, a temporary repository and real HTTP handlers to verify approval, export, backup, preview, delivery, lookups, restore and detach.
