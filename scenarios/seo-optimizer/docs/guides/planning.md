# Planning and editorial work

Choose **Planner → Add to plan**. Start with a customer question or open **Help me decide** to use evidence from the latest capture. **Pages** compares proposed paths, questions and onward links with the current landing page and captured internal links. A duplicate question or path prompts review. A captured link alone says nothing about search demand.

Choose a week by selecting its cable stop. The bars show the minutes left to review. Change the weekly budget by choosing the minutes in the selected week. **Rebalance** offers the next week with room for a review. Moving work later also moves open dependents and their tentative dates. Check the affected dates before saving. Fixed reminders in other apps keep their dates.

**Work on this now** adds the brief to Now for an explicit access decision. A checked prerequisite requires written evidence. An internal review does not establish a release, ranking change or customer outcome.

## Editorial

1. Save a page brief with a path, customer question, test and review date.
2. In **Story**, write and save a private draft. If the brief changes, review the wording again. **Send to Content Desk** creates a separate one-off text draft for the website. Sending identical wording again returns the same draft. The owner can continue editing through its own tools.
3. In **Channels**, read the active campaign and choose a destination. Add a tentative date first. Choose a private draft or propose a caption and campaign time for review. Reserve a slot only through the exact release controls in Channel Manager. Channel Manager checks the account, timing, link, spacing and media requirements. Media-dependent accounts need their media prepared in Channel Manager. Refresh the campaign to see changed status. Cancel a private proposal here. Manage a reserved release in Channel Manager. This workflow never submits to a provider.
4. **Calendar** shows the review and the last known time request. Personal Planner decides whether to place it, ask first or decline. Refresh the response after changes and update or withdraw the request as needed. Its times use the owner's time zone.
5. To copy fixed reminders, open **Channel Manager → Planner → Preview in Personal Planner** and review the saved campaign snapshot. Use matching time zones. Confirming sync shares upcoming active reminder titles and times across campaigns, removes outdated Channel Manager markers and reports how many times matched. Markers do not reserve work time. Repeat after schedule changes. Channel Manager remains the authority for handoff times.

## Storage and operations

The revisioned project record `planning/board` stores the weekly budget, briefs, draft content, last reported owner responses and recent change history. The API validates the complete dependency graph on write. Publication targets must be on or after review. A board change is conditional on its last saved revision.

`POST /api/v1/planning` takes project, task, revision and action. Personal Planner supports reserve, review and withdraw. Content Desk supports draft. Channel Manager supports channels, prepare, propose and cancel. Channel writes require the campaign version and account index from channels. Creating a post also requires caption and time. The server reads project scope, destination, article and review from storage and checks site connection settings. Peer addresses come from service discovery. Retry a failed operation against a refreshed snapshot. If a connection drops after an owner write, check its status before changing wording or creating another proposal.

Personal Planner registers SEO Optimizer for page reviews and Channel Manager for publishing markers. Both use their own time-request service principal. Verify provisioning with
`scenario-authenticator service-principals sync --only seo-optimizer-time-requests --only channel-manager-time-requests`.


## Isolated verification

Run `scripts/check-editorial.sh` with Go, Docker and OpenSSL. It builds both editorial owners and runs the SEO HTTP routes against a temporary PostgreSQL database. Personal Planner provides its production runtime with a disposable owner and test signing keys. The test checks request changes and withdrawal, exact Content Desk wording, duplicate retries, missing campaign setup, proposed dates and cancellation. All stores are temporary. It never reserves a release or contacts a provider.
