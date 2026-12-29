# @vrooli/house-world

A house drawn from plain data. Apps are rooms, shared engines stand in the cellar, other computers are
islands on the street. The package knows no app, keeps no global state and makes no request. Names you
pass in are only ever drawn as text.

```ts
import { createWorld } from '@vrooli/house-world';
import { HouseWorld, Thumb } from '@vrooli/house-world/react';   // React is an optional peer

const world = createWorld(canvas, { onPick: (p) => open(p), onPlan: (plan) => keep(plan), panel: { left: 460, bottom: 0 } });
world.setHouse(spec);                 // HouseSpec
world.look({ at: 'room', id });       // View
```

The canvas's parent must be positioned (`position: relative`): names, and the flat drawing, are laid over
the canvas. `HouseWorld` does this for you; give it a size. The full API is in `src/types.ts`.

## Data

- `houses`, `places`: eight each, with a name, a line about it and `free`. `kinds` (24) and `jobs` (7).
- `planRooms(rooms, size?)`: pure. A room with a free kept `column`/`floor` stays; new ones take the first
  free place, bottom up; a full house grows a floor or a wing. Pass the last `onPlan` result back as
  `rooms[].column/floor` and `size`. `MANY` (24) is where a house is better read from close up.

## Views

| view | shows |
|---|---|
| `front` (`blueprint`) | the whole house |
| `room` (`id`) | one room |
| `near` (`id?`) | a stretch of a big house, every room named |
| `cellar` (`part?`, `cut?`, `whole?`) | the engines, with a part id or a job id, its pipes (amber `needs`, green the rest, grey when off or `cut`). With `whole`, the whole house with the cellar lit and no names |
| `street` (`id?`) | this computer and the other islands, every house the size of a new one however many apps it holds |
| `rise` (`progress` 0 to 1) | the house building itself |

## Picks

`room`, `part`, `island`, `home` (your own house on the street), `balloon`. In the cellar a bay holding
several engines picks its job id; the keys and the toolbox pick `KEYS` and `TOOLS`. `onHover` reports the
same things, or `null`. Nothing inside a `closed` house can be picked.

## Beyond the basics

- `HouseSpec`: `name` (over your house on the street), `preview` (a room not here yet), `closed`, `balloon`,
  `stars`, `annex`, `notes` (small labels over the hall, your own room and the machine house, from the
  front only; plain text, hidden from screen readers). `PartSpec.needs`.
- `highlight(ids, { dimOthers })`, `setPanel`, `setReducedMotion`, `picture(w, h)` (a still),
  `send(roomId, islandId)`, `travel(islandId)` then `setHouse` with that computer's house,
  `celebrate()`.
- Options: `flat` (never draw in three dimensions), `labels.keys` / `labels.tools`.
- `iconUrl` is read only when it is `data:`, `blob:` or same-origin. Otherwise the room wears a crest made
  from its id.
- `thumbnail()` returns an image data URL. The 3D renderer captures PNG room and house previews.
  The flat renderer returns SVG and `flatThumbnail` works without a world. The last `THUMB_LIMIT`
  (200) are remembered. The public interface also accepts `ImageBitmap` from compatible renderers.

## Falling back

Without accelerated WebGL 2 the flat drawing shows the same places with the same things to press. It also
takes over while a lost context is away. Set `allowSoftware3D` only for offline capture, since those frames
can block the page for seconds. A slow graphics chip gets a softer picture. Reduced motion gets stills.
Drawing stops while the page is hidden or the canvas is off screen. On a phone a
vertical swipe still scrolls the page; sideways drag turns the house and two fingers zoom.

The canvas is never opaque to the page: before the first picture, and whenever one is late or lost on its
way to the screen, what lies behind shows. Give the element behind it the colour of the sky.

## Working on it

`pnpm build`, `pnpm test`, `pnpm typecheck`. `tests/picture.test.ts` looks at real pictures from a
Chromium, with its software renderer and with the graphics card (skipped where there is no Chromium); `pnpm test:picture` looks at every
house in every place, day and night. `demo/index.html` is for development only: serve this folder
over HTTP after a build and open `/demo/`.

Modules: `art/` shapes (houses, places, rooms, machines), `gl/` the renderer, `solid/` the live 3D picture
and small pictures, `flat/` the SVG one, `scene/` what stands where, shared by both.
