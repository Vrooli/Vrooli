import react from "@vitejs/plugin-react";
import RequirementReporter from "@vrooli/vitest-requirement-reporter";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  test: {
    reporters: ["default", new RequirementReporter({ outputFile: "coverage/vitest-requirements.json" })],
    coverage: { reporter: ["json-summary", "json", "text"] },
  },
  coverageExclude: ["src/consts/selectors.ts", "src/**/types.ts", "src/**/index.ts", "src/shared/hooks/**", "src/surfaces/**/**Surface.tsx"],
});
