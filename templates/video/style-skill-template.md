---
name: "{{SKILL_ID}}"
description: "{{SKILL_DESCRIPTION}}"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: [{{SKILL_TAGS}}]
  icon: "{{SKILL_ICON}}"
  status: "active"
  revision: 1
  createdAt: "{{DATE}}T00:00:00Z"
  updatedAt: "{{DATE}}T00:00:00Z"
  requires:
    scenarios: [{{REQUIRES_SCENARIOS}}]
    commands: [{{REQUIRES_COMMANDS}}]
  origin:
    kind: "authored"
---
## Film style: {{STYLE_NAME}} (`{{STYLE_ID}}`)

{{STYLE_DESCRIPTION}}

Record: `templates/video/styles/catalog.json` (style `{{STYLE_ID}}`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** {{STYLE_PROMISE}}

### Category

`{{STYLE_CATEGORY}}` — {{STYLE_CATEGORY_LABEL}}

### Fixed invariants

{{INVARIANTS}}

### Craft grammar

- **Palette:** {{PALETTE}}
- **Typography:** {{TYPOGRAPHY}}
- **Motion:** {{MOTION_GRAMMAR}}
- **Camera:** {{CAMERA}}
- **Sound palette:** {{SOUND_PALETTE}}
- **Native moves:** {{NATIVE_MOVES}}

### Code-drawn production route

{{CODE_TECHNIQUE}}

- Status: `{{STYLE_STATUS}}`
- Needs image generation: `{{NEEDS_IMAGE_GENERATION}}`
- Demo / proof note: {{DEMO}}
- Renderer family: `{{RENDERER_FAMILY}}`

### Pitfalls

{{PITFALLS}}

### Sources

{{SOURCES}}

Thin generated skill: edit the style record or add a new one with `python3 tools/media-production/video_registry.py new-style <id>`, then run `validate` and `sync-skills`. Do not edit generated SKILL.md by hand. Treat other styles as references for grammar only; never copy a reference film's characters, story, shots, logos or protected assets.
