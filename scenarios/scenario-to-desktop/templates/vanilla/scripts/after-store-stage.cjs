// Only the MSIX staging target opts into this hook. A leftover directory from
// a different app or version must never inherit the current manifest.
const fs = require("node:fs");
const path = require("node:path");
const afterPack = require("./after-pack.js");
const { fingerprint } = require("./store-package.cjs");

exports.default = async (context) => {
  if (context.electronPlatformName !== "win32")
    throw new Error("Expected Windows staging.");
  await afterPack.default(context);
  const archive = path.join(context.appOutDir, "resources", "app.asar");
  const { id, version } = context.packager.appInfo;
  fs.writeFileSync(
    context.appOutDir + ".store.json",
    JSON.stringify({
      id,
      version,
      archive: await fingerprint(archive),
    }),
  );
};
