import assert from "node:assert/strict";
import { mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { deriveVersionSurfaces } from "./derive-props.mjs";

test("only proven static foundations have no component prop surface", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "rcl-props-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const constants = 'export const data = { colors: ["red"] } as const; export const theme = { data: data };';
  const fixtures = [
    ["Palette", "foundation", constants, "not-component"],
    ["BrokenButton", "component", constants, "underived"],
    ["Missing", "foundation", "export const data = unknownImport;", "underived"],
    ["Empty", "foundation", "export type T = string;", "underived"],
    ["Widget", "foundation", constants + "export function Widget(props: any) { return null; }", "underived"],
  ];
  const versions = [];
  for (const [asset, assetKind, source] of fixtures) {
    const dir = join(root, asset, "versions", "1.0.0");
    await mkdir(dir, { recursive: true });
    await writeFile(join(root, asset, "component.json"), JSON.stringify({ assetKind }));
    await writeFile(join(dir, asset + ".tsx"), source);
    versions.push({ dir });
  }
  const surfaces = await deriveVersionSurfaces(versions, { libraryRoot: root });
  assert.deepEqual(surfaces.map((s) => s.status), fixtures.map((f) => f[3]));
});
