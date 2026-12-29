# Bringing an agent into Prompt Manager

Prompt Manager can create native agent profiles and discover filenames in approved local folders. It does not currently connect to OpenClaw, Hermes or an agent on another machine. Discovery alone does not establish an agent's identity, instructions, capabilities or permission to run it.

## Start in the interface

Start and wait for Prompt Manager as described in the [quick start](../README.md#quick-start), then open `/connect` on its local UI origin. Choose:

- **Create an agent** to save a native profile and open its Worlds profile. Creation does not start a run.
- **Import agent definition** to paste one definition or choose one or more Markdown/JSON files. Prompt Manager previews each name/description/instruction length, blocks duplicate names until you rename or remove an entry, and only then creates local profiles and `AGENT.md`. It never executes imported content.
- **Choose a folder** to inspect the installation owner's approved roots. Preview first; link remembers the whole root for your local operator. Unlink removes that preference, not the files.
- **Check compatibility** for OpenClaw, Hermes or another machine to copy a compatibility question for an agent you already use. Review and paste it yourself. Prompt Manager does not send it or connect to that runtime.
- **Explore a sample** for five simulated agents, or **Skip for now** to use the world without connecting anything.

Open a profile from **Profile** to review identity facts, tracked work, linked skills, context order, declared access and schedules, edit `AGENT.md` instructions, browse/edit agent text files or add a file, and adjust name, description, status, tags and world colors. The advanced editor remains one link away for richer file and raw-field actions.

One-time supporter contributions are optional and handled on Vrooli.com. Account shows the owner catalog's contribution offers without collecting payment locally. After a completed contribution, the hosted account summary reports a verified receipt so the supporter collection can be restored on that profile; contributions never grant credits or a subscription plan.

Folder discovery is disabled until the installation owner configures approved roots. A preview reports marker filenames and relative paths only. It does not read definitions. A missing or partial scan is not proof that no agents exist. The [folder adapter contract](../api/docs/agent-folders.md) describes permissions, limits, and revocation.

## Check a folder from the CLI

An independent local human with `prompt-manager:read` can list and preview approved roots. Link and unlink also require `prompt-manager:write`. The IDs below come from the output, not directory names. Preview output includes paths; review it before sharing.

```bash
prompt-manager agent-folder list --json
prompt-manager agent-folder preview ROOT_ID --json
prompt-manager agent-folder check ROOT_ID CANDIDATE_ID --json
```

`check` rescans the root and emits a path-free summary for one candidate if the scan is complete. It confirms a recognized marker filename at that location at the time of the check, not its contents, identity or runtime access. If the candidate moved or the scan is incomplete, preview again and investigate before making a claim. To remember or remove an entire approved root, the human operator can run:

```bash
prompt-manager agent-folder link ROOT_ID --json
prompt-manager agent-folder unlink ROOT_ID --json
```

Removing an approved root from server configuration revokes discovery. If it is later reapproved, an existing link can return unless it was unlinked first.

## Hand a read-only question to another agent

Use the compatibility note in `/connect` when the other agent is outside Prompt Manager. Share only what is needed; the note asks the agent to distinguish known facts from unknowns and omit secrets, paths, addresses, identifiers and conversation content. Its answer is a lead for human review, not evidence of an integration.

For a native Prompt Manager agent, the CLI can inspect an exact conversation destination without sending a message. Use the IDs offered by **Check with another agent** in the conversation. An agent needs its own authorized access; copying IDs does not grant it.

```bash
prompt-manager agent conversations AGENT_ID --team TEAM_ID --json
prompt-manager agent verify-conversation AGENT_ID --run RUN_ID --first-request FIRST_REQUEST_ID --team TEAM_ID --json
```

Omit `--team` in both commands for an independent agent. These commands return references, not transcript content. An empty `runId` means there is no confirmed run receipt; do not send a second start request to resolve it. Verification does not authorize a continuation. Agent Manager owns the run and transcript.
