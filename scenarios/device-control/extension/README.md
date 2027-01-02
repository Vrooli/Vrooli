# Device Control for Chrome

Use the extension to share a selected Chrome tab with a Web Console conversation, let an agent open a separate tab, or record steps locally for Device Control. A single extension instance supports one active share or one local recording.

## Install or update

The extension has one stable identity: Chrome extension ID
`offokopcpedbcbhcpgfclbhgnibkjeem`. Do not change the manifest `key` or load a
different copy alongside it.

### Normal installation

1. For direct control, open **Devices → Connect → Google Chrome** in local Device Control. For agent assistance, open **Browser & devices** in the Web Console conversation and choose **Google Chrome** in **Available**, then **Connect an existing tab** or **Start a new controlled tab**.
2. If the extension is missing, choose **Add Vrooli to Chrome**. Device Control or Web Console opens the Chrome Web Store listing in the default browser. Choose **Add to Chrome** once and return to Vrooli; the page detects the installed extension and continues automatically.
3. When a Chrome Web Store listing is not configured for this installation, Vrooli falls back to the advanced development installation below.

Chrome keeps a Store-installed extension updated automatically. When a test
profile or self-hosted installation needs an update, Vrooli offers the
configured Store update action or managed policy update instead of asking for
routine `chrome://extensions` visits.

### Managed or offline installation

Administrators can force-install the same extension with Chromium
`ExtensionSettings` policy. Generate the policy from the release pipeline:

```sh
scenario-to-extension extension policy BUILD_ID --expected-digest SHA256 \
  --browser chrome --output chrome-policy.json
```

The release record binds the extension ID, artifact digest, version, channel,
protocol versions, capabilities and optional Store URLs:

```sh
scenario-to-extension extension release BUILD_ID --expected-digest SHA256
```

Managed Chrome and Edge deployments can use the Store update endpoint or an
internal signed CRX update feed. Policy installation and updates do not use
Developer mode.

### Advanced development installation

Use this only for a source checkout, a local extension change, or an offline
development loop.

1. Choose **Save extension folder** (or download the ZIP and extract it).
2. In another tab, open `chrome://extensions`, enable **Developer mode** and choose **Load unpacked**. Select the folder containing `manifest.json`. Pin **Vrooli Device Control**.
3. Return to the app. Check the offered version and extension ID
   `offokopcpedbcbhcpgfclbhgnibkjeem`.

Chrome’s debugger permission enables input and screenshots on a shared tab. Installing the extension gives the agent no tab. You choose the tab, and any access across sites requires another permission.

From a source checkout, **Use the local installation folder** shows `scenarios/device-control/extension`.

**Reload** reads Chrome's original folder. If that folder moved, use **Load unpacked** with the new folder. End any share and save local steps before reloading.

### Source contract

`vrooli-extension.json` declares the Vrooli channel, protocol versions,
capabilities and optional Store URLs without adding non-standard fields to the
browser manifest. The shared browser-extension package validates the manifest
key, derives the extension ID and produces the digest-bound release manifest
and policy documents. Release tooling supplies Store URLs at publish time; do
not hardcode them into extension runtime behavior.

## Control your own tab in Studio

Click **Choose a tab**. Within five minutes, open the extension on the intended page, check that the recipient is Device Control, and choose **Share this tab**. The local operator can view and control this tab for up to eight hours. **Release control** leaves viewing active. **Stop sharing** ends access. Direct sharing grants no agent access. End that share before switching to an agent.

**Start a new controlled tab** in Device Control opens and pairs a background tab in the Vrooli tab group automatically after you turn on **Allow agents to open their own tabs** in the extension. No manual share click is needed after that opt-in.

## Share a tab with an agent

Agents can visit sites and test local apps in an isolated browser without
this extension. When your signed-in Chrome session is needed, Web Console
offers **Approve one tab** in the conversation. Approval prepares a
connection. You choose the tab in Chrome. Complete passwords, OAuth consent
and sensitive account decisions yourself.

Open a conversation in a local Web Console tab. On a regular HTTP or HTTPS page, open the extension, review the conversation and choose **Share this tab**. If several conversations are open, select the intended one. **Stop sharing** revokes the lease. Dismissing Chrome's debugger notice also ends control.

Treat the page and its URL as shared for the lifetime of the lease. An authorized viewer can see signed-in content. The extension checks common password, payment, file and private fields, including associated labels. It pauses on recognizable sign-in codes or tokens in the address until the page clears them. Pages can still show sensitive information elsewhere.

For a private step, open **View browser** in the conversation and choose **Take control**. Wait for confirmation before working in Chrome. The agent pauses and recognized private fields blank the preview. Complete passwords and consent on the original site in Chrome. Never paste secrets into chat or the remote keyboard. If you cannot confirm the pause or the page displays private information, choose **Stop sharing** first.

### Return to a shared tab

Reopen the same conversation after your phone sleeps. While the original share is valid, **View browser** restores the handoff. Choose **Release control** when the agent can continue.

Sharing ends after at most eight hours. The agent loses access and the preview closes. If the same run and Chrome tab are still open, finish any sign-in or consent in Chrome. Then choose **Share tab again** in the conversation. This gives the agent a fresh share on the original site. Chrome checks the current page before connecting. Even if the old share could follow links across sites, the new one stays on this site.

Keep the conversation open on the computer running Chrome. An online browser that received the original request through its registration can also receive a decision with the conversation closed. If you changed sites or restarted Chrome, select the tab again in the extension.

The reminder lasts up to 24 hours in the same Chrome session. Chrome keeps the tab number, an opaque route to the conversation and a site comparison value. It keeps no page URL, contents, form input or control lease for this feature. **Forget tab** in the conversation or **Forget last tab** in Chrome removes the reminder without closing the tab. Closing the tab or choosing **Stop sharing** ends this path. Sharing again then requires a fresh selection in Chrome.

Under **Sharing settings**, choose whether switching tabs preserves a share. Keeping access across sites requires a separate site-access grant. The run's URL rules still apply. Navigation outside the permitted scope ends the share.

### Dedicated agent tabs

**Remember this browser** registers a local Web Console host. **Allow agents to open their own tabs** is a separate opt-in. It permits approved runs from that host to use signed-in sites in a new background tab in the **Vrooli** group. Group membership never authorizes a previously open tab. Disable this setting or forget the browser to end dedicated access.

Dedicated tabs allow interaction with ordinary sign-in fields, including passwords and one-time codes. The protections for a manually shared personal tab are stricter. Explicit private markers such as `data-private` and file inputs remain protected on dedicated tabs. A public page check in SEO Optimizer uses an isolated browser without either of these Chrome grants.

**Take over tab** revokes the agent lease before focusing the tab. A handoff to view-only mode disables further input. Dedicated agent tabs are reused by later runs in the same browser, and untouched idle tabs are kept for up to 24 hours with at most four retained. **Close unused agent tabs when a run ends** closes them at the end of each run instead. Either way, cleanup applies only to a tab this extension created as a dedicated background agent tab that stayed in its original group and was never focused, pinned or handed off. Once a person focuses, pins or takes over a tab it leaves agent bookkeeping and stays open. Manually shared tabs remain open. The owner can close a listed tab from Web Console’s existing-tab picker or close a dedicated agent tab from Device Control’s device list; these explicit closes do not depend on the run-end preference.

## Find controls on the shared page

Extension 1.1 and later can identify visible buttons, links and text fields
in the top-level document. A live view grant is required. Agents can call
`GET /api/v1/browser/sessions/{sessionID}/accessibility-tree` or use the
`locate` task. Each unambiguous enabled control gets a short-lived reference.
Disabled buttons can show a confirmation label and have no action reference. For
example, `{"operation":"click","ref":"e123"}` uses the current observation.
Use the actual reference from the response. The same `/task` endpoint accepts
`focus`, `hover`, `fill` and `type` with a reference. Fill replaces the value.
Type inserts at the caret. Both require a live control grant.

References stay on the approved tab and expire after a minute. Inspect
again after navigation, reload, another inspection or changes to a control.
The list carries labels and the page origin. It excludes input values,
password fields, embedded pages and page markup. Private content pauses
inspection. Keep passwords, OAuth approvals and account decisions in your hands.

## Record locally

Choose **Record this page**, perform the steps and choose **Stop recording**. Open **Device Control → Library → New** on this computer and reopen the extension there. Verify the destination address, then choose **Send steps**. Only the open editor receives the draft. For a file transfer, choose **Save a copy as JSON** and open **Library → Import recording**. Supply a starting URL, replace text placeholders and review targets and effects before running. The recording identifies controls by element type and sibling position. A changed sibling count invalidates that match. Position-based selectors can change as the page changes.

- Captures trusted clicks, a small set of named navigation keys, scrolls and text placeholders. The recording excludes URLs, screenshots, DOM text, field names, typed values and printable keys.
- The recorder is limited to the current top-level document. Finish sign-in before recording. A sign-in code or token in the address prevents recording. Sensitive fields, navigation or a tab switch stop recording. A recording ends after five minutes or 250 events.
- Chrome session storage holds the draft for up to 15 minutes after stopping. **Discard** removes it immediately. A downloaded file stays where you saved it. No recording is sent to the workspace automatically.

## Follow live console and network events

Extension 1.9 and later can follow a consented selected tab's console and
network events through the same lease-scoped debugger attachment used for
preview and trusted input. The broker authorizes one `observe` admission and
rechecks the live lease, view permission, URL scope, private-content guard and
selected-tab consent before and during the stream. Only bounded projected
console, exception, browser-log, request, response and load-failure events
cross the bridge; no raw CDP endpoint or arbitrary debugger command is exposed.
Navigation to a credential address or private content, debugger detach, preview
teardown, human takeover or revocation ends the stream with an explicit failure
or `gap` event. Use `device-control browser events --session <id> --modality
console --modality network` against the broker SSE route.

## Control and permissions

The extension connects to a loopback Web Console. It exchanges a one-time request at `/api/v1/browser/bridge/pair`, opens only the matching `/api/v1/browser/bridge/socket` and proves the approved tab and document. It retains the active lease in worker memory. A brief disconnect can reconnect that same lease until its expiry. No input command is replayed after an uncertain result.

Chrome's debugger permission enables native mouse, wheel, key and text input plus targeted screenshots. Input comes from a fixed list of operations. The agent cannot send arbitrary JavaScript or debugger commands. The extension checks document identity and viewport on both sides of a preview. It never captures whichever tab happens to be visible. Web Console draws the agent pointer over its own preview. Chrome adds no cursor to the website. A viewer can see clicks, focus changes and a typing cue. The cue contains no text, key names or character counts. Turn off **Show agent actions in Web Console** in the extension to hide these cues.

The optional tab group and HTTP/HTTPS site permissions enable dedicated tabs and explicit cross-site sharing. Optional extension management access can report only the inventory allowed by an explicit run policy. No cookie permission is requested. Forgetting a registered browser removes its local host registration. Chrome manages site permissions separately.

## Local verification

Run these checks from the extension directory. The Chromium check uses a disposable profile, an isolated loopback fixture, and a synthetic grant. Set `CHROMIUM_BIN` to an executable that supports loading unpacked extensions.

```sh
node --test ../extension-client/tests/selected-tab-bridge.test.cjs
CHROMIUM_BIN=/path/to/chromium node --test ../extension-client/tests/selected-tab-chromium.test.cjs
```

Web Console also checks the extension's identity, worker script graph, and safe folder installation in `ui/src/features/desktop/chromeBridgeFiles.test.ts`.
