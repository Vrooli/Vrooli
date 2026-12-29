# Video marketing registries

Data owned by `templates/video/marketing/` and consumed by `tools/media-production/`, `scenarios/video-studio/` and generated Prompt Manager skills.

| File | What it holds | How to change / verify |
|---|---|---|
| `ad-formats.json` | Complete 113-format Motion ad library: family, medium, funnel, description, use-when, mechanics, policy notes, hit-rate/leaderboard/spend-use and analysed sample fields, evidence grade and source. | Edit by re-extracting from the durable research list: `python3 tools/media-production/ad_formats_import.py extract`, then `verify` and `video_registry.py validate`. |
| `hooks.json` | Six mechanism-level hook archetypes, steps, use-for categories, measured priors and anti-patterns. | Edit JSON, validate with `video_registry.py validate`. |
| `post-types.json` | Content Desk video post-type activation seam: each post type maps to a Video Studio format, ad formats, hook archetypes, length band, required gates and failure modes. It declares a seam; Content Desk still owns draft lifecycle, claims, review and approval. | Edit JSON; `video_registry.py validate` checks every format/ad-format/hook reference. |

## Poster composition

Poster archetypes, slot layouts, palettes, the compiler and the durable poster library now live with **Graphics Studio**: `scenarios/graphics-studio/catalog/poster-*.json`, `scenarios/graphics-studio/poster_library/`, and `~/.vrooli/data/vrooli/graphics-studio/posters/`. Use `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library ...`; see [`scenarios/graphics-studio/docs/guides/poster-library.md`](../../../scenarios/graphics-studio/docs/guides/poster-library.md). The video marketing registry retains hooks, ad formats and post-type activation.

## Sync to Video Studio

From the repo root while `video-studio` is running:

```bash
video-studio registries sync --dir templates/video
video-studio formats list
video-studio ad-formats list --evidence-grade primary
video-studio kits show ui-launch-film
```

The sync stores all 113 ad formats, measured sample fields and the 37 format records in the scenario database; `GET /kits/<format>` renders grouped ad-format details for the public kit page.
