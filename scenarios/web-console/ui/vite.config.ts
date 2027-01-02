import react from "@vitejs/plugin-react";
import { resolveWorkspaceProtos } from "./scripts/proto-resolve.mjs";
import { fileURLToPath } from "node:url";
import { fileViewer } from "@vrooli/file-viewer/vite";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import launchShellPlugin from "./scripts/vite-plugin-launch-shell";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen(), fileViewer(), launchShellPlugin()], () => ({
  // noVNC checks WebCodecs with top-level await in the lazy Mac viewer.
  esbuild: { supported: { "top-level-await": true } },
  optimizeDeps: { exclude: ["@vrooli/file-viewer", "@novnc/novnc"] },
  resolve: resolveWorkspaceProtos({
    dedupe: ["react", "lucide-react"],
    // Keep capture and recovery on the same workspace implementation in every build.
    alias: {
      "@vrooli/audio-capture-browser": fileURLToPath(new URL("../../../packages/audio-capture-browser/src/index.ts", import.meta.url)),
    },
  }),
  test: { pool: "forks", poolOptions: { forks: { minForks: 1, maxForks: 2 } }, server: { deps: { inline: [/@vrooli\/(audio-capture-browser|react-component-library|file-viewer)/] } } },
  coverageExclude: ["src/types/**", "src/audio-integration/hooks/voice/wakeword/**", "src/audio-integration/hooks/voice/{activity,autoStopDecision,commandParser,commands,index,streamHealth}.ts", "src/audio-integration/hooks/tts/index.ts", "src/audio-integration/hooks/useServerVadStateStore.ts", "src/audio-integration/components/Button.tsx"],
}));
