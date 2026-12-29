# Code-drawn film compositions

A code-drawn film is a folder with `index.html` (plus local assets) that exposes:

```js
window.__renderAt = (seconds) => { /* synchronously reflect that time in the DOM / Canvas / SVG */ };
```

`tools/media-production/html_film.py` drives Chrome DevTools one frame at a time, captures JPEG frames, pipes them to FFmpeg and writes a silent picture master plus a receipt that pins the composition bytes, Chrome identity, frame count and output SHA-256. It also exposes `audit` / `render --audit` for DOM text layout defects.

## Hard rules

- **Time-only state.** Everything visible must be a pure function of `seconds` (plus fixed seed data). No CSS transitions, `setTimeout`, `requestAnimationFrame`, wall-clock time or per-frame random values. Pre-render noise/particle tables from a deterministic seeded generator at load.
- **Deterministic assets.** Keep local assets inside the composition folder; pin any third-party font/image/music licence in the film credits. Our examples reference `packages/design-fonts` (OFL) by relative path.
- **One style record per film.** Open `templates/video/styles/catalog.json` and the generated `video-style-<id>` skill; keep the style invariants fixed and direct the story for the brief.
- **Treatment first.** Write the treatment with three candidate structures, benchmark (grammar only), shot list, sound cues and native move before opening any example code.
- **Audit + inspect delivered frames.** Run `html_film.py audit <dir> --duration <s> --width <w> --height <h> --json`; render with `--audit`; inspect storyboard/contact sheet and a full-speed pass before claiming completion.
- **Audio is separate.** `html_film.py` produces a silent picture; author original music/SFX (and voice only where earned) as stems and assemble the film with `film.py` so music/voice can be swapped without re-encoding picture. Use the film/stem/audio/text floors.
- **No placeholders in final frames.** No "demo/sample/draft/mock/status" text baked into audience frames; provenance lives in the manifest.
- **Rights.** Never copy a reference film's characters, story, shots, logos, fonts, music or frames. Style names and grammar are references; the execution must be original.

## Compositions in this folder

| Style | Composition | Proof | Dimensions |
|---|---|---|---|
| `paper-lightbox` | `examples/paper-lightbox/index.html` | `~/.vrooli/evidence/video-code-drawn-films-2026-12-16/paper-lightbox/` | 1080×1920 |
| `blueprint-teardown` | `examples/blueprint-teardown/index.html` | `~/.vrooli/evidence/video-code-drawn-films-2026-12-16/blueprint-teardown/` | 1920×1080 |
| `swiss-motion` | `examples/swiss-motion/index.html` | `~/.vrooli/evidence/video-code-drawn-films-2026-12-16/swiss-motion/` | 1080×1920 |
| `crt-ascii` | `examples/crt-ascii/index.html` | `~/.vrooli/evidence/video-code-drawn-films-2026-12-16/crt-ascii/` | 1920×1080 |
| `repo-listicle-vrooli` (format proof, not a catalogued style) | `examples/repo-listicle-vrooli/index.html` | `~/.vrooli/evidence/video-repo-listicle-proof-2026-12-16/` | 1080×1920 |
| `faceless-promo-five-checks` (format proof) | `examples/faceless-promo-five-checks/index.html` | `~/.vrooli/evidence/video-faceless-promo-five-checks-2026-12-16/` | 1080×1920 |
| `five-copy-tells` (series episode 2 proof) | `examples/five-copy-tells/index.html` | `~/.vrooli/evidence/video-five-copy-tells-2026-12-16/` | 1080×1920 |
| `manim-math` (style + `math-visual-essay` format reference) | `examples/manim-math-proof/index.html` | `~/.vrooli/evidence/video-manim-math-proof-2026-12-22/` | 1920×1080 |
| `flat-vector-explainer` (style + `clean-explainer` caption reference) | `examples/flat-vector-series/index.html` | `~/.vrooli/evidence/video-flat-vector-series-2026-12-22/` | 1920×1080 |
| `guided-lesson` (format + `flat-vector-explainer` style, first narrated long-form master) | `examples/half-that-never-arrives/index.html` | `~/.vrooli/evidence/video-half-that-never-arrives-2026-12-22/` (5 min, narrated, cited) | 1920×1080 |
| `guided-lesson` (format + `manim-math` style, epicycle visualisation, procedural music) | `examples/every-wave-is-a-circle/index.html` | `~/.vrooli/evidence/video-every-wave-is-a-circle-2026-12-22/` (6 min, narrated, music, cited) | 1920×1080 |

Format proofs that use runtime proof imagery keep their composition with the evidence bundle instead of the repo, e.g. the Book Studio winning-ad remix (`~/.vrooli/evidence/video-book-studio-remix-2026-12-16/composition/`) and the UGC-native ad with local image-tools presenter stills (`~/.vrooli/evidence/video-book-studio-ugc-2026-12-16/composition/`).

## Quick workflow

```bash
# 1. Pick and read the style record
python3 tools/media-production/video_registry.py styles show paper-lightbox

# 2. Write the treatment, then author/edit a composition under templates/video/code-film/examples/<style>/

# 3. Audit text layout before encoding
python3 tools/media-production/html_film.py audit templates/video/code-film/examples/paper-lightbox \
  --duration 14 --width 1080 --height 1920 --json

# 4. Render the silent master with audit enforced
python3 tools/media-production/html_film.py render templates/video/code-film/examples/paper-lightbox \
  --out <evidence-dir>/render --duration 14 --fps 30 --width 1080 --height 1920 \
  --title "The Keeper of Small Lights" --audit --json

# 5. Author audio, build the film folder + stems, run floors, register in Video Studio
python3 tools/media-production/film.py init <film-dir> --film-id <id> --title "<title>" --width 1080 --height 1920 --fps 30 --destination short_form
python3 tools/media-production/film.py attach-picture <film-dir> --file <silent.mp4>
python3 tools/media-production/film.py swap-stem <film-dir> mx --file <music.wav>
python3 tools/media-production/film.py swap-stem <film-dir> fx --file <sfx.wav>
python3 tools/media-production/film.py check <film-dir> --json
```

Then use `video-studio` to register the exact delivery or render master as a managed version, link a production snapshot with the selected style/posture/floor reports, and record operator reviews against that exact version only.
