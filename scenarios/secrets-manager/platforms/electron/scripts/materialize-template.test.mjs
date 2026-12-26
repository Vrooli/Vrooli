import { execFileSync } from "node:child_process";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { platform, tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { materializeTemplate, ROOT_TEMPLATE_FILES, TEMPLATE_FILES } from "./materialize-template.mjs";

const templateRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../../scenario-to-desktop/templates/vanilla",
);

const hash = (bytes) => createHash("sha256").update(bytes).digest("hex");

test("all materializer destinations have explicit Git ignore rules", async () => {
  const ignore = new Set((await readFile(new URL("../.gitignore", import.meta.url), "utf8")).split(/\r?\n/));
  for (const name of TEMPLATE_FILES) {
    const destination = ROOT_TEMPLATE_FILES.has(name) ? name : `src/${name}`;
    assert.ok(ignore.has(`/${destination}`), `missing ignore rule for ${destination}`);
  }
});

async function copyTemplateFixture(target) {
  for (const relativePath of ["main.ts", ...TEMPLATE_FILES]) {
    const destination = path.join(target, relativePath);
    await mkdir(path.dirname(destination), { recursive: true });
    await writeFile(destination, await readFile(path.join(templateRoot, relativePath)));
  }
}

test("help and invalid arguments exit before template resolution", () => {
  const script = fileURLToPath(new URL("./materialize-template.mjs", import.meta.url));
  const options = {
    encoding: "utf8",
    env: { ...process.env, VROOLI_SCENARIO_TO_DESKTOP_TEMPLATE_ROOT: path.join(script, "invalid") },
  };
  assert.match(execFileSync(process.execPath, [script, "--help"], options), /^Usage:/);
  assert.throws(
    () => execFileSync(process.execPath, [script, "--unknown"], { ...options, stdio: "pipe" }),
    /ERR_PARSE_ARGS_UNKNOWN_OPTION/,
  );
});

test("regenerates the canonical shell and renders the product splash", async () => {
  const scratch = await mkdtemp(path.join(tmpdir(), "secrets-manager-electron-"));
  try {
    const result = await materializeTemplate({ targetRoot: scratch, templateRoot });
    assert.equal(result.results.length, TEMPLATE_FILES.length);
    for (const relativePath of TEMPLATE_FILES) {
      const expected = await readFile(path.join(templateRoot, relativePath));
      const isBuildFile = relativePath === "tsconfig.json" || relativePath.startsWith("scripts/");
      const actual = await readFile(path.join(scratch, isBuildFile ? "" : "src", relativePath));
      if (relativePath === "splash.html") {
        const html = actual.toString("utf8");
        const name = (await readFile(new URL("../../../name.txt", import.meta.url), "utf8")).trim();
        assert.ok(html.includes(`<title>${name} - Loading</title>`));
        assert.ok(html.includes(`src="assets/icon.png" alt="${name} Icon"`));
        assert.match(html, /#ff893aaa/);
        assert.doesNotMatch(html, /\{\{[A-Z][A-Z0-9_]*\}\}/);
      } else {
        assert.deepEqual(actual, expected, relativePath);
      }
    }
    execFileSync(process.execPath, [path.join(scratch, "scripts/setup-dmg-license.js")]);
    if (platform() !== "darwin") {
      const stub = path.join(scratch, "node_modules/dmg-license");
      const metadata = JSON.parse(await readFile(path.join(stub, "package.json"), "utf8"));
      assert.equal(metadata.name, "dmg-license");
      assert.match(await readFile(path.join(stub, metadata.main), "utf8"), /module.exports = {};/);
    }
  } finally {
    await rm(scratch, { recursive: true, force: true });
  }
});

test("does not overwrite an app-owned file at an allowlisted path", async () => {
  const scratch = await mkdtemp(path.join(tmpdir(), "secrets-manager-electron-"));
  const relativePath = TEMPLATE_FILES[0];
  const targetPath = path.join(scratch, "src", relativePath);
  try {
    await mkdir(path.dirname(targetPath), { recursive: true });
    await writeFile(targetPath, "app-owned override\n");
    await assert.rejects(
      materializeTemplate({ targetRoot: scratch, templateRoot }),
      /refusing to overwrite app-owned Electron source/,
    );
    assert.equal(await readFile(targetPath, "utf8"), "app-owned override\n");
  } finally {
    await rm(scratch, { recursive: true, force: true });
  }
});

test("updates a previous generated file after the canonical template changes", async () => {
  const scratch = await mkdtemp(path.join(tmpdir(), "secrets-manager-electron-"));
  const template = await mkdtemp(path.join(tmpdir(), "scenario-to-desktop-template-"));
  const relativePath = TEMPLATE_FILES[0];
  const sourcePath = path.join(template, relativePath);
  const targetPath = path.join(scratch, "src", relativePath);
  try {
    await copyTemplateFixture(template);
    const original = await readFile(sourcePath);
    await materializeTemplate({ targetRoot: scratch, templateRoot: template });
    const updated = Buffer.concat([original, Buffer.from("\n// canonical template update\n")]);
    await writeFile(sourcePath, updated);
    const result = await materializeTemplate({ targetRoot: scratch, templateRoot: template });
    assert.equal(result.results.find(({ relativePath: pathName }) => pathName === relativePath)?.action, "updated");
    assert.deepEqual(await readFile(targetPath), updated);
  } finally {
    await rm(scratch, { recursive: true, force: true });
    await rm(template, { recursive: true, force: true });
  }
});

test("recovers when a canonical update was interrupted after some generated writes", async () => {
  const scratch = await mkdtemp(path.join(tmpdir(), "secrets-manager-electron-"));
  const template = await mkdtemp(path.join(tmpdir(), "scenario-to-desktop-template-"));
  const relativePath = TEMPLATE_FILES[0];
  const sourcePath = path.join(template, relativePath);
  const targetPath = path.join(scratch, "src", relativePath);
  const receiptPath = path.join(scratch, ".generated-template-receipt.json");
  try {
    await copyTemplateFixture(template);
    const original = await readFile(sourcePath);
    await materializeTemplate({ targetRoot: scratch, templateRoot: template });

    const revisionOne = Buffer.concat([original, Buffer.from("\n// interrupted revision one\n")]);
    const revisionTwo = Buffer.concat([revisionOne, Buffer.from("// canonical revision two\n")]);
    const revisionThree = Buffer.concat([revisionTwo, Buffer.from("// canonical revision three\n")]);
    await writeFile(sourcePath, revisionOne);
    await writeFile(targetPath, revisionOne);
    const receipt = JSON.parse(await readFile(receiptPath, "utf8"));
    receipt.pending = {
      [relativePath]: { from: hash(revisionOne), to: hash(revisionTwo) },
    };
    await writeFile(receiptPath, `${JSON.stringify(receipt, null, 2)}\n`);

    await writeFile(sourcePath, revisionThree);
    const result = await materializeTemplate({ targetRoot: scratch, templateRoot: template });
    assert.equal(result.results.find(({ relativePath: pathName }) => pathName === relativePath)?.action, "updated");
    assert.deepEqual(await readFile(targetPath), revisionThree);
    const finalized = JSON.parse(await readFile(receiptPath, "utf8"));
    assert.equal(finalized.pending, undefined);
    assert.equal(finalized.files[relativePath], hash(revisionThree));
  } finally {
    await rm(scratch, { recursive: true, force: true });
    await rm(template, { recursive: true, force: true });
  }
});

test("preflights the full allowlist before writing any generated file", async () => {
  const scratch = await mkdtemp(path.join(tmpdir(), "secrets-manager-electron-"));
  const template = await mkdtemp(path.join(tmpdir(), "scenario-to-desktop-template-"));
  const first = TEMPLATE_FILES[0];
  try {
    await copyTemplateFixture(template);
    await materializeTemplate({ targetRoot: scratch, templateRoot: template });
    const firstTarget = path.join(scratch, "src", first);
    const secondTarget = path.join(scratch, "tsconfig.json");
    const firstBefore = await readFile(firstTarget);
    await writeFile(path.join(template, first), Buffer.concat([firstBefore, Buffer.from("\n// update\n")]));
    await writeFile(secondTarget, "app-owned override\n");
    await assert.rejects(
      materializeTemplate({ targetRoot: scratch, templateRoot: template }),
      /refusing to overwrite app-owned Electron source/,
    );
    assert.deepEqual(await readFile(firstTarget), firstBefore);
    assert.equal(await readFile(secondTarget, "utf8"), "app-owned override\n");
  } finally {
    await rm(scratch, { recursive: true, force: true });
    await rm(template, { recursive: true, force: true });
  }
});

test("fails closed on an existing materialization lock", async () => {
  const scratch = await mkdtemp(path.join(tmpdir(), "secrets-manager-electron-"));
  const lockPath = path.join(scratch, ".generated-template-receipt.lock");
  try {
    await writeFile(lockPath, `${JSON.stringify({ pid: process.pid })}\n`);
    await assert.rejects(
      materializeTemplate({ targetRoot: scratch, templateRoot }),
      new RegExp(`template materialization lock exists \\(PID ${process.pid}\\)`),
    );
    assert.equal(await readFile(lockPath, "utf8"), `${JSON.stringify({ pid: process.pid })}\n`);
  } finally {
    await rm(scratch, { recursive: true, force: true });
  }
});

test("the direct distribution retains its app-specific preload and handlers", async () => {
  for (const file of TEMPLATE_FILES) {
    assert.doesNotMatch(file, /^(preload\.ts|auth\/|ipc\/|native\/)/);
  }
  const preload = await readFile(new URL("../src/preload.ts", import.meta.url), "utf8");
  assert.match(preload, /exposeInMainWorld\("__VROOLI_DISTRIBUTION__", "direct"\)/);
  assert.match(preload, /installationId: string;/);
  assert.match(preload, /ipcRenderer\.invoke\("auth:connect-desktop", options\)/);
  assert.match(preload, /systemTray: true/);
  assert.match(preload, /autoUpdater: true/);
  assert.doesNotMatch(preload, /FULL DESKTOP BRIDGE|\{\{|auth:get-credit|auth:set-credit|components:|panInsertion/);
});

test("packaging rejects an older product, version or UI entry without changing the bundle", async () => {
  const { default: checkBundle } = await import("./check-bundle.js");
  const scratch = await mkdtemp(path.join(tmpdir(), "desktop-payload-"));
  const projectDir = path.join(scratch, "platforms/electron");
  const check = () => checkBundle({ packager: { projectDir } });
  try {
    await mkdir(path.join(projectDir, "bundle/ui/dist"), { recursive: true });
    await mkdir(path.join(scratch, "ui/dist"), { recursive: true });
    await writeFile(path.join(scratch, "name.txt"), "Fixture\n");
    await writeFile(path.join(projectDir, "package.json"), JSON.stringify({version: "1", build: { productName: "Fixture" }}));
    await writeFile(path.join(scratch, "ui/dist/index.html"), "current");
    const payload = path.join(projectDir, "bundle/ui/dist/index.html");
    const manifest = path.join(projectDir, "bundle/bundle.json");
    await writeFile(payload, "current");
    for (const app of [{name: "Old", version: "1"}, {name: "Fixture", version: "0"}]) {
      await writeFile(manifest, JSON.stringify({app}));
      await assert.rejects(check(), /does not match/);
    }
    await writeFile(manifest, JSON.stringify({app: {name: "Fixture", version: "1"}}));
    await check();
    await writeFile(payload, "earlier");
    await assert.rejects(check(), /does not match/);
    assert.equal(await readFile(payload, "utf8"), "earlier");
  } finally {
    await rm(scratch, {recursive: true, force: true});
  }
});
