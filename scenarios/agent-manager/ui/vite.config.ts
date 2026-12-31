import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const rootDir = dirname(fileURLToPath(import.meta.url)), apiBaseRoot = resolve(rootDir, "node_modules/@vrooli/api-base");
const libraryAliases = [{ find: /^@vrooli\/agent-launch$/, replacement: resolve(rootDir, "../../../packages/agent-launch/src/index.js") }, { find: /^@vrooli\/agent-launch\/styles\.css$/, replacement: resolve(rootDir, "../../../packages/agent-launch/src/styles.css") }, { find: "@vrooli/api-base/notifications/react", replacement: resolve(apiBaseRoot, "dist/client/notification-preferences-react.js") }, { find: "@vrooli/api-base/notifications", replacement: resolve(apiBaseRoot, "dist/client/notification-preferences.js") }, { find: /^@vrooli\/api-base$/, replacement: resolve(apiBaseRoot, "dist/index.js") }, ...["clsx", "tailwind-merge", "lucide-react", "react-markdown", "remark-gfm", "mermaid", "shiki"].map((name) => ({ find: new RegExp(`^${name}$`), replacement: resolve(rootDir, "node_modules", name) }))];
export default scenarioViteConfig([react()], ({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  return { sourceLibrary: { devOnly: false }, sourceLibraryPosition: 1, resolve: { dedupe: ["react", "react-dom", "@tanstack/react-query", "@testing-library/react", "react-router-dom"], alias: libraryAliases }, server: { port: env.VITE_DEV_SERVER_PORT ? Number(env.VITE_DEV_SERVER_PORT) : 5173, host: true }, preview: { port: env.VITE_PREVIEW_PORT ? Number(env.VITE_PREVIEW_PORT) : 4173, host: true }, test: { server: { deps: { inline: [/@vrooli\/api-base/] } }, include: ["src/**/*.test.{ts,tsx}"], coverage: { reporter: ["json-summary", "json", "text"] } } };
});
