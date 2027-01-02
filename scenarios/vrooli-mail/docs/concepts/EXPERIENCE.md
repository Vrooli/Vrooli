# Experience Design


Record the UI decision for Vrooli Mail: what people will compare
it to, which surface matters most, how that surface lays out at each width,
and what the design is accountable for. It is the prose companion to the
machine-readable contract in `experience/`; where the two disagree,
`experience/` wins because a validator reads it.

The "Design decision" orientation gate (step id `design-language`) reads this file. It passes when the
placeholders below are gone and `ui/src/pages/DashboardPage.tsx` no longer
carries the `PLACEHOLDER:home-surface` marker. See
`path:templates/scenarios/react-vite/docs/guides/choosing-ui.md` for how to answer each section.

## The Comparison

[EXPERIENCE-TODO: Name the product people will compare this one to, and say
what that sets the bar for: density, motion, vocabulary, tone.]

## The Primary Surface

[EXPERIENCE-TODO: Name the one surface people open first and stay on. Describe
it at phone width and at desktop width. List its states: loading, empty,
partial, error, and any product-specific state.]

## Shell Configuration

| Setting | Value | Why |
|---|---|---|
| Kit | `vrooli-default` | [EXPERIENCE-TODO: keep or name the kit, and say why it fits] |
| `density` | `sidebar` | [EXPERIENCE-TODO] |
| `mobileNav` | `tabs` | [EXPERIENCE-TODO] |
| `mainMode` | `scroll` | [EXPERIENCE-TODO] |

## What The Design Is Accountable For

Three things, in order, that the UI must make true.

1. [EXPERIENCE-TODO]
2. [EXPERIENCE-TODO]
3. [EXPERIENCE-TODO]

## Information Architecture

| Surface | Route | The question it answers |
|---|---|---|
| Home | `/` | [EXPERIENCE-TODO] |
| Settings | `/settings` | What changes behaviour for everything? |

## Cross-References

- `path:templates/scenarios/react-vite/docs/START-HERE.md` — Gate 5
- `path:templates/scenarios/react-vite/docs/guides/choosing-ui.md` — the reasoning behind each section
- `path:templates/scenarios/react-vite/experience/README.md` — the typed contract
- `path:templates/design/vrooli-default/DESIGN.md` — the token contract installed by the default design kit

## Draft mailbox study (2026-12-05)

The existing v1.1 atlas describes a calm editorial workspace: warm paper, evergreen navigation, precise lists, and the original message kept in view. The owner endorsed the overall visual direction; the v1.1.1 dossier does not claim final ratification of the revised implementation. A local interpretation is in `../mockups/mailbox-desktop-mobile.html`, with a rendered capture beside it. This study uses fictional messages and is based on the atlas's extracted text; the streamed source PDF could not be materialized locally, so visual fidelity to the original specimens has not been verified.

The inbox is a list/detail surface: desktop keeps account navigation, message list, and source reading pane together; mobile shows the list first and opens the message as a separate full-page route while preserving the account context. The draft includes partial-account and unknown-coverage language. It does not yet cover all primary routes, themes, loading/error states, or actual product behavior, so this study does not establish whole-product acceptance. Treat the atlas as a reference and continue by implementing and operating the journeys that remain unproven; reversible improvements do not wait for mockup ratification.
