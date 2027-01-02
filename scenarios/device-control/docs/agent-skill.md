# Device controls for agents

## Browser sessions

An ordinary signed Agent Manager run can use a fresh isolated browser. Open
a permitted URL with `vrooli browser open --start-url "$URL"`. Use
`vrooli browser elements "$SESSION"` to read controls, then use the
[agent browser guide](../skills/browser-agent-access/SKILL.md) to interact,
check the result and release the session. Keep credentials out of the chat,
saved workflows and command line.

To check the performance of the current local scenario page, run
`vrooli browser lighthouse "$SESSION" --scenario "$SCENARIO"`.
[Scope, results and recovery](reference/cli-commands.md#local-lighthouse-checks)
cover the command and its MCP equivalent.

### Sharing a personal Chrome tab

1. Request one tab in the active Web Console conversation. Wait for the
   operator to choose **Approve one tab** and then **Share this tab** in the
   Chrome extension. Either step alone leaves the tab unavailable.
2. For first use, the operator can open **Browser & devices → Google Chrome**
   in **Available** from the conversation. They download and extract the extension ZIP, open
   `chrome://extensions`, turn on **Developer mode**, choose **Load unpacked**
   and select the extracted folder containing `manifest.json`. Return to the
   original conversation to review the request. **Start a new controlled tab**
   creates a dedicated tab in the **Vrooli** tab group when the operator turns on
   **Allow agents to open their own tabs** in the extension.
3. Before private input or consent, pause while the operator chooses
   **View browser → Take control**. The operator completes sign-in and
   authorizes changes in Chrome. A private preview can go blank. Stay paused
   through a reload or reconnection.
4. Once the operator selects **Release control**, verify access and read the
   page again. **Stop sharing** in Chrome ends access. Respect a decline or
   revocation. Work on independent steps while a decision is pending.

## Android controls for agents

For a new test environment, run `device-control agent emulator --json` from
an active Agent Manager run. Follow the [temporary guest controls](reference/cli-commands.md#android-controls-for-agents)
for observation, input and release. This path needs no personal device or
existing Android profile.

## Operator-created temporary guests

For the exact guest selected by the operator, use
`device-control agent attach "$target" --json`. The operator can review
the pending run in Live and explicitly grant a turn. Retry attach after
approval. Release ends your turn and leaves the operator's guest running.

## Physical Android targets

Use the `device-control` CLI as the agent boundary. For a personal device, ask the
operator to share the specific target in Web Console. Use its assigned ID
with `device-control agent attach "$target" --json`. An ADB serial cannot
establish permission. This applies to phones, emulators,
Android TV devices, and TV boxes. Cast and Android TV Remote are separate
screenless transports and must not be assumed to provide Android package
control.

## Device access decisions

The registered agent skill owns Connect/Defer behavior. Read
[`skills/device-control/SKILL.md`](../skills/device-control/SKILL.md#physical-test-access)
and the versioned `.vrooli/device-test-access-policy.json` before physical
testing. The configuration schema is
[`../.vrooli/schemas/device-test-access-policy.schema.json`](../.vrooli/schemas/device-test-access-policy.schema.json).

## Safe sequence

1. Apply the device access decision above. For a device requiring an answer,
   get Connect before making it available for physical tests; Defer means
   continue with independent work. Then run `device-control device connect
   --kind android --json` and stop if the live rung is unavailable. Follow its
   named next action for missing `adb`, a charge-only cable, an offline device,
   missing permissions, or an unauthorized RSA prompt. For a device whose
   policy skips the answer, run the same live connect check without prompting.
   A pairing or OS authorization prompt remains a separate human-required stop.
   For a previously promoted wireless device, use
   `device-control device reconnect <device-id> --json` when the saved endpoint
   is stale; reconnect verifies the original hardware serial before persisting
   a discovered TLS endpoint and never enables wireless debugging for you.
   For a TV or TV box, use the governed network-ADB onboarding path and verify
   endpoint, serial, model, and transport profile. Classic authorized TCP ADB
   and Wireless Debugging/TLS are distinct profiles; a raw `adb connect` result
   is not governed identity.
2. Run `device-control device list --json`. Select a row with `kind=physical`
   or the Android TV target kind,
   `health=available`, and the intended serial/model.
3. Acquire a lease: `device-control session acquire --device <id> --actor <actor>`.
4. Inspect, create, or update a reference-only profile with
   `device-control auth list` / `device-control auth create` /
   `device-control auth update`; provision its value only by piping stdin to
   `device-control auth provision <profile-id>`. Never put a credential in a
   flow, flag, environment variable, or JSON file. Delete temporary authority
   values with `device-control auth delete-credential` before revocation.
5. If the state report says `lock_state=locked`, run
   `device-control auth unlock --profile <profile-id> --device <id> --lease
   <lease-token> --json` and require `outcome=unlocked` plus
   `after_lock_state=unlocked` before continuing. `human_required`, provider
   failures, unknown state, and wrong credentials are terminal for the flow.
6. Validate a snake_case flow against `android-adb` before execution.
7. For an application operation, inspect package inventory and the live
   `app-lifecycle` capability first. Install only a verified artifact reference
   under a lease and explicit confirmation; verify package state and launch by
   fully-qualified package name. Never put APK paths, shell arguments, or
   implicit package selection in an agent goal.
8. Run it with `device-control flow run --device <id> --actor <actor> --lease
   <lease-token> --file <flow.json>`. Add `--transport wireless` explicitly
   for a promoted wireless device. Keep the lease token; the run reuses and
   does not release an operator-owned lease.
9. Review chapter disposition, retained evidence references, applied redaction
   rules, and `device-control audit list`.
10. Release the lease, or use `device-control session kill <id>` when the run
   must stop immediately.

Flows should prefer semantic targets and use coordinates only when the target
cannot be resolved from the Android accessibility tree. Evidence is redacted
by default. An unredacted capture requires an actor and creates an explicit
audit exception.

The owner-wide observation boundary is configured with
`DEVICE_CONTROL_AGENT_OBSERVATION_POLICY_FILE`; see the [configuration
reference](reference/configuration.md#environment-variables). Per-run
`observation_preference` selects priority within that boundary; see the
[CLI reference](reference/cli-commands.md).
