import react from "@vitejs/plugin-react";
import healthCheckPlugin, { proxyTarget } from "./scripts/vite-health-check-plugin.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const host = process.env.VITE_HOST || process.env.UI_HOST || "0.0.0.0", port = parseInt(process.env.UI_PORT || process.env.FUNNEL_UI_PORT || "20000", 10);
export default scenarioViteConfig([react(), healthCheckPlugin()], { resolve: { dedupe: ["react", "react-dom"] }, server: { host, port, proxy: { "/api": { target: proxyTarget, changeOrigin: true } } }, preview: { host, port }, optimizeDeps: { include: ["react", "react-dom"] } });
