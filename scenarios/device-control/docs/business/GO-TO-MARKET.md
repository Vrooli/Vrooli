# Launch a repeatable release check

## Purpose Of This Document

Pick a narrow first customer, show a defect they recognize, and find out whether they return when the build changes. A test order exercises the product. It cannot establish demand.

## Audience And Positioning

A small software team has changed a page with a coding agent. The team needs to see whether one requested behavior actually works. Start with a release engineer who still checks a phone and desktop by hand, and the agent that can rerun the same check during review.

**Did the fix reach the small screen?** Give the reviewer the failed expectation, the affected viewport and a screenshot. Let the coding agent repeat the check after a change. The local workspace extends the journey to recording, programs and control of authorized devices.

## Channels

| Entry point | What the visitor can try | Measure |
| --- | --- | --- |
| [Website verification](../../../landing-page-business-suite/ui/public/services/website-verification/) | Inspect a real example, the check method and its limits before choosing the sandbox | Sample opened, failure understood, authorized check completed |
| [Skill](../../skills/verify-website/SKILL.md) and [MCP client](../../verification/INSTALL.md) | Discover scope and availability, then compare a quote to a caller budget | Eligible quotes, budget declines, complete orders, successful recovery |
| [CLI](../../verification/README.md) and CI | Run a fixture, introduce one defect and verify the repair with the same expectations | Independent second run, false alarms, time to a useful verdict |
| Device Control | Open **Runs → Check a local sample**, then inspect the screenshots | First useful result, evidence reviewed, second build checked |

Keep the public page, its structured data, the agent guide and the offer projection aligned with [one offer](../../../offer-desk/api/internal/serviceoffer/testdata/website-verification-offer.json). Publish only after release approval. Use the [storefront checks](../../../landing-page-business-suite/docs/reference/WEBSITE_VERIFICATION.md) when changing any example or delivery term.

## Launch Motion

1. In the first two weeks observe twelve teams performing a release check. Record the last missed issue, time cost and current verification method. Ask for a repeatable expectation that requires no personal data.
2. In weeks three and four guide six teams through the example. Have the engineer choose an approved test page. Keep credentials, customer records and production writes outside the pilot. Measure assistance separately.
3. In weeks five and six ask for two new builds checked independently. Compare evidence and the next decision. Seek paid commitments only once price, fulfillment and support have an authorized live path.

A useful demonstration fits in a minute. Reveal a store address on desktop, show the failed narrow view, inspect the screenshot and expectation, then run against a corrected build. End on what changed and what is still unknown. Use an actual phone for a claim about a physical phone.

## Messaging

Two entry points lead to the same evidence.

- **For the engineer** — “Your agent says the pickup address is fixed. Check it on two screens.” Show the human report beside the exact expectation and an accessible text description.
- **For the agent** — “Check one authorized page and return failed expectations with screenshot references.” Include the profile, limits, test status, buyer budget, retry behavior and private retrieval instructions.

A useful search page answers a specific question, such as how to check a mobile layout after an AI edit. Show a reproducible failure, a fix and missing coverage. Keep machine-readable claims consistent with the visible page, as [Google’s structured data guidelines](https://developers.google.com/search/docs/appearance/structured-data/sd-policies) require. Measure search impressions and completed checks per landing page before expanding into fix verification or monitoring. Avoid pages that repeat the same example under different names.

## Validation Experiments

| Question | Pilot threshold | Stop or change direction |
| --- | --- | --- |
| Can people start quickly? | Five of six complete a first replay within 15 minutes | Watch setup and remove the first blocking step. |
| Will they return? | Four of six check two later builds without help | Learn which expectation failed to generalize. |
| Is the report useful? | Three of six use sanitized evidence with a teammate | Improve the smallest handoff that lets a person reproduce a finding. Never forward the buyer file. |
| Will they buy? | Two of six commit to an approved paid pilot | Check whether an existing tool already provides the same result at lower effort. |
| Is delivery trustworthy? | Zero duplicate settlements or unauthorized actions | Halt paid admission, reconcile and repair before resuming. |

Report cohort sizes, exclusions and manual intervention. Count a deliberate failing application separately from a service failure. Use opt-in aggregate measurements. Do not collect private URLs, session contents, order credentials or screenshots for marketing.

[Playwright’s trace viewer](https://playwright.dev/docs/trace-viewer) already gives developers detailed debugging evidence. Test whether a compact independent report makes handoff faster for teams without that setup. Accessibility findings from automation require interpretation and manual checks, as [W3C explains](https://www.w3.org/WAI/test-evaluate/tools/selecting/). A passing result covers the stated expectations on the measured surfaces.

## Cross-References

[Offer economics and gates](MONETIZATION.md) · [Release checks](../../verification/RELEASE.md) · [Operator guide](../operations/RUNBOOK.md)
