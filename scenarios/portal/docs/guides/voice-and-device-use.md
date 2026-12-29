# Voice and device use in Portal

## Open Web Console and dictate

In a Portal desktop build with the presentation extension, press Control+Shift+Space on Linux or Windows, or Command+Shift+Space on macOS. The registered accelerator appears in the companion toolbar. You can also select **Voice input** in the chat composer. Allow microphone access when prompted.

Use separate English phrases. Wait for the microphone to show it is listening before each phrase.

1. Say “Open Web Console.” The app may be labeled Aquila. Portal matches the name on screen in the app library first, then the app’s id. The viewer uses the scenario’s resolved browser origin. A sleeping app wakes, with no sign-in beyond what showing Portal takes. An app that is put away or not on this computer is never added by speaking: the Apps page says where to do that.
2. Say “Focus message input.” Web Console needs an active Messages-capable session and an empty draft. An ordinary shell pane cannot accept this command.
3. Dictate the message. Review the visible draft. “Literal send message” inserts those words.
4. Say “Send message” on its own to submit the draft and press Enter. A successful send keeps the editor selected. If the outcome is uncertain, check the draft, pending inputs and conversation before trying again.
5. Say “Stop listening” to stop the microphone or “Return to Portal” to release the editor.

Some browsers block keyboard focus inside the embedded app after the initial microphone tap. In that case Web Console outlines the empty editor for speech only. Tapping or pressing a key inside Web Console cancels that selection. If another control covers the editor, uncover it and say “Focus message input” again before dictating.

After a successful command Portal listens for the next phrase for up to 15 seconds. Closing the viewer, changing conversations or hiding the voice surface stops follow-up capture. The shortcut also stops an active capture.

For keyboard operation submit “Open Web Console”, “Focus message input”, “Dictate hello”, then “Send message” through the Portal composer. Only the session that inserted the unchanged text can submit it. Switching Web Console panes, editing the draft locally or reloading the viewer invalidates that session.

## Ask Portal by voice

In a new LLM chat with an empty composer, say “Ask Portal. Please say hello.” Review the visible draft and the selected model. Say “Send message” as the next phrase within 15 seconds, or “Stop listening” to leave the draft unsent. Ordinary dictation without “Ask Portal” stays in the composer. This confirmation requires a chat without attached context, selected skills, a focused desktop target or an open viewer. Changing the conversation, branch, model, mode or draft cancels it.

Choose the model in the chat toolbar. Portal saves this choice per conversation. TV voice resumes the selected route of the conversation it opens. A new conversation defaults to **Gateway · Local only**. Existing conversations keep their saved choices.

| Selection | Where chat inference runs |
| --- | --- |
| Gateway · Local only | AI Gateway uses a local provider or reports an error. |
| Gateway · Auto (may use cloud) | AI Gateway prefers a local provider and can fall back to a hosted provider. |
| Gateway · Cloud only | AI Gateway selects a hosted provider allowed by policy. |
| OpenRouter | The selected model runs directly through the configured OpenRouter account. |

The gateway routes use the `chat.default` role. They take text and return a completed answer in one update. Web search and attached images require a compatible direct model. A hosted choice can send conversation history, system guidance and selected context to a remote provider and may incur charges. Speech transcription is configured separately in Audio Tools. Agent mode uses Agent Manager’s profile.

To check local inference with a temporary chat database, run the following from `scenarios/portal/api`. Substitute the current UI port. The browser check saves a cloud choice and reloads, switches back to local, then uses synthetic speech to ask and confirm. Only local inference is invoked.

```bash
PORTAL_TEST_LOCAL_GATEWAY=1 go test -count=1 ./internal/completion -run TestLiveLocalGatewayChat
PORTAL_TEST_LOCAL_VOICE_UI_PORT=24965 go test -count=1 ./handlers/message -run TestLocalVoiceChatBrowser
```

## Mobile chat

On a phone, open **Chat** and tap **Voice input**. Tap the conversation name to switch chats, or the model name to change routing and search settings. **Desktop** opens the application catalog. On shorter screens the conversation history follows the composer.

For Linux development, use Playwright mobile WebKit with a populated test chat. Set `WEBKIT_EXECUTABLE` if the working WebKit launcher is outside the default Playwright installation. The first check measures the unscrolled page. The second uses synthetic speech and a temporary chat database.

```sh
python3 scenarios/portal/ui/scripts/check-mobile-entry.py 24965
(cd scenarios/portal/api && PORTAL_TEST_WEBKIT_PROFILE='iPhone 13' PORTAL_TEST_LOCAL_VOICE_UI_PORT=24965 go test -count=1 ./handlers/message -run TestLocalVoiceChatBrowser)
```

These checks cover the browser layout and audio pipeline. A physical iPhone is still needed to verify microphone permissions and the on-screen keyboard.

## Choose an input mode

In **Settings → Desktop shortcut** select streaming, transcription after speaking, or text. The choice is local to this browser profile. Text mode keeps the shortcut silent and leaves manual voice input available. Batch transcription is the default. In local synthetic speech checks it preserved the dictated text more reliably than streaming. It still sends the recording to the configured Audio Tools owner. Use the Audio Tools configuration link for provider selection. Check the provider and data policy before enabling a remote service.

For local use Web Console discovers the registered Portal UI port. For remote use configure the Web Console API environment variable `WEB_CONSOLE_PORTAL_ORIGINS` with the exact trusted HTTPS origins, comma separated. Portal's embedded Web Console must be reachable on a separate origin. Receiving messages from an arbitrary parent or matching a referrer alone never authorizes editing.

## Application routes

The app library requests the live instance. Voice uses the runtime’s automatic selection. Portal checks the selected UI port against the owner instance before opening the viewer. On a private network the browser uses the same private host with the application port. A tunnel hostname such as `portal.example.test` maps to `web-console.example.test`. This requires an independently provisioned sibling route. The gateway uses live ports and requires explicit selection. A shadow request through the gateway or a sibling tunnel fails because neither address identifies a shadow instance. The route check below simulates host headers on loopback and does not test remote connectivity.

## Launch an installed desktop app

In a focused Portal desktop build with extension version 4, type or say “Open installed Photo Editor” using the installed app’s name. This works without the scenario catalog. “Open Photo Editor” checks the scenario catalog first and looks for an installed app when no scenario matches. This keeps “Open Web Console” in the viewer with its verified message controls. While dictating into a selected editor, say “Return to Portal” before giving another launch command.

The desktop shell looks up a unique name on the invoking computer. It ignores case, spaces, underscores and hyphens. It uses top-level XDG desktop entries on Linux, application bundles in standard Applications and Utilities folders on macOS, and supported Start Apps IDs on Windows. It accepts no paths or command-line arguments. An accepted OS handoff ends follow-up capture. Check which window opened before giving further instructions. A missing reply is never retried automatically.

## The app library

The Apps page shows the same list as Vrooli Onboarding on this computer. Each app has its name, one line about it and how it stands: on (with the memory it uses, when measured), starting, asleep, stopped, not working, put away, not here, or offered by vrooli.com. Anything that needs you is said on the app’s own card. The search box says how many apps there are. Apps that are here come first, then those to get, each by name. A search puts the best fit first.

- **Open** works for every app that is here. A sleeping app wakes first; there is no separate start step.
- **Get** appears for an app that is put away or not here. It opens the ready plan in Vrooli Onboarding, where you read what would change and say yes. When something stands in the way, the card says what, and goes nowhere. Portal cannot say yes for anybody and adds nothing itself. Go back and the list shows the app as it is now.
- If Onboarding does not answer when you press Get, the card says so. Try again in a moment.
- When the app library does not answer, Portal lists what the control plane reports and still opens apps. Get is not offered then. If a new list cannot be loaded at all, the last one stays, with a note.
- Restart and stop still need a signed-in, verified person.

## Open an app on an Android phone or TV

1. Open **Available surfaces → Portal account** and sign in. On a narrow screen, switch to **Desktop** to find the account panel, then back to **Chat**. If a desktop is already selected, its sign-in form uses the same account. No desktop helper is needed for a phone or TV. Your account needs `device-control:read` and `device-control:write`.
2. Use the device name shown by `device-control device list`. Say “Open YouTube on Smart TV 4K” or type “Open Settings on Moto G 7”. Spaces, underscores, hyphens and case are ignored for device names. You can type an exact Android package name in place of the app name. Portal requires a single available match with app lifecycle support.
3. Check the app and device in the prompt. Say “Confirm app launch” on the next listening turn, or type it for a typed request, within 15 seconds. Say “Stop listening” to cancel a spoken request. If you change chats or hide Portal before confirmation, start over.

Portal sends one launch request to the selected Device Control identity. It leaves wake and unlock to you. A foreground result requires the same device ID and a matching observed package. Check the device before retrying an unconfirmed launch. Use current builds of both scenarios so the owner understands pinned `id:` selectors.

After a verified launch or selection, you can say “Select Library on it” or “Open Settings on that device” within a minute in the same chat. Keep using the same input method. Portal checks the device ID and name again and asks for confirmation. Switching chats or hiding Portal clears this shortcut.

To select an item in the current app, say “Select Library on Moto G 7”, then “Confirm selection” within 15 seconds. For a typed request, type the confirmation. This requires a signed-in operator with Device Control read and write permissions, an available device with input and semantic-tree support, and the Device Control skill in Prompt Manager. Portal looks for one exact visible label, ignoring capitalization. It skips the tap for an already selected item. Missing or ambiguous labels stop the command without a model call. The owner must verify the selection on the same device. If selection is unconfirmed, check the screen before retrying. Confirmation does not authorize restricted actions or remote inference.

Run `python3 scenarios/portal/ui/scripts/check-spoken-device.py 24965 --select` to test both spoken turns with a simulated device response. The test uses local speech recognition and never operates a physical device.

To test the two spoken turns with local Audio Tools, run `python3 scenarios/portal/ui/scripts/check-spoken-device.py 24965` with your UI port. Append `'iPhone 13'` for mobile WebKit. The browser intercepts account, chat and device requests. To check real discovery without launching an app, run `PORTAL_TEST_DEVICE_INVENTORY=1 go test ./handlers/surfaces -run TestLocalLaunchInventory -count=1 -v` from the Portal API directory.

## Other desktop applications

If no desktop is listed, check **Set up desktop access** under **Available surfaces**. Once the desktop appears, select it and sign in. If needed, choose **Enable Device Control** to grant account-wide device read and write permissions. On Wayland, approve **Link desktop** on the computer only when the account matches your own request. No account ID is needed.

Sign in through the desktop panel under **Available surfaces**. If the catalog has exactly one authorized desktop, say “Start desktop control.” Check the desktop name and host that Portal displays. Say “Confirm desktop control” during the next listening turn within 15 seconds. You can also type both commands. Confirmation must use the same input method as the request. Portal checks the destination again before asking Device Control for a session lasting up to two minutes. This command does not capture a screenshot.

Say or type “Stop desktop control” to release the session, including when an earlier action is uncertain. “Stop listening” ends microphone capture and “Return to Portal” releases a field selection. Neither ends desktop control.

For an application exposing accessibility data, say “Focus Message in Editor”, substituting the exact field and application names. For an empty field Portal infers position zero. For existing text, add “at end” to append, or “at start” to prepend. A changed field length cancels the pending insertion. When Portal shows the selected field and position, speak the text directly on the next listening turn. “Return to Portal” releases the selection. Use “Dictate hello” for explicit insertion, including when using the keyboard. Plain typed text stays in the composer while a desktop field is selected. You can instead say “Dictate at position 2 hello” to specify a zero-based Unicode character offset. Positions accept digits or English numbers from zero to nineteen. Selection expires with the owner catalog and is consumed on insertion. If names are ambiguous, use the desktop panel to select the exact window and field. Generic desktop insertion has no automatic submit operation.

For Linux, [verify the login and prepare the desktop owner](../../../device-control/docs/guides/portal-desktop-owner.md) before signing in. Desktop discovery and session operations use the same private Device Control owner socket. Portal resolves `PORTAL_DESKTOP_OWNER_SOCKET` at startup, with a local default of `$XDG_RUNTIME_DIR/vrooli-desktop-owner/desktop-owner.sock` or the process user’s corresponding runtime path. The Bridge companion speaks a different protocol. If no desktop appears, check the [Device Control owner configuration](../../../device-control/docs/reference/capabilities.md) and operator enrollment. An operator needs a matching subject and Device Control read and write scopes.

## Browser tasks in Agent mode

Use a signed-in Agent chat. An ordinary Agent Manager run can open an isolated Device Control browser without choosing a custom profile. Begin with an empty composer, no attached context or selected skills, and no open viewer. Say “Browser task. In the managed browser, open [the requested site] and draft hello in the Message field.” Review the visible text, then say “Run browser task” within 15 seconds. “Stop listening” keeps the draft here. Editing the draft, changing conversations or switching modes cancels voice confirmation. You can also type the browser task and submit it normally.

Portal gives the agent [browser task instructions](../../../device-control/skills/browser-agent-access/SKILL.md). Use an isolated browser or an explicitly assigned workspace for this dictation flow. To work on a personal page, share that specific tab in Web Console. A shared tab supports finding controls by their accessible names. This dictation flow also requires a single-use field binding. Keep passwords, OAuth consent and sensitive decisions with the user.

Device Control matches a single ordinary textbox or searchbox by its accessible name and the exact page origin. The field must be empty. Supported fields include text and search inputs, textareas and editable HTML with a textbox or searchbox role. Rich editors receive plain text through the browser’s undoable editing operation. Existing text and embedded attachments prevent insertion. The session must retain the same field and focus. The binding expires after 60 seconds and permits one draft. The driver checks the actual resulting text without submitting. A verified draft inside a temporary managed browser disappears when that browser closes. Use an explicitly assigned persistent workspace for drafts you want to keep.

## TV

The Portal Android TV launcher accepts “Open” or “Launch” and a unique installed application or scenario name in the voice overlay. The usual confirmation applies to stopped scenarios. Physical microphone support depends on the Android device exposing an audio input to Portal. A microphone key event alone does not prove the remote delivers audio.

## Verification

Run the following from the repository root with the current local UI port. Use a Messages-capable session with an empty input. The checks use an isolated Chrome profile, Playwright, synthetic speech and the live Portal, Audio Tools and Web Console services. The launch check also uses ffmpeg. The composer checks block submission and verify the focused draft. The spoken send check replaces the embedded terminal sockets with an in-browser receiver. It checks that Web Console sends the dictated text and Enter exactly once, clears the draft on acknowledgment and keeps the editor focused. No input reaches the session.

```bash
python3 scenarios/portal/ui/scripts/check-application-routes.py 24965
python3 scenarios/portal/ui/scripts/check-spoken-browser-task.py 24965
(
  temporary=$(mktemp -d) || exit 1
  trap 'rm -f "$temporary/device-control" && rmdir "$temporary"' EXIT
  cd scenarios/device-control || exit 1
  (cd cli && go build -o "$temporary/device-control" .) || exit 1
  cd api || exit 1
  DEVICE_CONTROL_WORKSPACE_AGENT_TEST_CLI="$temporary/device-control" \
  DEVICE_CONTROL_TEST_DRIVER_ROOT="$PWD/../playwright-driver" \
    go test ./browser/automation/agentaccess -count=1 -run '^TestWorkspaceAgentUsesOrdinaryBrowserCLI$' -v
)
python3 scenarios/portal/ui/scripts/check-spoken-launch.py 24965
python3 scenarios/portal/ui/scripts/check-spoken-composer.py 24965
python3 scenarios/portal/ui/scripts/check-spoken-composer.py 24965 --stream
python3 scenarios/portal/ui/scripts/check-spoken-send.py 24965
(cd scenarios/web-console/ui && pnpm exec vitest run usePortalComposer MobileToolbar)
```

The browser-task speech check intercepts chat submission with a test endpoint. The browser field check needs the installed Playwright driver dependencies and approved Chromium. Set `DEVICE_CONTROL_TEST_BROWSER_EXECUTABLE_PATH` to the absolute path of the test browser when using the packaged runtime. The check uses an isolated driver, the real browser CLI, a temporary workspace, a local page and a fixture for Agent Manager authorization. A live authenticated agent run is a separate check.

The desktop extension, OS microphone permission, physical devices and speech in noisy rooms need separate trials. See the [research and trial design](../internal/voice-device-references.md).


### Linux installed application check

Run in an isolated graphical session with a working sandboxed Electron installation, the scenario-to-desktop vanilla template dependencies, ffmpeg, xdotool, Xvfb and Openbox. Set `ELECTRON_EXECUTABLE` if using a separately configured Electron binary. The harness uses a temporary application directory and a marker file. It loads the running Portal UI, submits a typed command, hides the window, sends the actual shortcut and plays the synthetic “Open installed Photo Editor” fixture.

```bash
xvfb-run -a sh -c 'openbox >/dev/null 2>&1 & node scenarios/portal/ui/scripts/check-installed-launch.cjs 24965'
```

### Windows editor verification

From an interactive Windows desktop, open PowerShell in `scenarios/device-control/api` and run the following check. It starts a temporary Windows Forms editor, discovers its field, refuses a mismatched process ID, writes to the fixture and reads the value back. The editor closes on exit.

```powershell
$env:DEVICE_CONTROL_TEST_UIA = "1"
try {
  go test ./internal/native/host -run '^TestWindowsUIALiveEditor$' -count=1 -v
} finally {
  Remove-Item Env:DEVICE_CONTROL_TEST_UIA
}
```
