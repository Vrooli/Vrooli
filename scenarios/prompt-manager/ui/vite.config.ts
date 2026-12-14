import react from "@vitejs/plugin-react";
import path from "path";
import { collectWorldBuildProvenance } from "./scripts/world-build-provenance";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const worldBuildProvenance = collectWorldBuildProvenance(__dirname);
export default scenarioViteConfig([react()], ({ mode }) => ({
  profileAliases: false, profileKeepNames: false, esbuild: { keepNames: false },
  resolve: { alias: [{ find: "@", replacement: path.resolve(__dirname, "./src") }, ...(mode === "profile" ? [{ find: "react-dom/client", replacement: "react-dom/profiling" }] : [])] },
  server: { port: 3000, open: false, host: true },
  build: { outDir: "dist", minify: mode === "profile" ? false : "esbuild", sourcemap: mode === "profile", rollupOptions: { output: { manualChunks: { vendor: ["react", "react-dom"], three: ["three", "@react-three/fiber", "@react-three/drei"], ui: ["@radix-ui/react-dialog", "@radix-ui/react-dropdown-menu", "@radix-ui/react-select"], motion: ["framer-motion"], editor: ["@monaco-editor/react"], mermaid: ["mermaid"] } } } },
  define: { __WORLD_BUILD_PROVENANCE__: JSON.stringify(worldBuildProvenance), "process.env": {} },
}));
