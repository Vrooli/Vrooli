import react from "@vitejs/plugin-react";
import { createRequire } from "node:module";
import RequirementReporter, { nativeAssertionOptions } from "@vrooli/vitest-requirement-reporter";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], {
  test: { expect: nativeAssertionOptions(createRequire(import.meta.url)("vitest/package.json").version as string), reporters: ["default", new RequirementReporter({ verbose: false, emitStdout: false, autoClear: false })] },
});
