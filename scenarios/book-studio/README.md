# Book Studio

Build and review exact book editions with data-driven book types, covers, print profiles, composition checks, anchored notes, and reproducible proofs. Retained books live in the project edition store (`~/.vrooli/data/vrooli/book-studio/editions`), indexed by `catalog.json`; shared type guidance lives in `packages/book-interiors`.

This scenario was generated from the `python-uv-react-vite` template and packages
the standard full-stack Vrooli scenario shape:

- Go API with a Python edition repository worker (`api/`)
- React + TypeScript + Vite UI (`ui/`)
- CLI wrapper (`cli/`)
- Lifecycle + health wiring (`.vrooli/service.json`)
- Requirements registry, generated L0 experience contract, and progress log
  (`requirements/`, `experience/`, `docs/internal/PROGRESS.md`)

> **Start here:** open [`docs/START-HERE.md`](docs/START-HERE.md). It
> owns the first-session initialization protocol — charter, requirements,
> domain map, design language, placeholder replacement, and first real
> vertical slice. Run `make orient` for a machine-readable gate status.


## Book types, templates, and library

Book Studio reads type templates and critic checks from `packages/book-interiors`, the shared repository data package. Add or edit a template there and run its generator; Book Studio presets, skill references, and checks consume the same data.

```bash
node packages/book-interiors/bin/rules.mjs templates list
node packages/book-interiors/bin/rules.mjs checks list --applies picture-book --severity blocker
node packages/book-interiors/bin/rules.mjs references generate --out scenarios/book-studio/skills/book-studio-book-design/references
cd scenarios/book-studio
PYTHONPATH=api/src/book_studio/engine python3 -m template_book api/src/book_studio/engine/source/template-picture-book-sample.json --html /tmp/sample.html
PYTHONPATH=api/src python3 -m book_studio.library --store-dir ~/.vrooli/data/vrooli/book-studio/editions catalog --output docs/library/catalog.json
```

See [`docs/guides/book-type-system.md`](docs/guides/book-type-system.md) for the ownership table, add-a-type workflow, calibration pairs, and library import commands. See [`docs/library/CATALOG.md`](docs/library/CATALOG.md) for the current book/rating inventory.

## Local edition review

From the scenario directory, use the same private store for import and review.
The importer returns the edition ID. A fixed-layout note takes a page number.
An editable note also takes the block ID from the retained page map.

```bash
PYTHONPATH=api/src python3 -m book_studio.editions "$MANIFEST" --sha256 "$MANIFEST_SHA256" --store-dir "$STORE"
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" editions
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" add "$EDITION_ID" --page 22 --text "Review this page."
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" list "$EDITION_ID"
PYTHONPATH=api/src python3 -m book_studio.review --store-dir "$STORE" download "$EDITION_ID" pdf "$OUTPUT_PDF"
```

Use `epub` for the digital edition. Downloads verify the exact edition bytes and
require a new output path.

For a running scenario, use the authenticated CLI to list editions and download
a proof to a new path. The CLI uses the configured scenario API identity.

```bash
book-studio editions list --json
book-studio editions anchors "$EDITION_ID"
book-studio editions add-note "$EDITION_ID" --page "$PAGE" --block "$BLOCK_ID" --text-file "$NOTE_FILE"
book-studio editions notes "$EDITION_ID" --json
book-studio editions build "$EDITION_ID" "$NOTE_ID" --version "$VERSION" --text-file "$REPLACEMENT" --json
book-studio editions download "$EDITION_ID" pdf "$OUTPUT_PDF" --json
book-studio editions changes "$CANDIDATE_ID"
book-studio editions promote "$CANDIDATE_ID" --base "$EDITION_ID" --json
```

Omit `--block` for a whole-page note on a fixed-layout edition.
The build command needs the renderer configured on the scenario API. It returns
a candidate edition ID for review and preserves the current selection. After
review, promotion requires the exact candidate and current base IDs.
For a publisher review edition, use `publisher-epub` to download the separately
validated publisher file.
A successful download reports the byte count and SHA-256. The file is published
only after the complete response arrives.

The publisher ZIP can be checked offline against its edition ID and member
hashes. An edition with a matched cover or learner sample includes the PDF and
its binding receipt. The verifier checks that each receipt identifies both the
packaged print interior and its companion PDF. Add the download receipt's
SHA-256 to check the entire archive against that receipt.

```bash
book-studio editions download "$PUBLISHER_EDITION_ID" publisher-packet "$PACKET" --json
book-studio editions verify-packet "$PUBLISHER_EDITION_ID" "$PACKET" --sha256 "$ZIP_SHA256"
```

For a facilitator handout, use **Download reader sample** in the review workspace
or download just the PDF through the CLI. Book Studio checks the sample receipt
against both the retained print interior and the sample before serving it.

```bash
book-studio editions download "$PUBLISHER_EDITION_ID" reader-sample reader-sample.pdf --json
```

## What's In This Scenario

- The review home selects editions, opens or downloads verified proofs, and
  saves notes through the private API. The local edition and review commands
  exercise the same repository directly. The remaining example routes are
  scaffold views.
- Lifecycle metadata, Makefile entrypoints, health checks, endpoint
  metadata, testing config, and CLI install wiring.
- Domain-first API shape with per-domain service, repository, schema,
  handler module, mocks, and tests.
- SQLite by default. Add external resources to `.vrooli/service.json`
  only when this scenario actually needs them.
- UI/CLI guardrails for i18n, accessibility, API base resolution,
  declarative command args, generated Connect clients, and report-shaped
  output.
- Baseline PWA/native-readiness metadata: web app manifest,
  standalone-mode mobile tags, proxy-safe relative install asset URLs,
  a minimal app-shell service worker, safe-area CSS tokens, and generic
  placeholder icons ready for scenario-specific replacement.
- The application shell, page headers, settings rows, empty states, cards,
  buttons, badges and async regions come from `react-component-library` as
  linked package imports. `ui/src/layout/` holds only this scenario's
  navigation data, mark, and three shell settings; nothing in the tree
  redraws chrome.
- Root-level `DESIGN.md` plus generated UI token assets from the
  selected design kit.
- Generated `experience/` L0 specs for the starter routes. These are UX
  intent placeholders, not finished claims; grow them as routes become real.
- A documentation contract in `docs/manifest.json`, with stubs for
  domains, flows, data, integrations, monetization, deployment,
  runbooks, observability, security, performance, and durable
  decisions.

## Placeholders vs. Durable Scaffolding

The generated scaffold is intentionally not the product. When you build
the real UX, treat these as **placeholders** to replace:

- The `notes` domain (proto, API, CLI, UI feature) — a worked vertical
  slice meant to be copied once and then deleted.
- Starter page content such as the dashboard metric placeholders.
- The bare-minimum settings surface once your scenario needs more than
  theme and locale.

Treat these as **durable seams** to preserve, even as you rewrite the
visual layout:

- i18n wiring (`SUPPORTED_LOCALES`, `useTranslation`, `setLocale`).
- Accessibility primitives (`role`, `aria-*`, `data-testid` selectors).
- Design tokens (`bg-app-background`, `rounded-panel`, etc.).
- Library components linked through `react-component-library adoptions link`;
  inspect `react-component-library components list` and run `adoptions preflight`
  before hand-rolling anything generic.
- The shell as a library import, configured in `ui/src/layout/AppShell.tsx`
  and never redrawn locally; Settings owns every preference.
- The feature-folder pattern under `ui/src/features/<name>/`.
- The proto → API → CLI → UI vertical-slice shape.

## Optional externally gated UI

The generated API already uses the passive shared authentication seam. To
adopt Cloudflare Access, declare an `authentication` profile in the generated
`.vrooli/service.json` and bind the non-secret application identifiers at
runtime:

```json
{
  "authentication": {
    "profile": "cloudflare_access",
    "team_domain": "${VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN}",
    "audience": "${VROOLI_CLOUDFLARE_ACCESS_AUDIENCE}",
    "policy_mode": "operator_managed",
    "owner": "tunnel-manager"
  }
}
```

The lifecycle derives `VROOLI_AUTH_PROVIDERS=cloudflare_access` and asks
tunnel-manager to resolve the team-domain and application-audience values from
the scenario's managed route. Do not copy an audience tag into each scenario;
the route and Access application are the centralized source of truth. The API
verifies the origin assertion; it never parses a browser cookie or stores a
token. A custom server must install
`authn.Middleware` explicitly because only the standard `server.Run` handler
path is wrapped automatically. The `/public` asset exception is owned by
tunnel-manager and is not an authentication mechanism.

**Connect-RPC is the default transport.** Every domain endpoint goes
through a proto service and generated Connect handlers/clients. If
you find yourself writing `Path: "/api/v1/..."` as a literal string in
an `EndpointDescriptor`, stop — use a proto service method instead.
Codegen rejects literal Paths that lack an explicit `RESTException`
tag; the four allowed REST reasons (multipart upload, webhook
receiver, third-party shape, ops probe) are enumerated in
`api/internal/module/module.go`. The notes attachments endpoint is
the worked REST example.

[`docs/START-HERE.md`](docs/START-HERE.md) describes the replacement
workflow in full.

## Running The Scenario

```bash
# Build API + UI, install pnpm deps, install scenario CLI
make setup   # wraps `vrooli scenario setup`

# Start API + UI in the background
make start   # wraps `vrooli scenario start`
```

See [`docs/QUICKSTART.md`](docs/QUICKSTART.md) for the full clone-to-running flow.

Run tests with `make test` (which runs `vrooli scenario test`) or invoke
`test-genie execute book-studio --preset comprehensive` directly for
finer-grained presets.

## Documentation Map

| Need | Start Here |
|---|---|
| Initialize after generation | [`docs/START-HERE.md`](docs/START-HERE.md) |
| Establish UI design language | `DESIGN.md` at this scenario's root |
| Decide, configure and adopt the UI | [`docs/guides/choosing-ui.md`](docs/guides/choosing-ui.md), [`docs/concepts/EXPERIENCE.md`](docs/concepts/EXPERIENCE.md) |
| Author UX intent | [`experience/README.md`](experience/README.md) |
| Run the scenario | [`docs/QUICKSTART.md`](docs/QUICKSTART.md) |
| Understand the architecture | [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) |
| Map product domains | [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) |
| Track workflows, data, and integrations | [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md), [`docs/concepts/DATA.md`](docs/concepts/DATA.md), [`docs/concepts/INTEGRATIONS.md`](docs/concepts/INTEGRATIONS.md) |
| Capture monetization and launch strategy | [`docs/business/MONETIZATION.md`](docs/business/MONETIZATION.md), [`docs/business/GO-TO-MARKET.md`](docs/business/GO-TO-MARKET.md) |
| Prepare deployment and operations | [`docs/operations/DEPLOYMENT.md`](docs/operations/DEPLOYMENT.md), [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md), [`docs/operations/OBSERVABILITY.md`](docs/operations/OBSERVABILITY.md) |
| Write tests | [`docs/internal/TESTING.md`](docs/internal/TESTING.md) |
| Add or update seams/fakes | [`docs/internal/SEAMS.md`](docs/internal/SEAMS.md) |
| Configure env vars, ports, CLI config | [`docs/reference/configuration.md`](docs/reference/configuration.md) |
| Add API endpoints | [`docs/reference/api-endpoints.md`](docs/reference/api-endpoints.md) |
| Add CLI commands | [`docs/reference/cli-commands.md`](docs/reference/cli-commands.md) |
| Implement CLI domains | [CLI Core's domain authoring guide](/packages/cli-core/README.md#scenario-cli-domains) |

## Working Rules

1. **Read [`docs/START-HERE.md`](docs/START-HERE.md) first.** It owns the first implementation workflow.
2. **Run `make orient`** as a progress check — it reports initialization gates from `.vrooli/orientation.json`.
3. **Update `PRD.md` and `requirements/`** before feature work. Operational targets drive code + tests.
4. **Read root `DESIGN.md` before UI work.** Tokens, motion, and status semantics are binding; specific component lists in the design are illustrative — implement everything your scenario actually needs.
5. **Keep `experience/` aligned with routes.** Start at L0, then add priorities, claims, bindings, states, and journeys before flipping pages active.
6. **Update `docs/concepts/DOMAINS.md`** before adding product code.
7. **Keep `docs/manifest.json` accurate.** Durable docs should be registered there with a truthful maturity value.
8. **Append progress entries** to `docs/internal/PROGRESS.md` whenever you land work.
9. **Add resources** to `.vrooli/service.json` only when needed; this scenario ships with no resource dependencies (SQLite is in-process).
10. **Keep boundaries**: only edit within this scenario's directory.

## pnpm Everywhere

This scenario assumes pnpm. If you run another package manager, convert
lockfiles yourself before committing. Scripts use `pnpm` directly (no
`npm` fallbacks) to reduce drift.

## Need Inspiration?

Read `docs/guides/choosing-ui.md` before opening `ui/`. Then open
`scenarios/browser-automation-studio/` to see the same template shape taken to
completion on the API and CLI side; its UI predates the library shell.
