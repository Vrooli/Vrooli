import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const scripts = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(scripts, "../../../..");

test("check all consumer source extensions and surface incomplete coverage", (t) => {
  const root = fs.mkdtempSync(path.join(repo, ".usage-fixture-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const misuse = 'import { Form } from "@vrooli/react-component-library/Form/1";\n' +
    'import { Button } from "@vrooli/react-component-library/Button/1";\n' +
    '/* eslint-disable no-console */ export const Example = () => <Form><Button>Save</Button></Form>;';
  for (const ext of ["jsx", "js", "tsx", "test.jsx"]) {
    fs.writeFileSync(path.join(root, "example." + ext), misuse);
  }
  fs.writeFileSync(path.join(root, "broken.ts"), "export const = ;");
  const scan = target => spawnSync(process.execPath, [path.join(scripts, "check-usage-contracts.mjs"),
    "--roots", path.relative(repo, target), "--json"], { encoding: "utf8" });
  const run = scan(root);
  assert.equal(run.status, 1, run.stderr);
  const { fleet, findings } = JSON.parse(run.stdout);
  assert.deepEqual(findings.map(f => [path.basename(f.file), f.code]).sort(), [
    ["broken.ts", "scan_error"],
    ["example.js", "disallowedChild"],
    ["example.jsx", "disallowedChild"],
    ["example.tsx", "disallowedChild"],
  ]);
  assert.equal(fleet.files, 3);
  assert.equal(fleet.byContract.Form, 3);
  assert.equal(fleet.byContract.scan_error, 1);
  const single = scan(path.join(root, "example.jsx"));
  assert.equal(single.status, 1);
  assert.equal(JSON.parse(single.stdout).fleet.files, 1);
  const missing = scan(path.join(root, "missing.jsx"));
  assert.notEqual(missing.status, 0);
  assert.match(missing.stderr, /Missing consumer root/);
});
