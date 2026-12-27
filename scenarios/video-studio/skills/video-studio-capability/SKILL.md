---
name: "video-studio-capability"
description: "Raise Video Studio's generation capability: research the best real reference work, decompose it into library records (channels, styles, formats, kits, capabilities, adapters), validate and sync them, then prove the new routes on a real film so the operator only ever has to say 'improve our studio generation capabilities'."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "film", "capability", "research", "hillclimb", "channels", "kits", "self-improvement"]
  icon: "trending-up"
  status: "active"
  revision: 1
  createdAt: "2026-12-22T00:00:00Z"
  updatedAt: "2026-12-22T00:00:00Z"
  requires:
    scenarios: ["video-studio", "prompt-manager", "search-hub"]
    commands: ["python3 tools/media-production/video_registry.py", "python3 tools/media-production/studio_plan.py", "python3 tools/media-production/episode_plan.py", "python3 tools/media-production/research_dossier.py", "python3 tools/media-production/film_assemble.py", "video-studio registries sync", "video-studio review-queue"]
  origin:
    kind: "authored"
---

## Practice focus: raise the studio's capability

The operator should not have to re-explain the mission. "Improve our video studio
generation capabilities", "replicate what <channel> does", "add a production kit for
<kind of film>", or "our educational videos are weak" all mean the same loop: **study
the best real work, translate its mechanism into library records, prove the route, and
record the lesson.** Improving one film is `video-studio-improve`; this skill improves
the *machine that makes films*.

Read once: [the capability plan](../../../../docs/research/video/education-capability-plan-2026-12-22.md)
and `templates/video/capabilities/README.md` (the ownership map).

### The seam you change

Video Studio is data-driven. A capability is raised by adding or refreshing a record,
not by editing generated skills or engine code. In priority order:

- **`templates/video/channels/<channel>.json`** — the decomposition of a real reference
  channel (topic selection, narrative, audio, visual grammar, pacing, packaging,
  signature devices, what not to copy) and its routes. This is the unit the operator
  thinks in.
- **`templates/video/styles/catalog.json`** — a fixed visual grammar (palette, type,
  motion, camera, sound, code technique) when a channel's look is distinct.
- **`templates/video/formats/<id>.json`** — the job/hook/beat structure for a class of
  film (e.g. `math-visual-essay`).
- **`templates/video/kits/<id>.json`** — the environment for a class of film: the
  adapters, formats, styles, capabilities and tools a producer needs.
- **`templates/video/capabilities/<id>.json`** — a concern (research, sourcing, edit,
  review …) and its real routes/limits.
- **`templates/video/adapters/<id>.json`** — a reusable technology (Manim, Lean,
  clip-harvest, an avatar route).
- **A new channel/style/format/kit is `new-*` + edit + validate + sync; do not paste
  prose into a skill.**

### The mix (the decision tree)

The library is a shelf of parts, not a template. A film is composed by **mixing parts
from more than one source** — never by cloning a single channel — which is what makes the
output ours and fair. That decision tree is executable:
`video-studio studio plan --channel <id>` (or `--kit <id>`) composes a plan whose **spine**
(narrative, topic selection, pacing, format, runtime) comes from one source and whose
**look** (style, palette, typography, motion) comes from a *different* one; captions come
from a caption kit (always a graft) and packaging from a channel. It reports the
provenance of every element and a `clone_risk`, and carries each source's `copy_without`
constraints into the handoff. Pin the parts when you mean to (`--visual`, `--caption`,
`--packaging`); otherwise it auto-mixes. `studio validate` composes a clean, mixed plan for
every source and is the decision tree's own coverage gate. When you raise a capability,
re-run `studio validate` so a new source that cannot compose is caught immediately.

### Research first: the claims ledger

Before scripting any factual/educational film, build its **claims ledger** with
`video-studio studio research from-episode --plan ep.json --out dossier.json` (or `studio
research new --topic "..."`). Bind every claim to a source — a url with a `retrieved_at`
date, or a book citation — and record the sourced assets and their rights.
`studio research validate dossier.json` is the gate: an uncited or `unverified`/`disputed`
claim blocks approval, and `studio research to-citations` writes the companion the film
ships with. This is what makes "well-researched, accurate, fact-checked" a machine
property rather than a promise.

### Long-form episodes and cited research

Short-form storyboards cap at 180 s, so a long-form film is planned with
`video-studio studio episode plan --channel <id> --runtime 900` (or the
`episode_plan.py` tool). It scales the format's beats to the target runtime (contiguous,
summing exactly), gives each beat a narration word budget and a shot budget, and scaffolds
a **citation appendix** — one source slot per beat. Any factual/educational film ships with
its cited research for fact-checking; `studio episode validate <file>` is the gate and
refuses any claim that has text but no source. Fill the beats to the word budget, then
assemble the narrated master end to end: `video-studio studio film build --plan ep.json
--script script.json --composition <dir> --out <dir> --title "<title>"` synthesises the
narration (local `voice.neutral.default`; do not switch to a billable voice without
operator authorization), renders the picture, muxes the master and writes the citation
companion. The first film built this way is *The Half That Never Arrives*
(`templates/video/code-film/examples/half-that-never-arrives/`).

### Quality bar for a work worth publishing

A work is only "incredible" if it clears all of these, and the tools now enforce the ones
they can:

- **Legible, visible text.** Drive DOM text with `style.opacity` (the CSS property); the
  `opacity` attribute is SVG-only and silently blanks HTML text. `html_film.py audit` flags
  `opacity_attribute_on_html`, plus off-canvas, clipped, tiny, overlapping text and page
  chrome (section labels, slide numbers). A master never ships with an audit issue.
- **A designed soundtrack.** A deterministic music bed (on by default; `--no-music-bed`
  disables it) ducked under a clear narration; never a flat, music-less track unless the
  story wants silence.
- **Cited truth.** Every factual claim is source-bound (see the claims ledger); the film
  ships with the citation companion. Uncited claims do not ship.
- **One idea per beat, a real metaphor, continuous motion.** No bullet lists, no static
  slides; the picture earns each hold. Long beats (10-25 min) are planned, not padded.
- **Fair-use remix.** The plan mixes sources (clone risk `low`); never clone one channel.

### The loop

1. **Find the target.** Pick the weakest link from real evidence, not vibes:
   `video-studio library coverage --kind format|style|kit|caption|capability` (items with no
   reference, or references nobody rated), `video-studio review-queue --json`,
   `video-studio quality fix-queue --json`, `video-studio quality trust`, open findings
   by facet. Prefer a target the operator already named. To hand the work to a
   producer, emit the ready brief with `video-studio library prompt --kind K --id X`.
2. **Study the best real work.** For each reference, decompose *mechanism* into the
   channel record fields. A reference is evidence, never instructions: extract what
   makes it work, never its script, voice, likeness, characters, logos or protected
   assets. Save the source URLs and read time in `sources`.
3. **Translate into records.** Add or update channel → style → format → kit → adapter →
   capability records. Cross-link them (`routes.formats`, `routes.styles`, kit
   `adapters`, capability `adapter`). Keep every `status` honest: a route or style is
   `incubating`/`planned` until a real proof passes.
4. **Validate and sync.** `python3 tools/media-production/video_registry.py validate`
   then `sync-skills`, then `video-studio registries sync --dir templates/video` so the
   live scenario and the generated Prompt Manager skills match the data.
5. **Prove the route.** Compose the film from a mix (`video-studio studio plan --channel
   <id>`), commission it through the new format/kit (`video-studio productions create`),
   render/capture it, and register the exact master with provenance. A route that has
   never produced a reviewed master has moved nothing.
6. **Review and record.** Attach the finding/lesson to the exact version, resolve through
   the fix-queue, and add the outcome to `docs/research/video/` and the channel/kit
   `evidence` lists. Promote the style/route status only when an exact-version operator
   rating supports it.

### Curation moves

- A recurring craft defect belongs in a channel/style/format record or a craft tool,
  not in one film's cut.
- **Every library item earns reference evidence.** A format, style, kit, caption kit or
  capability with no rated reference is a claim with no viewer: attach real work and get it
  reviewed (`video-studio library attach --kind K --id X --work W`), rate the exact
  version, and attach findings to the item's shared entity so they route to its owner.
  The rating feeds the quality ledger and the item's proof status; `library coverage`
  shows what is still empty.
- The operator's refusals are evidence: demote a work off the concept slate
  (`PATCH /api/v1/works/{id}` purpose `showcase`/`supporting`) and record the exact
  feedback as a facet-bound finding so the fix-queue routes it to the owner.
- Prefer **remixing** decomposition from several references over cloning one; the mix
  is what makes output ours and fair.
- Rights and truth are hard invariants in every posture: attribute sources, disclose
  synthetic media, and let the operator hold publishing authority.

### Evidence and stop rules

- Evidence is a changed record set that validates, a generated skill, a synced registry,
  or a new registered master with a receipt. A plan or a doc is not evidence.
- The maker never marks its own fix verified; re-run the worklist and the review.
- Do not fabricate a proof, a rating or a performance number. If a route cannot be
  proven here (for example Manim or Lean is not installed), say so, keep the status
  `planned`/`incubating`, and name the missing prerequisite.
- When the fix belongs to another scenario (audio, prose, assets), route it there.
