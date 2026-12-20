import react from "@vitejs/plugin-react";
import { resolve } from "node:path";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  build: { outDir: resolve(__dirname, "../api/webui"), emptyOutDir: true, sourcemap: false },
  server: { host: "0.0.0.0", port: 5173 },
});
