#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(packageRoot, "../..");
const args = process.argv.slice(2);
const check = args.includes("--check");
const rulesDirIndex = args.indexOf("--rules-dir");
const calibrationDirIndex = args.indexOf("--calibration-dir");
const rulesDir = rulesDirIndex >= 0 ? path.resolve(args[rulesDirIndex + 1] ?? "") : path.join(packageRoot, "catalog/rules");
const calibrationDir = calibrationDirIndex >= 0 ? path.resolve(args[calibrationDirIndex + 1] ?? "") : path.join(packageRoot, "catalog/calibration");
const acceptedArgs = new Set(["generate", "--check", "--rules-dir", ...(rulesDirIndex >= 0 ? [args[rulesDirIndex + 1]] : []), "--calibration-dir", ...(calibrationDirIndex >= 0 ? [args[calibrationDirIndex + 1]] : [])]);
if (args[0] !== "generate" || args.some((arg) => !acceptedArgs.has(arg)) || (rulesDirIndex >= 0 && !args[rulesDirIndex + 1]) || (calibrationDirIndex >= 0 && !args[calibrationDirIndex + 1])) {
  console.error("usage: packages/design-floors/bin/rules generate [--check] [--rules-dir <directory>] [--calibration-dir <directory>]");
  process.exit(2);
}

const schemaPath = path.join(packageRoot, "schema/design-rule.schema.json");
const ruleSchema = JSON.parse(fs.readFileSync(schemaPath, "utf8"));
const schemaKeywords = new Set(["$schema", "$id", "title", "type", "additionalProperties", "required", "properties", "pattern", "enum", "minLength", "minimum", "minProperties", "minItems", "items", "$defs", "$ref"]);
const sourceRuleSchema = JSON.parse(fs.readFileSync(path.join(packageRoot, "schema/source-rule.schema.json"), "utf8"));
const judgmentSchema = JSON.parse(fs.readFileSync(path.join(packageRoot, "schema/judgment.schema.json"), "utf8"));
const surfaceProfiles = ["operational", "marketing", "editorial"];
const designKitsDir = path.join(repoRoot, "templates/design");
const kitProfiles = Object.fromEntries(fs.readdirSync(designKitsDir, { withFileTypes: true })
  .filter((entry) => entry.isDirectory() && fs.existsSync(path.join(designKitsDir, entry.name, "kit.json")))
  .map((entry) => {
    const kit = JSON.parse(fs.readFileSync(path.join(designKitsDir, entry.name, "kit.json"), "utf8"));
    if (!surfaceProfiles.includes(kit.surfaceProfile)) throw new Error(`${entry.name}/kit.json: surfaceProfile must be one of ${surfaceProfiles.join(", ")}`);
    return [kit.id, kit.surfaceProfile];
  }));

function matchesType(value, type) {
  if (Array.isArray(type)) return type.some((entry) => matchesType(value, entry));
  switch (type) {
    case "object": return value !== null && typeof value === "object" && !Array.isArray(value);
    case "array": return Array.isArray(value);
    case "string": return typeof value === "string";
    case "integer": return Number.isInteger(value);
    case "number": return typeof value === "number" && Number.isFinite(value);
    case "boolean": return typeof value === "boolean";
    case "null": return value === null;
    default: throw new Error(`unsupported JSON Schema type: ${type}`);
  }
}

function schemaErrors(value, schema, at = "$", rootSchema = schema) {
  for (const keyword of Object.keys(schema)) {
    if (!schemaKeywords.has(keyword)) throw new Error(`${at}: unsupported JSON Schema keyword ${keyword}`);
  }
  if (schema.$ref) {
    const [section, name] = schema.$ref.slice(2).split("/");
    if (section !== "$defs" || !rootSchema.$defs?.[name]) throw new Error(`${at}: unsupported JSON Schema reference ${schema.$ref}`);
    return schemaErrors(value, rootSchema.$defs[name], at, rootSchema);
  }
  const errors = [];
  if (schema.type && !matchesType(value, schema.type)) return [`${at}: expected ${Array.isArray(schema.type) ? schema.type.join(" or ") : schema.type}`];
  if (schema.enum && !schema.enum.some((entry) => Object.is(entry, value))) errors.push(`${at}: value is not in enum`);
  if (typeof value === "string") {
    if (schema.minLength !== undefined && value.length < schema.minLength) errors.push(`${at}: shorter than minLength ${schema.minLength}`);
    if (schema.pattern && !new RegExp(schema.pattern).test(value)) errors.push(`${at}: does not match pattern ${schema.pattern}`);
  }
  if (typeof value === "number" && schema.minimum !== undefined && value < schema.minimum) errors.push(`${at}: below minimum ${schema.minimum}`);
  if (Array.isArray(value)) {
    if (schema.minItems !== undefined && value.length < schema.minItems) errors.push(`${at}: fewer than minItems ${schema.minItems}`);
    if (schema.items) value.forEach((entry, index) => errors.push(...schemaErrors(entry, schema.items, `${at}[${index}]`, rootSchema)));
  }
  if (value !== null && typeof value === "object" && !Array.isArray(value)) {
    if (schema.required) for (const key of schema.required) if (!Object.hasOwn(value, key)) errors.push(`${at}.${key}: required`);
    if (schema.minProperties !== undefined && Object.keys(value).length < schema.minProperties) errors.push(`${at}: fewer than minProperties ${schema.minProperties}`);
    const properties = schema.properties ?? {};
    for (const [key, entry] of Object.entries(value)) {
      if (Object.hasOwn(properties, key)) errors.push(...schemaErrors(entry, properties[key], `${at}.${key}`, rootSchema));
      else if (schema.additionalProperties === false) errors.push(`${at}.${key}: additional property is forbidden`);
      else if (schema.additionalProperties && typeof schema.additionalProperties === "object") errors.push(...schemaErrors(entry, schema.additionalProperties, `${at}.${key}`, rootSchema));
    }
  }
  return errors;
}

const harnessPath = path.join(repoRoot, "scenarios/react-component-library/api/handlers/preview/assets/fixture-checks.js");
const harnessSource = fs.readFileSync(harnessPath, "utf8").replace(/\/\/ BEGIN GENERATED fixture-rule registry[\s\S]*?\/\/ END GENERATED fixture-rule registry\n/, "");
function loadRecords(directory, schema, label) {
  return fs.readdirSync(directory).filter((name) => name.endsWith(".json")).sort().map((name) => {
    const record = JSON.parse(fs.readFileSync(path.join(directory, name), "utf8"));
    if (record.id !== name.slice(0, -5)) throw new Error(`${label}/${name}: filename must match id`);
    const errors = schemaErrors(record, schema);
    if (errors.length) throw new Error(`${label}/${name}: schema validation failed:\n${errors.map((error) => `  ${error}`).join("\n")}`);
    return record;
  });
}
const rules = loadRecords(rulesDir, ruleSchema, "rules");
const readings = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/readings.json"), "utf8"));
if (!Array.isArray(readings.widths) || readings.widths.some((width) => !Number.isInteger(width) || width < 200 || width > 1920) || new Set(readings.widths).size !== readings.widths.length) {
  throw new Error("catalog/readings.json: widths must be unique integers from 200 to 1920");
}
const sourceRules = loadRecords(path.join(packageRoot, "catalog/source-rules"), sourceRuleSchema, "source-rules");
const judgments = loadRecords(path.join(packageRoot, "catalog/judgments"), judgmentSchema, "judgments");
if (!rules.length) throw new Error("catalog/rules must contain at least one rule");
const sourceTextOperations = new Set(["forbid-pattern", "hover-media", "require-pattern-for-trigger", "generic-copy"]);

const ids = new Set();
const orders = new Set();
for (const rule of rules) {
  if (ids.has(rule.id)) throw new Error(`duplicate rule id: ${rule.id}`);
  if (orders.has(rule.order)) throw new Error(`duplicate rule order: ${rule.order}`);
  ids.add(rule.id);
  orders.add(rule.order);
  if (new Set(rule.reportProfiles).size !== rule.reportProfiles.length) throw new Error(`${rule.id}: reportProfiles must be unique`);
  const appliesToSurfaces = rule.surfaceProfiles ?? surfaceProfiles;
  if (new Set(appliesToSurfaces).size !== appliesToSurfaces.length) throw new Error(`${rule.id}: surfaceProfiles must be unique`);
  if (rule.threshold.maxViolationsBySurfaceProfile) {
    if (Object.keys(rule.threshold.maxViolationsBySurfaceProfile).some((profile) => !surfaceProfiles.includes(profile))) {
      throw new Error(`${rule.id}: threshold.maxViolationsBySurfaceProfile contains an unknown surface profile`);
    }
    for (const profile of appliesToSurfaces) {
      if (!Number.isInteger(rule.threshold.maxViolationsBySurfaceProfile[profile]) || rule.threshold.maxViolationsBySurfaceProfile[profile] < 0) {
        throw new Error(`${rule.id}: threshold.maxViolationsBySurfaceProfile.${profile} must be a non-negative integer`);
      }
    }
  }
  const detectorExists = new RegExp(`(?:async\\s+)?function\\s+${rule.detector}\\b|(?:const|let|var)\\s+${rule.detector}\\b`).test(harnessSource);
  if (!detectorExists) throw new Error(`${rule.id}: detector implementation ${rule.detector} is missing from fixture-checks.js`);
  if (rule.reportProfiles.includes("page-detector/v1") && rule.detector !== "pageRuleCheck") throw new Error(`${rule.id}: page-detector/v1 requires the pageRuleCheck detector`);
  if (rule.detector === "pageRuleCheck" && !rule.reportProfiles.includes("page-detector/v1")) throw new Error(`${rule.id}: pageRuleCheck requires the page-detector/v1 report profile`);
  const calibrationPath = path.join(calibrationDir, rule.calibration);
  const calibration = JSON.parse(fs.readFileSync(calibrationPath, "utf8"));
  if (!calibration.broken) throw new Error(`${rule.id}: calibration.broken: required`);
  if (!calibration.clean) throw new Error(`${rule.id}: calibration.clean: required`);
  const brokenExpected = calibration.broken?.expected;
  if (calibration.rule !== rule.id) throw new Error(`${rule.id}: calibration.rule must match the rule id`);
  if (!calibration.broken.input?.measurement) throw new Error(`${rule.id}: calibration.broken.input.measurement: required`);
  if (!calibration.clean.input?.measurement) throw new Error(`${rule.id}: calibration.clean.input.measurement: required`);
  if (!["fail", "warn"].includes(brokenExpected)) throw new Error(`${rule.id}: calibration.broken.expected must fail or warn`);
  if (calibration.clean.expected !== "pass") throw new Error(`${rule.id}: calibration.clean.expected must pass`);
  const sameMeasurement = JSON.stringify(calibration.broken.input.measurement) === JSON.stringify(calibration.clean.input.measurement);
  if (sameMeasurement && !(calibration.broken.kit && calibration.clean.kit && calibration.broken.kit !== calibration.clean.kit && rule.threshold.maxViolationsBySurfaceProfile)) {
    throw new Error(`${rule.id}: calibration measurements must be distinct unless the surface profile is the calibrated variable`);
  }
  if (calibration.broken.kit || calibration.clean.kit) {
    for (const side of ["broken", "clean"]) {
      const kit = calibration[side].kit;
      const profile = kitProfiles[kit];
      if (!profile) throw new Error(`${rule.id}: calibration.${side}.kit must name a style kit with a surfaceProfile`);
      if (!(rule.surfaceProfiles ?? surfaceProfiles).includes(profile)) throw new Error(`${rule.id}: calibration.${side} kit profile ${profile} is not applicable`);
      const maximum = rule.threshold.maxViolationsBySurfaceProfile?.[profile] ?? rule.threshold.maxViolations;
      const violations = calibration[side].input.measurement.violations;
      const expected = violations > maximum ? "fail" : "pass";
      if (calibration[side].expected !== expected) throw new Error(`${rule.id}: calibration.${side} expected ${calibration[side].expected}, got ${expected} for ${kit} (${profile})`);
    }
  }
  if (!Array.isArray(rule.copy?.report?.probes) || !rule.copy.report.probes.length) {
    throw new Error(`${rule.id}: report copy must include fixed probe measurements`);
  }
  for (const probe of rule.copy.report.probes) {
    const value = JSON.parse(probe);
    if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error(`${rule.id}: report probe must be an object measurement`);
  }
  if (!Array.isArray(rule.copy?.details) || !rule.copy.details.length) {
    throw new Error(`${rule.id}: copy must include verdict and reason cases`);
  }
}
for (const record of [...sourceRules, ...judgments]) {
  if (ids.has(record.id)) throw new Error(`duplicate registry id: ${record.id}`);
  ids.add(record.id);
}
for (const rule of sourceRules) {
  const calibrationPath = path.join(calibrationDir, rule.calibration);
  const calibration = JSON.parse(fs.readFileSync(calibrationPath, "utf8"));
  if (calibration.rule !== rule.id || !calibration.broken?.input?.measurement || !calibration.clean?.input?.measurement || !["fail", "warn"].includes(calibration.broken?.expected) || calibration.clean?.expected !== "pass" || JSON.stringify(calibration.broken.input.measurement) === JSON.stringify(calibration.clean.input.measurement)) {
    throw new Error(`${rule.id}: source calibration must contain distinct measurements with a failing verdict and clean=pass`);
  }
  if (rule.detector === "source-text") {
    const operation = rule.threshold?.operation;
    if (!sourceTextOperations.has(operation)) throw new Error(`${rule.id}: unsupported source-text operation ${JSON.stringify(operation)}`);
    if (!Array.isArray(rule.threshold.extensions) || !rule.threshold.extensions.length || rule.threshold.extensions.some((extension) => ![".ts", ".tsx", ".css"].includes(extension))) {
      throw new Error(`${rule.id}: source-text extensions must select .ts, .tsx, or .css`);
    }
    for (const field of operation === "forbid-pattern" ? ["pattern"]
      : operation === "hover-media" ? ["selectorPattern", "mediaPattern"]
        : operation === "require-pattern-for-trigger" ? ["triggerPattern", "requiredPattern"]
          : ["phrases"]) {
      if (field === "phrases" ? !Array.isArray(rule.threshold[field]) || !rule.threshold[field].length : typeof rule.threshold[field] !== "string" || !rule.threshold[field]) {
        throw new Error(`${rule.id}: source-text threshold.${field} is required`);
      }
    }
    if (typeof calibration.broken.input.sourceText !== "string" || typeof calibration.clean.input.sourceText !== "string" || calibration.broken.input.sourceText === calibration.clean.input.sourceText) {
      throw new Error(`${rule.id}: source-text calibration needs distinct broken and clean sourceText inputs`);
    }
  }
}
rules.sort((a, b) => a.order - b.order);

function replaceBetween(text, start, end, replacement, file) {
  const a = text.indexOf(start);
  const b = text.indexOf(end, a + start.length);
  if (a < 0 || b < 0) throw new Error(`${file}: generated markers are missing`);
  return text.slice(0, a) + start + "\n" + replacement + "\n" + text.slice(b);
}

const jsRules = `// Generated from packages/design-floors/catalog/rules/*.json, design kits and catalog/readings.json.\nexport const FIXTURE_CHECK_RULES = ${JSON.stringify(rules.map(({ id, order, detector, severity, threshold, fixTemplate, reportProfiles, display = "core", appliesTo = "every-reading", surfaceProfiles = ["operational", "marketing", "editorial"] }) => ({ id, order, detector, severity, threshold, fixTemplate, reportProfiles, display, appliesTo, surfaceProfiles })), null, 2)};\nexport const DESIGN_KIT_SURFACE_PROFILES = ${JSON.stringify(kitProfiles, null, 2)};\nexport const FIXTURE_CHECK_IDS = FIXTURE_CHECK_RULES.map((rule) => rule.id);\nexport const FIXTURE_CHECK_REPORT_IDS = FIXTURE_CHECK_RULES.filter((rule) => rule.reportProfiles.includes("fixture-checks/v1") && rule.detector !== "pageRuleCheck" && rule.appliesTo !== "reading-specific").map((rule) => rule.id);\nexport const FIXTURE_ALIAS_CHECK_IDS = FIXTURE_CHECK_RULES.filter((rule) => rule.reportProfiles.includes("fixture-checks/v1") && rule.appliesTo === "reading-specific").map((rule) => rule.id);\nexport const PAGE_DETECTOR_RULE_IDS = FIXTURE_CHECK_RULES.filter((rule) => rule.reportProfiles.includes("page-detector/v1")).map((rule) => rule.id);\nexport const FIXTURE_READING_WIDTHS = ${JSON.stringify(readings.widths)};`;
const jsPath = harnessPath;
let js = fs.readFileSync(jsPath, "utf8");
js = replaceBetween(js, "// BEGIN GENERATED fixture-rule registry", "// END GENERATED fixture-rule registry", jsRules, jsPath);

const type = `export type FixtureCheckId = ${rules.map((rule) => JSON.stringify(rule.id)).join(" | ")};`;
const dtsPath = path.join(repoRoot, "scenarios/react-component-library/api/handlers/preview/assets/fixture-checks.d.ts");
let dts = fs.readFileSync(dtsPath, "utf8");
dts = dts.replace(/export type FixtureCheckId = [^;]+;/, type);

const goIds = rules.filter((rule) => rule.reportProfiles.includes("fixture-checks/v1") && rule.appliesTo !== "reading-specific").map((rule) => JSON.stringify(rule.id));
const goAliasIds = rules.filter((rule) => rule.reportProfiles.includes("fixture-checks/v1") && rule.appliesTo === "reading-specific").map((rule) => JSON.stringify(rule.id));
const goPageIds = rules.filter((rule) => rule.reportProfiles.includes("page-detector/v1")).map((rule) => JSON.stringify(rule.id));
const goPath = path.join(repoRoot, "scenarios/react-component-library/api/internal/componenttests/fixture_check_ids_generated.go");
const goConstants = rules.map((rule) => `\tFixtureCheckID${rule.id.split("-").map((part) => part[0].toUpperCase() + part.slice(1)).join("")} = ${JSON.stringify(rule.id)}`).join("\n");
const goDescriptions = rules.map((rule) => {
  const report = rule.copy.report ?? {};
  const cases = report.cases ?? [];
  const probes = report.probes ?? [];
  return `\t${JSON.stringify(rule.id)}: {template: ${JSON.stringify(report.template ?? "{{id}}")}, probes: []string{${probes.map(JSON.stringify).join(", ")}}, cases: []fixtureCheckDescriptionCase{${cases.map((entry) => `{verdict: ${JSON.stringify(entry.verdict ?? "")}, reason: ${JSON.stringify(entry.reason ?? "")}, conditions: map[string]json.RawMessage{${Object.entries(entry.conditions ?? {}).map(([key, value]) => `${JSON.stringify(key)}: json.RawMessage(${JSON.stringify(JSON.stringify(value))})`).join(", ")}}, template: ${JSON.stringify(entry.template)}}`).join(", ")}}},`;
});
const goSource = `// Code generated by packages/design-floors/bin/rules; DO NOT EDIT.\n\npackage componenttests\n\nimport "encoding/json"\n\ntype fixtureCheckDescriptionCase struct { verdict, reason, template string; conditions map[string]json.RawMessage }\ntype fixtureCheckDescription struct { template string; probes []string; cases []fixtureCheckDescriptionCase }\n\nconst (\n${goConstants}\n)\n\n// These report groups are selected by each rule's reportProfile field.\nvar fixtureCheckIDs = []string{${goIds.map((id) => `FixtureCheckID${id.replaceAll('"', "").split("-").map((part) => part[0].toUpperCase() + part.slice(1)).join("")}`).join(", ")}}\nvar aliasCheckIDs = []string{${goAliasIds.map((id) => `FixtureCheckID${id.replaceAll('"', "").split("-").map((part) => part[0].toUpperCase() + part.slice(1)).join("")}`).join(", ")}}\nvar pageDetectorRuleIDs = []string{${goPageIds.map((id) => `FixtureCheckID${id.replaceAll('"', "").split("-").map((part) => part[0].toUpperCase() + part.slice(1)).join("")}`).join(", ")}}\n\nvar fixtureCheckDescriptions = map[string]fixtureCheckDescription{\n${goDescriptions.join("\n")}\n}\n\nvar fixtureReadingWidths = []int{${readings.widths.join(", ")}}\n`;
const go = execFileSync("gofmt", [], { input: goSource, encoding: "utf8" });

const sourceTextRules = sourceRules.filter((rule) => rule.detector === "source-text");
const sourceRulesPath = path.join(repoRoot, "scenarios/react-component-library/api/internal/gates/source_rules_generated.go");
const sourceRulesGo = `// Code generated by packages/design-floors/bin/rules; DO NOT EDIT.\n\npackage gates\n\nimport "encoding/json"\n\nvar sourceTextRules = []SourceTextRule{\n${sourceTextRules.map((rule) => `\t{ID: ${JSON.stringify(rule.id)}, Severity: ${JSON.stringify(rule.severity)}, PastFailure: ${JSON.stringify(rule.pastFailure)}, Remediation: ${JSON.stringify(rule.remediation)}, Source: ${JSON.stringify(rule.source)}, Calibration: ${JSON.stringify(rule.calibration)}, Threshold: json.RawMessage(${JSON.stringify(JSON.stringify(rule.threshold))})},`).join("\n")}\n}\n`;
const generatedSourceRules = execFileSync("gofmt", [], { input: sourceRulesGo, encoding: "utf8" });

const uiPath = path.join(repoRoot, "scenarios/react-component-library/ui/src/workbench/component/fixtureCheckRules.generated.ts");
const copyTable = Object.fromEntries(rules.map((rule) => [rule.id, rule.copy]));
const copyJson = JSON.stringify(copyTable, null, 2)
  .replace(/"(render|size|touch|contrast|clip|contain|words|context|alias)":/g, "$1:")
  .replace(/"(label|labelWhenPresent|detail|details|report|key|fallback|field|valueName|verdict|reason|conditions|values|notVerdict|format|template|probes|cases|equals|gt|exists|labelKey|detailKey)":/g, "$1:");
const thresholds = Object.fromEntries(rules.map((rule) => [rule.id, rule.threshold]));
const componentRules = rules.filter((rule) => rule.reportProfiles.includes("fixture-checks/v1") && rule.detector !== "pageRuleCheck");
const ui = `// Generated by packages/design-floors/bin/rules; DO NOT EDIT.\nexport type FixtureCheckId = ${rules.map((rule) => JSON.stringify(rule.id)).join(" | ")};\nexport const FIXTURE_CHECK_IDS = ${JSON.stringify(rules.map((rule) => rule.id), null, 2)} as const;\nexport const FIXTURE_CHECK_REPORT_PROFILES = ${JSON.stringify(Object.fromEntries(rules.map(({ id, reportProfiles }) => [id, reportProfiles])), null, 2)} as const;\nexport const FIXTURE_CHECK_SURFACE_PROFILES = ${JSON.stringify(Object.fromEntries(rules.map(({ id, surfaceProfiles = ["operational", "marketing", "editorial"] }) => [id, surfaceProfiles])), null, 2)} as const;\nexport const DESIGN_KIT_SURFACE_PROFILES = ${JSON.stringify(kitProfiles, null, 2)} as const;\nexport const FIXTURE_CHECK_CORE_IDS = ${JSON.stringify(componentRules.filter((rule) => rule.display !== "optional").map((rule) => rule.id), null, 2)} as const;\nexport const FIXTURE_CHECK_OPTIONAL_IDS = ${JSON.stringify(componentRules.filter((rule) => rule.display === "optional").map((rule) => rule.id), null, 2)} as const;\nexport const FIXTURE_CHECK_THRESHOLDS = ${JSON.stringify(thresholds, null, 2)} as const;\nexport const DESIGN_SOURCE_RULES = ${JSON.stringify(Object.fromEntries(sourceRules.map(({ id, threshold }) => [id, threshold])), null, 2)} as const;\nexport const FIXTURE_READING_WIDTHS = ${JSON.stringify(readings.widths, null, 2)} as const;\nexport const FIXTURE_CHECK_COPY = ${copyJson} as const;\n`;

const storyPath = path.join(repoRoot, "scenarios/react-component-library/docs/concepts/STORY-CONTRACT.md");
let story = fs.readFileSync(storyPath, "utf8");
const table = ["| Check | Severity | Threshold | Fix |", "|---|---|---|---|", ...rules.map((rule) => `| \`${rule.id}\` | ${rule.severity} | ${JSON.stringify(rule.threshold)} | ${rule.fixTemplate.replaceAll("|", "\\|")} |`)].join("\n");
story = replaceBetween(story, "<!-- BEGIN GENERATED fixture-rule table -->", "<!-- END GENERATED fixture-rule table -->", table, storyPath);

const outputs = [
  [jsPath, js],
  [dtsPath, dts],
  [goPath, go],
  [sourceRulesPath, generatedSourceRules],
  [uiPath, ui],
  [storyPath, story],
];
const drift = [];
for (const [file, content] of outputs) {
  const old = fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "";
  if (old === content) continue;
  if (check) drift.push(path.relative(repoRoot, file));
  else {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, content);
  }
}
if (drift.length) {
  console.error(`generated rule files are stale:\n${drift.map((file) => `  ${file}`).join("\n")}`);
  process.exit(1);
}
for (const script of [
  "scenarios/react-component-library/ui/scripts/sync-catalog.mjs",
  "scenarios/react-component-library/ui/scripts/gen-strings.mjs",
]) {
  execFileSync(process.execPath, [path.join(repoRoot, script), ...(check ? ["--check"] : [])], {
    cwd: repoRoot,
    stdio: "inherit",
  });
}
console.log(`${check ? "checked" : "generated"} ${rules.length} rendered rules, ${sourceRules.length} source rules and ${judgments.length} judgments; ${outputs.length} outputs${check ? " are current" : " updated"}`);
