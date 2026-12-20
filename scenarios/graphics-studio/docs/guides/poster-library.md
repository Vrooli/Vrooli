# Poster library

Graphics Studio owns poster compositions, their archetypes/layouts, and the durable poster library. Poster binaries and manifests do not live in `/tmp`, `output/`, or a scenario source tree.

## Storage

The library is declared as storage entry `poster_library` (`class: data`, `subpath: posters`) and resolves to:

`~/.vrooli/data/vrooli/graphics-studio/posters/`

```
catalog.json                  queryable index (works, versions, showcases)
works/<work-id>.json          stable work / series identity and tags
versions/<version-id>.json    exact copy, style card, spec, floor report, art provenance, file hashes
objects/<sha-prefix>/<sha>    content-addressed PNG, HTML and archived source-art bytes
showcases/<showcase-id>.json  exact member version IDs and sheet/html object hashes
```

Every object is verified by SHA-256 on export and by `library validate`; the catalog is rebuilt by `library reindex`. Legacy imports preserve the original source path, hash and note rather than pretending they were composed by the current engine.

## Compose, list, export, remix

Run from the repository root (or set `PYTHONPATH=scenarios/graphics-studio`):

```bash
# Compose a poster into the library; --out also exports a copy for the current session
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library compose \
  --work-id launch-film-poster --title "Launch film poster" \
  --headline "Make It Unmissable" --endline "One clear promise." \
  --archetype typographic-poster --seed 7 --tags campaign,launch

PYTHONPATH=scenarios/graphics-studio python3 -m poster_library list --query launch
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library show launch-film-poster-v1 --json
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library export launch-film-poster-v1 ./poster-export

# Remix an exact version: lineage and changed axes are recorded on the child
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library remix launch-film-poster-v1 \
  --palette cobalt-cream --seed 12 --headline "Make The Next Thing"
```

Image-led archetypes require real artwork (`--image path`); the parent art object is reused automatically when remixing a composed poster. Use `pick --no-art` to draw only from templates that compose from typography, grids and palette.

## Showcase sheets

```bash
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library showcase create \
  --id poster-system-showcase --title "Poster System Showcase" \
  --version make-it-unmissable-v1 --version built-to-last-v1 --cols 4 \
  --out ./showcase-export

PYTHONPATH=scenarios/graphics-studio python3 -m poster_library showcase list
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library showcase export poster-system-showcase ./showcase-export
```

The showcase stores both a rendered PNG sheet and a self-contained HTML sheet as content-addressed objects; `showcase export` writes them out with `manifest.json`.

## Import legacy evidence

```bash
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library import path/to/poster.png \
  --work-id legacy-poster --title "Legacy poster" --tags legacy --source path/to/original
```

Use `import-compiled DIR` for folders produced by the poster compiler (`poster.png`, `poster.html`, `poster-card.json`, `poster-spec.json`, `poster-floor-report.json`), optionally with `--art` to archive the source artwork object.

## API and UI

While Graphics Studio is running, the library is served without copying files:

- UI: `/posters` (navigation item Posters)
- `GET /api/v1/posters` — catalog index
- `GET /api/v1/posters/works/{id}`, `/versions/{id}`, `/showcases/{id}` — full JSON manifests
- `GET /api/v1/posters/versions/{id}/asset` and `/html` — exact poster bytes
- `GET /api/v1/posters/showcases/{id}/sheet` and `/html` — showcase sheet and self-contained gallery

## Validation

```bash
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library validate
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library library validate
PYTHONPATH=scenarios/graphics-studio python3 -m poster_library library reindex
```

Poster floor rules remain in `packages/video-floors` (`domain: poster`, 9 rules); operator review outranks every check.
