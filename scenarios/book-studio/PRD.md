# Product Requirements Document (PRD)

> **Template Version**: 2.0
> **Canonical Reference**: `scenarios/business-health/docs/reference/canonical-prd-template.md`
> **Validation**: Enforced by `business-health` (`validate scenario book-studio`)
> **Policy**: Generated once and treated as read-only (checkboxes may auto-update)

## 🎯 Overview

- **Purpose**: Give book producers and reviewers a durable private library of exact proof editions and anchored review notes.
- **Primary users/verticals**: Independent publishers, reviewers and producer agents using Vrooli’s book engine.
- **Deployment surfaces**: Phone-friendly scenario UI, authenticated scenario API and CLI.
- **Value promise**: Reopen the reviewed edition after restart and act on the note without guessing which file changed.

## 🎯 Operational Targets

> Checkboxes auto-update from requirements sync; do not hand-edit them.

### 🔴 P0 – Must ship for viability

- [ ] OT-P0-001 | Import exact editions | Import an editable planner and a fixed-layout picture book. Verify every listed hash and leave the existing edition available when a file is missing or changed.
- [ ] OT-P0-002 | Reopen anchored notes and proofs | After restart, authorized reviewers reopen notes at the original logical block or PDF page and download PDFs and EPUBs matching the selected edition hashes. Unauthorized callers receive no private bytes.

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-001 | Revise an editable chapter from review | Apply a chapter change through the shared engine. Commit the successor only after export verification and reject stale edit bases without advancing the edition.

### 🟢 P2 – Future / expansion

- [ ] OT-P2-001 | Review an illustrated book at length | Measure opening, navigation and a selected-edition download on a physical phone with the 100-page fixture, recording device and browser details.

## 🧱 Tech Direction Snapshot

- Preferred stack: React and Vite UI, scenario CLI, shared Vrooli authorization, and the existing Python edition-domain code.
- Data and storage: Immutable manifest-keyed proof directories and edition-scoped anchored notes.
- Integration: Shared Book Engine renders proofs. Prose Studio owns governed writing and provenance.
- Non-goals: Seller account changes, publication, checkout, payments and physical orders.

## 🤝 Dependencies & Launch Plan

- Required capabilities: Scenario lifecycle, shared identity boundary and Book Engine handoff.
- Operational risks: Incorrect edition selection, missing artifact bytes and stale review anchors.
- Launch sequencing: Prove two-format private intake and review, then add feedback-backed chapter revision.

## 🎨 UX & Branding

- Look and feel: Quiet proof review with page and revision controls close to the reading pane.
- Accessibility: Keyboard-operable page and note controls, explicit loading and error states, and usable phone-width layout.
- Voice and messaging: Name the edition, location and outcome in plain language.
