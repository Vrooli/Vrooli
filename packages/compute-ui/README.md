# `@vrooli/compute-ui`

The screens Compute Manager and System Monitor share: computers, tasks, renting,
ending, receipts and connecting a computer. Each app keeps its own pages, colours
and font. This package draws the parts both need, so they say and do the same thing.

## Adopt

```sh
scenario-dependency-analyzer deps install npm/@vrooli/compute-ui \
  --scenario <consumer> --surface ui \
  --version 'file:../../../packages/compute-ui' --apply --json
```

```tsx
import { ComputeProvider, createComputeClients } from '@vrooli/compute-ui';
import '@vrooli/compute-ui/styles.css';

const clients = createComputeClients({ compute, tasks, pairing });

<ComputeProvider clients={clients} locale="en-GB" go={(place, { replace }) => navigate(pathOf(place), { replace })}>
  <App />
</ComputeProvider>;
```

- **Transports** are the app's own. A browser calls only its own app, so all three
  are usually the same one, and the app's API passes the other two on.
- **`go`** opens a page of the app. Panels open on their own, over any page:
  `useCompute().open({ kind: 'plan' })`.
- **`appPanel`** draws the panels only that app has, in the same frame.
- **`locale`** may be anything a browser says. `localeFor('en')` picks the person's own regional form.
- **`queryClient`** is optional. Pass the app's own to share its cache.
- **`door`** is optional too. It is the owner's sign-in at `/api/v1/auth/` of the page's own
  address. Pass `createDoor(base)` when the app's API lives elsewhere.

## What it holds

| Part | Exports |
|---|---|
| Computers | `ComputerCard`, `ComputerRow`, `EndedRow`, `ReadingTile`, `EndControl` |
| Tasks | `TaskRow`, `DayTrack`, `DayTicks` |
| Renting | `OfferList`, `KindChips`, `NeedSteppers`, `doorFor` |
| What needs the person | `AttentionStrip`, `ActivityBell`, `useAttention`; `ComputerProblems` for the top of one computer's page |
| Panels | `activity`, `plan`, `task`, `end`, `receipt`, `rescue`, `stuck`, `peek`, `connect`, `sign-in` |
| Questions | `useComputers`, `useOffers`, `usePlaces`, `useReview` and the rest of `queries.ts` |
| Changes | `useAgreement`, `SendingNote`, `LookAgain` |
| One key for each press | `newKey` from `@vrooli/compute-ui/press`, without the panels. It also works over plain http |
| Words and figures | `wordsFor`, `createFormat` |
| Building blocks | `Panel`, `Button`, `Switch`, `Segments`, `Note` and the rest of `primitives.tsx` |

`src/legacy` holds the older machine drawer. It goes when System Monitor stops drawing it.

## Rules it keeps

- **Review, then apply.** A change is reviewed by the server first, and the person sees
  the price and what it touches. Each press takes one key, written to session storage
  before anything is sent and kept until the answer is known, also after a reload. A
  lost answer is looked up. It is never sent as a new request.
- **Looking never asks who it is.** A change does, when it spends money or settles something
  only the owner may. A sign-in that ran out is renewed and the same request is sent once
  more with the same key. Otherwise the sign-in opens over what the person was doing, and
  they come back to it, one press from agreeing.
- **The sign-in says what it is for.** `open({ kind: 'sign-in', reason })` takes `see`, `change`
  or `spend`, and speaks of money when it is left out. A page only the owner may read asks
  with `see`. `openOver` lays it over an open panel, which stays as it was. By itself it says that
  the person is not on this computer. An app that asks on its own computer too makes its
  door with `createDoor(base, { everywhere: true })`, and then it says what it protects.
- **What can't be done has no button.** A review with `GATE_CANNOT` says why, in the person's
  language when `words` knows the reason's code and in the server's words when it doesn't, and only
  offers to look again. When just the copy of the files can't be made, the end panel
  says so and offers the end without it.
- **A price that moved is shown, never taken.** `Aborted` means nothing was done: the new
  review replaces the old one with what changed, and waits for another press.
- **One review, one press.** A used or refused review is never replaced in the background, so a
  second tab can't rent a second computer. The person asks to look again, sees what became of
  the price, and presses again.
- **Undo** shows only while the server still holds the operation.
- **Nothing old looks new.** A reading that isn't fresh isn't shown. An unknown value says
  so and is never zero.
- **Figures are written in one place**, `format.ts`, in the person's language and time zone,
  with the day whenever it isn't today.
- **Provider names come from the contracts.** None is written here.

## Look

Every colour, radius and font is a `--vc-*` variable at the top of `styles.css`, for light
and dark. Set them on `:root` in the app, after importing the stylesheet. Classes start
with `vc-`.

## Languages

`src/words/en.ts` holds every word. `ja.ts` and `ar.ts` have the same shape, so a missing
line fails the type check.

## Fixtures

`@vrooli/compute-ui/fixtures` answers every service in the browser from an invented world,
with a named scene for each state in the approved design. Import it only in tests and in
code a production build leaves out.

```ts
const { clients, clock, timeZone, panels, path } = await createFixture('scene-sold-out');
```

## Work on it

```sh
pnpm test
pnpm typecheck
pnpm build
```

The built files are linked into every consumer, so a build changes them all at once.
