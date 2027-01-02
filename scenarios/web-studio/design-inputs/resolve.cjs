const fs = require("node:fs");
const registry = require("./registry.js");
function read(path) {
  return JSON.parse(fs.readFileSync(path, "utf8"));
}
try {
  const [catalog, request] = process.argv.slice(2);
  if (!catalog)
    throw Error("Usage: node resolve.cjs catalog.json [request.json]");
  const result = registry(read(catalog)).resolve(request ? read(request) : {});
  process.stdout.write(JSON.stringify(result.document, null, 2) + "\n");
} catch (e) {
  console.error(e.message);
  process.exitCode = 1;
}
