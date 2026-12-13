import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import test from "node:test";
import assert from "node:assert/strict";
import { publicContractAliasDeclaration } from "./public-contract-types.mjs";

const packageRoot = join(fileURLToPath(new URL("..", import.meta.url)));

test("CollectionList public aliases retain custom item inference", async () => {
  const fixtureRoot = await mkdtemp(join(packageRoot, ".rcl-collection-consumer-"));
  try {
    const fixturePath = join(fixtureRoot, "consumer.tsx");
    await writeFile(fixturePath, `
import { CollectionList } from "@vrooli/react-component-library/CollectionList/1.3.11";
import { CollectionList as CurrentList } from "@vrooli/react-component-library/CollectionList/1";
const items = [{ key: "a", display: "Alpha" }];
const list = <CollectionList items={items} label="Records" getKey={(item) => item.key} renderItem={(item) => item.display} />;
// @ts-expect-error The inferred record has no missing field.
const invalid = <CollectionList items={items} label="Records" getKey={(item) => item.missing} />;
const selection = { mode: "multi" as const, selected: [], onChange: (keys: string[]) => {}, selectable: (row: typeof items[number]) => row.key ? false as const : "Unavailable" };
const current = <CurrentList items={items} label="Records" getKey={row => row.key} renderItem={row => row.display} selection={selection} />;
// @ts-expect-error Selection must use the inferred row type.
const badSelection = <CurrentList items={items} label="Records" selection={{ ...selection, selectable: (row: { other: string }) => row.other }} />;
void [list, invalid, current, badSelection];
`);
    const program = ts.createProgram([fixturePath], {
      target: ts.ScriptTarget.ES2022,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
      jsx: ts.JsxEmit.ReactJSX,
      strict: true,
      skipLibCheck: true,
      noEmit: true,
      baseUrl: packageRoot,
    });
    const diagnostics = ts.getPreEmitDiagnostics(program);
    assert.deepEqual(diagnostics.map((item) => ts.flattenDiagnosticMessageText(item.messageText, "\n")), []);
  } finally {
    await rm(fixtureRoot, { recursive: true, force: true });
  }
});

test("public version alias applies its versioned collection contract", async () => {
  const aliasDeclaration = await readFile(
    join(packageRoot, "dist", "exports", "BottomNav", "1.5.8.d.ts"),
    "utf8",
  );
  assert.match(
    aliasDeclaration,
    /ContractedComponent<typeof __rclSource\.BottomNav, "react-component-library:BottomNav@1\.5\.8", "items", "items", true>/,
    "the emitted public alias selects the contract for its own exact version",
  );
  const fixtureRoot = await mkdtemp(
    join(packageRoot, ".rcl-contract-consumer-"),
  );
  const fixturePath = join(fixtureRoot, "consumer.tsx");
  try {
    await writeFile(
      fixturePath,
      `
import { BottomNav } from "@vrooli/react-component-library/BottomNav/1.5.8";

const valid = <BottomNav label="Primary navigation" items={[
  { id: "one", label: "One", icon: null },
  { id: "two", label: "Two", icon: null },
  { id: "three", label: "Three", icon: null },
  { id: "four", label: "Four", icon: null },
  { id: "five", label: "Five", icon: null },
]} />;

// @ts-expect-error BottomNav@1.5.8 allows at most five literal items.
const tooMany = <BottomNav label="Primary navigation" items={[
  { id: "one", label: "One", icon: null },
  { id: "two", label: "Two", icon: null },
  { id: "three", label: "Three", icon: null },
  { id: "four", label: "Four", icon: null },
  { id: "five", label: "Five", icon: null },
  { id: "six", label: "Six", icon: null },
]} />;

const propsStillAvailable = <BottomNav
  label="Primary navigation"
  presentation="flow"
  safeArea="none"
  activeIndicator="static"
  className="primary-nav"
  onItemSelect={(item, event) => { item.id satisfies string; event.preventDefault(); }}
  items={[{ id: "home", label: "Home", icon: null }]}
/>;
void [valid, tooMany, propsStillAvailable];
`,
    );

    const options = {
      target: ts.ScriptTarget.ES2022,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
      jsx: ts.JsxEmit.ReactJSX,
      strict: true,
      skipLibCheck: true,
      noEmit: true,
      baseUrl: packageRoot,
    };
    const program = ts.createProgram([fixturePath], options);
    const diagnostics = ts.getPreEmitDiagnostics(program);
    assert.deepEqual(
      diagnostics.map((diagnostic) =>
        ts.flattenDiagnosticMessageText(diagnostic.messageText, "\n"),
      ),
      [],
      diagnostics
        .map((diagnostic) => {
          const position = diagnostic.file?.getLineAndCharacterOfPosition(
            diagnostic.start ?? 0,
          );
          const location = position
            ? `${diagnostic.file.fileName}:${position.line + 1}:${position.character + 1}`
            : "TypeScript";
          return `${location} TS${diagnostic.code}: ${ts.flattenDiagnosticMessageText(diagnostic.messageText, "\n")}`;
        })
        .join("\n"),
    );
  } finally {
    await rm(fixtureRoot, { recursive: true, force: true });
  }
});

test("collection-only public aliases enforce each declared collection", async () => {
  const aliasDeclaration = await readFile(
    join(packageRoot, "dist", "exports", "DataTable", "1.4.10.d.ts"),
    "utf8",
  );
  for (const property of ["rows", "columns", "filters", "rowActions"]) {
    assert.ok(aliasDeclaration.includes(`"${property}", "collection"`), `${property} gets its collection contract`);
  }
  const fixtureRoot = await mkdtemp(join(packageRoot, ".rcl-collection-contract-consumer-"));
  const fixturePath = join(fixtureRoot, "consumer.tsx");
  try {
    await writeFile(fixturePath, `
import { DataTable } from "@vrooli/react-component-library/DataTable/1.4.10";
const row = { name: "Alpha" };
const valid = <DataTable rows={[row]} getRowKey={(item) => item.name} caption="Records" columns={[{ id: "name", header: "Name", accessor: (item) => item.name }]} filters={[{ id: "all", label: "All", predicate: (item) => item.name === "Alpha" }]} rowActions={[{ id: "open", label: "Open", onSelect: (item) => { item.name; } }]} />;
// @ts-expect-error Collection contracts require the declared filter id and label.
const invalid = <DataTable rows={[row]} getRowKey={(item) => item.name} caption="Records" columns={[{ id: "name", header: "Name", accessor: (item) => item.name }]} filters={[{ label: "All", predicate: (item) => item.name === "Alpha" }]} rowActions={[{ id: "open", label: "Open", onSelect: (item) => { item.name; } }]} />;
void [valid, invalid];
`);
    const program = ts.createProgram([fixturePath], {
      target: ts.ScriptTarget.ES2022,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
      jsx: ts.JsxEmit.ReactJSX,
      strict: true,
      skipLibCheck: true,
      noEmit: true,
      baseUrl: packageRoot,
    });
    const diagnostics = ts.getPreEmitDiagnostics(program);
    assert.deepEqual(diagnostics.map((item) => ts.flattenDiagnosticMessageText(item.messageText, "\n")), []);
  } finally {
    await rm(fixtureRoot, { recursive: true, force: true });
  }
});

test("coverage-cohort public aliases and generated contract keys retain exact directory identity", async () => {
  const cohort = [
    { name: "AppShell", version: "2.1.10", contractVersion: "2.1.10" },
    { name: "AsyncBoundary", version: "1.0.12", contractVersion: "1.0.12" },
    { name: "BottomNav", version: "1.5.8", contractVersion: "1.5.8" },
    { name: "List", version: "1.2.2", contractVersion: "1.2.2" },
    {
      name: "AppNotificationSettings",
      version: "1.0.7",
      contractVersion: "1.0.7",
    },
    { name: "page-section", version: "0.1.1", contractVersion: "0.1.1" },
  ];
  for (const { name, version } of cohort) {
    const declaration = await readFile(
      join(packageRoot, "dist", "exports", name, `${version}.d.ts`),
      "utf8",
    );
    assert.ok(
      declaration.includes(`components/${name}/versions/${version}/`),
      `${name}@${version} public alias resolves to its exact version directory`,
    );
    if (["AppShell", "BottomNav", "List"].includes(name)) {
      assert.ok(
        declaration.includes(`react-component-library:${name}@${version}`),
        `${name}@${version} typed facade uses the exact contract ID`,
      );
    }
  }

  const generatedLimits = await readFile(
    join(
      packageRoot,
      "..",
      "..",
      "scenarios",
      "react-component-library",
      "library",
      "usage-contracts",
      "generated-contract-limits.ts",
    ),
    "utf8",
  );
  for (const { name, contractVersion } of cohort) {
    assert.ok(
      generatedLimits.includes(`"react-component-library:${name}@${contractVersion}"`),
      `${name} active contract is generated under its exact version directory identity`,
    );
  }
});

test("public alias facade derives its contract identity from versioned JSON without source annotations", async () => {
  const fixtureRoot = await mkdtemp(join(packageRoot, ".rcl-contract-source-"));
  const libraryRoot = join(fixtureRoot, "library");
  const aliasRoot = join(fixtureRoot, "exports", "BottomNav");
  const version = "1.5.8";
  const versionRoot = join(
    libraryRoot,
    "components",
    "BottomNav",
    "versions",
    version,
  );
  const sourcePath = join(versionRoot, "BottomNav.tsx");
  try {
    const contractPath = join(
      packageRoot,
      "..",
      "..",
      "scenarios",
      "react-component-library",
      "library",
      "components",
      "BottomNav",
      "versions",
      version,
      "usage-contract.json",
    );
    const sourceContractText = await readFile(contractPath, "utf8");
    const contract = JSON.parse(sourceContractText);
    const contractText = `${JSON.stringify({ ...contract, version: "1.5.7" }, null, 2)}\n`;
    await mkdir(versionRoot, { recursive: true });
    await mkdir(aliasRoot, { recursive: true });
    await writeFile(
      sourcePath,
      `
export interface Item { id?: string; label?: string; icon?: null; }
export interface BottomNavProps { items: readonly Item[]; label: string; }
export const BottomNav = (_props: BottomNavProps) => null;
`,
    );
    await writeFile(join(versionRoot, "usage-contract.json"), contractText);
    const source = await readFile(sourcePath, "utf8");
    assert.doesNotMatch(source, /ContractItems|ContractedComponent/);

    const sourceSpecifier = relative(
      aliasRoot,
      sourcePath.replace(/\.tsx$/, ".js"),
    );
    const helperPath = relative(
      aliasRoot,
      join(packageRoot, "dist", "usage-contracts", "public-contract-types"),
    );
    const declaration = await publicContractAliasDeclaration({
      libraryRoot,
      resolution: {
        kind: "components",
        name: "BottomNav",
        version,
        source: `components/BottomNav/versions/${version}/BottomNav.tsx`,
      },
      sourceSpecifier: sourceSpecifier.startsWith(".")
        ? sourceSpecifier
        : `./${sourceSpecifier}`,
      helperSpecifier: helperPath.startsWith(".")
        ? helperPath
        : `./${helperPath}`,
    });
    const declarationPath = join(aliasRoot, `${version}.d.ts`);
    await writeFile(declarationPath, declaration);
    assert.match(
      declaration,
      /ContractedComponent<typeof __rclSource\.BottomNav, "react-component-library:BottomNav@1\.5\.8", "items", "items", true>/,
    );
    const generatedLimits = await readFile(
      join(
        packageRoot,
        "..",
        "..",
        "scenarios",
        "react-component-library",
        "library",
        "usage-contracts",
        "generated-contract-limits.ts",
      ),
      "utf8",
    );
    assert.ok(Number.isInteger(contract.items.maximumCount));
    assert.match(
      generatedLimits,
      new RegExp(
        `"react-component-library:BottomNav@${version}"[\\s\\S]{0,220}maximumItems: ${contract.items.maximumCount}`,
      ),
    );
    for (const requiredField of contract.items.requiredFields) {
      assert.match(
        generatedLimits,
        new RegExp(
          `"react-component-library:BottomNav@${version}"[\\s\\S]{0,220}"${requiredField}"`,
        ),
      );
    }

    const consumerPath = join(fixtureRoot, "consumer.tsx");
    await writeFile(
      consumerPath,
      `
import { BottomNav } from "./exports/BottomNav/1.5.8";
const valid = <BottomNav label="Primary" items={[
  { id: "one", label: "One" }, { id: "two", label: "Two" },
  { id: "three", label: "Three" }, { id: "four", label: "Four" },
  { id: "five", label: "Five" },
]} />;
// @ts-expect-error required id and label fields come from the versioned contract.
const missingContractFields = <BottomNav label="Primary" items={[{ label: "No id" }]} />;
// @ts-expect-error the versioned contract permits at most five literal items.
const tooMany = <BottomNav label="Primary" items={[
  { id: "one", label: "One" }, { id: "two", label: "Two" },
  { id: "three", label: "Three" }, { id: "four", label: "Four" },
  { id: "five", label: "Five" }, { id: "six", label: "Six" },
]} />;
void [valid, missingContractFields, tooMany];
`,
    );
    const program = ts.createProgram([consumerPath], {
      target: ts.ScriptTarget.ES2022,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
      jsx: ts.JsxEmit.ReactJSX,
      strict: true,
      skipLibCheck: true,
      noEmit: true,
      baseUrl: packageRoot,
    });
    const diagnostics = ts.getPreEmitDiagnostics(program);
    assert.deepEqual(
      diagnostics.map((diagnostic) =>
        ts.flattenDiagnosticMessageText(diagnostic.messageText, "\n"),
      ),
      [],
      diagnostics
        .map(
          (diagnostic) =>
            `TS${diagnostic.code}: ${ts.flattenDiagnosticMessageText(diagnostic.messageText, "\n")}`,
        )
        .join("\n"),
    );
  } finally {
    await rm(fixtureRoot, { recursive: true, force: true });
  }
});

test("wrapped generic row payloads flow through packaged render, select and reorder callbacks", async () => {
  const fixtureRoot = await mkdtemp(join(packageRoot, ".rcl-generic-row-consumer-"));
  try {
    const fixturePath = join(fixtureRoot, "consumer.tsx");
    const rows = Array.from({ length: 21 }, (_, index) =>
      `{ id: "r${index}", label: "Role", value: { profile: { command: "check" } } }`
    ).join(", ");
    await writeFile(fixturePath, `
import { Sortable } from "@vrooli/react-component-library/Sortable/1.1.4";
import { MasterDetail } from "@vrooli/react-component-library/MasterDetail/1.0.12";

const roles = [{ id: "review", label: "Review", title: "Review", value: { profile: { command: "check" } } }];
const sortable = <Sortable items={roles}
  renderItem={(row, state) => row.value.profile.command + state.index}
  onReorder={(rows, signal) => { rows[0]?.value.profile.command.toUpperCase(); signal.aborted satisfies boolean; }} />;
const detail = <MasterDetail items={roles}
  renderDetail={(row) => row.value.profile.command}
  onSelect={(row) => { row.value.profile.command.toUpperCase(); }} />;
// @ts-expect-error The inferred payload has no executable field.
const invalidPayload = <Sortable items={roles} renderItem={(row) => row.value.profile.executable} />;
// @ts-expect-error Sortable's literal collection is capped at twenty rows.
const exceedsContract = <Sortable items={[${rows}]} />;
// @ts-expect-error Sortable's item still requires a value.
const missingValue = <Sortable items={[{id: "no-value", label: "No value"}]} />;
void [sortable, detail, invalidPayload, exceedsContract, missingValue];
`);
    const program = ts.createProgram([fixturePath], {
      target: ts.ScriptTarget.ES2022,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
      jsx: ts.JsxEmit.ReactJSX,
      strict: true,
      skipLibCheck: true,
      noEmit: true,
      baseUrl: packageRoot,
    });
    const diagnostics = ts.getPreEmitDiagnostics(program);
    assert.deepEqual(diagnostics.map((item) => ts.flattenDiagnosticMessageText(item.messageText, "\n")), []);
  } finally {
    await rm(fixtureRoot, { recursive: true, force: true });
  }
});
