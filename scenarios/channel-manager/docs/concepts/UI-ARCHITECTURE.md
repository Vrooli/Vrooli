# Channel Manager UI

## Entry and navigation

[App](../../ui/src/App.tsx) delegates to [Root](../../ui/src/v7/Root.jsx). The campaign opens at the root URL. [Workspace](../../ui/src/v7/app.jsx) coordinates the visible view, selected account, overlays and changes to the shared document. Use `/#/planner`, `/#/inbox`, `/#/results`, `/#/accounts`, `/#/activity` or `/#/settings` to open a view directly. Settings also accepts `/settings`.

## Source layout

| Files under [ui/src/v7](../../ui/src/v7) | Responsibility |
| --- | --- |
| `request.js`, `workspace.js`, `Root.jsx` | Resolve the API base, load saved state, order writes and recover failures. |
| `campaigns.js`, `Operations.tsx` | Filter work by campaign, preserve other campaigns and inspect the separate account ledger through Activity. |
| `setup.jsx`, `profile.jsx` | First campaign, account setup, published history and planned previews. |
| `compose.jsx`, `studio.jsx`, `attachment.jsx` | Draft, select media and inspect the intended destination. |
| `inbox.jsx` | Keep questions tied to posts, prepare replies and review assistance. |
| `outcomes.jsx`, `resultReport.js` | Read results and calculate displays from observed receipts. |
| `preferences.jsx`, `alerts.jsx`, `funding.jsx`, `connections.jsx` | Edit local preferences and display separate owner responses. |
| `shared.jsx`, `recovery.jsx`, CSS and bundled assets | Shared controls, error presentation, responsive layout and visual treatment. |

## Data flow

Only persist user work. Keep open dialogs, selected tabs, loading indicators and service responses transient. Empty state uses a blank campaign. Failure must preserve the last known edits. Saving a workspace cannot establish notification delivery, a business balance, publication or payment.

## Cross-References

[Design contract](../../DESIGN.md) · [Experience journey](../../experience/README.md) · [Failure handling](../internal/ERROR-HANDLING.md)
