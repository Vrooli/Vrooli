import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import type { Plugin } from "vite";

/** Give the worker this build's HTML and complete asset inventory, including
 * lazy modules. There is no need to save a page returned to a signed-in user. */
export function offlineShell(): Plugin {
  return {
    name: "onboarding-offline",
    apply: "build",
    enforce: "post",
    generateBundle(_, bundle) {
      const entry = bundle["index.html"];
      if (entry?.type !== "asset") return;
      const html = String(entry.source);
      const files = Object.keys(bundle).filter((name) => name.startsWith("assets/") && !name.endsWith(".map")).sort();
      const worker = readFileSync(new URL("./sw.js", import.meta.url), "utf8");
      const data = JSON.stringify({ html, files });
      const revision = createHash("sha256").update(worker).update(data).digest("hex").slice(0, 24);
      this.emitFile({
        type: "asset",
        fileName: "sw.js",
        source: `const REVISION = "${revision}";\nconst SHELL = ${data};\n${worker}`,
      });
    },
  };
}
