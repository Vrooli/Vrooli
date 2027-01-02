import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const packageRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const cli = path.join(packageRoot, "bin/rules.mjs");

function run(args) {
  return execFileSync(process.execPath, [cli, ...args], { cwd: packageRoot, encoding: "utf8" });
}

test("catalog is generated and validated", () => {
  run(["validate"]);
  run(["generate", "--check"]);
  const templates = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/templates.json"), "utf8"));
  const checks = JSON.parse(fs.readFileSync(path.join(packageRoot, "catalog/checks.json"), "utf8"));
  assert.equal(templates.count, 13);
  assert.equal(checks.counts.total, 128);
  assert.equal(checks.counts.by_severity.blocker, 20);
  assert.deepEqual(templates.templates.map((row) => row.type).sort(), [
    "activity-workbook", "board-book", "chapter-book", "comic-graphic-novel", "early-reader",
    "exercise-workbook", "illustrated-nonfiction", "interactive-lesson", "manga", "novel",
    "picture-book", "prompt-journal", "webtoon",
  ]);
});

test("query front door returns a template and filters checks", () => {
  const template = JSON.parse(run(["templates", "get", "picture-book", "--json"]));
  assert.equal(template.type, "picture-book");
  assert.equal(template.page_types.length, 12);
  const blockers = JSON.parse(run(["checks", "list", "--applies", "picture-book", "--severity", "blocker", "--json"]));
  assert.ok(blockers.length > 0);
  assert.ok(blockers.every((row) => row.applies.includes("picture-book") && row.severity === "blocker"));
  const check = JSON.parse(run(["checks", "show", "small-picture-text-band"]));
  assert.equal(check.slug, "small-picture-text-band");
});

test("references generate deterministically into a scratch directory", () => {
  const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "book-interiors-"));
  try {
    run(["references", "generate", "--out", scratch]);
    const index = fs.readFileSync(path.join(scratch, "index.md"), "utf8");
    assert.match(index, /picture-book/);
    assert.ok(fs.existsSync(path.join(scratch, "types/picture-book.md")));
    assert.ok(fs.existsSync(path.join(scratch, "critic-checks.md")));
    const before = fs.readFileSync(path.join(scratch, "types/picture-book.md"), "utf8");
    run(["references", "generate", "--out", scratch, "--check"]);
    assert.equal(fs.readFileSync(path.join(scratch, "types/picture-book.md"), "utf8"), before);
  } finally {
    fs.rmSync(scratch, { recursive: true, force: true });
  }
});
