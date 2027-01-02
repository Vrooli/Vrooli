# Product Requirements Document (PRD)

## 🎯 Overview

### Purpose

Brand Manager is a shared library for standalone identities and app branding. An operator can develop a mark, compare ideas, publish a guide and deliver an approval to several apps. Agents use the same library and check results through the CLI and API. Test Genie delegates its branding phase to Brand Manager.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability
- [x] OT-P0-001 | Brand CRUD + Versioning | Create, read, update, delete, and version brands with identity, visuals, colors, typography, voice, and notes via Connect-RPC API and CLI (optimistic concurrency + idempotency preserved)
- [x] OT-P0-002 | Managed library | Keep brand documents, original artwork, directions, layers, version snapshots and places in the managed workspace. Keep the SQLite index with its installation.
- [x] OT-P0-003 | AI Generation | **Text** facets (palette, typography, voice) use the local LLM provider chain (Ollama-first, OpenRouter fallback). **Image** facets — logo/favicon generation, prompt-based logo editing, background removal, and derived icon variants — run through the **image-tools** scenario (the reusable image capability) via a narrow `ImageBackend` client seam: submit the AI op → wait once for the durable job → download the blob → store as a brand asset. image-tools owns model/backend/provider selection, local backends, and an opt-in BYOK cloud fallback; brand-manager owns brand semantics, prompt recipes, and asset/version policy.
- [x] OT-P0-004 | Programmatic Application | Apply brand elements to scenarios via CSS custom properties with `/* brand-manager:<element> */` markers, `manifest.json` `_brand`/`icons`/`theme_color`/`background_color` keys, the derived favicon/apple-touch/maskable icon set, and atomic static-asset copy
- [x] OT-P0-005 | Design export | Generate DESIGN.md on request from the stored brand and its guidance.
- [x] OT-P0-006 | Branding validation | Answer five questions about installed artwork, name, tab visibility, link preview and version. Preserve ValidateScenario, PreviewFix and ApplyFix. Only distributed apps can block a release.
- [x] OT-P0-007 | Discovery | Read the scenario catalog and actual app assets. Present unclaimed apps without creating draft records until adoption or a configured new-app action.
- [x] OT-P0-008 | Brand Assignment | Link brands to scenarios, track what was applied, when, and at what version; support partial application (individual elements)
- [x] OT-P0-009 | CLI | Expose library, approval, delivery, status and legacy Connect operations through the installed command.
- [x] OT-P0-010 | Contrast | Show legibility on light and dark backgrounds. Keep layout and interface colour diagnostics in UI Health.
- [x] OT-P0-011 | Logo Candidates | Explore N concepts × M variations in one request, import existing images, refine with lineage (instruction, masked object removal, background removal, vectorize), and pick/reject/restore. Each candidate stores prompt, concept, role, model, seed, origin, parent and status; a pick sets the brand's canonical mark. Linked requirements: CAND-001…CAND-006.
- [x] OT-P0-012 | Mark versus Container | Generation requests a mark on a transparent background; container styles and product lines are records so a product line shares one tile, background, padding, glow and safe zone. Linked requirements: STYLE-001…STYLE-003.
- [x] OT-P0-013 | Artwork | Keep the editable mark separate from presentation finishes. Render target sizes from the approved design and preserve vector candidates when available.
- [x] OT-P0-014 | Declared targets | Plan delivery against app targets, write finished files and update the scenario reference.
- [x] OT-P0-015 | Delivery integrity | Detect modified or missing files against the delivery lock, even offline. Compare the installed version with the latest approval when online.

### 🟠 P1 – Should have post-launch
- [x] OT-P1-001 | Brand library | Search, filter and sort linked and standalone identities, use covers or board, and browse families.
- [x] OT-P1-002 | Brand editor | Start from an idea, file, website or app. Edit layers, wordmark, guide and approvals, preview delivery, and export by recipient.
- [x] OT-P1-003 | Dark/Light Theme Preview | Preview brand application in both theme modes before committing
- [ ] OT-P1-004 | Framework-Extensible Scanning | Scanner plugins per framework/language beyond CSS + JSON (e.g., Tailwind config, SCSS)
- [x] OT-P1-005 | Logo Page | A repo-owned operator surface: candidate gallery grouped by concept with lineage, side-by-side compare, pick/reject/restore, refine by instruction or brush mask, and a live preview of every declared target at 16/32/64/180/512 px on light and dark grounds with the maskable circle overlay. Linked requirements: LOGOUI-001…LOGOUI-004.

### 🟢 P2 – Future / expansion
- [ ] OT-P2-001 | Agent-Assisted Application | Spawn sandboxed agents via agent-manager for complex/non-standard scenario integrations with a mandatory inline-marker constraint (deferred; declare agent-manager only when built)
- [ ] OT-P2-002 | Fleet-Wide Brand Adoption | Apply + validate branding across the whole scenario fleet (tracked under the `brand-manager-readiness` initiative, out of scope for this rebuild)

## 🧱 Tech Direction Snapshot

### Preferred stack

Go owns the managed workspace, catalog and delivery. Connect serves existing consumers and Test Genie. The browser and CLI also use the JSON workspace endpoints. Image Tools owns image analysis, generation and conversion. The editor draws previews locally.

## 🤝 Dependencies & Launch Plan

Use the scenario lifecycle and storage resolver. Verify migration counts, catalog classifications, per-layer reconstruction and delivery into a disposable app. Check both online and offline drift. A missing generation model must leave drafts usable.

## 🎨 UX & Branding

[The Manual](DESIGN.md) is the selected direction. Keep the cover wall, phone navigation, five display finishes, measured drawings, flat placement previews, layers, recipient-specific downloads and settings. A review tour belongs in the design proposal only.

### Accessibility

Keep the active page identifiable by keyboard and screen reader. Give each icon action a name. Support reduced motion, preserve visible focus, and keep the last library card reachable above phone navigation.
