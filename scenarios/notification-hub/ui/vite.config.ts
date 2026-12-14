import react from "@vitejs/plugin-react";
import { fileViewer } from "@vrooli/file-viewer/vite";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen(), fileViewer()], {
  sourceLibrary: false, optimizeDeps: { exclude: ["@vrooli/file-viewer"] },
  resolve: { alias: { "@vrooli/proto-types": fileURLToPath(new URL("../../../packages/proto/gen/typescript", import.meta.url)), "@bufbuild/protobuf": fileURLToPath(new URL("./node_modules/@bufbuild/protobuf/dist/esm", import.meta.url)) } },
  test: { environmentMatchGlobs: [["src/**/*.{ts,tsx}", "./src/test-environment.ts"]], server: { deps: { inline: [/@vrooli\/(file-viewer|react-component-library)/] } } },
  coverageExclude: ["src/consts/strings.typecheck.ts"],
});
