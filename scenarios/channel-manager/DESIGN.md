# Channel Manager design contract

## Intent

Use the [Web Studio v7 proposal](https://web-studio.itsagitime.com/#/work/channel-manager-release-proofs/v7) as the visual reference. A founder should be able to answer “What needs attention?” before inspecting individual posts. The review toolbar, example business, balances, seeded conversations and fault controls belong only in the design workspace.

## Visual hierarchy

- Use Archivo, a quiet page background and dark ink. Reserve the primary blue for the next action, selected navigation and relevant links. Keep text legible over the sky illustration.
- Give Today a prominent next step. Follow it with the work behind that recommendation. Hide detailed evidence until someone asks for it.
- Keep the current account, audience and destination visible throughout composition. Show upcoming and imported posts together with explicit status. Preserve the characteristic grid, feed or video layout of the account being previewed.
- Pair Results charts with counts, units, time ranges and an explanation of how an outcome was attributed. Keep a route back to the underlying post.
- Separate private preferences, public identity and business payer. Group Settings into My profile, Notifications, Appearance, Plan & credits, Integrations, Publishing and Privacy & activity. Keep the same controls reachable from a phone.

## Feedback & State

Explain the next action at the point of failure. A missing asset should identify the post to repair. A lost publication response should direct the operator to the original account. Keep an uncertain item visible until reconciled. Never present opening a link or copying a reply as evidence of delivery.

Show a loading skeleton during the first read. Successful empty reads lead to setup or a relevant first action. Distinguish a failed read from an empty account and an unavailable business service from a zero balance. Use actual service results for all externally meaningful confirmations.

## Request Lifecycle

Keep unsaved text visible, expose the save result and preserve a private copy on conflict. Recheck the exact revision before handing off. Treat approval, the public link and any subsequent business conversion as separate facts. On a payer switch, clear stale usage before displaying the next response.

## Accessibility and review

Check a narrow phone, a landscape tablet and a wide desktop. Include keyboard navigation, visible focus and return from dialogs, accessible form labels, zoom, reduced motion, dark appearance, long names and status text independent of color. Inspect dates around daylight-saving transitions. Separate language coverage from visual review. See the [acceptance matrix](docs/internal/TESTING.md).
