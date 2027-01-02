import react from "@vitejs/plugin-react";
import stringsCodegen from "./scripts/vite-plugin-strings-codegen.mjs";
import { fileURLToPath } from "node:url";
import { scenarioViteConfig } from "../../../packages/react-component-library/tooling/scenario-vite-config.mjs";

export default scenarioViteConfig([react(), stringsCodegen()], { resolve: { alias: Object.fromEntries(["lucide-react", "clsx", "tailwind-merge"].map((name) => [name, fileURLToPath(new URL(`./node_modules/${name}`, import.meta.url))])) } });
