# Brand asset pipeline

Status: built (see the execution evidence under
`~/.vrooli/plan-artifacts/brand-identity-pipeline/evidence/`).

## Purpose

One governed flow from logo concepts to an applied, validated icon set. The
operator (or an agent) explores concepts, picks one, refines it, vectorizes it,
and applies it to a scenario. The scenario declares which icon targets it ships;
brand-manager renders every target from the one vector mark and writes them;
validation proves the declared targets exist, are the right size and format, and
are not placeholders.

The 2026-09-15 Aquila refresh needed thirteen AI concepts, three hand-written
inpainting attempts, an ad-hoc OpenCV tracer and manual discovery of eleven icon
targets because brand-manager could not build and image-tools lacked the
operations. This pipeline replaces that work with five commands (or the Logo
page).

## Roles and ownership

| Capability | Owner | Notes |
|---|---|---|
| Pixel and vector operations: generate, edit, object removal, vectorize, rasterize, icon pack | image-tools | Deterministic ops are pure Go; AI ops go through image-tools' providers. brand-manager calls only its HTTP/Connect API. |
| Brand meaning: candidates, marks, container styles, product lines, target profiles, render composition, apply, validation | brand-manager | |
| `service.json` schema and lifecycle | control plane (`vrooli`) | The `branding` block and component-scoped restart. |
| Desktop packaging | scenario-to-desktop | Consumes declared targets; never overwrites correctly sized assets. |
| Dependency governance | scenario-dependency-analyzer | go.mod replace reconcile and go.sum drift check. |

No scenario reaches into another scenario's storage.

## The logo-refresh flow

```mermaid
sequenceDiagram
  participant O as Operator
  participant A as Agent using brand-manager skill
  participant B as brand-manager API
  participant I as image-tools API
  participant S as Target scenario
  A->>B: candidates explore with brief, concepts and variations
  loop each concept and variation
    B->>I: text_to_image with role image.vector.default and transparent background
    I-->>B: job id, then WaitJob returns after more than 30 s without EOF
    B->>B: store asset and LogoCandidate with prompt, concept, role, model, seed and origin
  end
  O->>B: open Logo page, compare candidates, pick or ask for variations
  O->>B: refine with an instruction or a brush mask
  B->>B: new candidate with parent_id
  O->>B: pick candidate
  B->>I: vectorize if the pick is raster
  B->>B: brand.mark_asset_id is set and exactly one candidate is picked
  A->>B: apply run --elements icons for the target scenario
  B->>S: read .vrooli/service.json branding block
  B->>B: render variant SVGs from mark and container style
  B->>I: rasterize every PNG target and icon_container for ico and icns
  B->>S: write targets, rewrite the index.html marker block, write site.webmanifest
  A->>S: vrooli scenario restart with --component ui
  A->>B: provider validate reports zero declared-icon-target findings
```

## Candidate lifecycle

```mermaid
stateDiagram-v2
  [*] --> proposed: explore, import or refine
  proposed --> picked: pick
  proposed --> rejected: reject
  rejected --> proposed: restore
  picked --> superseded: another candidate is picked
  superseded --> picked: pick again
  superseded --> proposed: restore
  picked --> [*]
```

A refine always creates a **new** proposed candidate whose `parent_id` points at
its source; it never mutates the source. Picking stores the mark on the brand. A
raster pick is vectorized first, and the vectorized SVG becomes a child candidate
that is the one actually picked.

Candidate status changes use the transition owner in `internal/candidates`. The
SQLite owner compares the expected status; picking replaces the current picked
row and promotes the selected row in one transaction. Rejected candidates return
to proposed through Restore before Pick; a superseded candidate may be picked
again directly or restored first. Illegal transitions return failed-precondition;
stale expected-status writes return aborted so the caller can reload.

## Concept, mark and container

Three artifacts, three owners:

| Artifact | What it is | Produced by |
|---|---|---|
| Concept | A finished, rendered icon (tile, glow, line work) the operator judges | explore, with an illustration model |
| Mark | The vector figure traced from the picked concept | pick, through image-tools `vectorize` |
| Container | The tile every target is composed on | data: the brand's `ContainerStyle` |

**Concepts are rendered, not drawn as vectors.** Explore uses the illustration
role `image.generate.default` (falling back to `image.generate.quality`) and a
prompt that describes a finished icon on the container style's tile, accent and
glow. The operator judges the look they will actually get. The SVG-native roles
(`image.vector.default`, `image.generate.logo`) draw flat geometric marks that
read as unfinished next to a rendered concept; `prefer_vector` keeps them for a
deliberately flat direction only (decision 2026-09-15).

**A product line renders as one family.** `style_reference_brand` names a
sibling brand; explore sends that brand's approved raster (the nearest raster
ancestor of its picked candidate, else its mark composed and rasterized) to the
edit role `image.edit.default` with a prompt that keeps the reference's
rendering and changes only the subject.

**Pick turns the concept into data.** A raster pick is vectorized with the
brand's white and accent colours kept and the tile clipped away, so the mark is
only the figure. Render recomposes it on the container, redrawing the glow as
layered strokes. The container therefore stays identical across the line even
though each concept was rendered with its own tile.

### Container style fields

| Field | Meaning |
|---|---|
| shape | `rounded_square` or `square`. |
| corner_ratio | Corner radius as a fraction of the edge. |
| background | Gradient stops (top/bottom) or a solid fill. |
| mark_scale | Mark bounding-box edge as a fraction of the tile edge. |
| maskable_scale | Mark circumscribed-circle radius as a fraction of the tile edge (safe zone). |
| accent_glow | Accent colour plus halo layers (width, opacity). |
| small_mark_threshold_px | Sizes at or below which a small mark is used if the brand has one. |

### constellation-midnight

Seeded from the approved Aquila tile.

| Field | Value |
|---|---|
| shape | rounded_square |
| corner_ratio | 0.21875 (112 of 512) |
| background | linear gradient, top `#15243c`, bottom `#0b1728` |
| mark_scale | 0.86 of the edge (measured from the approved mark) |
| maskable_scale | 0.40 (W3C manifest safe zone) |
| accent_glow | colour `#22d3ee`, three halo layers, stroke widths 2, 5 and 9 px at 512, opacity 0.45, 0.22 and 0.10 |
| small_mark_threshold_px | 32 |

**Glow without SVG filters.** image-tools rasterizes SVG with pure-Go oksvg and
switches to headless Chrome only when an SVG contains `<filter>`, `<mask>`,
`<pattern>` or CSS. Rendered SVGs therefore draw the glow as layered translucent
strokes under each accent-coloured path. Every target rasterizes deterministically
in Go with no Chrome dependency.

## Target profiles

The scenario declares what it ships. brand-manager defines once what each profile
means.

### `web-public-v1`

Files are under `ui/public/public/` and served at `/public/*`. Head links reference them relatively (`public/...`), which resolves to `/public/...` from the host root and stays under the prefix behind a path-prefix proxy; the manifest's `start_url` and `scope` are `../`, the app root relative to the manifest ([PUBLIC_ASSETS.md](../../../../docs/concepts/PUBLIC_ASSETS.md)).

| Target id | File | Format and size | Variant | Wiring |
|---|---|---|---|---|
| logo | logo.svg | SVG, viewBox 512 | rounded | `<link rel="icon" type="image/svg+xml" href="public/logo.svg">` |
| favicon-16 | favicon-16.png | PNG 16×16 | rounded, small mark if present | `<link rel="icon" type="image/png" sizes="16x16" href="public/favicon-16.png">` |
| favicon-32 | favicon-32.png | PNG 32×32 | rounded, small mark if present | `<link rel="icon" type="image/png" sizes="32x32" href="public/favicon-32.png">` |
| favicon-196 | favicon-196.png | PNG 196×196 | rounded | file only |
| icon-192 | icon-192.png | PNG 192×192 | rounded | manifest `purpose: "any"` |
| icon-512 | icon-512.png | PNG 512×512 | rounded | manifest `purpose: "any"` |
| maskable-192 | maskable-icon-192.png | PNG 192×192, opaque | full-bleed, mark inside the safe zone | manifest `purpose: "maskable"` |
| maskable-512 | maskable-icon-512.png | PNG 512×512, opaque | full-bleed, mark inside the safe zone | manifest `purpose: "maskable"` |
| apple-touch | apple-touch-icon.png | PNG 180×180, opaque | full-bleed | `<link rel="apple-touch-icon" sizes="180x180" href="public/apple-touch-icon.png">` |
| og-image | og-image.png | PNG 1200×630, opaque | social card: background, mark centred at 0.8 of height | `og:image` and `twitter:image` content `/public/og-image.png` |
| manifest | site.webmanifest | JSON | — | `<link rel="manifest" href="public/site.webmanifest" crossorigin="use-credentials">`; icon srcs relative (`icon-192.png`) |

### `store-v1`

Declare this optional profile to stage PNG artwork under `platforms/store/assets` from the same selected mark. Each icon apply regenerates the App Store square (1024), Google Play square (512), Android mask preview (512), Windows tile (300), Chrome icon (128) and Google Play feature graphic (1024 × 500). The mask preview is a single image. Android foreground and background resources still belong to the app package. The feature graphic uses its own aspect ratio. Review artwork before submission. Applying the profile never contacts a shop.

### `electron-v1`

Files are under `platforms/electron/assets/`, and the profile applies only when
that directory exists.

| Target id | File | Format and size | Variant |
|---|---|---|---|
| icon | icon.png | PNG 512×512 | rounded |
| icon-N | icon-16x16.png, icon-32x32.png, icon-48x48.png, icon-128x128.png, icon-256x256.png, icon-512x512.png, icon-1024x1024.png | PNG at each exact size | rounded; small mark at 32 px and below if present |
| ico | icon.ico | ICO with PNG entries 16, 24, 32, 48, 64, 128, 256 | rounded |
| icns | icon.icns | ICNS with PNG entries ic11 (32), ic12 (64), ic07 (128), ic08 (256), ic09 (512), ic10 (1024), ic13 (256), ic14 (512) | rounded |

## `index.html` marker block

`index.html` wiring is written between marker comments, and only that block is
replaced:

```html
<!-- brand-manager:icons:start profile=web-public-v1 brand=aquila version=3 -->
<link rel="icon" type="image/svg+xml" href="public/logo.svg" />
<link rel="icon" type="image/png" sizes="32x32" href="public/favicon-32.png" />
<link rel="icon" type="image/png" sizes="16x16" href="public/favicon-16.png" />
<link rel="apple-touch-icon" sizes="180x180" href="public/apple-touch-icon.png" />
<link rel="manifest" href="public/site.webmanifest" crossorigin="use-credentials" />
<!-- brand-manager:icons:end -->
```

The first apply against a file with no markers replaces the existing icon,
apple-touch and manifest `<link>` tags in `<head>` with the marked block. Every
later apply rewrites the block in place. `og:image` and `twitter:image` `<meta>`
tags are updated in place.

## Branding declaration

```json
// scenarios/web-console/.vrooli/service.json (excerpt)
"branding": {
  "brand": "aquila",
  "targets": ["web-public-v1", "electron-v1"]
}
```

## Validation rules

The branding validation provider resolves the declared profiles and checks each
target. Severities are WARNING except where noted; only `has-display-name`
(ERROR) gates the branding phase.

| Rule | Checks |
|---|---|
| `declared-icon-targets` | Existence, format (PNG signature, ICO header, ICNS magic, SVG root), exact dimensions, opacity for opaque variants, maskable safe-zone containment, known placeholder hashes, marker-block presence/uniqueness, relative manifest srcs. |
| extended dimension checks | `<link rel="icon" sizes>`, apple-touch at 180, og:image at 1200×630. |

## Current versus target

| Area | Status | Notes |
|---|---|---|
| Candidates | built | `candidates` domain: explore, import, refine with lineage, pick, reject, restore; one picked per brand enforced by a partial unique index. |
| Concept, mark and container | built | Explore renders finished concepts with the illustration roles, in parallel, optionally conditioned on a sibling brand's approved mark (`style_reference_brand`); pick vectorizes; `styles` domain holds `ContainerStyle` and `ProductLine` records, seeded with `constellation-midnight` and the Star line. |
| Vector source of truth | built | A raster pick is vectorized through image-tools; render composes the SVG and every raster derives from it. |
| Target profiles | built | `internal/profiles` defines `web-public-v1`, `electron-v1` and `store-v1`; declared in `service.json` `branding.targets`. |
| Apply | built | `/public/*` layout, marked `index.html` block, relative-src `site.webmanifest`, og/twitter meta, electron PNGs + ICO/ICNS; the old root-layout writer and `derive-icons` are deleted. |
| Vectorize / rasterize / icon pack | built | image-tools deterministic ops with golden and Aquila-parity tests. |
| Object removal | built | builtin `mask_fill` always available; iopaint remains the quality path (manual provisioning). |
| Validation | built | `declared-icon-targets` checks existence, format, exact dimensions, opacity, maskable safe-zone containment, placeholder hashes, the marker block and relative manifest srcs; dimension checks cover `<link sizes>`, apple-touch and og:image. Detection only — the fixer set is filesystem-deterministic, so remediation is `apply run --elements icons`. |
| Component-scoped restart | pending | `vrooli scenario restart --component` is not yet implemented; publish currently uses a full restart. |

## Reconcile a declared brand

From the repository root, inspect the scenario's declared slug, matching record and current assignment.

```sh
brand-manager reconcile scenarios/web-console
brand-manager reconcile scenarios/nutrition-planner
```

Both commands preview the plan and make no writes. The JSON report lists the scenario, declared slug, matched brand ID, previous brand ID and any proposed changes. Inspect the existing records and back up the target store before a separately authorized repair. Use the target instance's normal identity. Add `--apply` to make the proposed changes. A different existing assignment requires `--apply --from <previous-brand-id>`. This leaves the old brand, its marks and its history intact. The operation cannot merge or delete brands. Two matches for the same slug stop the operation.

A missing brand or mark needs a reviewed `.vrooli/brand-seed.json` alongside the scenario's declaration. Nooch's seed identifies its existing sprout and bowl SVG by SHA-256 and specifies which tile to remove before composing the mark at other sizes. A changed source stops import. Brand Manager creates the matching container style, imports the mark and pins the assignment. A retry after an interrupted import reuses the matching style and brand. Updating an existing mark is a separate, explicit candidate selection.

Reconciliation uses the existing style, brand, asset and assignment operations. Each has its own commit. Run the preview again after an interruption. A repair changes the selected Brand Manager instance only. It does not write app files, apply a store profile, migrate storage or publish a listing.
