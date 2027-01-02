const e=`# Quickstart — Audio Tools

Start the existing Audio Tools development surfaces through the lifecycle.
Setup time depends on builds and selected resources; starting the UI is not a
voice-latency or hosted-delivery qualification. A usable local, BYOK or owned
route needs its own capabilities and configuration; owned delivery is currently
an implementation target, not a working fallback.

## Prerequisites

- **Vrooli CLI** installed and on \`PATH\`
- **Go** matching the versions declared in \`api/go.mod\` and \`cli/go.mod\`
- **Node 20+ and pnpm 9+** for the UI bundle

If \`vrooli\` is not on your \`PATH\`, run \`make setup\` from the workspace
root (\`../..\` from the scenario directory) once.

## 1 — Setup

From this scenario's directory:

\`\`\`bash
make setup
\`\`\`

The setup plan is declared in [\`.vrooli/service.json\`](../.vrooli/service.json). See
[The Declared Scenario](../../../docs/architecture/the-declared-scenario.md) for
the shared lifecycle contract.

Use setup for a fresh scaffold or when the lifecycle or dependency gateway
reports that setup is needed.

## 2 — Start

\`\`\`bash
make start
\`\`\`

This starts the API/UI and manages dependencies according to their declared
startup policy; optional resources can remain unavailable. Components and ports follow [\`.vrooli/service.json\`](../.vrooli/service.json); see
[The Declared Scenario](../../../docs/architecture/the-declared-scenario.md) for the shared
lifecycle contract.

## 3 — Open

\`\`\`bash
make open
\`\`\`

Or check the URL directly:

\`\`\`bash
vrooli scenario port audio-tools UI_PORT
\`\`\`

You should see the Dictation Studio and provider status surfaces using the
local SQLite store.

### Try a personal spelling without a microphone

Open the dictation workspace and add \`GitHub\` to **Dictionary** on its own line.
Keep the dictionary and **Keep tidy-up on** enabled. Type \`Open git hub.\` in
**Your words**. Review the suggested replacement, apply it, then choose
**Undo formatting** to restore the original spacing and spelling.

Add \`OpenAI\` on another line and type \`Ask open ai about git hub.\` The first
suggestion changes only \`open ai\`. After approval, review \`git hub\` separately.
**Undo formatting** restores the draft from before the sequence. Overlapping
terms and repeated corrections are left for manual review.

For a technical spelling, open **Dictionary** and **Add a pronunciation**.
Enter \`C plus plus\` under **As heard** and \`C++\` under **Preferred spelling**.
Choose **Add to list**. Repeat for \`node jay ess\` and \`Node.js\`, then choose
**Save in this browser**. Type \`Do not replace C plus plus with node jay ess.\`
Review the two changes in order. These pairs match the exact capitalization
you entered and stay out of recognition prompts. They also work for names
such as \`.NET\`, \`F#\`, \`OAuth2\` and \`GPT-4\`.

Mixed-case terms also work as one word, such as \`github\`. A conflicting entry
such as \`Git Hub\` prevents a suggestion for the spaced form. A bare acronym
such as \`REST\` won't trigger a replacement in “They should rest.” Dictionary
hints can still affect recognition during recording. Pause the dictionary
when dictating unrelated material.

## 4 — Talk to the API

Through the scenario CLI (preferred — uses the resolved port and token
automatically):

\`\`\`bash
audio-tools status
audio-tools diagnostics run
audio-tools health show
\`\`\`

Or directly via HTTP:

\`\`\`bash
API_PORT=$(vrooli scenario port audio-tools API_PORT)
curl -s "http://localhost:\${API_PORT}/health"
\`\`\`

## 5 — Run the tests

Run the full suite for scaffold validation or when your change warrants it.
For a focused change, select the relevant phases with
\`vrooli scenario test <name> --phases <relevant-phases>\`.

\`\`\`bash
make test
\`\`\`

This runs the scenario test lifecycle. The current phase list and
coverage expectations live in \`.vrooli/testing.json\`,
\`.github/workflows/test.yml\`, and [\`internal/TESTING.md\`](internal/TESTING.md).

## Common follow-up commands

| Command | What it does |
|---|---|
| \`make logs\` | Tail API + UI logs (or \`vrooli scenario logs\`) |
| \`make status\` | Show running surfaces and their ports |
| \`make stop\` | Shut everything down cleanly |
| \`make restart\` | \`stop\` then \`start\` (preferred over manually restarting individual surfaces) |

For scenario-specific commands beyond the lifecycle, use the scenario
CLI (\`audio-tools --help\`) — see
[\`reference/cli-commands.md\`](reference/cli-commands.md).

## Troubleshooting

If anything misbehaves on first boot, check
[\`guides/troubleshooting.md\`](guides/troubleshooting.md). The most
common first-time issues are:

- A previous scenario instance still holding ports — \`make restart\`
- Stale build artifacts after editing source — \`make setup\` rebuilds
- Missing \`vrooli\` CLI — run workspace-root \`make setup\`

## Next steps

- Read [\`START-HERE.md\`](START-HERE.md) before implementing product
  behavior. It owns the first-session workflow after generation.
- Read [\`concepts/ARCHITECTURE.md\`](concepts/ARCHITECTURE.md) for the
  mental model: three surfaces, proto bridge, layered API, where to
  add code.
- Read [\`internal/TESTING.md\`](internal/TESTING.md) before writing
  your first non-trivial test.
- Read the current \`portable-voice-v2\` PRD and its requirements before changes.
  Regenerate authorized product-contract changes through \`prd-authoring\` and
  Business Health with a preview; preserve stable IDs and existing evidence.
- Append a one-line entry to [\`internal/PROGRESS.md\`](internal/PROGRESS.md)
  whenever you land work, so future agents can replay the lifecycle.
`;export{e as default};
