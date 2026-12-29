import react from "@vitejs/plugin-react";
import path from "path";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => ({
  profileAliases: false, profileKeepNames: false, esbuild: { keepNames: false },
  resolve: { alias: [{ find: "@", replacement: path.resolve(__dirname, "./src") }, ...(mode === "profile" ? [{ find: "react-dom/client", replacement: "react-dom/profiling" }] : [])] },
  server: { port: 3000, open: false, host: true },
  build: {
    outDir: "dist",
    minify: mode === "profile" ? false : "esbuild",
    sourcemap: mode === "profile",
    rollupOptions: {
      output: {
        // Group shared icons and merge tiny shared chunks so a route does not
        // pay for dozens of sub-kilobyte module requests.
        experimentalMinChunkSize: 20000,
        manualChunks(id) {
          if (/[\\/]lucide-react[\\/]/.test(id)) return "icons"
        },
      },
    },
  },
  define: { "process.env": {} },
}));
