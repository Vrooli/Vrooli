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
## Production kit: {{KIT_NAME}} (`{{KIT_ID}}`)

{{PROMISE}}

A **production kit** is the working environment for a class of film: the technology adapters, formats, code-drawn styles, capabilities and tools that a producer needs, plus the research that grounds the class. Choose a kit at commission time, then make the normal capability/format/style decisions inside it. A kit is a launchpad, not a ceiling: substitute any qualified route and add a record when a recurring need is missing.

- Record: `templates/video/kits/{{KIT_ID}}.json`
- Kind: `{{KIND}}`
- Audience / destination: {{AUDIENCE}}
- Objective: {{OBJECTIVE}}
- Typical runtime: {{RUNTIME}}

**Use when:** {{PROMISE}}

### Environment (what the kit puts in front of the producer)

- **Technology adapters:** {{ADAPTERS}}
- **Formats:** {{FORMATS}}
- **Code-drawn styles:** {{STYLES}}
- **Capabilities:** {{CAPABILITIES}}
- **Tools / entrypoints:** {{TOOLS}}

### Prerequisites and honest limits

{{PREREQUISITES}}

### Research that grounds the kit

{{RESEARCH}}

### Production loop

1. Resolve audience, destination, promise and success metric for the one film.
2. Pick or confirm the format and style inside the kit; write the brief and beat map before generating assets.
3. Verify factual claims and rights before capture/render (see the capability routes the kit names).
4. Produce, review at delivery size (muted / phone / sound), and repair verified defects.
5. Register the exact master with provenance, package the title/thumbnail, and record outcomes.

### Evidence

{{EVIDENCE}}

### Failure modes

{{FAILURE_MODES}}

### Sources

{{SOURCES}}

Thin generated skill: edit the kit record in `templates/video/kits/` or add a new one, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. Do not edit generated SKILL.md by hand.
