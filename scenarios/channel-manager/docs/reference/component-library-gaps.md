# Campaign navigation

[Workspace](../../ui/src/v7/app.jsx) owns the campaign switcher, grouped page navigation, per-channel shortcuts and unread count. On a phone the primary destinations stay in a tab bar and the menu holds the campaign and account controls. First-run setup replaces the entire frame. All views share the selected campaign, the write queue and the open composer.

## Shell ownership

The [UI manifest](../../ui/manifest.json) points to the exported workspace component. Revisit the shared shell when it supports the account section and the compact tab bar with the same campaign selection, overlay focus and setup behavior.

```shell-ejection
{"archetype":"navigated-console","reason":"Channel Manager groups campaign pages separately from live account shortcuts. Its phone tab bar keeps primary destinations visible while the menu contains the campaign switcher and account controls. The workspace owns these transitions and replaces the frame during first-run setup.","files":["ui/src/v7/app.jsx"]}
```
