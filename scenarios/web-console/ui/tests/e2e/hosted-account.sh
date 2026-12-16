#!/usr/bin/env bash
# Run the LPBS-owned journey with real browser surfaces at both TLS origins.
set -euo pipefail
cd "$(dirname "$0")/../../../.."
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT
for app in web-console landing-page-business-suite; do
  (cd "$app/ui" && node --input-type=module - "$fixture/$app" <<'JS'
import { build } from "vite";
import { resolve } from "node:path";
await build({
  configFile: false, publicDir: false, logLevel: "error",
  resolve: { alias: {
    "@vrooli/api-base/hosted-account": resolve("../../../packages/api-base/src/client/hosted-account.ts"),
  } },
  esbuild: { jsx: "automatic" },
  build: { outDir: process.argv[2], cssCodeSplit: false, rollupOptions: {
    input: "tests/e2e/hosted-account.tsx",
    output: { entryFileNames: "app.js", chunkFileNames: "[name]-[hash].js", assetFileNames: "[name][extname]" }
  }}
});
JS
  )
done
cd landing-page-business-suite/api
HOSTED_BROWSER_FIXTURE="$fixture" HOSTED_INTEROP=1 go test -count=1 . -run '^TestHostedWebConsoleInterop$'
