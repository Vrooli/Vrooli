import assert from "node:assert/strict";
import { mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { checkFleetSourceInvariants } from "./fleet-source-invariants.mjs";

const emptyRegistry = { rules: ["duplicate-source", "unreachable-route", "dead-link", "non-rcl-control"], exceptions: [] };

async function fixture(t) {
  const root = await mkdtemp(join(tmpdir(), "rcl-source-invariants-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const src = join(root, "demo", "ui", "src");
  await mkdir(src, { recursive: true });
  return { root, src };
}

test("clean source passes with route in navigation data and RCL control", async (t) => {
  const { root, src } = await fixture(t);
  await mkdir(join(src, "layout"));
  await writeFile(join(src, "App.tsx"), `import { Button } from "@vrooli/react-component-library/Button/1.0.0";\nexport const App = () => <><Route path="/home" /><Button onClick={() => {}}>Go</Button></>;\n`);
  await writeFile(join(src, "layout", "navigation.ts"), `export const items = [{ path: "/home" }];\n`);
  assert.deepEqual(await checkFleetSourceInvariants(root, emptyRegistry), { schema: "rcl-fleet-source-invariants/v1", passed: true, findings: [], exceptions: [] });
});

const plantViolation = {
  "duplicate-source": async (src) => {
    const duplicate = `export const Shared = () => null;\n`;
    await writeFile(join(src, "copy-a.tsx"), duplicate);
    await writeFile(join(src, "copy-b.tsx"), duplicate);
  },
  "unreachable-route": async (src) => {
    await mkdir(join(src, "layout"));
    await writeFile(join(src, "App.tsx"), `export const App = () => <Route path="/hidden" />;\n`);
    await writeFile(join(src, "layout", "navigation.ts"), `export const items = [{ path: "/home" }];\n`);
  },
  "dead-link": async (src) => {
    await writeFile(join(src, "App.tsx"), `import { Link } from "react-router-dom";\nexport const App = () => <><Route path="/home" /><Link to="/missing">x</Link></>;\n`);
  },
  "non-rcl-control": async (src) => writeFile(join(src, "App.tsx"), `export const App = () => <button onClick={() => {}}>Go</button>;\n`),
};

for (const rule of emptyRegistry.rules) test(`${rule} rejects its planted violation with an actionable location`, async (t) => {
  const { root, src } = await fixture(t);
  await plantViolation[rule](src);
  const result = await checkFleetSourceInvariants(root, emptyRegistry);
  const finding = result.findings.find((item) => item.rule === rule);
  assert.equal(result.passed, false);
  assert.ok(finding?.path);
  if (rule === "duplicate-source") assert.match(finding.message, /copy-a\.tsx/);
  if (rule === "unreachable-route") assert.match(finding.message, /\/hidden/);
  if (rule === "dead-link") assert.match(finding.message, /\/missing/);
  if (rule === "non-rcl-control") assert.match(finding.message, /button at line 1/);
});

test("only a named exception matching the exact finding suppresses it", async (t) => {
  const { root, src } = await fixture(t);
  await writeFile(join(src, "App.tsx"), `export const App = () => <button onClick={() => {}}>Go</button>;\n`);
  const registry = { ...emptyRegistry, exceptions: [{ id: "APP-LEGACY-1", rule: "non-rcl-control", scenario: "demo", path: "demo/ui/src/App.tsx", selector: "button:1", reason: "native button required by embedded third-party widget" }] };
  const result = await checkFleetSourceInvariants(root, registry);
  assert.deepEqual(result.findings, []);
  assert.deepEqual(result.exceptions.map((exception) => exception.id), ["APP-LEGACY-1"]);
});
