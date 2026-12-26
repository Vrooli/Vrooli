# Book Studio motion scenes (Rive)

The sources for the `.riv` files the UI plays. Each scene is a Rive CLI project:
`rive.yaml` plus RML markup. There are no Luau scripts, so the published files are
unsigned and need nothing beyond the web runtime.

| Scene | Class | Artboard / state machine | Source | Output |
|---|---|---|---|---|
| `shelf` | stage | `Shelf` / `Shelf` | `shelf/` (shelf, book, board, data `.rml`) | `src/features/motion/assets/shelf.riv` |
| `seal` | micro | `Seal` / `Seal` | `seal/seal.rml` | `src/features/motion/assets/seal.riv` |

`src/features/motion/assets/manifest.json` records each scene's file, bytes,
sha256, artboard, state machine, view-model contract, class, `watermarked`, CLI
version and build date, plus the target runtime: `@rive-app/canvas` pinned at exactly 2.55.1, the fleet's approved Rive runtime.

## Edit and rebuild

```bash
cd scenarios/book-studio/ui
rive motion/shelf --verify                     # offline check, free
rive inspect motion/shelf --summary            # "problems" must be []
rive motion/shelf --screenshot --advance=30    # headless look (opaque dark backdrop)
node scripts/build-motion.mjs --check          # verify + inspect every scene; publishes nothing
node scripts/build-motion.mjs --only=seal      # publish one scene, keep the others' manifest entries
node scripts/build-motion.mjs                  # publish every scene
```

- **Publishing costs allowance.** Each `--publish` counts against the Workspace's
  monthly CLI allowance (50 on the Free plan), whether or not it then succeeds.
  Iterate with `--verify`, `inspect`, `--screenshot` and `--commands`, and
  publish once at the end. Never use `rive push`, `--publish=web` or
  `--publish=realm` for these scenes.
- RML rules that bite: the **first** sibling draws on top. Within one shape, the
  **last** paint draws on top. Rotation is in radians. `LinearAnimation.duration`
  is in frames (60 fps). Transition `duration` is in ms. A feathered `Fill` needs
  `fillRule="clockwise"`.
- Headless captures bind the view model's **first** instance (or the artboard's
  `viewModelInstanceId`), not `defaultInstanceId`. To preview a populated shelf,
  make a scratch copy that inserts a populated instance first. Do not commit
  preview instances.
- Every hand-written instance must carry a value for every property. A missing
  one makes the path unresolvable ("no property at this path").

## Watermark

The Workspace is on a plan that adds the Rive splash. Every published file plays
a black "RIVE" splash for about 2.2–2.6 s before the scene draws. The build
script records `watermarked: true` from the CLI's `watermarked:` line. Nothing in
the files or hosts removes, covers or shortens it.

The scenes are designed to be correct once the splash ends:

- **Shelf:** the host loads books during the splash. When it ends, they are
  already at rest; each row's 0.4 s Appear fade has usually finished under it.
- **Seal:** `stamped` = true on load goes straight to the resting seal, with no
  press animation.

**Each Rive instance plays its own splash**, and the runtime reports no
"splash ended" event (measured: about 2.2–2.6 s after `onLoad`). The app does
not cover, delay or hide it. It limits how often it plays instead, in
`src/features/motion/policy.ts` and `ShelfStage.tsx`:

- **Stage scenes** (the shelf) play on any export. The shelf is loaded once per
  visit and its canvas is re-attached when the bookshelf is opened again, so the
  splash shows once per visit, not once per navigation.
- **Micro scenes** (the seal) play only when the manifest says the export is
  not watermarked. Until then the seal is the SVG drawing in `Seal.tsx` with a
  CSS press. Rebuilding the scenes on a plan without the splash flips
  `watermarked` to false and the Rive seal turns on with no code change.
- `?motion=off` plays no scene. `?motion=all` also plays watermarked micro
  scenes, for evaluation. Settings has a "Bookshelf motion" choice (Rive scene
  or Standard). Reduced motion and forced colours always use the DOM layer.

## Shelf: contract

The host owns layout. It computes every rectangle in CSS px inside the shelf
container, draws the group headings as DOM text, places one transparent
focusable `<button>` per book, and keeps a non-Rive fallback. Rive draws books
and boards in one transparent canvas played with `Fit.Layout` + `Alignment.TopLeft`,
so one artboard unit is one CSS px.

### View model `Shelf` (bound to the artboard; `autoBind: true`)

| Property | Type | Meaning |
|---|---|---|
| `books` | list of `Book` | One row per book. A later row paints on top. |
| `boards` | list of `Board` | One row per shelf ledge |
| `boardTop`, `boardFront`, `boardEdge`, `shadow`, `pageLine`, `sideShade`, `ink`, `accent` | color | Theme tokens (ARGB). Instances `Light` (default) and `Dark` carry the designed values. |
| `proofInk` | color | Marks printed on a proof's paper band. Keep it dark in both themes. |
| `motion` | number | Global time scale, default 1. `0` makes every eased value jump and suppresses the flight. Use it for container resizes and `prefers-reduced-motion`. |

### View model `Book` (list item)

| Property | Type | Meaning |
|---|---|---|
| `x`, `y` | number | Top-left of the front cover, CSS px. Changing either one flies the book. |
| `w`, `h` | number | Front-cover size, CSS px. Lift, trail and shadow scale with `h` (150 = reference). |
| `depth` | number | Page-block thickness in px; the spine and top faces recede up-left at 0.42 / 0.34 of it. |
| `spineColor`, `paperColor` | color | Cloth (spine face and board edge) and page block |
| `cover` | image | The cover image, `fit cover` into `w` × `h` |
| `isProof` | boolean | A thin paper belly band low on the cover; the cover art is untouched (no wash), so a proof looks exactly as vivid as a finished book. Band: full cover width, height max(12, 0.09 h) px, bottom edge 0.06 h above the cover's bottom, `paperColor` at 94 % opacity, `proofInk` hairlines top and bottom. A registration mark, about 0.6 of the band's height, sits in its centre. It fades in over 0.2 s. No text. |
| `hovered` | boolean | Lift 5 px, scale 1.025, 150 ms ease-out, shadow widens |
| `selected` | boolean | Lift 7 px, 180 ms, plus an ink rule under the book |
| `_fly` | trigger | Internal. The book's own listeners fire it when `x` or `y` changes. Do not write it. |

### View model `Board` (list item)

| Property | Type | Meaning |
|---|---|---|
| `x`, `y` | number | Left end of the ledge's front-top edge, the line books stand on. Books are placed with `y + h = board.y − 4`. |
| `width` | number | Ledge length to the right. Position and width glide over 0.7 s. |
| `retired` | boolean | Fades the board out in 0.2 s; remove the row afterwards. |

### Motion

- **Regroup flight:** the host writes the new `w`, `h`, `depth`, then `x`, `y`.
  - Position eases over 0.75 s on a cubic (0.5, 0, 0.2, 1).
  - The book lifts 38 px (scaled by `h`) and grows to 1.2× at mid-flight. Its contact shadow widens 1.45×, softens (feather 5 → 14) and lightens.
  - It tilts up to ±4.3° toward its direction of travel (lead minus lag).
  - It settles with a 1.6 px press and a 0.99 squash; there is no bounce.
  - Two hairline ghost frames trail behind about 50 ms and 100 ms late, with a few ink motes.
- **Stagger:** the host staggers each book's write by 55 ms in the target's reading order, capped at 700 ms in total. Only books whose rectangle changed take part.
- **Appear:** a new row fades in and drops 10 px over 0.4 s. A new board fades in over 0.3 s.
- **Idle is still.** With `enableSettling: true` the render loop stops when nothing moves, and `rive.isSettled` is true. Measured: true at rest, and true again about 1.2 s after a regroup ends.

### Runtime calls that work (`@rive-app/canvas` 2.55.1, verified in Chrome; also verified on `@rive-app/webgl2` 2.60.0)

```js
const r = new rive.Rive({
  src: "shelf.riv", canvas, autoplay: true, autoBind: true,
  stateMachine: "Shelf", enableSettling: true,
  layout: new rive.Layout({ fit: rive.Fit.Layout, alignment: rive.Alignment.TopLeft }),
  onLoad: () => r.resizeDrawingSurfaceToCanvas(),
});
const vmi = r.viewModelInstance;                  // Shelf
const books = vmi.list("books");
const book = r.viewModelByName("Book").instance();
book.number("w").value = 100; book.number("h").value = 150; book.number("depth").value = 10;
book.number("x").value = 58;  book.number("y").value = 52;
book.color("spineColor").argb(0xff, 0x6e, 0x6a, 0x62);   // or .value = 0xAARRGGBB
book.boolean("isProof").value = true;
// canvas: pre-scale the cover to drawn size first (see "Cover sharpness on canvas")
const img = await rive.decodeImage(coverBytes);           // Uint8Array of the PNG/JPEG
book.image("cover").value = img; img.unref();
books.addInstance(book);   // rows paint in add order (later on top): decode covers in
                           // parallel, but add books in a fixed order. removeInstance(book) drops one.
books.swap(i, j);           // reorders paint without rebuilding rows (no fade, no snap)
vmi.color("ink").value = 0xff141414;
vmi.number("motion").value = 0;   // snap (resize); restore to 1 after two animation frames
r.isSettled;                      // true when idle
r.cleanup();
```

The reference host is a plain-JS ES module, `ShelfScene`, with `shelfLayout()`,
`spineColour()` and `coverForHeight()`. It shows:

- paint order: movers are swapped to the end of the list;
- resize handling: `snapTo()` with `motion` 0;
- board fades: `retired`, then remove;
- the DOM overlay;
- cover pre-scaling for canvas.

The app's port of it is `src/features/motion/shelfScene.ts` (the scene class)
and `src/features/motion/ShelfStage.tsx` (the React host); `Seal.tsx` holds the
seal host. Those are the files to read and change. The plain-JS original was a
scratch harness and is not kept.

### Cover sharpness on canvas

`@rive-app/canvas` draws a downscaled image without filtering. A 1600 px cover
shown 150 px tall aliases: thin serifs break up, so "How a" reads as "llow a".
This was measured identically on canvas 2.55.1 and 2.60.0; webgl2 filters it smoothly.

Fix it on the host. Resample each cover once, with the browser's high-quality
filter, to about the largest size it is drawn at, then call `decodeImage`:

```js
const bmp = await createImageBitmap(new Blob([bytes]));
const h = Math.ceil(cssHeight * devicePixelRatio * 1.25);       // 1.25 = hover/flight lift
const scaled = await createImageBitmap(bmp, { resizeWidth: Math.round(bmp.width * h / bmp.height), resizeHeight: h, resizeQuality: "high" });
const c = new OffscreenCanvas(scaled.width, scaled.height);
c.getContext("2d").drawImage(scaled, 0, 0);
const png = new Uint8Array(await (await c.convertToBlob({ type: "image/png" })).arrayBuffer());
const img = await rive.decodeImage(png);
```

With this, canvas 2.55.1 matches webgl2 in close-up comparison. It cost about
45 ms for 12 books, hidden under the splash. Re-run it if the shelf's cover
height or the DPR grows (the narrow layout uses 96 px, the wide layout 150 px).

## Seal: contract

Square canvas, `Fit.Contain` + `Alignment.Center`, transparent. One instance per
seal. `useOffscreenRenderer: true` lets webgl2 instances share one GL context;
`@rive-app/canvas` accepts the option and ignores it. The DOM wrapper carries the accessible name
(`role="img" aria-label="Approved"`).

| Property | Type | Meaning |
|---|---|---|
| `press` | trigger | Stamps the seal: about 1.25× → 0.97 → 1.0 with a −7° → 0 turn, and an ink ring spreading to 1.1× and fading. 14 frames = 233 ms, ease-out. Leaves `stamped` true. |
| `stamped` | boolean | True on load, or set later without a press, shows the resting seal with no motion. False clears it at once (reset). |
| `glyph` | number | 0 = check (round-capped stroke), 1 = star (filled) |
| `ink` | color | Every mark |
| `size` | number | The rendered CSS size in px. Set it. Stroke widths follow it (hairlines stay about 1 px), the inner ring and fine ticks fade out below about 45 px, and the glyph grows up to 1.3× toward 24 px. |

```js
const s = new rive.Rive({ src: "seal.riv", canvas, autoplay: true, autoBind: true,
  stateMachine: "Seal", enableSettling: true, useOffscreenRenderer: true,
  layout: new rive.Layout({ fit: rive.Fit.Contain, alignment: rive.Alignment.Center }),
  onLoad: () => {
    s.resizeDrawingSurfaceToCanvas();
    const v = s.viewModelInstance;
    v.number("size").value = 24;
    v.number("glyph").value = 0;
    v.boolean("stamped").value = alreadyApproved;   // rest, no animation
  } });
s.viewModelInstance.trigger("press").trigger();      // stamp
s.viewModelInstance.boolean("stamped").value = false; // reset
```

## Runtime: `@rive-app/canvas` 2.55.1 (exact pin)

The fleet approves `@rive-app/canvas` at exactly 2.55.1. Both published files run
on it unchanged; no republish was needed. Each call the host uses was checked in
Chrome against canvas 2.55.1:

| API | 2.55.1 | Evidence |
|---|---|---|
| `autoBind: true` + `rive.viewModelInstance` | works | Theme colours and lists bind; books render |
| `rive.viewModelByName("Book").instance()` | works | Rows created at runtime |
| `list.addInstance` / `removeInstance` | works | 12 and 60 books added; a remove + re-add round-trips |
| `list.swap(i, j)` | works | Paint order flips with no row rebuild, the same as webgl2 2.60.0 |
| `number` / `boolean` / `color` (`.value`, `.argb`) / `trigger().trigger()` setters | works | Flight, hover, select, theme, seal press |
| `image(...)` property + `rive.decodeImage` + `unref()` | works | Covers render (pre-scale them; see above) |
| `Fit.Layout` + `Alignment.TopLeft` | works | 1280, 900 and 390 px, including live resizes |
| `Fit.Contain` + `Alignment.Center` | works | Seal at 160, 96, 48 and 24 px |
| `enableSettling` / `isSettled` | works | True at rest and after a regroup or press |
| `useOffscreenRenderer` | accepted, no effect | A webgl2-only option |
| `stateMachine: "<name>"` | works | The single-name option the hosts use |

**Substitutes, if a call were ever unavailable:**
- Without `swap`, remove and re-add the row. It works on both runtimes, but the re-added row replays its 0.4 s Appear fade, so `swap` is preferred.
- Without `enableSettling`, pause the Rive instance once it has been idle for about 1.2 s after the last write, and play it on the next write.

Neither substitute is needed on 2.55.1.

**Compared with webgl2 2.60.0:**
- Layout, motion, shadows (feathers), theme and seal frames look the same. Across a full 1280 px rest frame, the mean absolute pixel difference is 0.65/255, and 0.2 % of pixels differ by more than 40.
- The one visible difference is cover downscaling (fixed on the host).
- canvas loads faster: `onLoad` at about 0.08–0.14 s against 0.3–0.96 s.
- Frame timing held 60 fps on both.

## Measured (headless Chrome 1280 × 1000, local server, 2026-12-17)

| | Value |
|---|---|
| `shelf.riv` | 22,605 bytes (sha256 `f512e4c00a70e6c2ef32412a5fb95a70617fb45be7ad8092d2f17abab206c00c`). Most of it is the splash; the scene markup compiles to about 4 KB. |
| `seal.riv` | 17,446 bytes |
| `onLoad` | 0.08–0.14 s after navigation (canvas 2.55.1); 0.3–0.96 s (webgl2 2.60.0) |
| Splash visible | from about 0.4 s after `onLoad` until about 2.2–2.6 s after it |
| First non-splash frame | canvas 2.55.1: 2.8–3.1 s after navigation (12 books), about 3.5 s with 60 books |
| Frame timing during a regroup, 12 and 60 books, canvas 2.55.1 (also webgl2 2.60.0) | rAF mean 16.67 ms, p95 ≤ 16.8 ms, max 16.8 ms (about 155 frames over 2.6 s) |

That frame timing is the main-thread rAF cadence on this desktop GPU, not a
phone measurement.

## Publishes used

| # | What |
|---|---|
| 1 | shelf v1 |
| 2 | shelf v2 (motion scale, Appear, board `retired`) |
| 3 | seal v1 |
| 4 | shelf v3 (`proofInk`) |
| 5 | shelf v4 (proof belly band, no wash) |

That is 5 publishes this round (limit 12). The Workspace total this month is 7 of 50.

## Not done or known limits

- **Splash:** it plays per instance, and the runtime gives no "splash ended" signal (see Watermark).
- **Flight path:** the mid-flight contact shadow follows the book's straight eased path; it does not stay on a floor plane.
- **Ghost frames** trail on the eased path, so on a mostly vertical move they read as stacked frames rather than a streak.
- **Motes** are deliberately faint and barely visible at 390 px.
- **Paint order among movers** is host-controlled (`swap`). Rive has no automatic z-order by height.
- **`glyph` is a number**, not an enum.
- **Not tested:** on phones, Safari, `prefers-reduced-motion` in a real browser (the host reads it and sets `motion` 0; the headless capture proved `motion` 0 snaps), and with more than 60 books.
- **Covers** in the proof are the Book Studio API's files, copied byte-exact (19 unique). The React host must fetch `/api/proofs/<id>/asset/<cover_front>` itself.
