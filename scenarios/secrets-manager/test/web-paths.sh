#!/usr/bin/env bash
# Real vault handlers, local signup forms and a private Device Control fixture.
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
work=$(mktemp -d)
out=${PHERKAD_FLOW_OUT:-$work/results}
mkdir -p -- "$out"
export PHERKAD_FLOW_OUT
PHERKAD_FLOW_OUT=$(cd -- "$out" && pwd)
printf 'Web journey evidence in %s\n' "$PHERKAD_FLOW_OUT"
export PHERKAD_FLOW_DIST="$work/dist"
(cd "$root/ui" && pnpm exec vite build --outDir "$PHERKAD_FLOW_DIST")
cd "$root/../device-control/playwright-driver"
chrome=${BROWSER_EXECUTABLE_PATH:-$(command -v google-chrome || command -v chromium)}
# Only the isolated headless driver visits the self-signed httptest origins.
# The owner UI uses a separate browser with its normal TLS checks.
xvfb-run -a env BROWSER_EXECUTABLE_PATH="$chrome" IGNORE_HTTPS_ERRORS=true \
    node_modules/.bin/jest --coverage=false --config jest.integration.config.js \
    --runInBand --runTestsByPath tests/integration/protected-session-transport.test.ts \
    -t 'runs disposable vault web journeys against real Chromium'
cat "$PHERKAD_FLOW_OUT/web-tests.txt"
