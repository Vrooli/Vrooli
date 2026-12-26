const { readFile } = require("node:fs/promises");
const path = require("node:path");

// electron-builder can reuse an old sidecar directory even when the shell was
// just rebuilt. Keep the old payload intact and require a new owner build.
async function checkBundle({ packager }) {
  const root = packager.projectDir;
  const read = (file) => readFile(path.join(root, file));
  const [manifest, metadata, name, current, payload] = await Promise.all([
    read("bundle/bundle.json").then(JSON.parse),
    read("package.json").then(JSON.parse),
    read("../../name.txt").then(bytes => bytes.toString("utf8").trim()),
    read("../../ui/dist/index.html"),
    read("bundle/ui/dist/index.html"),
  ]);
  if (manifest.app?.name !== name || manifest.app?.version !== metadata.version ||
      metadata.build.productName !== name || !current.equals(payload)) {
    throw new Error("Desktop bundle does not match this product, version or UI. Rebuild the sidecar with scenario-to-desktop before packaging.");
  }
}

module.exports = checkBundle;
