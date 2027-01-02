import react from "@vitejs/plugin-react";
import path from "path";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const port = Number.parseInt(process.env.UI_PORT || "5173", 10);

export default scenarioViteConfig([react()], {
  resolve: { alias: { "@": path.resolve(__dirname, "./src") } },
  server: { host: "0.0.0.0", port },
  preview: { host: "0.0.0.0", port: Number.parseInt(process.env.UI_PORT || "4173", 10) },
});
