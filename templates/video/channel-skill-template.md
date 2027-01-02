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
## Reference channel: {{CHANNEL_NAME}} (`{{CHANNEL_ID}}`)

{{PROMISE}}

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/{{CHANNEL_ID}}.json`
- Kind: `{{KIND}}`
- Reference: {{URL}}
- Audience: {{AUDIENCE}}
- Typical runtime: {{RUNTIME}}

**Use when:** {{PROMISE}}

### How the channel works (decomposed)

- **Topic selection:** {{TOPIC_SELECTION}}
- **Narrative:** {{NARRATIVE}}
- **Audio and voice:** {{AUDIO}}
- **Visual grammar:** {{VISUAL_GRAMMAR}}
- **Pacing:** {{PACING}}
- **Packaging (titles / thumbnails / series):** {{PACKAGING}}

### Signature devices to remix

{{SIGNATURE_DEVICES}}

### Do not copy

{{COPY_WITHOUT}}

### Routes in our own library that carry the mechanism

- Formats: {{FORMATS}}
- Code-drawn styles: {{STYLES}}
- Capabilities: {{CAPABILITIES}}
- Technology adapters: {{ADAPTERS}}

### Sources

{{SOURCES}}

Thin generated skill: edit the channel record in `templates/video/channels/` or add a new one, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. Do not edit generated SKILL.md by hand.
