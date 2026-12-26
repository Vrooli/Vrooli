import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], {
  test: {
    // The other scripts/*.test.mjs are node:test suites.
    include: ["src/**/*.{test,spec}.{ts,tsx}", "scripts/gen-strings.test.mjs"],
    // It reads the generated contracts, which are TypeScript, so it can't run untouched.
    server: { deps: { inline: [/@vrooli\/compute-ui/] } },
  },
});
