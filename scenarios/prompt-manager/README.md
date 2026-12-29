# Prompt Manager

**Skills + Agents + Teams** management system for Vrooli, providing reusable AI skills, agent coordination, and markdown-based skill references with a connected Agent Worlds interface. Prompt-manager also documents a proposed **Actions** layer for typed executable wrappers over Vrooli-controlled CLI operations.

## Features

- **Skills Management**: Full CRUD, versioning, AI search, and pack organization (core/local/drafts)
- **Agents**: Entities with appearance, AGENT.md + agent files, capabilities, connectors, and heartbeat
- **Teams**: Organizational units with roles, members, org chart, and shared docs
- **Agent Worlds**: a full-bleed connected archipelago of illustrated islands (up to five agents each, with four distinct meadow terrains plus orbit, mirrored/scaled variants and themed bridges), six clickable destination buildings, roster rail, selected-agent card, Places menu, persisted seat placement across reloads, a first-run five-agent sample and local customization/supporter UX — no WebGL or 3D runtime
- **Worlds workspace**: full-page routes for World, Chats, Activity, Teams, Tasks, Profile, Account, Connect, Library and Settings, with the active world palette carried by every page, dialog and chat component; Teams shows the manager hierarchy, creates standing teams, manages members, roles, status, coordination/lead, concurrency, reporting lines, managed teams and briefs/tasks, Personal Tasks supports blockers, outcomes, acceptance and reopen, and Settings includes Display, Attention, Sources, Automation, Privacy, Usage and Advanced diagnostics, while Library browses the live skill catalog with folder/tag/pin filters, provenance badges and local prompt templates
- **Onboarding and external agents**: Connect discovers approved folders, previews compatibility for OpenClaw/Hermes/other machines, creates local agents, imports one or many portable Markdown/JSON definitions with duplicate review into local profiles and `AGENT.md`, and opens a simulated sample world
- **Multiple Interfaces**: Web UI, Connect API, and command-line tool
- **Text-Only Skills**: Agents and teams reference skills directly in markdown
- **Relations**: Team-member memberships
- **Actions (Proposed)**: Typed execution wrappers that let agents discover and run deterministic Vrooli-controlled CLI operations

## Quick start

From the Vrooli checkout, start the local scenario and find its web interface.

```bash
vrooli scenario start prompt-manager
vrooli scenario wait prompt-manager
printf 'http://localhost:%s/world\n' "$(vrooli scenario port prompt-manager UI_PORT)"
```

The world opens independently of the editor. The shared header keeps six primary destinations (**World**, **Chats**, **Activity**, **Teams**, **Tasks**, **Library**) and puts **Profile**, **Connect**, **Settings** and **Help** under **More**; the bell opens Attention and the account button opens the local profile or Vrooli account page. On a phone the bottom bar keeps **World**, **Chats**, **Activity**, **Tasks** and **More**, where Teams, Library and the other secondary destinations live. Open **Library** for a two-column catalog and compose layout: browse the live skill catalog with folder filters, tag filtering, pinned skills, local search, provenance/third-party badges and bounded paging (24 at a time), create a **New skill** or open the **Topic skill wizard**, and preview and save local prompt templates beside it. Skill links open the Worlds skill editor with its cross-reference, lineage, graph and chat overlays.

In **Chats**, open **Threads** to switch or start chats, name a thread on this device, and export the current thread as JSON. Removing a saved local thread forgets only this browser's shortcut; server transcripts remain unchanged. Chats, Activity, Teams, Tasks, Profile, Account and Settings are full routes (`/chats`, `/activity`, `/teams`, `/tasks`, `/profile`, `/account`, `/settings`), not dialogs over the world; detail workspaces (`/skills/:skillId`, `/agents/:agentId`, `/runs/:runId`, `/topics/*`, `/actions/*`) also render inside the shared Worlds shell. The world canvas is not mounted on those routes, so opening a conversation or report does not pay the world chunk or web fonts again. Choose **Start in chats** in Settings to open `/` directly into Chats; **Customize worlds** opens the world picker, skins, dances and objects. Personal tasks are stored in this browser profile; team work stays on the team's task board. A task created from a world selection or a chat reply records its origin link back to that agent or conversation. The active Meadow/Starfall/Honeywood palette follows every route and dialog. Activity reads the same observed run records as the run report: the selected run shows status, elapsed time, reported model, tokens, output excerpt, timeline events and reported files, while Recent work filters loaded runs in pages of six before expanding. Open an agent **Profile** to review identity facts, tracked work and linked skills, inspect assembled context order, declared access and schedules, edit `AGENT.md` instructions, browse and edit agent files or create a new text file, and update display name, description, status, tags and world colors. The **Agent workspace** opens prompt editing, richer file actions and chat in the shared Worlds shell. Run **Execution history** opens the Worlds run detail page, and **Advanced graph** opens the Worlds graph explorer; topic and action editors also resolve inside Worlds cards.

Open `/world` to see the connected archipelago. Each island seats up to five agents; additional agents fill existing islands before a new connected island is added, and members of the same team prefer vacancies on their team's island so neighborhoods stay together. Meadow worlds cycle four distinct island terrains (meadow, pond dock, lookout waterfall, terraced garden) and Starfall Station cycles three orbit terrains (station, observatory, rocket pad); island artwork also alternates mirroring and quiet scale variants, landmarks mirror with their island art, and seat placement persists per profile across reloads. Meadow and Honeywood support real light and night-time appearances (dark mode adds stars, moon, darkened islands and glowing lanterns), with optional **Sunset** mode that uses the browser's local location to follow the actual local sunrise and sunset; Starfall Station is always night because it is in space and offers no light mode. Water worlds occasionally show fish, dolphins and whales swimming in open water, with the cooler visitors rarer; bunnies and foxes stay on their own island while space visitors remain free to float. Each world hides a small secret object that opens its own mini-game (Firefly Echo, Constellation Match or Honeycomb Hunt). Search or filter the roster, select an agent for Chat, Say hi, Watch run, Profile, History or Assign task, or use **Places** for the conventional destinations. The focus bar jumps between islands, the minimap scrubs the camera, roster searches and filters frame only the matching districts, and **Walk** moves an explorer with WASD/arrows or a ground tap; pressing `E` near an agent says hello. Drag pans, scroll/pinch zooms around the pointer, and the toolbar rotates, recenters and shows all islands. **Customize** switches between Meadow Isles, Starfall Station and the supporter-preview Honeywood world, and adjusts skins, dances and objects. **Support the project** explains optional support and links to Account for plans, receipts and restoration. Island seats stay put during filtering and live updates; no payment is collected from the preview.

Open **Teams** to see the organization grouped by standing, supervision, finite delivery and other teams, including mapped manager relationships, member counts, executing runs and concurrency limits. Create a standing team, then select a team to review its brief, edit the mission, purpose and lifetime, add or remove members, edit member roles and status, define team roles, choose coordination pattern/lead/concurrency/scheduling, maintain member reporting lines and explicit managed teams, open member profiles or chats, follow active work and manage its shared tasks (add, status, assignee, priority, notes and delete). The team surface also has native **Files**, **Prompts** (prompt matrix) and **Activity** (handoffs, drag-and-drop task board and knowledge log) views; the previous separate full team workspace shell has been retired. On phones Teams stays in **More**.

**Settings → Sources** lists approved read-only folders and their link state plus the compatibility-only external runtimes. **Settings → Advanced** shows browser storage use, keyboard shortcuts, a reset for display preferences only, and the local support report. **Settings → Automation** summarizes agent and run activity, shows heartbeat control policy and non-active team overrides, and lets a verified operator confirm a global pause or resume without deleting schedules.

Page surfaces share a quiet paper system: thin semantic edges, soft lifted shadows, readable two-column layouts where work and supporting panels pair (Library, Account, Activity, Team detail), and wider catalog grids on desktop; the illustrated world canvas keeps its playful landmarks as compact glowing markers whose labels appear on hover or focus, while agent labels stay hidden until hover/focus/press so a focused island stays calm.

Pending Attention requests appear as foxes in Meadow/Honeywood or badge-carrying visitors in Starfall Station. Foxes chase bunnies down to two; answers observed while the world is open bring two back up to twelve. Visitors sometimes zap a cosmetic shield down to ten; answers restore thirty up to full. Ambient bunnies and peaceful visitors keep the world alive without requests. Responses and receipts stay in Notification Hub. Settings → Display has **Appearance** (light, dark, real-life sunset or system; space worlds stay night), **Gentle mode**, **Pause world effects**, **Agent motion**, **Reduce motion**, **High contrast**, **Keyboard hints** and **Start in chats**; the selected island actor uses the Rive portrait while reduced motion, hidden tabs and dialogs pause motion. See `docs/concepts/WORLD-HUD.md` for every control.

**Tasks** loads one team board at a time. Choose a team and open a task to focus its card. **Activity** lists heartbeat runs, 25 at a time. Choose **Load older runs** to extend the search. Search and status filters cover the records already loaded. Select a run to see the reply selected by Agent Manager, any reported file changes, errors and usage. Missing measurements stay unknown. An estimated cost is not a charge or an acceptance receipt. Use **Activity** inside the report to return to the filtered list. The history icon opens the run editor directly.

Recent work filters loaded runs by search, team and status; agent names and team names are searchable.

Open **Timeline** to compare start and end times with events retained by Agent Manager. Pages show up to 25 events. Missing sequence numbers flag an incomplete history. An artifact path records what the runner reported. It does not establish that the file still exists or that anyone accepted the result. **Execution history → Events** shows details and lets you search or export loaded events. Choose **Load more events** to include the next page.

Use **Back to report** or browser Back to return from execution history. Reloading an open report in the same tab checks the local profile and fetches that run again. The navigation entry stores the profile scope and destination. Search terms, loaded pages, filters and report contents are transient. Closing Activity clears the destination. A different operator starts at the world.

Open **Chats**, search by name, then check the team under the agent's name. The same agent can work for several teams. Type your first message and send it to start work. Use **Threads → New chat** or the shelf's **New** action for a separate topic with the same agent. Selecting a thread checks its destination before loading replies. If delivery is unconfirmed, resolve that message first. The conversation inspector shows run progress, profile/context links and **Account and plan**; returning from Account restores the same conversation and its browser draft.

A new chat uses the agent’s instructions and the selected team’s constraints. Automatic assignments, inbox processing and recent team history stay with the heartbeat. The agent can look up a relevant decision when needed.

To name an accepted conversation, open **Threads**, enter a name and choose **Save**. Clear the field and save to remove it. Search earlier threads by name or ID within that agent and team. Names stay in this browser profile and do not appear in server history or CLI output.

Pin and archive organize local shortcuts. A new thread keeps the earlier run and its draft available. Drafts stay in this browser tab. A shared browser profile can expose local chats to other people using it. The server index contains references for verified operators. Legacy and local-only chats need their original browser records.

### Bring an agent into the workspace

For a walkthrough of local setup and read-only handoffs, see [Bringing an agent into Prompt Manager](docs/agent-onboarding.md).

Choose **Connect** from the sidebar, **More** or World Settings. Open `/connect` directly to start with a sample, import or create a local profile, or review a folder. **Explore a sample** opens `/world?sample=1` with five simulated agents and illustrative activity; choose **Exit sample** to return. **Import agent definition** parses one pasted definition or multiple selected Markdown/JSON files locally, previews every name/description/instructions entry, flags and blocks duplicate names, allows removing entries or fixing names, then creates local agent profiles and saves `AGENT.md`; it never executes the source. **Create an agent** saves a native profile and opens the Worlds agent profile. Neither starts a run.

Open **Tasks** to manage local personal work with filters, blockers, outcomes, acceptance and reopen, or switch to a team board. Personal work and team work keep separate owners and origin links.

Open **Account** to see the plan, subscription state and credit balance after linking a Vrooli account, review current plan offers and optional one-time support offers from the owner catalog, and follow links for billing, receipts, cancellation and plan comparison on Vrooli.com. Checkout and payment forms stay on Vrooli.com. The supporter collection unlocks with an active Vrooli plan, a verified completed supporter contribution receipt, or a supporter grant on the connected account. `GET /api/v1/account/plans` returns the owner-backed subscription projection plus `supporterPlans` and resolved checkout review links when the billing authority is configured; otherwise it reports unavailable.

**Choose a folder** lists sources approved by the installation owner. Preview a folder and check the relative paths, especially when names repeat. **Link folder** remembers the entire folder for your local operator. Return here to refresh the list or remove the link, including while the folder is offline. Files stay in place. Folder discovery only checks names and paths. It cannot verify instructions, start chats, run tools or edit files.

The owner configures `PROMPT_MANAGER_AGENT_ROOTS` on the API host. Only include directories whose matching paths may be visible to all authorized local operators. Discovery defaults to off. See the [folder adapter contract](api/docs/agent-folders.md) for permissions and limits. A human operator can use the following commands with a root ID from the list.

```bash
prompt-manager agent-folder list --json
prompt-manager agent-folder preview ROOT_ID --json
prompt-manager agent-folder link ROOT_ID --json
prompt-manager agent-folder unlink ROOT_ID --json
```

### World display preferences from the CLI

The same WorldService config used by Settings is available to operators and agents.

```bash
prompt-manager world config --json
prompt-manager world update --ambient-life=off --json
```

Ambient life only controls decorative wildlife, chases and reactions; real work state, conversations and Attention requests remain visible when it is off.

### Check your Vrooli plan

On a registered installation, open **Account** from Settings or the header and choose **Sign in to Vrooli** as a verified local operator. Choose **Continue in browser**. Check the account, installation, Prompt Manager name and eight-character request reference before approving. Return to Account to see your plan, subscription status and balance. Use **Refresh account** if the result is still pending.

From an active chat in Chats, choose **Account and plan** in the conversation inspector; from the world, open **Account** from the header or Settings. Leave the original tab open. After browser approval, choose **Return to <agent>** or **Back to chat** to resume the same conversation and its browser draft. If the operator or thread changes, choose a conversation from **All chats** instead.

Access lasts one hour and cannot spend credits. **Disconnect** ends this installation’s account access for your local operator. Your subscription, active work and external provider billing stay separate. Local features remain available without connecting.

Installation owners need server authentication, an independent human with `prompt-manager:write`, and a registered HTTPS origin. Set `PROMPT_MANAGER_HOSTED_ORIGIN` to that exact origin, `LPBS_URL` to the HTTPS account authority origin and `PROMPT_MANAGER_HOSTED_ACCOUNT_SOURCE` to the registered `prompt-manager-<installation>` source. The authority maps that source to a tenant and installation in `LPBS_HOSTED_INSTALLATIONS`. Provision its scoped hosted-account credential through the credential authority. Keep credentials out of browser settings. The fixed workspace is `prompt-manager`. Unconfigured installs leave the account endpoint disabled.

### Give another agent a read-only check

Use **Check with another agent** in a conversation to copy a command with its exact IDs. An agent with the appropriate existing access can use the CLI to list references and check one without sending a message. Replace the placeholders with the IDs returned by the server. Omit both `--team` flags for an independent agent.

```bash
prompt-manager agent conversations AGENT_ID --team TEAM_ID --json
prompt-manager agent verify-conversation AGENT_ID --run RUN_ID --first-request FIRST_REQUEST_ID --team TEAM_ID --json
```

An empty `runId` means the server has no confirmed run receipt. Do not send a second start request to find out what happened. A verified destination does not grant permission to continue the run. Agent Manager owns run admission and the transcript. The generated Connect method `HeartbeatService.ListConversationThreads` returns references for one exact membership.

### Authentication and local access

Prompt Manager mirrors Web Console's declared authentication profile in `.vrooli/service.json`. The API composes the control plane's `scenario-authenticator` audience (`scenario-authenticator:prompt-manager`), managed Cloudflare Access, and the runtime-owned personal-local renderer session for desktop bundles. The audience is registered in `scenario-authenticator`'s `VROOLI_AUTH_RESOURCE_AUDIENCES`. Requests without a credential still receive a scoped local device profile so browsing, local agents and chats work without a Vrooli account; verified operators receive the operator profile and capability checks apply to writes such as folder linking. Malformed or expired credentials fail closed rather than falling back to another operator.

The account page and chat return path share the same hosted-account controller (`createHostedAccount` from api-base) and the read-only, one-hour connection. `.vrooli/monetization.json` declares Prompt Manager as a meter-only, entitlement-free business-suite app with no client-side paid gates, so the shared monetization conformance and meter-inventory tooling cover it without any new charging path.

## Architecture

```
┌─────────────────────────────────────────────────────────┐
│                    prompt-manager                        │
├─────────────┬─────────────┬─────────────┬───────────────┤
│   Skills    │   Agents    │   Teams     │   Actions*    │
│ (judgment)  │  (souls)    │  (roles)    │ (execution)   │
└─────────────┴─────────────┴─────────────┴───────────────┘
                            │
            ┌───────────────┼───────────────┐
            ▼               ▼               ▼
      File Store        SQLite         Qdrant
      (entities)      (metrics)       (vectors)
```

`*` Actions are proposed and documented before implementation. See `docs/concepts/ACTIONS.md`.

### Components

- **Go API Server** (port allocated by lifecycle): Connect-RPC backend with skills, agents, and teams management
- **React UI** (port allocated by lifecycle): Web interface with World, Chats, Activity, Tasks, Profile, Connect, Library and Settings routes
- **Go CLI**: Command-line tool for quick operations
- **File-based Store**: Primary entity storage (store/skills/, store/agents/, store/teams/)
- **SQLite**: Embedded storage for tags, metrics, and test history
- **Qdrant** (optional): Vector database for semantic search

### Storage Structure

```
store/
├── skills/packs/
│   ├── core/           # System skills
│   ├── local/          # User-created skills
│   └── drafts/         # Work-in-progress
├── agents/             # Agent entities
├── teams/              # Team entities with roles
├── relations/          # Team-member mappings
└── indexes/            # Generated lookup indexes
```

The planned Actions store will follow the same per-entity, schema-validated posture as skills, agents, and teams once implemented.

## API Endpoints

Stable domains use generated Connect services under
`/vrooli.prompt_manager.v1.<domain>.<Service>/<Method>`:

- `SkillsService`, `ActionsService`, and `TagsService` own authored capability state.
- `SearchService`, `AISearchService`, and `DiscoveryService` own deterministic, semantic, and composed discovery.
- `AgentsService` and `TeamsService` own identity, membership, team structure, files, roles, and exchange.
- `TopicsService`, `TemplatesService`, and `MetadataService` own supporting taxonomy, templates, and link metadata.
- `WorldService` owns display preferences and the server-streamed run/heartbeat feed; the illustrated `/world` route reads the shared roster and running-heartbeat owner (`docs/concepts/WORLD-ARCHITECTURE.md`).

Use the generated Go/TypeScript clients or the CLI instead of constructing
service URLs by hand. REST remains only for domains still listed in
[`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md#baseline-rest-route-inventory).

### Search & Discovery
- `SearchService.SearchSkills` - Full-text search
- `AISearchService.SearchSkills` - Vector similarity search
- `DiscoveryService.Discover` - Budgeted capability discovery

## CLI Commands

```bash
# Status and health
prompt-manager status

# Skill operations
prompt-manager skill list [--folder=core|local|drafts] [--tag=TAG]
prompt-manager skill show <id>
prompt-manager skill add <name> [--folder=local] [--tags=...]
prompt-manager skill update <id> [--name=...] [--tags=...]
prompt-manager skill delete <id> [--force]
prompt-manager skill read <id>                  # Read and record usage
prompt-manager skill versions <id>               # View version history
prompt-manager skill revert <id> <version>       # Revert to version

# Agent operations
prompt-manager agent list
prompt-manager agent show <id>
prompt-manager agent create <name> [--body-color=...]
prompt-manager agent update <id> [--name=...]
prompt-manager agent delete <id> [--force]
prompt-manager agent run-task <run-id>... [--json] # Read task details for one or more saved runs

# Search
prompt-manager search <query> [--folder=...] [--tag=...]

# Tag operations
prompt-manager tag list
prompt-manager tag create <name> [--color=...]

```

## Configuration

### App Configuration
Located in `api/internal/<domain>/configuration/app-config.json`:
- Port settings
- SQLite override hooks
- Feature toggles
- UI preferences
- Resource limits

### Campaign Templates
Located in `api/internal/<domain>/configuration/campaign-templates.json`:
- Pre-configured campaign types
- Color and icon schemes
- Quick setup options

## Development

### Prerequisites
- Go 1.21+
- Node.js 16+
- (Optional) Qdrant, Ollama

### Setup
```bash
# API Server
cd api
go run main.go

# UI Development
cd ui  
npm install
npm start

# CLI installation is handled by the control plane from the declared Go module.
```

### Testing
```bash
# Validation
bash deployment/validate.sh

# Integration tests
# (Test specification in scenario-test.yaml)
```

## Resource Requirements

- **Memory**: ~200MB
- **Storage**: ~50MB initial + data growth
- **CPU**: Minimal (1 core sufficient)
- **Network**: Ports allocated dynamically by lifecycle system

## Optional Enhancements

### Semantic Search (requires Qdrant)
- Vector embeddings for skill content
- Similarity-based discovery
- Related skill suggestions

## Use Cases

- **Agent Swarms**: Coordinate teams of agents (Debug, Feature, QA, Refactor) that analyze codebases and produce plans
- **Staging Plans via Swarm Manager**: Teams deposit their plans as backlog items into the `swarm-manager` scenario, where operators review and refine them with the Idea Agent before execution
- **Skill Libraries**: Build reusable AI capabilities with versioning and search
- **Team Coordination**: Organize agents into teams with shared context and roles
- **Developers**: Debug patterns, code review templates, architecture decisions
- **Designers**: UX research methods, design system components, user journey analysis

## Data Flow

```
CLI/UI → Go API → File Store (skills, agents, teams)
                → SQLite (tags, metrics)
                → Qdrant (embeddings)
```

All interfaces interact through the central Go API server, ensuring consistent data handling and business logic. The Worlds shell reads the team/agent roster and running-heartbeat status; see docs/concepts/WORLD-ARCHITECTURE.md.
