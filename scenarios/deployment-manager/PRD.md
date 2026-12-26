# Nashira product requirements

## Overview

**Purpose**

Vrooli operators need to know where an app can be bought, what a stranger experiences and what still requires a person. One app can reach many shops. A release is a decision about a specific file and destination. Every visible fact needs a source.

## Operational Targets

### 🔴 P0 – Must ship for viability

- [x] OT-P0-046 | Street | Show every registered destination and its observed state for the selected app or portfolio. Keep every shop reachable by touch and keyboard on phone and desktop.
- [x] OT-P0-047 | Shop actions | Bind a held decision to its operator, profile, shop, version, file and channel. Reserve each key once and reconcile lost replies before repeating a public effect. Only public observation establishes availability.
- [x] OT-P0-048 | Mystery shopper | Require an isolated device and six ordered steps. Keep skipped, failed, manual and unverified steps distinct. Reject stale evidence or a file changed after review. Let a human prepare up to three repair tasks for verified failures before a full pass. Preserve approval decisions and reuse the same attempt on retry.
- [x] OT-P0-049 | Listing | Preserve the operator’s edits across regeneration. Validate copy, artwork, disclosure, support and legal requirements per shop. Exclude private fields from public pages.
- [x] OT-P0-050 | Office | Ask for each human decision once, save progress across devices, warn of expiring papers and enforce agent permissions at the operation boundary.
- [x] OT-P0-051 | Money and people | Separate test and live payments, match the same period and currency, and record each customer question once. Keep external replies under human control.
- [x] OT-P0-052 | Versions | Show what changes, limit a trial to ten installations, stop a failing update and return a repair to the same participants. Require fresh authorization before wider delivery.
- [ ] OT-P0-053 | Desktop coverage | Prove fresh installation and update on Linux, Windows and Mac with the expected icon, signing, entitlement and warning behavior.
- [ ] OT-P0-054 | Phone coverage | Record independent installation and update on Android and iOS using approved developer accounts and review channels.
- [x] OT-P0-055 | Other shops | Run the same check, listing and receipt model for Chrome, Vrooli and supported directories. Keep a portfolio of forty apps searchable.

**Existing evidence and approval obligations**

- [x] OT-P0-038 | Shared Evidence Contract | When a ramp submits release evidence, deployment-manager shall validate a versioned proto-first contract with reference-only artifacts and explicit dispositions and reasons
- [x] OT-P0-039 | Decision-Grade Desktop Evidence | When scenario-to-desktop reports a desktop journey, deployment-manager shall require ordered steps, before-and-after screenshots, recording references, target geometry, and named degradation reasons before release approval
- [x] OT-P0-040 | Canonical Readiness Policy | When a readiness decision is prepared, deployment-manager shall evaluate one versioned policy registry whose criteria declare ownership, applicability, impact, freshness, evidence, acceptance, remediation, and waiver semantics
- [x] OT-P0-041 | Immutable Readiness Review | When a candidate is reviewed, deployment-manager shall persist one deterministic review identity across scenario, profile, commit, artifact, targets, channel, and policy version while keeping evidence, findings, human review, waiver, goal, approval, and publication state distinct
- [x] OT-P0-042 | Attributable Producer and Predecessor Evidence | When readiness evidence is collected, deployment-manager shall preserve typed unavailable and stale states, bind every item to its producer and candidate, and compare against the latest actual deployed predecessor without copying producer analyzers
- [x] OT-P0-043 | Exact-Identity Approval and Promotion | When independent goal close-out is synchronized or promotion is requested, deployment-manager shall revalidate current evidence and authorize only the unchanged review identity while refusing open, stale, regressed, unavailable-required, or mismatched state
- [x] OT-P0-044 | Adaptive Agent Capability Loop | When an agent assesses, observes, recovers, or improves a release, deployment-manager shall provide discoverable skills, bounded governed programs, attributable learning records, and live measures that route recurring defects to the owning skill, program, producer, or durable scenario layer
- [x] OT-P0-045 | Installed-Client Update Receipt | When a published desktop release supersedes a deployed predecessor, deployment-manager shall require an attributable owner receipt proving the installed client detected, verified, and relaunched the exact successor bytes before the release is treated as update-qualified

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-056 | Prioritize recurring repairs | Use evidence from the first independent installations to prioritize recurring support questions and shorten the path from a reported defect to a verified repair. Keep refund decisions and publication approvals with the operator.

### 🟢 P2 – Future / expansion

- [ ] OT-P2-057 | Evaluate a new shop | Consider another shop only after its owner can provide installation receipts, a reliable public observation and a recovery procedure. Hosting other sellers would require a separate product decision.

## Tech Direction Snapshot

**Preferred stack**

The Go service owns the release ledger, office, listing drafts and shopper decisions in routed storage. The UI reads these records. A shop definition supplies requirements, an adapter supplies capabilities and an observation supplies public state. Platform tools own the builds and installations. Secret values stay with the credential authority. Dependency analysis belongs to Scenario Dependency Analyzer.

An interrupted operation must leave enough information to inspect the outcome without reissuing it. A successful upload cannot prove that the public can download, start, pay for or update a build. Test checkout and a real sale have different meanings.

## Dependencies & Launch Plan

Start with a hidden Linux application and a disposable machine. Plant failures in delivery, checkout, launch, updates and removal. Check each refusal and the clean path. Obtain the operator’s decision for the exact public release. A site change, a payment, an agreement and an account application each have their own authority.

Extend to each target using the same receipt contract. Record the operating system, store, account state, artifact digest and evidence for that target. A successful local build never substitutes for another device’s installation. Operating shops for third parties requires a separate commission.

## UX & Branding

Use the approved Web Studio v2 street. Keep the storefront, its plain-language state and its action together. A customer should be able to identify the app in its window. Preserve the app selection across pages. On phones the street scrolls horizontally inside the page and the main navigation stays in reach.

**Accessibility**

Offer a table alternative to the illustrated street. Keep actions reachable by keyboard, show visible focus and respect reduced motion. Pair each color cue with a text label.

Show uncertainty explicitly. Missing telemetry does not imply zero failures, missing billing information does not imply zero revenue and a paused update does not establish that a download was withdrawn.
