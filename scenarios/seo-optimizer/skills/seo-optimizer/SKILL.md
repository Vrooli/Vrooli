---
name: "seo-optimizer"
description: "Use Trace to identify customer obstacles, inspect private repairs, plan acquisition work and measure outcomes with SEO Optimizer"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["skill", "search", "measurement", "analytics"]
  icon: "search"
  status: "active"
  revision: 6
  createdAt: "2026-03-19T00:00:00Z"
  updatedAt: "2026-12-31T00:00:00Z"
  requires:
    scenarios: ["seo-optimizer"]
    commands: ["vrooli scenario port", "seo-optimizer"]
  origin:
    kind: "authored"
---
## SEO Optimizer · Trace

Find the earliest obstacle between a potential customer and their goal, resolve it where possible and verify the result. Start with **Now** in the intended project. A passing HTTP check can coexist with a broken visitor action.

### Choose the next move

Use the scenario lifecycle to start SEO Optimizer if needed. After a start or restart run `vrooli scenario wait seo-optimizer` once. Open the UI through the supported workspace. For a local API call, resolve the running API port with `vrooli scenario port seo-optimizer API_PORT`. Respect the workspace identity and agent restrictions. A project ID or a familiar website address alone grants no access.

| Situation | What to do | What counts as evidence |
| --- | --- | --- |
| New website or scenario | Open Start, select the scenario or enter the public address and describe one customer action. Confirm the selected site, offer and goal. | A saved project and an observable next action |
| Unknown visitor experience | Use Checks to collect the page. Inspect the source, browser status, headings, search preview, sharing metadata and links. Independently exercise the customer journey on desktop and mobile. | Dated captures and a direct observation of the action, with missing checks called out |
| A customer is blocked | In Now select the relevant work. Review the investigation or private draft scope, permissions and checks before starting an agent. Inspect progress, stop when scope changes and review the candidate against the same path. | Run receipt, actual changes and a repeatable before-and-after check |
| Unclear value or positioning | In Strategy record the customer, competing alternative, evidence, constraint, action and reason to stop. Challenge the cheapest assumption first. | Evidence that distinguishes alternatives or a reason to stop promoting |
| Coverage or discovery gap | Use Links to verify relevance and publisher requirements. Use AI answers to preserve the question, answer, citations and observation date. Track unresolved risks. | A verified page or answer, with uncertainty and a falsifiable next check |
| A new decision rule could help | Use Methods to replay failures, known successes and counterexamples. Review the changed recommendations in a private trial. Roll back if it adds false positives or misses a blocker. | Comparable cases and a recorded decision |
| Work has a real dependency | Plan the brief with an owner, prerequisite and review date. Use Content Desk for the draft, Personal Planner for review time and Channel Manager for distribution preparation. | The receiving tool’s receipt for the intended brief revision |
| A change is live | Repeat the original public check, then use Results to compare like periods. Inspect a peak and send a specific reading to Now when it suggests a test. | Public verification plus dated measurements tied to the actual action |

Use Settings to inspect the site’s integrations, permissions, activity and limits. Respect the supported operation’s authorization for spending, provider access, publication, external submissions and outreach. A private candidate, an approved draft and a public release are distinct states. Confirm the deployed revision before attributing public effects to a change.

### Verify and carry forward

- For release checks, run `seo-optimizer audit <url> --json`. Use the [release profiles and recheck workflow](../../docs/reference/page-audit-rechecks.md) for a repeatable baseline and regression comparison. Schedule a later check only when further evidence genuinely depends on time.
- For traffic and conversion evidence, follow [Results and provider setup](../../docs/guides/results.md). A CSV represents supplied readings. Search Console represents the configured property and date range. Preserve the source, observation time, goal definition and any gaps.
- For keyword strategy, compare the same query intent, market and dates. Use the [opportunity sheet and provisional scoring method](../../docs/reference/search-targeting.md). Leave unsupported inputs unscored. Site impressions measure observed exposure and cannot establish total market demand.
- Hand off the project name, customer goal, evidence, actual action, verification result and remaining decision. Preserve durable receipts in the owning scenario.

### Troubleshooting & Edge Cases

- **Browser unavailable or page requires sign-in.** Preserve partial results. Use supplied HTML for source inspection or an explicitly shared browser surface for a protected journey. Keep public, private and imported observations distinct.
- **No Search Console data.** Check the exact project grant, site settings, property, token expiry and report dates. An independently authorized GSC MCP can supply on-demand evidence for an approved property. It does not populate the archive. Use `integration-hub connect gsc` for the separate desktop setup. Never put tokens in chat or source control.
- **Changed project or stale revision.** Reload and compare current inputs before retrying. Inspect the existing run or peer receipt before repeating any action. If tools are disconnected, keep the brief and record the missing dependency.
- **No measured outcome.** Keep the result unknown. An empty data source, a draft, a scheduled review and a heuristic score cannot demonstrate traffic, customer demand or revenue.
