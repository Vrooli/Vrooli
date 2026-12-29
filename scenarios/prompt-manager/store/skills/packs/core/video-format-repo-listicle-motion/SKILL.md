---
name: "video-format-repo-listicle-motion"
description: "Build a faceless numbered tool/repo listicle motion short with a persistent title, distinct demo card per entry and a truthful save-worthy summary."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "direct-response"]
  icon: "list"
  status: "active"
  revision: 1
  createdAt: "2026-12-16"
  updatedAt: "2026-12-16"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill read", "python3 tools/media-production/video_registry.py"]
  origin:
    kind: "authored"
---
## Practice focus: Repo / Tool Listicle Motion Short (video-format-repo-listicle-motion)

Build a faceless numbered tool/repo listicle motion short with a persistent title, distinct demo card per entry and a truthful save-worthy summary. Read the source record at `templates/video/formats/repo-listicle-motion.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer gets a concrete, useful list of named tools with a visible reason to try each one, packaged for a swipe-native channel.

### Format contract

| Field | Value |
|---|---|
| Category | `direct-response` |
| Promise | A viewer gets a concrete, useful list of named tools with a visible reason to try each one, packaged for a swipe-native channel. |
| Runtime | 35-95 (default 65) s |
| Aspect | 9:16, 16:9 |
| Channels | tiktok, reels, youtube-shorts, youtube |
| Evidence grade | `A` |

### Hook and structure

Open in `2` s using **curated-list-promise**: Open with the specific list promise and the payoff noun in the first line and on the persistent top title; show a rapid montage of the entries before naming them. Never open with a bare logo or generic 'you won't believe this'.

- **hook-and-list-promise** (0-5 s): State the named list promise and why it matters to the viewer; flash a 2-4 card montage of what they will see.
- **numbered-entries** (5-55 s): Each entry gets 6-10 s: large rank/number badge, exact name, one concrete use or outcome, and one visible demo card. Keep a persistent top title and vary the demo motion; reveal the rank in countdown order.
- **summary-stack** (55-62 s): Recap every named entry as a compact ranked stack or row of cards so the viewer can screenshot or save the list.
- **next-step** (62-65 s): One low-friction next step (follow for part 2, save the list or open the kit page) with the required AI/affiliate disclosure where applicable.

### Craft decisions

- **Picture:** Persistent top title + count or score line, one bold numbered rank badge, a clean named card, and one animated demo panel per entry on a warm high-energy radial or mesh ground. Use original frames, screenshots or generated 2D/3D mini-scenes; never imply live performance without evidence. Change the demo motion for every entry so the list feels curated rather than templated.
- **Type:** One persistent bold title at the top, large rank numerals, exact tool/repo names in a heavy display face, one short benefit line per entry and a compact recap list. Keep all text inside vertical platform safe zones; never rely on tiny UI text to carry the point.
- **Motion:** Fast 2-4 s card and scene changes with deliberate zooms, parallax cards and kinetic numbers; every entry resolves on a hold so the name can be read. Use crisp transitions and one reusable visual signature; avoid default crossfades and avoid animating every layer with the same fade.
- **Sound:** Rights-cleared original or genre-matched bed with short whooshes/ticks on entry changes and one consistent accent on rank reveals. A fast narrator is optional; if text-led, keep the typography and sound design carrying the comprehension. Mix voice/music/SFX separately and target platform loudness.

Design aesthetics to pair or vary: `reference-seeds-y2k-sony-ads`, `surfaces-materials-finishes-thermal-gradient`, `japanese-swiss`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The list count, every named entry and every claim are true and verified; if an entry is a demo or hypothesis, mark it clearly and never imply a benchmark you did not measure.
- First frame is never black or a bare logo; show the list title and at least one entry visual by 1.0 s.
- One idea per beat; each entry must name the thing and show one concrete reason to care within its hold.
- Text set for phone width: persistent title <= 8 words, benefit lines <= 10 words, rank numerals large, all inside platform safe masks.
- Every entry has a visibly different demo or motion idea; do not repeat one card template with swapped text across the whole list.
- Never bake demo, sample, draft, mock, status or placeholder labels into an audience frame; keep provenance in the manifest.
- Use original or rights-cleared footage/art; when referencing third-party repos or products, never copy protected logos or claim endorsement.
- Record the style card (format, aesthetic ids, typography, motion, palette, seed), exact source/prompt/provenance and export hashes.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Disclose AI-generated visuals/voice and affiliate or sponsorship relationships where required; no fabricated metrics or social proof.

### Production loop

1. Name the audience, exact list count and verified source facts for every entry; reject entries without evidence or rights.
2. Pick a persistent title, palette/type kit and per-entry demo idea; keep one visual signature and vary the motion.
3. Script the hook, each entry name/use and the summary/next step; verify claims and disclosure.
4. Produce original/demo assets, cut vertical-first with sound design, check muted comprehension, safe zones and export variants.

### Disclosure and rights

Disclose AI-generated material, affiliate links/sponsorships and any tool endorsement relationship where required; never claim a benchmark or result that is not in the evidence.

### Failure modes

- Fabricated or unverified tool claims
- Repeating one template card with swapped text
- Unreadable tiny screenshots or text outside safe zones
- Clickbait list promise with weak or missing payoff
- Missing AI/affiliate disclosure

### Where the evidence lives

- https://www.tiktok.com/@jncdfqrdhca/video/7717668838673796382
- docs/research/video/tiktok-repo-listicle-2026-12-16.md
- library/video-story-and-formats/lists/02-viral-formats-by-lane.md
- library/video-story-and-formats/lists/03-hooks.md

Technology routes to consider: `prose-studio`, `hyperframes`, `html-film`, `image-tools`, `audio-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


### How to use this guidance (skills are launchpads, not ceilings)

These skills, formats, style records and seeded defaults are strong launchpads, never a ceiling on quality. The production records one guidance posture (see `templates/video/guidance/postures.json` and `templates/video/guidance/README.md`); `strict`, `adaptive` and `open` all keep the hard invariants below.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

Hard invariants that never switch off:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative you chose and why. The exact version's production snapshot pins posture, skills, directive and departures for review.

<!-- generated from templates/video/formats/repo-listicle-motion.json -->
