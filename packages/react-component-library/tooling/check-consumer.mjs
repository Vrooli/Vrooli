// Read-only check of what a scenario's public RCL imports actually resolve to.
// A catalog release, registry link or preview alone cannot establish this.
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

const [scenario, ...pins] = process.argv.slice(2);
if (!/^[a-z0-9][a-z0-9-]*$/.test(scenario ?? "") || !pins.length)
  throw Error("Usage: node packages/react-component-library/tooling/check-consumer.mjs SCENARIO Asset@1.2.3 [...]");
const root = new URL("../../../scenarios/", import.meta.url);
for (const pin of pins) {
  const match = /^([A-Za-z0-9_-]+)@(\d+)\.\d+\.\d+$/.exec(pin.replace(/^react-component-library:/, ""));
  if (!match) throw Error("Use an exact published version for " + pin);
  const [, name, major] = match;
  const expected = pin.split("@").at(-1);
  const subpath = name + "/" + major;
  try {
    const pkg = new URL(scenario + "/ui/node_modules/@vrooli/react-component-library/", root);
    const manifest = JSON.parse(await readFile(new URL("package.json", pkg), "utf8"));
    const entry = manifest.exports["./" + subpath]?.import;
    if (!entry) throw Error("missing public export");
    const file = fileURLToPath(new URL(entry, pkg));
    const target = (await readFile(file, "utf8")).match(/\/versions\/([^/]+)\//)?.[1];
    if (!target) throw Error("unknown version in " + file);
    const exact = manifest.exports["./" + name + "/" + expected]?.import;
    if (target !== expected || !exact)
      throw Error("installed " + target + ", expected " + expected + ". Check publication, rebuild RCL and refresh this consumer.");
    console.log(scenario, subpath, target, "installed. Verify the served bundle and journey separately.");
  } catch (error) {
    console.error(scenario, subpath, error.message);
    process.exitCode = 1;
  }
}
