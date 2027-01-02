#!/usr/bin/env node
// Builds the Book Studio Rive scenes in ui/motion/<scene>/ into
// ui/src/features/motion/assets/<scene>.riv and writes manifest.json.
//
//   node scripts/build-motion.mjs                 publish every scene (counts against the Rive plan's monthly allowance)
//   node scripts/build-motion.mjs --only=shelf    publish one scene, keep the others' manifest entries
//   node scripts/build-motion.mjs --check         verify + inspect every scene; publishes nothing, writes nothing
//
// Publishing needs `rive login`. Each publish counts against the Workspace's
// monthly CLI allowance (50 on the Free plan); --check is free and offline.

import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const UI_DIR = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const MOTION_DIR = join(UI_DIR, "motion");
const ASSETS_DIR = join(UI_DIR, "src", "features", "motion", "assets");
const MANIFEST = join(ASSETS_DIR, "manifest.json");

// One entry per scene. `class` is "stage" (a full view, owns layout-sized
// canvas) or "micro" (a small inline element).
const SCENES = [
  { id: "shelf", class: "stage" },
  { id: "seal", class: "micro" },
];

const args = process.argv.slice(2);
const checkOnly = args.includes("--check");
const onlyArg = args.find((a) => a.startsWith("--only="));
const only = onlyArg ? onlyArg.slice("--only=".length).split(",").filter(Boolean) : null;
if (only) {
  const unknown = only.filter((id) => !SCENES.some((s) => s.id === id));
  if (unknown.length) fail(`unknown scene(s): ${unknown.join(", ")}; known: ${SCENES.map((s) => s.id).join(", ")}`);
}
const selected = SCENES.filter((s) => !only || only.includes(s.id));

function fail(message) {
  console.error(`build-motion: ${message}`);
  process.exit(1);
}

function run(cmd, cmdArgs, opts = {}) {
  const res = spawnSync(cmd, cmdArgs, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024, ...opts });
  if (res.error) fail(`could not run ${cmd}: ${res.error.message}`);
  return { status: res.status, stdout: res.stdout ?? "", stderr: res.stderr ?? "", all: `${res.stdout ?? ""}\n${res.stderr ?? ""}` };
}

function cliVersion() {
  const res = run("rive", ["--version"]);
  const m = res.all.match(/rive\s+(\d+\.\d+\.\d+)/);
  if (!m) fail(`could not read the rive CLI version from: ${res.all.trim()}`);
  return m[1];
}

function projectName(dir) {
  const yaml = readFileSync(join(dir, "rive.yaml"), "utf8");
  const m = yaml.match(/^name:\s*(\S+)\s*$/m);
  if (!m) fail(`${dir}/rive.yaml has no name`);
  return m[1];
}

function verify(scene, dir) {
  const v = run("rive", [dir, "--verify"]);
  if (v.status !== 0) fail(`${scene.id}: rive --verify failed\n${v.all.trim()}`);
  const summary = run("rive", ["inspect", dir, "--summary"]);
  if (summary.status !== 0) fail(`${scene.id}: rive inspect --summary failed\n${summary.all.trim()}`);
  const parsed = JSON.parse(summary.stdout);
  const problems = parsed.problems ?? [];
  const warnings = v.all.split("\n").filter((l) => /warning/i.test(l) && !/0 warnings/.test(l));
  return { problems, warnings };
}

// The view-model contract a host binds to: every view model, its properties
// and types, plus which artboard and state machine play by default.
function contract(dir) {
  const res = run("rive", ["inspect", dir, "--json"]);
  if (res.status !== 0) fail(`inspect --json failed for ${dir}\n${res.all.trim()}`);
  const tree = JSON.parse(res.stdout);
  const artboard = (tree.artboards ?? []).find((a) => a.id === tree.defaultArtboard?.id) ?? tree.artboards?.[0];
  const machines = (artboard?.children ?? []).filter((c) => c.type === "StateMachine");
  const stateMachine = machines.find((m) => m.id === artboard?.defaultStateMachineId) ?? machines[0];
  const viewModels = (tree.roots ?? [])
    .filter((r) => r.type === "ViewModel")
    .map((vm) => ({
      name: vm.name,
      properties: (vm.children ?? [])
        .filter((c) => c.type?.startsWith("ViewModelProperty"))
        .map((c) => ({ name: c.name, type: c.type.replace(/^ViewModelProperty/, "").replace(/^AssetImage$/, "image").toLowerCase() })),
      instances: (vm.children ?? []).filter((c) => c.type === "ViewModelInstance").map((c) => c.name),
    }));
  const boundVm = (tree.roots ?? []).find((r) => r.type === "ViewModel" && r.id === artboard?.viewModelId);
  return {
    artboard: artboard?.name ?? null,
    stateMachine: stateMachine?.name ?? null,
    viewModel: boundVm?.name ?? null,
    viewModels,
  };
}

function publish(scene, dir) {
  const out = mkdtempSync(join(tmpdir(), `rive-${scene.id}-`));
  try {
    const res = run("rive", [dir, "--publish", `--output-dir=${out}`]);
    // Echo the CLI's log, minus the account line (it names the signed-in user).
    process.stdout.write(res.all.split("\n").filter((l) => l.trim() && !/^\s*Signed in as/i.test(l)).map((l) => `  ${l}\n`).join(""));
    if (res.status !== 0) fail(`${scene.id}: rive --publish failed (exit ${res.status})`);
    const built = join(out, `${projectName(dir)}.riv`);
    if (!existsSync(built)) fail(`${scene.id}: publish reported success but ${built} is missing`);
    const watermarkLine = res.all.split("\n").find((l) => /watermarked:/i.test(l)) ?? null;
    mkdirSync(ASSETS_DIR, { recursive: true });
    const target = join(ASSETS_DIR, `${scene.id}.riv`);
    copyFileSync(built, target);
    const bytes = readFileSync(target);
    return {
      file: `${scene.id}.riv`,
      bytes: statSync(target).size,
      sha256: createHash("sha256").update(bytes).digest("hex"),
      // The CLI prints "watermarked: ..." when the plan adds the Rive splash screen.
      watermarked: watermarkLine !== null,
    };
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
}

const version = cliVersion();
const manifest = existsSync(MANIFEST) ? JSON.parse(readFileSync(MANIFEST, "utf8")) : { scenes: {} };
let failed = false;

for (const scene of selected) {
  const dir = join(MOTION_DIR, scene.id);
  if (!existsSync(join(dir, "rive.yaml"))) fail(`${scene.id}: no project at ${dir}`);
  const { problems, warnings } = verify(scene, dir);
  const errors = problems.filter((p) => p.severity === "error");
  console.log(`${scene.id}: verify ok, ${problems.length} problem(s), ${errors.length} error(s)`);
  for (const p of problems) console.log(`  ${p.severity} ${p.kind} line ${p.line}: ${p.message}`);
  for (const w of warnings) console.log(`  ${w.trim()}`);
  if (errors.length) failed = true;
  if (checkOnly || errors.length) continue;

  const built = publish(scene, dir);
  manifest.scenes[scene.id] = {
    id: scene.id,
    class: scene.class,
    ...built,
    ...contract(dir),
    cliVersion: version,
    builtAt: new Date().toISOString().slice(0, 10),
  };
  console.log(`${scene.id}: wrote ${built.file} (${built.bytes} bytes, watermarked: ${built.watermarked})`);
}

if (failed) fail("inspect reported errors; nothing further published");
if (!checkOnly) {
  // The fleet's approved Rive runtime (exact pin). Both scenes are verified on it.
  manifest.runtime = { package: "@rive-app/canvas", version: "2.55.1" };
  writeFileSync(MANIFEST, `${JSON.stringify(manifest, null, 2)}\n`);
  console.log(`wrote ${MANIFEST}`);
}
