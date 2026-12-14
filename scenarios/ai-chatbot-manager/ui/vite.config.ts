import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => {
  const apiPort = loadEnv(mode, process.cwd(), "").API_PORT || process.env.API_PORT || "8090";
  return {
    preview: { host: "0.0.0.0", port: Number(process.env.UI_PORT) || 4173 },
    server: { host: "0.0.0.0", port: Number(process.env.UI_PORT) || 5173, proxy: { "/api": { target: `http://localhost:${apiPort}`, changeOrigin: true }, "/ws": { target: `http://localhost:${apiPort}`, changeOrigin: true, ws: true } } },
  };
});
