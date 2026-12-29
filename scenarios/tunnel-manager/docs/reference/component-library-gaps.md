# Remote access navigation

The seven administrative routes still use the shared AppShell/2 in `ui/src/layout/AppShell.tsx`. Its mobile destinations share the desktop item labels, and the utility slot moves to a phone header.

Atlas uses a separate first-run page without navigation. Its phone bar relabels Overview, Your apps and Connections as Home, Apps and Setup. More opens a focused dialog containing Devices, Diagnostics and Settings. The desktop computer shortcut belongs below the two groups of destinations and has no phone header equivalent. A single shared item list would either repeat destinations or change the approved navigation. Only the composition of this frame is local.

```shell-ejection
{
  "archetype": "navigated-console",
  "files": ["ui/src/remote/Home.tsx"],
  "reason": "The approved Atlas navigation needs per-breakpoint destination labels, grouped desktop items, a desktop-only computer shortcut and a More dialog. AppShell/2 shares item labels and moves its utility slot to a mobile header."
}
```

Revisit this decision when the library supports those slots. Check all seven deep links, first-run cancellation, keyboard focus on More, RTL direction and the phone bar at 320 and 390 pixels before switching.
