import react from "@vitejs/plugin-react";
import RequirementReporter from "@vrooli/vitest-requirement-reporter";
import type { Reporter } from "vitest/reporters";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  test: {
    reporters: [new RequirementReporter({ outputFile: "coverage/vitest-requirements.json", emitStdout: true, verbose: true, conciseMode: true }) as unknown as Reporter],
    coverage: { reporter: ["json-summary", "json", "text"] },
  },
});
