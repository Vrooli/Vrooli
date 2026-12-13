import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import offlineWorker from "./scripts/vite-plugin-offline-worker.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen(), offlineWorker()], {
  resolve: { dedupe: ["react", "react-dom", "react-router-dom", "@tanstack/react-query", "react-i18next", "i18next", "@testing-library/react"] },
  test: { server: { deps: { inline: [/@vrooli\/api-base/] } }, include: ["src/**/*.{test,spec}.{ts,tsx}"] },
});
