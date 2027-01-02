import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

// INTEROP-CRITICAL: keep the shared relative base so lazy chunks load behind the host proxy.
export default scenarioViteConfig([react(), stringsCodegen()], {
  // Compute panels import generated TypeScript contracts.
  // Cap jsdom concurrency so navigation timers also run under coverage.
  test: { minWorkers: 1, maxWorkers: 4, server: { deps: { inline: [/@vrooli\/compute-ui/] } } },
});
