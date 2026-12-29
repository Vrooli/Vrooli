#!/usr/bin/env node
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const templatesDir = path.join(packageRoot, "templates");
const checksPath = path.join(packageRoot, "critic-checks.jsonl");
const catalogDir = path.join(packageRoot, "catalog");
const args = process.argv.slice(2);
const json = args.includes("--json");
const severityOrder = ["blocker", "high", "medium", "low"];

function fail(message) {
  console.error(message);
  process.exit(2);
}

function sha256(value) {
  return crypto.createHash("sha256").update(value).digest("hex");
}

function readTemplates() {
  return fs.readdirSync(templatesDir, { withFileTypes: true })
    .filter((entry) => entry.isFile() && entry.name.endsWith(".json"))
    .map((entry) => {
      const filePath = path.join(templatesDir, entry.name);
      const raw = fs.readFileSync(filePath, "utf8");
      let data;
      try {
        data = JSON.parse(raw);
      } catch (error) {
        fail(`${entry.name}: invalid JSON: ${error.message}`);
      }
      return { file: entry.name, raw, data, sha256: sha256(raw) };
    })
    .sort((a, b) => a.data.type.localeCompare(b.data.type));
}

function readChecks() {
  const raw = fs.readFileSync(checksPath, "utf8");
  const rows = raw.split(/\r?\n/).filter((line) => line.trim()).map((line, index) => {
    try {
      return JSON.parse(line);
    } catch (error) {
      fail(`critic-checks.jsonl:${index + 1}: invalid JSON: ${error.message}`);
    }
  });
  return { rows, sha256: sha256(raw) };
}

function validateTemplate(entry) {
  const { data, file } = entry;
  const errors = [];
  if (data.schema !== "book-interiors/template/v1") errors.push("schema must be book-interiors/template/v1");
  if (typeof data.type !== "string" || !/^[a-z][a-z0-9-]*$/.test(data.type)) errors.push("type must be a lowercase slug");
  for (const field of ["title", "audience", "book_studio_reading_level"]) {
    if (typeof data[field] !== "string" || !data[field].trim()) errors.push(`${field} must be a non-empty string`);
  }
  if (!data.params || typeof data.params !== "object" || Array.isArray(data.params)) errors.push("params must be an object");
  if (!Array.isArray(data.page_types) || data.page_types.length < 1) errors.push("page_types must be a non-empty array");
  const pageIds = new Set();
  for (const [index, page] of (data.page_types ?? []).entries()) {
    if (!page || typeof page !== "object") errors.push(`page_types[${index}] must be an object`);
    else {
      if (typeof page.id !== "string" || !page.id.trim()) errors.push(`page_types[${index}].id must be non-empty`);
      if (typeof page.role !== "string" || !page.role.trim()) errors.push(`page_types[${index}].role must be non-empty`);
      if (pageIds.has(page.id)) errors.push(`duplicate page type id ${page.id}`);
      pageIds.add(page.id);
    }
  }
  if (!Array.isArray(data.sequence_rules) || data.sequence_rules.length < 1) errors.push("sequence_rules must be a non-empty array");
  const ruleIds = new Set();
  for (const [index, ruleRow] of (data.sequence_rules ?? []).entries()) {
    if (!ruleRow || typeof ruleRow.id !== "string" || !ruleRow.id.trim()) errors.push(`sequence_rules[${index}].id must be non-empty`);
    else {
      if (typeof ruleRow.rule !== "string" || !ruleRow.rule.trim()) errors.push(`sequence_rules[${index}].rule must be non-empty`);
      if (ruleIds.has(ruleRow.id)) errors.push(`duplicate sequence rule id ${ruleRow.id}`);
      ruleIds.add(ruleRow.id);
    }
  }
  if (!data.randomise || typeof data.randomise !== "object" || !Array.isArray(data.randomise.parameters) || !Array.isArray(data.randomise.invariants)) {
    errors.push("randomise must carry parameters and invariants arrays");
  }
  return errors.map((message) => `${file}: ${message}`);
}

function validateChecks(rows, templateTypes) {
  const errors = [];
  const ids = new Set();
  const slugs = new Set();
  const severities = new Set(["blocker", "high", "medium", "low"]);
  const measures = new Set(["automatic", "mixed", "vision-judgment"]);
  for (const [index, row] of rows.entries()) {
    const label = `critic-checks[${index + 1}]:`;
    if (typeof row.id !== "string" || !/^12-critic-checks#[a-z0-9-]+$/.test(row.id)) errors.push(`${label} invalid id`);
    if (typeof row.slug !== "string" || !/^[a-z0-9-]+$/.test(row.slug)) errors.push(`${label} invalid slug`);
    if (ids.has(row.id)) errors.push(`${label} duplicate id ${row.id}`);
    if (slugs.has(row.slug)) errors.push(`${label} duplicate slug ${row.slug}`);
    ids.add(row.id);
    slugs.add(row.slug);
    if (!severities.has(row.severity)) errors.push(`${label} invalid severity ${row.severity}`);
    if (!measures.has(row.measure_class)) errors.push(`${label} invalid measure_class ${row.measure_class}`);
    for (const field of ["layer", "group", "operator", "claim", "signal", "pass", "measure", "fix"]) {
      const nullable = field === "operator" || field === "pass";
      if (nullable && row[field] == null) continue;
      if (typeof row[field] !== "string" || !row[field].trim()) errors.push(`${label} ${field} must be non-empty`);
    }
    const hasJudgment = typeof row.judgment === "string" ? row.judgment.trim().length > 0 : row.judgment && typeof row.judgment === "object" && Object.keys(row.judgment).length > 0;
    if (!row.pass && !hasJudgment) errors.push(`${label} needs pass or judgment`);
    if (!Array.isArray(row.evidence) || row.evidence.length === 0) errors.push(`${label} evidence must be non-empty`);
    else if (row.evidence.some((item) => typeof item !== "string" || !/^[0-9]{2}\/[a-z0-9-]+$/.test(item))) errors.push(`${label} evidence entries must look like NN/slug`);
    if (!Array.isArray(row.applies) || row.applies.length === 0) errors.push(`${label} applies must be non-empty`);
    else if (row.applies.some((type) => !templateTypes.has(type))) errors.push(`${label} applies unknown type(s): ${row.applies.filter((type) => !templateTypes.has(type)).join(", ")}`);
    if (typeof row.derived_threshold !== "boolean") errors.push(`${label} derived_threshold must be boolean`);
    if (typeof row.checkable !== "boolean") errors.push(`${label} checkable must be boolean`);
  }
  return errors;
}

function templateSummary(entry) {
  const d = entry.data;
  return {
    type: d.type,
    title: d.title,
    audience: d.audience,
    reading_level: d.book_studio_reading_level,
    param_count: Object.values(d.params).reduce((count, group) => count + (group && typeof group === "object" ? Object.keys(group).length : 0), 0),
    page_types: d.page_types.map((page) => ({ id: page.id, role: page.role, share: page.share ?? null })),
    sequence_rules: d.sequence_rules.map((ruleRow) => ({ id: ruleRow.id, rule: ruleRow.rule })),
    randomise: {
      parameters: d.randomise.parameters.length,
      invariants: d.randomise.invariants.length,
    },
    counts: d.counts ?? null,
    sha256: entry.sha256,
  };
}

function buildCatalog(templates, checks) {
  const templateDigest = sha256(templates.map((entry) => `${entry.file}:${entry.sha256}`).join("\n"));
  const checksDigest = checks.sha256;
  const digest = sha256(`templates:${templateDigest}\nchecks:${checksDigest}`);
  const bySeverity = Object.fromEntries(severityOrder.map((severity) => [severity, checks.rows.filter((row) => row.severity === severity).length]));
  const byType = Object.fromEntries(templates.map((entry) => [entry.data.type, checks.rows.filter((row) => row.applies.includes(entry.data.type)).length]));
  const byOperator = {};
  for (const row of checks.rows) if (row.operator) byOperator[row.operator] = (byOperator[row.operator] ?? 0) + 1;
  const templatesCatalog = {
    schema_version: 1,
    generated_by: "packages/book-interiors/bin/rules.mjs",
    digest,
    template_digest: templateDigest,
    count: templates.length,
    templates: templates.map(templateSummary),
  };
  const checksCatalog = {
    schema_version: 1,
    generated_by: "packages/book-interiors/bin/rules.mjs",
    digest,
    checks_digest: checksDigest,
    counts: {
      total: checks.rows.length,
      by_severity: bySeverity,
      by_type: byType,
      by_operator: byOperator,
      automatic: checks.rows.filter((row) => row.measure_class === "automatic").length,
      mixed: checks.rows.filter((row) => row.measure_class === "mixed").length,
      vision_judgment: checks.rows.filter((row) => row.measure_class === "vision-judgment").length,
      operator_marked: checks.rows.filter((row) => row.operator).length,
      derived_threshold: checks.rows.filter((row) => row.derived_threshold).length,
    },
    checks: checks.rows,
  };
  return { templatesCatalog, checksCatalog, digest };
}

function indexMarkdown(templatesCatalog, checksCatalog) {
  const lines = [];
  lines.push("# Book interiors catalog");
  lines.push("");
  lines.push("Generated by `packages/book-interiors/bin/rules.mjs generate`. Do not hand-edit.");
  lines.push("");
  lines.push(`Digest: \`${templatesCatalog.digest}\``);
  lines.push("");
  lines.push("## Templates");
  lines.push("");
  lines.push("| Type | Audience | Reading level | Params | Page types | Sequence rules |");
  lines.push("|---|---|---|---:|---|---|");
  for (const row of templatesCatalog.templates) {
    lines.push(`| \`${row.type}\` — ${row.title} | ${row.audience} | \`${row.reading_level}\` | ${row.param_count} | ${row.page_types.map((page) => page.id).join(", ")} | ${row.sequence_rules.map((ruleRow) => ruleRow.id).join(", ")} |`);
  }
  lines.push("");
  lines.push("## Critic checks");
  lines.push("");
  lines.push(`Total: **${checksCatalog.counts.total}** · automatic ${checksCatalog.counts.automatic} · mixed ${checksCatalog.counts.mixed} · vision judgment ${checksCatalog.counts.vision_judgment} · operator-marked ${checksCatalog.counts.operator_marked}.`);
  lines.push("");
  lines.push("| Severity | Checks |");
  lines.push("|---|---:|");
  for (const severity of severityOrder) lines.push(`| ${severity} | ${checksCatalog.counts.by_severity[severity] ?? 0} |`);
  lines.push("");
  lines.push("| Book type | Applicable checks |");
  lines.push("|---|---:|");
  for (const row of templatesCatalog.templates) lines.push(`| \`${row.type}\` | ${checksCatalog.counts.by_type[row.type] ?? 0} |`);
  lines.push("");
  lines.push("## Query");
  lines.push("");
  lines.push("```bash");
  lines.push("node packages/book-interiors/bin/rules.mjs templates get picture-book --json");
  lines.push("node packages/book-interiors/bin/rules.mjs checks list --applies picture-book --severity blocker");
  lines.push("node packages/book-interiors/bin/rules.mjs checks show small-picture-text-band");
  lines.push("```");
  lines.push("");
  return lines.join("\n");
}

function collectCatalog() {
  const templates = readTemplates();
  const checks = readChecks();
  const errors = [];
  for (const entry of templates) errors.push(...validateTemplate(entry));
  const templateTypes = new Set(templates.map((entry) => entry.data.type));
  if (templateTypes.size !== templates.length) errors.push("duplicate template type across files");
  errors.push(...validateChecks(checks.rows, templateTypes));
  if (errors.length) fail(`book-interiors validation failed:\n- ${errors.join("\n- ")}`);
  return { templates, checks, ...buildCatalog(templates, checks) };
}

function fmt(value) {
  if (typeof value === "string") return value;
  return JSON.stringify(value);
}

function renderTemplateReference(entry, checks) {
  const d = entry.data;
  const lines = [];
  lines.push(`# ${d.title}`);
  lines.push("");
  lines.push(`Type id: \`${d.type}\` · audience: ${d.audience} · reading level: \`${d.book_studio_reading_level}\` · source: \`templates/${entry.file}\``);
  lines.push("");
  lines.push("This file is generated from `packages/book-interiors/templates`. Query the live template for exact values: `node packages/book-interiors/bin/rules.mjs templates get " + d.type + " --json`.");
  lines.push("");
  lines.push("## Page system");
  lines.push("");
  lines.push("| Page type | Role | Share | How it looks |");
  lines.push("|---|---|---|---|");
  for (const page of d.page_types) lines.push(`| \`${page.id}\` | ${page.role ?? ""} | ${page.share ?? ""} | ${page.text ?? ""} |`);
  lines.push("");
  lines.push("### Sequence rules");
  for (const ruleRow of d.sequence_rules) lines.push(`- **${ruleRow.id}** — ${ruleRow.rule}`);
  lines.push("");
  lines.push("### Randomise within invariants");
  if (d.randomise?.parameters?.length) {
    for (const param of d.randomise.parameters) {
      const constraint = param.range ? `range ${JSON.stringify(param.range)}` : param.choices ? `choices ${JSON.stringify(param.choices)}` : param.kind ?? "";
      lines.push(`- **${param.name}** (\`${param.path}\`) — ${constraint}${param.constraint ? `; ${param.constraint}` : ""}`);
    }
  }
  for (const invariant of d.randomise?.invariants ?? []) lines.push(`- Invariant **${invariant.id}** — ${invariant.rule}`);
  lines.push("");
  lines.push("## Design parameters");
  for (const [group, params] of Object.entries(d.params ?? {})) {
    lines.push("");
    lines.push(`### ${group}`);
    for (const [key, raw] of Object.entries(params)) {
      if (!raw || typeof raw !== "object") continue;
      const note = raw.note ? ` — ${raw.note}` : "";
      const estimate = raw.estimate ? " (estimate)" : "";
      lines.push(`- **${key}**: ${fmt(raw.value)}${estimate}${note}`);
    }
  }
  if (Array.isArray(d.weak_form_replaced) && d.weak_form_replaced.length) {
    lines.push("");
    lines.push("## Weak forms to reject");
    for (const item of d.weak_form_replaced) lines.push(`- Weak: ${item.weak}. Instead: ${item.instead}.`);
  }
  const applicable = checks.filter((row) => row.applies.includes(d.type));
  const important = applicable.filter((row) => row.severity === "blocker" || row.severity === "high");
  lines.push("");
  lines.push(`## Critic checks (${applicable.length} apply; ${important.length} blocker/high)`);
  for (const row of important) {
    lines.push("");
    lines.push(`### \`${row.slug}\` (${row.severity}${row.derived_threshold ? ", derived threshold" : ""}${row.measure_class === "automatic" ? ", automatic" : `, ${row.measure_class}`})`);
    lines.push(`${row.claim}`);
    if (row.pass) lines.push(`- Pass: ${row.pass}`);
    if (row.judgment && typeof row.judgment === "object") lines.push(`- Judgment: ${row.judgment.rubric ?? JSON.stringify(row.judgment)}`);
    lines.push(`- Measure: ${row.measure}`);
    lines.push(`- Fix: ${row.fix}`);
    lines.push(`- Evidence: ${row.evidence.join(", ")}`);
  }
  const other = applicable.filter((row) => row.severity !== "blocker" && row.severity !== "high");
  if (other.length) {
    lines.push("");
    lines.push("### Other applicable checks");
    for (const row of other) lines.push(`- \`${row.slug}\` (${row.severity}) — ${row.claim}`);
  }
  lines.push("");
  return lines.join("\n");
}

function renderAllChecks(checks) {
  const lines = [];
  lines.push("# Critic checks by severity");
  lines.push("");
  lines.push("Generated from `packages/book-interiors/critic-checks.jsonl`. Run `node packages/book-interiors/bin/rules.mjs checks list --applies <type>` for a filtered list.");
  lines.push("");
  for (const severity of severityOrder) {
    const rows = checks.filter((row) => row.severity === severity);
    lines.push(`## ${severity} (${rows.length})`);
    lines.push("");
    for (const row of rows) {
      lines.push(`- **\`${row.slug}\`** — ${row.claim}`);
      if (row.pass) lines.push(`  - Pass: ${row.pass}`);
      if (row.judgment && typeof row.judgment === "object" && row.judgment.rubric) lines.push(`  - Judgment: ${row.judgment.rubric}`);
      lines.push(`  - Applies: ${row.applies.join(", ")}`);
      lines.push(`  - Measure: ${row.measure}; fix: ${row.fix}`);
    }
    lines.push("");
  }
  return lines.join("\n");
}

function renderReferenceIndex(templates, checks) {
  const lines = [];
  lines.push("# Book type guidance index");
  lines.push("");
  lines.push("Every book begins by choosing a type template from `packages/book-interiors`, then reading its reference here. The reference is generated from the template and its applicable critic checks.");
  lines.push("");
  lines.push("| Type | Reference | Audience | Reading level | Blockers/High checks |");
  lines.push("|---|---|---|---|---:|");
  for (const entry of templates) {
    const d = entry.data;
    const important = checks.filter((row) => row.applies.includes(d.type) && (row.severity === "blocker" || row.severity === "high")).length;
    lines.push(`| ${d.title} | [\`${d.type}\`](types/${d.type}.md) | ${d.audience} | \`${d.book_studio_reading_level}\` | ${important} |`);
  }
  lines.push("");
  lines.push("- [Critic checks by severity](critic-checks.md)");
  lines.push("- [Cover design](cover.md)");
  lines.push("- [Print and handoff](print.md)");
  lines.push("");
  return lines.join("\n");
}

function generateReferences(outDir) {
  const { templates, checks } = collectCatalog();
  const files = new Map();
  files.set("index.md", renderReferenceIndex(templates, checks.rows));
  files.set("critic-checks.md", renderAllChecks(checks.rows));
  for (const entry of templates) {
    files.set(`types/${entry.data.type}.md`, renderTemplateReference(entry, checks.rows));
  }
  return files;
}

function writeFileChecked(filePath, content, check) {
  if (check) {
    if (!fs.existsSync(filePath)) fail(`missing generated file: ${path.relative(packageRoot, filePath)}`);
    if (fs.readFileSync(filePath, "utf8") !== content) fail(`generated drift: ${path.relative(packageRoot, filePath)} — run generate`);
    return;
  }
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, content);
}

function commandGenerate(check) {
  const catalog = collectCatalog();
  const files = {
    "templates.json": `${JSON.stringify(catalog.templatesCatalog, null, 2)}\n`,
    "checks.json": `${JSON.stringify(catalog.checksCatalog, null, 2)}\n`,
    "INDEX.md": indexMarkdown(catalog.templatesCatalog, catalog.checksCatalog),
  };
  for (const [name, content] of Object.entries(files)) writeFileChecked(path.join(catalogDir, name), content, check);
  if (!check) console.log(`generated ${Object.keys(files).length} catalog files for ${catalog.templates.length} templates and ${catalog.checks.rows.length} checks (digest ${catalog.digest})`);
}

function commandReferences(args) {
  const outIndex = args.indexOf("--out");
  const check = args.includes("--check");
  if (outIndex < 0 || !args[outIndex + 1]) fail("usage: rules.mjs references generate --out <dir> [--check]");
  const outDir = path.resolve(args[outIndex + 1]);
  for (const [name, content] of generateReferences(outDir)) writeFileChecked(path.join(outDir, name), content, check);
  if (!check) console.log(`generated references in ${outDir}`);
}

function proseTypesGo(templates) {
  const ids = templates.map((entry) => entry.data.type).sort();
  const lines = [
    "package prose",
    "",
    "// Generated from packages/book-interiors/catalog/templates.json by the book",
    "// type system. Add or change a template in that package and regenerate this",
    "// file so Prose Studio and Book Studio accept the same book type ids.",
    "var bookTypeTemplates = map[string]bool{",
    ...ids.map((id) => `\t"${id}": true,`),
    "}",
    "",
    "func validBookType(value string) bool { return bookTypeTemplates[value] }",
    "",
  ];
  return lines.join("\n");
}

function commandProseTypes(args) {
  const outIndex = args.indexOf("--out");
  const check = args.includes("--check");
  if (outIndex < 0 || !args[outIndex + 1]) fail("usage: rules.mjs generate-prose-types --out <book_types.go> [--check]");
  const outPath = path.resolve(args[outIndex + 1]);
  const content = proseTypesGo(readTemplates());
  if (check) {
    if (!fs.existsSync(outPath) || fs.readFileSync(outPath, "utf8") !== content) fail(`generated drift: ${outPath} — run generate-prose-types`);
    return;
  }
  fs.mkdirSync(path.dirname(outPath), { recursive: true });
  fs.writeFileSync(outPath, content);
  console.log(`wrote ${outPath}`);
}

function valueArg(name) {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
}

function commandTemplates() {
  const sub = args[1];
  const { templates } = collectCatalog();
  if (sub === "list") {
    if (json) {
      console.log(JSON.stringify(templates.map(templateSummary), null, 2));
      return;
    }
    for (const entry of templates) {
      const d = entry.data;
      console.log(`${d.type}\t${d.title}\t[${d.book_studio_reading_level}]\t${d.page_types.map((page) => page.id).join(",")}`);
    }
    return;
  }
  if (sub === "get") {
    const id = args[2];
    const entry = templates.find((item) => item.data.type === id);
    if (!entry) fail(`unknown template: ${id}`);
    console.log(json ? JSON.stringify(entry.data, null, 2) : fs.readFileSync(path.join(templatesDir, entry.file), "utf8"));
    return;
  }
  fail("usage: rules.mjs templates list|get <type> [--json]");
}

function commandChecks() {
  const sub = args[1];
  const allRows = collectCatalog().checks.rows;
  if (sub === "list") {
    let selected = allRows;
    const severity = valueArg("--severity");
    const applies = valueArg("--applies");
    if (severity) selected = selected.filter((row) => row.severity === severity);
    if (applies) selected = selected.filter((row) => row.applies.includes(applies));
    if (args.includes("--operator")) selected = selected.filter((row) => row.operator);
    if (args.includes("--automatic")) selected = selected.filter((row) => row.measure_class === "automatic");
    if (json) {
      console.log(JSON.stringify(selected, null, 2));
      return;
    }
    for (const row of selected) console.log(`${row.severity}\t${row.slug}\t${row.applies.join(",")}\t${row.claim}`);
    return;
  }
  if (sub === "show") {
    const key = args[2];
    const row = allRows.find((item) => item.slug === key || item.id === key || item.id === `12-critic-checks#${key}`);
    if (!row) fail(`unknown check: ${key}`);
    console.log(JSON.stringify(row, null, 2));
    return;
  }
  fail("usage: rules.mjs checks list [--severity s] [--applies type] [--operator] [--automatic] [--json] | checks show <slug>");
}

function commandStats() {
  const { templatesCatalog, checksCatalog } = collectCatalog();
  if (json) {
    console.log(JSON.stringify({ templates: templatesCatalog.count, checks: checksCatalog.counts, digest: templatesCatalog.digest }, null, 2));
    return;
  }
  console.log(`${templatesCatalog.count} book types; ${checksCatalog.counts.total} critic checks (${checksCatalog.counts.by_severity.blocker ?? 0} blocker, ${checksCatalog.counts.by_severity.high ?? 0} high); digest ${templatesCatalog.digest}`);
}

const command = args[0];
try {
  if (command === "generate") commandGenerate(args.includes("--check"));
  else if (command === "validate") {
    const { templates, checks } = collectCatalog();
    console.log(`valid: ${templates.length} templates, ${checks.rows.length} checks`);
  } else if (command === "templates") commandTemplates();
  else if (command === "checks") commandChecks();
  else if (command === "references" && args[1] === "generate") commandReferences(args.slice(2));
  else if (command === "generate-prose-types") commandProseTypes(args.slice(1));
  else if (command === "stats") commandStats();
  else fail("usage: rules.mjs generate [--check] | validate | templates list|get <type> | checks list|show | references generate --out <dir> [--check] | generate-prose-types --out <file> [--check] | stats");
} catch (error) {
  fail(error.stack || String(error));
}
