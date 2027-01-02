// Read static assets only. Never load the workspace or request session data.
import { readFile } from "node:fs/promises";
import { isDeepStrictEqual } from "node:util";

const base = new URL(process.argv[2]);
if (!base.pathname.endsWith("/")) base.pathname += "/";
async function served(path) {
  const response = await fetch(new URL(path, base), { redirect: "error", cache: "no-store" });
  if (!response.ok) throw Error(path + " HTTP " + response.status);
  const bytes = Buffer.from(await response.arrayBuffer());
  if (path !== "index.html" && !isDeepStrictEqual(bytes, await readFile(new URL("../../dist/" + path, import.meta.url))))
    throw Error("Different local and served builds at " + path);
  return bytes.toString();
}

const html = await served("index.html");
const entry = html.match(/src="(?:\.\/|\/)?assets\/(index-[\w-]+\.js)"/)?.[1];
if (!entry) throw Error("Missing Vite entry");
const chunks = new Map();
async function load(name) {
  if (!chunks.has(name)) chunks.set(name, served("assets/" + name));
  return chunks.get(name);
}
async function child(parent, name) {
  const file = (await load(parent)).match(new RegExp(name + "-[\\w-]+\\.js"))?.[0];
  if (!file) throw Error("Missing " + name + " in " + parent);
  return file;
}

const workspace = await child(entry, "Workspace");
for (const drawer of ["ArchiveDrawer", "ApprovalsDrawer"]) {
  const file = await child(workspace, drawer);
  const sources = [await load(file)];
  for (const [, dependency] of sources[0].matchAll(/from\s*["']\.\/([\w-]+\.js)["']/g))
    sources.push(await load(dependency));
  const expected = ["data-rcl-collection-group"];
  if (drawer === "ArchiveDrawer") expected.push("data-rcl-collection-reader", "data-navigation");
  const missing = expected.filter(marker => !sources.some(source => source.includes(marker)));
  console.log(entry, workspace, file, missing.length ? "missing " + missing.join(", ") : "markers present");
  if (missing.length) process.exitCode = 1;
}
