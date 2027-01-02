# SEO Optimizer · Trace

## What You Get

Start with a customer action, inspect what a visitor actually sees, and review proposed changes before releasing anything. Trace keeps evidence and work separate for each project, even when projects share a URL.

## Open the workspace

From the repository root run

```sh
vrooli scenario start seo-optimizer
vrooli scenario wait seo-optimizer
vrooli scenario port seo-optimizer
```

Open the UI port on the trusted computer or use an authenticated installation owner session. PostgreSQL stores projects, records and run receipts. Workspace reads and ordinary planning do not require a model, Search Console or a connected browser.

1. In **Add site**, enter a public URL or choose a scenario. Specify what someone should be able to do. Use **Plan without a website** and **Save without visiting** for a concept.
2. In **Checks**, inspect desktop, mobile and page source separately. An imported document cannot establish live behavior. Recheck after a release. Browser access is controlled under **Settings**.
3. **Now** recommends tasks. Switch to **Evidence** for sources and acceptance checks. Select tasks and review the exact permitted work. A protected agent needs its own owner authorization. Private briefs and eligible link replacements can run independently.
4. **Strategy** shows how evidence affects the next decision. Record an observation, investigate risk, or trial a method against counterexamples. **Links** tracks potential placements separately from verified referrals.
5. **More** opens planning, editorial and calendar tools. Sending work to another owner requires a separate action. An accepted handoff does not mean a story was published.
6. **Results** connects search observations with outcomes. Import only a report you understand. Missing values stay unknown. See [measurement sources](docs/guides/results.md).

## Automation

Use JSON over the UI origin or the scenario API. Local access is scoped to the trusted computer. Forwarded requests require appropriate owner proof. Sending a project ID by itself grants no access.

| Operation | Endpoint |
|---|---|
| Discover source scenarios | GET /api/v1/scenarios |
| List or create projects | GET or POST /api/v1/projects |
| Read project and records, edit or archive | GET, PATCH or DELETE /api/v1/projects/{id} |
| Inspect history and export | GET /api/v1/projects/{id}/activity or /export |
| Inspect public URL or saved HTML | POST /api/capture with projectId, url and optional html |
| Read strategy or preview a change | GET or POST /api/v1/projects/{id}/strategy |
| Review permissions and start private work | POST /api/v1/execution/review then /api/v1/execution/start |
| Inspect the latest run | GET /api/v1/execution/latest?projectId={id} |
| Request cancellation | POST /api/v1/execution/{batchId}/stop with projectId |
| Review preferences and grants | GET /api/v1/settings?project={id} |

For edits, use the current revision. Refresh on conflict and review the changed evidence. A start request carries a unique requestId, the reviewId, revision and selected effects. Reuse the same request ID and identical body when delivery is uncertain. A new selection needs a new review. A terminal job state alone never certifies a visitor action.

## Existing consumers

The [page audit and recheck tool](docs/reference/page-audit-rechecks.md) retains source-level HTTP receipts. The CLI command `seo-optimizer audit <url> --json` remains available. Use browser observations alongside it. The [due-work projection](docs/reference/due-work-projection.md) preserves existing owner IDs, withdrawals and detail routes. Legacy demand records and archived measurements stay separate from project evidence. Trial-provider dispatch is disabled pending funded authorization.

## Validation

Run `test-genie execute seo-optimizer unit --wait`. The API includes opt-in PostgreSQL and browser tests. Inspect their prerequisites before interpreting a skipped test. See [product requirements](PRD.md) and [qualification limits](docs/internal/PROBLEMS.md).

## Documentation Map

- [Project storage, permissions and recovery](docs/workspace.md)
- [Browser checks and release evidence](docs/public-page-checks.md)
- [Decision rules, methods and publisher opportunities](docs/reference/strategy.md)
- [Private work and the reproducible browser walkthrough](docs/reference/private-execution.md)
- [Editorial handoffs and calendars](docs/guides/planning.md)
- [Settings, integrations and spending](docs/guides/settings.md)
- [First project walkthrough](docs/QUICKSTART.md)
- [Contributor orientation](docs/START-HERE.md)
- [Troubleshooting](docs/guides/troubleshooting.md)
- [API](docs/reference/api-endpoints.md) and [CLI](docs/reference/cli-commands.md)

## Customize Safely

Adjust the customer goal, review budget and connections inside the project. Test a new prioritization rule in Methods with a case it should change and one it must leave alone. For software changes, start with the [domain inventory](docs/concepts/DOMAINS.md), retain project-level authorization and repeat the [acceptance checks](docs/internal/TESTING.md).
