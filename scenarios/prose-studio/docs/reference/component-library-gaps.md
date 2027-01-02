# Writing workspace and the console shell

The classic utility pages still mount the shared [AppShell](../../ui/src/layout/AppShell.tsx). The writing desk needs one persistent masthead with Library, Training and Settings, space for an independent manuscript outline and a collapsible feedback margin. At narrow widths the three destinations move into a dialog. AppShell 2’s console sidebar and mobile tab bar would occupy the same edges as the chapter controls and editing tools. Revisit this choice when the console supports a single horizontal masthead with a compact menu and two page-owned rails.

Only StudioShell controls destinations. The two editor panels and the collection steps are local navigation within the current work. Keeping the navigation and complementary landmarks lets assistive technology users reach them independently.

```shell-ejection
{
  "archetype": "navigated-console",
  "reason": "A persistent horizontal masthead and compact dialog leave both rails available for chapters and feedback. The editor and training landmarks navigate the current work inside this shell.",
  "files": [
    "ui/src/v5/StudioShell.tsx",
    "ui/src/v5/editor/EditingMargin.tsx",
    "ui/src/v5/editor/Outline.tsx",
    "ui/src/v5/training/CollectionControls.tsx"
  ]
}
```
