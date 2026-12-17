import react from "@vitejs/plugin-react";
import path from "path";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {
  resolve: { alias: { "@": path.resolve(__dirname, "./src") } },
  build: { outDir: "dist", sourcemap: true },
  test: { environment: "jsdom", setupFiles: [] },
});
