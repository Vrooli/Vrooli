import { resolve } from "node:path";
import { inspectPageComponentIdentity } from "./page-component-identity.mjs";

function usage() {
  console.error("usage: node page-component-identity-cli.mjs <repo-root> <page-source> <build-freshness.json> <rcl-library-root> [--kind <kind>] [--route <path>]");
  process.exit(2);
}

const args = process.argv.slice(2);
if (args.length < 4) usage();
const [repoRootArg, pageArg, freshnessArg, libraryArg, ...options] = args;
const option = (name) => {
  const index = options.indexOf(name);
  return index >= 0 ? options[index + 1] : undefined;
};

try {
  const result = await inspectPageComponentIdentity({
    repoRoot: resolve(repoRootArg),
    pageSourcePath: resolve(repoRootArg, pageArg),
    buildManifestPath: resolve(repoRootArg, freshnessArg),
    libraryRoot: resolve(repoRootArg, libraryArg),
    pageKind: option("--kind"),
    route: option("--route"),
  });
  console.log(JSON.stringify(result, null, 2));
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
}
