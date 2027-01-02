# web-console browser E2E probes

These browser probes run separately from Vitest. Only the standard-backend Claude probe requires a
live Web Console and a Claude login.

## Verify delivery before reporting a UI update

Identify screenshots as mockups, synthetic fixtures with released imports, or
synthetic fixtures with draft aliases. Both fixture variants run outside the
served app. Include untracked adapters and draft directories in the handoff.
After publication, adopt the public exports and rebuild. Before moving to the
next surface, run this from the repository root with the active UI base URL.

```sh
node scenarios/web-console/ui/tests/e2e/verify-drawer-release.mjs http://127.0.0.1:21233/
```

The check follows the served Vite entry into Workspace and both lazy drawer
chunks. It compares JavaScript with local dist and checks for grouped rows,
the shared reader and navigation. Missing markers block a delivery claim.
Presence alone cannot prove appearance or a particular runtime state. Verify
behavior separately with the released-import fixture. Keep live sessions private.

## Offline experience regression

Run from the repository root with the Web Console and Notification Hub UI
dependencies, the UX feature audit tools, Python Playwright and Chromium installed.

```sh
python3 scenarios/web-console/ui/tests/e2e/stream-recovery.py --experience
```

The default suite runs three journeys in sequence. Use `--experience archive`
for a 500-session archive, Interrupted, filters, Back navigation and a saved
conversation. Use `--experience packet` for Attention and Notification Hub's
cross-origin decision document, including the UI Health layout and focus
probes. The 154-decision queue also checks usable list height and verifies
that Enter followed by View all restores the same row, focus and vertical
position in portrait and landscape. At 390 and 1200 pixels the browser also
opens a missing decision, returns to Attention and follows two links in quick
succession. It retries a temporary failure and verifies the older response
cannot displace the newer draft. It resizes across the CollectionPage boundary
at 895 and 896 pixels with the note still open. The queue toolbar, Back action
and inspector must agree on the layout and preserve the note. All responses
come from fixtures.
Omit `--experience` for message recovery alone. The separate `--native`
mode is never part of these checks.

Use `--paired` to compare the published and draft components in one run.
For example, to check a shared change in Attention, run

```sh
python3 scenarios/web-console/ui/tests/e2e/stream-recovery.py --experience packet --paired --screenshots artifacts/console-review
```

The paired run builds one Web Console host and two Hub variants. Archive and Messages always use installed imports and run once. Output filenames identify synthetic fixtures and their source. The draft Hub resolves Button
and its label measurement hook from the same RCL source. After Button 2.2.18
ships, import `useButtonLabelFit` from Button/2 in PacketPage, remove
`buttonLabelCompatibility.ts` and retire both packet aliases. Verify English,
Arabic and Japanese transitions from Review to Send and back on resize.
The full choice drawer must preserve the selected answer.
Failure in either variant fails the command. Omit `packet` for all three journeys.
Set `WC_DRAWER_DRAFT=1` without `--paired` for just the draft variant. Use
`CHROME_BIN` to choose a local Chromium executable. Each run builds into
private temporary directories. Add `--screenshots artifacts/console-review`
to retain synthetic Archive and Attention screenshots for visual review.
Choose separate output directories for concurrent runs of the same variant.

The fixtures use loopback or intercepted browser requests. They do not
start Device Control, visit live sessions, or authorize publication. These checks cover
selected interactions and geometry. Review screenshots for visual quality.

## Silent conversation stream recovery

From the UI directory with dependencies installed, run
`python3 tests/e2e/stream-recovery.py` with Python Playwright and Chromium.
At 390 pixels
it also switches a mounted toolbar between English, Japanese and Arabic using
Web Console's locale setter. The compact hint and accessible name must update
while a focused query survives the switch.
The same build checks the ArchiveDrawer reader import and read-only contract
used by the design preview. The browser opens a saved session in the real
drawer, checks both messages in order and verifies mobile Back restores row focus.
Set `CHROME_BIN` to select a local Chromium executable.

The probe builds the production Messages pane, styles, React subscription,
conversation store and Connect client in a temporary directory. An isolated loopback server supplies
synthetic messages and account data. No running scenario, login or agent is
required. Chromium advances its clock through 46 seconds of silence while
the original connection stays open. Every retry must request cursor 71.
At 390 and 1200 pixels the server also withholds headers on the first retry.
The socket must remain open at 60 seconds and close by 91 seconds, with
exactly one further retry. The first history response is empty, so the original
stream must deliver reply 1. History supplies reply 2, replay supplies
reply 3, and reply 4 arrives live after the transcript has caught up.
At 320, 390, 820, 895, 896 and 1200 pixels the rendered timeline must show all four
replies in order, once each, with their text in the viewport. Unexpected
HTTP errors and uncaught browser exceptions fail the probe.

## Archive navigation timing

From the UI directory with Go, UI dependencies, Python Playwright and Chromium installed, run

```bash
python3 tests/e2e/stream-recovery.py --archive-performance
```

The temporary SQLite database holds 1,000 interrupted sessions with 200 saved
replies each. A temporary home holds 500 Codex transcripts at their recorded
paths and 500 renamed transcripts that require discovery by thread ID.
The test checks both totals across all six loads.
Chromium opens the real ArchiveDrawer and MessagesPane through
local Connect handlers three times per width (390 and 1200 pixels).
Each sample and the median report milliseconds from opening to a selectable
first row, the ListArchived request within that interval, and the additional
time to the latest reply after selection. The browser checks hit testing across
two frames. Wide layouts can load the selected conversation automatically.

These are diagnostic timings. They exclude bundle startup, database setup,
other providers and native agent restart. Use the native test below
to check resumed message delivery.

## Native conversation recovery in Chromium

On Linux run these commands from the UI directory. The first prints the resolved paths without launching any agent. The second runs the suite using Go, the UI dependencies, Python Playwright and Chromium.

```bash
python3 tests/e2e/stream-recovery.py --check-native
python3 tests/e2e/stream-recovery.py --native
```

The runner searches absolute PATH entries, skips Vrooli launcher shims and checks every required executable before building the UI. To pin an agent, set its absolute path using the [session recovery guide](../../../docs/guides/SESSION_RECOVERY.md#verify-message-delivery-after-recovery). Invalid overrides fail immediately. Other browser journeys only resolve Chromium. If Playwright’s expected binary is absent, the runner checks the same cache for a Linux headless shell, newest first. Set `CHROME_BIN` to pin the browser.

The suite uses temporary homes, isolated Web Console test servers and
loopback model responses. The local endpoints check the model requested
by each CLI. Claude, Grok and OpenCode exercise explicit model selection
during recovery. Managed Codex uses its configured model across both
boots. These checks do not establish live provider access or billing.

The suite builds the Messages pane once. Chromium
opens each recovered session before the next turn. The test checks every
message ID and text in order, records the prompt and reply arriving over
EventSource, then reloads the pane and checks history again through the
Connect handler. The newest message must be in view. Both the live reader
and the reloaded reader must report active capture. For managed Codex the
test installs the production owner registrar and checks the current thread
and owner on each boot. After the second resumed turn it closes the native
owner with Chromium still connected. The reader must show the disconnect
without a refresh, preserve all messages in order and avoid duplicate replies. Missing providers
or fewer than eight verified turns fail the run.

The eight turns cover Claude and Grok once each, managed Codex across
two boots, and OpenCode twice each in scripted and interactive modes.
For each of the six Claude, Grok and OpenCode launches, the test also
retries the Connect request under its original key after reopening the
receipt database. A fresh handler has no access to the original process
manager or cache. Its response must identify the same replacement, and
the browser uses that returned ID for the follow-up. Managed Codex
resumes the same native thread through its own restart path.

The UI runs at 390 pixels. Account access, snippets and handoff rules use
fixtures. The suite excludes the deployed proxy and remote inference.
The separate silent-stream probe above tests the reconnect watchdog.

## `claude-standard-backend.mjs`

Regression probe for the "Claude Code hangs in the standard backend" bug
(xterm.js v6 `requestMode` crash on `\x1b[?2026$p`).

Walks the full UI path:

1. Opens the web-console UI in headless Chromium or Firefox.
2. Clicks `toolbar-new` to open the launcher.
3. Expands "Session Options" and forces `backend=standard` via
   `launcher-backend-select` (crucial — the launcher silently falls back to
   the user's default backend, which is usually `persistent`; a test that
   doesn't force this ends up testing a backend that was never broken).
4. Clicks `launcher-shortcut-claude-code`.
5. Verifies via the REST API that the newly created session is
   `backend=standard` — fails loudly with exit code 2 if not, instead of
   silently testing the wrong path.
6. Polls the xterm DOM for up to 15 s for `Claude Code v` + `❯` + the
   "bypass permissions on" footer, which only appear once the interactive
   UI has actually rendered.
7. Deletes the session it created.
8. Artifacts (screenshot, xterm buffer, WS frame preview, console logs)
   land in `/tmp/wc-probe-<browser>/` so regressions can be diagnosed
   post-mortem.

### Running

```bash
# One-time setup in a scratch dir (outside the repo because web-console
# doesn't ship its own playwright dep):
mkdir -p /tmp/wc-e2e && cd /tmp/wc-e2e
npm init -y >/dev/null && npm install playwright --no-save --silent
npx playwright install chromium firefox

# Then, any time you want to repro / verify a fix:
cp <repo>/scenarios/web-console/ui/tests/e2e/claude-standard-backend.mjs .
node claude-standard-backend.mjs --browser chromium
node claude-standard-backend.mjs --browser firefox
```

### Environment

| Variable           | Default                 | Purpose                           |
|--------------------|-------------------------|-----------------------------------|
| `WC_UI_URL`        | `http://localhost:21233` | web-console UI origin             |
| `WC_API_URL`       | `http://localhost:16382` | web-console API origin            |
| `CHROME_EXECUTABLE`| `/usr/bin/google-chrome` | override Chromium binary path     |

### Exit codes

| Code | Meaning                                                          |
|------|------------------------------------------------------------------|
| 0    | Pass — Claude banner + prompt + footer all rendered              |
| 1    | Fail — hang reproduced, artifacts in `/tmp/wc-probe-<browser>/`  |
| 2    | Test infra failure (Claude not logged in, UI structure changed,  |
|      | session was created with wrong backend, etc.)                    |

### Known limitation

No WebKit probe — Playwright WebKit needs `sudo apt install` deps that
aren't present on this dev machine. Chromium + Firefox pass is a strong
proxy because the root cause was an xterm.js-level parser crash (engine-
agnostic), not a Safari-specific WS or DOM quirk.

## Check Home Screen installation

Run `python3 scenarios/web-console/ui/tests/e2e/verify-phone-launch.py 21233 21240` with the current Web Console and Tunnel Manager UI ports. Supply `--chromium /path/to/chromium` if using an existing browser installation. The probe requires Python Playwright. It blocks app scripts, service workers and session requests. It checks the served metadata and Chromium installation results. Verify the actual iOS Home Screen icon separately after sign-in.
