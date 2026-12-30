# `@vrooli/agent-launch`

One shared, data-driven experience for spawning an agent. It replaces the
bespoke launch UI each surface grew on its own, and makes the permission story
truthful: the config, the review and the plain-language "what this agent may
do" all derive from the same schema and the same authorization catalog.

## What it gives you

| Module | Import | Purpose |
|---|---|---|
| Schema engine | `@vrooli/agent-launch/schema` | Declare groups of fields; validate, default and hide them. |
| Catalog reader | `@vrooli/agent-launch/catalog` | Read the shared permission catalog and coding-role catalog; turn them into readable statements. |
| Resolver | `@vrooli/agent-launch/resolve` | One call turns schema + values + catalogs into validation, a short summary and the permission sheet. |
| Form | `@vrooli/agent-launch` | The accessible, token-bound form that renders any schema. |

Everything is authored in plain ESM, so consuming it needs no build step in the
host. RCL primitives are a `peerDependency` and stay optional for schema-only
consumers.

## Adopt it

```jsonc
// package.json
"dependencies": {
  "@vrooli/agent-launch": "file:../../../packages/agent-launch"
}
```

```tsx
import { AgentLaunchForm, createLaunchSchema } from "@vrooli/agent-launch";

const schema = createLaunchSchema({
  id: "agent-manager-quick-run",
  groups: [
    { id: "mode", fields: [{ id: "mode", kind: "segmented", label: "Agent configuration mode",
      options: [{ value: "profile", label: "Use Profile" }, { value: "custom", label: "Custom Config" }] }] },
    { id: "custom", fields: [
      { id: "roleRef", kind: "select", label: "Execution Role", required: true, optionsFrom: "roles" },
      { id: "maxTurns", kind: "number", label: "Max Turns", default: 500, min: 1, max: 10000 },
    ] },
    { id: "permissions", kind: "permission", title: "What this agent may do", statements: [
      { id: "sandbox", decision: "info", title: "Works in an isolated sandbox",
        when: (v) => v.mode === "custom" && v.runMode === "sandboxed" },
    ] },
  ],
});

<AgentLaunchForm
  schema={schema}
  values={values}
  onValuesChange={setValues}
  sources={{ roles, roleCatalog, permissionCatalog }}
  state="ready"
  submitLabel="Start Run"
  onSubmit={start}
/>
```

Every string the operator reads is data (`label`, `help`, option `label`,
permission `title`/`detail`), so a host adds a launch surface without touching
the component. See `docs/` in the agent-manager scenario for the adopted example.

## States, accessibility and tokens

- States: `ready`, `loading`, `error`, `empty`, `disabled`, plus a `busy`
  submit. A disabled control always carries a reason.
- Accessibility: `fieldset`/`legend` per section, `label`/`aria-describedby`/
  `aria-invalid` per field, `role="tablist"` with arrow/Home/End keys for the
  segmented control, `role="alert"` for errors, `role="status"` for loading,
  focus moved to the first invalid field on a failed submit.
- Design tokens: `styles.css` reads only shared tokens (`--color-*`,
  `--space-*`, `--radius-*`, `--font-*`, `--focus-ring`), so it fits a light or
  dark token set and needs no Tailwind content glob.

## Develop

```bash
node --test test/*.test.mjs   # pure-logic tests (no browser)
node scripts/build.mjs        # copy src/ into dist/
```

Component and accessibility tests live with the adopting scenario, where a
real browser-like environment, React and axe already exist.
