import react from "@vitejs/plugin-react";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  build: { target: "chrome67" },
  test: {
    pool: "forks", poolOptions: { forks: { minForks: 1, maxForks: 1 } },
    server: { deps: { inline: [/@vrooli\//] } },
    testTimeout: 30_000, hookTimeout: 30_000,
    coverage: { reporter: ["json-summary", "json", "text"] },
  },
});
