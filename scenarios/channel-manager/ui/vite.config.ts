import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], {
  test: { coverage: { include: ["src/**/*.{ts,tsx}", "src/**/*.{js,jsx}"] } },
  coverageExclude: ["src/**/*.test.{js,jsx}"],
});
