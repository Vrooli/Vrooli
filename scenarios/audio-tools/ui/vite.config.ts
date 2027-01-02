import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], {
  resolve: {
    alias: {
      "@vrooli/audio-capture-browser": fileURLToPath(new URL("../../../packages/audio-capture-browser/src/index.ts", import.meta.url)),
    },
  },
  optimizeDeps: { exclude: ["@vrooli/audio-capture-browser"] },
  server: { fs: { allow: ["../../", "../../../packages"] } },
  test: { server: { deps: { inline: [/@vrooli\/(audio-capture-browser|react-component-library)/] } } },
});
