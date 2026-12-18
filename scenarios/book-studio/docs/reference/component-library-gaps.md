# Component Library Gaps


Record what Book Studio needed from `react-component-library`
and could not link as-is. Every ejection and every missing asset is a debt the
library can pay back only if it is written down here; a silent local fork is
not. Keep this file short and factual, and raise each entry with the library
(`scenarios/react-component-library/docs/reference/`).

## Ejections

Components copied into this scenario with `react-component-library adoptions
eject <component-id> book-studio --reason "..."`. One row per ejection.

| Component | Version | Reason | Revisit when |
|---|---|---|---|
| `AppShell` (shell ownership) | 2.1.12 | The sidebar must hold the active section's own collection under a row of section tabs, and a phone must show the list and the detail as separate screens. `AppShell` renders a fixed list of navigation links and has no slot for section content. | `AppShell` gains a sidebar content slot and a phone-pane switch |

The shell exception below is what the ui-health `standard_shell_ownership`
check reads. It covers exactly these two files.

```shell-ejection
{"archetype": "navigated-console", "reason": "Book Studio's sidebar holds the active section's own list (concepts, review queue or bookshelf index) under three section tabs, and on a phone the list and the detail are separate screens. AppShell renders a fixed navigation link list with no slot for section content, so the frame composes library Tabs and BottomNav itself.", "files": ["ui/src/layout/StudioShell.tsx", "ui/src/layout/StudioFrame.tsx"]}
```

## Missing Assets

Surfaces this scenario built locally because no library asset fit. Name the
shape the library would need, not the local file.

| Need | Nearest library asset | Why it did not fit |
|---|---|---|
| An app shell whose sidebar holds the active section's own collection under a row of section tabs, and that shows the list and the detail as separate phone screens | `AppShell@2` | `AppShell` renders a fixed list of navigation links in the sidebar and has no slot for section content. Book Studio composes `Tabs`, `BottomNav` and its own two-pane frame (`ui/src/layout/StudioFrame.tsx`) instead; the sidebar is fixed-width rather than resizable. A `sidebarContent` slot plus a `phonePane` switch on `AppShell` would let this frame be deleted. |
| A horizontally scrolling strip of large images with a per-item action and a selected state | `EvidenceCarousel@1` | The cover strip needs a pressed "preferred" control on each item and selection drawn as crop marks; kept local in `ui/src/features/concepts/CoverDirections.tsx`. |
| A paged image reader with a thumbnail strip, swipe and arrow keys | none | The spread reader (`ui/src/features/concepts/BookReader.tsx`) is local. A library `ImagePager` would also serve other proof and evidence views. |
| A review composer: a text box whose message also carries a verdict, per-aspect ratings, files and marks, with what is attached shown above the box | `PromptComposer@1`, `ComposerAttachmentTray@1` | `PromptComposer` has no slot for extra toolbar controls, cannot send a message that has no text or file, hard-codes its English labels, and its tray draws full file cards rather than small pictures. Web Studio, Video Studio and Book Studio each hand-build this composer (`ui/src/features/feedback/Composer.tsx` here). A shared asset should come from the three once their design settles. |
| An annotation layer over an image that draws and shows boxes and pins as fractions of the image | `OverlayCanvas@1` | `OverlayCanvas` only displays given rectangles; it takes no pointer input. `ui/src/features/feedback/MarkLayer.tsx` is local. Web Studio and Video Studio carry their own. |
| A motion surface that loads a pinned Rive runtime and scene with integrity checks, a static fallback and reduced-motion handling | `MotionPrimitive@1`, `AmbientCanvas@1` | Neither loads Rive. Book Studio, System Monitor and Prompt Manager each carry their own loader; the shared surface proposed in the Rive qualification notes would replace `ui/src/features/motion/`. |

## Cross-References

- `path:templates/scenarios/react-vite/docs/guides/choosing-ui.md` — when to eject and when to record a gap
- `path:templates/scenarios/react-vite/docs/concepts/UI-ARCHITECTURE.md` — where local components live
