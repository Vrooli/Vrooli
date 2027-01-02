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
  createdAt: "{{DATE}}"
  updatedAt: "{{DATE}}"
  requires:
    scenarios: [{{REQUIRES_SCENARIOS}}]
    commands: [{{REQUIRES_COMMANDS}}]
  origin:
    kind: "authored"
---
## Practice focus: {{SKILL_NAME}}

{{SKILL_DESCRIPTION}} Read the source record at `templates/video/formats/{{FORMAT_ID}}.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** {{USE_WHEN}}

### Format contract

| Field | Value |
|---|---|
| Category | `{{CATEGORY}}` |
| Promise | {{PROMISE}} |
| Runtime | {{RUNTIME}} s |
| Aspect | {{ASPECT}} |
| Channels | {{CHANNELS}} |
| Evidence grade | `{{EVIDENCE}}` |

### Hook and structure

Open in `{{HOOK_FIRST}}` s using **{{HOOK_ARCHETYPE}}**: {{HOOK_GUIDANCE}}

{{STRUCTURE}}

### Craft decisions

- **Picture:** {{VISUAL_GRAMMAR}}
- **Type:** {{TYPOGRAPHY}}
- **Motion:** {{MOTION}}
- **Sound:** {{SOUND}}

Design aesthetics to pair or vary: {{AESTHETICS}}. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

{{QUALITY_RULES}}

### Production loop

{{WORKFLOW}}

### Disclosure and rights

{{DISCLOSURE}}

### Failure modes

{{FAILURE_MODES}}

### Where the evidence lives

{{SOURCES}}

Technology routes to consider: {{TECHNOLOGIES}}. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.
