import react from "@vitejs/plugin-react";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const uiPort = parseInt(process.env.UI_PORT || "") || 9101, apiBase = `http://localhost:${parseInt(process.env.API_PORT || "")}`;
const health = (req: any, res: any, next: any) => !req?.url?.startsWith("/health") ? next() : (res.setHeader("Content-Type", "application/json"), res.end(JSON.stringify({ status: "healthy", service: "graph-studio-ui", timestamp: new Date().toISOString() })));
const healthPlugin = { name: "graph-studio-health-endpoint", configureServer: (server: any) => server.middlewares.use(health), configurePreviewServer: (server: any) => server.middlewares.use(health) };

export default scenarioViteConfig([react(), healthPlugin], { server: { port: uiPort, host: true, proxy: { "/api": { target: apiBase, changeOrigin: true, secure: false }, "/ws": { target: apiBase.replace("http:", "ws:"), ws: true, changeOrigin: true, secure: false } } }, preview: { port: uiPort, host: true } });
