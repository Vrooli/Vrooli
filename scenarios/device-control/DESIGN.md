# Device Control

Use [the experience contract](experience/index.json) for routes and testable behavior. The [Design B studies](docs/mockups/convergence/) document the visual direction. The shipped interface reads the host’s inventory and the current operator’s access.

## Intent

A person should be able to identify a target, see who controls it and act without guessing what will happen. A repeatable task starts as a draft. Validation, approval and execution are separate decisions. An interrupted or failed attempt keeps its own outcome.

## Destinations

| Destination | Main question | First action |
| --- | --- | --- |
| Local example at `/example` | What does recording capture? | Watch a three-step tour being recorded, then replay it or record up to six actions of your own. |
| Start page with nothing connected | What does this product do? | Drive the browser in the hero, watch the phone mirror it, then replay the steps in place. |
| Devices at `/` or `/devices` | What can I reach? | Open a device, or connect the first one. |
| Live at `/live` | Which targets are connected right now? | Choose a named target. Active controllers appear first. |
| Live at `/devices/:deviceId` | What is happening on this target? | Watch, reconnect or request control. |
| Library at `/library` | Which program should I use? | Open a recording draft, project workflow or test source. |
| Runs at `/runs` | What happened? | Choose a receipt and inspect its steps. |
| Schedules at `/schedules` | What will run again? | Review an eligible workflow and its schedule. |
| Settings at `/settings` | How is my workspace configured? | Choose Appearance, Streaming, Controllers, Account & AI, Access & privacy, Connections, Compute, Local storage or Diagnostics. Compute is one line and a link to Compute Manager, which owns renting computers and their cost. The hosted browser is set up under Connections. `/devices/by-node/<Bridge machine id>` is the stable address for one linked computer; an unknown id lands on Devices with a plain message. |

Activity and Settings stay in the application header. The core five destinations move to the bottom edge on smaller screens. A short landscape session puts the navigation back above the viewer. The selected device remains in Live, including after a direct link or refresh. A missing route offers a path back to Devices.

## Visual system

The controls sit on warm paper with white work surfaces. Forest green carries primary actions and focus, pale mint marks a selection, and red marks a destructive action, error or recording stop. Pair each state with text or a labeled icon. Set these colors in [theme tokens](ui/src/theme/tokens.css), including the dark equivalents. Use the locally licensed Plus Jakarta Sans for Latin text and system fonts for other scripts. Keep directional navigation logical in Arabic. Directional controls that affect a remote device keep their physical meanings.

Vite serves `ui/public/` at the app root. Keep the icons and [installation manifest](ui/public/public/site.webmanifest) in `ui/public/public/` so they follow [Vrooli’s anonymous asset convention](../../docs/concepts/PUBLIC_ASSETS.md). A relative manifest scope keeps installed launches inside the correct scenario prefix.

An illustrated cover helps a person recognize a device without exposing its screen. Compact rows trade the illustrations for more names and status at a glance. Preserve this choice locally. Search and type filters belong to the URL. Keep the primary action legible on narrow screens and put secondary choices in a native dialog with a titled close action.

The screen is the largest element in a session. The dark viewing area frames the remote image and its own navigation, capture and stream controls. Preserve the image’s aspect ratio and draw presentation feedback locally. Put keyboard, trackpad, remote and controller inputs alongside at desktop size and below on a phone. Keep any gesture inside the actual displayed target and map it to the latest logical viewport. Label icon-only controls for assistive technology.

Each input surface shares the last pointer position in the current viewport. A held drag retains its press state. A tap marks the contact briefly and reduced motion keeps that mark stationary. The system cursor setting leaves the native pointer visible on the screen. The trackpad still shows a target because the operating system pointer is elsewhere. Allow changes in Stream health without releasing the session. Expanding keeps the renderer and recording mounted while retiring hardware listeners. Return to the previous input panel when the operator exits the expanded view.

## Connection and control

An empty authorized workspace offers both browser and device setup when the browser service is available. The anonymous page keeps its separate local example. Start with a managed browser, desktop, phone, TV or emulator. Report available providers from the host. A named managed browser creates a separate profile. A cloud request requires an enabled provider, an explicit name, a charge warning and separate consent. Keep a creation request’s identity across retries. An unavailable hosted session cannot silently create a replacement.

When a retained browser reopens without its last page, explain the failure beside the address field. Offer **Enter another address** only to the person holding control. The shortcut focuses the field without navigating. Keep saved recordings available through History even when the target is offline. Reviewing actions must never open, provision or control a target.

Show the connection checks for the selected platform. Identify optional steps, keep technical observations separate, and show the next useful action for an unavailable prerequisite. A booted iOS Simulator supports the screen and opening a web address. Do not infer touch, keyboard, event feeds or physical iPhone access from the simulator.

A discovered TV opens only by its exact service identifier or one matching hardware identity. Pair an unpaired Android TV Remote from its Live screen. Use the discovered service for a second transport on a merged TV. An explicit action requests a single code, which stays in the masked form until submitted or discarded. Cancel unfinished attempts when leaving the form. A rejected code requires a new attempt. Pairing never takes control. Show only operations supported by the selected playback connection and write volume only to an admitted writable property.

A temporary Android device starts from a clean local profile. Show availability, maximum lifetime and idle timeout from the host. Listing saved profiles requires opening that separate option. Boot retries reuse the same request after a lost response. Releasing control leaves the temporary device running. Ending it requires a second decision and an idle device. A recorded gesture carries the screen geometry for later verification before replay.

Only an operator holding control can approve an incoming guest request. Identify the exact requesting run. A replacement or expired request removes the approval action. Show the reviewed run when interrupting or returning control. If the active run or control turn changes while the dialog is open, disable confirmation and ask the operator to review the current turn. Keep access decisions independent of recording and deletion.

An agent is a trusted operator of the machine's browser by default: it opens a real Chrome session and navigates, reads and acts without an operator grant, and it may view browser observability. Studio keeps its own managed profiles. In Web Console, the person approves a request for a single Chrome tab and selects **Share this tab** in the Device Control extension; sharing a personal tab is the person's decision because it exposes their own signed-in session, not a refusal of the agent. Stop sharing for private steps. Passwords, consent and other account decisions stay with the person. An Android phone, ADB-enabled TV or saved emulator needs an explicit share in the verified conversation. A screenless TV remote has no Studio sharing option.

Use **Access** in Live to review and copy task instructions. Exclude the current web address, personal device identifiers and control receipts. A temporary Android invitation includes its guest ID and requests a separate approval. Copying instructions never sends a message or grants a turn.

Visitors can try the gallery before granting access. The example uses only page memory and does not fetch an inventory, create a run or save a recording. Keep private navigation out of this view and expose language, appearance and return controls. Reopening or refreshing the example restores the first scene.

The example and the start-page hero share one gallery tour (`ui/src/devices/tour`). Motion there explains the product and is never decoration alone: a recorded step travels from its control into the list, a labelled pointer presses the same controls during replay, and the scene wipes in the direction of travel. An opening tour runs once when the stage is on screen and hands over with "Your turn"; any touch or key stops it. Reduced motion, from the system or from Settings, shows every state without movement and never starts the opening tour. Ambient light behind the hero settles within a minute. The hero's footer states that nothing is connected or saved and links to the full example.

Device Control works by itself. Opening the interface makes the person its local operator, with no sign-in, account or terminal step. Never show a login wall or a launch command on the way in. A verified agent run is also a trusted operator of the machine's local tools by default: it lists devices, controls them, opens and drives the browser, and reads browser observability without a per-run grant. Protection is an opt-in exception on a specific resource the owner names (`operator.Protect`), never a default gate; an unverified asserted identity still never receives operator access. A request from another website never receives operator access, and reach from another device goes through the access-protected tunnel. If the page is refused anyway, say so plainly, offer **Try again** and the example, and never ask for a terminal.

A fresh session starts in view-only mode. Show a screen only when supported. A screenless remote remains usable and labels its illustration. Input needs the current control grant and, on a visible screen, a current frame. Never infer tap or typing support from a picture. For a physical controller, local testing precedes transmission. Keep virtual and physical controller holds bounded, coalesce old samples, and clear held input on release or disconnect. Leaving the session, losing connectivity or hiding the tab releases control. Resuming a view does not reclaim it.

## Privacy and review

- A new operator or verified loss of access retires the previous workspace. Close dialogs and pending confirmations, discard cached activity, release held input and start a fresh view at the same route. A delayed response cannot restore the previous operator.
- The inventory never polls for pictures. Saving a cover requires a deliberate action in Stream health. Keep a timestamp and at most 12 reduced frames in the current tab. Clear them when the tab hides, authority changes, a target disappears or privacy settings prohibit them.
- Show only the browser origin when the address field is idle. Enter on the unchanged origin must preserve the current page. Reject addresses with embedded credentials. Clear typed input after submission, leaving the field and Go button, or losing control. Keep grants, pairing codes, raw frame buffers and session links out of saved preferences.
- The action timeline redacts typed text. Action playback highlights steps without executing them. Review targets and missing inputs before creating a draft.
- The optional silent local clip can show private text and page content. It starts unchecked, requires a supporting browser and is unavailable in private cover mode. Bound it to three minutes or 48 MiB. Include the local pointer and touch feedback. Discard the in-memory copy when the tab hides, the operator enables private covers or review closes. Restoring the preference cannot restart a previous clip. A downloaded copy is the operator’s responsibility.
- A failed result remains reviewable. Repair the source, save a new revision and explicitly approve a new attempt.

## Account and online permissions

[Account & AI](ui/src/pages/Account.tsx) keeps local analysis and device control available without a subscription. Signing in connects a shared subscription across Vrooli apps on this device. Confirm sign-out separately. Enter the emailed six-digit code only in the sign-in sheet. Keep the request identifier and code out of persisted state, URLs and diagnostics.

Review online providers separately. Show the data that may leave the host, the selected source and the provider’s retention terms before enabling confirmation. The one-day permission sends no model request, grants no control and approves no spending. Only the tab that received the private proof can use it before reload. An active grant remains revocable from another signed-in tab. Never treat an unavailable permission service as proof that no grant exists.

A failed private browser report starts with the checks drawn from its recorded steps. Opening [model options](ui/src/components/Analysis.tsx) shows the six facts that the model would receive, the output limit and the provider cost cap. Prefer local inference when available. If local inference is unavailable, leave the source unselected. Require a fresh, separate confirmation for each online request and show the exact charge only when a receipt supplies it. Keep the operation ID visible if delivery is uncertain. Never retry or switch models automatically.

## UX-State Contract

| State | Operator feedback and recovery |
| --- | --- |
| Idle or loading | Name the destination. Show progress as inventory, a connection or a frame is requested. |
| Empty | Offer the relevant first action. An empty filter can be cleared without changing access. |
| Pending or saving | Disable repeated submission. Keep the intended target and entered values visible where safe. |
| Success | Reflect the acknowledged controller, completed connection, saved version or actual receipt. |
| Refreshing or syncing | Preserve available content and indicate work in progress. Never turn a last-known cover into a live claim. |
| Partial or stale | Keep unrelated capabilities available. Disable affected input, expose the missing prerequisite and offer refresh. |
| Validation error | Keep the editable draft and identify the missing field or failed check. |
| Request error or retrying | Explain what failed in the affected area. Offer a retry or a route back. Do not replay an uncertain effect. |
| Permission denied | Rare: only a specific resource an owner protected from agents, another website, or an unverified agent is refused. Say the page cannot use Device Control, offer **Try again**, and never ask for sign-in or a terminal. Personal-tab authority is separate. |
| Offline | Keep the known device visible. Offer a supported reconnect action or a route to setup. |

## Accessibility and verification

Use the skip link, visible keyboard focus, named navigation, status messages, native controls and modal focus behavior. Prefer 44-pixel touch targets, keep controls above safe areas and respect reduced motion. Test the main actions at 1440 × 940, 390 × 844 and 844 × 390, then inspect narrower phones, dark appearance, Arabic and Japanese.

[Route cases](bas/README.md) exercise addressable destinations. Verify sensitive interactions on isolated fixtures, including a failed submission with no receipt, a repaired submission with one receipt, and a real hide and wake while controlling a browser. A simulated gamepad or phone is useful for input mapping. Hardware readiness still requires the relevant physical transport.
