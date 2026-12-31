import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const moduleName = "virtual:brand-editor";
const root = dirname(fileURLToPath(import.meta.url));
const manifest = resolve(root, "../src/manual.json");
const directory = resolve(root, "../src/features");

// The editor still shares lexical declarations across its features. Bind them
// to a single instance, never to the window. Vite fingerprints this module
// with the application and loads the same source in development and production.
export function featureSource(requested,watch = () => {}) {
  function read(url) {
    watch(url);
    return readFileSync(url, "utf8");
  }
  const names = JSON.parse(read(manifest));
  if (new Set(names).size !== names.length)
    throw new Error("Duplicate feature in editor manifest");
  const selected = requested ? names.filter(name=>requested.includes(name)) : names;
  if (requested && selected.length!==requested.length)
    throw new Error("Unknown or duplicate editor feature in fixture: "+requested.join(", "));
  const features = selected.map(
    (name) => "// " + name + "\n" + read(resolve(directory, name + ".js")),
  );
  return features.join("\n;\n");
}

export function editorSource(watch) {
  return `export function startEditor(services) {
${featureSource(undefined,watch)}
return openLibrary();
}`;
}

export function editorModule() {
  return {
    name: "brand-editor",
    resolveId(id) {
      if (id === moduleName) return "\0" + id;
    },
    load(id) {
      if (id === "\0" + moduleName)
        return editorSource((file) => this.addWatchFile(file));
    },
  };
}
