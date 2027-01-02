# PP9 unknown Portfolio event kind compatibility

Recorded: 2026-12-11

Planner now accepts arbitrary Portfolio schedule event-kind strings. Known kinds
keep their existing label classes; an unrecognized kind uses the fixed
`is-unclassified` class and a localized note that names the raw kind and says
owner mapping is unresolved. The event, channel, source ID, and other supplied
facts remain visible. English, Japanese, and Arabic catalogues were updated
through the normal generated-string workflow.

The focused schedule component suite passes 9 tests:
`pnpm exec vitest run src/features/portfolio/PortfolioSchedule.test.tsx`.
`pnpm type-check`, `pnpm strings:check`, and targeted ESLint for the component
and test pass. The component's surface-state fallback also dropped two
redundant truthiness checks so the changed file passes
`@typescript-eslint/no-unnecessary-condition`.

This is consumer-side compatibility only. It adds no Portfolio source-owner
mapping or deployment event, changes no source owner or schedule schema, and
does not resolve owner mapping or close `pp9-producer`.
