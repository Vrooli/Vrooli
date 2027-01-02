import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

const rootDir = dirname(fileURLToPath(import.meta.url));
const runtimeAliases = ["clsx", "tailwind-merge", "lucide-react"].map((name) => ({ find: name, replacement: resolve(rootDir, "node_modules", name) }));
export default scenarioViteConfig([react(), stringsCodegen()], { sourceLibrary: { devOnly: false }, sourceLibraryPosition: 2, resolve: { dedupe: ["react", "react-dom", "react-router-dom", "@tanstack/react-query", "react-i18next", "i18next", "@testing-library/react"], alias: runtimeAliases }, test: { server: { deps: { inline: [/@vrooli\/api-base/] } } } });
