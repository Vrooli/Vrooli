import path from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react()], {server:{fs:{allow:[path.resolve(__dirname,"../../../packages")]}},optimizeDeps:{include:["@bufbuild/protobuf"]},build:{commonjsOptions:{include:[/node_modules/]},rollupOptions:{external:[],output:{manualChunks(id: string){if(id.includes("/node_modules/monaco-editor/")||id.includes("/node_modules/@monaco-editor/")){return"monaco-editor"}if(id.includes("/node_modules/react/")||id.includes("/node_modules/react-dom/")||id.includes("/node_modules/react-router/")||id.includes("/node_modules/react-router-dom/")){return"react-framework"}}}}},test:{include:["src/**/*.{test,spec}.{js,mjs,cjs,ts,mts,cts,jsx,tsx}"],coverage:{reporter:["json-summary","json","text"]}},sourceLibraryPosition:1});
