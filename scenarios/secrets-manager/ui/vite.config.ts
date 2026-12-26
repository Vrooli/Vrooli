// INTEROP-CRITICAL: retain the host base URL, UI port and /health route supplied by scenarioViteConfig.
import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const health = (req: any, res: any, next: () => void) => req.url === "/health" ? (res.setHeader("Content-Type", "application/json"), res.end(JSON.stringify({ status: "ready", service: "secrets-manager-ui", timestamp: new Date().toISOString() }))) : next();
const healthPlugin = { name: "secrets-manager-ui-health", configureServer: (server: any) => { server.middlewares.use(health); }, configurePreviewServer: (server: any) => { server.middlewares.use(health); } };

export default scenarioViteConfig([react(), healthPlugin], ({ mode }) => {
  const configuredPort = loadEnv(mode, process.cwd(), "UI_").UI_PORT?.trim(), uiPort = configuredPort ? Number(configuredPort) : 4173;
  if (!Number.isInteger(uiPort) || uiPort < 1 || uiPort > 65535) throw new Error("UI_PORT must be an integer between 1 and 65535");
  return { server: { host: true, port: Number(uiPort) }, preview: { host: true, port: Number(uiPort) }, coverageExclude: ["src/consts/**", "src/i18n/index.ts"] };
});
