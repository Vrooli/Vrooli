import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const protobufRoot = fileURLToPath(new URL("./node_modules/@bufbuild/protobuf", import.meta.url));
export default scenarioViteConfig([react(), stringsCodegen()], {
  resolve: { alias: [
    { find: /^@bufbuild\/protobuf\/codegenv2$/, replacement: `${protobufRoot}/dist/esm/codegenv2/index.js` },
    { find: /^@bufbuild\/protobuf\/wkt$/, replacement: `${protobufRoot}/dist/esm/wkt/index.js` },
    { find: /^@bufbuild\/protobuf$/, replacement: `${protobufRoot}/dist/esm/index.js` },
  ] },
  test: { include: ["src/**/*.{test,spec}.{ts,tsx}"] },
});
