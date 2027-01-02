# Photo navigation and Guest view

Tarazed uses the navigated console pattern. [Home](../../ui/src/app/Home.tsx) owns the responsive list of destinations. Seven links become five phone tabs, with Activity and Settings moved into page headers. In Guest view exactly two links and a **Leave guest view** button remain in the navigation. That button opens the owner challenge in place. It has no URL. Opening the viewer or Studio hides the entire navigation surface.

The shared AppShell version 2.1.12 requires an href for every navigation item. On a phone it places a utility in the header. Its bottom tabs cannot put a challenge button beside the two permitted links. A fake destination would allow browser history or a saved link to open an owner action outside the guest interaction. The limitation applies to this one frame. Use the shared shell when it can represent the bottom action as a button in addition to the two links.

```shell-ejection
{
  "archetype": "navigated-console",
  "files": ["ui/src/app/Home.tsx"],
  "reason": "The phone guest bar needs a non-link owner challenge beside two photo links. AppShell 2.1.12 exposes link items and moves utility controls to the header."
}
```

[App tests](../../ui/src/App.test.tsx) exercise mode changes and [served journeys](../../scripts/browser/journeys.py) check that a refresh preserves guest restrictions. Recheck keyboard focus, direct links, mobile placement and guest access before replacing the frame. The [shared accessibility test](../../ui/src/App.a11y.test.tsx) covers loading the library and retrying a refusal.
