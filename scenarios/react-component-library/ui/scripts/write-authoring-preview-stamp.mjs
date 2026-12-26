import fs from "node:fs";
import path from "node:path";

const output = process.argv[2];
if (!output) throw new Error("authoring preview build output path is required");

fs.mkdirSync(path.dirname(output), { recursive: true });
fs.writeFileSync(output, `${JSON.stringify({ kind: "rcl-authoring-preview-runner", mode: "vite-dev" })}\n`);
