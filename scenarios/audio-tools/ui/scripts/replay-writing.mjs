import { existsSync, linkSync, mkdtempSync, rmSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";
import { startVitest } from "vitest/node";

const { values, positionals } = parseArgs({
  allowPositionals: true,
  options: { "auto-format": { type: "boolean" }, help: { type: "boolean", short: "h" } },
});
if (values.help || positionals.length !== 2) {
  console.error("Usage: node scripts/replay-writing.mjs PLAN.json NEW.jsonl [--auto-format]");
  process.exit(values.help ? 0 : 2);
}

const [plan, output] = positionals.map(path => resolve(path));
if (existsSync(output)) throw new Error("Choose a new output file. This one already exists.");

// Publish only a complete run. A competing run cannot replace the destination.
const stage = mkdtempSync(join(dirname(output), ".pan-replay-"));
const report = join(stage, "observations.jsonl");
try {
  process.chdir(fileURLToPath(new URL("../", import.meta.url)));
  await startVitest("test", ["src/features/studio/WritingReplay.test.tsx"], {
    run: true,
    provide: { panReplay: { plan, report, autoFormat: Boolean(values["auto-format"]) } },
  });
  if (!process.exitCode) linkSync(report, output);
} finally {
  rmSync(stage, { recursive: true, force: true });
}
