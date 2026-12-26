# Experience Design

The UI decision for Book Studio: what people will compare it to, which surface
matters most, how that surface lays out at each width, and what the design is
accountable for. It is the prose companion to the machine-readable contract in
`experience/`; where the two disagree, `experience/` wins because a validator
reads it. Tokens, colour roles and type are in [`DESIGN.md`](../../DESIGN.md);
the code map is in [`UI-ARCHITECTURE.md`](UI-ARCHITECTURE.md).

## The Comparison

A printer's proofing desk: neutral surfaces like a viewing booth, so nothing on
screen tints how a cover or a spread looks. It is not an operations console, a
marketing page or a dashboard (`DESIGN.md`, Intent). That sets the bar for
density (quiet, one object at a time), motion (functional, with a complete
non-animated version) and vocabulary (concept, version, proof, feedback,
book).

## The Primary Surface

The concept view, opened from Concepts (`/concepts/:key`) or from Review
(`/review/:key`). It shows one book concept: cover directions with a
one-press preferred cover and the whole book in a page-by-page reader, with a
review panel that switches between Feedback (the thread for this version and
a text box that also takes a verdict, ratings, marks on the page and files)
and Inputs (what went into the version).

- Desktop: a sidebar holding the brand, the section tabs and the section's
  list, beside the concept view. With nothing chosen, the surface shows every
  cover.
- Phone: one pane at a time. A section opens on its list, choosing an item
  opens it full screen with a way back, and the section tabs become a bottom
  tab bar.
- The review panel sits beside the book from 70rem up. Below that it is a
  sheet raised from a bar docked under the book, which also turns marking on
  and off.
- States: loading (skeletons), empty, request error with retry, saving (a
  pressed control shows a pending state), marking (the page takes marks
  instead of turning), a message that could not be sent (the draft stays), and
  the review states awaiting, attention and reviewed. Each page's states are
  declared in `experience/pages/`.

## Shell Configuration

Book Studio does not use the library's `AppShell`; the reason is recorded in
[`component-library-gaps.md`](../reference/component-library-gaps.md).

| Setting | Value | Why |
|---|---|---|
| Kit | `book-studio-proof-desk` | Neutral ground, ink, blue pencil and stamp red; Literata for book text and Archivo for the interface. |
| Frame | `StudioShell` + `StudioFrame` | The sidebar holds the active section's own list, and a phone needs list and detail as separate screens. |
| Navigation | library `Tabs` (sidebar) and `BottomNav` (phone) | One section list, `ui/src/layout/sections.tsx`, feeds both. |

## What The Design Is Accountable For

1. The operator can tell which concepts are waiting for them, and why, before opening any of them.
2. Browsing a book and reviewing it are the same act: feedback can be given on any version, from the concept view, at any time, and it is as easy as typing in a text box. Pointing at a spot on a page takes one gesture and attaches itself.
3. Covers and spreads are the only pictures and the only strong colour, and the operator's own marks (pencil for words, stamp for decisions) are never confused with system status.

## Information Architecture

| Surface | Route | The question it answers |
|---|---|---|
| Home | `/` | Where is the work? Redirects to Review when anything is waiting, otherwise Concepts. |
| Concepts | `/concepts`, `/concepts/:key` | Which books are in proof, and what does this one look like? |
| Review | `/review`, `/review/:key` | What is waiting for me, most urgent first? |
| Quality ledger | `/review/ledger` | Which feedback already flagged related books, and which shared causes remain? |
| Bookshelf | `/bookshelf`, `/bookshelf/:key` | Which books are finished, where are they published, and what have they sold? |
| Revisions | `/revisions` | Which page needs which change on this exact edition? |
| Settings | `/settings` | What changes behaviour for everything? |

## Cross-References

- `DESIGN.md` — the binding design contract
- `experience/README.md` — the typed contract
- `docs/concepts/UI-ARCHITECTURE.md` — where the code lives
- `path:templates/scenarios/react-vite/docs/guides/choosing-ui.md` — the reasoning behind each section
