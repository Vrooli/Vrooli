# Launch-video production contract

## Split into capabilities, 2026-12-16

The previous contract (revisions ≤53) made `launch-video` a catch-all: research,
prose, capture, b-roll, voice, music, editing, approaches, review, delivery,
HyperFrames/HTML-film scripts and 20 references all lived in one skill. That
made agents follow one method rigidly, duplicated tooling, hid renderer/approach
lock-in, and made recurring quality defects likely.

The launch capability is now a **thin destination + authority skill**. The
method lives in small data-backed capability records under
`templates/video/capabilities/` with generated skills:

- `video-research` — evidence/offer research, claims ledger, product brief.
- `video-prose` — authored words, script/narration/copy through the right route.
- `video-capture` — real product recording/capture routes and framing/safety.
- `video-broll` — generated/owned/3D inserts, medium honesty, provenance.
- `video-voice` — narrated/recorded voice, auditions, word-timing, stems.
- `video-music` — generated/reused music, sound design, audition, licensing.
- `video-edit` — compositing/render routes (HTML Film, HyperFrames, Remotion,
  Blender, Three.js, FFmpeg, or new routes), deterministic time, receipts,
  captions/floors, film-folder assembly.
- `video-approaches` — open format/approach/direction catalog, scenario design
  tokens, seeded distinct full-story directions, data-only authoring.
- `video-review` — calibrated floors, comprehension/craft/listening review,
  exact-version operator judgment; green checks are not taste.
- `video-delivery` — Video Studio/Asset Studio/film-folder/poster packaging,
  channel variants/outcomes, operator-gated publishing.

Each record declares routes with owner, skills/adapters/commands, honest limits
and source paths, plus working methods (strong defaults, not laws), quality
signals, failure modes and extension steps. A plan tool
(`tools/media-production/video_capabilities.py plan --brief ... --seed ...`)
assembles seeded, overridable choices; any trusted route may be substituted and
recurring routes are added as data (route/adapter/approach/format records), not
engine changes. No single renderer or seven-approach catalog is mandatory.

Reusable validators/scripts that had lived inside `launch-video/scripts/` were
relocated to `tools/media-production/launch/` (production brief/plan, workflow
freeze/verify, quality/export gates, frame flicker, OCR text entrance, QR check,
motion library, music-bank lifecycle, b-roll catalog, parallax masks, pipeline
coordinator). Old `references/` were distilled into the capability records and
the thin launch/format/approach skills; historical research remains in
`docs/research/video/`.

## Launch approach and design-style maturity (still true)

- **Design style** defaults to the scenario's canonical visual identity:
  `scenarios/<scenario>/ui/src/design-tokens.css` (`--color-*`/`--font-*`
  contract; Aquila is the reference), then `.vrooli/styling.json`, then seeded
  aesthetics. A stale Brand Manager record must not silently override newer
  scenario tokens; report drift.
- **Approach is a separate axis** from design style and format. The catalog is a
  set of starting points; adapt/combine or author a new approach record with
  `launch_director.py new-approach`. Catalog extensions are files under
  `templates/video/launch/approaches/<id>.json`; validation/skill sync is data-only.
- **Full-story directions**: approach beats scale to the requested runtime.
  Short look studies may compare visual directions but cannot be selected as
  complete flagship candidates; compare full-runtime story treatments/animatics.
- **Quality floor**: real product evidence, approved claims/disclosure, readable
  scale, no accidental page chrome/deck debris, route-appropriate layout/audit
  checks, film/text/audio floors, full-export comprehension/craft review and
  exact-version operator judgment. The floor checks catch known defects; they
  never replace looking at the film or operator taste.

## Historical record (pre-split)

The operator rated R5 Aquila 8/10 and Vega 7/10 in October 2026. Earlier contracts
assumed HyperFrames as primary and one launch-film approach; that assumption is
superseded by the capability/route system above. Research corpora and external
skill studies remain under `docs/research/video/` as reference inputs, not runtime
truth.
