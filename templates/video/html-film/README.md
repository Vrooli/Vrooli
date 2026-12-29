# HTML Film starter

`tools/media-production/html_film.py` renders a composition directory to a
deterministic silent MP4 master. A composition is just local HTML/CSS/JS with
one required hook:

```js
window.__renderAt = (seconds) => {
  // Set every visual property for this exact time. No CSS transitions,
  // timers, requestAnimationFrame or Date.now() inside the frame state.
  return true;
};
```

The renderer opens Chrome, calls `__renderAt(t)` for each frame at fixed
`--fps`, captures the viewport, pipes JPEG frames to FFmpeg, and writes a
`vrooli.media.html-film-receipt/v1` receipt pinning the composition tree,
Chrome identity, dimensions, frame count and output SHA-256.

## Start a film

```bash
mkdir -p /tmp/my-film/src
cp templates/video/html-film/index.html /tmp/my-film/src/index.html
python3 tools/media-production/html_film.py storyboard /tmp/my-film/src \
  --out /tmp/my-film/previs --duration 6 --fps 30 --times 0,1,2,4,5
python3 tools/media-production/html_film.py render /tmp/my-film/src \
  --out /tmp/my-film/render --duration 6 --fps 30 --width 1920 --height 1080 \
  --seed 7 --title "My film"
```

Then keep the film as a folder with `film.py`:

```bash
python3 tools/media-production/film.py init /tmp/my-film/film --film-id my-film \
  --title "My film" --fps 30 --width 1920 --height 1080 --destination short_form
python3 tools/media-production/film.py attach-picture /tmp/my-film/film \
  --file /tmp/my-film/render/silent.mp4
# Add dialogue/music/fx stems, compile text_layers, then:
python3 tools/media-production/film.py check /tmp/my-film/film --domains film,audio,text
```

## Data-driven style

HTML/CSS should be driven by the production's style card
(`templates/video/craft/pipeline/style-dimensions.json` and the format record
in `templates/video/formats/`): palette system, type treatment, motion
language, text kit and sound palette are data, not hardcoded constants. Copy
fonts and images into the composition directory so rendering needs no network
access.

The starter uses system fonts only; for production, copy the chosen faces from
`packages/design-fonts/fonts/` and declare their OFL licences in the film
folder's `10_source/fonts/`.

## DOM audit and marked graphic collisions

`html_film.py audit` (and `render --audit`) samples rendered DOM text at the chosen times and fails on off-canvas text, clipped text, text overlaps, tiny text and known page-chrome patterns. To catch decorative icons/badges colliding with text (which are not text nodes), mark the foreground element with `data-audit-collide`:

```html
<svg data-audit-collide ...>...</svg>
```

The audit reports `graphic_text_overlap` when that element's rendered rect overlaps any visible text rect by more than 4 px. Use `data-audit-allow-overlap` on an element when the overlap is intentional (for example a strike-through line). Elements that are not marked are not checked, so mark icons, badges and foreground decoration that must stay clear of type. The check works alongside the existing `data-audit="ignore"` subtree opt-out.
