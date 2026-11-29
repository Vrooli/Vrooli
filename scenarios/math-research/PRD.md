# Product Requirements Document (PRD)

## 🎯 Overview

**Purpose.** Math Research lets an agent or program start from a sourced mathematical problem and recover either a reusable Lean proof or a checkpoint. Operators and calling scenarios use the CLI and Connect API. The scenario is an interface enabler for [I1, capability compounding](../../docs/director-swarm/strategy/OBJECTIVES.md). Director Swarm and Scenario QA own that objective.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability

- [ ] OT-P0-001 | Replay a proof against the registered statement | When a caller submits a proof term for a registered target, the scenario shall check the term in a fresh offline worker and retain a receipt that binds the unchanged target, proof, and checker environment.
- [ ] OT-P0-002 | Resume a bounded attempt | When an attempt has a saved checkpoint, the next attempt shall receive the original target and the selected checkpoint and preserve the predecessor.
- [ ] OT-P0-003 | Check a complete research result | The scenario shall replay the full conjecture proof and the Euclid pilot and reject an unfinished draft and a proof of a weaker statement.

### 🟠 P1 – Should have post-launch

The first release covers the local proof and checkpoint workflow.

### 🟢 P2 – Future / expansion

Later integrations can import catalog records and prepare reviewed local exports.

## 🧱 Tech Direction Snapshot

**Preferred stack.** A headless Go service owns immutable SQLite problem, attempt, and receipt records. Connect exposes typed operations and the CLI uses the same operations. The proof checker compiles against a version-pinned Lean and Mathlib environment. Its receipt gives future callers a reusable proof verification operation.

## 🤝 Dependencies & Launch Plan

- Provision the opt-in Mathlib resource with elan. Linux Bubblewrap runs the independent offline verifier.
- Start Math Research and verify the pilot proof and negative controls. Verify and replay the full conjecture against the same installed resource.
- Program Runtime delegates bounded work to Agent Manager and Workspace Sandbox. Delegation uses the existing admission and usage accounting.

## 🎨 UX & Branding

**Accessibility.** The terminal is the operator interface. Show short, actionable diagnostics and provide JSON for machine callers. Keep problem, attempt, and receipt identities stable across retries.
