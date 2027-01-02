import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  return {
    oxc: mode === "profile" ? false : undefined,
    build: mode === "profile" ? { rolldownOptions: { output: { keepNames: true } } } : undefined,
    server: { port: env.VITE_DEV_SERVER_PORT ? Number(env.VITE_DEV_SERVER_PORT) : 5173, host: true },
    preview: { port: env.VITE_PREVIEW_PORT ? Number(env.VITE_PREVIEW_PORT) : 4173, host: true },
  };
});
