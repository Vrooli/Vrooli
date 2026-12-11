import react from "@vitejs/plugin-react";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { fileViewer } from "@vrooli/file-viewer/vite";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import launchShellPlugin from "./scripts/vite-plugin-launch-shell.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen(), fileViewer(), launchShellPlugin()], ({ mode }) => ({
  optimizeDeps: { exclude: ["@vrooli/file-viewer"] },
  resolve: { dedupe: ["@bufbuild/protobuf"], alias: { "@vrooli/proto-types": fileURLToPath(new URL("../../../packages/proto/gen/typescript", import.meta.url)), ...(mode === "test" ? { "@vrooli/audio-capture-browser": path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../packages/audio-capture-browser/src/index.ts") } : {}) } },
  test: { pool: "forks", poolOptions: { forks: { minForks: 1, maxForks: 2 } }, server: { deps: { inline: [/@vrooli\/(audio-capture-browser|react-component-library|file-viewer)/] } } },
  coverageExclude: ["src/types/**", "src/audio-integration/hooks/voice/wakeword/**", "src/audio-integration/hooks/voice/{activity,autoStopDecision,commandParser,commands,index,streamHealth}.ts", "src/audio-integration/hooks/tts/index.ts", "src/audio-integration/hooks/useServerVadStateStore.ts", "src/audio-integration/components/Button.tsx"],
}));
