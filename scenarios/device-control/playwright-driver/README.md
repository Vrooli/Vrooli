# Device Control Playwright driver

Device Control owns this private browser process. To drive a browser, use
Studio or the [Device Control command line](../cli/browser/README.md). The
Go API launches the driver with an authenticated loopback channel, a
sandboxed browser and a clean child environment.

## Run targeted checks

From this directory, run the tests for the instruction boundary without
launching a browser.

```bash
node_modules/.bin/jest -c jest.config.js --runInBand --coverage=false --runTestsByPath \
  tests/unit/routes/session-run.test.ts tests/unit/outcome/outcome-builder.test.ts \
  tests/unit/handlers/registry.test.ts
```

To exercise a real browser, start at the repository root. The
[local runtime check](docs/local-capture.md) resolves the verified browser
and its sandbox helper. These commands require the workspace dependencies
and the local browser package. They do not start or modify a scenario.

```bash
runtime=$(GOWORK=off GOPROXY=off GOTOOLCHAIN=local go run -mod=readonly \
  ./scenarios/device-control/playwright-driver/scripts/capture-runtime)
export PATH="$(dirname "$(jq -er .node <<<"$runtime")"):$PATH"
export BROWSER_EXECUTABLE_PATH="$(jq -er .browser <<<"$runtime")"
export CHROME_DEVEL_SANDBOX="$(jq -r '.helper // ""' <<<"$runtime")"
cd scenarios/device-control/playwright-driver
node_modules/.bin/jest -c jest.journeys.config.js --runInBand \
  --globalSetup ./tests/journeys/fixture-setup.mjs --runTestsByPath \
  tests/journeys/J03.test.ts tests/journeys/J04.test.ts
cd ../api
DEVICE_CONTROL_TEST_DRIVER_ROOT="$PWD/../playwright-driver" \
  DEVICE_CONTROL_TEST_BROWSER_EXECUTABLE_PATH="$BROWSER_EXECUTABLE_PATH" \
  go test -mod=readonly -count=1 -v -run '^TestStepOutcomeAgainstIsolatedDriver$' \
  ./browser/automation/driver
```

J03 checks that the selected frame and tab receive the click. J04 exercises
redirects, SPA navigation, open shadow DOM, popups and service workers. The
Go test builds a private driver, checks ownership, requests a large image
and compares a retried receipt byte for byte. It also verifies observed
geometry, assertion failures, conditions and nested extracted values.

The fixture-only setup supports J01, J03, J04, J05, J13, J15, J19, J21,
J22, J23 and J25. The other cases launch a private Device Control API
test binary, its own driver, an isolated SQLite archive and the local
journey site. They require Go and the cached dependencies. Every session,
profile, project and credential belongs to that invocation. Closing the
runner releases the test owner and removes the temporary home.

From the driver directory, exercise capture, input review and replay with
the verified runtime above.

```bash
pnpm run test:journeys --runTestsByPath tests/journeys/J02.test.ts \
  tests/journeys/J02-tabs.test.ts tests/journeys/J30.test.ts
```

J02 records synthetic edits, confirms the owner redacts them and requests
a fresh value, then checks that playback causes exactly one additional
effect. The tab case checks the same selector across two pages. J30 keeps
two simultaneous recording journals separate. J07 and J18 cover cancellation,
J08 checks replay artifacts and J14 restores an encrypted synthetic profile.
The J numbers preserve the original journey references. Studio interactions
are covered under [Live](../ui/src/live/) and [Workbench](../ui/src/workbench/).

## Code and contracts

- [Private HTTP contract](docs/API.md) describes session ownership and binary instruction receipts.
- [Execution flow](docs/ARCHITECTURE.md) follows a request through the browser and back to Go.
- [Handler defaults](src/handlers/defaults.ts) define the browser instruction set.
- [Recording](src/recording/README.md) documents capture and timeline ownership.
- [Driver settings](CONFIG-TIERS.md) covers tuning and diagnostics.

## Other checks

### Journal load and frame feedback

Use one check at a time. The journal waits for both page effects and
durable recording entries after each batch of 25 clicks. Select the
10,000-click case explicitly when sustained load matters.

```bash
pnpm run test:qualification --runTestsByPath tests/qualification/journal.test.ts -t '25 distinct'
pnpm run test:qualification --runTestsByPath tests/qualification/journal.test.ts -t '10000 distinct'
pnpm run test:qualification --runTestsByPath tests/qualification/feedback.test.ts
pnpm run test:qualification --runTestsByPath tests/qualification/motion.test.ts
```

The feedback case checks 1,000 input receipts against affected paints and
matching pixels decoded from authenticated recording frames. The motion
case requires at least 9,000 distinct rendered frames in five minutes at
30 FPS. It then pauses the viewer twice to check recovery. Compare the
source animation count, packets received, coalesced packets and decoded
markers to locate missed frames. The bitmap timing covers native JPEG
decoding, painting and marker readback in a second Chromium. The decoder
round trip also includes the test harness. Studio rendering, the Go relay
and remote network latency need their own measurements. Both frame tests
accept the fixture-only setup shown above.

### Test selection and native prerequisites

- `pnpm run test:selection` lists file identities and checks that every
  Jest test belongs to exactly one command without running test bodies.
- `test`, `test:unit`, `test:watch` and `test:coverage` select mocked
  contracts under `tests/unit` and `tests/recording`. Use the Playwright
  provider spy and shared page, context and browser fixtures. The unit
  setup refuses real browser launch or attachment.
- `pnpm run test:integration` selects native Chromium, Electron and media
  contracts one worker at a time. Electron requires
  `VROOLI_ELECTRON_INTEGRATION_APP` and `DISPLAY`. For a single local
  check, append `--runTestsByPath tests/integration/session-admission-capacity.test.ts`.
- `pnpm run test:e2e:pipeline` selects the native pipeline, including
  its 10,000-action cases. `pnpm run test:recording` also runs native
  cases after its unit subset. For video, add `--recording` to
  `go run -mod=readonly ./scenarios/device-control/playwright-driver/scripts/capture-runtime`
  above and export `PLAYWRIGHT_BROWSERS_PATH="$(jq -er .registry <<<"$runtime")"`
  before running Jest. This selects the verified local encoder.

Native and qualification commands report the active case every 15 seconds.
Unit and native coverage use the same floors of 10% branches, 15% functions,
30% lines and 30% statements with separate reports in `coverage` and
`coverage/native`. Journeys and sustained browser checks report runtime
behavior independently. Allow time for setup and cleanup when selecting a case.

### Explicit host-audio qualification

`pnpm run test:audio-device` selects only
`tests/integration/audio-device-evidence.test.ts` through
`jest.audio-device.config.js`. It requires `VROOLI_DEVICE_EVIDENCE=1` and explicit
host-audio admission because it temporarily changes PipeWire/PulseAudio topology.
Missing opt-in fails before host device work. Ordinary unit and local native
commands exclude the device case even when the variable is inherited.

The host case preserves its three actual device assertions, optional retained WAV
playback and device cleanup. Its output belongs to `coverage/audio-device`, using
the same coverage floors as other native tests. Run it only with explicit
host device approval.

## License

MIT
