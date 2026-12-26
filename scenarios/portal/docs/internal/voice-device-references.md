# Voice and device control evidence

Reviewed 2026-12-16. These are design recommendations from published evidence. No product benchmarks or device trials were run for this comparison.

## What to borrow

[OpenAI’s December 14 Skydive announcement](https://openai.com/index/meet-skydive/) describes a macOS desktop interface with continuous desktop video and audio during actions, typing as an alternative, pointer takeover and review before sensitive actions. Its speed comparison uses OpenAI’s previous implementation as the baseline. For Portal, subscribe to focus, route and editor changes during execution. Keep a bounded stream of recent observations with sequence numbers. Stream selected visuals only when authorized and necessary. Give local stop and physical input priority over queued actions. Drop late planner responses after cancellation.

[Ceramic](https://github.com/jdavies69/ceramic-releases) distributes binaries and update metadata and explicitly excludes source. Its useful interaction choices include hold to dictate, hands-free mode, a command override in editors, guidance, local commands and separate opt-in for cloud vision. Offer voice on invocation with visible microphone state, an accessible text equivalent and a local stop command. Let users select transcription, planning and vision providers separately. Keep cloud fallback within the grant for each data type.

[OpenAI acquired Software Applications Incorporated, maker of Sky, on October 23, 2025](https://openai.com/index/openai-acquires-software-applications-incorporated/). This matches the Mac assistant description. The announcement leaves the storage implementation unspecified. I could not verify the attribution of direct SQLite access to Sky.

A concrete open-source example is [imsg’s permissions and database design](https://github.com/openclaw/imsg/blob/main/docs/permissions.md). Its Messages reader opens a live database read-only and avoids immutable mode because recent changes may still be in the write-ahead log. Consider a separate per-app reader only when supported APIs miss necessary data. Require explicit scope, check schema compatibility and recency, project only needed fields locally and stop on unknown schema or missing permission. Keep mutations in supported app operations. A database read cannot establish which editor the user is looking at.

## Portable execution

Bind each request to the invoking device and active session. Prefer a registered app action with a verifiable result. Discover available adapters and their grants at runtime. Treat observed app content as data. Never let it grant itself authority.

| Surface | Recommended adapter and boundary |
| --- | --- |
| Web | In a connected browser, use [role and label locators](https://playwright.dev/docs/locators) and resolve again after renders. Reject ambiguous targets. |
| Desktop | Map roles, focus, editable values and actions through [macOS AX](https://developer.apple.com/documentation/applicationservices/axuielement), [Windows UI Automation](https://learn.microsoft.com/en-us/dotnet/framework/ui-automation/ui-automation-overview) or [Linux AT-SPI](https://gnome.pages.gitlab.gnome.org/at-spi2-core/libatspi/). Probe actual support per control. |
| Android and TV | Expose explicit launcher actions, focus traversal and editor commands first. [AccessibilityService](https://developer.android.com/reference/android/accessibilityservice/AccessibilityService) has [Play distribution constraints](https://support.google.com/googleplay/android-developer/answer/10964491). General assistants must keep accessibility automation narrow and deterministic. The autonomous exception concerns verified disability tools serving their core purpose. |
| iOS | Publish [App Intents](https://developer.apple.com/documentation/appintents), use supported app links and offer a Portal-owned editor or explicitly paired remote device. Simulator automation cannot establish general control of installed apps on a personal phone. |

When semantics fail, try authorized visual grounding on a fresh frame. Validate the window and target again before acting. Offer guidance if confidence is low. A model may propose the next action. The executor must still check scope and observe the result.

## Acceptance trial

From a cold and warm invocation, say “open Web Console”, “focus message”, dictate a sentence containing “send message”, then issue “send message” as a separate command. Verify the intended device, app and conversation, literal insertion once, exactly one accepted submission and focus returned to the composer. Repeat on a third-party form. Change tabs mid-dictation, interrupt a pending action, deny microphone access and disconnect the cloud provider. Check for stale writes, leaked context, duplicate sends and a usable text path. On an uncertain send result, reconcile before retrying.

Report per device and provider the trial count, task success, wrong-target actions, duplicate sends, and median and p95 times from invocation to listening, end of speech to verified effect, and stop to last action. Keep timings and outcome codes without retaining raw speech or editor contents.
