# Test the vault journeys

Run these commands from `scenarios/secrets-manager`. Use invented logins in disposable storage. Leave the installed authorization mode, paired devices and personal vault untouched.

## Verify the contracts and UI

```sh
experience-manager spec list secrets-manager --check --json
workflow-health validate scenario secrets-manager --json
(cd ui && pnpm exec vitest run src/App.test.tsx src/features/find)
```

The first two commands validate source files. In Vitest, the browser workflow selector tests render each route twice. Locked screens must hide names, skip item and request reads, and keep the emergency control available. Unlocked screens must show the control for that destination. Neither branch may request a secret value.

When a route changes, update its [page](experience/pages/), [case](bas/cases/experience-spec/) and [selectors](ui/src/consts/selectors.manifest.json), then run `test-genie registry build` here. The registry is generated.

## Exercise the web journeys with disposable credentials

Run the full suite on Linux with Python Playwright, Chrome or Chromium, Xvfb, Poppler’s `pdftotext`, and installed UI and Device Control driver dependencies.

```sh
bash test/web-paths.sh
```

The script builds an isolated bundle and prints a temporary evidence directory. The directory contains `web-tests.txt`, `report.json`, and failure diagnostics that can contain invented values. The suite starts a fresh Device Control test driver and serves the bundle on loopback. Only the test driver accepts the self-signed certificates on the invented HTTPS sites. No scenario restart, installed browser profile, or existing vault is involved.

[The web runner](test/flow.py) uses a fresh browser context per journey on desktop and emulated phone. [Its Go fixture](api/web_paths_test.go) uses the real authorization and vault routes with invented data. Pairing, lost devices and onboarding use the isolated private service. Password and API key changes use invented providers with temporary SQLite databases. [The account fixture](api/web_signup_test.go) submits registration and fresh sign-in in separate protected Chromium sessions. A second protected journey verifies that Take over blocks fills until Give back. Refund tests consume a simulated receipt. The owner browser cannot reach outside the fixture and external notifications are disabled.

The reminder check sends a scoped notice to a local recorder and opens its fragment through a locked page with two jobs waiting. It checks that neither job was approved. First use runs an internal CTAP2 virtual authenticator at the localhost alias of the disposable server. It enrolls, unlocks, removes the passkey, checks session closure and exercises the passphrase fallback. With the protected driver enabled it also approves a two-place request using a separate browser assertion. The Go fixture checks a real sign-in against an isolated HTTPS form, one authenticated API read and a denial after the job ends. The print check renders a one-page PDF in memory and verifies the code extracted from that sheet. Physical delivery and printer checks remain separate.

A failed assertion fails the run. A `gap` records a narrower outcome than the full design. Set `PHERKAD_REQUIRE_PARITY=1` to fail on those too. Set `PHERKAD_PATHS="answer knock lockout"` to select journeys. Use `python3 test/flow.py --list` to list the IDs.

For an isolated UI run without Device Control, use the shorter command below. It reports gaps for actions that need the protected driver.

```sh
work=$(mktemp -d)
(cd ui && pnpm exec vite build --outDir "$work/dist") &&
(cd api && PHERKAD_FLOW_DIST="$work/dist" PHERKAD_FLOW_OUT="$work/results" \
  go test -count=1 -run '^TestWebPaths$' -v .)
cat "$work/results/report.json"
```

## Check the running UI

To replay all registered route assertions against the served JavaScript, install Python Playwright and Chrome or Chromium. Run the following command with the UI running.

```sh
python3 test/browser_routes.py
```

Each run uses a fresh browser context. The harness intercepts API calls with empty invented records, blocks writes, and checks the locked and unlocked views separately. In the unlocked view it also opens Find with `/` and closes it with Escape. This is a browser check of served assets. Workflow Health issues its own receipts.

Use a clean observer browser against a running test instance. The case checks the resolved Home route and a visible headline or lock control. It does not answer any requests. Wait for the returned run ID once.

```sh
workflow-health validate start-selected secrets-manager --case-paths bas/cases/experience-spec/home.json --json
workflow-health validate wait <run-id> --timeout 15m --json
```

For a full suite receipt use `test-genie execute secrets-manager workflow --wait --json`. Confirm that the report contains completed assertions. A catalog pass alone gives no evidence about the running UI.

## Verify permission changes and recovery

```sh
(cd api && go test -count=1 -run 'TestJobSignedAgentTwoPlacesProofUseAndExit|TestEveryoneOutWorksWhileLocked|TestLockedWorkspaceHidesNamedFeedsAndKeepsEmergencyControls' .)
bash test/storage-parity.sh
```

The first group exercises a signed agent asking for two places and the lock boundary. The storage script requires Docker with a local `postgres:16-alpine` image. It creates a disposable database, checks inventory, upgrade rollback, restart and recovery, and stops the container on exit. Missing or skipped tests fail the check.

## Observe a person using the product

Use a disposable vault. Ask someone new to review an invented two-place request on a phone. Time the decision and have them explain who received what access and for how long. Record whether they answered correctly within 20 seconds. Repeat a login lookup among 300 invented entries with Find and with the picture, switching the order between people. Record the times and mistakes.

Review VoiceOver or TalkBack focus, the keyboard path, Safari, physical iPhone and Android screens, and one hour of battery use separately. A narrow desktop viewport cannot establish those results.
