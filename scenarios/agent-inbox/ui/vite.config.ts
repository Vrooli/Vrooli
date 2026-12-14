import react from "@vitejs/plugin-react";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const rootDir = dirname(fileURLToPath(import.meta.url));

export default scenarioViteConfig([react()], {
  sourceLibrary: { devOnly: true }, sourceLibraryPosition: 1,
  resolve: { dedupe: ["mermaid"], alias: [...["clsx", "tailwind-merge", "lucide-react"].map((name) => ({ find: name, replacement: resolve(rootDir, "node_modules", name) })), { find: "@", replacement: "/src" }] },
  build: { rollupOptions: { output: { manualChunks: { mermaid: ["mermaid"] } } } },
  test: { passWithNoTests: true, coverage: { reporter: ["json-summary", "json", "text"] } },
});
