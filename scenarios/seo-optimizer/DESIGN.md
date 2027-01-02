# Trace · SEO Optimizer

## Intent

Help a product owner make one useful change for a prospective customer. Start with a question that visitor would ask. Put the first obstacle, its source and the action that can be taken today on the same screen. Use everyday words first. Show technical checks when someone asks for evidence.

The visual reference is [Trace v10 in Web Studio](https://web-studio.itsagitime.com/#/work/seo-optimizer-search-decisions/v10/preview). The application reuses the original landscape, typeface, icon paths and illustrations. Project records supply the copy. The production interface omits the design review controls.

## Layout

On desktop, the project switcher anchors the left edge of the header. Now, Links, Strategy, Results and More sit in the center. The illustrated crossing introduces the decision. The wider column below it contains selectable work. The dark panel beside the list shows exactly which items the owner will review.

On a phone the illustration moves below the question. Navigation stays within thumb reach. The selection panel becomes a short strip above it. Keep enough bottom padding to scroll the last action above both controls. Route-specific forms open in a dialog so users can return to their previous context.

The rail illustration represents review weeks. Its stops select a week without committing a release. The ridges in Results encode the selected metric. A peak opens that date’s underlying observations. The missing-data view offers an import and a connection check.

## Color and typography

Use Archivo with tight headline tracking, dark green text, a warm neutral background, white panels and mint selected rows. Use the high contrast green action on the dark permission panel. The warm accent identifies the first suggestion. Keep status text visible independently of color. Reserve the largest type for the customer decision and measured totals.

## Feedback & State

Keep the initial shell and a loading placeholder visible until the workspace resolves. A failed read offers retry. An unavailable view offers a return to project selection. Preserve unsubmitted setup values for the browser session. Imported HTML, prior research, fresh browser observations and a private test each have different meanings. Show unknown results explicitly. Never render an absent measurement as zero.

Guided mode pairs a task with a short observation. Evidence mode exposes sources and acceptance criteria. Opening the task reveals the full action. The user can review a single task or the selection. Show an agent option only when the server can offer that capability.

## Request Lifecycle

1. Resolve the workspace and preferred project. Fetch versioned records, strategy, permissions and the latest batch. Discard responses to superseded loads.
2. Review what will leave the workspace. Capture visits a public page in an isolated browser. Importing HTML inspects the supplied text locally.
3. Read the available effects, revision and expiry from the server. Require another review if the instructions change. Submit the review with a stable request ID.
4. Show progress from persisted events. Read the owner state on reconnect. Reconcile cancellation before displaying a final state. Preserve the original observation alongside the private result.
5. Recheck production only after an independently approved release. A passing private copy changes no public claim.

## Accessibility

Use named buttons, native dialogs, explicit checkbox and switch state, keyboard chart navigation and a daily table. Test with a keyboard, touch emulation and reduced motion. Keep long URLs and source details inside the viewport. Compare the same project at 1440 × 960 and 390 × 844 against the Web Studio stage with its review toolbar hidden.
