---
name: "video-prose"
description: "Write the film's words: script lines, narration copy, titles, hooks, on-screen statements and calls to action, using the right writing route and keeping every line faithful to approved truth and the time available."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "prose", "video-production", "video-research"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "prose-studio"]
    commands: ["prose-studio write situations list --json", "python3 tools/media-production/script_lint.py lint", "python3 tools/media-production/text_layers.py compile"]
  origin:
    kind: "authored"
---
## Video capability: Prose and Copy

Write the film's words: script lines, narration copy, titles, hooks, on-screen statements and calls to action, using the right writing route and keeping every line faithful to approved truth and the time available.

**Concern:** generate the prose and authored words — The words earn attention and carry meaning by ear and by eye, are writable to time, and never exceed approved claim scope.

Record: `templates/video/capabilities/prose.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set prose=<route>` overrides a route with a recorded choice.

**Use when:** After the evidence/offer brief is settled enough to name a promise, hook and next action. When drafting or revising a script, narration, voiceover, title candidates, overlay copy or CTA. When a line is hard to read, too long for its hold, sounds generic, or risks an unapproved claim.

### Inputs and outputs

- **Inputs:** brief + selected promise, approved truth/claims ledger, format/approach + runtime/channel, shot/proof list, voice direction if narrated
- **Outputs:** script record / voice-script lines, title/thumbnail package candidates, on-screen copy and caption cues, revision diff with reasons

### Choose a route

- **`prose-studio-situations` — Prose Studio governed writing** (`owner`: prose-studio)
  - adapter `prose-studio`; skill `prose-studio`; scenarios `prose-studio`
  - Use when: For drafts, alternatives, rewrites, narration profiles, hooks and audience situations where a saved run/voice/evidence trail helps.
  - Strengths: Governed writing models, voices, revision/passage edits, count/compare and saved runs; Situation playbooks such as launch-video, hooks, ai-ugc, marketing, social-post; Local-first model lanes with receipts
  - Limits: Check the actual provider/model receipt before claiming which writer served it; A draft still needs claim/reading/time checks; generated prose is not approved truth by itself
  - Commands/examples: `prose-studio write situations list --json` | `prose-studio write "<brief with reader, decision, proof, constraint and destination>" --situation launch-video --count 2 --wait --json` | `prose-studio write "<edit instruction>" --revision-of <run-id> --version 2 --passage "<exact unique phrase>" --wait --json`

- **`approved-existing-copy` — Approved existing copy** (`owner`: landing-page-business-suite / content-desk / repository canon)
  - Use when: When approved or legally fixed wording must stay verbatim or when starting from the current product promise.
  - Strengths: Preserves approved meaning and exact-copy limits; Keeps script aligned with landing/campaign canon
  - Limits: Do not widen or paraphrase locked wording; Existing copy may be out of date; verify against the truth ledger
  - Read/source: `scenarios/landing-page-business-suite`, `scenarios/content-desk`, `docs/marketing/`

- **`agent-direct-drafting` — Direct agent drafting and revision** (`owner`: authoring agent)
  - Use when: For short lines, overlay labels, hook alternatives and fast revision loops against a clear brief.
  - Strengths: Fast iteration and tight context control; Easy to test line length and reading time immediately
  - Limits: Every line must still pass claim fidelity, script lint and text/reading floors; Label drafts honestly and don't fabricate evidence or customer language
  - Read/source: `tools/media-production/script_lint.py`, `tools/media-production/text_layers.py`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Anchor every line to approved truth:** Write from the selected promise, approved truth and source map. Paraphrase below the approved scope of certainty, availability, performance and pricing; keep lock-fixed wording verbatim or omit it. Do not promote a query, fixture or benchmark-like number into a claim.
- **Name the subject early and pay off the promise:** Open with the subject or a clue the viewer can use, not a greeting or topic announcement. Build each beat so the next is necessary (but/therefore/so rather than and then), and return the opening clue or payoff at the end. Keep the promised object/number visible in the film.
- **Write to the actual runtime and ears:** Read the lines aloud at the target pace and cut before adding speed. Leave pauses around decisive proof and let the picture carry what does not need words. If narrated, write for the ear and do not read visible UI text or captions word for word.
- **Title, thumbnail and expectation contract:** Draft at least three title candidates, one thumbnail concept and one expectation contract before production. The promise must be visible in the delivered film, not only in the title. Use the package lint and cold-reader judgment, not an invented score.
- **On-screen statements and captions:** Keep one idea per readable hold. Prefer short whole phrases, one accent/emphasis event with a reason, and text that survives phone width. Caption cues come from the same approved script and speech timing; avoid duplicate words that make the viewer read the same line twice.
- **Revise against the exact defect:** When changing a line, name the old beat/symptom, what changed in the new wording, and whether the claim/time/readability defect is actually resolved. Compare alternatives, then re-run lint and frame review rather than fixing by taste alone.

### Quality signals

- Script lint report passes or warnings are understood; reading holds fit the copy.
- Every line traces to the truth ledger and stays within approved wording/qualifiers.
- A muted first-time viewer can identify the subject, transformation and next action from the film.
- Narration and captions agree with the script and each other; no generic introduction or feature laundry list.

### Failure modes

- Introducing the product before showing or naming what it does.
- Reading a feature list in narration while the picture shows something else.
- Unsupported numbers, customer quotes, urgency or comparative claims.
- A locked exact phrase silently rewritten.
- Lines that need slow-motion reading or an extra pass to parse.
- Padding with 'introducing', AI-tell vocabulary or generic launch adjectives.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/prose.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-research`, `video-story`, `video-voice`, `video-edit`

### Sources

- tools/media-production/script_lint.py
- tools/media-production/text_layers.py
- scenarios/prose-studio/skills/prose-studio/SKILL.md
- docs/research/video/external-skills-2026-12-16.md
- docs/research/video/corpora/video-story-and-formats/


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

<!-- generated from templates/video/capabilities/prose.json -->
