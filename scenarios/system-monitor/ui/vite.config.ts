// INTEROP-CRITICAL: scenarioViteConfig owns the proxy base path and iframe routing.
import react from "@vitejs/plugin-react";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], ({ mode }) => ({
  sourceLibraryPosition: 1,
  test: {
    include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
    exclude: ["**/node_modules/**", "**/dist/**", "**/coverage/**"],
    passWithNoTests: true,
    clearMocks: true,
    restoreMocks: true,
    // Leave room for the monitored host.
    maxWorkers: 4,
    // The panels import styles and TypeScript contracts, which Node can't load by itself.
    server: { deps: { inline: [/@vrooli\/compute-ui/] } },
  },
  build: { outDir: "dist", assetsDir: "assets", sourcemap: mode === "profile", rollupOptions: { output: { manualChunks: { "react-vendor": ["react", "react-dom", "react-dom/client", "react-router-dom"], icons: ["lucide-react"] } } } },
}));
