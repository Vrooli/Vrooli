---
name: "graphics-studio"
description: "Generate hero background and ambient imagery for a landing page or promotional surface that matches the design system: pick a style and surface size, compose a plan, render candidates, select one, check text legibility and release it."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  status: "active"
  modes: ["tools"]
  tags: ["graphics-studio", "hero-image", "background", "backdrop", "landing-page", "ambient", "imagery", "render", "design-system"]
  requires:
    scenarios: ["graphics-studio"]
    commands: ["graphics-studio surfaces list"]
  origin:
    kind: "authored"
---

## graphics-studio

Seeded scaffolds are deterministic; model renders return candidates you select.

| You want | Command |
|---|---|
| Surfaces and styles | `graphics-studio surfaces list`, `graphics-studio catalog list` |
| Seeded presets | `graphics-studio scaffold list`, `graphics-studio scaffold render` |
| Plan, then render | `graphics-studio compose plan`, `graphics-studio render submit`, `graphics-studio render candidates` |
| Choose and release | `graphics-studio render select`, `graphics-studio release create` |
| Put a screenshot in a device frame | `graphics-studio compose device-frame` |
| Is text readable on it | `graphics-studio legibility measure` |
| Compose/remix a poster | `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library compose ...` / `remix <version-id>` |
| Find/export posters and showcase sheets | `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library list|show|export|showcase ...` |

## Poster library

Poster works, exact versions, source art, showcase sheets and lineage live in Graphics Studio's declared `poster_library` storage (`~/.vrooli/data/vrooli/graphics-studio/posters/`) and are served by the Graphics Studio API/UI (`/posters`, `/api/v1/posters`). Archetypes and slot layouts are in `scenarios/graphics-studio/catalog/`; post floor rules are `packages/video-floors` domain `poster`. Read `docs/guides/poster-library.md` before composing, remixing or importing a poster, and use real artwork for image-led archetypes.

Run `graphics-studio <group> <command> --help` for flags.
