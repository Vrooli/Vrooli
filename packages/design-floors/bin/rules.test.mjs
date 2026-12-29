import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(packageRoot, "../..");
const generator = path.join(packageRoot, "bin/rules.mjs");

test("generate --check rejects a rule that violates the canonical schema", (t) => {
  const rulesDir = fs.mkdtempSync(path.join(os.tmpdir(), "design-rules-invalid-"));
  t.after(() => fs.rmSync(rulesDir, { recursive: true, force: true }));

  const invalid = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/rules/alias.json"), "utf8"));
  delete invalid.copy.report;
  fs.writeFileSync(path.join(rulesDir, "alias.json"), `${JSON.stringify(invalid, null, 2)}\n`);

  const result = spawnSync(process.execPath, [generator, "generate", "--check", "--rules-dir", rulesDir], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /schema validation failed:[\s\S]*\$\.copy\.report: required/);
});

test("generate --check rejects each missing rule contract field at its path", (t) => {
  for (const field of ["pastFailure", "source", "severity", "calibration", "reportProfiles"]) {
    const rulesDir = fs.mkdtempSync(path.join(os.tmpdir(), "design-rules-missing-"));
    t.after(() => fs.rmSync(rulesDir, { recursive: true, force: true }));

    const invalid = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/rules/alias.json"), "utf8"));
    delete invalid[field];
    fs.writeFileSync(path.join(rulesDir, "alias.json"), `${JSON.stringify(invalid, null, 2)}\n`);

    const result = spawnSync(process.execPath, [generator, "generate", "--check", "--rules-dir", rulesDir], {
      cwd: repoRoot,
      encoding: "utf8",
    });
    assert.notEqual(result.status, 0, `${field} should be required`);
    assert.match(result.stderr, new RegExp(`\\$\\.${field}: required`));
  }
});

test("generate --check rejects a calibration pair missing either fixture half", (t) => {
  for (const half of ["broken", "clean"]) {
    const rulesDir = fs.mkdtempSync(path.join(os.tmpdir(), "design-rules-pair-"));
    const calibrationDir = fs.mkdtempSync(path.join(os.tmpdir(), "design-calibration-pair-"));
    t.after(() => fs.rmSync(rulesDir, { recursive: true, force: true }));
    t.after(() => fs.rmSync(calibrationDir, { recursive: true, force: true }));

    const rule = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/rules/alias.json"), "utf8"));
    const calibration = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/calibration/alias.json"), "utf8"));
    for (const name of fs.readdirSync(path.join(packageRoot, "catalog/calibration"))) {
      if (name.startsWith("source-")) fs.copyFileSync(path.join(packageRoot, "catalog/calibration", name), path.join(calibrationDir, name));
    }
    delete calibration[half];
    fs.writeFileSync(path.join(rulesDir, "alias.json"), `${JSON.stringify(rule, null, 2)}\n`);
    fs.writeFileSync(path.join(calibrationDir, "alias.json"), `${JSON.stringify(calibration, null, 2)}\n`);

    const result = spawnSync(process.execPath, [generator, "generate", "--check", "--rules-dir", rulesDir, "--calibration-dir", calibrationDir], {
      cwd: repoRoot,
      encoding: "utf8",
    });
    assert.notEqual(result.status, 0, `${half} fixture should be required`);
    assert.match(result.stderr, new RegExp(`alias: calibration\\.${half}: required`));
  }
});

test("report profiles preserve the legacy vocabulary and route page checks separately", () => {
  const rules = fs.readdirSync(path.join(packageRoot, "catalog/rules"))
    .filter((name) => name.endsWith(".json"))
    .map((name) => JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/rules", name), "utf8")));
  const legacy = rules.filter((rule) => rule.reportProfiles.includes("fixture-checks/v1"));
  const page = rules.filter((rule) => rule.reportProfiles.includes("page-detector/v1"));
  assert.equal(legacy.length, 11, "nine existing rules plus two fixed-golden compatibility rows");
  assert.equal(page.length, 16, "all registered page rules stay on the page detector profile");
  assert.deepEqual(legacy.filter((rule) => rule.detector !== "pageRuleCheck").map((rule) => rule.id).sort(), [
    "alias", "clip", "contain", "context", "contrast", "render", "size", "touch", "words",
  ].sort());
  assert.deepEqual(legacy.filter((rule) => rule.detector === "pageRuleCheck").map((rule) => rule.id).sort(), [
    "gradient-worst-stop", "unique-view-transition-name",
  ]);
});

test("registry owns all nine avoid ids as four source rules and five judgments", (t) => {
  const expected = [
    "ambient-motion-competing-with-status",
    "card-wrapping-page-sections",
    "color-without-semantic-purpose",
    "decorative-gradient-background",
    "hover-only-affordance",
    "icon-without-accessible-name",
    "modal-for-routine-inspection",
    "toast-as-only-error-record",
    "uniform-card-grid",
  ].sort();
  const readIds = (directory) => fs.readdirSync(directory).filter((name) => name.endsWith(".json")).map((name) => name.slice(0, -5)).sort();
  const sourceIds = readIds(path.join(packageRoot, "catalog/source-rules"));
  const judgmentIds = readIds(path.join(packageRoot, "catalog/judgments"));
  const avoidSourceIds = sourceIds.filter((id) => expected.includes(id));
  assert.equal(avoidSourceIds.length, 4);
  assert.equal(judgmentIds.length, 5);
  assert.deepEqual([...avoidSourceIds, ...judgmentIds].sort(), expected);

  const config = JSON.parse(fs.readFileSync(path.join(repoRoot, "scenarios/react-component-library/catalog/config.json"), "utf8"));
  assert.equal(Object.hasOwn(config, "avoidVocabulary"), false);
  const assetsDir = path.join(repoRoot, "scenarios/react-component-library/catalog/assets");
  const walk = (directory) => fs.readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    const target = path.join(directory, entry.name);
    return entry.isDirectory() ? walk(target) : [target];
  });
  const assets = walk(assetsDir).filter((file) => file.endsWith(".json"));
  assert.equal(assets.filter((file) => JSON.parse(fs.readFileSync(file, "utf8")).beauty?.avoid).length, 0);

  const result = spawnSync(process.execPath, [generator, "generate", "--check"], { cwd: repoRoot, encoding: "utf8" });
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /25 rendered rules, 13 source rules and 5 judgments/);
});

test("source-text rules have executable operations and distinct text calibration pairs", () => {
  const directory = path.join(packageRoot, "catalog/source-rules");
  const calibrationDirectory = path.join(packageRoot, "catalog/calibration");
  const rules = fs.readdirSync(directory).filter((name) => name.endsWith(".json"))
    .map((name) => JSON.parse(fs.readFileSync(path.join(directory, name), "utf8")))
    .filter((rule) => rule.detector === "source-text");
  assert.deepEqual(rules.map((rule) => rule.id).sort(), [
    "animate-attention-utility",
    "arbitrary-pixel-spacing",
    "focus-visible-fallback",
    "generic-cta-copy",
    "hover-only-affordance",
    "reduced-motion-presence",
    "tabular-numeric-figures",
    "transition-all",
    "typography-interaction-stability",
  ].sort());
  for (const rule of rules) {
    const calibration = JSON.parse(fs.readFileSync(path.join(calibrationDirectory, rule.calibration), "utf8"));
    assert.equal(calibration.rule, rule.id);
    assert.equal(typeof calibration.broken.input.sourceText, "string");
    assert.equal(typeof calibration.clean.input.sourceText, "string");
    assert.notEqual(calibration.broken.input.sourceText, calibration.clean.input.sourceText);
    assert.equal(calibration.broken.expected, "warn");
    assert.equal(calibration.clean.expected, "pass");
  }
});
