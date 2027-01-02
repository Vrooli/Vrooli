import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], {
  coverageExclude: [
    "src/components/experience/ExperienceSurface.tsx",
    "src/components/ui/empty-state.tsx",
    "src/components/ui/data-table.tsx",
    "src/lib/profiler.ts",
  ],
});
