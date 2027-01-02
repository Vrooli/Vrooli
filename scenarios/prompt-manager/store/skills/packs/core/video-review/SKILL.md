---
name: "video-review"
description: "Evaluate the exact delivered export against the destination—technical floors, viewer comprehension, craft, claims/disclosure and exact-version operator judgment—and route defects to the owning stage instead of substituting a green check or AI score for taste."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "review", "video-production", "video-research"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/film.py lint --help", "python3 tools/media-production/film.py check --help", "python3 tools/media-production/script_lint.py lint --help", "python3 tools/media-production/text_layers.py lint --help", "python3 tools/media-production/html_film.py audit --help", "node packages/video-floors/bin/rules.mjs evaluate --help", "video-studio review --help"]
  origin:
    kind: "authored"
---
## Video capability: Review, Quality Floors and Judgment

Evaluate the exact delivered export against the destination—technical floors, viewer comprehension, craft, claims/disclosure and exact-version operator judgment—and route defects to the owning stage instead of substituting a green check or AI score for taste.

**Concern:** review the film and enforce quality floors — Only a genuinely understood, craft-finished, honest exact version clears review; measurable defects are caught mechanically and taste belongs to operator judgment.

Record: `templates/video/capabilities/review.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set review=<route>` overrides a route with a recorded choice.

**Use when:** After every export/master and whenever a revision, variant, crop, encode, caption or audio swap changes the exact delivered file. Before closing a direction/film or attaching artifacts to production stages. When a technical check passes but the film still feels weak, confusing or unpolished.

### Inputs and outputs

- **Inputs:** exact delivered master (video file + hash), script/package/lint records, text layer record/floor report, film folder/manifest/stems + audio measurements, claims/disclosure/source provenance, approved format/approach/runtime and channel/audience brief
- **Outputs:** exact-version review record with sha/reviewer/method/timestamps, technical/comprehension/craft findings separated, defect list with severity/owner/disposition and resolved evidence, floor reports/calibration evidence, operator rating/decision on exact version; defects routed to stages

### Choose a route

- **`video-floors` — Executable video floors and judgment prompts** (`owner`: packages/video-floors)
  - Use when: For calibrated data-driven checks across film/text/audio/script/package/poster and printed judgment prompts.
  - Strengths: Single rule registry with evidence grades, thresholds and planted broken/clean calibration pairs; Covers film folder/stems/sync, captions/overlays/readability, loudness, script hook/joins/pacing, package and poster rules; CLI reports per-rule pass/warn/fail/na and measurements; rules are auditable/improved in one place
  - Limits: Not a whole-film critic or taste score; judgment prompts are never pass/fail; Green floors are necessary, not sufficient; do not paste thresholds into prose or bypass failed rules; Calibration/evidence is scoped; operator ratings outrank checks
  - Commands/examples: `node packages/video-floors/bin/rules.mjs validate` | `node packages/video-floors/bin/rules.mjs evaluate --input <report.json> --domain film,text,audio,script,package --json` | `node packages/video-floors/bin/rules.mjs list`
  - Read/source: `packages/video-floors/README.md`, `packages/video-floors/catalog/`, `templates/video/craft/reference/`

- **`film-folder` — Film folder lint/check** (`owner`: tools/media-production/film.py)
  - Use when: For manifest/checksum integrity, stems-sum-to-mix residual, picture/audio sync, loudness/true-peak and swappable-stem verification.
  - Strengths: Checks folder/naming, manifest, hashes, required dia/mx/fx stems, residual, picture geometry/fps, duration match and audio targets; Works with swap workflows and archive deliveries; catches untouched-stem drift; Provides editability evidence for review
  - Limits: Requires the film folder contract; legacy/baked-only files need migration or separate inspection; Measures technical/audio facts, not viewer meaning or taste; A passing check doesn't replace frame/audio review
  - Commands/examples: `python3 tools/media-production/film.py lint <film-folder> --json` | `python3 tools/media-production/film.py check <film-folder> --json` | `python3 tools/media-production/film.py show <film-folder>`
  - Read/source: `tools/media-production/film.py`, `templates/video/craft/film/`

- **`text-and-script-floors` — Script, package and text layer checks** (`owner`: tools/media-production)
  - Use when: For hooks/joins/pacing/package-promise checks and caption/overlay readability/safe-zone/contrast/clash/reveal checks.
  - Strengths: `script_lint.py` validates script/package records and prints cold-reader judgment prompts; `text_layers.py lint` evaluates the compiled text-layer record against the text rules/kits/safe zones; Checks are executable and tied to evidence data
  - Limits: Script lint is not a whole-film score; warnings still require judgment; package promise must appear in film; Text lint checks records/timing, not whether the line is true or tasteful; Thresholds live in craft/packages; don't duplicate them in skill prose
  - Commands/examples: `python3 tools/media-production/script_lint.py lint <script.json> --json` | `python3 tools/media-production/text_layers.py lint <layers.json> --json` | `python3 tools/media-production/text_layers.py compile --help`
  - Read/source: `tools/media-production/script_lint.py`, `tools/media-production/text_layers.py`, `templates/video/craft/text/`

- **`composition-audit` — DOM composition geometry audit** (`owner`: tools/media-production/html_film.py)
  - Use when: For HTML/DOM compositions before rendering: catch layout defects mechanically while fixing exact frames/times.
  - Strengths: Checks off-canvas text, overflow-clipped text, text overlap, tiny DOM text and known page-chrome patterns at sampled times; Fast, deterministic headless Chrome check with readable JSON issue reports; Complements full-frame/storyboard and visual review
  - Limits: Only inspects rendered DOM text geometry at sampled times, not pixels baked into canvas/images or taste; Other renderers need an equivalent visual/full-frame check; Not a substitute for reviewing the delivered export or operator exact review
  - Commands/examples: `python3 tools/media-production/html_film.py audit <composition> --duration <s> --width 1920 --height 1080 --times <t,...> --json`
  - Read/source: `tools/media-production/html_film.py`, `tools/media-production/test_html_film.py`

- **`visual-and-listening-review` — Agent/human full-export inspection** (`owner`: reviewer + delivered file)
  - Use when: Always: inspect exact encoded frames/storyboard/full playback, phone width, muted and sound-only, plus claims/disclosure.
  - Strengths: Catches meaning, readability, pacing, framing, continuity, audio quality and taste issues that mechanical checks miss; Frame-by-frame/timestamps and decoded audio evidence can be attached to the exact file hash; Can compare strongest reference and notes from prior operator feedback
  - Limits: Label self-review honestly; independent reviewers only when authorized/delegated; Contact sheet alone cannot prove motion or audio; inspect dense sequences/playback and both sides of cuts; Not an AI whole-film score; operator acceptance is separate and binds exact version
  - Read/source: `tools/media-production/film_scorecard.py`, `tools/media-production/launch/production.py`, `packages/video-floors/catalog/judgments/`

- **`exact-version-operator-review` — Exact-version operator review in Video Studio** (`owner`: video-studio)
  - adapter `video-studio`; skill `video-studio`; scenarios `video-studio`
  - Use when: When the operator judges a delivered exact version; this is the only acceptance authority for publishability.
  - Strengths: Review attaches to a version ID only and preserves rating/decision/feedback; Production review gate verifies the referenced version + matching exact operator review; flagship requires 10/10 publish_as_is; Durable ledger for proof status, kits and outcomes
  - Limits: Agents must never record a self/AI score as operator acceptance; Standard films need >=9.5 publishable; flagship 10/10 publish_as_is (thresholds live in stage data); A mismatched version/title/bundle review does not count
  - Commands/examples: `video-studio review <version-id> --rating <0-10> --decision publish_as_is --feedback "<text>"` | `video-studio productions stage <production-id> review --artifact <json> --status passed`
  - Read/source: `scenarios/video-studio/README.md`, `templates/video/craft/pipeline/stages.json`

- **`formal-verification` — Formal verification (Lean) and fact check** (`owner`: local Lean project + claims ledger)
  - adapter `lean-proof`
  - Use when: For proof-based, mathematical or factual educational films before review: check that stated lemmas compile and that numbers trace to a source.
  - Strengths: Machine-checks mathematical claims; Forces assumptions to be explicit; Separates proof from intuition
  - Limits: Verifies mathematics only, never story, visuals or rights; Not installed yet; a claim that will not formalize cheaply becomes a labelled intuition, not a proof
  - Commands/examples: `lake build`
  - Read/source: `templates/video/adapters/lean-proof.json`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Critique the exact shipped file:** After all cuts, mastering, captions and encodes, record exact SHA-256/reviewer/method/timestamps. Separate technical checks, viewer-comprehension review and craft review; keep all three. Inspect both sides of cuts, delayed element entrances, dense motion/playback and decoded audio—not only a contact sheet. Label self-review honestly; don't claim an independent review unless authorized/delegated. Operator acceptance is separate from self-review and publication authority.
- **Watch muted as the named audience:** Use only context the film supplies. For each scene, write what the dominant text/image makes a viewer infer. A first-time viewer should explain what the product is/does, when it helps, what result was demonstrated and what the next action provides. Do not give intended answers first; check visual implications as well as literal words (mobile, providers, ecosystem, setup). Separate story, offer accuracy, craft and conversion judgments.
- **Check claims, evidence and disclosure:** Verify every on-screen claim/number traces to approved truth/source with qualifiers intact; no search query/fixture/sample result/benchmark promoted to a claim. Check generative/fixture/voice/music origins and required platform disclosure/labels. No invented metrics, reconstructed UI, personal data, fake customer/testimonial or unsupported hardware/system implication. Persistent demo/status labels are avoided unless operator directs—provenance lives in reports/share context.
- **Route defects to the owning stage with disposition:** Record each defect with timestamp, severity (blocking/major/minor), category, observation, consequence, recommendation and disposition; unresolved blocking/major defects block. Note old beat, what changed in the export and what remains unresolved. Separate sound-vs-picture vs reorder hypotheses; reorder over one track cannot prove better music/voice acting—compare sound separately then joined film. Keep unavailable baselines visible as recovery issues, not silent passes.
- **Green checks are necessary, not sufficient:** Use mechanical floors/gates to eliminate known defects, then read judgment prompts and inspect the exact export. Never convert an AI/critic/self score into operator 10/10. A clean technical check, frame-0 pass or no dark frames does not establish taste, meaning or finish. If a recurring defect class is missed by checks, add/repair a calibrated rule or data record rather than relying on prose.
- **Compare references and exact versions:** Compare against the strongest relevant retained reference/operator feedback without copying its surface. If a baseline film is unavailable, record that gap. A changed exact version needs its own review/hash; a revised deliverable preserves old exports/feedback rather than rewriting earlier successes. Keep decision/feedback attached to the exact version.
- **Judge delivered frames against measured craft priors:** Compare the delivered file, not the source intent, against the craft reference (page-chrome ban, one hero per beat, entry/exit eases, dead-frame/hold rules, type scale and safe band). Name the worst defect by timecode and owner; green checks never replace looking at the film.

### Quality signals

- Review record binds the exact delivered SHA-256/file, reviewer, method, time and separates technical/comprehension/craft.
- All applicable floor reports pass or warnings are understood; blocking/major defects resolved with evidence.
- Phone-width, muted comprehension, sound-only and frame/cut-boundary reviews are recorded for the delivered file.
- Claims/disclosure/provenance checked; no invented numbers, unapproved copy or fixture/label leakage.
- Operator review references the exact version with rating/decision; no self/AI score substituted.

### Failure modes

- Reviewing a browser preview/styleframe instead of the encoded export.
- Calling self-review 'operator review' or inventing an independent reviewer.
- Contact sheet only; missing motion/flicker/audio/sync defects.
- Treating green floors or a lint pass as aesthetic approval.
- Ignoring silent/audio balance or comparing only reordered picture.
- Unresolved major defects left in a 'done' film.
- Reviewing a title/bundle rather than the exact version.
- Leaving deliverables only in temporary research folders or publishing without operator authority.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/review.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-research`, `video-prose`, `video-capture`, `video-broll`, `video-voice`, `video-music`, `video-edit`, `video-delivery`, `video-craft`

### Sources

- docs/research/video/external-skills-2026-12-16.md
- packages/video-floors/README.md
- tools/media-production/film.py
- tools/media-production/html_film.py
- tools/media-production/script_lint.py
- templates/video/craft/pipeline/stages.json


### Guidance postures (skills are launchpads, not ceilings)

The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. Hard invariants apply in every posture:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative and why. `video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.

<!-- generated from templates/video/capabilities/review.json -->
