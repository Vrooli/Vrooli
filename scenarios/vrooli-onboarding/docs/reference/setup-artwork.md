# Setup artwork

The Windows installer sidebar (`ui/desktop/installerSidebar.bmp`) is generated
from the scenario's own UI sources. It is not hand-painted, edited from a file,
or fetched from a service.

## Sources of truth

| Part | Source |
| --- | --- |
| Customer heading | `ui/desktop/desktop.json` → `display_name` (currently `Cepheus`) |
| Scene | Workspace `@vrooli/house-world` package: `town` house, `hills` place, `night` light, closed front view, reduced motion |
| Wordmark mark | `ui/src/components/pieces/icons.tsx` → `Constellation` path and star centres, drawn with approved design B's compact 20 px radii and viewBox |
| Wordmark text and tag | `Vrooli` / `Windows desktop`, preserved from the code-rendered design B sidebar |
| Type | `ui/src/fonts/national-park.woff2` (OFL licence beside it), inlined as a data URL |
| Layout and palette | Approved design B sidebar: night gradient scrim `#0f1239be → #1c173e29 → transparent`, cream heading `#fff9ee`, amber tag `#ffcf70` |

The display name is validated with the same rules as Scenario-to-Desktop
generation: schema version 1, non-blank, at most 64 characters, single line,
no quotes, backslashes, braces or control characters. The builder never embeds
a product heading of its own, so a scenario rename only requires changing
`desktop.json` and rebuilding.

No external design directory is read. The original constellation path and star
centres come from the scenario UI icon module at build time; design B's compact
star radii are the only mark constants in the builder.

## Variants

| Variant | Use | Framing |
| --- | --- | --- |
| `faithful` | Default installer asset | Approved design B full-height sidebar crop (`panel` 0/0/0) |
| `framed` | Inside-B alternative preview | Reserves 96 px for the copy band and 24 px at the foot, keeping the whole house and path visible |

Both variants use the same scene, palette, type, mark, name and copy. Only the
camera panel changes.

## Output contract

- Native installer size: **164 × 314**, **24-bit** uncompressed BMP (`BI_RGB`),
  row stride 492, pixel offset 54, image size 154,488, file size 154,542 bytes.
- Rendered offline at 2× browser scale, then downscaled by ffmpeg's Lanczos
  filter to the native 24-bit BMP. No other image editing is applied.
- Title, tag and house stay inside the frame with padding; contrast checks in
  the tests require at least 7:1 for the cream heading and 4.5:1 for the amber
  tag against the local night sky.
- The render is deterministic: the same source inputs produce identical BMP
  bytes.

## Commands

Run from `scenarios/vrooli-onboarding/ui`:

```bash
# Rebuild the default installer sidebar from desktop.json
node scripts/setup-artwork.mjs

# Verify the committed asset matches a fresh offline render byte-for-byte
node scripts/setup-artwork.mjs --check

# Write 2x PNG previews (for example, into a proof folder)
node scripts/setup-artwork.mjs --variant faithful --out /tmp/b-faithful.png
node scripts/setup-artwork.mjs --variant framed --out /tmp/b-framed.png

# Focused tests (format, name source, logo source, contrast, determinism, alternative)
node --test scripts/setup-artwork_test.mjs
```

`--manifest <path>` points at another valid `desktop.json` for testing a
different customer name. `--variant` accepts `faithful` or `framed`.

The browser is launched with host resolution disabled except loopback and the
generated page has `connect-src 'none'`; the page is served only by the builder's
ephemeral loopback server.

## Host tools and gaps

- Rebuilding needs Node 20+, a Chromium binary (`CHROME_PATH`, `google-chrome`,
  `chromium` or `chromium-browser`) and `ffmpeg` (`FFMPEG` or `PATH`). These are
  existing host tools, not package dependencies; no `package.json` changes were
  made. The generated asset is committed, so normal UI builds do not need them.
- `@vrooli/house-world` is resolved through its package export and must have
  its built `dist/` present (it is part of the workspace package). No network
  fetch or cloud image model is used.
- The `Vrooli` wordmark text is static because it names the product family in
  installer design B; the constellation mark itself follows `icons.tsx`. If the
  product wordmark changes, update that literal and the approved B reference.
- The approved desktop mockup's aside tag reads `Windows · 64-bit`; this
  narrower installer sidebar keeps the approved code-rendered sidebar copy
  `Windows desktop`.
