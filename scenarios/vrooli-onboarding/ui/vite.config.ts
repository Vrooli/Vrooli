import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";
import react from "@vitejs/plugin-react";
import { offlineShell } from "./scripts/offline";

export default scenarioViteConfig([react(), offlineShell()], {
  build: {
    rollupOptions: {
      output: {
        // Reuse stable runtime code across UI releases. Keep the optional
        // renderer behind its dynamic import, including its React adapter.
        manualChunks(id: string) {
          if (id.includes("/node_modules/@vrooli/house-world/")) return;
          if (/\/node_modules\/(@bufbuild|@connectrpc|@vrooli\/proto-types)\//.test(id)) return "contracts";
          if (id.includes("/node_modules/")) return "runtime";
        },
      },
    },
  },
  // Whole screens with 500 apps, on a computer that is often busy with other work.
  test: { testTimeout: 30_000, coverage: { reporter: ["json-summary", "json", "text"] } },
});
