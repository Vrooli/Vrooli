---
name: "brand-manager"
description: "Use Brand Manager to inspect app branding, edit managed drafts, approve a flat logo, deliver a version and verify the result."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["branding","design-system","logo","icons","assets","validation"]
  status: "active"
  revision: 3
  createdAt: "2026-03-20T00:00:00Z"
  updatedAt: "2026-12-31T00:00:00Z"
  requires:
    scenarios: ["brand-manager"]
    commands: ["brand-manager", "vrooli"]
  origin:
    kind: "authored"
---

## Tools focus: Brand Manager

Keep ideas, layers and history in Brand Manager. Publish only an approved rendering and its receipt to a scenario. Use the workspace commands for the same documents the Manual editor opens. A standalone brand needs no app.

### Choose the right record

- For a broken app, begin with `brand-manager catalog get <scenario> --json`. Inspect the icon, name, browser tab, shared link and version. Preview supported repairs with `brand-manager provider fix <scenario>` and use `provider fix-apply` only for reviewed changes.
- For a design, find the managed identifier with `brand-manager workspace list --json`. Multiple apps can share one brand. Reuse its identifier and preserve its directions and guide. Create a draft only when no existing record fits.
- For naming research, `brand-manager intake name --name "Proposed name"` checks recorded leads. The optional web and store checks contact outside services. A missing result establishes no legal right to use a name.

### Work from a draft

The following example uses a new brand called Acme. Replace the brand, application and filenames with the intended targets.

```bash
brand-manager workspace create acme --name Acme
brand-manager workspace get acme --json > draft.json
jq '.line = "Workshop supplies" | .cols = [{"h":"#204660","n":"Slate","r":"Main"}] | .st = "draft"' draft.json |
  brand-manager workspace save --file -
```

Fetch a fresh record before editing. Save replaces a whole document. Keep the version, approval history and existing app links intact. For a new logo, keep the unedited original and alternatives in the managed record. Work on a copy if the direction is uncertain. Use Image Tools for image operations and ask before spending money.

### Approve and deliver

Confirm the exact artwork and intended target before approval. Supply a square PNG at original resolution, ideally 1024 pixels or larger. Check the default against light and dark tabs. A transparent white mark almost disappears against a light tab. Display lighting, measurement lines and finishes stay out of production artwork.

```bash
brand-manager workspace approve acme --icon flat.png --dark dark-tab.png
brand-manager delivery preview acme --version 1 --scenario sample
brand-manager delivery apply acme --version 1 --scenario sample
brand-manager catalog get sample --json
brand-manager provider validate sample --json
```

Omit `--dark` when the default works on both backgrounds. Use the version returned by approval. Inspect the preview file list before applying. Verify the resulting name, icon and link in the app, even when Test Genie treats a finding as advisory. The lock belongs to the delivery operation. Hand edits can cause drift.

### Agent decisions

**Settings → Agents and connections** governs reads, drafts, local or paid drawing, approvals and app writes. If the API returns a request ID, give the operator the intended action and target for review. Retry the same operation once after approval. A denied request stays denied. An agent cannot approve its own request or relax preferences. For a required second opinion, run the approval with `--review` first. Read the report before sending the same proposal without that flag.

Drawing is local by default. Check `brand-manager workspace drawing` for the current budget. The `--byok` switch permits a metered provider and requires the operator’s spending authorization.

### Troubleshooting & Edge Cases

| Symptom | Response |
|---|---|
| App absent from the library | Check repository registration and the scenario slug with `catalog list`. |
| Version conflict | Reopen the current record and merge the intended edits. Use `workspace restore <id> --version <n>` to start a draft from a previous design. |
| Old version has no flat PNG | Inspect the original and approve a new rendering. Keep the old version intact. |
| Need the exact delivered source | Use `workspace export <id> --version <n> --out mark.png`. For the complete portable library use `workspace backup --out library.zip`. Choose a new output path. |
| App files changed but assignment failed | Inspect the receipt and catalog, then repeat delivery of the same version after correcting the reported error. |
