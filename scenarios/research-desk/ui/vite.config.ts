import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], { test: {
        environmentMatchGlobs: [['src/**/*.{ts,tsx}', './src/test-environment.ts']],
        server: { deps: { inline: [/@vrooli\/api-base/] } },
        include: ['src/**/*.{test,spec}.{ts,tsx}']
    } });
