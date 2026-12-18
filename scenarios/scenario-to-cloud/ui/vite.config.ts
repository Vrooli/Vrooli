import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()]);
