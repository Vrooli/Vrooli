import { fileURLToPath } from "node:url";
import { createRegistry } from "@vrooli/string-registry";

export { isSentinelKey } from "@vrooli/string-registry";
const registry = createRegistry(import.meta.url);
export const { SOURCE_PATH, TARGET_PATH, generateContents, writeIfChanged, isOutOfDate, plugin } = registry;

if (process.argv[1] === fileURLToPath(import.meta.url)) registry.run();
