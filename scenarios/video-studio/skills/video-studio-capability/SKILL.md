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
  revision: 2
  createdAt: "2026-12-22T00:00:00Z"
  updatedAt: "2026-12-31T00:00:00Z"
  requires:
    scenarios: ["video-studio", "prompt-manager", "search-hub"]
    commands: ["python3 tools/media-production/video_registry.py", "python3 tools/media-production/studio_plan.py", "python3 tools/media-production/episode_plan.py", "python3 tools/media-production/research_dossier.py", "python3 tools/media-production/film_assemble.py", "video-studio registries sync", "video-studio review-queue"]
  origin:
    kind: "authored"
---

## Practice focus: raise the studio's capability

Start with the moment a viewer cannot follow, believe or care about. Compare it with a strong release in the same setting. Change the cause and inspect the result in a finished piece. Use `video-studio-improve` for one film. Improve the common tool or direction when another commission hits the same limit.

### Choose the smallest change that helps

- **A weak premise.** Change the audience bet. For example, a handoff is pointless if the viewer could give a shorter instruction. Pick a state that is genuinely hard to communicate.
- **A weak execution.** Study the move that solves it. The [visual library](~/.vrooli/research/library/video-production-craft/lists/19-staging-proof.md) pairs timecoded examples with counterexamples. Try the difficult moment before investing in the treatment. A useful comparison can cross media.
- **A prompt that keeps deciding for the director.** Replay the saved brief through the production command and read the downstream prompt. A strict delivery constraint can coexist with a radical idea. An unselected style card must never change a silent brief into a narrated film. Fix the owner of the default.
- **A missing technique.** Use an original treatment immediately. Borrow, adapt or discard suggestions. Promote a technique after another producer can use it on a different brief. A growing catalog with no change in the work is a cost.

### Where to change it

Use `templates/video/capabilities/README.md` for ownership. Fix data in its record, shared rendering behavior in the tool, and recurring judgment in the skill. Generated skills come from the registry.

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

### Optional starting points

`video-studio studio plan --channel <id>` or `--kit <id>` combines story, visual treatment, captions and packaging, with provenance and source restrictions. Pin the parts that matter with `--visual`, `--caption` or `--packaging`. A low clone-risk result cannot establish originality or rights. With a new subject, an original plan can be simpler. Follow the brief.

### Research first: the claims ledger

Before scripting any factual/educational film, build its **claims ledger** with
`video-studio studio research from-episode --plan ep.json --out dossier.json` (or `studio
research new --topic "..."`). Bind every claim to a source — a url with a `retrieved_at`
date, or a book citation — and record the sourced assets and their rights.
`studio research validate dossier.json` is the gate: an uncited or `unverified`/`disputed`
claim blocks approval, and `studio research to-citations` writes the companion the film
ships with. Check whether each cited source actually supports what the film implies.

### Long-form episodes and cited research

Short-form storyboards cap at 180 s, so a long-form film is planned with
`video-studio studio episode plan --channel <id> --runtime 900` (or the
`episode_plan.py` tool). It scales the format's beats to the target runtime (contiguous,
summing exactly), gives each beat a narration word budget and a shot budget, and scaffolds
a **citation appendix** — one source slot per beat. Any factual/educational film ships with
its cited research for fact-checking; `studio episode validate <file>` is the gate and
refuses any claim that has text but no source. Treat the word budget as a ceiling. To assemble the narrated master use `video-studio studio film build --plan ep.json
--script script.json --composition <dir> --out <dir> --title "<title>"` synthesises the
narration (local `voice.neutral.default`; do not switch to a billable voice without
operator authorization), renders the picture, muxes the master and writes the citation
companion. The first film built this way is *The Half That Never Arrives*
(`templates/video/code-film/examples/half-that-never-arrives/`).

### Prove the change

Use `creative-pairs` to compare complete alternatives at delivery size. Match a demanding outside example to the same genre and task. Inspect the opening, turning point, ending and what connects them. Check artwork in motion, type at viewing size and sound with the picture. Choose the sound the subject needs, including silence. For HTML use `style.opacity` on HTML text and run `html_film.py audit`. A clean export answers technical questions only.

Attach the exact master with provenance. Use `video-studio quality findings --version <id> --json`, `quality fix-queue` and `quality trust` for prior failures. Preserve an operator verdict’s scope. A preferred detail, a better draft, release approval and audience results are separate judgments. Verify fixes independently. Keep the unresolved result visible and continue production.

For a reusable registry change, update the affected source and cross-links, run `python3 tools/media-production/video_registry.py validate` and `sync-skills`, then `video-studio registries sync --dir templates/video` and `video-studio studio validate`. Verify a new commission reads the change. Use `video-studio library attach --kind K --id X --work W` for real examples. Keep unproven routes planned or incubating. Only a real exact-version rating can support a claim of operator approval. Retain original sources, licensing and disclosure evidence. The operator controls public release.

### Troubleshooting & Edge Cases

| Anti-pattern | Why it fails | Better |
|---|---|---|
| Prescribing continuous movement | A viewer may need time to inspect the result | Hold while new information is being absorbed |
| Scoring the picture from a transcript | The evidence misses the defect | Name what was inspected and get the missing view |
| Requiring every idea to become a kit | A production becomes catalog maintenance | Prove transfer before expanding the shared surface |
