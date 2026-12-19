import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

// scripts/gen-strings.test.mjs checks this UI's real string registry; the other
// script tests run under node:test (`test:template-library`).
export default scenarioViteConfig([react(), stringsCodegen()], {
  test: { include: ["src/**/*.{test,spec}.{ts,tsx}", "scripts/gen-strings.test.mjs"] },
});
