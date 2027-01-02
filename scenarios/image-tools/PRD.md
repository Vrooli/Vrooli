# Product Requirements Document (PRD)

> **Template Version**: 2.0

## 🎯 Overview

**Purpose and audience**

A family with a decade of photos should be able to find one, improve it, compare versions and send a copy without losing the original. Tarazed is the application. Image Tools is its stable service and command name.

The same work can start in a browser, another Vrooli scenario, a program or a terminal. A tool describes the inputs and choices. Each maker declares its capabilities, limits and rights. A picture keeps the chosen steps, their inputs and their outputs so the owner can change their mind.

The first useful session requires no model download or account on a home installation. Users choose when to involve another computer or pay a provider. A decision about an image can change when its audience changes. Delivery must honor the latest decision.

When work takes time, the application should keep the operation, state, next action and eventual result together. A setup can finish after its sheet closes. An owner can check the monthly allowance without exposing another owner's spending. A lost connection, a safety decision and the household edition's license gate each have their own recovery. The household purchase covers the desktop feature described in the [offer](docs/reference/license.md). Online provider costs remain separate.

## 🎯 Operational Targets

A checked row has an implementation with repeatable checks. Hardware, legal, usability and commercial acceptance remain separate release gates.

### 🔴 P0 – Must ship for viability

- [x] OT-P0-001 | Local edits | Resize, crop, rotate, adjust, compose and convert images without model downloads. Repeated calls with identical inputs must agree.
- [x] OT-P0-002 | Generation and editing | Validate prompt, image and mask against the chosen operation. Preserve the seed and return a job when a model must run.
- [x] OT-P0-003 | Restoration | Keep source dimensions where the maker can transfer its change. For a masked repair, preserve every pixel outside the selected area.
- [x] OT-P0-004 | Photo analysis | Read dimensions, OCR and supported detections through a typed result. Mark unavailable analysis without blocking ordinary import.
- [x] OT-P0-005 | Providers | Resolve a usable backend from the requested work and installed software. Report why an unsupported combination cannot run.
- [x] OT-P0-006 | Model catalog | Check declarations and reject invalid capabilities or incompatible overrides. Keep user imports separate from seed defaults.
- [x] OT-P0-007 | Model management | Check rights, space and artifact integrity. Prepare Python only on a request that needs it. Keep installed models until an owner asks to remove them.
- [x] OT-P0-008 | Hardware fit | Select among makers that fit available hardware and policy. Explain queueing before work starts.
- [x] OT-P0-009 | Durable jobs | Expose progress, cancellation, retries and terminal outputs. A restart must preserve acknowledged work.
- [x] OT-P0-010 | Output retention | Protect originals, pinned outputs and every result reachable from history during cleanup.
- [x] OT-P0-011 | Recovery | A local failure explains what is safe. Changing cost or sending inputs elsewhere requires a fresh choice.
- [x] OT-P0-012 | Observability | Record wait and execution separately. Keep content, credentials and personal identifiers out of aggregate measures.
- [x] OT-P0-013 | One tool list | A new tool appears in the UI, service, CLI and typed calls from one declaration. Existing callers can exercise the built service.
- [x] OT-P0-014 | Provisioning | Install the exact local models selected by the owner, verify the files, and report per-model readiness or failure.
- [x] OT-P0-015 | Vector interchange | Rasterize to requested dimensions, trace a flat mark to SVG, and pack supported icon containers.
- [x] OT-P0-016 | Small repairs | Offer a local fill for a selected region without downloading a model. Describe the limitations on textured backgrounds.
- [x] OT-P0-017 | Job controls | A person or program can follow a job by ID, read its failure and cancel eligible work.
- [x] OT-P0-018 | Queues | Keep network transfers separate from local execution and support extended waits without losing status.
- [x] OT-P0-019 | Photos and Collections | On the 200,000-photo fixture decode the first thumbnail within one second. Scroll without a blank window. Find a person and place during import.
- [x] OT-P0-020 | Import and recovery | Read folders, paired uploads, Takeout dates and read-only Immich sources. Resume an interrupted source import. Verify a full restore on a new installation.
- [x] OT-P0-021 | Home and guest access | Home opens on loopback without sign-in. Isolate shared owners and keep private data out of guest reads, including after a restart.
- [x] OT-P0-022 | Studio | Use one editable history for light, crop, repair, creation, effects and clips. A change may invalidate only dependent work. Ask before rerunning a slow step.
- [x] OT-P0-023 | Send out | Select size and intended audience. Strip private details by default. Check obligations on the actual delivered version and retain the decision ID.
- [x] OT-P0-024 | Accessible navigation | Use keyboard, touch, three languages, both reading directions, night theme, reduced motion and large text across the primary places.

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-001 | Conditioned generation | Check models, adapters and reference ports together before accepting a job. Verify a real import, LoRA, ControlNet and IP-Adapter on the target hardware.
- [x] OT-P1-002 | Enhancement options | Present local cutout, upscaling and repair options with prerequisites and limits.
- [x] OT-P1-003 | Quality and inspection | Return interpretable quality measurements and explain an unavailable detector.
- [x] OT-P1-004 | Reusable steps | Reopen a saved tool, bind inputs and replay with stable recipes. Migrate legacy recipes once.
- [x] OT-P1-005 | Apply to many | Preview three before continuing. Report misses and support one undo for the completed set.
- [ ] OT-P1-006 | External notifications | Expose signed callbacks if a subscribing application requires push delivery. Today callers follow a job ID.
- [x] OT-P1-007 | Review and provenance | Apply the strictest inherited restriction, preserve evidence and mark applicable files.
- [x] OT-P1-008 | Reversible editing | Enable, undo, reorder or restore a step and compare versions without changing an original.
- [x] OT-P1-009 | Compare | Compare two images and return a difference image and metrics. Support a wipe in Studio.
- [x] OT-P1-010 | Presets and print | Validate preset bindings and calculate print dimensions from the real result.
- [x] OT-P1-011 | Natural detail | Keep the natural detail adjustment reproducible and available through the tool list.
- [x] OT-P1-012 | Looks | Keep a reusable look as editable steps with named questions. Preserve existing tools on upgrade.
- [x] OT-P1-013 | Areas | Support manual masks and available local segmentation. Preserve pixels beyond a masked change.
- [x] OT-P1-014 | Instructions | Validate a maker's capabilities before interpreting a description as an edit.
- [x] OT-P1-015 | Consistent decisions | Preserve protections across profiles and callers. Test holds, refused results, consent and sales evidence.
- [x] OT-P1-016 | Try-outs | Let three owner choices influence the next eligible pick. Explain the choice. Distinguish failed execution from policy refusals.

### 🟢 P2 – Future / expansion

- [ ] OT-P2-001 | Additional consumers | Verify each new consuming application through its own client and the isolated service before claiming integration.
- [ ] OT-P2-002 | Visual comparisons | Verify Test Genie uses the shared comparison service for a representative workflow.
- [ ] OT-P2-003 | Hardware qualification | Gather release-specific evidence on each supported GPU and OS combination.
- [ ] OT-P2-004 | More makers | Qualify additional providers for speed, quality, rights and resource fit.
- [ ] OT-P2-005 | Learning a subject | Compare pet training against reference-only generation on the same inputs before enabling it.
- [ ] OT-P2-006 | Commercial release | Verify purchase, transfer, disconnected restore, metered render and refund on a rights-cleared distribution.
- [ ] OT-P2-007 | Device and usability acceptance | Verify the twelve journeys on a real phone and desktop. Observe at least five first-time editors and correct repeated blockers.

## 🧱 Tech Direction Snapshot

**Preferred stack**

Use Go for durable state, authorization, scheduling and local pixel operations. Keep SQLite with the installation's managed originals. Use React and TypeScript for the library and editor. The browser previews changes immediately. The server records the steps and renders the full result.

Run specialist inference through the selected backend. Generate tool surfaces from a common declaration so the editor, command line and other applications can ask for the same work.

## 🤝 Dependencies & Launch Plan

Home serves on loopback. Remote access requires the protected tunnel or a verified shared deployment. Python inference requires the isolated environment. Clips require local media tools. External services, model rights, consumer support and storefront actions each have independent readiness checks. [The release record](docs/internal/PROGRESS.md) tracks which checks still require people or hardware.

## 🎨 UX & Branding

Tarazed opens in Photos. A dark workspace puts the picture first during viewing and editing. Make starts a new picture. The same tool names, controls and decisions follow a picture across the browser and CLI. The [design guide](DESIGN.md) explains the v4.1 interaction model, phone navigation and accessible states.

Accessibility starts with the first import. Every operation must be reachable by keyboard, with visible focus and named controls. Keep controls usable at 200% zoom, present failures in text and preserve the photo and focus when dismissing a sheet. Check narrow and wide layouts for WCAG 2.2 AA violations and inspect actual touch behavior on iOS.
