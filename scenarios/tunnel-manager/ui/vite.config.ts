import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

// INTEROP-CRITICAL: The shared configuration supplies the scenario proxy and embedded asset base.
export default scenarioViteConfig([react(), stringsCodegen()]);
