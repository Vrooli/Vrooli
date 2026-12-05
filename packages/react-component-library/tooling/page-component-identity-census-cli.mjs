import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { inspectPageComponentCensus } from "./page-component-identity-census.mjs";

function usage() {
  console.error("usage: node page-component-identity-census-cli.mjs <repo-root> <pages.json> <rcl-library-root>");
  process.exit(2);
}

const [repoRootArg, inputArg, libraryArg] = process.argv.slice(2);
if (!repoRootArg || !inputArg || !libraryArg) usage();

try {
  const repoRoot = resolve(repoRootArg);
  const inputPath = resolve(repoRoot, inputArg);
  const input = JSON.parse(readFileSync(inputPath, "utf8"));
  const result = await inspectPageComponentCensus({
    repoRoot,
    libraryRoot: libraryArg,
    pages: input.pages,
  });
  console.log(JSON.stringify(result, null, 2));
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
}
