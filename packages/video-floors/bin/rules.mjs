#!/usr/bin/env node
// Video Floors: validate the rule catalog, run calibrations, and evaluate
// candidate payloads against the rules. No detector scores a whole film; each
// rule reads a plan, a caption file, a text-layer record, an audio report, a
// script record or a manifest-derived measurement.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { DETECTORS } from "./detectors.mjs";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(packageRoot, "../..");
const catalog = path.join(packageRoot, "catalog");
const args = process.argv.slice(2);

function loadJSON(file) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

function loadCraft() {
  const craftDir = path.join(repoRoot, "templates/video/craft");
  const read = (rel) => loadJSON(path.join(craftDir, rel));
  return {
    text: {
      safeZones: read("text/safe-zones.json"),
      reading: read("text/reading.json"),
      families: read("text/caption-families.json"),
      roles: read("text/overlay-roles.json"),
      reveals: read("text/reveals.json"),
      kits: read("text/kits.json")
    },
    audio: {
      targets: read("audio/targets.json"),
      mix: read("audio/mix.json"),
      voice: read("audio/voice.json")
    },
    film: {
      folder: read("film/folder.json"),
      stems: read("film/stems.json")
    }
  };
}

function makeContext(craft) {
  const familiesById = new Map((craft.text.families.families || []).map((entry) => [entry.id, entry]));
  return { craft, familiesById };
}

function schemaErrors(value, schema, at = "$") {
  if (!value || typeof value !== "object" || Array.isArray(value)) return [`${at}: expected object`];
  const errors = [];
  for (const key of schema.required || []) if (!Object.hasOwn(value, key)) errors.push(`${at}.${key}: required`);
  for (const key of Object.keys(value)) {
    if (!schema.properties || !Object.hasOwn(schema.properties, key)) {
      if (schema.additionalProperties === false) errors.push(`${at}.${key}: additional property is forbidden`);
      continue;
    }
    const prop = schema.properties[key];
    const entry = value[key];
    if (prop.type === "array") {
      if (!Array.isArray(entry)) errors.push(`${at}.${key}: expected array`);
      else if (prop.items?.type === "string" && entry.some((item) => typeof item !== "string")) errors.push(`${at}.${key}: expected string items`);
    } else if (prop.type === "object") {
      if (!entry || typeof entry !== "object" || Array.isArray(entry)) errors.push(`${at}.${key}: expected object`);
      else if (prop.minProperties && Object.keys(entry).length < prop.minProperties) errors.push(`${at}.${key}: fewer than ${prop.minProperties} properties`);
    } else if (prop.type && typeof entry !== prop.type) {
      errors.push(`${at}.${key}: expected ${prop.type}`);
    }
    if (prop.enum && !prop.enum.includes(entry)) errors.push(`${at}.${key}: value is not in enum`);
    if (typeof entry === "string") {
      if (prop.minLength && entry.length < prop.minLength) errors.push(`${at}.${key}: shorter than ${prop.minLength}`);
      if (prop.pattern && !new RegExp(prop.pattern).test(entry)) errors.push(`${at}.${key}: does not match ${prop.pattern}`);
    }
  }
  return errors;
}

function readRecords(directory, schema, label) {
  if (!fs.existsSync(directory)) return [];
  const records = [];
  for (const name of fs.readdirSync(directory).filter((entry) => entry.endsWith(".json")).sort()) {
    const file = path.join(directory, name);
    const record = loadJSON(file);
    const errors = schemaErrors(record, schema);
    if (errors.length) throw new Error(`${label}/${name}: schema validation failed:\n${errors.map((e) => `  ${e}`).join("\n")}`);
    if (record.id !== name.slice(0, -5)) throw new Error(`${label}/${name}: filename must match id ${record.id}`);
    records.push(record);
  }
  return records;
}

function loadAll() {
  const ruleSchema = loadJSON(path.join(packageRoot, "schema/rule.schema.json"));
  const judgmentSchema = loadJSON(path.join(packageRoot, "schema/judgment.schema.json"));
  const rules = readRecords(path.join(catalog, "rules"), ruleSchema, "rules");
  const judgments = readRecords(path.join(catalog, "judgments"), judgmentSchema, "judgments");
  return { rules, judgments };
}

function loadCalibrations() {
  const dir = path.join(catalog, "calibration");
  return Object.fromEntries(fs.readdirSync(dir).filter((name) => name.endsWith(".json")).map((name) => [name, loadJSON(path.join(dir, name))]));
}

function runDetector(rule, payload, context) {
  const detector = DETECTORS[rule.detector];
  if (!detector) throw new Error(`${rule.id}: detector ${rule.detector} is not implemented`);
  const result = detector(payload, rule.threshold, context);
  if (!result || !["pass", "warn", "fail", "na"].includes(result.verdict)) {
    throw new Error(`${rule.id}: detector returned invalid verdict ${JSON.stringify(result)}`);
  }
  return result;
}

function validate() {
  const { rules, judgments } = loadAll();
  const calibrations = loadCalibrations();
  const craft = loadCraft();
  const context = makeContext(craft);
  if (!rules.length) throw new Error("catalog/rules must contain at least one rule");
  const ids = new Set();
  const domains = new Set();
  for (const rule of rules) {
    if (ids.has(rule.id)) throw new Error(`duplicate rule id: ${rule.id}`);
    ids.add(rule.id);
    domains.add(rule.domain);
    if (!DETECTORS[rule.detector]) throw new Error(`${rule.id}: detector ${rule.detector} is missing from bin/detectors.mjs`);
    const calibration = calibrations[rule.calibration];
    if (!calibration) throw new Error(`${rule.id}: calibration file ${rule.calibration} is missing`);
    if (calibration.rule !== rule.id) throw new Error(`${rule.id}: calibration.rule must match ${rule.id}`);
    for (const side of ["broken", "clean"]) {
      const half = calibration[side];
      if (!half || !Object.hasOwn(half, "input") || !half.expected) throw new Error(`${rule.id}: calibration.${side} needs input and expected`);
      if (!["pass", "warn", "fail"].includes(half.expected)) throw new Error(`${rule.id}: calibration.${side}.expected must be pass, warn or fail`);
    }
    if (JSON.stringify(calibration.broken.input) === JSON.stringify(calibration.clean.input)) {
      throw new Error(`${rule.id}: calibration broken and clean inputs must differ`);
    }
    if (calibration.clean.expected !== "pass") throw new Error(`${rule.id}: calibration.clean.expected must be pass`);
    for (const side of ["broken", "clean"]) {
      const half = calibration[side];
      const result = runDetector(rule, half.input, context);
      if (result.verdict !== half.expected) {
        throw new Error(`${rule.id}: calibration.${side} expected ${half.expected}, detector returned ${result.verdict} (${result.message})`);
      }
    }
  }
  for (const judgment of judgments) {
    if (ids.has(judgment.id)) throw new Error(`duplicate registry id: ${judgment.id}`);
    ids.add(judgment.id);
  }
  const unused = Object.keys(calibrations).filter((name) => !rules.some((rule) => rule.calibration === name));
  if (unused.length) throw new Error(`orphan calibration files: ${unused.join(", ")}`);
  const craftKits = craft.text.kits?.kits || [];
  for (const kit of craftKits) {
    if (!context.familiesById.has(kit.caption_family)) throw new Error(`kit ${kit.id}: unknown caption_family ${kit.caption_family}`);
  }
  console.log(`ok: ${rules.length} video-floor rules across ${[...domains].sort().join(", ")}; ${judgments.length} judgments; ${craftKits.length} text kits; all calibrations pass`);
}

function evaluate(inputFile, options) {
  if (!inputFile) throw new Error("--input <file> is required");
  const { rules } = loadAll();
  const payload = loadJSON(path.resolve(inputFile));
  const craft = loadCraft();
  const context = makeContext(craft);
  let selected = rules;
  if (options.rules) {
    const wanted = new Set(options.rules.split(",").map((entry) => entry.trim()).filter(Boolean));
    selected = rules.filter((rule) => wanted.has(rule.id));
    const missing = [...wanted].filter((id) => !rules.some((rule) => rule.id === id));
    if (missing.length) throw new Error(`unknown rule id(s): ${missing.join(", ")}`);
  } else if (options.domains?.length) {
    selected = rules.filter((rule) => options.domains.includes(rule.domain));
  }
  const results = selected.map((rule) => {
    const result = runDetector(rule, payload, context);
    return { rule_id: rule.id, title: rule.title, domain: rule.domain, severity: rule.severity, evidenceGrade: rule.evidenceGrade, ...result };
  });
  const summary = {
    total: results.length,
    pass: results.filter((r) => r.verdict === "pass").length,
    warn: results.filter((r) => r.verdict === "warn").length,
    fail: results.filter((r) => r.verdict === "fail").length,
    na: results.filter((r) => r.verdict === "na").length
  };
  const output = { schema: "vrooli.video.floor-report/v1", results, summary };
  if (options.json) console.log(JSON.stringify(output, null, 2));
  else {
    for (const r of results) console.log(`${r.verdict.toUpperCase().padEnd(4)} ${r.rule_id} — ${r.message}`);
    console.log(`\n${summary.pass} pass, ${summary.warn} warn, ${summary.fail} fail, ${summary.na} n/a`);
  }
  if (summary.fail > 0 && !options.noFail) process.exitCode = 1;
}

function parseOptions(argv) {
  const options = { json: false, noFail: false, domains: [], rules: "" };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--json") options.json = true;
    else if (arg === "--no-fail") options.noFail = true;
    else if (arg === "--input") options.input = argv[++i];
    else if (arg === "--rules") options.rules = argv[++i] ?? "";
    else if (arg === "--domain") options.domains.push(...String(argv[++i] ?? "").split(",").map((entry) => entry.trim()).filter(Boolean));
    else if (arg === "--format") options.format = argv[++i];
    else throw new Error(`unknown option: ${arg}`);
  }
  return options;
}

try {
  if (args[0] === "validate" || (args[0] === "generate" && args.includes("--check"))) {
    validate();
  } else if (args[0] === "list") {
    const { rules, judgments } = loadAll();
    for (const rule of rules) console.log(`${rule.domain.padEnd(8)} ${rule.severity.padEnd(7)} ${rule.id} — ${rule.title}`);
    console.log(`\n${rules.length} rules, ${judgments.length} judgments`);
  } else if (args[0] === "evaluate") {
    const options = parseOptions(args.slice(1));
    evaluate(options.input, options);
  } else if (args[0] === "kit") {
    const craft = loadCraft();
    const kits = craft.text.kits.kits || [];
    const id = args[1];
    if (!id) throw new Error("usage: rules.mjs kit <kit-id>");
    const kit = kits.find((entry) => entry.id === id);
    if (!kit) throw new Error(`unknown kit ${id}; available: ${kits.map((entry) => entry.id).join(", ")}`);
    console.log(JSON.stringify(kit, null, 2));
  } else {
    console.error("usage: packages/video-floors/bin/rules.mjs validate | list | evaluate --input <file> [--domain a,b] [--rules id,...] [--json] [--no-fail] | kit <id>");
    process.exit(2);
  }
} catch (error) {
  console.error(error.message);
  process.exit(1);
}
