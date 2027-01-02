import { createHash } from "node:crypto";
import { readFileSync, readdirSync } from "node:fs";

export default function offlineWorker() {
  return {
    name: "nooch-offline-worker",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const media = readdirSync(new URL("../public/assets/meal-media", import.meta.url), { withFileTypes: true }).filter((entry) => entry.isFile() && /\.[a-f0-9]{12}\.webp$/.test(entry.name)).map((entry) => `assets/meal-media/${entry.name}`);
      const assets = [...Object.keys(bundle).filter((file) => file.startsWith("assets/")), ...media].sort();
      const worker = readFileSync(new URL("./service-worker.js", import.meta.url), "utf8");
      const version = createHash("sha256").update(worker).update("\n").update(assets.join("\n")).digest("hex").slice(0, 16);
      this.emitFile({ type: "asset", fileName: "sw.js", source: `const shellVersion = ${JSON.stringify(version)};\nconst assets = ${JSON.stringify(assets)};\n${worker}` });
    },
  };
}
