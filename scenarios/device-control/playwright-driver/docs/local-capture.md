# Collect a local UI inventory

Use these tools to compare a reviewed build or capture a feature in a known
state. The [inventory reader](../scripts/feature-inventory.mjs) can merge and
compare existing evidence without launching a browser.

## Prepare the browser

Browser capture uses Device Control's verified Linux x64 package. Start at
the repository root. With the current package already installed for your
user, the following offline check verifies its digest and prints the selected
Node, Playwright Core, Chrome and sandbox helper paths.

```sh
GOWORK=off GOPROXY=off GOTOOLCHAIN=local go run -mod=readonly ./scenarios/device-control/playwright-driver/scripts/capture-runtime
```

If the package is missing, use the [asset owner](../../verification/assets/stage/source.go)
with the workspace's locked UI and verification-browser dependencies.
The command below reads the two approved Chrome and Node archives from a
local directory. Keep the original filenames from the asset owner.

```sh
go run -mod=readonly ./scenarios/device-control/verification/assets/stage --provision --archives "$ARCHIVES"
```

Omitting `--archives` explicitly requests both pinned downloads. Capture
itself stays offline during tool resolution. The package lives below the
user cache in `vrooli/device-control/verification/<pin>`. Use a host with
native browser sandbox support. The launcher verifies the installed helper
where needed and creates an empty browser home for each command. It ignores
inherited Chrome paths and helper overrides.

## Rehearse before collecting evidence

Run this local proof from the driver directory. It creates two disposable
loopback listeners. Both capture tools must reject a missing package before
navigation and must prevent redirects, external requests and sockets from
reaching the second listener.

```sh
cd scenarios/device-control/playwright-driver
DEVICE_CONTROL_TEST_CAPTURE=1 node --test tests/integration/managed-capture.test.mjs
```

## Capture one approved Web Console route

Stay in the driver directory. Set `URL` to the reviewed local route without
credentials, query or fragment. Use the identity of the served build for
`BUILD` and its source revision for `REVISION`. Create a new private
directory for each comparison.

```sh
out=$(mktemp -d)
printf '%s\n' '{"states":[{"id":"overview","actions":[]}]}' > "$out/states.json"
node scripts/served-surface-capture.mjs "$URL" "$out/surface" \
  --scenario web-console --build "$BUILD" --revision "$REVISION" \
  --synthetic-profile web-console --viewport 390x844 --manifest "$out/states.json"
node scripts/feature-inventory.mjs crawl "$URL" "$out/inventory" \
  --scenario web-console --build "$BUILD" --revision "$REVISION" \
  --synthetic-profile web-console --viewport 390x844 --max-routes 1
```

The [synthetic profile](../scripts/synthetic-network.mjs) supplies fictional
API responses. Only the selected document and permitted same-origin assets
are requested from the serving application. Each hop is checked and redirects
are blocked. An inventory crawl without a synthetic profile can contact live
services. Keep the profile enabled for this rehearsal.

Inspect `surface/capture.json`, `inventory/inventory.json`, screenshots and
the recorded request outcomes. Keep these files private. A synthetic
inventory supports [feature preservation](../../../ui-health/docs/concepts/FEATURE-PRESERVATION.md).
It does not establish the health of an authenticated account or backend.
