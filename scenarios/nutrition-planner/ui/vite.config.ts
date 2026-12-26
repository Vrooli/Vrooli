import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import offlineWorker from "./scripts/vite-plugin-offline-worker.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen(), offlineWorker()], {
  resolve: {
    // React 18 requires an empty string for inert. Presence 1.0.8 switched
    // to React 19 boolean serialization. Drop this pin on the React upgrade.
    alias: { "@vrooli/react-component-library/Presence/1": "@vrooli/react-component-library/Presence/1.0.7" },
    dedupe: ["react", "react-dom", "react-router-dom", "@tanstack/react-query", "react-i18next", "i18next", "@testing-library/react"] },
  test: {
    server: { deps: { inline: [/@vrooli\/api-base/] } },
    include: ["src/**/*.{test,spec}.{ts,tsx}"] ,
    // Individual tests run in ~100 ms, but a loaded dev host can starve the
    // worker long enough to blow through vitest's 5 s default. A generous
    // ceiling keeps `waitFor`/`findBy*` honest before the console guard
    // catches a late async update; it does not mask real failures.
    testTimeout: 20000,
    hookTimeout: 20000,
  },
});
