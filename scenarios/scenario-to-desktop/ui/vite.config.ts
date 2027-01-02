import react from "@vitejs/plugin-react";
import { resolve } from "path";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const UI_PORT = process.env.UI_PORT;
if (!UI_PORT && process.argv.includes("serve")) throw new Error("UI_PORT environment variable is required. Run the scenario through the Vrooli lifecycle so it is provided automatically.");

export default scenarioViteConfig([react()], ({ mode }) => ({
  profileAliases: false,
  resolve: { alias: { "@": resolve(__dirname, "./src"), ...(mode === "profile" ? { "react-dom/client": "react-dom/profiling" } : {}) } },
  server: { port: UI_PORT ? parseInt(UI_PORT, 10) : 3000, strictPort: true, host: true },
  build: { outDir: "dist", sourcemap: false, target: "esnext", rollupOptions: { output: { manualChunks: { vendor: ["react", "react-dom"], query: ["@tanstack/react-query"] } } } },
}));
