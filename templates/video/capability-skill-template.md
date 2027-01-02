---
name: "{{SKILL_ID}}"
description: "{{DESCRIPTION}}"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: [{{TAGS}}]
  icon: "{{ICON}}"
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
## Video capability: {{NAME}}

{{DESCRIPTION}}

**Concern:** {{CONCERN}} — {{PURPOSE}}

Record: `templates/video/capabilities/{{CAPABILITY_ID}}.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set {{CAPABILITY_ID}}=<route>` overrides a route with a recorded choice.

**Use when:** {{WHEN_TO_USE}}

### Inputs and outputs

- **Inputs:** {{INPUTS}}
- **Outputs:** {{OUTPUTS}}

### Choose a route

{{ROUTES}}

**Selection:** {{SELECTION}}

### Working methods (strong defaults, not laws)

{{METHODS}}

### Quality signals

{{QUALITY_SIGNALS}}

### Failure modes

{{PITFALLS}}

### Extend this capability

{{EXTENSION_HOW}}

- Data paths: {{EXTENSION_PATHS}}
- Validate: `{{VALIDATE_COMMAND}}`

### Related skills

{{RELATED_SKILLS}}

### Sources

{{SOURCES}}
