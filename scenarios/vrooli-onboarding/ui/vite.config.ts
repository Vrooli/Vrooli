import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";
import react from "@vitejs/plugin-react";

export default scenarioViteConfig([react()], {
  // Whole screens with 500 apps, on a computer that is often busy with other work.
  test: { testTimeout: 30_000, coverage: { reporter: ["json-summary", "json", "text"] } },
});
