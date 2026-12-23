# Web Studio entry-template design language

Every bundled entry template (`presentation`, `review-shell`, `before-after`, `gallery`,
`ux-decision`) carries one shared CSS block, marked `/* studio-base v1 … */ … /* /studio-base */`.
`cli/init_test.go` fails if that block is not byte-identical across templates, so a palette,
type or radius change cannot drift template by template. Change the block in one template and
copy it to the rest.

The block is derived from the house system (`templates/design/vrooli-default/DESIGN.md`): the
templates are the **quality floor** an agent sees first, so they must look like the standard
the work is held to — not like a wireframe.

## Tokens

| Token | Light | Dark | Use |
|---|---|---|---|
| `--bg` | `#f7f8fa` | `#0b1020` | page background |
| `--surface` / `--surface-2` | `#ffffff` / `#f1f3f7` | `#111827` / `#0f172a` | cards, panels |
| `--ink` / `--ink-2` / `--muted` | `#0f172a` / `#475569` / `#64748b` | `#e5e7eb` / `#cbd5e1` / `#94a3b8` | text |
| `--line` / `--line-2` | `#e2e8f0` / `#cbd5e1` | `#1f2937` / `#334155` | borders |
| `--accent` / `--accent-ink` / `--accent-soft` | `#2563eb` / `#ffffff` / `#dbeafe` | `#3b82f6` / `#0b1020` / `#1e3a8a` | primary action |
| `--ok` / `--warn` / `--danger` | `#15803d` / `#b45309` / `#b91c1c` | `#4ade80` / `#fbbf24` / `#f87171` | status |
| `--radius` / `--radius-sm` | `8px` / `6px` | same | corners (house max 0.5rem) |
| `--font` | `Inter, system-ui, …` | same | text |
| `--mono` | `ui-monospace, …` | same | labels, ids |

## Rules

- **Inter; letter-spacing 0.** No negative display tracking, no per-template fonts.
- **Light and dark** come from `prefers-color-scheme`. `review-shell` is a deliberate
  dark-chrome example regardless of scheme.
- **Components:** `.btn` (44px min-height, 8px radius, `.primary`/`[aria-pressed]` accent),
  `.card`, `.chip`, `.kicker`. Reuse them before writing new styles.
- **Focus is visible:** `:focus-visible` is a 2px accent outline.
- **Reduced motion is honoured** (the base block disables animation/transition when requested).
- **Responsive to 320px** with no horizontal scroll; the browser test checks 1440/390/320.

## Adding a template

1. Start from an existing template and keep the `studio-base` block verbatim.
2. Add the file plus a `//go:embed` var and an `entryTemplates` entry in `cli/init.go`; add the
   name to `TestEntryTemplatesCoverTheSet` and to the shared-block list in `cli/init_test.go`.
3. Add a browser check in `ui/scripts/test-entry-templates.py` and a one-line description in
   `cmdTemplates`.
4. Update `docs/managed-folders.md`, `skills/web-studio/SKILL.md` and `README.md`.
