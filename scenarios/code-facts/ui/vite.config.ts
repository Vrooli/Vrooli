import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], { resolve: { alias: {
  "@vrooli/generated-proto": fileURLToPath(new URL("../../../packages/proto/gen/typescript", import.meta.url)),
  "@vrooli/proto-types": fileURLToPath(new URL("../../../packages/proto/gen/typescript", import.meta.url)),
  "@bufbuild/protobuf": fileURLToPath(new URL("./node_modules/@bufbuild/protobuf/dist/esm", import.meta.url)),
} } });
