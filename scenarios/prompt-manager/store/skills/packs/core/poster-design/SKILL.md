---
name: "poster-design"
description: "Compose, import, remix and showcase graphic posters through Graphics Studio's poster_library: slot-based layouts, measured typography, real-art requirements, executable poster floors, content-addressed storage and exact-version lineage."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["graphics", "poster", "poster-library", "design", "showcase", "remix", "marketing", "graphics-studio"]
  icon: "image"
  status: "active"
  revision: 1
  createdAt: "2026-12-15T00:00:00Z"
  updatedAt: "2026-12-15T00:00:00Z"
  requires:
    scenarios: ["graphics-studio", "image-tools", "asset-studio"]
    commands: ["PYTHONPATH=scenarios/graphics-studio python3 -m poster_library", "node packages/video-floors/bin/rules.mjs"]
  origin:
    kind: "authored"
---

# Poster design

Graphics Studio owns poster compositions and the durable poster library. A poster is not a file in `/tmp`: it is a versioned work stored in Graphics Studio's declared `poster_library` storage (`~/.vrooli/data/vrooli/graphics-studio/posters/`), queryable by API/UI at `/posters` and `/api/v1/posters`, and linkable by exact version id.

## Pick and compose

- Archetypes, palettes, typefaces and art briefs live in `scenarios/graphics-studio/catalog/poster-archetypes.json`.
- Slot layouts, safe margins and art modes live in `scenarios/graphics-studio/catalog/poster-layouts.json`.
- Pick a seeded card first (use `--no-art` when no artwork is available):
  `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library pick --seed 7 --no-art`
- Compose into the library:
  `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library compose --work-id <slug> --title "<title>" --headline "<1-9 words>" --endline "<short fact>" --archetype <id> --seed <n> --tags <tags>`
- Image-led archetypes declare `art_requirement: required` and an `art_brief`. Supply real artwork with `--image` (generated through image-tools or captured); never fake a product, face or analogy decoration. The art source is archived as a content-addressed object and its provenance is recorded.
- `poster_library validate` validates registries, slots, palettes' contrast pairs and templates. Render floors are the 9 `poster-*` rules in `packages/video-floors` (domain `poster`): one peak, small type floor, headline <=9 words, no split band, <=3 typefaces, no hero body paragraph, safe margin, contrast, no text overlap. `compose` refuses failed floors unless `--no-fail` is used for a draft.

## Remix, import, export and showcase

- List/show/search: `poster_library list [--query X --archetype X --tags a,b]`, `show <version-id> --json`.
- Remix exact version: `poster_library remix <version-id> [--headline/--endline/--brand/--archetype/--palette/--typeface/--seed/--surface/--image]`; child records parent id and changed axes and increments the work version.
- Export a copy without moving the canonical library record: `poster_library export <version-id> <out-dir>`.
- Import legacy evidence: `poster_library import <file> --work-id <id> --title "<title>" --tags legacy --source <original-path>`; for compiler folders use `import-compiled DIR --work-id ... --title ... [--art PATH]`. Legacy records keep original source path, original hash and honest status; they are not retroactively given a fake spec.
- Showcase sheets: `poster_library showcase create --id <id> --title "<title>" --version <v1> --version <v2> --cols 4 [--out dir]`; `showcase list|show|export`.
- Validate library hashes/catalog: `poster_library library validate`; rebuild index: `library reindex`.

## Rules of thumb

- Copy lives in the work/version record, not in the art. Write the headline last; keep the sheet's one peak and safe areas inside the declared slots.
- Keep palette/typeface/aesthetic choices recorded so another version can reproduce the card and remix one axis at a time.
- A showcase is a presentation of exact stored versions; never assemble one from loose files.
- Operator review outranks floor checks; mention the exact version id when asking for feedback and update status/tags only via a new record edit, not by mutating historical bytes.
- For video packaging, the video format registry (`templates/video/`) owns ad-format/hook records while this library owns the poster composition and its bytes.
