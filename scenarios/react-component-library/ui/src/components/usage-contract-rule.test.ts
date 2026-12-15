import { Linter } from "eslint";
import parser from "@typescript-eslint/parser";
import { describe, expect, it } from "vitest";
import usageContractRule, { hasInvalidOptionalEnumValue } from "../../eslint-rules/usage-contracts.js";

function check(source: string, draftContracts = false) {
  const linter = new Linter({ configType: "flat" });
  return linter
    .verify(
      source,
      [
        {
          files: ["**/*.tsx"],
          languageOptions: {
            parser,
            parserOptions: { ecmaVersion: 2022, sourceType: "module", ecmaFeatures: { jsx: true } },
          },
          plugins: { "rcl-usage-contracts": { rules: { "usage-contract": usageContractRule } } },
          rules: { "rcl-usage-contracts/usage-contract": ["error", { draftContracts }] },
        },
      ],
      { filename: "fixture.tsx" },
    )
    .map((finding) => finding.messageId);
}

describe("RCL usage-contract ESLint rule", () => {
  it("accepts single-field forms and keeps submit controls in the footer", () => {
    const form = (child: string) => check(`
      import { Form } from "@vrooli/react-component-library/Form/1";
      import { FormField } from "@vrooli/react-component-library/FormField/1";
      import { PasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
      import { Button } from "@vrooli/react-component-library/Button/2";
      const view = <Form footer={<Button type="submit">Connect</Button>}>${child}</Form>;
    `, true);
    expect(form('<FormField label="Workspace" control={<input />} />')).toEqual([]);
    expect(form('<PasswordInput label="Owner token" />')).toEqual([]);
    expect(form('<Button type="submit">Connect</Button>')).toContain("disallowedChild");
  });

  it("allows secondary-only row actions and rejects competing primary actions", () => {
    const table = (first: boolean, second: boolean) => check(`
      import { DataTable } from "@vrooli/react-component-library/DataTable/1";
      const view = <DataTable rowActions={[
        { id: "inspect", label: "Inspect", primary: ${first} },
        { id: "cancel", label: "Cancel", primary: ${second} }
      ]} />;
    `);
    expect(table(false, false)).toEqual([]);
    expect(table(true, false)).toEqual([]);
    expect(table(true, true)).toEqual(["primaryCount"]);
  });

  it("matches CollectionList field mappings, independent callbacks and visible characters", () => {
    const view = (props: string, item: string) => check(`
      import { CollectionList as List } from "@vrooli/react-component-library/CollectionList/1";
      const fields = { key: "run.id", title: "scenario" };
      const view = <List items={[${item}]} ${props} />;
    `, true);
    expect(view("fields={fields}", '{"run.id":0,scenario:42}')).toEqual([]);
    expect(view("fields={fields}", '{id:"1",title:"Ignored"}')).toContain("missingField");
    expect(view("fields={{title:dynamicTitle}}", '{id:1,scenario:"Ready"}')).toEqual([]);
    expect(view("fields={{title:dynamicTitle}}", '{scenario:"Ready"}')).toContain("missingField");
    expect(view("fields={compact ? {title:'short'} : {title:'full'}}", '{id:1,short:"A",full:"Archive"}')).toEqual([]);
    expect(view("getKey={undefined}", '{title:"Ready"}')).toContain("missingField");
    expect(view("getKey={row => row.key}", '{key:1,title:"Ready"}')).toEqual([]);
    expect(view("renderItem={row => row.body}", '{id:1,body:"Ready"}')).toEqual([]);
    expect(view("renderItem={row => row.body}", '{body:"Ready"}')).toContain("missingField");
    expect(view("getKey={row => row.key}", '{key:1}')).toContain("missingField");
    const label = "👩🏽‍💻".repeat(80);
    expect(view("", `{id:1,title:"${label}"}`)).toEqual([]);
    expect(view("", `{id:1,title:"${label}!"}`)).toContain("longLabel");
  });

  it("checks the rendered row limit unless the collection enables virtualization", () => {
    const rows = Array.from({length: 101}, (_, id) => `{id:"${id}",title:"Saved"}`);
    const view = (attrs: string) => `
      import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";
      const view = <CollectionList items={[${rows}]} ${attrs} />;
    `;
    for (const props of ["", "virtualize={false}", "virtualize {...overrides}"])
      expect(check(view(props), true)).toContain("tooMany");
    for (const props of ["virtualize", "virtualize={true}", "virtualize={{overscan:4}}"])
      expect(check(view(props), true)).toEqual([]);
    rows[100] = '{id:"100"}';
    expect(check(view("virtualize"), true)).toContain("missingField");
  });

  it("checks the BottomNav count on consumer JSX using the selected contract", () => {
    const view = (items: string) => `
      import { BottomNav } from "@vrooli/react-component-library/BottomNav/1";
      const view = <BottomNav label="Primary" items={${items}} />;
    `;
    const destinations = ["home", "tasks", "search", "team", "settings", "files"]
      .map((id) => `{ id: "${id}", label: "${id}", icon: null }`);
    expect(check(view("[]"), true)).toEqual(["tooFew"]);
    expect(check(view(`[${destinations}]`), true)).toEqual(["tooMany"]);
    expect(check(view(`ready ? [${destinations[0]}] : []`), true)).toEqual(["tooFew"]);
    expect(check(view(`[${destinations.slice(0, 5)}]`), true)).toEqual([]);
    expect(check(view("[...dynamicRoutes]"), true)).toEqual([]);
  });

  it("flags excessive actions, unstable ids, long labels, and missing primary action", () => {
    const findings = check(`
      const actions = [
        { id: makeId(), label: "Ein sehr langer deutscher Aktionstext, der viel zu breit ist", onSelect: "not-a-function" },
        { id: "two", label: "Zwei", onSelect: run },
        { id: "three", label: "Drei", onSelect: run },
        { id: "four", label: "Vier", onSelect: run },
        { id: "five", label: "Fünf", onSelect: run },
      ];
      const view = <FullPageDrawer actions={actions} />;
    `);
    expect(findings).toContain("tooMany");
    expect(findings).toContain("unstableID");
    expect(findings).toContain("invalidFieldType");
    expect(findings).toContain("longLabel");
    expect(findings).toContain("primaryCount");
  });

  it("flags five long German actions on the drawer call site", () => {
    const findings = check(`
      const actions = [
        { id: "save", label: "Änderungen dauerhaft speichern", onSelect: save, primary: true },
        { id: "leave", label: "Arbeitsbereich sicher verlassen", onSelect: leave },
        { id: "reset", label: "Einstellungen zurücksetzen", onSelect: reset },
        { id: "review", label: "Änderungen zur Überprüfung senden", onSelect: review },
        { id: "close", label: "Diese Sitzung schließen und verwerfen", onSelect: close },
      ];
      const view = <OverlayActionBar actions={actions} />;
    `);
    expect(findings).toContain("tooMany");
    expect(findings).toContain("longLabel");
    expect(findings).not.toContain("primaryCount");
  });

  it("checks required primary actions independently in each conditional collection branch", () => {
    expect(
      check(`
        const actions = ready
          ? [{ id: "next", label: "Next", onSelect: advance, primary: true }, { id: "back", label: "Back", onSelect: retreat }]
          : [{ id: "back", label: "Back", onSelect: retreat, primary: true }];
        const view = <OverlayActionBar actions={actions} />;
      `),
    ).toEqual([]);
    expect(
      check(`
        const actions = ready
          ? [{ id: "next", label: "Next", onSelect: advance, primary: true }]
          : [{ id: "back", label: "Back", onSelect: retreat }];
        const view = <OverlayActionBar actions={actions} />;
      `),
    ).toContain("primaryCount");
  });

  it("resolves primary flags asserted with TypeScript as const", () => {
    expect(
      check(`
        const actions = [
          { id: "copy", label: "Copy", onSelect: copy, primary: true as const },
          { id: "close", label: "Close", onSelect: close, primary: false as const },
        ] as const;
        const view = <FullPageDrawer actions={actions} />;
      `),
    ).toEqual([]);
  });

  it("resolves conditional item variables inside collection literals", () => {
    expect(
      check(`
        const primary = review
          ? { id: "apply", label: "Apply", onSelect: apply, primary: true }
          : { id: "review", label: "Review", onSelect: preview, primary: true };
        const actions = [
          primary,
          { id: "cancel", label: "Cancel", onSelect: cancel },
        ];
        const view = <OverlayActionBar actions={actions} />;
      `),
    ).toEqual([]);
  });

  it("flags custom overlay footers that rebuild shared action controls", () => {
    const findings = check(`
      function DrawerActions() { return <div><button>Save</button></div>; }
      const view = <FullPageDrawer footer={<footer><button>Cancel</button></footer>} />;
    `);
    expect(findings).toContain("customRebuild");
    expect(findings).toContain("rebuild");
  });

  it("flags raw action buttons passed to ResponsiveDialog's footer wrapper", () => {
    const findings = check(`
      const view = <ResponsiveDialog footer={<div><button>Cancel</button></div>} />;
    `);
    expect(findings).toContain("rebuild");
  });

  it("accepts ResponsiveDialog footers composed with the shared action bar", () => {
    expect(
      check(`
        const actions = [
          { id: "save", label: "Save", onSelect: save, primary: true },
          { id: "cancel", label: "Cancel", onSelect: cancel },
        ];
        const view = <ResponsiveDialog footer={<OverlayActionBar actions={actions} />} />;
      `),
    ).toEqual([]);
  });

  it("flags shared DialogFooter composition that renders buttons without the action bar", () => {
    expect(
      check(`
      const view = <Dialog><DialogContent><DialogFooter><Button>Save</Button></DialogFooter></DialogContent></Dialog>;
    `),
    ).toContain("rebuild");
  });

  it("flags a custom component with an unrelated name when a footer uses it", () => {
    const findings = check(`
      function ProjectActions() { return <div><button>Save</button></div>; }
      const view = <Dialog footer={<ProjectActions />} />;
    `);
    expect(findings).toContain("customRebuild");
  });

  it("accepts a compliant action list", () => {
    expect(
      check(`
      const actions = [
        { id: "save", label: "Save", primary: true, onSelect: save },
        { id: "cancel", label: "Cancel", primary: false, onSelect: cancel },
      ];
      const view = <Dialog actions={actions} />;
    `),
    ).toEqual([]);
  });

  it("recognizes conditional callbacks when every branch is function-valued", () => {
    expect(
      check(`
      const actions = [
        { id: "apply", label: "Apply", primary: true, onSelect: busy ? run : () => fallback() },
      ];
      const view = <OverlayActionBar actions={actions} />;
    `),
    ).toEqual([]);
  });

  it("recognizes React useCallback wrappers from named, aliased, namespace, and default imports", () => {
    const fixtures = [
      `import { useCallback } from "react"; const handle = useCallback(() => save(), []);`,
      `import { useCallback as useStable } from "react"; const handle = useStable(() => save(), []);`,
      `import * as React from "react"; const handle = React.useCallback(() => save(), []);`,
      `import React from "react"; const handle = React.useCallback(() => save(), []);`,
    ];
    for (const fixture of fixtures) {
      expect(
        check(`
          ${fixture}
          const actions = [{ id: "save", label: "Save", primary: true, onSelect: handle }];
          const view = <OverlayActionBar actions={actions} />;
        `),
      ).toEqual([]);
    }
  });

  it("rejects optional enum values outside the asset contract", () => {
    const allowed = ["default", "destructive"];
    expect(hasInvalidOptionalEnumValue("destructive", allowed)).toBe(false);
    expect(hasInvalidOptionalEnumValue(undefined, allowed)).toBe(false);
    expect(hasInvalidOptionalEnumValue("danger", allowed)).toBe(true);
  });

  it("does not treat a dynamic template's interpolation fragments as an empty label", () => {
    const source = [
      "const count = 3;",
      "const actions = [{ id: 'apply', label: busy ? 'Applying' : `Apply ${count} recommendations`, primary: true, onSelect: apply }];",
      "const view = <OverlayActionBar actions={actions} />;",
    ].join("\n");
    expect(check(source)).not.toContain("emptyLabel");
  });

  it("defers empty-label judgment when a template consists only of runtime expressions", () => {
    const source = [
      "const label = 'verified';",
      "const rungs = [{ id: label, label: `${label.charAt(0).toUpperCase()}${label.slice(1)}`, complete: true }];",
      "const view = <ProgressLadder rungs={rungs} />;",
    ].join("\n");
    expect(check(source)).not.toContain("emptyLabel");
  });

  it("applies the latest catalog declaration to ordinary collection props", () => {
    const findings = check(`
      const destinations = [
        { id: "home", label: "Home" },
        { label: "Missing a stable id" },
        { id: "overflow", label: "A destination label that is deliberately much longer than the sixteen character budget" },
        { id: "settings", label: "Settings" },
        { id: "help", label: "Help" },
        { id: "extra", label: "Extra" },
      ];
      const view = <BottomNav items={destinations} />;
    `);
    expect(findings).toContain("tooMany");
    expect(findings).toContain("missingField");
    expect(findings).toContain("longLabel");
  });

  it("uses item field names declared by each component contract", () => {
    expect(
      check(`
      const records = [{ id: "r1", title: "An item title" }];
      const view = <CollectionList items={records} />;
    `),
    ).toEqual([]);
    expect(
      check(`
      const records = [{ id: "r1", label: "Wrong field" }];
      const view = <CollectionList items={records} />;
    `),
    ).toContain("missingField");
  });

  it("checks DataTable's component-owned row identity callback without inventing row labels", () => {
    expect(
      check(`
      const rows = [{ statementId: "s1", amount: 42 }];
      const columns = [{ id: "amount", header: "Amount" }];
      const view = <DataTable rows={rows} columns={columns} getRowKey={(row) => row.statementId} />;
    `),
    ).toEqual([]);
    expect(
      check(`
      const rows = [{ statementId: "s1", amount: 42 }];
      const columns = [{ id: "amount", header: "Amount" }];
      const view = <DataTable rows={rows} columns={columns} />;
    `),
    ).toContain("missingField");
  });

  it("inspects known entries inside conditional spreads without treating the spread as a malformed item", () => {
    expect(
      check(`
      const items = [
        ...(enabled ? [{ id: "new", label: t("new"), onSelect: create }] : []),
        { id: "settings", label: t("settings"), onSelect: openSettings },
      ];
      const view = <ContextMenu items={items} />;
    `),
    ).toEqual([]);
  });

  it("accepts data-key expressions as stable collection identities", () => {
    expect(
      check(`
      const source = [{ id: "record", title: "Title" }];
      const records = source.map((item) => ({ id: item.id, title: item.title }));
      const view = <CollectionList items={records} />;
    `),
    ).toEqual([]);
  });

  it("checks label alternatives, excluding tests and formatter inputs", () => {
    const labels = (label: string) => check(`
      const view = <Select options={[{ value: "in_progress", label: ${label} }]} />;
    `);
    expect(labels('value === "" ? "Any" : value.replace(/_/g, " ")')).toEqual([]);
    expect(labels('busy ? " " : "Ready"')).toContain("emptyLabel");
  });

  it("checks inherited action fields, overrides and each possible primary", () => {
    const view = (primary: string) => check(`
      const base = { id: "save", label: "Save", onSelect: save };
      const saveAction = { ...base, primary: true };
      const cancel = { id: "cancel", label: "Cancel", onSelect: close };
      const actions = editing ? [saveAction, cancel] : [${primary}];
      const view = <OverlayActionBar actions={actions} />;
    `);
    expect(view("{ ...cancel, primary: true }")).toEqual([]);
    expect(view("{ ...saveAction, primary: false }")).toContain("primaryCount");
    expect(view('{ ...saveAction, label: " " }')).toContain("emptyLabel");
    expect(view('{ ...{ id: "save" }, primary: true }')).toContain("missingField");
  });

  it("tracks fields through mapped object spreads and respects overrides", () => {
    const options = (row: string, body: string) => check(`
      const source = [${row}];
      const view = <Select options={source.map(item => (${body}))} />;
    `);
    const row = '{ value: "all", label: "All" }';
    expect(options(row, 'item.value ? { ...item, label: "New" } : item')).toEqual([]);
    expect(options(row, "{ value: dynamic(), ...item }")).toEqual([]);
    expect(options(row, "{ ...item, value: dynamic() }")).toContain("unstableID");
    expect(options('{ label: "None" }', "{ ...item }")).toContain("missingField");
  });

  it("accepts a blank Select sentinel as a stable value identity", () => {
    expect(
      check(`
      const options = [{ value: "", label: "Choose a topic" }, { value: "health", label: "Health" }];
      const view = <Select options={options} />;
    `),
    ).toEqual([]);
  });

  it("accepts deterministic enum-to-string values as Select identities", () => {
    expect(
      check(`
      enum Range { DAY = "day", WEEK = "week" }
      const options = [{ value: String(Range.DAY), label: "Day" }, { value: String(Range.WEEK), label: "Week" }];
      const view = <Select options={options} />;
    `),
    ).toEqual([]);
  });

  it("unwraps TypeScript casts around literal collection identities", () => {
    expect(
      check(`
      type Door = "network" | "code";
      const items = [{ id: "network" as Door, label: "Network" }, { id: "code" as Door, label: "Code" }];
      const view = <Tabs items={items} />;
    `),
    ).toEqual([]);
  });

  it("does not count translation keys as rendered label text or identity strings", () => {
    expect(
      check(`
      const facts = [{ value: "4", label: i18n.t("onboarding.plan.resources") }];
      const view = <PlanSummary facts={facts} />;
      const options = [{ value: "attention", label: i18n.t("onboarding.readiness.credentialFilterAttention") }];
      const select = <Select options={options} />;
    `),
    ).toEqual([]);
  });

  it("checks every conditional object alternative without reporting valid fields as missing", () => {
    expect(
      check(`
      const items = [kind === "file"
        ? { id: "open-file", label: "Open file", onSelect: openFile }
        : { id: "open-url", label: "Open link", onSelect: openUrl }];
      const view = <ContextMenu items={items} />;
    `),
    ).toEqual([]);
    expect(
      check(`
      const items = [kind === "file"
        ? { id: "open-file", onSelect: openFile }
        : { id: "open-url", label: "Open link", onSelect: openUrl }];
      const view = <ContextMenu items={items} />;
    `),
    ).toContain("emptyLabel");
  });

  it("checks child component allowlists and maximum child counts", () => {
    const disallowed = check(`
      const view = <Form><Card>Unexpected child</Card></Form>;
    `);
    expect(disallowed).toContain("disallowedChild");

    const excessiveChildren = Array.from(
      { length: 11 },
      (_, index) => `<FormSection key="${index}" />`,
    ).join("");
    expect(check(`const view = <Form>${excessiveChildren}</Form>;`)).toContain("tooManyChildren");
  });

  it("does not count portal-owned AlertDialogs as ResponsiveDialog body children", () => {
    expect(
      check(`
      const view = <ResponsiveDialog><SettingsList /><AlertDialog open /></ResponsiveDialog>;
    `),
    ).toEqual([]);
  });

  it("checks only phone-visible AppShell items against its mobile tab budget", () => {
    expect(
      check(`
      const items = [
        { id: "home", label: "Home" },
        { id: "projects", label: "Projects" },
        { id: "activity", label: "Activity" },
        { id: "reports", label: "Reports" },
        { id: "settings", label: "Settings" },
        { id: "help", label: "Help", mobile: false },
      ];
      const view = <AppShell items={items} />;
    `),
    ).toEqual([]);
    expect(
      check(`
      const items = [
        { id: "home", label: "Home" },
        { id: "projects", label: "Projects" },
        { id: "activity", label: "Activity" },
        { id: "reports", label: "Reports" },
        { id: "settings", label: "Settings" },
        { id: "help", label: "Help" },
      ];
      const view = <AppShell items={items} />;
    `),
    ).toContain("tooMany");
    expect(
      check(`
      const items = [
        { id: "home", label: "Home" },
        { id: "projects", label: "Projects" },
        { id: "activity", label: "Activity" },
        { id: "reports", label: "Reports" },
        { id: "settings", label: "Settings" },
        buildDynamicNavItem(),
      ];
      const view = <AppShell items={items} />;
    `),
    ).toContain("tooMany");
  });
});
