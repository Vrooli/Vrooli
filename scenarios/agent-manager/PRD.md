# Product Requirements Document (PRD)

## 🎯 Overview
Purpose: Central orchestration and governance layer for running AI agents against codebases and declared browser/device capabilities in a controlled, reviewable, and extensible way. Creates reusable patterns for safe agent execution, policy enforcement, event tracking, and approval workflows without reimplementing surface-specific control.

Target users:
- Developers requiring safe multi-agent codebase operations
- Vrooli ecosystem scenarios (agent-inbox, app-issue-tracker, swarm-manager)
- CI/CD pipeline operators

Deployment surfaces: API, CLI, Web UI

Value proposition: Provides standardized, policy-driven agent execution management with built-in safety controls, event tracking, and approval workflows that other scenarios can leverage without reimplementing orchestration logic.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability
- [ ] OT-P0-001 | AgentProfile Management | Create and reconcile portable role-based agent profiles with runner-neutral controls and permission posture
- [ ] OT-P0-002 | Task Management | Implement CRUD operations for tasks with status tracking
- [ ] OT-P0-003 | Run Creation | Enable run creation with sandbox allocation and mode selection
- [ ] OT-P0-004 | Run Status Tracking | Track and update run status with timestamps
- [ ] OT-P0-005 | Sandbox Integration | Integrate with workspace-sandbox for isolated execution
- [ ] OT-P0-006 | Runner Adapter Interface | Define and implement runner adapter interface
- [ ] OT-P0-007 | Runner Execution | Execute agents via adapters with profile configurations
- [ ] OT-P0-008 | Event Streaming | Implement append-only event stream for run activities
- [ ] OT-P0-009 | Diff Collection | Generate and store diffs from sandbox changes
- [ ] OT-P0-010 | Basic Approval Flow | Support approve/reject workflows for runs
- [ ] OT-P0-011 | Health Check API | Provide health monitoring endpoint
- [ ] OT-P0-012 | Durable Run Analytics | The system shall retain durable invocation facts and provide typed historical run analytics with non-blocking event-capture observability
- [ ] OT-P0-013 | Attributable Conversation Recall | The system shall make imported runner conversations discoverable without a known run ID through privacy-aware API, CLI, UI, and Search Hub surfaces while preserving provenance, deletion, and useful lexical operation during semantic-resource degradation
- [ ] OT-P0-014 | Durable Plan-Family Supervision | When a plan family executes, Agent Manager shall durably supervise its cohort with bounded cursors, restart-safe parent parking and wake-up, authorized interventions, deterministic-first evaluation, and immutable governed policy evidence
- [ ] OT-P0-015 | Finite Investigations | Agent Manager shall accept caller-neutral, bounded investigation requests with explicit subject run IDs, persist one idempotent lifecycle, and return evidence-backed diagnosis, coverage, applicability, and diagnosis-only next actions
- [ ] OT-P0-016 | Usage Intelligence | Agent Manager shall forecast each provider subscription window from provider readings (used percent, reset, burn, projected exhaustion with a band, sustainable rate), attribute window consumption by session, run, profile, workload, model and runner with an explicit unattributed remainder, report capture coverage against the transcripts on disk, rank evidence-backed recommendations with estimated weekly quota savings, and compare quota per successful unit of work before and after a change (absorbs the retired Cost Tracking and Runner Metrics P2 targets; design in docs/concepts/USAGE-INTELLIGENCE.md)

### 🟠 P1 – Should have post-launch
- [ ] OT-P1-001 | Scope Locks | Implement path-scoped exclusive locks
- [ ] OT-P1-002 | Resource Limits | Add concurrent run limits and capacity tracking
- [ ] OT-P1-003 | Partial Approval | Enable selective file/hunk approval
- [ ] OT-P1-004 | Policy Engine | Build configurable policy system
- [ ] OT-P1-005 | Default Policies | Store default policies in agent profiles
- [ ] OT-P1-006 | Runner Capabilities | Query and track runner feature support
- [ ] OT-P1-007 | Real-time Events | Add WebSocket streaming for run events
- [ ] OT-P1-008 | Run Artifacts | Store and manage run-related artifacts
- [ ] OT-P1-009 | CLI Interface | Develop comprehensive command-line interface
- [ ] OT-P1-010 | Governed Browser and Device Runs | When an Agent Manager run selects a BAS or Device Control operation, Agent Manager should preserve and revalidate the owner-issued grant, exact browser session or device identity, lease, expiry, and revocation state. The run should retain owner evidence and require an independent typed postcondition before it reports success; missing, stale, or out-of-scope authority should fail closed.
- [ ] OT-P1-011 | Configurable Surface Routes and Comparable Outcomes | When a run selects an owner-declared browser or device route, Agent Manager should preserve the exact owner-issued operation grant and record the route, verified outcome, failure class, latency, action and inference counts, and measured usage; missing measurements should remain unknown. Run-scoped inference authority must be explicit and revocable, bound to the active run and Program Runtime binding, and constrain source, Gateway role, privacy/consent scope, expiry, and spend. Route comparisons should use frozen task cohorts and independent terminal assertions. AI Gateway retains model/provider selection, consent verification, locality enforcement, and billing; BAS and Device Control retain surface observations, actions, leases, and recovery.

### 🟢 P2 – Future / expansion
- [ ] OT-P2-001 | Multi-phase Runs | Support sequential agent prompts
- [ ] OT-P2-004 | Policy Templates | Create pre-built policy configurations
- [ ] OT-P2-005 | Webhook Notifications | Add external system notifications
- [ ] OT-P2-006 | Batch Operations | Enable multi-task batch management
- [ ] OT-P2-007 | UI Dashboard | Build web interface for management

## 🧱 Tech Direction Snapshot
Preferred stacks:
- Backend: Go with WebSocket support
- Frontend: React/Vite with TailwindCSS
- CLI: Go with Cobra/Viper

Preferred storage:
- SQLite (embedded, single-file) for all structured data
- Append-only event logs for audit trails

Integration strategy:
- Interface-based runner adapters
- workspace-sandbox for isolation
- WebSocket for real-time events

Non-goals:
- Building new runners
- Providing hardened security boundary
- Replacing git branching workflows

The browser/device capability boundary is owned by BAS and Device Control; AI Gateway owns inference source, privacy consent, locality, and usage; Program Runtime owns declared cross-scenario composition. Agent Manager owns outer-run selection, grants continuity, supervision, and outcome evidence. It does not implement a generic browser/device actuator or duplicate the owning loops.

## 🤝 Dependencies & Launch Plan
Required resources:
- workspace-sandbox scenario
- Runner resources (claude-code, codex, opencode)

Scenario dependencies:
- workspace-sandbox for isolation and diff management
- browser-automation-studio for browser-owned sessions, grants, navigation, and evidence
- device-control for device identity, capabilities, leases, actions, and evidence
- program-runtime for declared cross-scenario composition
- ai-gateway for provider-neutral inference routing, locality, privacy consent, and usage

Operational risks:
- Sandbox API availability
- Runner process stability
- Event log growth

Launch sequencing:
1. Alpha: P0 features with claude-code
2. Beta: P1 features with all runners
3. GA: After UI and stability validation

## 🎨 UX & Branding
User experience:
- CLI-first interface with JSON output
- WebSocket streaming for real-time updates
- REST API for all operations
- Clear status messaging

Visual design:
- CLI with clear status indicators
- Dashboard following Vrooli patterns
- Emphasis on safety and control

Accessibility:
- WCAG 2.1 AA compliance for UI
- CLI color schemes for color blindness
- Clear status messages for automation
