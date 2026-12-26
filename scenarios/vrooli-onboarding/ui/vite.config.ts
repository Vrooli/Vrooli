import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";
import react from "@vitejs/plugin-react";

export default scenarioViteConfig([react()], {
  test: { coverage: { reporter: ["json-summary", "json", "text"] } },
  coverageExclude: ["src/**/*_test.{ts,tsx}", "src/test-utils.tsx"],
});
