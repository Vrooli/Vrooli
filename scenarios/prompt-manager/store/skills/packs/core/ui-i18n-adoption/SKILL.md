---
name: "ui-i18n-adoption"
description: "Localize a React scenario, add a locale or diagnose untranslated shared controls using the existing catalogs and string registry"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["steer","react","ux"]
  tags: ["skill"]
  icon: "languages"
  status: "active"
  defaultScope: "work-scope"
  revision: 3
  createdAt: "2026-05-02T03:51:50Z"
  updatedAt: "2026-12-14T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "vrooli"]
    commands: ["prompt-manager skill", "prompt-manager skill read", "vrooli"]
  origin:
    kind: "authored"
---

## Localize a scenario

Follow the [React localization reference](../../../../../../../docs/design/ui-localization.md) at `docs/design/ui-localization.md`. Choose the section for changing copy, diagnosing a shared control or adding a locale.

Start with the delivered scenario and requested languages. Reuse its catalogs, locale setter and typed string registry. For RCL controls, check the existing translation key and provider before adding a wrapper or overriding a label.

Verify generated keys and catalog parity. Exercise the affected journey in a real locale, including direction changes and narrow layouts where relevant. Report untranslated fallbacks and untested states.
