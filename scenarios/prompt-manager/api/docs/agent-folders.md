# Local folder adapter v1

Set `PROMPT_MANAGER_AGENT_ROOTS` to a platform path list of absolute directories on the API host. Leave it empty to disable discovery. Only approve paths whose names and matching relative paths may be seen by **every authorized local operator**. Keep runtime data separate. Root paths, relative paths and duplicate cleaned entries are ignored. Remove a path from configuration and reload the API to revoke access. Reapproving the same path restores existing links unless the operator unlinked first.

The adapter requires a verified independent local human with `prompt-manager:read`. Link and unlink also require `prompt-manager:write`. Desktop personal-local credentials work without a hosted account. Configured paths never come from requests.

- `GET /api/v1/agent-folders` lists basenames, opaque IDs and operator-specific link state. It does no discovery.
- `POST /api/v1/agent-folders/preview` accepts JSON `{"id":"<root ID>"}`. Each directory containing a regular `agent.json` or `AGENT.md` is one candidate, with the former preferred. Names come from directories. Content and validity are unknown. Same-name candidates remain separate and duplicates counts additional occurrences, ignoring case. Symlinks, .git and node_modules are skipped. Missing or inaccessible roots return missing. An incomplete walk, including exceeding depth 16 or 10,000 entries, returns partial.
- `POST /api/v1/agent-folders/link` takes the same body, rescans and requires a complete nonempty result. It stores only an empty runtime marker for that operator and path. The link follows the whole path on demand. Preview again to refresh. A moved candidate gets a new ID. Replacing content at the same path retains the ID. IDs are scoped to the installation and operator. Candidate IDs identify the cleaned absolute directory across overlapping approvals. Count unique IDs across previews. Each root retains its own relative paths and link state. Refresh old previews after upgrading from root-relative candidate IDs. Stored folder links are unchanged.
- `POST /api/v1/agent-folders/unlink` takes the same body and removes the marker even when the source is offline.

This version supports metadata discovery only. It cannot read bodies, execute, import, observe runs, chat or edit. A link is a preference and grants no access.
