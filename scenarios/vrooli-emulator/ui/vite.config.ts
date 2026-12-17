import react from "@vitejs/plugin-react";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  test: { setupFiles: ["./src/test-utils/setupTests.ts"], coverage: { reporter: ["json-summary", "json", "text"] } },
});
