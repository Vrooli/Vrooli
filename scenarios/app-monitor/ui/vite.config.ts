import react from "@vitejs/plugin-react";
import path from "path";
import { loadEnv } from "vite";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  return {
    server: { port: parseInt(env.VITE_PORT), host: true, proxy: { "/api": { target: `http://localhost:${env.API_PORT}`, changeOrigin: true }, "/ws": { target: `ws://localhost:${env.API_PORT}`, ws: true, changeOrigin: true } } },
    resolve: { alias: Object.fromEntries(["", "components", "hooks", "services", "types", "utils"].map((name) => [name ? `@${name}` : "@", path.resolve(__dirname, "./src", name)])) },
    build: { outDir: "dist", sourcemap: true },
    test: { pool: "forks", maxWorkers: 1, minWorkers: 1, fileParallelism: false, testTimeout: 10_000, hookTimeout: 10_000, coverage: { reporter: ["json-summary", "json", "text"] } },
  };
});
