---
name: "launch-video"
description: "Make one complete, source-grounded launch film for a sellable scenario: real product proof, approved claims, a full-runtime story and exact-version operator review, assembled from configurable capability routes rather than one prescribed approach or renderer."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["marketing", "video", "launch"]
  icon: "video"
  status: "active"
  revision: 54
  createdAt: "2026-09-17T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "brand-manager", "video-studio", "browser-automation-studio", "device-studio", "audio-tools", "prose-studio"]
    commands: ["prompt-manager skill read", "python3 tools/media-production/video_capabilities.py plan", "python3 tools/media-production/video_registry.py validate", "python3 tools/media-production/launch_director.py new-approach", "video-studio productions stage"]
  origin:
    kind: "authored"
---
## Tools focus: Launch Video

Make **one complete launch film for one sellable scenario**: current evidence, a promise the product can prove, the full story for its target runtime, and exact-version operator review. This skill owns the launch destination, claim honesty and authority boundaries. It deliberately does **not** own the method for research, prose, capture, b-roll, voice, music, editing, approaches or delivery.

Route each concern through the matching capability skill and the route that fits this film. Capability guidance is a decision aid, **not a mandate**: if a better trusted route exists, use it; if a recurring need is missing from the data, add the route/approach/adapter record so later films can use it too. Do not follow a listed tool by habit when the story asks for something else.

### Assemble from capabilities, not one catch-all method

Capability records live in `templates/video/capabilities/`; each has a generated `video-*` skill and an open list of routes, limits, methods and quality signals. Read the capability you are working in.

| Concern | Record | Skill | Route examples (see record for full list/limits) |
|---|---|---|---|
| What should be in the film | `research.json` | `video-research` | product/repo inspection, LPBS config, Content Desk claims, Offer Desk, brand assets, strategy docs, search-hub |
| Authored words | `prose.json` | `video-prose` | Prose Studio situations, approved existing copy, direct agent drafting |
| Real recordings | `capture.json` | `video-capture` | Browser Automation Studio, Device Studio, device-control, presentation-instance fixtures, quick page capture |
| B-roll / inserts | `broll.json` | `video-broll` | image-tools, asset-3d, Blender, Three.js, Graphics Studio, owned/licensed library |
| Voice / narration | `voice.json` | `video-voice` | Audio Tools TTS, recorded human, narration alignment, Prose Studio voice lines |
| Music / sound design | `music.json` | `video-music` | Music Tools generated takes, Music Library reuse, Audio Tools processing, scene audio stems, licensed/rough |
| Edit / compositing | `edit.json` | `video-edit` | HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg, or another registered route |
| Format / approach / style | `approaches.json` | `video-approaches` | format registry, open launch-approach catalog, scenario design-token extraction, author-new-approach |
| Review / floors | `review.json` | `video-review` | video-floors, film folder checks, script/text floors, DOM composition audit, visual/listening review, exact-version review |
| Packaging / delivery | `delivery.json` | `video-delivery` | Video Studio library/production ledger, Asset Studio promotion, film folder, Graphics Studio posters, channel variants, operator-gated distribution |

Format/story craft skills (`video-production`, `video-story`, `video-craft`, `video-marketing-ads`, `video-format-*`) and generated approach references (`video-launch-*`) are optional context. Follow the film's destination and data records; do not treat any of them as a universal recipe.

### Configure from data, keep choices open

1. **Start from a seeded, overridable plan.** Write a `vrooli.video.brief/v1` record (objective, audience, offer or idea, success metric; optional channel/aspect/runtime/scenario/profile/approach/format/seed) and run:
   ```bash
   python3 tools/media-production/video_capabilities.py plan --brief brief.json --seed <seed>
   ```
   It deterministically picks starter routes where a capability declares a seed pool and lists alternatives; `--set capability=route` overrides a route with a recorded reason. The plan is a starting configuration, not a locked workflow.
2. **Design style defaults to the scenario's own identity.** `python3 tools/media-production/launch_director.py scenario-style <scenario>` extracts canonical `ui/src/design-tokens.css` `--color-*`/`--font-*` tokens programmatically (then `.vrooli/styling.json`), with seeded aesthetics only as fallback. If Brand Manager differs from newer scenario tokens, report the drift; do not silently override canonical tokens.
3. **Approach is independent of style and catalog.** Read or adapt the open approach registry, or author the approach this brief needs (`launch_director.py new-approach <id> --name ... --format ... --thesis ...`). Adding formats/approaches/routes/adapters is a data record + validation + skill sync, not engine surgery: `video_registry.py validate` and `sync-skills` own sync.
4. **Directions must convey the whole story.** For flagship work generate three materially distinct approaches/directions (`launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>`), with different approach families and dials. Compare complete full-runtime story treatments/animatics (hook → proof/turn → result/close). Short visual look studies may test a look, but they are **not** complete candidate films and cannot replace a full story. Freeze the chosen direction as `artifact.launch_direction` at the Video Studio format stage.
5. **A renderer is a route, not a house religion.** Choose the compositor/renderer/capture/audio route from the approach, assets and brief (for example HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg, or another trusted tool you add as an adapter/capability route). Verify a representative frame/short motion and qualifying checks before a full render; switch routes and improve the data instead of fighting a tool that cannot express the idea.

### Launch-specific truth and authority

- **One scenario, one promise, one next action.** Read current sources and real product surfaces; every on-screen claim/qualifier traces to the approved truth ledger (see `video-research`). No invented metrics, testimonials, customer voices or rebuilt product UI.
- **Real proof.** Capture the current presentation instance with safe demo data; retain provenance, raw/rejected takes and fixture scope. A UI fixture proves UI behavior/rendering only, not backend capability. Never use a personal/operator session or mutate a live workspace for a public film; disclose authored demo/fixture/generated/synthetic material where required.
- **Full film, not static slideshow or excerpt.** The product's action/result and the story's turn must be visible within the runtime. No page chrome/counter/footer debris or accidental deck layout; readable at phone width and muted.
- **Authority boundaries.** Do not publish, upload, schedule, post, message outside Vrooli, create accounts, spend money, enter unpaid/paid provider routes, commit secrets or mutate brand/landing/marketing canon, approve Content Desk drafts or rewrite locked exact copy. These need explicit operator authority. A missing approval or blocker stays reported honestly; a direction study is not a released product proof.

### Gates are data-owned; do not restate thresholds

Use the canonical owners and attach their reports to the Video Studio 9-stage production (`brief → format → script → previs → assets → edit → master → review → learn`; required artifacts/checks/thresholds live in `templates/video/craft/pipeline/stages.json`):

- **Format/direction:** `artifact.launch_direction` with `ok: true` from `launch_director.py`/capability plan; design-style provenance/drift and open-catalog distinctness recorded.
- **Story/copy:** script/package record linted by `tools/media-production/script_lint.py`; authored copy through `video-prose`/Prose Studio when that route fits. Compile text/captions/overlays with `text_layers.py` and pass the text floor report.
- **Assets/capture:** real evidence/source map, rights/provenance, fixture/data disclosure, qualified representative frames; capture routes and limits from `video-capture`.
- **Edit/master:** choose a route that fits the film; keep editable source, receipts and a swappable film folder (`film.py` init/attach-picture/seal/lint/check or the route's equivalent receipts). Run the route's relevant composition/layout audit and craft floors before a full render (for HTML/DOM compositions, `html_film.py audit`); fix defects first. A green technical check never proves taste.
- **Review:** inspect the exact delivered export for comprehension, phone-width muted, sound-only, claims/disclosure and craft; record issues with timestamp/severity/disposition and read the judgment prompts. Operator acceptance is an exact-version review in Video Studio; agents never substitute a self/AI score. `plan.flagship=true` requires the flagship review threshold/decision in the stage data.
- **Delivery:** register the exact work/version and verify locations in Video Studio; keep review masters in managed storage; promote selected bytes to Asset Studio for provenance/release workflow; compile poster/thumbnail through Graphics Studio packaging with floors; leave publishing/account actions to the operator.

Read `video-production` for orchestration, `video-story`/`video-prose` for story/copy, and the owning capability skill for each concern. For existing plans, follow the plan/execution skill instead of re-deriving the method here.

### Output expectations

A launch production delivers: the brief/truth and source map; chosen format/approach/design-style direction record; complete story/script and package; capture/asset provenance; editable source and deterministic render receipt; passing floor/audit reports; the exact master registered and playable from Video Studio managed storage (selected bytes promotable to Asset Studio); packaging/copy consistent with approved truth; and honest remaining gaps/operator actions. If the best eligible promise cannot be captured safely, report the gap and reconsider the story explicitly rather than substituting fake UI or a lesser claim silently.

<!-- Split 2026-12-16 from the old catch-all launch-video skill into templates/video/capabilities/*; relocated reusable launch validators/scripts to tools/media-production/launch/. -->
