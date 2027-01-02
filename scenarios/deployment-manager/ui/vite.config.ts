import react from "@vitejs/plugin-react";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => ({
  profileAliases: false,
  resolve: { alias: mode === "profile" ? [{ find: "react-dom/client", replacement: new URL("./node_modules/react-dom/profiling.js", import.meta.url).pathname }] : [] },
  esbuild: { keepNames: true },
  test: { minWorkers: 1, maxWorkers: 1 },
}));
