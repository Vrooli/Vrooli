import { realpathSync } from "node:fs";
import { searchForWorkspaceRoot } from "vite";
import react from "@vitejs/plugin-react";
import { authoredRoot } from "../../../packages/react-component-library/tooling/catalog-source.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => ({
  profileAliases: false,
  server: { fs: { allow: [searchForWorkspaceRoot(process.cwd()), realpathSync(authoredRoot)] } },
  resolve: mode === "profile" ? { alias: [{ find: "react-dom/client", replacement: "react-dom/profiling" }, { find: /^react-dom$/, replacement: "react-dom/profiling" }] } : undefined,
  build: { rollupOptions: { output: { manualChunks(id) { if (["world-atlas", "topojson", "d3-geo"].some((name) => id.includes(`node_modules/${name}`))) return "geo-runtime"; if (["react", "react-dom", "react-router"].some((name) => id.includes(`node_modules/${name}`))) return "react-runtime"; } } } },
  test: { include: ["src/**/*.test.{ts,tsx}", "src/**/*.spec.{ts,tsx}"], coverage: { reporter: ["json-summary", "json", "text"] } },
  coverageExclude: ["src/App.tsx", "src/test/**", "src/consts/**", "src/scenes/**", "src/components/AmbientCanvas.tsx", "src/components/AmbientShell.tsx", "src/components/BoardController.tsx", "src/pages/**", "src/lib/api.ts"],
}));
