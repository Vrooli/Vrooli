import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], {
  envPrefix: ["VITE_", "AUDIO_TOOLS_"],
  test: { server: { fs: { allow: ["../../../packages"] }, deps: { inline: [/@vrooli\/(audio-capture-browser|react-component-library)/] } } },
});
