import { readFile, readdir, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import postcss from "postcss";
import tailwindcss from "tailwindcss";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(scriptDir, "../../../..");
const adapterRoot = join(repoRoot, "templates", "design");
const content = [
  join(repoRoot, "scenarios", "react-component-library", "library", "**", "*.{ts,tsx}"),
];
const kits = [];
for (const entry of await readdir(adapterRoot, { withFileTypes: true })) {
  if (!entry.isDirectory() || entry.name.startsWith("_")) continue;
  const directory = join(adapterRoot, entry.name);
  const files = await readdir(directory);
  if (!files.includes("kit.json") && !files.includes("adapters")) continue;
  const kit = JSON.parse(await readFile(join(directory, "kit.json"), "utf8"));
  if (kit.id !== entry.name)
    throw new Error(`kit directory ${entry.name} disagrees with kit id ${kit.id}`);
  const adapter = kit.adapters?.["react-vite-tailwind"];
  if (!adapter) continue;
  if (adapter.path !== "adapters/react-vite-tailwind")
    throw new Error(`invalid React adapter path in ${kit.id}/kit.json`);
  kits.push(join(directory, adapter.path));
}
if (!kits.length) throw new Error("No React preview kits found");

for (const adapter of kits.sort()) {
  const theme = JSON.parse(await readFile(join(adapter, "tailwind.theme.json"), "utf8"));
  const result = await postcss([
    tailwindcss({
      content,
      corePlugins: { preflight: false },
      theme: { extend: theme },
      plugins: [],
    }),
  ]).process("@tailwind utilities;", { from: join(adapter, "preview-utilities.input.css") });
  await writeFile(join(adapter, "preview-utilities.css"), result.css);
  console.log(`built ${adapter}/preview-utilities.css`);
}
