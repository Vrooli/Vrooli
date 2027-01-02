import react from "@vitejs/plugin-react";
import RequirementReporter from "@vrooli/vitest-requirement-reporter";
import type { Reporter } from "vitest";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  test: { passWithNoTests: false, reporters: [new RequirementReporter({ outputFile: "coverage/vitest-requirements.json", emitStdout: true, verbose: true, conciseMode: true, artifactsDir: "coverage/unit", autoClear: true }) as unknown as Reporter], coverage: { reporter: ["json-summary", "json", "text"] } },
});
