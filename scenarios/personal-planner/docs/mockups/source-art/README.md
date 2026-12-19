# Source art — raw plates

Generated with ChatGPT on 2026-09-20. These PNGs are the editable source plates;
the processed WebP scenery the UI loads lives in `ui/public/public/scenes/`.

## Files

| File | Dims | What it is |
|---|---|---|
| `plan-starchart-desktop-day.greenscreen.png` | 1672×941 | Plan star-chart on a desk, day-lit, **green-screen aperture** (desktop) |
| `plan-starchart-desktop-night.greenscreen.png` | 1672×941 | Same, night-lit (desktop) |
| `plan-starchart-mobile-night.greenscreen.png` | 941×1672 | Same, night-lit (portrait / mobile) |
| `plan-starchart-mobile-day.greenscreen.png` | 941×1672 | Same, day-lit (portrait / mobile) |
| `landscape-lake-day.panorama.png` | 1672×940 | Daytime lake/mountains panorama — **use as-is** (baked sky is opaque, nothing composites behind it). Add procedural **hot-air balloons** drifting across. |
| `landscape-lake-night.greenscreen-sky.png` | 1672×941 | Moonlit lake panorama with **only the upper sky green-screened** → procedural **stars + comets** show there. **This is the one to use for night.** |
| `landscape-lake-night.panorama.png` | 1672×940 | Earlier night version with a fully baked sky — superseded by the greenscreen-sky version above; kept for reference. |
| `focus-scope-desktop.greenscreen.png` | 1672×941 | **Focus** — brass telescope in a dark dome, large **circular green-screen aperture** (desktop) |
| `focus-scope-mobile.greenscreen.png` | 941×1672 | Same, portrait / mobile |
| `settings-instrument-desktop.greenscreen.png` | 1672×941 | **Settings** — brass telescope mechanism/dials, dark dome, **arched green-screen window**, warm lantern (desktop) |
| `settings-instrument-mobile.greenscreen.png` | 941×1672 | Same, portrait / mobile |

## Processing

The green areas are chroma-key apertures, not a finished sky. Each plate is keyed
to a transparent WebP with a green-dominance threshold, so the procedural sky,
stars and comets behind it show through.

## Where the plates are used

The Observatory world (`ui/src/observatory/world/World.tsx`) puts one plate
behind each page, above the procedural sky; `sceneUrl()` in `world/scenes.ts`
addresses them by name.

| Plate (`ui/public/public/scenes/`) | Source | Used for |
|---|---|---|
| `day-wide`, `night-wide` | not recorded | Today |
| `day-panorama`, `night-panorama` | not recorded | Inbox, Goals |
| `lake-day`, `lake-night` | `landscape-lake-*` | Review |
| `desk-{day,night}`, `desk-mobile-{day,night}` | `plan-starchart-*` | Calendar |
| `instrument-{desktop,mobile}` | `settings-instrument-*` | Settings |
| `scope-{desktop,mobile}` | `focus-scope-*` | The focus scope overlay (`overlays/FocusScope.tsx`) |
